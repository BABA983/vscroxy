package app

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

var jsonSide = [2]string{sourceResponseJSON, sourceRequestJSON}

func (a *app) editHeaderMenu(el ui.Element, row *request.Field) {
	uikit.ContextMenu(el, func(m *ui.Menu) {
		a.headerFilterMenu(m, customColumn{Source: sourceRequestHeader, Name: strings.TrimSpace(row.Name)}, row.Value, []string{row.Value})
	})
}

// A filter chip and a column are visible outside the inspector, even after a restart.
func (a *app) safeField(name, value string) bool {
	return a.fieldSecrets().safeField(name, value)
}

func (a *app) fieldSecrets() searchSecrets {
	d := a.requestDocument
	if d == nil {
		d = &requestDocument{}
	}
	return newSearchSecrets(a.secretValues(d))
}

func (secrets searchSecrets) safeField(name, value string) bool {
	if len(value) > 4096 || request.IsSensitiveHeader(name) || sensitiveVariable(name) || looksSecret(value) || strings.Contains(value, "{{") {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(lower, "bearer ") || strings.HasPrefix(lower, "basic ") {
		return false
	}
	return secrets.safe(name) && secrets.safe(value)
}

// Keep exact conditions separate from the user's literal text searches.
// Value is the JSON scalar including quotes, or one uncombined header line.
type fieldMatch struct {
	customColumn `json:",inline"`
	Value        string `json:"value"`
	Exclude      bool   `json:"exclude,omitzero"`
}

func (cc customColumn) headerValues(f flow) []string {
	if cc.Source == sourceResponseHeader || cc.Source == sourceHeader && f.respHeader.Get(cc.Name) != "" {
		return f.respHeader.Values(cc.Name)
	}
	return f.reqHeader.Values(cc.Name)
}

func (field fieldMatch) label() string {
	op := " = "
	if field.Exclude {
		op = " ≠ "
	}
	return field.title() + op + clamp(field.Value, 50)
}

func (field fieldMatch) matchJSON(ctx context.Context, job bodyJob) (bool, error) {
	body := inspectionBody{job.resHead, job.resFile, job.resError, job.resSize}
	if field.Source == sourceRequestJSON {
		body = inspectionBody{job.reqHead, job.reqFile, job.reqError, job.reqSize}
	}
	text, err := body.read(ctx)
	if err != nil || text == "" {
		return false, err
	}
	matched, err := request.MatchJSONScalar(jsontext.Value(text), jsontext.Pointer(field.Name), jsontext.Value(field.Value))
	return err == nil && matched != field.Exclude, err
}

func (a *app) valueFilters(m *ui.Menu, cc customColumn, value string) {
	field := fieldMatch{customColumn: cc, Value: value}
	m.Separator()
	m.Item(locales.FilterFieldValue()).Icon(menuIcon(lucide.Funnel())).OnClick(act(func() { a.filterField(field, false) }))
	m.Item(locales.ExcludeFieldValue()).Icon(menuIcon(lucide.FunnelX())).OnClick(act(func() {
		excluded := field
		excluded.Exclude = true
		a.filterField(excluded, false)
	}))
	m.Item(locales.FieldNewView()).Icon(menuIcon(lucide.SquarePlus())).OnClick(act(func() { a.filterField(field, true) }))
}

func (a *app) filterField(field fieldMatch, fresh bool) {
	a.openPageTab(pageLive, tabOpen{})
	v := &a.views
	v.sync(a)
	if fresh {
		v.capture(a)
		v.newView(a)
	}
	v.activeView().triage.Field = field
	v.bind(a)
	v.applyFilter(a)
	v.persistWorkbench(a)
}

func (a *app) fieldColumn(m *ui.Menu, cc customColumn) {
	_, exists := a.customColumnAt(cc.id())
	if exists && a.columnShown(cc.id()) || !exists && len(a.customColumns) >= maxCustomColumns {
		return
	}
	m.Item(locales.FieldColumn()).Icon(menuIcon(lucide.Columns3())).OnClick(act(func() {
		a.openPageTab(pageLive, tabOpen{})
		if exists {
			a.setColumnShown(cc.id(), true)
		} else {
			a.setCustomColumns(append(slices.Clone(a.customColumns), cc))
		}
	}))
}

func (a *app) jsonFieldMenu(m *ui.Menu, cc customColumn, raw string, d *requestDocument) {
	if cc.Name == "" || inspect.ValidatePointer(cc.Name) != nil || strings.ContainsAny(cc.Name, "\r\n") || len(raw) == 0 || len(raw) > 4096 || raw[0] == '{' || raw[0] == '[' || !jsontext.Value(raw).IsValid() {
		return
	}
	pointer := jsontext.Pointer(cc.Name)
	path := slices.Collect(pointer.Tokens())
	for _, key := range path {
		if sensitiveVariable(key) || request.IsSensitiveHeader(key) {
			return
		}
	}
	value := raw
	if raw[0] == '"' && json.Unmarshal([]byte(raw), &value) != nil {
		return
	}
	if !a.safeField(cc.Name, value) {
		return
	}
	a.valueFilters(m, cc, raw)
	a.fieldColumn(m, cc)
	if cc.Source != sourceResponseJSON {
		return
	}
	f, ok := a.current()
	if d != nil && (d.response == nil || d.protocol != "" || d.composeWaiting) {
		return
	}
	if d == nil && (!ok || f.kind != "") {
		return
	}
	m.Separator()
	if !strings.Contains(cc.Name, " = ") && strings.TrimSpace(cc.Name) == cc.Name {
		m.Item(locales.FieldCheck()).Icon(menuIcon(lucide.ListChecks())).OnClick(act(func() {
			target := d
			if target == nil {
				target = a.editCapture(f)
			}
			if target == nil {
				return
			}
			line := cc.Name + " = " + raw
			if !slices.Contains(strings.Split(target.checks.JSON, "\n"), line) {
				if target.checks.JSON != "" && !strings.HasSuffix(target.checks.JSON, "\n") {
					target.checks.JSON += "\n"
				}
				target.checks.JSON += line
			}
			target.composeTab = composeTabChecks
		}))
	}
	if raw == "null" {
		return
	}
	m.Item(locales.FieldVariable()).Icon(menuIcon(lucide.Variable())).OnClick(act(func() {
		a.openVars()
		name := strings.TrimSpace(pointer.LastToken())
		if name == "" || strings.ContainsAny(name, "{}") {
			name = "value"
		}
		base := name
		for i := 2; slices.ContainsFunc(a.varsRows, func(r variableRow) bool { return r.Name == name }); i++ {
			name = base + "_" + strconv.Itoa(i)
		}
		a.varsRows = append(a.varsRows, variableRow{Name: name, Current: value, HasCurrent: true})
	}))
	name := a.fieldSourceName(d, f)
	if name == "" || strings.Contains(name, "}}") || strings.Contains(cc.Name, "}}") {
		return
	}
	c := ui.Current()
	m.Item(locales.FieldReference()).Icon(menuIcon(lucide.Link2())).OnClick(act(func() {
		c.WriteClipboard(responseRefExpression(name, path))
		a.done(locales.FieldReferenceCopied())
	}))
}

// Match the library's ID-first lookup and historical names without building
// the full execution snapshot (including inherited folder variables).
func (a *app) fieldSourceName(d *requestDocument, f flow) string {
	var source *savedRequest
	if d != nil {
		source = savedRequestForDoc(a.requests, d)
	} else if matches := a.matchingRequests(f); len(matches) == 1 {
		source = &matches[0]
	}
	if source == nil || source.ID == "" || strings.TrimSpace(source.Name) == "" {
		return ""
	}
	for i := range a.requests {
		r := &a.requests[i]
		if r.ID != source.ID && (r.ID == source.Name || r.Name == source.Name || slices.Contains(r.ReferenceNames, source.Name)) {
			return ""
		}
	}
	return source.Name
}
