package app

import (
	"cmp"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/openapi"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

var apiIcon = lucide.FileCode()

type apiDocument struct {
	spec       apiSpec
	saved      *apiSpec
	code       *editor.State
	checked    string
	parsed     *openapi3.T
	lint       []openapi.Issue
	name       string
	problem    string
	tab        int
	endpoint   string
	detailTab  int
	details    *editor.State
	detailsFor string
	sync       apiSyncState
}

func (d *apiDocument) title() string {
	return cmp.Or(d.name, locales.UntitledApi())
}

func (d *apiDocument) dirty() bool { return d.saved == nil || d.code.Buffer.Modified() }

func (d *apiDocument) validate() bool {
	// Validation and diagnostics use the LF view. Save and export use the
	// original source even when only its line endings have changed.
	d.checked = d.code.Buffer.String()
	d.parsed = nil
	d.problem = ""
	d.details = nil
	if jsontext.Value(d.checked).IsValid() {
		d.code.Buffer.SetLanguage(editor.LanguageNamed("json"))
	} else {
		d.code.Buffer.SetLanguage(editor.LanguageNamed("yaml"))
	}
	doc, lint, err := parseOpenAPIAt(d.spec.Path, d.checked)
	if err != nil {
		d.problem = err.Error()
		return false
	}
	d.parsed, d.lint = doc, lint
	d.name = doc.Info.Title
	return true
}

// loadSavedAPIs shows the specs saved at apisPath. Drafts with unsaved changes
// stay as they are, and a saved spec under the same ID is not shown twice.
func (a *app) loadSavedAPIs() {
	if a.apisPath == "" {
		return
	}
	specs, err := loadAPIs(a.file(a.apisPath))
	if err != nil {
		a.fail(locales.Apis(), err)
		return
	}
	var kept []*apiDocument
	for _, d := range a.apis {
		if d.dirty() {
			kept = append(kept, d)
		}
	}
	choice := a.apiChoice
	a.apis = kept
	for _, spec := range specs {
		if !slices.ContainsFunc(kept, func(d *apiDocument) bool { return d.spec.ID == spec.ID }) {
			a.addAPI(spec, true)
		}
	}
	if slices.ContainsFunc(a.apis, func(d *apiDocument) bool { return d.spec.ID == choice }) {
		a.apiChoice = choice
	}
}

func (a *app) apiForID(id string) *apiDocument {
	for _, d := range a.apis {
		if d.spec.ID == id {
			return d
		}
	}
	return nil
}

func (a *app) activeAPI() *apiDocument { return a.apiForID(a.apiChoice) }

func (a *app) addAPI(spec apiSpec, saved bool) {
	if spec.ID == "" {
		spec.ID = rand.Text()
	}
	d := &apiDocument{spec: spec, code: &editor.State{Buffer: editor.NewBuffer(spec.Source), Label: locales.OpenapiSource(), NoScrollPastEnd: true}}
	if saved {
		d.saved = new(spec)
		d.code.Buffer.MarkSaved()
	}
	if !d.validate() {
		d.tab = 1
	}
	a.apis = append(a.apis, d)
	a.apiChoice = spec.ID
}

func (a *app) newAPI() {
	a.addAPI(apiSpec{Source: "{\n  \"openapi\": \"3.0.3\",\n  \"info\": {\"title\": \"Untitled API\", \"version\": \"1.0.0\"},\n  \"paths\": {}\n}\n"}, false)
	a.openAPITab(a.apiChoice)
	a.activeAPI().tab = 1
}

func (a *app) saveAPI(d *apiDocument) {
	if !d.validate() {
		a.warn(locales.OpenapiValidationFailedNothingWas())
		return
	}
	next := d.spec
	next.Source = documentText(d.code.Buffer)
	var list []apiSpec
	for _, other := range a.apis {
		if other == d {
			list = append(list, next)
		} else if other.saved != nil {
			list = append(list, *other.saved)
		}
	}
	if a.apisPath == "" {
		a.warn(locales.ApisNoLocalStoragePath())
		return
	}
	if err := saveAPIs(a.file(a.apisPath), list); err != nil {
		a.fail(locales.SaveApi(), err)
		return
	}
	d.spec = next
	d.saved = new(next)
	d.code.Buffer.MarkSaved()
	a.done(locales.ApiSaved(d.title()))
}

// apiActions are an API contract row's: opening it, validating and saving the
// source, syncing with its collection, and exporting the contract or creating
// a collection from it. The last two need a valid source, as the API screen's
// buttons do.
func (a *app) apiActions(d *apiDocument) []action {
	valid := d.code.Buffer.String() == d.checked && d.parsed != nil
	actions := []action{
		do("api.open", locales.Open(), func() { a.openAPITab(d.spec.ID) }).in("open"),
		do("api.validate", locales.Validate(), func() { d.validate() }).in("edit"),
		do("api.save", locales.SaveApi(), func() { a.saveAPI(d) }).in("edit"),
	}
	if d.spec.Collection != "" {
		actions = append(actions, do("api.sync", locales.Sync(), func() { a.openAPISync(d) }).
			when(valid, locales.UnvalidatedChangesValidateBeforeUsing()).in("edit"))
	}
	return append(actions,
		do("api.export", locales.ExportOpenapi(), func() { a.exportOpenAPI(d) }).
			when(valid, locales.UnvalidatedChangesValidateBeforeUsing()).in("copy"),
		do("api.create-collection", locales.CreateCollectionFromOpenapi(), func() {
			a.importOpenAPICollection(d.parsed, d.title(), nil, "")
		}).when(valid, locales.UnvalidatedChangesValidateBeforeUsing()).in("save"))
}

func (a *app) apiView(t *ui.Theme) {
	d := a.activeAPI()
	if d == nil {
		uikit.EmptyState(locales.FromTrafficToAnApi(), locales.SaveCapturedRequestsInA(), func() {
			uikit.Hint(locales.OrCreateOrImportA())
			uikit.SecondaryButton(locales.CreateApi()).OnClick(act(a.newAPI))
		})
		return
	}
	// The source is an editor, which types without ticking the model: every
	// edit asks for a tick, so the status and the actions follow the text.
	if d.code.OnInput == nil {
		d.code.OnInput = func(editor.InputEvent) bool {
			ui.Current().Post(changed)
			return false
		}
	}
	state := func() (current, valid bool) {
		current = d.code.Buffer.String() == d.checked
		valid = current && d.parsed != nil
		return current, valid
	}
	ui.Column().Key(d.spec.ID).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Height(uikit.HeightTabs), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			uikit.Body(derive(func() string { return d.title() }).Get).Style(s.FontWeight(500), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			uikit.SecondaryButton(locales.Validate()).OnClick(act(func() { d.validate() }))
			if d.spec.Collection != "" {
				uikit.SecondaryButton(locales.Sync()).OnClick(act(func() { a.openAPISync(d) }))
			}
			uikit.SecondaryButton(locales.Export()).Label(locales.ExportOpenapi()).
				Disabled(derive(func() bool { _, valid := state(); return !valid }).Get).
				OnClick(act(func() { a.exportOpenAPI(d) }))
			uikit.SecondaryButton(locales.CreateCollection2()).Label(locales.CreateCollectionFromOpenapi()).
				Disabled(derive(func() bool { _, valid := state(); return !valid }).Get).
				OnClick(act(func() { a.importOpenAPICollection(d.parsed, d.title(), nil, "") }))
			// On the endpoint reader the one primary action is opening the
			// operation as a request. Saving belongs to the source tabs.
			ui.DynamicOn(observeField(&d.tab).Get, func(tab int) {
				if tab == 0 {
					uikit.SecondaryButton(locales.SaveApi()).OnClick(act(func() { a.saveAPI(d) }))
					return
				}
				uikit.PrimaryButton(locales.SaveApi()).OnClick(act(func() { a.saveAPI(d) }))
			})
		})
		uikit.Caption(derive(func() string {
			current, valid := state()
			status := locales.UnvalidatedChangesValidateBeforeUsing()
			if current && d.problem != "" {
				status = locales.ValidationFailedFixTheSource()
			} else if valid {
				state := locales.SavedLocally()
				if d.dirty() {
					state = locales.UnsavedDraft()
				}
				status = locales.OpenAPIEndpoints(state, d.parsed.OpenAPI, len(apiOperations(d.parsed)))
				if len(d.lint) > 0 {
					status += locales.LintCount(len(d.lint))
				}
			}
			return status
		}).Get).Style(s.FontFeatures("tnum"), s.Dynamic(func() s.Attr {
			current, valid := state()
			switch {
			case current && d.problem != "":
				return s.TextColor(s.Palette.Danger)
			case valid:
				return s.TextColor(s.Palette.TextMuted)
			}
			return s.TextColor(s.Palette.TextMuted)
		}), s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)))
		if d.spec.Fingerprint != "" {
			ui.Row().Style(s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)),
				s.Align(s.Center), s.BorderWidth(1, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				uikit.Meta(derive(func() string {
					if d.spec.Fingerprint != collectionFingerprint(collectionRequests(a.requests, d.spec.Collection)) {
						return locales.ApiSourceChanged()
					}
					return locales.ApiDraftSource(cmp.Or(d.spec.Collection, locales.Saved()))
				}).Get).Style(s.Grow(1))
				uikit.SecondaryButton(locales.GenerateNewDraft()).OnClick(act(func() { a.generateAPI(d.spec.Collection) }))
			})
		}
		ui.Row().Style(s.Height(uikit.HeightTabs), s.Padding(0, t.Space(uikit.SpaceXS)), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			uikit.Tabs(bindField(&d.tab), "API", locales.Endpoints(), locales.Openapi(), locales.ReviewNotes())
		})
		// Each tab is its own page, made as the tab changes or as a
		// validation replaces the contract the reader shows.
		type apiPageKey struct {
			tab    int
			parsed *openapi3.T
		}
		ui.DynamicOn(observeValue(func() apiPageKey { return apiPageKey{d.tab, d.parsed} }).Get, func(key apiPageKey) {
			switch key.tab {
			case 0:
				_, valid := state()
				if valid {
					a.apiEndpoints(t, d)
					return
				}
				uikit.EmptyState(locales.EndpointsUnavailable(), cmp.Or(d.problem, locales.ValidateTheEditedSourceTo()), func() {
					uikit.SecondaryButton(locales.EditOpenapi()).OnClick(act(func() { d.tab = 1 }))
				})
			case 1:
				current, _ := state()
				if current && d.problem != "" {
					ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(s.Height(90), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
						uikit.ErrorText(d.problem)
					})
					ui.Divider()
				}
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceL))).Children(func() {
					requestCodeEditor(d.code)
				})
			case 2:
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceXL))).Children(func() {
					uikit.Heading(locales.ReviewBeforePublishing())
					uikit.Hint(locales.ValidationChecksOpenapiStructureNot())
					for _, note := range d.spec.Notes {
						uikit.Body("• " + note)
					}
					uikit.Hint(locales.OnlyStandaloneJsonYamlIs())
				})
			}
		})
		a.apiSyncModal(t, d)
	})
}

