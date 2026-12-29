package app

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const maxNetworkPresets = 32

// networkWorkbench owns only custom profiles. The running conditions belong
// to a.throttle and are deliberately not restored from this file on launch.
type networkWorkbench struct {
	path    string
	presets []capture.Throttle

	loadedPath string
	open       bool
	selection  string
	editing    string // saved name, independent of the name being edited
	name       string
	draft      networkDraft
	deleting   bool
	problem    string
}

// networkDraft binds inputs to persistent strings, shared with the rule
// editor. A profile's name is edited separately from its numeric conditions.
type networkDraft struct {
	down, up, latency, failure string
}

func newNetworkDraft(t capture.Throttle) networkDraft {
	return networkDraft{
		down: strconv.Itoa(t.DownPerSec), up: strconv.Itoa(t.UpPerSec),
		latency: strconv.FormatFloat(float64(t.Latency)/float64(time.Millisecond), 'f', -1, 64),
		failure: strconv.Itoa(t.FailurePercent),
	}
}

func (d networkDraft) value() (capture.Throttle, error) {
	var t capture.Throttle
	for _, field := range []struct {
		label, text string
		max         int
		value       *int
	}{
		{locales.NetworkDownNoun(), d.down, 1 << 30, &t.DownPerSec},
		{locales.NetworkUpNoun(), d.up, 1 << 30, &t.UpPerSec},
		{locales.NetworkFailureNoun(), d.failure, 100, &t.FailurePercent},
	} {
		n, err := strconv.Atoi(strings.TrimSpace(field.text))
		if err != nil || n < 0 || n > field.max {
			return t, errors.New(locales.ProblemNetworkNumber(field.label, field.max))
		}
		*field.value = n
	}
	ms, err := strconv.ParseInt(strings.TrimSpace(d.latency), 10, 64)
	if err != nil || ms < 0 || ms > 60_000 {
		return t, errors.New(locales.ProblemNetworkLatency())
	}
	t.Latency = time.Duration(ms) * time.Millisecond
	return t, t.Validate()
}

// networkInput is one condition of a draft and its text.
type networkInput struct {
	label string
	value *string
}

func (d *networkDraft) inputs() []networkInput {
	return []networkInput{
		{locales.NetworkLatency(), &d.latency}, {locales.NetworkFailure(), &d.failure},
		{locales.NetworkDown(), &d.down}, {locales.NetworkUp(), &d.up},
	}
}

func (d *networkDraft) fields() {
	// The four fields are the same on every mount: only their values move.
	for _, field := range d.inputs() {
		ui.Field(field.label, func() {
			uikit.Input(bindField(field.value)).Label(field.label).Style(s.Width(s.Fill))
		}).Key(field.label).
			Style(s.Grow(1), s.MinWidth(0))
	}
}

// Milliseconds keep the on-disk units identical to the editor's units.
type networkPresetFile struct {
	Version int                   `json:"version"`
	Presets []networkPresetRecord `json:"presets"`
}

type networkPresetRecord struct {
	Name           string `json:"name"`
	DownPerSec     int    `json:"downloadBytesPerSecond"`
	UpPerSec       int    `json:"uploadBytesPerSecond"`
	LatencyMS      int64  `json:"latencyMS"`
	FailurePercent int    `json:"failurePercent"`
}

func validateNetworkPresets(presets []capture.Throttle) error {
	if len(presets) > maxNetworkPresets {
		return errors.New(locales.ProblemNetworkCount(maxNetworkPresets))
	}
	for i, p := range presets {
		if !utf8.ValidString(p.Name) || len(p.Name) == 0 || len(p.Name) > 64 ||
			p.Name != strings.TrimSpace(p.Name) || strings.ContainsFunc(p.Name, unicode.IsControl) {
			return errors.New(locales.ProblemNetworkName())
		}
		for _, builtin := range capture.Presets {
			if strings.EqualFold(p.Name, builtin.Name) {
				return errors.New(locales.ProblemNetworkBuiltIn(p.Name))
			}
		}
		for _, other := range presets[:i] {
			if strings.EqualFold(p.Name, other.Name) {
				return errors.New(locales.ProblemNetworkExists(p.Name))
			}
		}
		if err := p.Validate(); err != nil {
			return fmt.Errorf("%s: %w", locales.ProblemNetworkPreset(p.Name), err)
		}
		if p.Latency%time.Millisecond != 0 {
			return errors.New(locales.ProblemNetworkPresetLatency())
		}
	}
	return nil
}

