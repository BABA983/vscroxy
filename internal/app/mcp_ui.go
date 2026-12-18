package app

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	mcpTabConnection = iota
	mcpTabTools
	mcpTabResources
	mcpTabPrompts
	mcpTabHeaders
	mcpTabAuth
)

type mcpDocument struct {
	session *mcpSession
	// recorded is the session whose summary History already holds.
	recorded     *mcpSession
	tab          int
	responseTab  int
	catalogRow   int // the row the pointer picked
	toolTab      int
	selected     int
	problem      string
	query        string
	fuzzyGen     uint64 // bumped on reconnect
	reader       *editor.State
	readerKey    string
	argsEditor   *editor.State
	argsFor      string
	schemaReader *editor.State
	schemaFor    string
	split        float32
	resultFor    string
	resultBmp    []*ui.Bitmap
	resultErr    []string
	imageJob     *mcpImageJob
}

const (
	mcpMaxImagePixels  = 16 << 20
	mcpMaxResultPixels = 32 << 20
)

type mcpImageResult struct {
	key string
	bmp []*ui.Bitmap
	err []string
}

type mcpImageJob struct {
	key     string
	answers chan mcpImageResult
}

func (d *requestDocument) mcpState() *mcpDocument {
	if d.mcpConfig.Transport == "" {
		d.mcpConfig.Transport = request.MCPTransportStreamableHTTP
	}
	if d.mcpUI == nil {
		d.mcpUI = &mcpDocument{split: 240}
	}
	return d.mcpUI
}

func (a *app) drainMCP() {
	for _, d := range a.documents {
		u := d.mcpUI
		if d.protocol != "MCP" || u == nil {
			continue
		}
		if u.imageJob != nil {
			select {
			case result := <-u.imageJob.answers:
				if u.resultFor == result.key {
					u.resultBmp, u.resultErr = result.bmp, result.err
				}
				u.imageJob = nil
			default:
			}
		}
		if u.session == nil {
			continue
		}
		if u.session.snapshot().finished {
			d.composeWaiting, d.sendCancel, d.sendCancelling = false, nil, false
		}
	}
}

func (a *app) connectMCP(d *requestDocument) {
	u := d.mcpState()
	r := d.value().Request
	in, vars := a.sendContext(r), a.activeVars()
	plan, err := r.PrepareMCP(in, vars)
	if err != nil {
		u.problem = err.Error()
		return
	}
	if plan.Transport != request.MCPTransportStdio && a.srv != nil && a.srv.Running() {
		plan.Proxy, plan.ProxyCA, plan.Jar = a.srv.Addr(), a.srv.CACertificate(), a.requestCookies()
	}
	if plan.Transport == request.MCPTransportStdio {
		shape := mcpConsentKey(d, plan, a.mcpConsentsKey)
		full := mcpConsentFullKey(shape, plan, a.mcpConsentsKey)
		if a.mcpConsents == nil {
			a.mcpConsents = map[string]mcpConsentApproval{}
		}
		if _, ok := a.mcpConsents[full]; ok {
			a.markMCPConsentUsed(shape, full)
			a.startMCP(d, plan)
			return
		}
		var changed []string
		if approval, ok := a.mcpConsents[shape]; ok {
			changed = mcpChangedEnvNames(approval.Env, plan, a.mcpConsentsKey)
		}
		a.mcpConsent = mcpConsentState{open: true, d: d, plan: plan, shape: shape, full: full,
			valuesChanged: len(changed) > 0, changed: changed}
		a.dialogs.arrive(dialogMCPConsent)
		a.invalidate()
		if a.attention != nil {
			item := consentAttention()
			item.id = consentAttentionID(shape)
			a.attention.play(item)
		}
		return
	}
	a.startMCP(d, plan)
}

// startMCP opens the session after any stdio confirmation has been granted.
func (a *app) startMCP(d *requestDocument, plan request.MCPPlan) {
	u := d.mcpState()
	r := d.value().Request
	in, vars := a.sendContext(r), a.activeVars()
	u.session = openMCPSession(plan, r, in, vars, func() { a.workerReady(mcpReady) })
	u.fuzzyGen++
	u.problem, u.query, u.readerKey, u.reader, u.selected = "", "", "", nil, 0
	u.argsEditor, u.argsFor, u.schemaReader, u.schemaFor = nil, "", nil, ""
	u.responseTab, u.toolTab = 0, 0
	u.resultFor, u.resultBmp, u.resultErr = "", nil, nil
	d.composeWaiting, d.sendCancel, d.sendCancelling = true, u.session.disconnect, false
	d.historyPick, d.comparing = 0, false
}