func (a *app) apiEndpoints(t *ui.Theme, d *apiDocument) {
	endpoints := apiOperations(d.parsed)
	if len(endpoints) == 0 {
		uikit.EmptyState(locales.NoHttpEndpointsYet(), locales.DefinePathsInOpenapiOr(), nil)
		return
	}
	ui.Row().Style(s.Grow(1), s.Align(s.Stretch)).Children(func() {
		ui.ScrollView().Style(s.Width(210), s.Height(s.Fill), s.Padding(t.Space(uikit.SpaceM)), s.Background(uikit.P.Window)).Children(func() {
			uikit.SidebarList("api-endpoints", locales.Endpoints(), bindField(&d.endpoint), func(id string) {
				d.endpoint = id
				changed()
			}, func() {
				for _, endpoint := range endpoints {
					label := endpoint.method + " " + endpoint.path
					uikit.SidebarItem(label, nil, endpoint.path, observeValue(func() bool { return d.endpoint == label }).Get, observeValue(func() bool { return !a.windowBehind }).Get).Label(locales.EndpointLabelNamed(label)).Children(func() {
						method := uikit.DataMeta(endpoint.method).Style(s.SingleLine(true), s.Width(48))
						if d.endpoint != label {
							method.Style(s.TextColor(uikit.P.MethodColor(endpoint.method)))
						}
					})
				}
			})
		})
		ui.Divider()
		// The chosen endpoint's page follows the list's choice.
		ui.DynamicOn(observeField(&d.endpoint).Get, func(chosen string) {
			selected := 0
			for i, endpoint := range endpoints {
				if endpoint.method+" "+endpoint.path == chosen {
					selected = i
				}
			}
			endpoint := endpoints[selected]
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				ui.Row().Style(s.Height(uikit.HeightTabs), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
					uikit.MethodLabel(endpoint.method)
					uikit.Heading(endpoint.path).Style(s.Font(uikit.FontMono), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					uikit.Tip(uikit.PrimaryButton(locales.OpenInRequests()).Style(s.Width(uikit.WidthField)), locales.UsesTheFirstEffectiveServer()).
						OnClick(act(func() { a.openAPIRequest(d, endpoint) }))
				})
				if summary := cmp.Or(endpoint.op.Summary, endpoint.op.OperationID); summary != "" && summary != endpoint.method+" "+endpoint.path {
					uikit.Body(summary)
				}
				uikit.Tabs(bindField(&d.detailTab), "API endpoint", locales.Overview(), locales.Raw())
				ui.DynamicOn(observeField(&d.detailTab).Get, func(tab int) {
					if tab == 1 {
						a.apiRawOperation(d, endpoint)
						return
					}
					uikit.PaneScroll().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceXL))).Children(func() {
						ui.Column().Style(s.Gap(t.Space(uikit.SpaceS))).Children(func() {
							apiParameterSections(t, endpoint)
						})
						ui.Column().Style(s.Gap(t.Space(uikit.SpaceS))).Children(func() {
							apiRequestBodySection(t, endpoint.op.RequestBody)
						})
						ui.Column().Style(s.Gap(t.Space(uikit.SpaceS))).Children(func() {
							apiResponsesSection(t, endpoint.op.Responses)
						})
					})
				})
			})
		})
	})
}

