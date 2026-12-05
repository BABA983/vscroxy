package request

import (
	"cmp"
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/vault"
	"github.com/dop251/goja"
)

// Chai 4.5.0 (MIT, see THIRD_PARTY_NOTICES.md) is pm.expect, as in Postman.
//
//go:embed js/chai.js
var chaiSource string

// Ajv 6.12.6 is the Postman-compatible JSON Schema validator (MIT, see
// THIRD_PARTY_NOTICES.md). Load its unmodified browser build as a private
// CommonJS module, only when a script uses a schema assertion.
//
//go:embed js/ajv.js
var ajvSource string

// Lodash is loaded on first require, with separate exports per script runtime.
// Its unmodified CommonJS build is MIT-licensed (see THIRD_PARTY_NOTICES.md).
//
//go:embed js/lodash.js
var lodashSource string

// CryptoJS 4.2.0 is Postman's crypto-js, loaded on first require like Lodash
// (MIT, see THIRD_PARTY_NOTICES.md). Its random numbers come from Go.
//
//go:embed js/crypto-js.js
var cryptoJSSource string

// Moment 2.31.0 is the latest 2.x release in the line Postman's sandbox pins
// (2.30.1), its unmodified minified browser build without locales (MIT, see
// THIRD_PARTY_NOTICES.md). It reads the Go process's local time zone through
// Date, and loads on first require.
//
//go:embed js/moment.min.js
var momentSource string

// vendorFS holds the Postman sandbox libraries that are bundled at
// development time with esbuild, and the browserify Node builtins Postman's
// sandbox exposes. js/sandbox/build.sh regenerates them from the pinned npm
// inputs; nothing is downloaded or compiled at runtime.
//
//go:embed js/vendor
var vendorFS embed.FS

//go:embed js/pm.js
var pmSource string

// Libraries are the modules require loads built in; an addon cannot take
// one of these names.
var Libraries = []string{
	"ajv", "assert", "atob", "backbone", "btoa", "buffer", "chai", "cheerio",
	"crypto-js", "csv-parse/lib/sync", "events", "fs", "json", "liquid-json",
	"lodash", "moment", "os", "path", "postman-collection", "process",
	"_process", "punycode", "querystring", "stream", "string_decoder", "timers",
	"tv4", "url", "util", "uuid", "xml2js",
}

// The libraries compile once; every script still gets a fresh runtime.
var (
	chaiProgram = sync.OnceValue(func() *goja.Program { return goja.MustCompile("chai.js", chaiSource, false) })
	ajvProgram  = sync.OnceValue(func() *goja.Program {
		return goja.MustCompile("ajv.js", "(function () { var module = {exports: {}}, exports = module.exports;\n"+ajvSource+"\nreturn module.exports; })()", false)
	})
	lodashProgram = sync.OnceValue(func() *goja.Program {
		return goja.MustCompile("lodash.js", "(function () { var module = {exports: {}}, exports = module.exports;\n"+lodashSource+"\nreturn module.exports; })()", false)
	})
	cryptoJSProgram = sync.OnceValue(func() *goja.Program {
		return goja.MustCompile("crypto-js.js", "(function (crypto) { var module = {exports: {}}, exports = module.exports;\n"+
			"var require = function (name) { if (name === \"crypto\") return crypto; throw new Error(\"Cannot find module \" + name); };\n"+
			cryptoJSSource+"\nreturn module.exports; })", false)
	})
	momentProgram = sync.OnceValue(func() *goja.Program {
		return goja.MustCompile("moment.min.js", "(function () { var module = {exports: {}}, exports = module.exports;\n"+
			momentSource+"\nreturn module.exports; })()", false)
	})
	pmProgram = sync.OnceValue(func() *goja.Program { return goja.MustCompile("pm.js", pmSource, false) })
)

// sandboxPrograms are require's built-in modules other than the libraries
// with their own host setup (chai, lodash, crypto-js and moment). Each bundle
// is a CommonJS module; it is compiled once, on the first require, and every
// script runtime still evaluates it separately.
var (
	liquidJSONProgram = vendorProgram("liquid-json.js")
	processProgram    = vendorProgram("node/process.js")
)

var sandboxPrograms = map[string]func() *goja.Program{
	"ajv":                ajvProgram,
	"assert":             vendorProgram("node/assert.js"),
	"backbone":           vendorProgram("backbone.js"),
	"buffer":             vendorProgram("node/buffer.js"),
	"cheerio":            vendorProgram("cheerio.js"),
	"csv-parse/lib/sync": vendorProgram("csv-parse-sync.js"),
	"events":             vendorProgram("node/events.js"),
	"fs":                 vendorProgram("node/fs.js"),
	"json":               liquidJSONProgram,
	"liquid-json":        liquidJSONProgram,
	"os":                 vendorProgram("node/os.js"),
	"path":               vendorProgram("node/path.js"),
	"postman-collection": vendorProgram("postman-collection.js"),
	"process":            processProgram,
	"_process":           processProgram,
	"punycode":           vendorProgram("node/punycode.js"),
	"querystring":        vendorProgram("node/querystring.js"),
	"stream":             vendorProgram("node/stream.js"),
	"string_decoder":     vendorProgram("node/string_decoder.js"),
	"timers":             vendorProgram("node/timers.js"),
	"tv4":                vendorProgram("tv4.js"),
	"url":                vendorProgram("node/url.js"),
	"util":               vendorProgram("node/util.js"),
	"uuid":               vendorProgram("uuid.js"),
	"xml2js":             vendorProgram("xml2js.js"),
}

// vendorProgram compiles one embedded CommonJS bundle when it is first
// required, wrapped so its module.exports is the value require returns.
func vendorProgram(file string) func() *goja.Program {
	return sync.OnceValue(func() *goja.Program {
		src, err := vendorFS.ReadFile("js/vendor/" + file)
		if err != nil {
			panic(err)
		}
		return goja.MustCompile(file, "(function () { var module = {exports: {}}, exports = module.exports;\n"+
			string(src)+"\nreturn module.exports; })()", false)
	})
}

// TestResult is one assertion a request script or check made. Error says
// why a failed one failed; a skipped test (pm.test.skip) passes. Expected and
// Actual hold the two sides the assertion compared. HasDiff asks for a
// side-by-side view; a script's Chai assertion sets it when both sides exist.
type TestResult struct {
	Name     string
	Pass     bool
	Error    string `json:",omitempty"`
	Skipped  bool   `json:",omitempty"`
	Expected string `json:",omitempty"`
	Actual   string `json:",omitempty"`
	HasDiff  bool   `json:",omitempty"`
}

// Prepared is a request ready to send, and what pm.request edits: what a
// pre-request script changes is what the proxy sends.
type Prepared struct {
	Method   string
	URL      string
	Body     string
	BodyMode string
	// BodyFile is the source of a Binary body. Code generators that can
	// reference a file read it instead of inlining the bytes.
	BodyFile string
	// Form is the enabled multipart form after variable expansion, in the
	// authored order. Code generators and pm.request.body read it instead of
	// decoding the encoded body, and never read the files it names.
	Form []Field
	// Stream is set when the body is a Binary file or a multipart form with
	// a file field. Its file contents are read only by the network send;
	// Body stays empty for these bodies.
	Stream *BodyStream
	Header http.Header
	// bodyContentType is the exact Content-Type the encoded body needs,
	// including a multipart boundary. GeneratedHeaders reports the type
	// Prepare adds; this field keeps the value only the encoder knows.
	bodyContentType string
	// Auth is the effective auth a pre-request script edits in place: it points
	// at the request Execute sends, never at the saved document. Nil where no
	// auth is edited.
	Auth *Auth
	// Only pre-script templates record explicit overrides of generated fields.
	editedHeaders map[string]bool
	editedBody    bool
}