func (a *app) mcpActions(d *requestDocument, editing bool) []action {
	if d == nil || !editing || d.protocol != "MCP" {
		return nil
	}
	u := d.mcpState()
	s := u.session.snapshot()
	connected := s.connected && !s.finished
	idle := connected && !s.busy && !d.sendCancelling
	return []action{
		do("request.mcp-cancel", locales.CancelMcpRequest(), func() { u.session.cancelOp() }).when(connected && s.busy, locales.NoMcpRequestIsRunning()),
		do("request.mcp-disconnect", locales.DisconnectMcp(), func() { u.session.disconnect() }).when(connected, locales.ConnectAnMcpDocumentFirst()),
		do("request.mcp-refresh", locales.RefreshMcpCatalog(), func() { u.session.refreshCatalog() }).when(idle, locales.ConnectAnMcpDocumentFirst()),
		do("request.mcp-call", locales.CallMcpTool(), func() {
			if _, err := u.session.callTool(d.mcpConfig); err != nil {
				u.problem = err.Error()
			}
		}).when(idle && d.mcpConfig.Tool != "", locales.ChooseToolAndConnectFirst()),
		do("request.mcp-read", locales.ReadMcpResource(), func() {
			if _, err := u.session.readResource(d.mcpConfig); err != nil {
				u.problem = err.Error()
			}
		}).when(idle && d.mcpConfig.ResourceURI != "", locales.EnterResourceURIAndConnectFirst()),
		do("request.mcp-prompt", locales.GetMcpPrompt(), func() {
			if _, err := u.session.getPrompt(d.mcpConfig); err != nil {
				u.problem = err.Error()
			}
		}).when(idle && d.mcpConfig.Prompt != "", locales.ChoosePromptAndConnectFirst()),
		do("request.mcp-fill-args", locales.FillMcpArgumentsFromSchema(), func() { a.mcpFillArguments(d) }).when(d.mcpConfig.Tool != "", locales.ChooseToolFirstAction()),
	}
}

// mcpFillArguments builds a skeleton object from the selected tool's input
// schema, using defaults and enum values where the server gives them.
func (a *app) mcpFillArguments(d *requestDocument) {
	u := d.mcpState()
	s := u.session.snapshot()
	var tool *request.MCPTool
	for i := range s.tools {
		if s.tools[i].Name == d.mcpConfig.Tool {
			tool = &s.tools[i]
			break
		}
	}
	if tool == nil {
		u.problem = locales.ChooseToolFirst()
		return
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(tool.InputSchema), &schema); err != nil {
		u.problem = locales.ToolSchemaNotJSON()
		return
	}
	data, err := json.Marshal(mcpSchemaSkeleton(schema), jsontext.WithIndent("  "))
	if err != nil {
		u.problem = err.Error()
		return
	}
	d.mcpConfig.ToolArgs = string(data)
	u.problem = ""
}

func mcpSchemaSkeleton(schema map[string]any) map[string]any {
	out := map[string]any{}
	properties, _ := schema["properties"].(map[string]any)
	for name, raw := range properties {
		property, _ := raw.(map[string]any)
		out[name] = mcpSchemaValue(property)
	}
	return out
}

func mcpSchemaValue(property map[string]any) any {
	if value, ok := property["default"]; ok {
		return value
	}
	if values, ok := property["enum"].([]any); ok && len(values) > 0 {
		return values[0]
	}
	switch property["type"] {
	case "string":
		return ""
	case "number", "integer":
		return 0
	case "boolean":
		return false
	case "array":
		return []any{}
	case "object":
		return map[string]any{}
	}
	return nil
}

// mcpVariableInput is variableInput with a placeholder, which the input must
// take before its field face wraps it.
func (a *app) mcpVariableInput(key string, value *string, placeholder, label, collection string) ui.Element {
	in := uikit.InputControl(bindField(value)).Placeholder(placeholder)
	el := in.Label(label)
	a.attachVariables(in, key, value, label, collection, false, nil)
	return uikit.FieldFace(el)
}

func (a *app) mcpEditor(t *ui.Theme, d *requestDocument) {
	u := d.mcpState()
	width := a.editorPaneWidthAt(a.editorReqPane, draftPercent)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		protocolTabRow(&u.tab, locales.McpEditorTabPrefix(), []string{
			locales.Connection(), locales.Tools(), locales.Resources(), locales.Prompts(), locales.RequestHeadersLabel(), locales.Auth(),
		}, width)
		ui.Show(observeValue(func() bool { return u.problem != "" }).Get, func() {
			uikit.ErrorText(observeField(&u.problem).Get).Style(style.MaxHeight(55), style.Padding(0, t.Space(uikit.SpaceL)))
		})
		ui.Show(derive(func() bool {
			if u.session == nil {
				return false
			}
			snapshot := u.session.snapshot()
			return snapshot.catalogNotice != "" && !snapshot.busy
		}).Get,

			func() {
				ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Meta(derive(func() string { return u.session.snapshot().catalogNotice }).Get).Style(style.Grow(1), style.SingleLine(true))
					a.actionButton("request.mcp-refresh", locales.Refresh())
				})
			})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			ui.DynamicOn(observeField(&u.tab).Get, func(tab int) {
				s := u.session.snapshot()
				switch tab {
				case mcpTabConnection:
					a.mcpConnectionEditor(t, d, u)
				case mcpTabTools:
					a.mcpToolsEditor(t, d, u, s)
				case mcpTabResources:
					a.mcpResourcesEditor(t, d, u)
				case mcpTabPrompts:
					a.mcpPromptsEditor(t, d, u)
				case mcpTabHeaders:
					if d.mcpConfig.Transport == request.MCPTransportStdio {
						uikit.Hint(locales.StdioMcpServersReceiveCredentials())
						return
					}
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(observeField(&d.composeWaiting).Get).Children(func() { a.headerEditor(d, t) })
				case mcpTabAuth:
					if d.mcpConfig.Transport == request.MCPTransportStdio {
						uikit.Hint(locales.StdioMcpServersReceiveCredentials2())
						return
					}
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(observeField(&d.composeWaiting).Get).Children(func() { a.authEditor(d, t) })
				}
			})
		})
	})
}

