package app

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

type tokenLinkConfig struct {
	Collection  string `json:"collection"`
	Environment string `json:"environment"`
	Variable    string `json:"variable"`
}

// Only the proposed script fragments and stable request IDs cross the control
// boundary. Captured credentials and complete authored documents never do.
type tokenLinkPlan struct {
	ID               string              `json:"id"`
	Source           string              `json:"source"`
	Consumers        []string            `json:"consumers"`
	Environment      string              `json:"environment"`
	Variable         string              `json:"variable"`
	SourcePre        string              `json:"sourcePre"`
	SourcePost       string              `json:"sourcePost"`
	ConsumerPre      string              `json:"consumerPre"`
	ResetBeforeSetup request.TokenSource `json:"resetBeforeSetup"`
	before           map[string][]byte
	after            map[string]savedRequest
	folders          []byte
	globals          []byte
	environment      []byte
	reserved         bool
}

func (a *app) tokenVariableAvailable(name string) bool {
	if !templateSegment.MatchString(name) || len(name) > 64 {
		return false
	}
	if _, ok := a.globals[name]; ok {
		return false
	}
	if _, ok := a.globalsCurrent[name]; ok {
		return false
	}
	for _, e := range a.envs {
		if _, ok := e.Vars[name]; ok {
			return false
		}
		if _, ok := e.Current[name]; ok {
			return false
		}
	}
	for _, f := range a.folders {
		if slices.ContainsFunc(f.Variables, func(v request.Variable) bool { return v.Name == name }) {
			return false
		}
	}
	for _, values := range a.folderCurrent {
		if _, ok := values[name]; ok {
			return false
		}
	}
	for _, r := range a.requests {
		if slices.Contains(r.Variables(), name) {
			return false
		}
	}
	return true
}

func (a *app) planTokenLink(w *tokenLinkPreview, index int, config tokenLinkConfig) (*tokenLinkPlan, error) {
	if w == nil || w.busy || w.problem != "" || index < 0 || index >= len(w.analysis.Links) {
		return nil, errors.New(locales.ProblemTokenAnalysis())
	}
	if !a.tokenVariableAvailable(config.Variable) {
		return nil, errors.New(locales.ProblemTokenVariable())
	}
	env := slices.IndexFunc(a.envs, func(e environment) bool { return e.Name == config.Environment })
	if env < 0 || config.Environment == "" || a.envsPath == "" || a.library.root == "" || a.envsProblem != "" || a.requestsProblem != "" {
		return nil, errors.New(locales.ProblemTokenEnvironment())
	}
	if s := a.collectionRecording; s != nil && (s.Active || s.Busy) {
		return nil, errors.New(locales.ProblemTokenRecordingPrepare())
	}
	link := w.analysis.Links[index]
	p := &tokenLinkPlan{ID: uuid.New().String(), Environment: config.Environment, Variable: config.Variable, before: map[string][]byte{}, after: map[string]savedRequest{}}
	p.ResetBeforeSetup = request.TokenSource{Environment: config.Environment, Variable: config.Variable}
	p.folders, _ = json.Marshal(a.folders, json.Deterministic(true))
	p.globals, _ = json.Marshal(a.globals, json.Deterministic(true))
	p.environment, _ = json.Marshal(a.envs[env], json.Deterministic(true))
	p.SourcePre, p.SourcePost, p.ConsumerPre = tokenLinkScripts(link.Path, config.Environment, config.Variable)
	for _, id := range append([]int{link.Source}, link.Consumers...) {
		at := slices.IndexFunc(w.flows, func(f flow) bool { return f.id == id })
		if at < 0 {
			return nil, errors.New(locales.ProblemEvidenceGone())
		}
		matches := a.matchingRequestsWithVars(w.flows[at], a.envs[env].values())
		matches = slices.DeleteFunc(matches, func(r savedRequest) bool {
			return r.Collection != config.Collection && (config.Collection == "" || !strings.HasPrefix(r.Collection, config.Collection+"/"))
		})
		if len(matches) != 1 || matches[0].ID == "" {
			return nil, errors.New(locales.ProblemTokenMatch())
		}
		r := matches[0]
		if id != link.Source && r.ID == p.Source {
			return nil, errors.New(locales.ProblemTokenSame())
		}
		if _, ok := p.after[r.ID]; ok {
			continue
		}
		p.before[r.ID], _ = json.Marshal(r, json.Deterministic(true))
		if id == link.Source {
			if slices.ContainsFunc(r.TokenSources, func(s request.TokenSource) bool { return s.Environment != config.Environment }) {
				return nil, errors.New(locales.ProblemTokenLinked())
			}
			p.Source = r.ID
			r.TokenSources = append(slices.Clone(r.TokenSources), p.ResetBeforeSetup)
			r.Pre = p.SourcePre + "\n;\n" + r.Pre
			r.Post += "\n;\n" + p.SourcePost
		} else {
			vars := a.inheritance(r.Collection).Values(a.envs[env].values())
			var err error
			r, err = linkBearerRequest(r, vars, link.token, "{{"+config.Variable+"}}")
			if err != nil {
				return nil, err
			}
			r.Pre += "\n;\n" + p.ConsumerPre
			p.Consumers = append(p.Consumers, r.ID)
		}
		p.after[r.ID] = r
	}
	if err := a.checkTokenLinkPlan(p); err != nil {
		return nil, err
	}
	return p, nil
}