func (a *app) networkProblem(what string, err error) bool {
	a.network.problem = what + ": " + err.Error()
	if !a.network.open { // The dialog shows the error inline above Save & apply.
		a.fail(what, err)
	}
	return false
}

// loadNetworkPresets never applies conditions: reloading a file also leaves
// the session's running conditions alone. An unreadable file stays guarded.
func (a *app) loadNetworkPresets() {
	presets, err := a.readNetworkPresets()
	a.network.loadedPath = a.network.path
	if err != nil {
		a.networkProblem(locales.CouldNotLoadNetworkPresets(), err)
		return
	}
	a.network.presets, a.network.problem = presets, ""
}

func (a *app) readNetworkPresets() ([]capture.Throttle, error) {
	n := &a.network
	if n.path == "" {
		return nil, errors.New(locales.ProblemNetworkLocation())
	}
	f := a.file(n.path)
	data, err := f.Read()
	if err != nil {
		return nil, err
	}
	var presets []capture.Throttle
	if data != nil {
		var file networkPresetFile
		err = json.Unmarshal(data, &file, json.RejectUnknownMembers(true))
		if err == nil && file.Presets == nil {
			err = errors.New(locales.ProblemNetworkFile())
		}
		if err == nil {
			for _, p := range file.Presets {
				// Bound milliseconds before converting to Duration to avoid overflow.
				if p.LatencyMS < 0 || p.LatencyMS > 60_000 {
					err = errors.New(locales.ProblemNetworkPresetRange())
					break
				}
				presets = append(presets, capture.Throttle{
					Name: p.Name, DownPerSec: p.DownPerSec, UpPerSec: p.UpPerSec,
					Latency: time.Duration(p.LatencyMS) * time.Millisecond, FailurePercent: p.FailurePercent,
				})
			}
		}
		if err == nil {
			err = validateNetworkPresets(presets)
		}
		if err != nil {
			f.Fail(err)
			return nil, err
		}
	}
	return presets, nil
}

// networkPresetBaseline also supports an editor opened before startup loaded
// its file, without publishing a new in-memory list until its save succeeds.
func (a *app) networkPresetBaseline() ([]capture.Throttle, error) {
	if a.network.path != "" && a.network.loadedPath != a.network.path {
		return a.readNetworkPresets()
	}
	return slices.Clone(a.network.presets), nil
}

// writeNetworkPresets validates the complete replacement before the guarded
// write. Callers publish it and apply conditions only after this succeeds.
func (a *app) writeNetworkPresets(presets []capture.Throttle) bool {
	if err := validateNetworkPresets(presets); err != nil {
		return a.networkProblem(locales.CouldNotSaveNetworkPresets(), err)
	}
	n := &a.network
	if n.path == "" {
		return a.networkProblem(locales.CouldNotSaveNetworkPresets(), errors.New(locales.ProblemNetworkLocation()))
	}
	f := a.file(n.path)
	if err := f.Problem(); err != nil {
		return a.networkProblem(locales.NetworkPresetsAreReadOnly(), err)
	}
	// Atomic replacement must not bypass an explicitly read-only file's mode.
	info, err := os.Stat(n.path)
	if err == nil && info.Mode().Perm()&0o222 == 0 {
		return a.networkProblem(locales.CouldNotSaveNetworkPresets(), fs.ErrPermission)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return a.networkProblem(locales.CouldNotSaveNetworkPresets(), err)
	}
	file := networkPresetFile{Version: store.Version, Presets: make([]networkPresetRecord, 0, len(presets))}
	for _, p := range presets {
		file.Presets = append(file.Presets, networkPresetRecord{
			Name: p.Name, DownPerSec: p.DownPerSec, UpPerSec: p.UpPerSec,
			LatencyMS: int64(p.Latency / time.Millisecond), FailurePercent: p.FailurePercent,
		})
	}
	data, err := json.Marshal(file)
	if err == nil {
		err = f.Write(append(data, '\n'))
	}
	if err != nil {
		return a.networkProblem(locales.CouldNotSaveNetworkPresets(), err)
	}
	n.problem, n.loadedPath = "", n.path
	return true
}