// openAPIRequest creates the editable draft for an operation. The draft is
// deliberately unsent: the reader still reviews the server, variables,
// authentication and body before sending.
func (a *app) openAPIRequest(d *apiDocument, endpoint apiOperation) {
	a.addDocument(requestFromOperation(d.parsed, endpoint), "")
	a.sourceAPI = d.spec.ID
	a.composeResult = locales.DraftFromOpenapiReviewServer()
}

// apiRawOperation keeps the operation's JSON behind the reader's Raw tab.
func (a *app) apiRawOperation(d *apiDocument, endpoint apiOperation) {
	if d.details == nil || d.detailsFor != d.endpoint {
		data, _ := json.Marshal(endpoint.op, jsontext.WithIndent("  "))
		buf := editor.NewBuffer(string(data))
		buf.SetLanguage(editor.LanguageNamed("json"))
		d.details = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, Label: locales.OperationSchema()}
		d.detailsFor = d.endpoint
	}
	requestCodeEditor(d.details)
}

// apiParameterSections groups an operation's parameters the way the OpenAPI
// document does: path, query, header and cookie. Operation-level parameters
// replace path-level parameters with the same name and location.
func apiParameterSections(t *ui.Theme, endpoint apiOperation) {
	params := map[string]*openapi3.Parameter{}
	for _, refs := range []openapi3.Parameters{endpoint.item.Parameters, endpoint.op.Parameters} {
		for _, ref := range refs {
			if ref != nil && ref.Value != nil {
				p := ref.Value
				params[p.In+"\x00"+p.Name] = p
			}
		}
	}
	groups := map[string][]*openapi3.Parameter{}
	for _, key := range slices.Sorted(maps.Keys(params)) {
		p := params[key]
		groups[p.In] = append(groups[p.In], p)
	}
	uikit.Heading(locales.Parameters())
	if len(groups) == 0 {
		uikit.Hint(locales.NoParameters())
		return
	}
	apiFieldHeader(t)
	for _, in := range []string{"path", "query", "header", "cookie"} {
		group := groups[in]
		if len(group) == 0 {
			continue
		}
		uikit.Label(apiParameterGroup(in))
		for _, p := range group {
			apiDataRow(t, p.Name, apiTypeName(p.Schema), p.Description, p.Required, 0)
		}
	}
}

