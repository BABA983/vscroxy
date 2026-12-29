package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/control"
	"github.com/baba983/vscroxy/internal/rules"
)

// controlRules creates, changes and deletes rules one at a time. Existing rules
// are addressed by index and the fingerprint from rules.list, so a stale list
// cannot change a different rule. Like rules.import, nothing is saved unless the
// whole resulting list validates.
func (a *app) controlRules(command control.Command) (any, error) {
	if command.Action == "rules.get" {
		p, err := controlParams[struct {
			Index   *int `json:"index"`
			Details bool `json:"details"`
		}](command)
		if err != nil || !p.Details || p.Index == nil || *p.Index < 0 || *p.Index >= len(a.rules) || a.rules[*p.Index].Type != capture.RuleRewrite {
			return nil, errors.New("rewrite index and details:true required")
		}
		r := a.rules[*p.Index]
		return map[string]any{"index": *p.Index, "key": controlRuleKey(r), "document": r.Target, "name": r.Name, "disabled": r.Disabled, "scenario": r.Scenario}, nil
	}
	if command.Action == "rules.preview" {
		p, err := controlParams[struct {
			ID       int    `json:"id"`
			Document string `json:"document"`
			Details  bool   `json:"details"`
		}](command)
		if err != nil || !p.Details || p.ID <= 0 {
			return nil, errors.New("flow id, document and details:true required")
		}
		if a.tallyStale() {
			a.recount()
		}
		if i, ok := a.flowPosition(p.ID); ok && a.flows[i].live {
			f := a.flows[i]
			f.reqHeader, f.respHeader = f.reqHeader.Clone(), f.respHeader.Clone()
			return controlWork(func(context.Context) (any, error) {
				return capture.PreviewRewrite(p.Document, previewExchange(f))
			}), nil
		}
		return nil, errors.New("live capture not found")
	}
	if command.Action == "rules.create" {
		p, err := controlParams[struct {
			Rule    capture.Rule `json:"rule"`
			Confirm bool         `json:"confirm"`
		}](command)
		if err != nil || !p.Confirm {
			return nil, errors.New("rule and confirm:true are required")
		}
		rule, err := controlRuleDraft(p.Rule, a.rules)
		if err != nil {
			return nil, err
		}
		next := append(slices.Clone(a.rules), rule)
		if err := a.controlSaveRules(next); err != nil {
			return nil, err
		}
		return map[string]any{"index": slices.Index(capture.RuleOrder(next), len(next)-1), "key": controlRuleKey(rule)}, nil
	}
	p, err := controlParams[struct {
		Index   *int         `json:"index"`
		Key     string       `json:"key"`
		Rule    capture.Rule `json:"rule"`
		Confirm bool         `json:"confirm"`
	}](command)
	if err != nil || !p.Confirm || p.Index == nil || *p.Index < 0 || *p.Index >= len(a.rules) {
		return nil, errors.New("valid index, key and confirm:true are required")
	}
	if p.Key != controlRuleKey(a.rules[*p.Index]) {
		return nil, errors.New("rule changed; list rules again")
	}
	// An open editor holds its own copy of an index; changing rules under it
	// would make its next save overwrite the wrong rule.
	if a.ruleUI.open {
		return nil, errors.New("close the rule editor before changing rules")
	}
	next := slices.Clone(a.rules)
	if command.Action == "rules.delete" {
		next = slices.Delete(next, *p.Index, *p.Index+1)
		if err := a.controlSaveRules(next); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "total": len(next)}, nil
	}
	rule, err := controlRuleDraft(p.Rule, a.rules)
	if err != nil {
		return nil, err
	}
	next[*p.Index] = rule
	if err := a.controlSaveRules(next); err != nil {
		return nil, err
	}
	return map[string]any{"index": slices.Index(capture.RuleOrder(next), *p.Index), "key": controlRuleKey(rule)}, nil
}

// controlRuleDraft applies the same normalization the rule editor does to a
// draft, so a client cannot store fields that only one rule type uses.
func controlRuleDraft(r capture.Rule, existing []capture.Rule) (capture.Rule, error) {
	if !slices.Contains(ruleTypes, r.Type) {
		return r, errors.New("unknown rule type")
	}
	r.Match, r.Method = strings.TrimSpace(r.Match), strings.ToUpper(strings.TrimSpace(r.Method))
	if r.MatchMode == "" && strings.Contains(r.Match, "*") {
		r.MatchMode = rules.URLWildcard
	}
	r.Scenario = strings.TrimSpace(r.Scenario)
	if r.Type == capture.RuleRewrite {
		if r.Match != "" {
			return r, errors.New("use when in the YAML document instead of match")
		}
		if err := capture.ValidateRules([]capture.Rule{r}); err != nil {
			return r, err
		}
	} else {
		r.Target = strings.TrimSpace(r.Target)
	}
	switch r.Type {
	case capture.RuleBreak, capture.RuleBreakResponse, capture.RuleBreakMessage:
		r.Scenario = ""
	}
	if r.Type != capture.RuleBreakMessage {
		r.Direction = ""
	}
	if r.Type != capture.RuleNetwork {
		r.Network = nil
	}
	if r.Type != capture.RuleMapLocal {
		r.Status, r.Headers, r.NoFallback = 0, nil, false
	}
	// Joining an active group inherits its state, never a client's flag.
	r.ScenarioActive = r.Scenario != "" && r.Scenario == capture.ActiveScenario(existing)
	return r, nil
}

// controlSaveRules validates and persists the whole list before applying it.
// Validation errors may quote authored content, so they are not returned.
func (a *app) controlSaveRules(next []capture.Rule) error {
	if capture.ValidateRules(next) != nil {
		return errors.New("invalid rules or conflicting scenario state; nothing saved")
	}
	if !a.applyRuleChanges(next) {
		return errors.New("could not save rules; nothing saved")
	}
	return nil
}