func (a *app) mcpConnectionEditor(t *ui.Theme, d *requestDocument, u *mcpDocument) {
	transport := bindField(&d.mcpConfig.Transport)
	timeout := ui.NewSignal(strconv.Itoa(a.mcpEffectiveTimeout(d)))
	ui.Watch(timeout.Get, func(value, before string) {
		if value == before {
			return
		}
		d.mcpConfig.TimeoutSeconds, _ = strconv.Atoi(value)
		changed()
	})
	version := ui.NewSignal(cmp.Or(d.mcpConfig.ProtocolVersion, "auto"))
	ui.Watch(version.Get, func(value, before string) {
		if value == before {
			return
		}
		d.mcpConfig.ProtocolVersion = value
		changed()
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceXS))).Disabled(observeField(&d.composeWaiting).Get).Children(func() {
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
			uikit.Select(transport, []string{request.MCPTransportStreamableHTTP, request.MCPTransportSSE, request.MCPTransportStdio}).
				Label(locales.McpTransport()).Style(style.Width(190))
			uikit.Tip(uikit.Select(timeout, []string{"10", "30", "60", "300", "3600"}).Label(locales.McpTimeoutSeconds()).Style(style.Width(96)),
				locales.ConnectAndEachRequestUse())
		})
		uikit.Tip(uikit.Select(version, []string{"auto", "2025-06-18", "2025-11-25", "2026-07-28"}).Label(locales.McpProtocolVersion()).Style(style.Width(180)),
			locales.AutoNegotiatesTheLatestVersion())
		ui.DynamicOn(observeValue(func() bool { return d.mcpConfig.Transport == request.MCPTransportStdio }).Get, func(stdio bool) {
			if stdio {
				a.mcpVariableInput("mcp-command", &d.mcpConfig.Command, "/path/to/mcp-server", locales.Command(), d.composeCollection).
					Style(style.Font(uikit.FontMono))
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Meta(locales.ArgumentsOnePerLineVariables()).Style(style.Grow(1))
				})
				a.variableTextArea("mcp-args", &d.mcpConfig.Args, locales.CommandArguments(), d.composeCollection).Style(style.Height(64), style.Font(uikit.FontMono))
				a.mcpVariableInput("mcp-dir", &d.mcpConfig.WorkingDir, locales.OptionalTheAppSDirectory(), locales.WorkingDirectory(), d.composeCollection).
					Style(style.Font(uikit.FontMono))
				uikit.Meta(locales.EnvironmentValuesMayUseVariables()).Style(style.Padding(0, t.Space(uikit.SpaceXS)))
				a.requestFieldsEditor(&d.mcpConfig.Env, fieldsOptions{secret: true, collection: d.composeCollection, key: "mcp-env"}, locales.EnvironmentVariable())
				uikit.Hint(locales.TheCommandStartsOnlyWhen())
				return
			}
			uikit.Hint(locales.TheAddressBarIsThe())
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				verify := ui.NewSignal(a.inheritance(d.composeCollection).InheritSettings(d.settings).Verifies())
				ui.Watch(verify.Get, func(value, before bool) {
					if value != before {
						d.setVerify(value)
						changed()
					}
				})
				uikit.Switch(verify).Label(locales.VerifyTlsCertificate())
				uikit.Meta(locales.SystemRootsPlusSettingsCertificates()).Style(style.Grow(1), style.SingleLine(true))
			})
			ui.Show(derive(func() bool {
				return !a.inheritance(d.composeCollection).InheritSettings(d.settings).Verifies()
			}).Get,

				func() {
					ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusControl), style.Background(uikit.P.Warning.Alpha(0.12)), style.Align(style.Start)).Children(func() {
						ui.Icon(warningIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(uikit.P.Warning))
						uikit.Caption(locales.CertificateVerificationIsOffThis2()).Style(style.TextColor(uikit.P.Warning), style.Grow(1))
					})
				})
			ui.Show(derive(func() bool { return u.session.snapshot().connected }).Get, func() {
				uikit.Meta(derive(func() string {
					return locales.ConnectedTo(u.session.snapshot().connection.Endpoint)
				}).Get).Style(style.Padding(0, t.Space(uikit.SpaceXS)), style.SingleLine(true))
			})
		})
		uikit.Hint(locales.McpDocumentsDoNotRun())
	})
}

// mcpEffectiveTimeout is what PrepareMCP will use: the document's own value,
// then the request settings, then 30 seconds.
func (a *app) mcpEffectiveTimeout(d *requestDocument) int {
	if d.mcpConfig.TimeoutSeconds > 0 {
		return d.mcpConfig.TimeoutSeconds
	}
	settings := a.inheritance(d.composeCollection).InheritSettings(d.settings)
	if settings.Timeout() > 0 {
		return int(settings.Timeout() / time.Second)
	}
	return 30
}

func mcpToolByName(tools []request.MCPTool, name string) *request.MCPTool {
	for i := range tools {
		if tools[i].Name == name {
			return &tools[i]
		}
	}
	return nil
}

func mcpToolNames(tools []request.MCPTool) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		out = append(out, tool.Name)
	}
	return out
}