// Get is the request header named.
func (r *Prepared) Get(name string) string { return r.Header.Get(name) }

// BodySource is Stream as the capture package's body source, or nil. A nil
// *BodyStream must not become a non-nil interface.
func (r *Prepared) BodySource() capture.BodySource {
	if r.Stream == nil {
		return nil
	}
	return r.Stream
}

// Set sets a request header.
func (r *Prepared) Set(name, value string) {
	r.Header.Set(name, value)
	r.edited(name)
}

// Add adds a request header, keeping the ones of that name.
func (r *Prepared) Add(name, value string) {
	r.Header.Add(name, value)
	r.edited(name)
}

// Remove drops a request header.
func (r *Prepared) Remove(name string) {
	r.Header.Del(name)
	r.edited(name)
}

func (r *Prepared) edited(name string) {
	if r.editedHeaders != nil {
		r.editedHeaders[http.CanonicalHeaderKey(name)] = true
	}
}

// jsResponse is the response pm.response is built from. A rule script's
// response is editable: its code, headers and body change what the client
// gets.
type jsResponse struct {
	Status int
	Body   string
	// Base64 is the exact body bytes, for a body that is binary or not valid
	// UTF-8; empty means Body holds them.
	Base64   string
	Header   http.Header
	Millis   int
	Bytes    int
	editable bool
}

// Write is a script's change to a variable scope the run does not own:
// "global", "collection" (the collection at Path) or "vault". The app saves
// them; a Runner applies them to the requests after this one.
type Write struct {
	Scope string
	Path  string
	Name  string
	Value string
	Unset bool
}

// Variables applies w to a scope's variable rows: a set writes the first
// enabled row's Current value or adds a local row, and an unset clears the
// Current value so the Initial value applies again. A row that only existed
// locally disappears. Initial values are the shared asset's and stay untouched.
func (w Write) Variables(vars []Variable) []Variable {
	if w.Unset {
		vars = slices.Clone(vars)
		var out []Variable
		for _, v := range vars {
			if strings.TrimSpace(v.Name) != w.Name {
				out = append(out, v)
				continue
			}
			v.Current = ""
			if !v.Local {
				out = append(out, v)
			}
		}
		return out
	}
	vars = slices.Clone(vars)
	for i, v := range vars {
		if strings.TrimSpace(v.Name) == w.Name && !v.Disabled {
			vars[i].Current = w.Value
			return vars
		}
	}
	return append(vars, Variable{Name: w.Name, Current: w.Value, Local: true})
}

// scriptRun is the state the scripts of one send share: the variable scopes
// they read and write, the assertions they made and what they logged.
type scriptRun struct {
	// vars are the environment's and this run's values, what
	// pm.environment.set writes; locals are pm.variables.
	vars, locals map[string]string
	// The Initial values behind the effective maps, so an unset falls back
	// to them instead of leaving the name undefined for later steps.
	environmentInitial, globalsInitial, collectionInitial map[string]string
	// data is the Runner data file's row, pm.iterationData.
	data map[string]string
	// typed holds the values scripts set by scope, so get and toObject keep
	// numbers, booleans, objects and arrays. The string maps remain the
	// expansion and persistence form.
	typed map[string]map[string]any
	// globals and collection are written through and reported as writes;
	// folders are the values of the folders below the collection.
	globals, collection, folders map[string]string
	root                         string
	written                      map[string]bool
	writes                       []Write
	tests                        []TestResult
	logs                         []string
	phase                        string
	console                      []ConsoleMessage
	info                         scriptInfo
	skipped                      bool
	// scriptsDenied comes from the project's trust decision. Every phase of
	// this send skips its code, while Checks and the request still run.
	scriptsDenied bool
	next          *string
	// readOnly are the scopes a script may read but not write; env is
	// process.env, which only rule scripts have.
	readOnly map[string]bool
	env      map[string]string
	// mockState is a Code Mock rule's cross-request state.
	mockState map[string]string
	// addons are the user's modules require loads by name, as source.
	addons map[string]string
	// file names the script in errors, by its phase when empty; sourceMap
	// maps a converted module's lines back to the file as written.
	file, sourceMap string
	// target is the URL the scripts' request goes to, for the vault. send and
	// vault are nil where a run cannot offer them. jar is the send's cookie
	// jar, nil where a run has none.
	target  func() string
	send    func(*Prepared) (capture.Flow, error)
	vault   func(name, host string) (string, error)
	secrets map[string]*string
	jar     http.CookieJar
	// mark is pm.vscroxy.mark, nil where a run cannot mark a capture row.
	mark func(color string, strike bool)
	// call is pm.execution.runRequest, nil where the run cannot call requests.
	// calls counts the calls this send's scripts made.
	call  func(ref string, overrides map[string]string) (Execution, error)
	calls int
}

// cookieRemover is a cookie jar that removes cookies by name or host. The
// app's store is one; pm.cookies.jar().unset and clear need it.
type cookieRemover interface {
	RemoveCookie(u *url.URL, name string)
	ClearDomain(u *url.URL)
}

type scriptInfo struct {
	Iteration   int      `json:"iteration"`
	Iterations  int      `json:"iterationCount"`
	RequestName string   `json:"requestName"`
	RequestID   string   `json:"requestId"`
	Environment string   `json:"environment"`
	Location    []string `json:"location"`
}

// Console output is bounded independently of the retained response payload.
// Variable changes name the key, not its potentially secret value.
type ConsoleMessage struct {
	Phase string
	Kind  string
	Text  string
}

func (r *scriptRun) message(kind, text string) {
	if len(r.console) < 200 {
		if len(text) > 4096 {
			text = strings.ToValidUTF8(text[:4096], "�") + "… [truncated]"
		}
		r.console = append(r.console, ConsoleMessage{r.phase, kind, text})
	} else if len(r.console) == 200 {
		r.console = append(r.console, ConsoleMessage{r.phase, "warning", "Console output truncated (200 entries, 4096 bytes per entry)."})
	}
}

// effective is what {{name}} reads now: locals over the environment, over
// the nearest folder, over the collection, over globals.
func (r *scriptRun) effective() map[string]string {
	values := map[string]string{}
	for _, scope := range []map[string]string{r.globals, r.collection, r.folders, r.vars, r.data, r.locals} {
		maps.Copy(values, scope)
	}
	return values
}

// effectiveValues is effective with the typed values scripts set, for
// pm.variables.get and toObject.
func (r *scriptRun) effectiveValues() map[string]any {
	values := map[string]any{}
	add := func(scope map[string]string, typed map[string]any) {
		for name, value := range scope {
			values[name] = value
		}
		for name, value := range typed {
			values[name] = value
		}
	}
	add(r.globals, r.typedScope("globals"))
	add(r.collection, r.typedScope("collectionVariables"))
	add(r.folders, nil)
	add(r.vars, r.typedScope("environment"))
	add(r.data, r.typedScope("iterationData"))
	add(r.locals, r.typedScope("variables"))
	return values
}

