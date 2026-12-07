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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type mcpDocument struct {
	session *mcpSession
	// recorded is the session whose summary History already holds.
	recorded     *mcpSession
	tab          int
	responseTab  int
	catalog      ui.ListState // the catalog's rows, built as they come into view
	catalogRow   int          // the row the pointer picked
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
	list         ui.ListState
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
	u.session = openMCPSession(plan, r, in, vars, a.invalidate)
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

func (a *app) mcpEditor(t *ui.Theme, d *requestDocument) {
	u := d.mcpState()
	s := u.session.snapshot()
	width := a.editorPaneWidthAt(&a.editorReqPane, draftPercent)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		protocolTabRow(&u.tab, locales.McpEditorTabPrefix(), []string{
			locales.Connection(), locales.Tools(), locales.Resources(), locales.Prompts(), locales.RequestHeadersLabel(), locales.Auth(),
		}, width)
		if u.problem != "" {
			uikit.ErrorText(u.problem).MaxHeight(55).Padding(0, t.Space(uikit.SpaceL))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.catalogNotice != "" && !s.busy {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				uikit.Meta(s.catalogNotice).Grow(1).SingleLine()
				a.actionButton("request.mcp-refresh", locales.Refresh())
			})
		}
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch u.tab {
			case mcpTabConnection:
				a.mcpConnectionEditor(t, d, s)
			case mcpTabTools:
				a.mcpToolsEditor(t, d, u, s)
			case mcpTabResources:
				a.mcpResourcesEditor(t, d, s)
			case mcpTabPrompts:
				a.mcpPromptsEditor(t, d, u, s)
			case mcpTabHeaders:
				if d.mcpConfig.Transport == request.MCPTransportStdio {
					uikit.Hint(locales.StdioMcpServersReceiveCredentials())
					return
				}
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.headerEditor(d, t) })
			case mcpTabAuth:
				if d.mcpConfig.Transport == request.MCPTransportStdio {
					uikit.Hint(locales.StdioMcpServersReceiveCredentials2())
					return
				}
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Disabled(d.composeWaiting).Children(func() { a.authEditor(d, t) })
			}
		})
	})
}