func apiParameterGroup(in string) string {
	switch in {
	case "path":
		return locales.PathParameters()
	case "query":
		return locales.QueryParameters()
	case "header":
		return locales.HeaderParameters()
	case "cookie":
		return locales.CookieParameters()
	default:
		if in == "" {
			return locales.Parameters()
		}
		return locales.ParameterSection(strings.ToUpper(in[:1]) + in[1:])
	}
}

// apiRequestBodySection shows each media type and the fields its schema
// declares. It does not synthesize a payload when the contract only names a
// schema; Open in Requests is where a draft is made.
func apiRequestBodySection(t *ui.Theme, body *openapi3.RequestBodyRef) {
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		uikit.Heading(locales.RequestBody())
		if body != nil && body.Value != nil && body.Value.Required {
			uikit.Label(locales.Required())
		}
	})
	if body == nil || body.Value == nil || len(body.Value.Content) == 0 {
		uikit.Hint(locales.NoRequestBody())
		return
	}
	if body.Value.Description != "" {
		uikit.Hint(body.Value.Description)
	}
	for _, media := range slices.Sorted(maps.Keys(body.Value.Content)) {
		if mt := body.Value.Content[media]; mt != nil {
			apiSchemaLine(media, mt.Schema)
			apiSchemaTree(t, mt.Schema, 0, map[string]bool{})
		}
	}
}

