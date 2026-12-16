package app

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cookieTestApp(t *testing.T, path string, persist bool) *app {
	t.Helper()
	a := workspaceApp()
	a.cookiesPath, a.cookiePersistence = path, persist
	a.loadCookies()
	return a
}

func cookieNames(cookies []*http.Cookie) []string {
	names := make([]string, 0, len(cookies))
	for _, c := range cookies {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	return names
}

func TestCookiePersistenceRoundTripPreservesScopeAndPrivacy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	expires := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	u, _ := url.Parse("https://api.example.com/app/login")
	a.requestCookies().SetCookies(u, []*http.Cookie{
		{Name: "session", Value: "session-value", Path: "/app"},
		{Name: "host", Value: "host-value", Path: "/app", Expires: expires, HttpOnly: true},
		{Name: "domain", Value: "domain-value", Domain: "example.com", Path: "/", Expires: expires, Secure: true, HttpOnly: true},
	})
	a.flushCookies()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cookie file mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "session-value") {
		t.Fatal("a session cookie was written to disk")
	}
	if !strings.Contains(string(data), "host-value") || !strings.Contains(string(data), "domain-value") {
		t.Fatalf("persistent cookies missing from disk: %s", data)
	}

	// A second app, as after a restart, reads the same file.
	b := cookieTestApp(t, path, true)
	app, _ := url.Parse("https://api.example.com/app/page")
	names := cookieNames(b.requestCookies().Cookies(app))
	if !slices.Equal(names, []string{"domain", "host"}) {
		t.Fatalf("loaded cookies for /app/page = %v", names)
	}
	other, _ := url.Parse("https://api.example.com/other")
	if names := cookieNames(b.requestCookies().Cookies(other)); !slices.Equal(names, []string{"domain"}) {
		t.Fatalf("path scope after restart = %v", names)
	}
	plain, _ := url.Parse("http://api.example.com/app/page")
	if names := cookieNames(b.requestCookies().Cookies(plain)); !slices.Equal(names, []string{"host"}) {
		t.Fatalf("Secure scope after restart = %v", names)
	}
	for _, c := range b.requestCookies().snapshot() {
		if !c.cookie.HttpOnly {
			t.Fatalf("HttpOnly lost for %q: %+v", c.cookie.Name, c.cookie)
		}
	}
}

func TestCookiePersistenceKeepsOnlyTheCookieOrigin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	u, _ := url.Parse("https://private-user:private-pass@api.example.com/app/login?token=query-secret#fragment")
	a.requestCookies().SetCookies(u, []*http.Cookie{{Name: "keep", Value: "v", Path: "/", Expires: time.Now().Add(time.Hour)}})
	a.flushCookies()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-user", "private-pass", "query-secret", "login"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("cookie file kept URL %q: %s", secret, data)
		}
	}
	if !strings.Contains(string(data), `"origin":"https://api.example.com"`) {
		t.Fatalf("cookie origin = %s", data)
	}
}