func (a *app) networkPresets() []capture.Throttle {
	return append(slices.Clone(capture.Presets), a.network.presets...)
}

// setThrottle changes session state only, and never presents an invalid or
// rejected server setting as applied in the app.
func (a *app) setThrottle(t capture.Throttle) bool {
	if err := t.Validate(); err != nil {
		return a.networkProblem(locales.CouldNotApplyNetworkConditions(), err)
	}
	if a.srv != nil {
		if err := a.srv.SetThrottle(t); err != nil {
			return a.networkProblem(locales.CouldNotApplyNetworkConditions(), err)
		}
	}
	a.throttle = t
	a.network.problem = ""
	if !a.network.open {
		a.inform(locales.NetworkConditions(t.Name))
	}
	return true
}

func (a *app) activeNetworkRules() int {
	count := 0
	for _, r := range a.rules {
		if r.Type == capture.RuleNetwork && !r.Disabled && (r.Scenario == "" || r.ScenarioActive) {
			count++
		}
	}
	return count
}

func (a *app) openNetworkRules() {
	index := slices.IndexFunc(a.rules, func(r capture.Rule) bool { return r.Type == capture.RuleNetwork })
	if index >= 0 {
		a.editRule(index, a.rules[index])
	} else {
		a.editRule(-1, capture.Rule{Type: capture.RuleNetwork})
	}
	a.openTools("rules")
}

func (a *app) disableNetworkRules() bool {
	next := slices.Clone(a.rules)
	changed := false
	for i, r := range next {
		if r.Type == capture.RuleNetwork && !r.Disabled {
			next[i].Disabled, changed = true, true
		}
	}
	if changed && !a.applyRuleChanges(next) {
		return a.networkProblem(locales.CouldNotDisableNetworkRules(), errors.New(a.ruleUI.problem))
	}
	return true
}

// Off must not leave a scoped condition active or silently arm an inactive
// scenario. Only change the session after the disabled rules have been saved.
func (a *app) networkOff() {
	if a.disableNetworkRules() {
		a.setThrottle(capture.Presets[0])
	}
}

func (a *app) saveNetworkPreset(original string, p capture.Throttle) bool {
	// Reject controls before trimming so newlines cannot silently become names.
	if !utf8.ValidString(p.Name) || strings.ContainsFunc(p.Name, unicode.IsControl) {
		return a.networkProblem(locales.CouldNotSaveNetworkPreset(), errors.New(locales.ProblemNetworkNameText()))
	}
	p.Name = strings.TrimSpace(p.Name)
	list, err := a.networkPresetBaseline()
	if err != nil {
		return a.networkProblem(locales.CouldNotSaveNetworkPreset2(), err)
	}
	if original == "" {
		list = append(list, p)
	} else {
		index := slices.IndexFunc(list, func(t capture.Throttle) bool { return t.Name == original })
		if index < 0 {
			return a.networkProblem(locales.CouldNotSaveNetworkPreset(), errors.New(locales.ProblemNetworkGone()))
		}
		list[index] = p
	}
	if !a.writeNetworkPresets(list) {
		return false
	}
	a.network.presets = list
	a.network.selectPreset(p.Name)
	return a.setThrottle(p)
}

func (a *app) deleteNetworkPreset(name string) bool {
	list, err := a.networkPresetBaseline()
	if err != nil {
		return a.networkProblem(locales.CouldNotDeleteNetworkPreset2(), err)
	}
	index := slices.IndexFunc(list, func(t capture.Throttle) bool { return t.Name == name })
	if index < 0 {
		return a.networkProblem(locales.CouldNotDeleteNetworkPreset(), errors.New(locales.ProblemNetworkGone()))
	}
	list = slices.Delete(list, index, index+1)
	if !a.writeNetworkPresets(list) {
		return false
	}
	a.network.presets = list
	a.network.selectPreset("")
	if a.throttle.Name == name {
		return a.setThrottle(capture.Presets[0])
	}
	a.done(locales.DeletedNetworkPreset(name))
	return true
}

func (n *networkWorkbench) selectPreset(name string) {
	n.selection, n.editing, n.name = "", "", ""
	n.draft = newNetworkDraft(capture.Throttle{})
	n.deleting, n.problem = false, ""
	for _, p := range n.presets {
		if p.Name == name {
			n.selection, n.editing, n.name = name, name, name
			n.draft = newNetworkDraft(p)
			return
		}
	}
}