func (a *app) mcpToolsEditor(t *ui.Theme, d *requestDocument, u *mcpDocument, s mcpSnapshot) {
	toolName := bindField(&d.mcpConfig.Tool)
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Combobox(toolName, collectionValues(func() []string { return mcpToolNames(u.session.snapshot().tools) })).Placeholder(locales.ChooseATool()).Label(locales.McpTool()).
			Style(style.Grow(1), style.MinWidth(0)).Disabled(observeField(&d.composeWaiting).Get)
		a.primaryActionButton("request.mcp-call", locales.CallTool())
	})
	type toolShape struct {
		name  string
		tab   int
		tools int
	}
	ui.DynamicOn(derive(func() toolShape {
		return toolShape{name: d.mcpConfig.Tool, tab: u.toolTab, tools: len(u.session.snapshot().tools)}
	}).Get, func(shape toolShape) {
		tool := mcpToolByName(u.session.snapshot().tools, shape.name)
		if tool == nil {
			uikit.Hint(locales.ConnectAndRefreshTheCatalog())
			return
		}
		description := cmp.Or(tool.Description, tool.Title, locales.NoDescription())
		uikit.Meta(description).Style(style.MaxLines(2))
		if tool.Annotations != "" && tool.Annotations != "null" {
			uikit.Tip(uikit.Meta(tool.Annotations).Style(style.SingleLine(true)), locales.ToolAnnotations())
		}
		tab := bindField(&u.toolTab)
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.SubTabs(tab, "MCP tool", locales.Arguments(), locales.InputSchema())
			ui.Spacer()
			if shape.tab == 0 {
				a.actionButton("request.mcp-fill-args", locales.FillFromSchema())
			}
		})
		if shape.tab == 1 {
			key := tool.Name + "\x00" + tool.InputSchema
			if u.schemaFor != key {
				u.schemaFor = key
				text := tool.InputSchema
				if text == "" {
					text = "This tool has no input schema."
				}
				u.schemaReader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.McpToolInputSchema()}
				u.schemaReader.Buffer.SetLanguage(editor.LanguageNamed("json"))
			}
			requestCodeEditor(u.schemaReader)
			return
		}
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Meta(locales.ArgumentsJsonObjectVariablesSupported()).Style(style.Grow(1), style.SingleLine(true))
		})
		jsonPayload(&d.mcpConfig.ToolArgs, &u.argsEditor, &u.argsFor, locales.McpToolArguments())
		a.wireVariableEditor(u.argsEditor, d.composeCollection)
		a.setVariableDiagnostics(u.argsEditor, d.composeCollection)
	})
}

func mcpResourceOptions(resources []request.MCPResource, templates []request.MCPResourceTemplate) []string {
	out := make([]string, 0, len(resources)+len(templates))
	for _, resource := range resources {
		out = append(out, resource.URI)
	}
	for _, template := range templates {
		out = append(out, template.URITemplate)
	}
	return out
}

func mcpResourceByURI(resources []request.MCPResource, uri string) *request.MCPResource {
	for i := range resources {
		if resources[i].URI == uri {
			return &resources[i]
		}
	}
	return nil
}

func mcpTemplateByURI(templates []request.MCPResourceTemplate, uri string) *request.MCPResourceTemplate {
	for i := range templates {
		if templates[i].URITemplate == uri {
			return &templates[i]
		}
	}
	return nil
}

// resourceShape keys the resource description on the URI and the catalog.
type resourceShape struct {
	uri   string
	count int
}

func (a *app) mcpResourcesEditor(t *ui.Theme, d *requestDocument, u *mcpDocument) {
	uri := bindField(&d.mcpConfig.ResourceURI)
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Combobox(uri, collectionValues(func() []string {
			snapshot := u.session.snapshot()
			return mcpResourceOptions(snapshot.resources, snapshot.templates)
		})).Placeholder("memo://welcome").Label(locales.McpResourceUri()).
			Style(style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(0)).Disabled(observeField(&d.composeWaiting).Get)
		a.actionButton("request.mcp-read", locales.ReadResource())
	})
	ui.DynamicOn(derive(func() resourceShape {
		return resourceShape{uri: d.mcpConfig.ResourceURI, count: len(u.session.snapshot().resources) + len(u.session.snapshot().templates)}
	}).Get, func(shape resourceShape) {
		uri := shape.uri
		snapshot := u.session.snapshot()
		if resource := mcpResourceByURI(snapshot.resources, uri); resource != nil {
			uikit.Meta(cmp.Or(resource.Title, resource.Name, resource.URI) + " · " + cmp.Or(resource.MIMEType, locales.UnknownType())).Style(style.MaxLines(2))
			if resource.Description != "" {
				uikit.Meta(resource.Description).Style(style.MaxLines(2))
			}
		} else if template := mcpTemplateByURI(snapshot.templates, uri); template != nil {
			uikit.Meta(locales.TemplateEditBeforeReading(template.URITemplate)).Style(style.MaxLines(2))
			if template.Description != "" {
				uikit.Meta(template.Description).Style(style.MaxLines(2))
			}
		} else {
			uikit.Hint(locales.ChooseAnAdvertisedResourceOr())
		}
	})
	uikit.Hint(locales.ResourcesReadReturnsTextBlob())
}

func mcpPromptNames(prompts []request.MCPPrompt) []string {
	out := make([]string, 0, len(prompts))
	for _, prompt := range prompts {
		out = append(out, prompt.Name)
	}
	return out
}

func mcpPromptByName(prompts []request.MCPPrompt, name string) *request.MCPPrompt {
	for i := range prompts {
		if prompts[i].Name == name {
			return &prompts[i]
		}
	}
	return nil
}

// promptShape keys the prompt description on the name and the catalog.
type promptShape struct {
	name  string
	count int
}