// scope is the map a pm.* scope name reads and writes.
func (r *scriptRun) scope(name string) map[string]string {
	for _, m := range []*map[string]string{&r.vars, &r.locals, &r.globals, &r.collection} {
		if *m == nil {
			*m = map[string]string{}
		}
	}
	switch name {
	case "environment":
		return r.vars
	case "variables":
		return r.locals
	case "globals":
		return r.globals
	case "collectionVariables":
		return r.collection
	case "iterationData":
		return r.data
	}
	return nil
}

// typedScope is the typed overlay for a pm.* scope.
func (r *scriptRun) typedScope(name string) map[string]any {
	if r.typed == nil {
		r.typed = map[string]map[string]any{}
	}
	if r.typed[name] == nil {
		r.typed[name] = map[string]any{}
	}
	return r.typed[name]
}

// scopeValues is one scope's string values with its typed overlay.
func (r *scriptRun) scopeValues(name string) map[string]any {
	values := map[string]any{}
	for key, value := range r.scope(name) {
		values[key] = value
	}
	for key, value := range r.typedScope(name) {
		values[key] = value
	}
	return values
}

// initial returns the Initial values behind a scope's effective map. Locals
// and iteration data have none.
func (r *scriptRun) initial(scope string) map[string]string {
	switch scope {
	case "environment":
		return r.environmentInitial
	case "globals":
		return r.globalsInitial
	case "collectionVariables":
		return r.collectionInitial
	}
	return nil
}

func (r *scriptRun) set(scope, name, value string, unset bool) error {
	return r.setValue(scope, name, value, value, unset)
}

// setValue stores both the string expansion form and the typed value scripts
// read back. Writes and files use text, as Postman does.
func (r *scriptRun) setValue(scope, name string, value any, text string, unset bool) error {
	if name == "" {
		return errors.New("variable names cannot be empty")
	}
	m := r.scope(scope)
	if m == nil || scope == "iterationData" || r.readOnly[scope] {
		return fmt.Errorf("pm.%s is read-only", scope)
	}
	if scope == "collectionVariables" && r.root == "" {
		return errors.New("pm.collectionVariables: this request is not saved in a collection")
	}
	typed := r.typedScope(scope)
	if unset {
		delete(typed, name)
		if initial, ok := r.initial(scope)[name]; ok {
			m[name] = initial
		} else {
			delete(m, name)
		}
	} else {
		m[name] = text
		typed[name] = value
	}
	if r.written == nil {
		r.written = map[string]bool{}
	}
	r.written[name] = true
	switch scope {
	case "environment":
		if unset {
			r.writes = append(r.writes, Write{Scope: "environment", Name: name, Unset: true})
		} else {
			// A set after an unset leaves the variable defined; do not let
			// the earlier unset delete the new Current value afterwards.
			r.writes = slices.DeleteFunc(r.writes, func(w Write) bool {
				return w.Scope == "environment" && w.Name == name && w.Unset
			})
		}
	case "globals":
		r.writes = append(r.writes, Write{Scope: "global", Name: name, Value: text, Unset: unset})
	case "collectionVariables":
		r.writes = append(r.writes, Write{Scope: "collection", Path: r.root, Name: name, Value: text, Unset: unset})
	}
	call := "pm." + scope + ".set"
	if unset {
		call = "pm." + scope + ".unset"
	}
	r.message("variable", call+"("+name+")")
	return nil
}

func (r *scriptRun) secret(op, name, value string) (goja.Value, string, error) {
	if r.vault == nil {
		return nil, "", errors.New("pm.vault: scripts may not use the vault; turn on “Let scripts use pm.vault” in Vault…")
	}
	if name == "" {
		return nil, "", errors.New("pm.vault: the secret name is empty")
	}
	if r.secrets == nil {
		r.secrets = map[string]*string{}
	}
	switch op {
	case "get":
		if v, ok := r.secrets[name]; ok {
			if v == nil {
				return goja.Undefined(), "", nil
			}
			return nil, *v, nil
		}
		v, err := r.vault(name, hostOf(r.target()))
		if errors.Is(err, vault.ErrNotFound) {
			return goja.Undefined(), "", nil
		}
		if err != nil {
			return nil, "", fmt.Errorf("pm.vault.get(%s): %w", name, err)
		}
		return nil, v, nil
	case "set", "unset":
		w := Write{Scope: "vault", Name: name, Value: value, Unset: op == "unset"}
		r.secrets[name] = &w.Value
		if w.Unset {
			r.secrets[name] = nil
		}
		r.writes = append(r.writes, w)
		r.message("variable", "pm.vault."+op+"("+name+")")
		return goja.Undefined(), "", nil
	}
	return nil, "", fmt.Errorf("pm.vault.%s is not supported", op)
}

// runScript executes src. objects hands pm the request ("req", a *Prepared)
// and response ("res", a *jsResponse) behind pm.request and pm.response.
func runScript(src string, run *scriptRun, objects map[string]any) error {
	return runScriptContext(context.Background(), src, run, objects)
}

// Script limits. The budget is CPU-bound time, paused while the script waits
// on the network or a timer; a script may wait at most maxScriptWait of real
// time in timers.
const (
	scriptBudget  = 10 * time.Second
	maxScriptWait = 10 * time.Second
)

// budget is a script's CPU-bound time, paused while pm.sendRequest waits on the
// network or a timer sleeps.
type budget struct {
	mu        sync.Mutex
	remaining time.Duration
	started   time.Time
	timer     *time.Timer
	expire    func()
}

func newBudget(d time.Duration, expire func()) *budget {
	b := &budget{remaining: d, expire: expire}
	b.resume()
	return b
}

func (b *budget) pause() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil && b.timer.Stop() {
		b.remaining -= time.Since(b.started)
	}
	b.timer = nil
}

func (b *budget) resume() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.started, b.timer = time.Now(), time.AfterFunc(max(b.remaining, 0), b.expire)
}

// scriptTimer is one pending setTimeout, setImmediate or setInterval. due and
// interval are milliseconds from the script's start; callbacks run after the
// script body, in due order, and a delay really waits, bounded by
// maxScriptWait.
type scriptTimer struct {
	id, due, interval, seq int64
	fn                     goja.Callable
	args                   []goja.Value
}

// scriptTimers is one script execution's timer queue. It is created per
// runScriptContext, so timers never cross scripts or runs.
type scriptTimers struct {
	vm      *goja.Runtime
	nextID  int64
	nextSeq int64
	now     int64
	entries []*scriptTimer
}

func newScriptTimers(vm *goja.Runtime) *scriptTimers { return &scriptTimers{vm: vm} }

func (t *scriptTimers) set(call goja.FunctionCall, interval bool) goja.Value {
	fn, ok := goja.AssertFunction(call.Argument(0))
	if !ok {
		panic(t.vm.NewTypeError("callback is not a function"))
	}
	delay := int64(0)
	if len(call.Arguments) > 1 {
		delay = max(call.Argument(1).ToInteger(), 0)
	}
	t.nextID++
	t.nextSeq++
	timer := &scriptTimer{id: t.nextID, due: t.now + delay, seq: t.nextSeq, fn: fn,
		args: slices.Clone(call.Arguments[2:])}
	if interval {
		timer.interval = max(delay, 1)
	}
	t.entries = append(t.entries, timer)
	return t.vm.ToValue(timer.id)
}