// apiResponsesSection lists responses by status code, with each media type's
// schema name below it. Response headers, links and full schemas stay in the
// Raw tab; the reader is about what the operation accepts and returns.
func apiResponsesSection(t *ui.Theme, responses *openapi3.Responses) {
	uikit.Heading(locales.Responses())
	if responses == nil || responses.Len() == 0 {
		uikit.Hint(locales.NoResponses())
		return
	}
	for _, code := range slices.Sorted(maps.Keys(responses.Map())) {
		ref := responses.Value(code)
		if ref == nil || ref.Value == nil {
			continue
		}
		description := ""
		if ref.Value.Description != nil {
			description = *ref.Value.Description
		}
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Start)).Children(func() {
			uikit.Mono(code).Style(s.Width(72), s.TextColor(uikit.P.StatusColor(apiStatus(code))))
			uikit.Hint(description).Style(s.Grow(1))
		})
		for _, media := range slices.Sorted(maps.Keys(ref.Value.Content)) {
			if mt := ref.Value.Content[media]; mt != nil {
				// The status code and its schema name answer the reader's
				// question; the request body above already shows the shared
				// Project fields, and Raw has every response schema.
				apiSchemaLine(media, mt.Schema)
			}
		}
	}
}

// apiSchemaLine names the media type and its schema together, so a line reads
// "application/json · Project" rather than a bare schema name under a media
// type the reader has to connect back to it.
func apiSchemaLine(media string, ref *openapi3.SchemaRef) {
	c := ui.Current()
	value := media
	if typ := apiTypeName(ref); typ != "—" {
		value += " · " + typ
	}
	ui.Row().Style(s.Gap(ui.Untrack(c.Theme).Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		uikit.Label(locales.Schema2())
		uikit.Mono(value).Style(s.Grow(1), s.MinWidth(0))
	})
}

func apiStatus(code string) int {
	if n, err := strconv.Atoi(code); err == nil {
		return n
	}
	return 0
}