func (a *app) mcpConnectionEditor(t *ui.Theme, d *requestDocument, s mcpSnapshot) {
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceXS))).Disabled(d.composeWaiting).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
			uikit.Select(&d.mcpConfig.Transport, []string{request.MCPTransportStreamableHTTP, request.MCPTransportSSE, request.MCPTransportStdio}).
				Label(locales.McpTransport()).Width(190)
			timeout := strconv.Itoa(a.mcpEffectiveTimeout(d))
			uikit.Tip(uikit.Select(&timeout, []string{"10", "30", "60", "300", "3600"}).Label(locales.McpTimeoutSeconds()).Width(96),
				locales.ConnectAndEachRequestUse()).OnChange(func() {
				d.mcpConfig.TimeoutSeconds, _ = strconv.Atoi(timeout)
			})
		})
		version := cmp.Or(d.mcpConfig.ProtocolVersion, "auto")
		uikit.Tip(uikit.Select(&version, []string{"auto", "2025-06-18", "2025-11-25", "2026-07-28"}).Label(locales.McpProtocolVersion()).Width(180),
			locales.AutoNegotiatesTheLatestVersion()).OnChange(func() {
			d.mcpConfig.ProtocolVersion = version
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.mcpConfig.Transport == request.MCPTransportStdio {
			a.variableInput("mcp-command", &d.mcpConfig.Command, locales.Command(), d.composeCollection).
				Placeholder("/path/to/mcp-server").Style(style.Font(uikit.FontMono))
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				uikit.Meta(locales.ArgumentsOnePerLineVariables()).Grow(1)
			})
			a.variableTextArea("mcp-args", &d.mcpConfig.Args, locales.CommandArguments(), d.composeCollection).Style(style.Height(64), style.Font(uikit.FontMono))
			a.variableInput("mcp-dir", &d.mcpConfig.WorkingDir, locales.WorkingDirectory(), d.composeCollection).
				Placeholder(locales.OptionalTheAppSDirectory()).Style(style.Font(uikit.FontMono))
			uikit.Meta(locales.EnvironmentValuesMayUseVariables()).Padding(0, t.Space(uikit.SpaceXS))
			a.requestFieldsEditor(&d.mcpConfig.Env, fieldsOptions{secret: true, collection: d.composeCollection, key: "mcp-env"}, locales.EnvironmentVariable())
			uikit.Hint(locales.TheCommandStartsOnlyWhen())
		} else {
			uikit.Hint(locales.TheAddressBarIsThe())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				verify := a.inheritance(d.composeCollection).InheritSettings(d.settings).Verifies()
				if uikit.Switch(&verify).Label(locales.VerifyTlsCertificate()).Changed() {
					d.setVerify(verify)
				}
				uikit.Meta(locales.SystemRootsPlusSettingsCertificates()).Grow(1).SingleLine()
			})
			if !a.inheritance(d.composeCollection).InheritSettings(d.settings).Verifies() {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(t.Warning.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusControl), style.Background(t.Warning.Alpha(0.12)), style.Align(style.Start)).Children(func() {
					// TODO(mygo 1.0): .TextColor(t.Warning) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(warningIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.Warning))
					uikit.Caption(locales.CertificateVerificationIsOffThis2()).TextColor(t.Warning).Grow(1)
				})
			}
			if s.connected {
				uikit.Meta(locales.ConnectedTo(s.connection.Endpoint)).Padding(0, t.Space(uikit.SpaceXS)).SingleLine()
			}
		}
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
	tool := mcpToolByName(s.tools, d.mcpConfig.Tool)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Combobox(&d.mcpConfig.Tool, mcpToolNames(s.tools)).Label(locales.McpTool()).Placeholder(locales.ChooseATool()).
			Grow(1).MinWidth(0).Disabled(d.composeWaiting)
		a.primaryActionButton("request.mcp-call", locales.CallTool())
	})
	if tool == nil {
		uikit.Hint(locales.ConnectAndRefreshTheCatalog())
		return
	}
	description := cmp.Or(tool.Description, tool.Title, locales.NoDescription())
	uikit.Meta(description).MaxLines(2)
	if tool.Annotations != "" && tool.Annotations != "null" {
		uikit.Tip(uikit.Meta(tool.Annotations).SingleLine(), locales.ToolAnnotations())
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.SubTabs(&u.toolTab, "MCP tool", locales.Arguments(), locales.InputSchema())
		ui.Spacer()
		if u.toolTab == 0 {
			a.actionButton("request.mcp-fill-args", locales.FillFromSchema())
		}
	})
	if u.toolTab == 1 {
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
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Meta(locales.ArgumentsJsonObjectVariablesSupported()).Grow(1).SingleLine()
	})
	authoredText(&d.mcpConfig.ToolArgs, &u.argsEditor, &u.argsFor, locales.McpToolArguments(), "json")
	a.wireVariableEditor(u.argsEditor, d.composeCollection)
	a.setVariableDiagnostics(u.argsEditor, d.mcpConfig.ToolArgs, d.composeCollection)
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

func (a *app) mcpResourcesEditor(t *ui.Theme, d *requestDocument, s mcpSnapshot) {
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Combobox(&d.mcpConfig.ResourceURI, mcpResourceOptions(s.resources, s.templates)).Label(locales.McpResourceUri()).
			Placeholder("memo://welcome").Grow(1).MinWidth(0).Font(uikit.FontMono).Disabled(d.composeWaiting)
		a.actionButton("request.mcp-read", locales.ReadResource())
	})
	if resource := mcpResourceByURI(s.resources, d.mcpConfig.ResourceURI); resource != nil {
		uikit.Meta(cmp.Or(resource.Title, resource.Name, resource.URI) + " · " + cmp.Or(resource.MIMEType, locales.UnknownType())).MaxLines(2)
		if resource.Description != "" {
			uikit.Meta(resource.Description).MaxLines(2)
		}
	} else if template := mcpTemplateByURI(s.templates, d.mcpConfig.ResourceURI); template != nil {
		uikit.Meta(locales.TemplateEditBeforeReading(template.URITemplate)).MaxLines(2)
		if template.Description != "" {
			uikit.Meta(template.Description).MaxLines(2)
		}
	} else {
		uikit.Hint(locales.ChooseAnAdvertisedResourceOr())
	}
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