func (t *scriptTimers) immediate(call goja.FunctionCall) goja.Value {
	fn, ok := goja.AssertFunction(call.Argument(0))
	if !ok {
		panic(t.vm.NewTypeError("callback is not a function"))
	}
	t.nextID++
	t.nextSeq++
	t.entries = append(t.entries, &scriptTimer{id: t.nextID, due: t.now, seq: t.nextSeq, fn: fn,
		args: slices.Clone(call.Arguments[1:])})
	return t.vm.ToValue(t.nextID)
}

// clear removes a timeout, interval or immediate by the id its setter
// returned. Like a browser, clearTimeout and clearInterval are aliases.
func (t *scriptTimers) clear(id goja.Value) {
	n := id.ToInteger()
	t.entries = slices.DeleteFunc(t.entries, func(timer *scriptTimer) bool { return timer.id == n })
}

// drain runs queued timers until none are left, or until promise settles.
// A callback can schedule more timers; the budget interrupts a loop that
// never lets the script finish, and maxScriptWait bounds the real waits.
func (t *scriptTimers) drain(ctx context.Context, clock *budget, promise *goja.Promise) error {
	waited := time.Duration(0)
	for {
		// A rejected script stops; a fulfilled one still runs timers it
		// scheduled, and a pending one may be settled by a timer.
		if promise != nil && promise.State() == goja.PromiseStateRejected {
			return nil
		}
		best := -1
		for i, timer := range t.entries {
			if best < 0 || timer.due < t.entries[best].due ||
				(timer.due == t.entries[best].due && timer.seq < t.entries[best].seq) {
				best = i
			}
		}
		if best < 0 {
			return nil
		}
		timer := t.entries[best]
		if delay := time.Duration(timer.due-t.now) * time.Millisecond; delay > 0 {
			if waited+delay > maxScriptWait {
				return fmt.Errorf("script timers waited %s; the limit is %s", waited+delay, maxScriptWait)
			}
			clock.pause()
			err := sleepContext(ctx, delay)
			clock.resume()
			waited += delay
			if err != nil {
				return err
			}
		}
		t.now = max(t.now, timer.due)
		if timer.interval > 0 {
			timer.due = t.now + timer.interval
		} else {
			t.entries = slices.Delete(t.entries, best, best+1)
		}
		if _, err := timer.fn(goja.Undefined(), timer.args...); err != nil {
			return err
		}
	}
}

// sleepContext waits for d or the script's cancellation.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Bound user scripts as well as network I/O. Interrupt also lets Runner cancel
// a script loop without leaving a goroutine (or the UI thread) stuck in Goja.
func runScriptContext(ctx context.Context, src string, run *scriptRun, objects map[string]any) error {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	vm := goja.New()
	clock := newBudget(scriptBudget, func() { vm.Interrupt(context.DeadlineExceeded) })
	defer clock.pause()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	defer stop()
	if _, err := vm.RunProgram(chaiProgram()); err != nil {
		return err
	}
	chai := vm.Get("chai")
	vm.GlobalObject().Delete("chai")
	timers := newScriptTimers(vm)
	host, err := run.host(ctx, vm, clock, timers, objects)
	if err != nil {
		return err
	}
	prelude, err := vm.RunProgram(pmProgram())
	if err != nil {
		return err
	}
	setup, _ := goja.AssertFunction(prelude)
	finishValue, err := setup(goja.Undefined(), vm.GlobalObject(), host, chai)
	if err != nil {
		return err
	}
	// Postman runs a script as an async function body, so top-level await
	// works. The wrapper shares the first line so error lines stay true. A
	// proxy message is passed privately, never installed on pm or the global.
	file := cmp.Or(run.file, cmp.Or(run.phase, "request")+".js")
	function, err := vm.RunScript(file, "(async function (__proxyMessage) {"+src+"\n})\n"+run.sourceMap)
	if err != nil {
		return err
	}
	execute, _ := goja.AssertFunction(function)
	argument := host.Get("message")
	if argument == nil {
		argument = goja.Undefined()
	}
	result, err := execute(goja.Undefined(), argument)
	if err != nil {
		return err
	}
	promise, _ := result.Export().(*goja.Promise)
	// finish collects the tests the script made, including from timers, so
	// tests before a later error are still reported.
	finish := func() error {
		fn, _ := goja.AssertFunction(finishValue)
		tests, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		results := tests.ToObject(vm)
		for i := range int(results.Get("length").ToInteger()) {
			t := results.Get(strconv.Itoa(i)).ToObject(vm)
			run.tests = append(run.tests, TestResult{Name: t.Get("name").String(), Pass: t.Get("pass").ToBoolean(),
				Error: t.Get("error").String(), Skipped: t.Get("skipped").ToBoolean(),
				Expected: clippedDiff(t.Get("expected").String()), Actual: clippedDiff(t.Get("actual").String()),
				HasDiff: t.Get("hasDiff").ToBoolean()})
		}
		return nil
	}
	if promise != nil && promise.State() == goja.PromiseStateRejected {
		_ = finish()
		return errors.New(scriptError(promise.Result(), file))
	}
	// Timers run after the script body, as Postman waits for its timer queue
	// before finishing the execution and reporting tests. A pending promise
	// can be resolved by a timer; one that never settles is an error below.
	if err := timers.drain(ctx, clock, promise); err != nil {
		_ = finish()
		return err
	}
	if promise != nil && promise.State() == goja.PromiseStateRejected {
		_ = finish()
		return errors.New(scriptError(promise.Result(), file))
	}
	if err := finish(); err != nil {
		return err
	}
	switch {
	case promise == nil:
		return nil
	case promise.State() == goja.PromiseStatePending:
		return errors.New("the script awaited something that never finished")
	}
	return nil
}

// diffMark ends a side too large to show side by side. A script already
// clips its text; clip the exported bytes too so UTF-8 cannot exceed 64 KiB.
const diffMark = "\n... [truncated]"

func clippedDiff(s string) string {
	if len(s) <= 64<<10 {
		return s
	}
	end := 64<<10 - len(diffMark)
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + diffMark
}

// scriptError is a rejected script's error with the line in the script
// that threw, skipping frames inside Chai and the pm library.
func scriptError(reason goja.Value, file string) string {
	obj, ok := reason.(*goja.Object)
	if !ok {
		return "Uncaught " + reason.String()
	}
	stack := obj.Get("stack")
	if stack == nil || goja.IsUndefined(stack) {
		return reason.String()
	}
	lines := strings.Split(stack.String(), "\n")
	message := cmp.Or(reason.String(), lines[0])
	for _, line := range lines[1:] {
		if at := strings.TrimSpace(line); strings.Contains(at, file+":") {
			return message + " " + at
		}
	}
	return message
}