func (a *app) mcpPromptsEditor(t *ui.Theme, d *requestDocument, u *mcpDocument) {
	promptName := bindField(&d.mcpConfig.Prompt)
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Combobox(promptName, collectionValues(func() []string { return mcpPromptNames(u.session.snapshot().prompts) })).Placeholder(locales.ChooseAPrompt()).Label(locales.McpPrompt()).
			Style(style.Grow(1), style.MinWidth(0)).Disabled(observeField(&d.composeWaiting).Get)
		a.actionButton("request.mcp-prompt", locales.GetPrompt())
	})
	ui.DynamicOn(derive(func() promptShape {
		return promptShape{name: d.mcpConfig.Prompt, count: len(u.session.snapshot().prompts)}
	}).Get, func(shape promptShape) {
		name := shape.name
		prompt := mcpPromptByName(u.session.snapshot().prompts, name)
		if prompt == nil {
			uikit.Hint(locales.ConnectAndRefreshTheCatalog2())
			return
		}
		if prompt.Description != "" {
			uikit.Meta(prompt.Description).Style(style.MaxLines(2))
		}
		if len(prompt.Arguments) > 0 {
			var parts []string
			for _, argument := range prompt.Arguments {
				name := argument.Name
				if argument.Required {
					name += " (required)"
				}
				parts = append(parts, name)
			}
			uikit.Meta(locales.ArgumentsList(strings.Join(parts, ", "))).Style(style.MaxLines(2))
		}
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Meta(locales.ArgumentsJsonObjectStringValues()).Style(style.Grow(1), style.SingleLine(true))
		})
		jsonPayload(&d.mcpConfig.PromptArgs, &u.argsEditor, &u.argsFor, locales.McpPromptArguments())
		a.wireVariableEditor(u.argsEditor, d.composeCollection)
		a.setVariableDiagnostics(u.argsEditor, d.composeCollection)
	})
}

func (a *app) mcpResponse(t *ui.Theme, d *requestDocument) {
	u := d.mcpState()
	tab := bindField(&u.responseTab)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Tabs(tab, "MCP response", locales.Timeline(), locales.Result(), locales.CatalogTab(), locales.Session()).Style(style.Grow(1))
			ui.Show(derive(func() bool { return u.session != nil && u.session.snapshot().busy }).Get, func() {
				a.actionButton("request.mcp-cancel", locales.CancelRequest())
			})
			uikit.Meta(derive(func() string {
				if u.session == nil {
					return stateLabel("Not connected")
				}
				s := u.session.snapshot()
				state := stateLabel(s.state)
				if s.connected && s.server.Name != "" {
					state += " · " + cmp.Or(s.server.Title, s.server.Name)
				}
				if s.progress != "" {
					state += " · " + s.progress
				}
				return state
			}).Get).Style(style.SingleLine(true))
		})
		ui.Show(observeValue(func() bool { return u.session != nil }), func() {
			ui.Show(observeValue(func() bool { return u.problem != "" }).Get, func() {
				uikit.ErrorText(observeField(&u.problem).Get).Style(style.MaxHeight(55), style.Padding(0, t.Space(uikit.SpaceL)))
			})
			ui.Show(derive(func() bool { return u.session != nil && u.session.snapshot().problem != "" }).Get, func() {
				uikit.ErrorText(derive(func() string {
					if u.session == nil {
						return ""
					}
					return u.session.snapshot().problem
				}).Get).Style(style.MaxHeight(55), style.Padding(0, t.Space(uikit.SpaceL)))
			})
			ui.DynamicOn(observeField(&u.responseTab).Get, func(view int) {
				if u.session == nil {
					return
				}
				s := u.session.snapshot()
				switch view {
				case 0:
					a.mcpTimeline(t, u, s)
				case 1:
					a.mcpResult(t, u, s)
				case 2:
					a.mcpCatalog(t, d, u, s)
				case 3:
					a.mcpSessionPane(t, u, s)
				}
			})
		}, func() {
			uikit.EmptyState(locales.NoMcpSessionYet(), locales.ChooseATransportThenConnect(), nil)
		})
	})
}