func (a *app) mcpPromptsEditor(t *ui.Theme, d *requestDocument, u *mcpDocument, s mcpSnapshot) {
	prompt := mcpPromptByName(s.prompts, d.mcpConfig.Prompt)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Combobox(&d.mcpConfig.Prompt, mcpPromptNames(s.prompts)).Label(locales.McpPrompt()).Placeholder(locales.ChooseAPrompt()).
			Grow(1).MinWidth(0).Disabled(d.composeWaiting)
		a.actionButton("request.mcp-prompt", locales.GetPrompt())
	})
	if prompt == nil {
		uikit.Hint(locales.ConnectAndRefreshTheCatalog2())
		return
	}
	if prompt.Description != "" {
		uikit.Meta(prompt.Description).MaxLines(2)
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
		uikit.Meta(locales.ArgumentsList(strings.Join(parts, ", "))).MaxLines(2)
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Meta(locales.ArgumentsJsonObjectStringValues()).Grow(1).SingleLine()
	})
	authoredText(&d.mcpConfig.PromptArgs, &u.argsEditor, &u.argsFor, locales.McpPromptArguments(), "json")
	a.wireVariableEditor(u.argsEditor, d.composeCollection)
	a.setVariableDiagnostics(u.argsEditor, d.mcpConfig.PromptArgs, d.composeCollection)
}

func (a *app) mcpResponse(t *ui.Theme, d *requestDocument) {
	u := d.mcpState()
	s := u.session.snapshot()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			uikit.Tabs(&u.responseTab, "MCP response", locales.Timeline(), locales.Result(), locales.CatalogTab(), locales.Session()).Grow(1)
			if s.busy {
				a.actionButton("request.mcp-cancel", locales.CancelRequest())
			}
			state := stateLabel(s.state)
			if s.connected && s.server.Name != "" {
				state += " · " + cmp.Or(s.server.Title, s.server.Name)
			}
			if s.progress != "" {
				state += " · " + s.progress
			}
			uikit.Meta(state).SingleLine()
		})
		if u.session == nil {
			uikit.EmptyState(locales.NoMcpSessionYet(), locales.ChooseATransportThenConnect(), nil)
			return
		}
		if u.problem != "" {
			uikit.ErrorText(u.problem).MaxHeight(55).Padding(0, t.Space(uikit.SpaceL))
		}
		if s.problem != "" {
			uikit.ErrorText(s.problem).MaxHeight(55).Padding(0, t.Space(uikit.SpaceL))
		}
		switch u.responseTab {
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
}

func (a *app) mcpTimeline(t *ui.Theme, u *mcpDocument, s mcpSnapshot) {
	c := ui.Current()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Input(&u.query).Label(locales.SearchMcpTimeline()).Placeholder(locales.SearchKindNameOrPayload()).Grow(1).MinWidth(0)
		uikit.Meta(locales.RetainedPreview2(len(s.events), s.evicted)).SingleLine()
	})
	events, matches := filterMCPEvents(a, u, s.events, u.query)
	if len(events) == 0 {
		uikit.EmptyState(locales.NoMatchingMcpEvents(), locales.ChangeTheSearchOrWait(), nil)
		return
	}
	uikit.Split(&u.split, func() {
		u.list.Selected = &u.selected
		u.list.Key = func(i int) any { return events[i].seq }
		u.list.Label = func(i int) string {
			return fmt.Sprintf("MCP event %d %s %s", events[i].seq, events[i].kind, events[i].name)
		}
		uikit.DataListIndexed(&u.list, len(events), func(i int) {
			event := events[i]
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))).Children(func() {
				label := event.kind + " · " + event.name
				fuzzyListBody(label, matches[event.seq]).Style(style.SingleLine(true))
				uikit.Meta(locales.EventLineSize(event.seq, event.at.Format("15:04:05.000"), event.size)).SingleLine()
			})
		}).Grow(1)
	}, func() {
		// A selected key the list no longer has comes back as -1: the event
		// went away, and the detail says nothing is selected rather than
		// showing the oldest one left.
		settleEvent(&u.selected, len(events))
		event := events[u.selected]
		key := fmt.Sprint(event.seq)
		if u.readerKey != key {
			u.readerKey = key
			u.reader = &editor.State{Buffer: editor.NewBuffer(event.text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.McpEventPayload()}
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.Meta(locales.EventLineKind(event.seq, event.kind, event.name, event.at.Format("15:04:05.000"))).Grow(1).SingleLine()
				uikit.SecondaryButton(locales.CopyShownEvent()).OnClick(func() {
					// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
					c.Services().WriteClipboard(u.reader.Buffer.String())
				})
			})
			requestCodeEditor(u.reader)
		})
	}).Grow(1)
}