// host is what pm.js builds pm.* from.
func (run *scriptRun) host(ctx context.Context, vm *goja.Runtime, clock *budget, timers *scriptTimers, objects map[string]any) (*goja.Object, error) {
	pairs := func(h http.Header) goja.Value {
		var list []any
		for _, key := range slices.Sorted(maps.Keys(h)) {
			for _, value := range h[key] {
				list = append(list, vm.NewArray(key, value))
			}
		}
		return vm.NewArray(list...)
	}
	object := func(m map[string]string) *goja.Object {
		obj := vm.NewObject()
		for _, key := range slices.Sorted(maps.Keys(m)) {
			obj.Set(key, m[key])
		}
		return obj
	}
	objectValues := func(m map[string]any) *goja.Object {
		obj := vm.NewObject()
		for _, key := range slices.Sorted(maps.Keys(m)) {
			obj.Set(key, vm.ToValue(m[key]))
		}
		return obj
	}
	if run.target == nil {
		run.target = func() string { return "" }
	}
	event := "test"
	switch {
	case strings.HasPrefix(run.phase, "pre-request"):
		event = "prerequest"
	case run.phase == "request" || run.phase == "response" || run.phase == "message": // a rule script's hook
		event = run.phase
	}
	info := run.info
	info.Iterations = max(info.Iterations, 1)
	if info.Location == nil {
		info.Location = []string{}
	}
	h := vm.NewObject()
	set := func(name string, value any) { h.Set(name, value) }
	// library loads one of the bundled Postman sandbox modules on first
	// require; pm.js caches the exports for the rest of this script.
	set("library", func(name string) (goja.Value, error) {
		program, ok := sandboxPrograms[name]
		if !ok {
			return goja.Undefined(), nil
		}
		return vm.RunProgram(program())
	})
	// random fills a typed array for crypto.getRandomValues, which uuid uses.
	set("random", func(array *goja.Object) *goja.Object {
		length := int(array.Get("length").ToInteger())
		for i := 0; i < length; i += 4 {
			var bytes [4]byte
			_, _ = rand.Read(bytes[:])
			for j := range 4 {
				if i+j >= length {
					break
				}
				array.Set(strconv.Itoa(i+j), int64(bytes[j]))
			}
		}
		return array
	})
	// Timers are script-scoped and virtual: callbacks run in due order after
	// the body, without sleeping. The budget still bounds the work.
	set("setTimeout", func(call goja.FunctionCall) goja.Value { return timers.set(call, false) })
	set("setInterval", func(call goja.FunctionCall) goja.Value { return timers.set(call, true) })
	set("setImmediate", func(call goja.FunctionCall) goja.Value { return timers.immediate(call) })
	set("clearTimeout", func(id goja.Value) { timers.clear(id) })
	set("clearInterval", func(id goja.Value) { timers.clear(id) })
	set("clearImmediate", func(id goja.Value) { timers.clear(id) })
	if run.mark != nil {
		set("mark", func(color string, strike bool) error {
			if color != "" && !slices.Contains(capture.MarkColorNames, color) {
				return fmt.Errorf("mark color must be one of %s", strings.Join(capture.MarkColorNames, ", "))
			}
			run.mark(color, strike)
			return nil
		})
	}
	set("ajv", func() (goja.Value, error) { return vm.RunProgram(ajvProgram()) })
	set("lodash", func() (goja.Value, error) { return vm.RunProgram(lodashProgram()) })
	set("moment", func() (goja.Value, error) { return vm.RunProgram(momentProgram()) })
	set("cryptojs", func() (goja.Value, error) {
		load, err := vm.RunProgram(cryptoJSProgram())
		if err != nil {
			return nil, err
		}
		fn, _ := goja.AssertFunction(load)
		random := vm.NewObject()
		random.Set("getRandomValues", func(array *goja.Object) *goja.Object {
			for i := range int(array.Get("length").ToInteger()) {
				var b [4]byte
				_, _ = rand.Read(b[:])
				array.Set(strconv.Itoa(i), binary.LittleEndian.Uint32(b[:]))
			}
			return array
		})
		return fn(goja.Undefined(), random)
	})
	if run.env != nil {
		set("env", object(run.env))
	}
	if run.mockState != nil {
		set("mockState", map[string]any{
			"get": func(name string) goja.Value {
				if value, ok := run.mockState[name]; ok {
					return vm.ToValue(value)
				}
				return goja.Undefined()
			},
			"set":    func(name, value string) { run.mockState[name] = value },
			"unset":  func(name string) { delete(run.mockState, name) },
			"clear":  func() { clear(run.mockState) },
			"object": func() goja.Value { return object(run.mockState) },
		})
	}
	// addon compiles an addon, an ES or CommonJS module, as a function of
	// module, exports and require; pm.js runs it once per script and caches
	// what it exports.
	set("addon", func(name string) (goja.Value, error) {
		src, ok := run.addons[name]
		if !ok {
			return goja.Undefined(), nil
		}
		m, err := addonModule(name, src)
		if err != nil {
			return nil, fmt.Errorf("addon %q: %w", name, err)
		}
		// goja reads the source map from the last line before "})".
		return vm.RunScript("addons/"+name+".js", "(function (module, exports, require) {"+m.code+"\n"+m.sourceMap+"\n})")
	})
	set("info", map[string]any{
		"eventName": event, "iteration": info.Iteration, "iterationCount": info.Iterations,
		"requestName": info.RequestName, "requestId": info.RequestID, "environment": info.Environment,
		"location": vm.NewArray(func() []any {
			var parts []any
			for _, p := range info.Location {
				parts = append(parts, p)
			}
			return parts
		}()...),
	})
	set("get", func(scope, name string) goja.Value {
		if scope == "variables" {
			if v, ok := run.effectiveValues()[name]; ok {
				return vm.ToValue(v)
			}
			return goja.Undefined()
		}
		if v, ok := run.typedScope(scope)[name]; ok {
			return vm.ToValue(v)
		}
		if v, ok := run.scope(scope)[name]; ok {
			return vm.ToValue(v)
		}
		return goja.Undefined()
	})
	set("object", func(scope string) *goja.Object {
		if scope == "variables" {
			return objectValues(run.effectiveValues())
		}
		return objectValues(run.scopeValues(scope))
	})
	set("set", func(scope, name string, value goja.Value, text string) error {
		return run.setValue(scope, name, value.Export(), text, false)
	})
	set("unset", func(scope, name string) error { return run.set(scope, name, "", true) })
	set("clear", func(scope string) error {
		for _, name := range slices.Sorted(maps.Keys(run.scope(scope))) {
			if err := run.set(scope, name, "", true); err != nil {
				return err
			}
		}
		return nil
	})
	set("replaceIn", func(s string) string {
		values := run.effective()
		return ExpandVars(expandDynamic(s, values), values)
	})
	set("log", func(kind, text string) {
		if len(run.logs) < 200 {
			run.logs = append(run.logs, text[:min(len(text), 4096)])
		}
		run.message(kind, text)
	})
	set("skip", func() error {
		if event != "prerequest" {
			return errors.New("pm.execution.skipRequest only works in pre-request scripts")
		}
		run.skipped = true
		run.message("log", "pm.execution.skipRequest()")
		return nil
	})
	set("next", func(name goja.Value) {
		next := ""
		if !goja.IsNull(name) && !goja.IsUndefined(name) {
			next = name.String()
		}
		run.next = &next
	})
	set("cookies", func() goja.Value {
		var list []any
		if u, err := url.Parse(run.target()); run.jar != nil && err == nil && u.Host != "" {
			for _, c := range run.jar.Cookies(u) {
				// Keep the name the server set: a Header would canonicalise it.
				list = append(list, vm.NewArray(c.Name, c.Value))
			}
		}
		return vm.NewArray(list...)
	})
	// jar is pm.cookies.jar(): get, getAll and set on the send's cookie jar for
	// the URL the script names, and unset and clear through a cookieRemover.
	set("jar", func(op, target, name, value string) (any, error) {
		u, err := url.Parse(target)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("pm.cookies.jar(): %q is not an absolute URL", target)
		}
		if run.jar == nil {
			return nil, errors.New("pm.cookies.jar() has no cookie jar in this run")
		}
		switch op {
		case "get":
			for _, c := range run.jar.Cookies(u) {
				if c.Name == name {
					return c.Value, nil
				}
			}
			return nil, nil
		case "getAll":
			all := []map[string]string{}
			for _, c := range run.jar.Cookies(u) {
				all = append(all, map[string]string{"name": c.Name, "value": c.Value})
			}
			return all, nil
		case "set":
			run.jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value}})
			return nil, nil
		}
		remover, ok := run.jar.(cookieRemover)
		if !ok {
			return nil, errors.New("this cookie jar cannot remove cookies")
		}
		if op == "unset" {
			remover.RemoveCookie(u, name)
		} else {
			remover.ClearDomain(u)
		}
		return nil, nil
	})
	set("vault", func(op, name, value string) (goja.Value, error) {
		v, secret, err := run.secret(op, name, value)
		if v == nil && err == nil {
			return vm.ToValue(secret), nil
		}
		return v, err
	})
	set("send", func(method, target string, header [][]string, mode, body string, form []map[string]any) (goja.Value, error) {
		if run.send == nil {
			return nil, errors.New("pm.sendRequest is not available here")
		}
		var fields []Field
		for _, f := range form {
			file, _ := f["file"].(bool)
			contentType, _ := f["contentType"].(string)
			fields = append(fields, Field{Name: fmt.Sprint(f["name"]), Value: fmt.Sprint(f["value"]), File: file, ContentType: contentType})
		}
		var headers []string
		for _, pair := range header {
			if len(pair) == 2 {
				headers = append(headers, pair[0]+": "+pair[1])
			}
		}
		req, err := Request{Method: method, URL: target, Headers: strings.Join(headers, "\n"), Body: body, BodyMode: mode, Form: fields}.Prepare(nil)
		if err != nil {
			return nil, fmt.Errorf("pm.sendRequest: %w", err)
		}
		clock.pause()
		got, err := run.send(req)
		clock.resume()
		if err != nil {
			return nil, fmt.Errorf("pm.sendRequest %s %s: %w", req.Method, req.URL, err)
		}
		run.message("log", fmt.Sprintf("pm.sendRequest %s %s → %d", req.Method, req.URL, got.Status))
		return vm.ToValue(responseObject(vm, &jsResponse{Status: got.Status, Body: got.ResponseBody, Header: got.ResponseHeader, Millis: got.Millis, Bytes: got.Bytes}, pairs)), nil
	})
	set("runRequest", func(ref string, overrides [][]string) (goja.Value, error) {
		if run.call == nil {
			return nil, errors.New("pm.execution.runRequest is not available in this run")
		}
		vars := map[string]string{}
		for _, pair := range overrides {
			if len(pair) == 2 {
				vars[pair[0]] = pair[1]
			}
		}
		clock.pause()
		got, err := run.call(ref, vars)
		clock.resume()
		if err != nil {
			return nil, fmt.Errorf("pm.execution.runRequest: %w", err)
		}
		if got.Skipped {
			return goja.Null(), nil
		}
		if got.Response == nil {
			return nil, fmt.Errorf("pm.execution.runRequest: %s did not return an HTTP response", ref)
		}
		res := got.Response
		return vm.ToValue(responseObject(vm, &jsResponse{Status: res.Status, Body: res.ResponseBody, Header: res.ResponseHeader, Millis: res.Millis, Bytes: res.Bytes}, pairs)), nil
	})
	set("btoa", func(s string) (string, error) {
		b := make([]byte, 0, len(s))
		for _, r := range s {
			if r > 0xff {
				return "", errors.New("btoa: the string contains characters outside Latin-1")
			}
			b = append(b, byte(r))
		}
		return base64.StdEncoding.EncodeToString(b), nil
	})
	set("atob", func(s string) (string, error) {
		s = strings.Map(func(r rune) rune {
			if strings.ContainsRune(" \t\n\r\f", r) {
				return -1
			}
			return r
		}, s)
		b, err := base64.StdEncoding.DecodeString(s + strings.Repeat("=", (4-len(s)%4)%4))
		if err != nil {
			return "", errors.New("atob: the string is not valid base64")
		}
		runes := make([]rune, len(b))
		for i, c := range b {
			runes[i] = rune(c)
		}
		return string(runes), nil
	})
	if req, ok := objects["req"].(*Prepared); ok {
		fields := map[string]*string{"method": &req.Method, "url": &req.URL, "body": &req.Body}
		form := func() []map[string]any {
			out := make([]map[string]any, 0, len(req.Form))
			for _, field := range req.Form {
				entry := map[string]any{"key": field.Name, "type": "text", "contentType": field.ContentType, "disabled": field.Disabled}
				if field.File {
					entry["type"], entry["src"] = "file", field.Value
				} else {
					entry["value"] = field.Value
				}
				out = append(out, entry)
			}
			return out
		}
		mode := func() string { return req.BodyMode }
		set("request", map[string]any{
			"readOnly": run.phase == "mock" || run.phase == "message",
			"get":      func(field string) string { return *fields[field] },
			"mode":     mode,
			"form":     form,
			"set": func(field, value string) {
				*fields[field] = value
				if field == "body" && req.editedHeaders != nil {
					req.editedBody = true
				}
			},
			"bodyBase64": func() string {
				if encoded, ok := objects["reqBase64"].(string); ok && encoded != "" {
					return encoded
				}
				return base64.StdEncoding.EncodeToString([]byte(req.Body))
			},
			"headers": func() goja.Value { return pairs(req.Header) },
			"add":     req.Add,
			"upsert":  req.Set,
			"remove":  req.Remove,
			"auth":    authAccess(req.Auth),
		})
	}
	if res, ok := objects["res"].(*jsResponse); ok {
		set("response", responseObject(vm, res, pairs))
	}
	if message, ok := objects["message"].(*capture.ScriptMessage); ok {
		set("message", messageObject(vm, message))
	}
	if ws, ok := objects["websocket"].(*scriptWebSocket); ok {
		set("websocket", map[string]any{
			"send": func(value goja.Value) error {
				s, ok := value.(goja.String)
				if !ok {
					return errors.New("pm.websocket.send requires a string")
				}
				if s.Length() > maxScriptMessage {
					return errors.New("WebSocket messages are limited to 1 MiB")
				}
				if text := s.String(); !utf8.ValidString(text) || len(text) > maxScriptMessage {
					return errors.New("pm.websocket.send requires valid UTF-8 text")
				}
				ws.messages = append(ws.messages, capture.ScriptMessage{Type: "text", Data: []byte(s.String())})
				return nil
			},
			"sendBase64": func(encoded string) error {
				if len(encoded) > base64.StdEncoding.EncodedLen(maxScriptMessage) {
					return errors.New("WebSocket messages are limited to 1 MiB")
				}
				data, err := base64.StdEncoding.Strict().DecodeString(encoded)
				if err != nil || base64.StdEncoding.EncodeToString(data) != encoded {
					return errors.New("pm.websocket.sendBase64 requires valid padded base64")
				}
				ws.messages = append(ws.messages, capture.ScriptMessage{Type: "binary", Data: data})
				return nil
			},
			"close": func(code int, reason string) error {
				if code < 1000 || code > 4999 || code == 1004 || code == 1005 || code == 1006 || code == 1015 {
					return errors.New("pm.websocket.close requires a status code from 1000 to 4999, except 1004, 1005, 1006 and 1015")
				}
				if len(reason) > 123 {
					return errors.New("pm.websocket.close reason is limited to 123 bytes")
				}
				ws.close = &capture.ScriptClose{Code: code, Reason: reason}
				return nil
			},
		})
	}
	return h, nil
}