func TestCookiePersistenceIgnoresExpiredAndSessionRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	now := time.Now()
	data, err := json.Marshal(cookieFile{Cookies: []cookieRecord{
		{Origin: "https://api.example.com/", Name: "expired", Value: "old", Path: "/", Expires: now.Add(-time.Hour)},
		{Origin: "https://api.example.com/", Name: "session", Value: "kept-in-memory", Path: "/"},
		{Origin: "https://api.example.com/", Name: "alive", Value: "yes", Path: "/", Expires: now.Add(time.Hour)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	a := cookieTestApp(t, path, true)
	u, _ := url.Parse("https://api.example.com/")
	if names := cookieNames(a.requestCookies().Cookies(u)); !slices.Equal(names, []string{"alive"}) {
		t.Fatalf("loaded cookies = %v, want only alive", names)
	}
}

func TestCookiePersistenceClearDomainAndClearAll(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	expires := time.Now().Add(time.Hour)
	api, _ := url.Parse("https://api.example.com/")
	other, _ := url.Parse("https://other.test/")
	a.requestCookies().SetCookies(api, []*http.Cookie{
		{Name: "host", Value: "one", Path: "/", Expires: expires},
		{Name: "domain", Value: "two", Domain: "example.com", Path: "/", Expires: expires},
	})
	a.requestCookies().SetCookies(other, []*http.Cookie{
		{Name: "elsewhere", Value: "three", Path: "/", Expires: expires},
	})
	a.requestCookies().clearDomain("example.com")
	if names := cookieNames(a.requestCookies().Cookies(api)); !slices.Equal(names, []string{"host"}) {
		t.Fatalf("clearDomain removed the wrong cookies: %v", names)
	}
	if names := cookieNames(a.requestCookies().Cookies(other)); !slices.Equal(names, []string{"elsewhere"}) {
		t.Fatalf("clearDomain removed another domain: %v", names)
	}
	a.requestCookies().clearDomain("api.example.com")
	if names := cookieNames(a.requestCookies().Cookies(api)); len(names) != 0 {
		t.Fatalf("host-only clear left cookies: %v", names)
	}
	// Script removals: unset takes one name on one host; the same name elsewhere stays.
	a.requestCookies().SetCookies(api, []*http.Cookie{{Name: "session", Value: "one", Path: "/", Expires: expires}})
	a.requestCookies().SetCookies(other, []*http.Cookie{{Name: "session", Value: "two", Path: "/", Expires: expires}})
	a.requestCookies().RemoveCookie(api, "session")
	if names := cookieNames(a.requestCookies().Cookies(api)); len(names) != 0 {
		t.Fatalf("RemoveCookie left the named cookie: %v", names)
	}
	if names := cookieNames(a.requestCookies().Cookies(other)); !slices.Contains(names, "session") {
		t.Fatalf("RemoveCookie removed the same name on another host: %v", names)
	}
	a.requestCookies().ClearDomain(other)
	if names := cookieNames(a.requestCookies().Cookies(other)); len(names) != 0 {
		t.Fatalf("ClearDomain left cookies: %v", names)
	}
	a.requestCookies().clear()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("clear all left the cookie file: %v", err)
	}
}

func TestCookiesStayInMemoryByDefaultAndTurningOffRemovesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, false)
	u, _ := url.Parse("https://api.example.com/")
	a.requestCookies().SetCookies(u, []*http.Cookie{{Name: "keep", Value: "v", Path: "/", Expires: time.Now().Add(time.Hour)}})
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("default-off persistence wrote a file: %v", err)
	}

	a.setCookiePersistence(true)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("turning persistence on did not write the jar: %v", err)
	}
	a.setCookiePersistence(false)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("turning persistence off left the cookie file: %v", err)
	}
	if names := cookieNames(a.requestCookies().Cookies(u)); !slices.Equal(names, []string{"keep"}) {
		t.Fatalf("turning persistence off lost the in-memory cookie: %v", names)
	}
}

func setCookieSaveDelay(s *cookieStore, delay time.Duration) {
	s.mu.Lock()
	s.delay = delay
	s.mu.Unlock()
}

func setCookieSaveClock(s *cookieStore, clock *async.FakeClock) {
	s.mu.Lock()
	s.clock = clock
	s.save = async.NewRunOnceScheduler(s.saveRunner(), s.delay, async.WithClock(clock))
	s.mu.Unlock()
}

func TestCookiePersistenceSessionOnlyNeverWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	s := a.requestCookies()
	clock := async.NewFakeClock()
	setCookieSaveClock(s, clock)
	setCookieSaveDelay(s, 10*time.Millisecond)
	u, _ := url.Parse("https://api.example.com/")
	s.SetCookies(u, []*http.Cookie{{Name: "session", Value: "only-memory", Path: "/"}})
	clock.Advance(time.Hour)
	if got := s.writeCount(); got != 0 {
		t.Fatalf("session-only cookie wrote %d times", got)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("session-only cookie created a file: %v", err)
	}

	// With a persistent file already present, a session-only response leaves
	// it untouched as well.
	s.SetCookies(u, []*http.Cookie{{Name: "keep", Value: "v", Path: "/", Expires: time.Now().Add(time.Hour)}})
	a.flushCookies()
	writes := s.writeCount()
	s.SetCookies(u, []*http.Cookie{{Name: "another-session", Value: "memory", Path: "/"}})
	clock.Advance(time.Hour)
	if got := s.writeCount(); got != writes {
		t.Fatalf("session-only change rewrote the file: writes %d -> %d", writes, got)
	}
}