func (a *app) checkTokenLinkPlan(p *tokenLinkPlan) error {
	if a.envsProblem != "" || a.requestsProblem != "" || a.quitting() {
		return errors.New(locales.ProblemStorageUnavailable())
	}
	if s := a.collectionRecording; s != nil && (s.Active || s.Busy) {
		return errors.New(locales.ProblemTokenRecording())
	}
	if a.varsOpen && !a.varsGlobals && (a.varsChoice == p.Environment || a.varsName == p.Environment) {
		return errors.New(locales.ProblemTokenEditor())
	}
	for _, d := range a.documents {
		if _, affected := p.before[d.assetID]; affected && (d.dirty() || d.composeWaiting) {
			return errors.New(locales.ProblemDraftsOpen())
		}
	}
	for id, before := range p.before {
		at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == id })
		if at < 0 {
			return errors.New(locales.ProblemTargetRemoved())
		}
		now, _ := json.Marshal(a.requests[at], json.Deterministic(true))
		if !bytes.Equal(now, before) {
			return errors.New(locales.ProblemTargetChanged())
		}
	}
	folders, _ := json.Marshal(a.folders, json.Deterministic(true))
	if !bytes.Equal(folders, p.folders) {
		return errors.New(locales.ProblemCollectionChanged())
	}
	globals, _ := json.Marshal(a.globals, json.Deterministic(true))
	if !bytes.Equal(globals, p.globals) {
		return errors.New(locales.ProblemTokenGlobals())
	}
	at := slices.IndexFunc(a.envs, func(e environment) bool { return e.Name == p.Environment })
	if at < 0 {
		return errors.New(locales.ProblemTokenEnvironmentRemoved())
	}
	env, _ := json.Marshal(a.envs[at], json.Deterministic(true))
	if !bytes.Equal(env, p.environment) {
		return errors.New(locales.ProblemTokenEnvironmentChanged())
	}
	return nil
}

func (a *app) applyTokenLink(p *tokenLinkPlan) error {
	if err := a.checkTokenLinkPlan(p); err != nil {
		return err
	}
	if !p.reserved {
		if !a.tokenVariableAvailable(p.Variable) {
			return errors.New(locales.ProblemTokenVariableUsed())
		}
		// Dependencies first: an interrupted multi-file library save must not
		// leave executable references without their private Current slot.
		envs := slices.Clone(a.envs)
		at := slices.IndexFunc(envs, func(e environment) bool { return e.Name == p.Environment })
		envs[at].Current = maps.Clone(envs[at].Current)
		envs[at].Credentials = maps.Clone(envs[at].Credentials)
		if envs[at].Current == nil {
			envs[at].Current = map[string]string{}
		}
		if envs[at].Credentials == nil {
			envs[at].Credentials = map[string]bool{}
		}
		envs[at].Current[p.Variable] = "" // Never seed captured, potentially expired credentials.
		envs[at].Credentials[p.Variable] = true
		if err := func() error {
			f := a.localEnvs()
			f.Envs = envs
			return a.saveEnvFile(f)
		}(); err != nil {
			return errors.New(locales.ProblemTokenReserve())
		}
		a.envs = envs
		p.reserved = true
		p.environment, _ = json.Marshal(envs[at], json.Deterministic(true))
	}
	list := slices.Clone(a.requests)
	for i, r := range list {
		if next, ok := p.after[r.ID]; ok {
			list[i] = next
		}
	}
	if err := a.persistRequests(list); err != nil {
		return errors.New(locales.ProblemTokenSaveFailed())
	}
	a.refreshDocuments()
	return nil
}