// authTypeNames are the Postman names of the auth types, as the import and
// export write them; pm.request.auth reads the type by its name.
var authTypeNames = map[string]string{"None": "noauth", "Bearer": "bearer", "Basic": "basic",
	"API key": "apikey", AuthDigest: "digest", AuthOAuth2: "oauth2", AuthOAuth1: "oauth1", AuthJWT: "jwt",
	AuthAWS: "awsv4", AuthHawk: "hawk", AuthEdgeGrid: "edgegrid", AuthASAP: "asap", AuthNTLM: "ntlm"}

// authSettable maps the Postman names a script may set to the stored types.
var authSettable = map[string]string{"noauth": "None", "bearer": "Bearer", "basic": "Basic",
	"apikey": "API key", "digest": AuthDigest, "oauth2": AuthOAuth2, "oauth1": AuthOAuth1,
	"hawk": AuthHawk, "awsv4": AuthAWS, "ntlm": AuthNTLM, "jwt": AuthJWT, "edgegrid": AuthEdgeGrid, "asap": AuthASAP}

// authAccess is pm.request.auth: the type, and the fields of the simple auth
// types by name. Nil when there is no auth to edit.
func authAccess(a *Auth) any {
	if a == nil {
		return nil
	}
	return map[string]any{
		"type": func() string { return cmp.Or(authTypeNames[a.Type], a.Type) },
		"setType": func(name string) error {
			t, ok := authSettable[name]
			if !ok {
				return fmt.Errorf("pm.request.auth.type cannot be set to %q", name)
			}
			a.Type = t
			return nil
		},
		"get": func(name string) (any, error) {
			field, err := authField(a, name)
			if err != nil {
				return nil, err
			}
			return field.get(), nil
		},
		"set": func(name, value string) error {
			field, err := authField(a, name)
			if err != nil {
				return err
			}
			return field.set(value)
		},
	}
}