func apiFieldHeader(t *ui.Theme) {
	ui.Row().Style(s.Height(uikit.HeightRow), s.Padding(0, t.Space(uikit.SpaceM)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		uikit.Label(locales.Name()).Style(s.Width(uikit.WidthField))
		uikit.Label(locales.TypeText()).Style(s.Width(uikit.WidthNarrow))
		uikit.Label(locales.Required()).Style(s.Width(80))
		uikit.Label(locales.Description()).Style(s.Grow(1))
	})
}

// apiDataRow is one read-only field line. Descriptions wrap rather than
// truncate, because a schema's prose is part of what the reader came for.
func apiDataRow(t *ui.Theme, name, typ, description string, required bool, indent float32) {
	ui.Row().Style(s.MinHeight(uikit.HeightRow), s.Padding(0, t.Space(uikit.SpaceM)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Start)).Children(func() {
		if indent > 0 {
			ui.Box().Style(s.Width(indent), s.NoShrink(true))
		}
		uikit.Mono(name).Style(s.Width(uikit.WidthField), s.SingleLine(true))
		uikit.Mono(typ).Style(s.Width(uikit.WidthNarrow), s.SingleLine(true))
		ui.Box().Style(s.Width(80), s.NoShrink(true)).Children(func() {
			if required {
				uikit.Label(locales.Required())
			} else {
				uikit.Meta(locales.Optional())
			}
		})
		if description != "" {
			uikit.Hint(description).Style(s.Grow(1))
		} else {
			ui.Box().Style(s.Grow(1))
		}
	})
}

// apiSchemaTree walks object properties, array items and composed schemas.
// seen stops a recursive $ref; depth stops a schema that is deep without
// being recursive. Both keep a malformed contract from freezing the reader.
func apiSchemaTree(t *ui.Theme, ref *openapi3.SchemaRef, depth int, seen map[string]bool) {
	if ref == nil || ref.Value == nil || depth > 6 {
		return
	}
	schema := ref.Value
	if ref.Ref != "" {
		if seen[ref.Ref] {
			return
		}
		seen[ref.Ref] = true
		defer delete(seen, ref.Ref)
	}
	indent := float32(depth) * t.Space(uikit.SpaceL)
	if len(schema.Properties) > 0 {
		required := map[string]bool{}
		for _, name := range schema.Required {
			required[name] = true
		}
		for _, name := range slices.Sorted(maps.Keys(schema.Properties)) {
			property := schema.Properties[name]
			if property == nil || property.Value == nil {
				continue
			}
			apiDataRow(t, name, apiTypeName(property), property.Value.Description, required[name], indent)
			apiSchemaTree(t, property, depth+1, seen)
		}
		return
	}
	if schema.Type != nil && schema.Type.Is("array") && schema.Items != nil && schema.Items.Value != nil {
		apiDataRow(t, "items", apiTypeName(schema.Items), schema.Items.Value.Description, false, indent)
		apiSchemaTree(t, schema.Items, depth+1, seen)
		return
	}
	for _, part := range []struct {
		label string
		refs  openapi3.SchemaRefs
	}{{"oneOf", schema.OneOf}, {"anyOf", schema.AnyOf}, {"allOf", schema.AllOf}} {
		for i, branch := range part.refs {
			if branch == nil || branch.Value == nil {
				continue
			}
			apiDataRow(t, fmt.Sprintf("%s %d", part.label, i+1), apiTypeName(branch), branch.Value.Description, false, indent)
			apiSchemaTree(t, branch, depth+1, seen)
		}
	}
	if schema.AdditionalProperties.Schema != nil && schema.AdditionalProperties.Schema.Value != nil {
		apiDataRow(t, "additionalProperties", apiTypeName(schema.AdditionalProperties.Schema), schema.AdditionalProperties.Schema.Value.Description, false, indent)
		apiSchemaTree(t, schema.AdditionalProperties.Schema, depth+1, seen)
	}
}