func (a *app) mcpTimeline(t *ui.Theme, u *mcpDocument, s mcpSnapshot) {
	c := ui.Current()
	query := bindField(&u.query)
	ui.Watch(query.Get, func(value, before string) {
		if value != before {
			changed()
		}
	})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Input(query).Placeholder(locales.SearchKindNameOrPayload()).Label(locales.SearchMcpTimeline()).Style(style.Grow(1), style.MinWidth(0))
		uikit.Meta(derive(func() string {
			if u.session == nil {
				return ""
			}
			snapshot := u.session.snapshot()
			return locales.RetainedPreview2(len(snapshot.events), snapshot.evicted)
		}).Get).Style(style.SingleLine(true))
	})
	// The timeline is read again on every tick; the list and the detail are
	// made anew only when the events or the query change.
	type timelineShape struct {
		generation int
		count      int
		evicted    int
		query      string
	}
	shape := derive(func() timelineShape {
		timeline := timelineShape{generation: int(u.fuzzyGen), query: u.query}
		if u.session != nil {
			snapshot := u.session.snapshot()
			timeline.count, timeline.evicted = len(snapshot.events), snapshot.evicted
		}
		return timeline
	})

	ui.DynamicOn(shape.Get, func(shape timelineShape) {
		if u.session == nil {
			return
		}
		snapshot := u.session.snapshot()
		events, matches := filterMCPEvents(a, u, snapshot.events, u.query)
		if len(events) == 0 {
			uikit.EmptyState(locales.NoMatchingMcpEvents(), locales.ChangeTheSearchOrWait(), nil)
			return
		}
		if u.selected >= len(events) {
			u.selected = len(events) - 1
		}
		selected := ui.NewSignal(u.selected)
		ui.Watch(selected.Get, func(value, before int) {
			if value == before {
				return
			}
			u.selected = value
			changed()
		})
		uikit.Split(bindField(&u.split), func() {
			uikit.DataListIndexed(len(events), func(i int) {
				event := events[i]
				ui.Column().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))).Children(func() {
					label := event.kind + " · " + event.name
					fuzzyListBody(label, matches[event.seq]).Style(style.SingleLine(true))
					uikit.Meta(locales.EventLineSize(event.seq, event.at.Format("15:04:05.000"), event.size)).Style(style.SingleLine(true))
				})
			}).Select(selected).RowLabel(func(i int) string {
				return fmt.Sprintf("MCP event %d %s %s", events[i].seq, events[i].kind, events[i].name)
			}).Style(style.Grow(1))
		}, func() {
			// A selected key the list no longer has comes back as -1: the event
			// went away, and the detail says nothing is selected rather than
			// showing the oldest one left.
			settleEvent(&u.selected, len(events))
			if u.selected < 0 || u.selected >= len(events) {
				return
			}
			event := events[u.selected]
			key := fmt.Sprint(event.seq)
			if u.readerKey != key {
				u.readerKey = key
				u.reader = &editor.State{Buffer: editor.NewBuffer(event.text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.McpEventPayload()}
			}
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Meta(locales.EventLineKind(event.seq, event.kind, event.name, event.at.Format("15:04:05.000"))).Style(style.Grow(1), style.SingleLine(true))
					uikit.SecondaryButton(locales.CopyShownEvent()).OnClick(act(func() {
						c.WriteClipboard(u.reader.Buffer.String())
					}))
				})
				requestCodeEditor(u.reader)
			})
		}).Style(style.Grow(1))
	})
}

func (a *app) mcpResult(t *ui.Theme, u *mcpDocument, s mcpSnapshot) {
	shape := derive(func() resultShape {
		s := u.session.snapshot()
		return resultShape{key: fmt.Sprint(s.resultSeq), decoded: len(u.resultBmp) + len(u.resultErr)}
	})

	ui.DynamicOn(shape.Get, func(shape resultShape) {
		s := u.session.snapshot()
		result := s.result
		if result == nil {
			uikit.EmptyState(locales.NoMcpResultYet(), locales.CallAToolReadA(), nil)
			return
		}
		a.startMCPImageDecode(u, result, shape.key)
		ui.Show(derive(func() bool { return u.session.snapshot().progress != "" }).Get, func() {
			uikit.Meta(derive(func() string { return u.session.snapshot().progress }).Get).Style(style.Padding(0, t.Space(uikit.SpaceL)), style.SingleLine(true))
		})
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Body(result.Kind+" · "+cmp.Or(result.Title, "result")).Style(style.Grow(1), style.SingleLine(true))
			if result.IsError {
				uikit.ErrorText("isError")
			} else {
				uikit.Meta(locales.Ok()).Style(style.SingleLine(true))
			}
			uikit.Meta(locales.ResultSize(int(result.Bytes), len(result.Content))).Style(style.SingleLine(true))
			uikit.SecondaryButton(locales.CopyResult()).OnClick(act(func() {
				ui.Current().WriteClipboard(result.Text)
			}))
		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceL))).Children(func() {
			ui.Column().Selectable().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				if result.Description != "" {
					uikit.Meta(locales.Description()).Style(style.Padding(0, 0, t.Space(uikit.SpaceXS), 0))
					uikit.Body(request.MCPPreview(result.Description, 64<<10))
				}
				for i, block := range result.Content {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						label := block.Kind
						if block.Role != "" {
							label = block.Role + " · " + label
						}
						if block.MIMEType != "" {
							label += " · " + block.MIMEType
						}
						if block.Size > 0 {
							label += fmt.Sprintf(" · %d B", block.Size)
						}
						if block.URI != "" {
							label += " · " + block.URI
						}
						uikit.Meta(label).Style(style.SingleLine(true))
					})
					switch {
					case block.Kind == "image" && i < len(u.resultBmp) && u.resultBmp[i] != nil:
						ui.Image(func() ui.ImageSource { return u.resultBmp[i] }).Style(style.MaxWidth(200), style.MaxHeight(120))
					case block.Kind == "image" || block.Kind == "audio" || block.Kind == "blob":
						if i < len(u.resultErr) && u.resultErr[i] != "" {
							uikit.Hint(locales.CannotDecodeKind(block.Kind, u.resultErr[i]))
						} else if len(block.Data) == 0 {
							uikit.Hint(locales.MediaLimitOmitted(block.Kind))
						} else if block.Kind == "image" && u.imageJob != nil {
							uikit.Hint(locales.DecodingKind(block.Kind))
						} else {
							uikit.Hint(locales.BlockData(block.Kind, len(block.Data)))
							uikit.DataMeta(base64Preview(block.Data))
						}
					case block.Kind == "resource_link":
						uikit.DataBody(cmp.Or(block.Name, block.URI))
						if block.Description != "" {
							uikit.Meta(block.Description)
						}
					default:
						text := request.MCPPreview(block.Text, 64<<10)
						if text == "" {
							text = locales.EmptyPlaceholder()
						}
						uikit.DataBody(text)
					}
				}
				if result.Structured != "" {
					uikit.Meta("structuredContent").Style(style.Padding(0, 0, t.Space(uikit.SpaceXS), 0))
					uikit.DataBody(request.MCPPreview(result.Structured, 64<<10))
				}
				if result.Truncated {
					uikit.Hint(locales.ResultTruncated(request.MCPMaxResultBytes>>20, int(result.Bytes)))
				}
			})
		})
	})
}