func TestCookiePersistenceDebouncesConsecutiveChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	s := a.requestCookies()
	clock := async.NewFakeClock()
	setCookieSaveClock(s, clock)
	setCookieSaveDelay(s, 100*time.Millisecond)
	u, _ := url.Parse("https://api.example.com/")
	for i := range 5 {
		s.SetCookies(u, []*http.Cookie{{Name: "keep", Value: fmt.Sprint(i), Path: "/", Expires: time.Now().Add(time.Hour)}})
	}
	clock.Advance(100 * time.Millisecond)
	if got := s.writeCount(); got != 1 {
		t.Fatalf("consecutive changes wrote %d times, want one debounced write", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"value":"4"`) {
		t.Fatalf("debounced write did not keep the last value: %s", data)
	}
}

// A busy proxy sets cookies more often than the save delay. The write must
// still land one delay after the first change, then once per later window.
func TestCookiePersistenceWritesDuringSteadyTraffic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	s := a.requestCookies()
	clock := async.NewFakeClock()
	setCookieSaveClock(s, clock)
	const delay = 100 * time.Millisecond
	setCookieSaveDelay(s, delay)
	u, _ := url.Parse("https://api.example.com/")

	for i := range 10 {
		s.SetCookies(u, []*http.Cookie{
			{Name: "keep", Value: fmt.Sprint(i), Path: "/", Expires: time.Now().Add(time.Hour)},
		})
		clock.Advance(delay / 2)
		if want := (i + 1) / 2; s.writeCount() != want {
			t.Fatalf("after change %d: writes = %d, want %d", i, s.writeCount(), want)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"value":"9"`) {
		t.Fatalf("last change was not written: %s", data)
	}
}

func TestCookiePersistenceSkipsUnchangedRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	s := a.requestCookies()
	clock := async.NewFakeClock()
	setCookieSaveClock(s, clock)
	setCookieSaveDelay(s, 10*time.Millisecond)
	u, _ := url.Parse("https://api.example.com/")
	cookie := &http.Cookie{Name: "keep", Value: "same", Path: "/", Expires: time.Now().Add(time.Hour).Truncate(time.Second)}
	s.SetCookies(u, []*http.Cookie{cookie})
	a.flushCookies()
	if got := s.writeCount(); got != 1 {
		t.Fatalf("first write count = %d", got)
	}
	s.SetCookies(u, []*http.Cookie{cookie})
	clock.Advance(time.Hour)
	if got := s.writeCount(); got != 1 {
		t.Fatalf("unchanged persistent records wrote %d times, want one", got)
	}
}

func TestCookiePersistenceFlushesOnExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	s := a.requestCookies()
	clock := async.NewFakeClock()
	setCookieSaveClock(s, clock)
	setCookieSaveDelay(s, time.Hour)
	u, _ := url.Parse("https://api.example.com/")
	s.SetCookies(u, []*http.Cookie{{Name: "keep", Value: "exit", Path: "/", Expires: time.Now().Add(time.Hour)}})
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("debounced write happened before exit: %v", err)
	}
	a.flushCookies()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("exit did not flush the cookie file: %v", err)
	}
	if !strings.Contains(string(data), `"value":"exit"`) || s.writeCount() != 1 {
		t.Fatalf("exit flush = %s, writes=%d", data, s.writeCount())
	}
}

func TestPersistedCookieJarFeedsSendAndPmCookies(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("keep"); err != nil || c.Value != "v" {
			http.Error(w, "missing persisted cookie", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, "ok")
	}))
	defer upstream.Close()
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	u, _ := url.Parse(upstream.URL)
	a.requestCookies().SetCookies(u, []*http.Cookie{{Name: "keep", Value: "v", Path: "/", Expires: time.Now().Add(time.Hour)}})
	out := savedRequest{Method: "GET", URL: upstream.URL, Pre: `pm.test("cookie jar", () => pm.expect(pm.cookies.get("keep")).to.equal("v"));`}.
		Execute(t.Context(), requestProxy(t), request.Context{}, nil, a.requestCookies())
	if out.Err != nil || out.Response == nil || out.Response.Status != 200 || len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Fatalf("send with the persisted jar: err=%v response=%+v tests=%+v", out.Err, out.Response, out.Tests)
	}
}

func TestCookieRetentionIsNotPartOfConfigurationExportOrImport(t *testing.T) {
	a := workspaceApp()
	a.cookiePersistence = true
	b, _ := a.exportConfig()
	if b.Settings == nil || b.Settings.CookiePersistence {
		t.Fatal("configuration export carried the cookie retention choice")
	}
	a.cookiePersistence = false
	a.applySettings(settings{CookiePersistence: true})
	if a.cookiePersistence {
		t.Fatal("configuration import turned cookie retention on")
	}
}