func apiTypeName(ref *openapi3.SchemaRef) string {
	if ref == nil {
		return "—"
	}
	if ref.Ref != "" {
		return ref.Ref[strings.LastIndex(ref.Ref, "/")+1:]
	}
	schema := ref.Value
	if schema == nil {
		return "—"
	}
	if schema.Type != nil && schema.Type.Is("array") {
		return "array<" + apiTypeName(schema.Items) + ">"
	}
	switch {
	case len(schema.OneOf) > 0:
		return "oneOf"
	case len(schema.AnyOf) > 0:
		return "anyOf"
	case len(schema.AllOf) > 0:
		return "allOf"
	case schema.Type != nil && len(schema.Type.Slice()) > 0:
		return strings.Join(schema.Type.Slice(), " | ")
	case len(schema.Properties) > 0:
		return "object"
	default:
		return "—"
	}
}

func (a *app) openAPIGeneration() {
	names := slices.Sorted(maps.Keys(groupRequests(a.requests)))
	if len(names) > 0 {
		a.apiCollection = names[0]
		a.apiGenerateOpen = true
	}
}

func (a *app) apiGenerationModal(t *ui.Theme) {
	uikit.Modal(bindField(&a.apiGenerateOpen), locales.GenerateOpenapiDraft(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.GenerateOpenapiDraft())
			uikit.PaneScroll().Style(s.MinHeight(0), s.Shrink(1), s.Gap(t.Space(uikit.SpaceXL))).Children(func() {
				uikit.Hint(locales.ChooseASavedCollectionUnsaved())
				uikit.MenuSelect(derive(func() string { return cmp.Or(a.apiCollection, locales.SavedUngrouped()) }).Get, func(m *ui.Menu) {
					for _, name := range slices.Sorted(maps.Keys(groupRequests(a.requests))) {
						m.Item(cmp.Or(name, locales.SavedUngrouped())).Checked(name == a.apiCollection).
							OnClick(act(func() { a.apiCollection = name }))
					}
				}).
					Label(locales.SourceCollection()).Style(s.Width(s.Fill))
				uikit.Hint(locales.HeaderQueryBodyValuesAnd())
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { a.apiGenerateOpen = false }))
				uikit.PrimaryButton(locales.GenerateDraft()).OnClick(act(func() {
					a.generateAPI(a.apiCollection)
					a.apiGenerateOpen = false
				}))
			})
		})
	})
}

func (a *app) generateAPI(collection string) {
	spec, err := generateOpenAPI(a.requests, collection)
	if err != nil {
		a.fail(locales.GenerateApi(), err)
		return
	}
	a.addAPI(spec, false)
	a.openAPITab(a.apiChoice)
	a.done(locales.GeneratedIndependentOpenapiDraftReview())
}

func (a *app) importOpenAPI() {
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.ImportOpenapi2(), Filters: []mygo.FileFilter{{Name: "OpenAPI", Extensions: []string{"json", "yaml", "yml"}}}})
		if err != nil {
			a.fail(locales.ImportOpenapi2(), err)
			return
		}
		if len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			a.fail(locales.ImportOpenapi2(), err)
			return
		}
		if len(data) > 16<<20 {
			a.warn(locales.OpenapiDocumentsAreLimitedTo())
			return
		}
		a.win.Update(func() {
			a.addAPI(apiSpec{Source: string(data), Path: paths[0]}, false)
			a.openAPITab(a.apiChoice)
		})
	})
}

func (a *app) exportOpenAPI(d *apiDocument) {
	if d.code.Buffer.String() != d.checked || d.parsed == nil {
		return
	}
	source := documentText(d.code.Buffer)
	ext := "yaml"
	if jsontext.Value(source).IsValid() {
		ext = "json"
	}
	go guarded(func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: locales.ExportOpenapi(), DefaultPath: "openapi." + ext, Filters: []mygo.FileFilter{{Name: "OpenAPI", Extensions: []string{ext}}}})
		if err != nil {
			a.fail(locales.ExportOpenapi(), err)
			return
		}
		if path == "" {
			return
		}
		if err := store.WriteFile(path, []byte(source)); err != nil {
			a.fail(locales.ExportOpenapi(), err)
			return
		}
		a.done(locales.ExportedOpenapiTo(path))
	})
}