// resultShape keys a result's rebuild: the result, and how much of its media
// the decoder has answered.
type resultShape struct {
	key     string
	decoded int
}

func (a *app) mcpCatalog(t *ui.Theme, d *requestDocument, u *mcpDocument, s mcpSnapshot) {
	type catalogShape struct {
		tab                                  int
		tools, resources, templates, prompts int
	}
	shape := derive(func() catalogShape {
		s := u.session.snapshot()
		return catalogShape{tab: u.tab, tools: len(s.tools), resources: len(s.resources), templates: len(s.templates), prompts: len(s.prompts)}
	})

	ui.DynamicOn(shape.Get, func(shape catalogShape) {
		s := u.session.snapshot()
		// The request's own Tools/Resources/Prompts tab is the one navigation:
		// the catalog follows it instead of adding a second segmented control.
		catalog, title := 0, locales.Tools()
		switch shape.tab {
		case mcpTabResources:
			catalog, title = 1, locales.Resources()
		case mcpTabPrompts:
			catalog, title = 2, locales.Prompts()
		}
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Label(title)
			ui.Spacer()
			uikit.Meta(locales.CatalogSummary(len(s.tools), len(s.resources), len(s.templates), len(s.prompts))).Style(style.SingleLine(true))
			a.actionButton("request.mcp-refresh", locales.Refresh())
		})
		selectRow := ui.NewSignal(u.catalogRow)
		ui.Watch(selectRow.Get, func(value, before int) {
			if value == before {
				return
			}
			u.catalogRow = value
			changed()
		})
		switch catalog {
		case 0:
			if len(s.tools) == 0 {
				uikit.EmptyState(locales.NoToolsListed(), locales.TheServerDidNotAdvertise(), nil)
				return
			}
			// A list, not a column of rows: it builds the rows on screen, and
			// the pointer, the keyboard and a screen reader all reach them.
			// A click chooses the tool, as a picker's row does; Enter and a
			// double click are the list's own activation.
			chooseTool := func(i int) {
				d.mcpConfig.Tool = s.tools[i].Name
				u.tab, u.toolTab, u.problem = mcpTabTools, 0, ""
				changed()
			}
			list := uikit.DataListIndexed(len(s.tools), func(i int) {
				tool := s.tools[i]
				row := ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
				row.OnClick(func() { selectRow.Set(i); chooseTool(i) })
				row.Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						uikit.Body(cmp.Or(tool.Title, tool.Name))
						if tool.Description != "" {
							uikit.Meta(tool.Description).Style(style.MaxLines(2))
						}
					})
					uikit.Meta(tool.Name).Style(style.SingleLine(true))
				})
			}).Select(selectRow).RowStyle(style.Hover(style.Background(uikit.P.MutedHover))).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceM)))
			list.Label(locales.Tools())
			list.OnActivate(chooseTool)
		case 1:
			if len(s.resources) == 0 && len(s.templates) == 0 {
				uikit.EmptyState(locales.NoResourcesListed(), locales.TheServerDidNotAdvertise2(), nil)
				return
			}
			chooseResource := func(i int) {
				if i < len(s.resources) {
					d.mcpConfig.ResourceURI = s.resources[i].URI
				} else {
					d.mcpConfig.ResourceURI = s.templates[max(0, i-len(s.resources))].URITemplate
				}
				u.tab, u.problem = mcpTabResources, ""
				changed()
			}
			list := uikit.DataListIndexed(len(s.resources)+len(s.templates), func(i int) {
				title, note, kind := "", "", ""
				if i < len(s.resources) {
					resource := s.resources[i]
					title, note, kind = cmp.Or(resource.Title, resource.Name, resource.URI), resource.URI+" · "+cmp.Or(resource.MIMEType, locales.UnknownType()), "resource"
				} else {
					template := s.templates[i-len(s.resources)]
					title, note, kind = cmp.Or(template.Title, template.Name, template.URITemplate), template.URITemplate+" · "+cmp.Or(template.MIMEType, locales.UnknownType()), "template"
				}
				row := ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
				row.OnClick(func() { selectRow.Set(i); chooseResource(i) })
				row.Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						uikit.Body(title)
						uikit.Meta(note).Style(style.SingleLine(true))
					})
					uikit.Meta(kind).Style(style.SingleLine(true))
				})
			}).Select(selectRow).RowStyle(style.Hover(style.Background(uikit.P.MutedHover))).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceM)))
			list.Label(locales.Resources())
			list.OnActivate(chooseResource)
		case 2:
			if len(s.prompts) == 0 {
				uikit.EmptyState(locales.NoPromptsListed(), locales.TheServerDidNotAdvertise3(), nil)
				return
			}
			choosePrompt := func(i int) {
				d.mcpConfig.Prompt = s.prompts[i].Name
				u.tab, u.problem = mcpTabPrompts, ""
				changed()
			}
			list := uikit.DataListIndexed(len(s.prompts), func(i int) {
				prompt := s.prompts[i]
				row := ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
				row.OnClick(func() { selectRow.Set(i); choosePrompt(i) })
				row.Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						uikit.Body(cmp.Or(prompt.Title, prompt.Name))
						if prompt.Description != "" {
							uikit.Meta(prompt.Description).Style(style.MaxLines(2))
						}
					})
					uikit.Meta(prompt.Name).Style(style.SingleLine(true))
				})
			}).Select(selectRow).RowStyle(style.Hover(style.Background(uikit.P.MutedHover))).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceM)))
			list.Label(locales.Prompts())
			list.OnActivate(choosePrompt)
		}
	})
}