func (a *app) mcpResult(t *ui.Theme, u *mcpDocument, s mcpSnapshot) {
	c := ui.Current()
	if s.result == nil {
		uikit.EmptyState(locales.NoMcpResultYet(), locales.CallAToolReadA(), nil)
		return
	}
	result := s.result
	key := fmt.Sprint(s.resultSeq)
	a.startMCPImageDecode(u, result, key)
	if s.progress != "" {
		uikit.Meta(locales.ProgressNamed(s.progress)).Padding(0, t.Space(uikit.SpaceL)).SingleLine()
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Body(result.Kind + " · " + cmp.Or(result.Title, "result")).Grow(1).SingleLine()
		if result.IsError {
			uikit.ErrorText("isError")
		} else {
			uikit.Meta(locales.Ok()).SingleLine()
		}
		uikit.Meta(locales.ResultSize(int(result.Bytes), len(result.Content))).SingleLine()
		uikit.SecondaryButton(locales.CopyResult()).OnClick(func() {
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			c.Services().WriteClipboard(result.Text)
		})
	})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceL))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Selectable().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			if result.Description != "" {
				uikit.Meta(locales.Description()).Padding(0, 0, t.Space(uikit.SpaceXS), 0)
				uikit.Body(request.MCPPreview(result.Description, 64<<10))
			}
			for i, block := range result.Content {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
					uikit.Meta(label).SingleLine()
				})
				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch {
				case block.Kind == "image" && i < len(u.resultBmp) && u.resultBmp[i] != nil:
					ui.Image(u.resultBmp[i]).Style(style.MaxWidth(200), style.MaxHeight(120))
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
				uikit.Meta("structuredContent").Padding(0, 0, t.Space(uikit.SpaceXS), 0)
				uikit.DataBody(request.MCPPreview(result.Structured, 64<<10))
			}
			if result.Truncated {
				uikit.Hint(locales.ResultTruncated(request.MCPMaxResultBytes>>20, int(result.Bytes)))
			}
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
		a.invalidate()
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