func TestCookieManagerMasksValuesAndClearsByDomain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	a := cookieTestApp(t, path, true)
	u, _ := url.Parse("https://api.example.com/")
	a.requestCookies().SetCookies(u, []*http.Cookie{{Name: "session", Value: "super-secret", Domain: "example.com", Path: "/", Expires: time.Now().Add(time.Hour), Secure: true, HttpOnly: true}})
	a.openCookies()
	tt := newTester(t, a.view, 1000, 760)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if !tt.HasText("session") || tt.HasText("super-secret") {
		t.Fatalf("the chip showed its value: %v", tt.Texts())
	}
	chip, ok := tt.AccessByRole(ui.RoleButton, "session")
	if !ok || strings.Contains(chip.Description, "super-secret") || !strings.Contains(chip.Description, "••••") {
		t.Fatalf("the chip description did not mask the value: %+v", chip)
	}
	cookieManagerClick(t, tt, "session")
	editor, ok := tt.AccessByRole(ui.RoleTextField, locales.SetCookieLine())
	if !ok || !strings.Contains(editor.Value, "super-secret") {
		t.Fatalf("the editor did not show the cookie's real value: %+v", editor)
	}
	cookieManagerClick(t, tt, "Cancel")
	if _, ok := tt.AccessByRole(ui.RoleTextField, locales.SetCookieLine()); ok {
		t.Fatal("Cancel left the editor open")
	}
	cookieManagerClick(t, tt, "Clear all cookies for example.com")
	if len(a.requestCookies().snapshot()) != 0 || !tt.HasText("Deleted cookies for example.com") || !tt.HasText("No cookies yet") {
		t.Fatalf("clearing a domain left cookies or no inline Undo: %v", tt.Texts())
	}
	cookieManagerClick(t, tt, "Undo")
	if len(a.requestCookies().snapshot()) != 1 || !tt.HasText("session") || tt.HasText("Deleted cookies for example.com") {
		t.Fatalf("the inline Undo did not restore the domain: %v", tt.Texts())
	}
}

// Copying a captured exchange's cookies stores the request's Cookie values and
// the response's Set-Cookie attributes in the request jar.
func TestSaveFlowCookiesCopiesBothSides(t *testing.T) {
	a := workspaceApp()
	f := a.flows[0]
	f.url = "https://api.example.com/app/start"
	f.reqHeader = http.Header{"Cookie": {"session=abc; theme=paper"}}
	f.respHeader = http.Header{"Set-Cookie": {"token=xyz; Path=/app; HttpOnly", "scoped=1; Path=/app"}}
	a.saveFlowCookies(f)
	u, _ := url.Parse("https://api.example.com/app/start")
	got := map[string]string{}
	for _, c := range a.requestCookies().Cookies(u) {
		got[c.Name] = c.Value
	}
	for name, want := range map[string]string{"session": "abc", "theme": "paper", "token": "xyz", "scoped": "1"} {
		if got[name] != want {
			t.Errorf("cookie %s = %q, want %q (all %v)", name, got[name], want, got)
		}
	}
	// A request cookie captured on /app/start is host-wide, so a sibling path
	// still receives it. The response cookie scoped to /app is sent too.
	sibling, _ := url.Parse("https://api.example.com/app/profile")
	var siblingNames []string
	for _, c := range a.requestCookies().Cookies(sibling) {
		siblingNames = append(siblingNames, c.Name)
	}
	if !slices.Contains(siblingNames, "session") || !slices.Contains(siblingNames, "token") {
		t.Fatalf("sibling path cookies = %v, want request cookies and the /app response cookie", siblingNames)
	}
	if a.message == "" {
		t.Fatal("no confirmation message")
	}
}

// cookieManagerClick clicks a control in the manager and lets the next frame
// show the state the click changed.
func cookieManagerClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// nextSendCookieHeader is the Cookie header an httptest server received for the
// next send through the request jar.
func nextSendCookieHeader(t *testing.T, a *app, srv *capture.Server, target string) string {
	t.Helper()
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Cookie")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(upstream.Close)
	out := savedRequest{Method: "GET", URL: upstream.URL + target}.Execute(t.Context(), srv, request.Context{}, nil, a.requestCookies())
	if out.Err != nil || out.Response == nil || out.Response.Status != http.StatusNoContent {
		t.Fatalf("send with the dialog's jar: err=%v response=%+v", out.Err, out.Response)
	}
	return got
}