func (a *app) openNetwork() {
	// The active-conditions toast shares the window's bottom-right corner
	// with this dialog's Close and Save buttons; in a short window it covers
	// them. Save errors appear in the form itself.
	if c := a.uiContext.Load(); c != nil {
		c.CloseToast("")
	}
	n := &a.network
	n.selectPreset(a.throttle.Name)
	n.open = true
}

func (a *app) networkModal() {
	n := &a.network
	uikit.Modal(bindField(&n.open), locales.CustomNetworkPresets(), func() {
		ui.Column().Style(s.Width(560), s.Gap(uikit.SpaceM)).Children(func() {
			ui.Row().Style(s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
				uikit.DialogTitle(locales.CustomNetworkPresets())
				uikit.Meta(derive(func() string { return locales.NetworkConditions(a.throttle.Name) }).Get).
					Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			})
			uikit.Meta(locales.HttpInspectedHttpsAndSse())
			uikit.Meta(locales.RatesLimitEachBodyBy())
			// The presets the select offers follow the saved ones.
			ui.DynamicOn(derive(func() string {
				var b strings.Builder
				for _, p := range n.presets {
					b.WriteString(p.Name)
					b.WriteByte(0)
				}
				return b.String()
			}).Get,

				func(string) {
					selection := bindField(&n.selection)
					// A choice in the select picks that preset, resetting the draft
					// and any pending delete as it does. The first watch run only
					// records the value.
					picked := false
					ui.Watch(selection.Get, func(v, _ string) {
						if !picked {
							picked = true
							return
						}
						n.selectPreset(v)
						changed()
					})
					names := make([]string, 0, len(n.presets))
					for _, p := range n.presets {
						names = append(names, p.Name)
					}
					ui.Row().Style(s.Gap(uikit.SpaceM)).Children(func() {
						uikit.SecondaryButton(locales.NewPreset(), plusIcon).OnClick(act(func() { n.selectPreset("") }))
						uikit.SelectLabels(selection, names, func(name string) string {
							if name == "" {
								return locales.ChooseACustomPreset()
							}
							return name
						}).Style(s.Grow(1)).Disabled(observeValue(func() bool { return len(n.presets) == 0 }).Get)
					})
				})
			uikit.FormRow(locales.PresetName(), "", observeField(&n.problem).Get, func() {
				uikit.InputState(bindField(&n.name), observeValue(func() bool { return n.problem != "" }).Get).Placeholder(locales.NetworkPresetExample()).Label(locales.PresetName())
			})
			n.draft.fields()
			uikit.Meta(locales.WholeNumbersRates01073741824())
			ui.Show(observeField(&n.deleting), func() {
				uikit.Meta(derive(func() string { return locales.DeleteConditionConfirm(n.editing) }).Get)
				ui.Row().Style(s.Gap(uikit.SpaceM), s.Justify(s.End)).Children(func() {
					uikit.SecondaryButton(locales.CancelDelete(), closeIcon).OnClick(act(func() { n.deleting = false }))
					uikit.SecondaryButton(locales.ConfirmDelete(), clearIcon).OnClick(act(func() { a.deleteNetworkPreset(n.editing) }))
				})
			}, func() {
				ui.Row().Style(s.Gap(uikit.SpaceM)).Children(func() {
					uikit.SecondaryButton(locales.CopyActiveConditions(), copyIcon).OnClick(act(func() { n.draft = newNetworkDraft(a.throttle) }))
					uikit.SecondaryButton(locales.Delete(), clearIcon).Disabled(observeValue(func() bool { return n.editing == "" }).Get).OnClick(act(func() { n.deleting = true }))
					ui.Spacer()
					uikit.SecondaryButton(locales.Close()).OnClick(act(func() { n.open = false }))
					uikit.PrimaryButton(locales.SaveApply(), saveIcon).OnClick(act(func() {
						p, err := n.draft.value()
						if err != nil {
							a.networkProblem(locales.CouldNotSaveNetworkPreset(), err)
							return
						}
						p.Name = n.name
						a.saveNetworkPreset(n.editing, p)
					}))
				})
			})
		})
	})
}