func (a *app) mcpCatalog(t *ui.Theme, d *requestDocument, u *mcpDocument, s mcpSnapshot) {
	// The request's own Tools/Resources/Prompts tab is the one navigation:
	// the catalog follows it instead of adding a second segmented control.
	catalog, title := 0, locales.Tools()
	switch u.tab {
	case mcpTabResources:
		catalog, title = 1, locales.Resources()
	case mcpTabPrompts:
		catalog, title = 2, locales.Prompts()
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Label(title)
		ui.Spacer()
		uikit.Meta(locales.CatalogSummary(len(s.tools), len(s.resources), len(s.templates), len(s.prompts))).SingleLine()
		a.actionButton("request.mcp-refresh", locales.Refresh())
	})
	switch catalog {
	case 0:
		if len(s.tools) == 0 {
			uikit.EmptyState(locales.NoToolsListed(), locales.TheServerDidNotAdvertise(), nil)
			return
		}
		// A list, not a column of rows: it builds the rows on screen, and the
		// pointer, the keyboard and a screen reader all reach them.
		u.catalog.Selected = &u.catalogRow
		clicked := false
		uikit.DataList(&u.catalog, len(s.tools), func(row ui.ListRow) {
			c := row.Context
			tool := s.tools[row.Index]
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			r := ui.Row(c).Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			if row.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				r.Background(t.SurfaceHover)
			}
			r.Children(func() {
				ui.Column(c).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					uikit.Body(c, cmp.Or(tool.Title, tool.Name))
					if tool.Description != "" {
						uikit.Meta(c, tool.Description).MaxLines(2)
					}
				})
				uikit.Meta(c, tool.Name).SingleLine()
			})
			// TODO(mygo 1.0): RowClicked() is gone: use the collection's OnActivate or a row's OnClick
			clicked = clicked || r.RowClicked()
		}).Label(locales.Tools()).Grow(1).MinHeight(0).Padding(0, t.Space(uikit.SpaceM))
		if clicked {
			tool := s.tools[max(0, min(u.catalogRow, len(s.tools)-1))]
			d.mcpConfig.Tool = tool.Name
			u.tab, u.toolTab, u.problem = mcpTabTools, 0, ""
		}
	case 1:
		if len(s.resources) == 0 && len(s.templates) == 0 {
			uikit.EmptyState(locales.NoResourcesListed(), locales.TheServerDidNotAdvertise2(), nil)
			return
		}
		u.catalog.Selected = &u.catalogRow
		clicked := false
		uikit.DataList(&u.catalog, len(s.resources)+len(s.templates), func(row ui.ListRow) {
			c := row.Context
			title, note, kind := "", "", ""
			if row.Index < len(s.resources) {
				resource := s.resources[row.Index]
				title, note, kind = cmp.Or(resource.Title, resource.Name, resource.URI), resource.URI+" · "+cmp.Or(resource.MIMEType, locales.UnknownType()), "resource"
			} else {
				template := s.templates[row.Index-len(s.resources)]
				title, note, kind = cmp.Or(template.Title, template.Name, template.URITemplate), template.URITemplate+" · "+cmp.Or(template.MIMEType, locales.UnknownType()), "template"
			}
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			r := ui.Row(c).Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			if row.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				r.Background(t.SurfaceHover)
			}
			r.Children(func() {
				ui.Column(c).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					uikit.Body(c, title)
					uikit.Meta(c, note).SingleLine()
				})
				uikit.Meta(c, kind).SingleLine()
			})
			// TODO(mygo 1.0): RowClicked() is gone: use the collection's OnActivate or a row's OnClick
			clicked = clicked || r.RowClicked()
		}).Label(locales.Resources()).Grow(1).MinHeight(0).Padding(0, t.Space(uikit.SpaceM))
		if clicked {
			if u.catalogRow < len(s.resources) {
				d.mcpConfig.ResourceURI = s.resources[u.catalogRow].URI
			} else {
				d.mcpConfig.ResourceURI = s.templates[max(0, u.catalogRow-len(s.resources))].URITemplate
			}
			u.tab, u.problem = mcpTabResources, ""
		}
	case 2:
		if len(s.prompts) == 0 {
			uikit.EmptyState(locales.NoPromptsListed(), locales.TheServerDidNotAdvertise3(), nil)
			return
		}
		u.catalog.Selected = &u.catalogRow
		clicked := false
		uikit.DataList(&u.catalog, len(s.prompts), func(row ui.ListRow) {
			c := row.Context
			prompt := s.prompts[row.Index]
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			r := ui.Row(c).Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusControl))
			if row.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				r.Background(t.SurfaceHover)
			}
			r.Children(func() {
				ui.Column(c).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					uikit.Body(c, cmp.Or(prompt.Title, prompt.Name))
					if prompt.Description != "" {
						uikit.Meta(c, prompt.Description).MaxLines(2)
					}
				})
				uikit.Meta(c, prompt.Name).SingleLine()
			})
			// TODO(mygo 1.0): RowClicked() is gone: use the collection's OnActivate or a row's OnClick
			clicked = clicked || r.RowClicked()
		}).Label(locales.Prompts()).Grow(1).MinHeight(0).Padding(0, t.Space(uikit.SpaceM))
		if clicked {
			d.mcpConfig.Prompt = s.prompts[max(0, min(u.catalogRow, len(s.prompts)-1))].Name
			u.tab, u.problem = mcpTabPrompts, ""
		}
	}
}

func (a *app) mcpSessionPane(t *ui.Theme, u *mcpDocument, s mcpSnapshot) {
	c := ui.Current()
	info := s.connection
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceL))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Selectable().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			server := cmp.Or(s.server.Title, s.server.Name, locales.McpServer())
			uikit.Body(server + " " + s.server.Version).FontWeight(500)
			uikit.Meta(locales.McpVersion(cmp.Or(s.server.ProtocolVersion, locales.UnknownLower()), info.Transport)).SingleLine()
			if info.Endpoint != "" {
				uikit.Meta(locales.EndpointValue(info.Endpoint)).SingleLine()
			}
			if info.Command != "" {
				uikit.Meta(locales.McpCommandSummary(info.Command, info.ArgsCount, info.EnvCount)).MaxLines(2)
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
			uikit.Meta(strings.Join(settings, " · ")).MaxLines(2)
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				uikit.Meta(locales.Capabilities()).Grow(1)
				uikit.SecondaryButton(locales.CopyCapabilities()).OnClick(func() {
					// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
					c.Services().WriteClipboard(s.server.Capabilities)
				})
			})
			uikit.DataBody(s.server.Capabilities)
			if s.server.Instructions != "" {
				uikit.Meta(locales.ServerInstructions()).Padding(t.Space(uikit.SpaceM), 0, 0, 0)
				uikit.Body(s.server.Instructions)
			}
		})
	})
}