// authField is one pm.request.auth field, named as Postman's import and
// export name it. get returns a string, or a bool for a switch.
type authFieldAccess struct {
	get func() any
	set func(string) error
}

func textAuthField(value *string) authFieldAccess {
	return authFieldAccess{get: func() any { return *value }, set: func(v string) error { *value = v; return nil }}
}

func boolAuthField(value *bool) authFieldAccess {
	return authFieldAccess{get: func() any { return *value }, set: func(v string) error {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1":
			*value = true
		case "false", "0", "":
			*value = false
		default:
			return fmt.Errorf("pm.request.auth: %q is not true or false", v)
		}
		return nil
	}}
}

// fixedTextAuthField reads a value the app always uses and refuses to change it.
func fixedTextAuthField(value, reason string) authFieldAccess {
	return authFieldAccess{get: func() any { return value }, set: func(v string) error {
		if strings.EqualFold(strings.TrimSpace(v), value) {
			return nil
		}
		return errors.New("pm.request.auth: " + reason)
	}}
}

// fixedBoolAuthField reads a switch the app always leaves off and refuses to
// turn it on.
func fixedBoolAuthField(reason string) authFieldAccess {
	return authFieldAccess{get: func() any { return false }, set: func(v string) error {
		on, err := parseAuthBool(v)
		if err != nil {
			return err
		}
		if on {
			return errors.New("pm.request.auth: " + reason)
		}
		return nil
	}}
}

// enumAuthField reads and writes one of choices; empty is the first.
func enumAuthField(get func() string, set func(string), choices ...string) authFieldAccess {
	return authFieldAccess{get: func() any { return get() }, set: func(v string) error {
		v = strings.TrimSpace(v)
		for _, choice := range choices {
			if strings.EqualFold(choice, v) {
				set(choice)
				return nil
			}
		}
		return fmt.Errorf("pm.request.auth: %q is not one of %s", v, strings.Join(choices, ", "))
	}}
}