// The dialog is the jar's editor: a domain and a cookie added, changed and
// deleted there are what the very next send carries.
func TestCookieManagerEditsAddsAndDeletesForTheNextSend(t *testing.T) {
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	proxy := requestProxy(t)
	a.openCookies()
	tt := newTester(t, a.view, 1200, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()

	cookieManagerClick(t, tt, "Domain")
	tt.Type("127.0.0.1")
	cookieManagerClick(t, tt, "Add domain")
	if !tt.HasText("0 cookies") {
		t.Fatalf("the added domain has no card: %v", tt.Texts())
	}
	cookieManagerClick(t, tt, "Add cookie")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("session=from-dialog; Path=/")
	cookieManagerClick(t, tt, "Save")
	if tt.HasText("from-dialog") {
		t.Fatalf("a saved value stayed on the card: %v", tt.Texts())
	}
	if got := nextSendCookieHeader(t, a, proxy, "/one"); got != "session=from-dialog" {
		t.Fatalf("next send after Add = %q", got)
	}

	// The chip itself shows only a name, and its description masks the value.
	chip, ok := tt.AccessByRole(ui.RoleButton, "session")
	if !ok || strings.Contains(chip.Description, "from-dialog") || !strings.Contains(chip.Description, "••••") {
		t.Fatalf("the chip description did not mask the value: %+v", chip)
	}

	cookieManagerClick(t, tt, "session")
	editor, ok := tt.AccessByRole(ui.RoleTextField, locales.SetCookieLine())
	if !ok || !strings.Contains(editor.Value, "from-dialog") {
		t.Fatalf("the editor did not show the real value: %+v", editor)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("session=edited; Path=/; HttpOnly")
	cookieManagerClick(t, tt, "Save")
	if got := nextSendCookieHeader(t, a, proxy, "/two"); got != "session=edited" {
		t.Fatalf("next send after editing = %q", got)
	}

	cookieManagerClick(t, tt, "session")
	cookieManagerClick(t, tt, "Delete")
	if got := nextSendCookieHeader(t, a, proxy, "/three"); got != "" {
		t.Fatalf("next send after Delete carried %q", got)
	}
	if len(a.requestCookies().snapshot()) != 0 || !tt.HasText("0 cookies") {
		t.Fatalf("deleting the only cookie left it in the jar or the card: %v", tt.Texts())
	}
}

// Clear all asks first, and Cancel keeps every cookie.
func TestCookieManagerClearAllAsksFirst(t *testing.T) {
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	u, _ := url.Parse("https://api.example.com/")
	a.requestCookies().SetCookies(u, []*http.Cookie{
		{Name: "one", Value: "1", Path: "/", Expires: time.Now().Add(time.Hour)},
		{Name: "two", Value: "2", Path: "/", Expires: time.Now().Add(time.Hour)},
	})
	a.openCookies()
	tt := newTester(t, a.view, 1200, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	cookieManagerClick(t, tt, "Clear all cookies")
	if !tt.HasText("Clear all cookies?") || len(a.requestCookies().snapshot()) != 2 {
		t.Fatalf("Clear all did not ask first: %v, %d cookies", tt.Texts(), len(a.requestCookies().snapshot()))
	}
	cookieManagerClick(t, tt, "Cancel")
	if len(a.requestCookies().snapshot()) != 2 {
		t.Fatal("Cancel cleared the jar")
	}
	cookieManagerClick(t, tt, "Clear all cookies")
	cookieManagerClick(t, tt, "Clear all")
	if len(a.requestCookies().snapshot()) != 0 {
		t.Fatal("the confirmation did not clear the jar")
	}
	if !tt.HasText("No cookies yet") {
		t.Fatalf("the empty jar kept a card: %v", tt.Texts())
	}
}

// A bad Set-Cookie line and a bad domain are refused in place, leaving the
// jar untouched.
func TestCookieManagerRejectsBadInput(t *testing.T) {
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	a.openCookies()
	tt := newLayoutTester(t, a.view, 1200, 800)
	setLocale(t, tt, "en-US")
	for _, size := range [][2]float32{{1200, 800}, {mainWindowMinWidth, mainWindowMinHeight}} {
		tt.Resize(size[0], size[1])
		tt.Frame()
		frame := tt.Image()
		field := layoutRect(t, tt, frame, locales.Domain())
		add := layoutRect(t, tt, frame, locales.AddDomain())
		if field.W < add.W*2 || field.X+field.W >= add.X || field.Y >= add.Y+add.H || add.Y >= field.Y+field.H {
			t.Fatalf("%v: domain input must fill the space before Add domain: %+v %+v", size, field, add)
		}
	}

	cookieManagerClick(t, tt, "Domain")
	tt.Type("not a domain")
	cookieManagerClick(t, tt, "Add domain")
	if !tt.HasText("Enter a valid domain name") || len(a.requestCookies().snapshot()) != 0 {
		t.Fatalf("a bad domain was accepted: %v", tt.Texts())
	}
	cookieManagerClick(t, tt, "Domain")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("api.example.com")
	cookieManagerClick(t, tt, "Add domain")
	cookieManagerClick(t, tt, "Add cookie")
	editor, ok := tt.AccessByRole(ui.RoleTextField, locales.SetCookieLine())
	if !ok || editor.Value != "name=value; Path=/" {
		t.Fatalf("Add cookie was not prefilled: %+v", editor)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("bad cookie")
	cookieManagerClick(t, tt, "Save")
	if !tt.HasText("This Set-Cookie line is not valid") {
		t.Fatalf("the bad Set-Cookie line had no problem: %v", tt.Texts())
	}
	if len(a.requestCookies().snapshot()) != 0 {
		t.Fatal("the bad Set-Cookie line reached the jar")
	}
}

// The empty jar offers its own Add cookie action. With a request open, the
// form starts on that request's host, and Save creates the domain group the
// same way adding a domain and then a cookie does.
func TestCookieEmptyStateAddsForTheOpenRequestHost(t *testing.T) {
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	openCleanTab(a, "List projects", "https://api.example.com/v1/projects")
	a.openCookies()
	tt := newTester(t, a.view, 1200, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if !tt.HasText(locales.NoCookiesYet()) {
		t.Fatalf("the empty jar has no empty state: %v", tt.Texts())
	}

	cookieManagerClick(t, tt, locales.AddCookie())
	editor, ok := tt.AccessByRole(ui.RoleTextField, locales.SetCookieLine())
	if !ok || !strings.Contains(editor.Value, "name=value") {
		t.Fatalf("the Add cookie form did not open prefilled: %+v", editor)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("session=from-empty; Path=/")
	cookieManagerClick(t, tt, "Save")

	u, _ := url.Parse("https://api.example.com/")
	if names := cookieNames(a.requestCookies().Cookies(u)); !slices.Equal(names, []string{"session"}) {
		t.Fatalf("cookies for the request host = %v, want session", names)
	}
	if !tt.HasText("api.example.com") || tt.HasText(locales.NoCookiesYet()) {
		t.Fatalf("saving did not create the domain group: %v", tt.Texts())
	}
}

// Without an open request or a selected capture there is no host to prefill;
// the same form asks for the cookie's domain before Save accepts it.
func TestCookieEmptyStateWithoutAHostAsksForTheDomain(t *testing.T) {
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	a.flows, a.visible, a.picked, a.requestDocument = nil, nil, -1, nil
	a.openCookies()
	tt := newTester(t, a.view, 1200, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()

	cookieManagerClick(t, tt, locales.AddCookie())
	domain, ok := tt.AccessByRole(ui.RoleTextField, locales.CookieDomain())
	if !ok || domain.Value != "" {
		t.Fatalf("the hostless form did not ask for a domain: %+v", domain)
	}
	cookieManagerClick(t, tt, "Save")
	if !tt.HasText(locales.EnterAValidDomainName()) || len(a.requestCookies().snapshot()) != 0 {
		t.Fatalf("an empty domain was accepted: %v", tt.Texts())
	}

	domain, _ = tt.AccessByRole(ui.RoleTextField, locales.CookieDomain())
	tt.ClickAt(ui.Point{X: domain.Bounds.X + domain.Bounds.W/2, Y: domain.Bounds.Y + domain.Bounds.H/2})
	tt.Type("example.test")
	line, ok := tt.AccessByRole(ui.RoleTextField, locales.SetCookieLine())
	if !ok {
		t.Fatalf("the form has no Set-Cookie line: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: line.Bounds.X + line.Bounds.W/2, Y: line.Bounds.Y + line.Bounds.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("token=abc; Path=/")
	cookieManagerClick(t, tt, "Save")

	u, _ := url.Parse("https://example.test/")
	if names := cookieNames(a.requestCookies().Cookies(u)); !slices.Equal(names, []string{"token"}) {
		t.Fatalf("cookies for the typed domain = %v, want token", names)
	}
	if !tt.HasText("example.test") {
		t.Fatalf("the typed domain has no group: %v", tt.Texts())
	}
}

// The request row's Manage cookies entry, the response Cookies tab's Manage
// link and the palette command all open the manager.
func TestCookieManagerEntryPoints(t *testing.T) {
	a := workspaceApp()
	d := openCleanTab(a, "Set cookies", "https://api.example.com/cookies")
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Set-Cookie": {"session=abc; Path=/"}}}
	d.sent, d.sentSet = d.draft(), true
	d.responseTab = resViewCookies
	var actions []action
	tt := newTester(t, func() { a.view(); actions = a.actions() }, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	cookieManagerClick(t, tt, locales.ManageCookies())
	if !a.cookieUI.open {
		t.Fatalf("Manage cookies did not open the manager: %v", tt.Texts())
	}
	a.cookieUI.open = false
	d.responseTab = resViewBody
	step(tt)
	cookieManagerClick(t, tt, locales.ManageCookies())
	if !a.cookieUI.open {
		t.Fatal("the request row's Manage cookies entry did not open the manager")
	}

	at := slices.IndexFunc(actions, func(x action) bool { return x.id == "cookies.manage" })
	if at < 0 {
		t.Fatal("cookies.manage is not in the command registry")
	}
	a.cookieUI.open = false
	actions[at].run()
	if !a.cookieUI.open {
		t.Fatal("cookies.manage did not open the manager")
	}
}

// The domain field accepts a host, a host with a port or a pasted URL, and
// refuses a page path, a public suffix and an empty name.
func TestCookieHostNormalization(t *testing.T) {
	good := map[string]string{
		"api.example.com":          "api.example.com",
		"API.Example.com":          "api.example.com",
		".api.example.com":         "api.example.com",
		"api.example.com:8443":     "api.example.com",
		"https://api.example.com/": "api.example.com",
		"http://localhost:3000":    "localhost",
		"[::1]:8080":               "::1",
	}
	for raw, want := range good {
		if got, ok := normalizeCookieHost(raw); !ok || got != want {
			t.Errorf("normalizeCookieHost(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "not a domain", "com", "co.uk", "https://api.example.com/path", "api.example.com/path", "user@api.example.com"} {
		if got, ok := normalizeCookieHost(raw); ok {
			t.Errorf("normalizeCookieHost(%q) = %q, accepted; want refused", raw, got)
		}
	}
	if u := cookieHostURL("::1"); u.Host != "[::1]" {
		t.Errorf("IPv6 origin host = %q, want [::1]", u.Host)
	}
}

// The request pane's Cookies view reads a captured Cookie header as the same
// table the response side uses. The row-end link is the manager, not this
// view, and the view keeps its own Manage link.
func TestRequestCookiesViewShowsCapturedCookieHeader(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeader["Cookie"] = []string{"sid=request-one; theme=paper"}
	a.inspect.ready, a.inspect.tab[0], a.inspect.tab[1] = true, composeTabCookies, resViewBody
	// The compact inspector opens on the response. Switching sides must
	// preserve the request's selected Cookies tab.
	tt := newTester(t, a.view, 880, 1000)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click("Request"); err != nil {
		t.Fatal(err)
	}
	// The panes fit their views to the width the first frame measured.
	step(tt)
	if !tt.HasText("2 cookies") || !tt.HasText("sid") || !tt.HasText("theme") {
		t.Fatalf("the captured Cookie header did not render: %v", tt.Texts())
	}
	if tt.HasText("request-one") {
		t.Fatal("request cookie values were visible before Reveal")
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Request pane: Cookies"); !ok {
		t.Fatalf("the Cookies view is not a tab in the compact inspector: %v", tt.Texts())
	}
	if _, ok := tt.Find("Request pane options"); ok {
		t.Fatal("the compact request tab row needed More")
	}
	if err := tt.Click("Reveal cookie values"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("request-one") {
		t.Fatal("Reveal did not show the captured request cookie value")
	}
	for _, want := range []string{"Save cookies to jar", "Manage cookies"} {
		if !tt.HasText(want) {
			t.Fatalf("the request Cookies view lacks %q: %v", want, tt.Texts())
		}
	}

	// A narrow request pane collapses the row into one select, whose menu
	// still lists the Cookies view with its count.
	a.workbench.sidePercent = 85
	tt = newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click("Request pane"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The menu is drawn in the window, so its rows are texts; the count
	// travels with the view's name.
	if !tt.HasExactText("Cookies 2") {
		t.Fatalf("the collapsed request menu lacks Cookies 2: %v", tt.Texts())
	}
}

// Deleting a whole domain is one undo step, and its toast restores the exact
// records, so the next send carries them again.
func TestCookieDomainDeleteUndoRestoresNextSend(t *testing.T) {
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	proxy := requestProxy(t)
	u, _ := url.Parse("https://127.0.0.1/")
	expires := time.Now().Add(time.Hour).Truncate(time.Second)
	a.requestCookies().SetCookies(u, []*http.Cookie{
		{Name: "session", Value: "keep", Path: "/", Expires: expires, HttpOnly: true},
		{Name: "theme", Value: "dark", Path: "/", Expires: expires},
	})
	a.openCookies()
	tt := newTester(t, a.view, 1200, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	cookieManagerClick(t, tt, "Clear all cookies for 127.0.0.1")
	if len(a.requestCookies().snapshot()) != 0 || !tt.HasText("Deleted cookies for 127.0.0.1") {
		t.Fatalf("the domain delete left cookies or no inline Undo: %v", tt.Texts())
	}
	for _, notice := range a.notices {
		if notice.text == locales.DeletedCookiesForDomain("127.0.0.1") {
			t.Fatal("the domain delete also raised a global toast")
		}
	}
	if got := nextSendCookieHeader(t, a, proxy, "/deleted"); got != "" {
		t.Fatalf("the next send after the domain delete carried %q", got)
	}
	cookieManagerClick(t, tt, "Undo")
	if len(a.requestCookies().snapshot()) != 2 {
		t.Fatal("Undo did not restore the domain's cookies")
	}
	if !tt.HasText("2 cookies") || tt.HasText("Deleted cookies for 127.0.0.1") {
		t.Fatalf("Undo did not restore the domain card: %v", tt.Texts())
	}
	got := nextSendCookieHeader(t, a, proxy, "/restored")
	parsed, err := http.ParseCookie(got)
	if err != nil {
		t.Fatalf("restored Cookie header %q: %v", got, err)
	}
	values := map[string]string{}
	for _, c := range parsed {
		values[c.Name] = c.Value
	}
	if values["session"] != "keep" || values["theme"] != "dark" {
		t.Fatalf("the next send after Undo carried %q", got)
	}
	for _, item := range a.requestCookies().snapshot() {
		if item.cookie.Name == "session" && (!item.cookie.HttpOnly || !item.cookie.Expires.Equal(expires)) {
			t.Fatalf("Undo lost the exact session record: %+v", item.cookie)
		}
	}
}

// A domain's inline Undo is only for the open dialog: another change or
// closing the dialog commits the deletion.
func TestCookieManagerInlineUndoClearsOnChangeAndClose(t *testing.T) {
	a := cookieTestApp(t, filepath.Join(t.TempDir(), "cookies.json"), true)
	expires := time.Now().Add(time.Hour)
	for _, host := range []string{"https://127.0.0.1/", "https://localhost/"} {
		u, _ := url.Parse(host)
		a.requestCookies().SetCookies(u, []*http.Cookie{{Name: "keep", Value: host, Path: "/", Expires: expires}})
	}
	a.openCookies()
	tt := newTester(t, a.view, 1200, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	cookieManagerClick(t, tt, "Clear all cookies for 127.0.0.1")
	if !tt.HasText("Deleted cookies for 127.0.0.1") {
		t.Fatalf("the domain delete has no inline Undo: %v", tt.Texts())
	}

	cookieManagerClick(t, tt, "Domain")
	tt.Type("api.example.com")
	cookieManagerClick(t, tt, "Add domain")
	if tt.HasText("Deleted cookies for 127.0.0.1") || len(a.requestCookies().snapshot()) != 1 {
		t.Fatalf("another change kept the inline Undo: %v", tt.Texts())
	}

	cookieManagerClick(t, tt, "Clear all cookies for localhost")
	if !tt.HasText("Deleted cookies for localhost") {
		t.Fatalf("the second domain delete has no inline Undo: %v", tt.Texts())
	}
	cookieManagerClick(t, tt, "Close")
	if a.cookieUI.open || a.cookieUI.undo != nil {
		t.Fatal("closing the dialog did not commit the deletion")
	}
	a.openCookies()
	step(tt)
	if tt.HasText("Deleted cookies for localhost") || len(a.requestCookies().snapshot()) != 0 {
		t.Fatalf("reopening the dialog kept the committed delete: %v", tt.Texts())
	}
}

// The cookie view's toolbar is one 28-point row at every pane width: the
// count, Manage cookies, reveal and Save to jar never wrap. Under 360 points
// Save to jar moves into ⋯ rather than taking a second line.
func TestCookieToolbarStaysOneRow(t *testing.T) {
	header := http.Header{"Cookie": {"session=abc; theme=dark; csrf=xyz"}}
	for _, tc := range []struct {
		width     float32
		saveInRow bool
	}{{300, false}, {420, true}, {680, true}} {
		t.Run(fmt.Sprint(tc.width), func(t *testing.T) {
			a := workspaceApp()
			reveal := false
			tt := newTester(t, func() {
				ui.Column().Style(style.Width(tc.width), style.Height(style.Fill)).Children(func() {
					a.cookieView(header, false, &reveal, func() {}, tc.width)
				})
			}, tc.width+40, 300)
			setLocale(t, tt, "en-US")
			tt.Frame()
			tt.Frame()
			if bar := a.cookieBar.Bounds(); bar.H != uikit.HeightControl {
				t.Fatalf("the toolbar is %.1f high, want %d", bar.H, uikit.HeightControl)
			}
			if got := tt.HasText(locales.SaveCookiesToJar()); got != tc.saveInRow {
				t.Errorf("Save to jar shown in the row = %v, want %v", got, tc.saveInRow)
			}
			if tc.saveInRow {
				return
			}
			if err := tt.Click(locales.MoreCookieActions()); err != nil {
				t.Fatal(err)
			}
			// The app draws its menus in the window, so the item is a text.
			if !tt.HasExactText(locales.SaveCookiesToJar()) {
				t.Errorf("the ⋯ menu lacks Save to jar: %v", tt.Texts())
			}
		})
	}
}