func (a *app) mcpSessionPane(t *ui.Theme, u *mcpDocument, s mcpSnapshot) {
	type sessionShape struct {
		server, version, instructions string
		capabilities                  int
		state                         string
	}
	shape := derive(func() sessionShape {
		s := u.session.snapshot()
		return sessionShape{server: s.server.Name, version: s.server.Version, instructions: s.server.Instructions, capabilities: len(s.server.Capabilities), state: s.state}
	})

	ui.DynamicOn(shape.Get, func(shape sessionShape) {
		s := u.session.snapshot()
		info := s.connection
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceL))).Children(func() {
			ui.Column().Selectable().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				server := cmp.Or(s.server.Title, s.server.Name, locales.McpServer())
				uikit.Body(server + " " + s.server.Version).Style(style.FontWeight(style.Weight(500)))
				uikit.Meta(locales.McpVersion(cmp.Or(s.server.ProtocolVersion, locales.UnknownLower()), info.Transport)).Style(style.SingleLine(true))
				if info.Endpoint != "" {
					uikit.Meta(locales.EndpointValue(info.Endpoint)).Style(style.SingleLine(true))
				}
				if info.Command != "" {
					uikit.Meta(locales.McpCommandSummary(info.Command, info.ArgsCount, info.EnvCount)).Style(style.MaxLines(2))
				}
				var settings []string
				settings = append(settings, "timeout "+cmp.Or(info.Timeout, "none"))
				if info.Insecure {
					settings = append(settings, "certificate verification off")
				} else {
					settings = append(settings, "certificates verified")
				}
				if info.Proxied {
					settings = append(settings, "through capture proxy")
				}
				uikit.Meta(strings.Join(settings, " · ")).Style(style.MaxLines(2))
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Meta(locales.Capabilities()).Style(style.Grow(1))
					uikit.SecondaryButton(locales.CopyCapabilities()).OnClick(act(func() {
						ui.Current().WriteClipboard(s.server.Capabilities)
					}))
				})
				uikit.DataBody(s.server.Capabilities)
				if s.server.Instructions != "" {
					uikit.Meta(locales.ServerInstructions()).Style(style.Padding(t.Space(uikit.SpaceM), 0, 0, 0))
					uikit.Body(s.server.Instructions)
				}
			})
		})
	})
}

// startMCPImageDecode checks dimensions and decodes media off the UI thread.
// The result is cached by result sequence; a result that changes while a job
// runs starts a new job and discards the old one.
func (a *app) startMCPImageDecode(u *mcpDocument, result *request.MCPResult, key string) {
	if u.resultFor == key {
		return
	}
	u.resultFor, u.resultBmp, u.resultErr, u.imageJob = key, nil, nil, nil
	var indexes []int
	for i, block := range result.Content {
		if len(block.Data) == 0 || block.Kind != "image" && !(block.Kind == "resource" && strings.HasPrefix(block.MIMEType, "image/")) {
			continue
		}
		indexes = append(indexes, i)
	}
	if len(indexes) == 0 {
		return
	}
	job := &mcpImageJob{key: key, answers: make(chan mcpImageResult, 1)}
	u.imageJob = job
	go guarded(func() {
		decoded := mcpImageResult{key: key, bmp: make([]*ui.Bitmap, len(result.Content)), err: make([]string, len(result.Content))}
		pixels := 0
		for _, i := range indexes {
			block := result.Content[i]
			width, height, err := mcpImageDimensions(block.Data)
			if err != nil {
				decoded.err[i] = err.Error()
				continue
			}
			if width <= 0 || height <= 0 || width > mcpMaxResultPixels/height ||
				width*height > mcpMaxImagePixels || pixels+width*height > mcpMaxResultPixels {
				decoded.err[i] = fmt.Sprintf("image is %d×%d; the limit is %d megapixels per image and %d total", width, height, mcpMaxImagePixels>>20, mcpMaxResultPixels>>20)
				continue
			}
			pixels += width * height
			bmp, err := ui.DecodeBitmap(block.Data)
			if err != nil {
				decoded.err[i] = err.Error()
			} else {
				decoded.bmp[i] = bmp
			}
		}
		job.answers <- decoded
		a.workerReady(mcpReady)
	})
}

func mcpImageDimensions(data []byte) (int, int, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}
	return config.Width, config.Height, nil
}

func base64Preview(data []byte) string {
	const limit = 48 << 10
	text := strings.TrimRight(base64.StdEncoding.EncodeToString(data[:min(len(data), limit)]), "=")
	if len(data) > limit {
		return text + locales.BytesNotShown(len(data)-limit)
	}
	return text
}