// linkBearerRequest replaces the captured Bearer value with ref, the full
// {{...}} expression a send or a reference will expand.
func linkBearerRequest(r savedRequest, vars map[string]string, captured, ref string) (savedRequest, error) {
	switch r.Auth.Type {
	case "Bearer":
		if request.ExpandVars(r.Auth.Token, vars) != captured {
			return r, errors.New(locales.ProblemTokenBearer())
		}
		r.Auth.Token = ref
	case "", "None":
		h := request.ParseHeaderBlock(r.Headers)
		values := h.Values("Authorization")
		if len(values) != 1 {
			return r, errors.New(locales.ProblemTokenHeader())
		}
		scheme, value, _ := strings.Cut(request.ExpandVars(values[0], vars), " ")
		if !strings.EqualFold(scheme, "Bearer") || strings.TrimLeft(value, " ") != captured {
			return r, errors.New(locales.ProblemTokenAuth())
		}
		lines := strings.Split(r.Headers, "\n")
		for i, line := range lines {
			key, _, ok := strings.Cut(line, ":")
			if ok && strings.EqualFold(strings.TrimSpace(key), "Authorization") {
				lines[i] = key + ": Bearer " + ref
			}
		}
		r.Headers = strings.Join(lines, "\n")
		r.HeaderList = slices.Clone(r.HeaderList)
		for i := range r.HeaderList {
			if !r.HeaderList[i].Disabled && strings.EqualFold(strings.TrimSpace(r.HeaderList[i].Name), "Authorization") {
				r.HeaderList[i].Value = "Bearer " + ref
			}
		}
	default:
		return r, errors.New(locales.ProblemTokenInherited())
	}
	return r, nil
}

// tokenLinkMarker opens each script a token link writes into a collection.
const tokenLinkMarker = "// " + brand.Name + " token link:"

func tokenLinkScripts(path []string, environment, variable string) (pre, post, consumer string) {
	key, _ := json.Marshal(variable)
	env, _ := json.Marshal(environment)
	segments, _ := json.Marshal(path)
	guard := fmt.Sprintf(`if (pm.environment.name !== %s || !pm.environment.has(%s)) {
  throw new Error("Select the token link environment with its local Current slot");
}`, env, key)
	pre = fmt.Sprintf(tokenLinkMarker+" clear before login, including network/script failures.\n(function () {\n%s\npm.environment.set(%s, \"\");\n})();", guard, key)
	post = fmt.Sprintf(tokenLinkMarker+` guarded extraction; no captured credential is embedded.
(function () {
%s
pm.environment.set(%s, "");
if (pm.response.code < 200 || pm.response.code >= 300) throw new Error("Token source did not succeed");
var value;
try { value = pm.response.json(); } catch (_) { throw new Error("Token source response is not valid JSON"); }
%s.forEach(function (part) {
  if (value === null || typeof value !== "object" || !Object.prototype.hasOwnProperty.call(value, part)) {
    throw new Error("Token response field is missing");
  }
  value = value[part];
});
if (typeof value !== "string" || value.length < 16 || value.length > 8192 || !/^[A-Za-z0-9._~+\/-]+=*$/.test(value)) {
  throw new Error("Token response field is not a valid Bearer token");
}
pm.environment.set(%s, value);
})();`, guard, key, segments, key)
	consumer = fmt.Sprintf(tokenLinkMarker+` require login first; reject shadowed or empty tokens.
(function () {
%s
var value = pm.environment.get(%s);
if (typeof value !== "string" || value.length < 16 || value.length > 8192 || !/^[A-Za-z0-9._~+\/-]+=*$/.test(value) || pm.variables.get(%s) !== value) {
  throw new Error("Run the token source successfully before this request");
}
})();`, guard, key, key)
	return
}