// authField is the field of an auth type pm.request.auth reads and writes.
func authField(a *Auth, name string) (authFieldAccess, error) {
	switch a.Type {
	case "Bearer":
		if name == "token" {
			return textAuthField(&a.Token), nil
		}
	case "Basic", AuthDigest:
		switch name {
		case "username":
			return textAuthField(&a.Username), nil
		case "password":
			return textAuthField(&a.Password), nil
		}
	case "API key":
		switch name {
		case "key":
			return textAuthField(&a.Key), nil
		case "value":
			return textAuthField(&a.Value), nil
		case "in", "location":
			return enumAuthField(func() string {
				if a.Location == "Query" {
					return "query"
				}
				return "header"
			}, func(v string) {
				if v == "query" {
					a.Location = "Query"
				} else {
					a.Location = ""
				}
			}, "header", "query"), nil
		}
	case AuthOAuth2:
		o := &a.OAuth2
		switch name {
		case "grant_type":
			return authFieldAccess{get: func() any { return postmanGrant(o.Grant) }, set: func(v string) error {
				grant, ok := grantFromPostman(v)
				if !ok {
					return fmt.Errorf("pm.request.auth: %q is not an OAuth 2.0 grant", v)
				}
				o.Grant = grant
				return nil
			}}, nil
		case "authUrl":
			return textAuthField(&o.AuthURL), nil
		case "accessTokenUrl":
			return textAuthField(&o.TokenURL), nil
		case "clientId":
			return textAuthField(&o.ClientID), nil
		case "clientSecret":
			return textAuthField(&o.ClientSecret), nil
		case "scope":
			return textAuthField(&o.Scope), nil
		case "username":
			return textAuthField(&o.Username), nil
		case "password":
			return textAuthField(&o.Password), nil
		case "redirect_uri":
			return textAuthField(&o.RedirectURL), nil
		case "headerPrefix":
			return textAuthField(&o.HeaderPrefix), nil
		case "client_authentication":
			return enumAuthField(func() string {
				if o.ClientAuth == "Body" {
					return "body"
				}
				return "header"
			}, func(v string) {
				if v == "body" {
					o.ClientAuth = "Body"
				} else {
					o.ClientAuth = ""
				}
			}, "header", "body"), nil
		case "addTokenTo":
			return fixedTextAuthField("header", "OAuth 2.0 tokens are always sent in the header"), nil
		}
	case AuthOAuth1:
		o := &a.OAuth1
		switch name {
		case "consumerKey":
			return textAuthField(&o.ConsumerKey), nil
		case "consumerSecret":
			return textAuthField(&o.ConsumerSecret), nil
		case "token":
			return textAuthField(&o.Token), nil
		case "tokenSecret":
			return textAuthField(&o.TokenSecret), nil
		case "privateKey":
			return textAuthField(&o.PrivateKey), nil
		case "signatureMethod":
			return textAuthField(&o.SignatureMethod), nil
		case "timestamp":
			return textAuthField(&o.Timestamp), nil
		case "nonce":
			return textAuthField(&o.Nonce), nil
		case "version":
			return textAuthField(&o.Version), nil
		case "realm":
			return textAuthField(&o.Realm), nil
		case "callback":
			return textAuthField(&o.Callback), nil
		case "verifier":
			return textAuthField(&o.Verifier), nil
		case "addParamsToHeader":
			return authFieldAccess{get: func() any { return o.AddTo == "" || o.AddTo == "Header" }, set: func(v string) error {
				on, err := parseAuthBool(v)
				if err != nil {
					return err
				}
				if on {
					o.AddTo = "Header"
				} else {
					o.AddTo = "Auto"
				}
				return nil
			}}, nil
		case "includeBodyHash":
			return boolAuthField(&o.IncludeBodyHash), nil
		case "addEmptyParamsToSign":
			return boolAuthField(&o.AddEmptyParamsToSign), nil
		case "disableHeaderEncoding":
			return fixedBoolAuthField("header encoding cannot be disabled"), nil
		}
	case AuthHawk:
		h := &a.Hawk
		switch name {
		case "authId":
			return textAuthField(&h.AuthID), nil
		case "authKey":
			return textAuthField(&h.AuthKey), nil
		case "algorithm":
			return textAuthField(&h.Algorithm), nil
		case "user":
			return textAuthField(&h.User), nil
		case "nonce":
			return textAuthField(&h.Nonce), nil
		case "timestamp":
			return textAuthField(&h.Timestamp), nil
		case "extraData":
			return textAuthField(&h.ExtraData), nil
		case "app":
			return textAuthField(&h.App), nil
		case "delegation":
			return textAuthField(&h.Delegation), nil
		case "includePayloadHash":
			return boolAuthField(&h.IncludePayloadHash), nil
		}
	case AuthAWS:
		w := &a.AWS
		switch name {
		case "accessKey":
			return textAuthField(&w.AccessKey), nil
		case "secretKey":
			return textAuthField(&w.SecretKey), nil
		case "region":
			return textAuthField(&w.Region), nil
		case "service":
			return textAuthField(&w.Service), nil
		case "sessionToken":
			return textAuthField(&w.SessionToken), nil
		case "addAuthDataToQuery":
			return fixedBoolAuthField("AWS signatures are always in headers"), nil
		}
	case AuthNTLM:
		n := &a.NTLM
		switch name {
		case "username":
			return textAuthField(&n.Username), nil
		case "password":
			return textAuthField(&n.Password), nil
		case "domain":
			return textAuthField(&n.Domain), nil
		case "workstation":
			return textAuthField(&n.Workstation), nil
		case "disableRetryRequest":
			return boolAuthField(&n.DisableRetry), nil
		}
	case AuthJWT:
		j := &a.JWT
		switch name {
		case "algorithm":
			return textAuthField(&j.Algorithm), nil
		case "secret":
			return textAuthField(&j.Secret), nil
		case "privateKey":
			return textAuthField(&j.PrivateKey), nil
		case "payload":
			return textAuthField(&j.Payload), nil
		case "header":
			return textAuthField(&j.Header), nil
		case "isSecretBase64Encoded":
			return boolAuthField(&j.SecretBase64), nil
		case "headerPrefix":
			return textAuthField(&j.Prefix), nil
		case "queryParamKey":
			return textAuthField(&j.QueryParam), nil
		case "addTokenTo":
			return enumAuthField(func() string {
				if j.AddTo == "Query" {
					return "queryParam"
				}
				return "header"
			}, func(v string) {
				if v == "queryParam" {
					j.AddTo = "Query"
				} else {
					j.AddTo = ""
				}
			}, "header", "queryParam"), nil
		}
	case AuthASAP:
		a := &a.ASAP
		switch name {
		case "alg":
			return textAuthField(&a.Algorithm), nil
		case "iss":
			return textAuthField(&a.Issuer), nil
		case "aud":
			return textAuthField(&a.Audience), nil
		case "kid":
			return textAuthField(&a.KeyID), nil
		case "sub":
			return textAuthField(&a.Subject), nil
		case "privateKey":
			return textAuthField(&a.PrivateKey), nil
		case "claims":
			return textAuthField(&a.Claims), nil
		case "exp":
			return authFieldAccess{get: func() any { return strconv.Itoa(a.Expiry) }, set: func(v string) error {
				expiry, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil || expiry < 0 {
					return fmt.Errorf("pm.request.auth: %q is not a positive number of seconds", v)
				}
				a.Expiry = expiry
				return nil
			}}, nil
		}
	case AuthEdgeGrid:
		e := &a.EdgeGrid
		switch name {
		case "accessToken":
			return textAuthField(&e.AccessToken), nil
		case "clientToken":
			return textAuthField(&e.ClientToken), nil
		case "clientSecret":
			return textAuthField(&e.ClientSecret), nil
		case "baseURL":
			return textAuthField(&e.BaseURL), nil
		case "nonce":
			return textAuthField(&e.Nonce), nil
		case "timestamp":
			return textAuthField(&e.Timestamp), nil
		case "headersToSign":
			return textAuthField(&e.HeadersToSign), nil
		}
	}
	return authFieldAccess{}, fmt.Errorf("pm.request.auth has no field %q for this auth type", name)
}

func parseAuthBool(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1":
		return true, nil
	case "false", "0", "":
		return false, nil
	}
	return false, fmt.Errorf("pm.request.auth: %q is not true or false", value)
}

// postmanGrant and grantFromPostman translate between the app's grant names
// and Postman's grant_type values.
func postmanGrant(grant string) string {
	switch grant {
	case GrantAuthorizationCodePKCE, "":
		return "authorization_code_with_pkce"
	case GrantAuthorizationCode:
		return "authorization_code"
	case GrantImplicit:
		return "implicit"
	case GrantClientCredentials:
		return "client_credentials"
	case GrantPassword:
		return "password_credentials"
	}
	return grant
}

func grantFromPostman(value string) (string, bool) {
	switch strings.TrimSpace(value) {
	case "authorization_code_with_pkce":
		return GrantAuthorizationCodePKCE, true
	case "authorization_code":
		return GrantAuthorizationCode, true
	case "implicit":
		return GrantImplicit, true
	case "client_credentials":
		return GrantClientCredentials, true
	case "password_credentials":
		return GrantPassword, true
	}
	return "", false
}

func responseObject(vm *goja.Runtime, res *jsResponse, pairs func(http.Header) goja.Value) *goja.Object {
	obj := vm.NewObject()
	obj.Set("code", res.Status)
	obj.Set("status", http.StatusText(res.Status))
	obj.Set("time", res.Millis)
	obj.Set("size", res.Bytes)
	obj.Set("headers", func() goja.Value { return pairs(res.Header) })
	obj.Set("bodyBase64", func() string {
		if res.Base64 != "" {
			return res.Base64
		}
		return base64.StdEncoding.EncodeToString([]byte(res.Body))
	})
	obj.Set("body", res.Body)
	if res.editable {
		if res.Header == nil {
			res.Header = http.Header{}
		}
		obj.Set("setCode", func(code int) (string, error) {
			if code < 100 || code > 999 {
				return "", fmt.Errorf("pm.response.code: %d is not an HTTP status", code)
			}
			res.Status = code
			return http.StatusText(code), nil
		})
		obj.Set("setBody", func(body string) { res.Body = body })
		obj.Set("add", res.Header.Add)
		obj.Set("upsert", res.Header.Set)
		obj.Set("remove", res.Header.Del)
	}
	return obj
}

// ResolvedVariable is one {{name}} a request uses: its value, and the scope
// it came from, or Missing. Vault values are never copied here.
type ResolvedVariable struct {
	Name, Value, Source string
	Missing             bool
}

// passed counts the assertions that held.
func (r *scriptRun) passed() int {
	n := 0
	for _, t := range r.tests {
		if t.Pass {
			n++
		}
	}
	return n
}

// scriptWebSocket collects pm.websocket in the message phase: frames to send
// after the message and an optional close.
type scriptWebSocket struct {
	messages []capture.ScriptMessage
	close    *capture.ScriptClose
}
