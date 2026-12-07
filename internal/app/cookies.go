package app

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

type storedCookie struct {
	key    string
	origin url.URL
	cookie http.Cookie
}

// cookieRecord is one cookie in the local file. Session cookies have no
// Expires and are never written; the origin is kept so a host-only cookie
// loads back as one.
type cookieRecord struct {
	Origin   string    `json:"origin"`
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Domain   string    `json:"domain,omitempty"`
	Path     string    `json:"path"`
	Expires  time.Time `json:"expires"`
	Secure   bool      `json:"secure,omitempty"`
	HttpOnly bool      `json:"httpOnly,omitempty"`
}

type cookieFile struct {
	Cookies []cookieRecord `json:"cookies"`
}

const cookieSaveDelay = 500 * time.Millisecond

// cookieStore keeps metadata for inspection/removal; Go's jar remains the
// authority for domain/path/Secure matching and expiry, including redirects.
// It is shared by Requests, Runner, scripts and the interactive clients, and
// never used by raw Replay. Persistent cookies may be written to path, which
// holds nothing else and is private (0600).
//
// Writes are debounced: SetCookies only marks the persistent records dirty,
// and a timer writes them after cookieSaveDelay. Readers never wait for the
// disk, and a response that sets only session cookies never writes a file.
type cookieStore struct {
	mu        sync.Mutex
	jar       *cookiejar.Jar
	items     map[string]storedCookie
	path      string
	persist   bool
	delay     time.Duration
	dirty     bool
	clock     async.Clock
	save      *async.RunOnceScheduler
	lastSaved string
	writes    int // successful file writes; tests use it to prove debouncing
	writeMu   sync.Mutex
	problem   error
	onProblem func(error)
}

func newCookieJar() *cookiejar.Jar {
	jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	return jar
}

func (s *cookieStore) init() {
	if s.jar == nil {
		s.jar = newCookieJar()
	}
	if s.items == nil {
		s.items = make(map[string]storedCookie)
	}
	if s.delay == 0 {
		s.delay = cookieSaveDelay
	}
	if s.save == nil {
		if s.clock != nil {
			s.save = async.NewRunOnceScheduler(s.saveRunner(), s.delay, async.WithClock(s.clock))
		} else {
			s.save = async.NewRunOnceScheduler(s.saveRunner(), s.delay)
		}
	}
}

func (s *cookieStore) saveRunner() async.Action {
	return func() error {
		err := s.flush()
		s.report(err)
		return err
	}
}

func (s *cookieStore) Cookies(u *url.URL) []*http.Cookie {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	return s.jar.Cookies(u)
}

func (s *cookieStore) SetCookies(u *url.URL, cookies []*http.Cookie) {
	s.mu.Lock()
	s.init()
	s.setCookiesLocked(u, cookies)
	err := s.changedLocked()
	s.mu.Unlock()
	if err != nil {
		s.report(err)
	}
}

// setCookiesLocked records what the jar accepted. It never writes the file,
// so loading persisted cookies cannot overwrite them while they are read.
func (s *cookieStore) setCookiesLocked(u *url.URL, cookies []*http.Cookie) {
	s.jar.SetCookies(u, cookies)
	now := time.Now()
	for _, c := range cookies {
		if c.Valid() != nil {
			continue
		}
		copy := *c
		if copy.Path == "" || copy.Path[0] != '/' {
			path, _, ok := strings.CutLast(u.Path, "/")
			copy.Path = "/"
			if ok && path != "" {
				copy.Path = path
			}
		}
		domain := strings.TrimPrefix(strings.ToLower(cmp.Or(copy.Domain, u.Hostname())), ".")
		if ip, err := netip.ParseAddr(domain); err == nil {
			domain = ip.String()
		} else {
			var err error
			domain, err = idna.Lookup.ToASCII(domain)
			if err != nil {
				continue
			}
		}
		key := domain + "\x00" + copy.Path + "\x00" + copy.Name
		// Probe a single cookie at its own path over HTTPS. Rejected domains
		// and public suffixes cannot add OR delete another origin's metadata.
		probe := u.Clone()
		probe.Scheme, probe.Path = "https", copy.Path
		test := newCookieJar()
		probeCookie := copy
		probeCookie.MaxAge, probeCookie.Expires = 0, time.Time{}
		test.SetCookies(u, []*http.Cookie{&probeCookie})
		if len(test.Cookies(probe)) == 0 {
			continue
		}
		if copy.MaxAge < 0 || !copy.Expires.IsZero() && !copy.Expires.After(now) && copy.MaxAge <= 0 {
			delete(s.items, key)
			continue
		}
		if copy.MaxAge > 0 {
			copy.Expires = now.Add(time.Duration(min(copy.MaxAge, int((1<<63-1)/int64(time.Second)))) * time.Second)
			copy.MaxAge = 0
		}
		// Only scheme and host are the cookie's origin. A request URL may
		// carry a path, query or userinfo that the cookie file must not keep.
		s.items[key] = storedCookie{key: key, origin: url.URL{Scheme: u.Scheme, Host: u.Host}, cookie: copy}
	}
}

func (s *cookieStore) snapshot() []storedCookie {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	var out []storedCookie
	for key, c := range s.items {
		if !c.cookie.Expires.IsZero() && !c.cookie.Expires.After(time.Now()) {
			delete(s.items, key)
			continue
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b storedCookie) int { return strings.Compare(a.key, b.key) })
	return out
}

func (s *cookieStore) remove(key string) {
	s.mu.Lock()
	s.init()
	delete(s.items, key)
	s.rebuildJarLocked()
	err := s.changedLocked()
	s.mu.Unlock()
	if err != nil {
		s.report(err)
		return
	}
	s.report(s.flushNow())
}

// putCookie replaces oldKey, when it names a stored cookie, with one cookie
// set for u, then writes the jar now: a cookie the reader just saved must
// reach the next send and the file without waiting for the debounce.
func (s *cookieStore) putCookie(oldKey string, u *url.URL, c *http.Cookie) {
	s.mu.Lock()
	s.init()
	if oldKey != "" {
		delete(s.items, oldKey)
	}
	s.setCookiesLocked(u, []*http.Cookie{c})
	s.rebuildJarLocked()
	err := s.changedLocked()
	s.mu.Unlock()
	if err != nil {
		s.report(err)
		return
	}
	s.report(s.flushNow())
}

// restoreCookies applies one side of a cookie undo element. A key the other
// side names is restored or removed only while it still holds the value it
// had then; a key neither side names is later work and stays. Records are
// installed whole, so an undo returns the exact expiry, flags and origin.
func (s *cookieStore) restoreCookies(wanted, other map[string]storedCookie) error {
	s.mu.Lock()
	s.init()
	for key, previous := range other {
		if _, restored := wanted[key]; restored {
			continue
		}
		if current, ok := s.items[key]; ok && reflect.DeepEqual(current, previous) {
			delete(s.items, key)
		}
	}
	for key, item := range wanted {
		if previous, existed := other[key]; existed {
			current, ok := s.items[key]
			if !ok || !reflect.DeepEqual(current, previous) {
				continue
			}
		} else if _, exists := s.items[key]; exists {
			continue
		}
		s.items[key] = item
	}
	s.rebuildJarLocked()
	err := s.changedLocked()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.flushNow()
}

// clearDomain removes every cookie whose effective domain is domain, exact
// and case-insensitive. Subdomains are separate domains.
func (s *cookieStore) clearDomain(domain string) {
	domain = strings.TrimPrefix(strings.ToLower(domain), ".")
	s.removeMatching(func(item storedCookie) bool { return cookieDomain(item) == domain })
}

// ClearDomain removes the cookies of the host of u, for pm.cookies.jar().clear.
func (s *cookieStore) ClearDomain(u *url.URL) { s.clearDomain(u.Hostname()) }

// RemoveCookie removes the cookie name of the host of u, for
// pm.cookies.jar().unset. The same name on another domain stays.
func (s *cookieStore) RemoveCookie(u *url.URL, name string) {
	domain := strings.ToLower(u.Hostname())
	s.removeMatching(func(item storedCookie) bool { return item.cookie.Name == name && cookieDomain(item) == domain })
}

// removeMatching deletes the cookies match selects and saves the jar.
func (s *cookieStore) removeMatching(match func(storedCookie) bool) {
	s.mu.Lock()
	s.init()
	for key, item := range s.items {
		if match(item) {
			delete(s.items, key)
		}
	}
	s.rebuildJarLocked()
	err := s.changedLocked()
	s.mu.Unlock()
	if err != nil {
		s.report(err)
		return
	}
	s.report(s.flushNow())
}

func (s *cookieStore) clear() {
	s.mu.Lock()
	s.jar, s.items = newCookieJar(), make(map[string]storedCookie)
	err := s.changedLocked()
	s.mu.Unlock()
	if err != nil {
		s.report(err)
		return
	}
	s.report(s.flushNow())
}

func (s *cookieStore) rebuildJarLocked() {
	s.jar = newCookieJar()
	for _, item := range s.items {
		s.jar.SetCookies(&item.origin, []*http.Cookie{&item.cookie})
	}
}

// persistentStateLocked is the file's next contents: persistent cookies only,
// in a stable order, or nil when nothing should remain on disk.
func (s *cookieStore) persistentStateLocked() ([]byte, error) {
	if !s.persist || s.path == "" {
		return nil, nil
	}
	now := time.Now()
	var records []cookieRecord
	for _, item := range s.items {
		c := item.cookie
		if c.Expires.IsZero() || !c.Expires.After(now) {
			continue
		}
		records = append(records, cookieRecord{
			Origin: item.origin.String(), Name: c.Name, Value: c.Value, Domain: c.Domain,
			Path: c.Path, Expires: c.Expires, Secure: c.Secure, HttpOnly: c.HttpOnly,
		})
	}
	if len(records) == 0 {
		return nil, nil
	}
	slices.SortFunc(records, func(a, b cookieRecord) int {
		return strings.Compare(a.Origin+"\x00"+a.Domain+"\x00"+a.Path+"\x00"+a.Name,
			b.Origin+"\x00"+b.Domain+"\x00"+b.Path+"\x00"+b.Name)
	})
	data, err := json.Marshal(cookieFile{Cookies: records})
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// changedLocked compares the persistent records with what is on disk and
// schedules one debounced write when they differ. Session-only changes never
// mark the store dirty.
func (s *cookieStore) changedLocked() error {
	if !s.persist || s.path == "" {
		return nil
	}
	data, err := s.persistentStateLocked()
	if err != nil {
		return err
	}
	if string(data) == s.lastSaved {
		return nil
	}
	s.dirty = true
	// Arm once for the fixed window since the first dirty change: more
	// cookies inside that window must not postpone the write indefinitely.
	if !s.save.IsScheduled() {
		s.save.Schedule(s.delay)
	}
	return nil
}

// flush writes the latest persistent records outside the reader lock. The
// write mutex keeps a snapshot and its write in order, so two flushes cannot
// replace a newer file with an older snapshot.
func (s *cookieStore) flush() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	if !s.dirty || !s.persist || s.path == "" {
		s.mu.Unlock()
		return nil
	}
	data, err := s.persistentStateLocked()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.dirty = false
	path := s.path
	s.mu.Unlock()

	err = writeCookieData(path, data)
	s.mu.Lock()
	if err == nil {
		s.lastSaved = string(data)
		if len(data) > 0 {
			s.writes++
		}
	} else {
		s.dirty = true
	}
	s.mu.Unlock()
	return err
}

// flushNow runs a pending debounced write and writes synchronously, for an
// explicit clear or app exit. Waiting on writeMu makes a concurrent debounced
// write finish first, then this writes whatever changed after its snapshot.
func (s *cookieStore) flushNow() error {
	// A response may set a cookie while the first write runs. Flush and write
	// twice at most, so exit catches that change without waiting on a stream
	// that keeps changing.
	for range 2 {
		// Flush runs a pending write now; cancel whatever a concurrent
		// SetCookies armed while that write held writeMu.
		if s.save != nil {
			_ = s.save.Flush()
		}
		s.cancelSave()
		if err := s.flush(); err != nil {
			return err
		}
		s.mu.Lock()
		dirty := s.dirty
		s.mu.Unlock()
		if !dirty {
			return nil
		}
	}
	return nil
}

func writeCookieData(path string, data []byte) error {
	if len(data) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return store.WriteFileVersioned(path, store.Cookies, data, "")
}

func (s *cookieStore) writeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writes
}

// load puts records read from disk into the jar. Invalid, expired and session
// records are ignored, so an edited file cannot keep a cookie alive.
func (s *cookieStore) load(records []cookieRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	now := time.Now()
	for _, r := range records {
		origin, err := url.Parse(r.Origin)
		if err != nil || origin.Hostname() == "" || origin.Scheme != "http" && origin.Scheme != "https" {
			continue
		}
		if r.Name == "" || !strings.HasPrefix(r.Path, "/") || r.Expires.IsZero() || !r.Expires.After(now) {
			continue
		}
		c := &http.Cookie{Name: r.Name, Value: r.Value, Domain: r.Domain, Path: r.Path,
			Expires: r.Expires, Secure: r.Secure, HttpOnly: r.HttpOnly}
		if c.Valid() != nil {
			continue
		}
		s.setCookiesLocked(origin, []*http.Cookie{c})
	}
}

// setPersist turns writing on, saving what the jar already holds, or off,
// removing the file so turning persistence off leaves no values behind.
func (s *cookieStore) setPersist(on bool) error {
	s.mu.Lock()
	s.init()
	s.persist = on
	if on {
		err := s.changedLocked()
		s.mu.Unlock()
		if err != nil {
			return err
		}
		return s.flushNow()
	}
	s.cancelSave()
	s.dirty, s.lastSaved = false, ""
	path := s.path
	s.mu.Unlock()
	if path == "" {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// settle records the file's loaded state as saved, so a later session-only
// change does not rewrite it.
func (s *cookieStore) settle() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelSave()
	s.dirty = false
	data, err := s.persistentStateLocked()
	if err != nil {
		return err
	}
	s.lastSaved = string(data)
	return nil
}

func (s *cookieStore) cancelSave() {
	if s.save != nil {
		s.save.Cancel()
	}
}

func (s *cookieStore) report(err error) {
	s.mu.Lock()
	if err == nil {
		s.problem = nil
		s.mu.Unlock()
		return
	}
	first := s.problem == nil
	s.problem = err
	callback := s.onProblem
	s.mu.Unlock()
	if first && callback != nil {
		callback(err)
	}
}

func (s *cookieStore) problemText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.problem == nil {
		return ""
	}
	return s.problem.Error()
}

func cookieDomain(c storedCookie) string {
	return strings.TrimPrefix(strings.ToLower(cmp.Or(c.cookie.Domain, c.origin.Hostname())), ".")
}

// readCookieFile reads the local jar; a missing file is an empty jar.
func readCookieFile(path string) ([]cookieRecord, error) {
	if path == "" {
		return nil, nil
	}
	data, err := store.ReadFile(path, store.Cookies)
	if err != nil || data == nil {
		return nil, err
	}
	var f cookieFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return f.Cookies, nil
}

func (a *app) requestCookies() *cookieStore {
	if a.cookies == nil {
		a.cookies = &cookieStore{path: a.cookiesPath, persist: a.cookiePersistence}
		// The debounce runs its task on a timer goroutine, so feedback reaches
		// app state and the UI through the main thread.
		a.cookies.onProblem = func(err error) {
			a.onMain(func() { a.fail(locales.Cookies2(), err) })
		}
	}
	return a.cookies
}

// loadCookies reads the local jar at startup. With persistence off, it removes
// a file left by an earlier choice and keeps only the in-memory jar.
func (a *app) loadCookies() {
	if a.cookiesPath == "" {
		return
	}
	s := a.requestCookies()
	s.mu.Lock()
	s.path, s.persist = a.cookiesPath, a.cookiePersistence
	s.mu.Unlock()
	if !a.cookiePersistence {
		s.writeMu.Lock()
		err := os.Remove(a.cookiesPath)
		s.writeMu.Unlock()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.report(err)
		}
		return
	}
	records, err := readCookieFile(a.cookiesPath)
	if err != nil {
		s.report(err)
		return
	}
	s.load(records)
	if err := s.settle(); err != nil {
		s.report(err)
	}
}

// flushCookies writes a pending debounced jar change before the app exits.
func (a *app) flushCookies() {
	if a.cookies == nil {
		return
	}
	if err := a.cookies.flushNow(); err != nil {
		a.fail(locales.Cookies2(), err)
	}
}

// setCookiePersistence saves the choice and the jar together, so the file and
// the setting never disagree for long.
func (a *app) setCookiePersistence(on bool) {
	if on == a.cookiePersistence {
		return
	}
	a.cookiePersistence = on
	if err := a.requestCookies().setPersist(on); err != nil {
		a.fail(locales.Cookies2(), err)
	}
	a.lastSave = time.Time{}
	if err := a.persistSettings(); err != nil {
		return
	}
	if on {
		a.done(locales.CookiesKeptIn(a.cookiesPath))
	} else {
		a.done(locales.CookiesWillBeForgottenWhen())
	}
}

// cookieManager is the Cookies dialog's state: the jar listed by domain, the
// domain field that filters that list or adds a domain, and at most one
// Set-Cookie line being edited.
type cookieManager struct {
	open              bool
	domainText        string
	domainProblem     string
	domains           []string // domains added before their first cookie
	editing           bool
	editKey           string // the stored key being replaced; empty for a new cookie
	editDomain        string
	editDomainProblem string // the inline domain field's error, for a new cookie started without one
	draft             string
	problem           string
	confirm           bool
	undo              *cookieUndo
}

// cookieUndo is a domain deletion the dialog can still take back. It lives
// only while the dialog is open: closing the dialog or making another change
// commits the deletion.
type cookieUndo struct {
	domain string
	items  map[string]storedCookie
}

// cookieGroup is one domain card: its host and the cookies the jar holds for
// it, sorted by name and then path.
type cookieGroup struct {
	domain string
	items  []storedCookie
}

const cookieDraftPrefill = "name=value; Path=/"

func (a *app) openCookies() {
	a.cookieUI = cookieManager{open: true}
}

// cookieDialogHost is the host the empty state's Add cookie action starts
// from: the active request document's URL, else the selected capture's. It is
// empty when neither names a host, and the form then asks for a domain.
func (a *app) cookieDialogHost() string {
	if d := a.requestDocument; d != nil {
		if u, err := url.Parse(strings.TrimSpace(d.composeURL)); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	f, ok := a.current()
	if !ok {
		return ""
	}
	if u, err := url.Parse(strings.TrimSpace(f.url)); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	if u, err := url.Parse("https://" + strings.TrimSpace(f.host)); err == nil {
		return u.Hostname()
	}
	return ""
}

// cookieGroups lists the jar by effective domain, with the domains added
// before their first cookie. Domains and each domain's cookies are sorted.
func (a *app) cookieGroups(items []storedCookie) []cookieGroup {
	groups := make(map[string][]storedCookie, len(items))
	for _, item := range items {
		domain := cookieDomain(item)
		groups[domain] = append(groups[domain], item)
	}
	for _, domain := range a.cookieUI.domains {
		if _, ok := groups[domain]; !ok {
			groups[domain] = nil
		}
	}
	out := make([]cookieGroup, 0, len(groups))
	for domain, items := range groups {
		slices.SortFunc(items, func(x, y storedCookie) int {
			if byName := strings.Compare(x.cookie.Name, y.cookie.Name); byName != 0 {
				return byName
			}
			return strings.Compare(x.cookie.Path, y.cookie.Path)
		})
		out = append(out, cookieGroup{domain: domain, items: items})
	}
	slices.SortFunc(out, func(x, y cookieGroup) int { return strings.Compare(x.domain, y.domain) })
	return out
}

// visibleCookieGroups filters the domain cards by the domain field's text.
func visibleCookieGroups(groups []cookieGroup, query string) []cookieGroup {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return groups
	}
	return slices.DeleteFunc(groups, func(group cookieGroup) bool {
		return !strings.Contains(strings.ToLower(group.domain), query)
	})
}

// normalizeCookieHost reads the domain field as a host. A pasted URL or a
// host with a port loses everything but the host: a cookie has no port, and a
// domain card names a host, not a page.
func normalizeCookieHost(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" ||
			u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
			return "", false
		}
		raw = u.Hostname()
	} else if u, err := url.Parse("//" + raw); err == nil && u.User == nil && u.Hostname() != "" && u.Path == "" {
		raw = u.Hostname()
	}
	raw = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(raw), "."), ".")
	if raw == "" || strings.ContainsAny(raw, " /\\?#@\t\r\n") {
		return "", false
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		raw = raw[1 : len(raw)-1]
	}
	if ip, err := netip.ParseAddr(raw); err == nil {
		return ip.String(), true
	}
	ascii, err := idna.Lookup.ToASCII(raw)
	if err != nil || ascii == "" || len(ascii) > 253 {
		return "", false
	}
	if suffix, icann := publicsuffix.PublicSuffix(ascii); icann && ascii == suffix {
		return "", false
	}
	for label := range strings.SplitSeq(ascii, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
	}
	return ascii, true
}

// addCookieDomain validates the domain field and adds a card for it.
func (a *app) addCookieDomain() {
	m := &a.cookieUI
	domain, ok := normalizeCookieHost(m.domainText)
	if !ok {
		m.domainProblem = locales.EnterAValidDomainName()
		return
	}
	m.undo = nil
	if !slices.Contains(m.domains, domain) {
		m.domains = append(m.domains, domain)
		slices.Sort(m.domains)
	}
	m.domainText, m.domainProblem = "", ""
}

// cookieHostURL is the origin a cookie saved under a domain card belongs to.
// An IP literal is bracketed in a URL, as net/url expects for IPv6.
func cookieHostURL(domain string) *url.URL {
	host := domain
	if strings.Contains(domain, ":") && !strings.HasPrefix(domain, "[") {
		host = "[" + domain + "]"
	}
	return &url.URL{Scheme: "https", Host: host}
}

// startCookieAdd opens the editor for a new cookie under domain, prefilled
// with the line the reader then completes. An empty domain asks for one in the
// form, so the empty state can start a cookie without a host in hand.
func (a *app) startCookieAdd(domain string) {
	m := &a.cookieUI
	m.editing, m.editKey, m.editDomain, m.problem, m.editDomainProblem = true, "", domain, "", ""
	m.draft = cookieDraftPrefill
}

// startCookieEdit opens the editor on a stored cookie's real value. The chip
// and its tip stay masked; only this editor shows the value, to its owner.
func (a *app) startCookieEdit(item storedCookie) {
	m := &a.cookieUI
	m.editing, m.editKey, m.editDomain, m.problem, m.editDomainProblem = true, item.key, cookieDomain(item), "", ""
	m.draft = item.cookie.String()
}

// cancelCookieEdit closes the editor without touching the jar.
func (a *app) cancelCookieEdit() {
	m := &a.cookieUI
	m.editing, m.editKey, m.editDomain, m.draft, m.problem, m.editDomainProblem = false, "", "", "", "", ""
}

// deleteEditedCookie removes the cookie the editor opened on.
func (a *app) deleteEditedCookie() {
	m := &a.cookieUI
	if m.editKey != "" {
		m.undo = nil
		a.requestCookies().remove(m.editKey)
	}
	a.cancelCookieEdit()
}

// cookieByKey finds a stored cookie for an editor save. An expired or already
// removed cookie has no origin to keep, so the domain card's host is used.
func (a *app) cookieByKey(key string) (storedCookie, bool) {
	for _, item := range a.requestCookies().snapshot() {
		if item.key == key {
			return item, true
		}
	}
	return storedCookie{}, false
}

// saveCookieDraft parses the editor's Set-Cookie line with net/http, accepts
// it only when the jar would keep it for the card's host, and replaces the
// cookie it edited. Values are not logged; the line reaches the jar directly.
func (a *app) saveCookieDraft() {
	m := &a.cookieUI
	if m.editKey == "" {
		domain, ok := normalizeCookieHost(m.editDomain)
		if !ok {
			m.editDomainProblem = locales.EnterAValidDomainName()
			return
		}
		m.editDomain = domain
	}
	c, err := http.ParseSetCookie(strings.TrimSpace(m.draft))
	if err != nil {
		m.problem = locales.InvalidCookieLine(err.Error())
		return
	}
	if len(c.Unparsed) > 0 {
		m.problem = locales.InvalidCookieLine(strings.Join(c.Unparsed, "; "))
		return
	}
	if err := c.Valid(); err != nil {
		m.problem = locales.InvalidCookieLine(err.Error())
		return
	}
	if c.MaxAge < 0 || !c.Expires.IsZero() && !c.Expires.After(time.Now()) && c.MaxAge <= 0 {
		m.problem = locales.CookieExpiresInThePast()
		return
	}
	if c.Path == "" {
		c.Path = "/"
	}
	u := cookieHostURL(m.editDomain)
	if m.editKey != "" {
		if old, ok := a.cookieByKey(m.editKey); ok {
			u = &old.origin
		}
	}
	probe := &cookieStore{}
	probe.SetCookies(u, []*http.Cookie{c})
	if len(probe.snapshot()) == 0 {
		m.problem = locales.CookieDomainWasRejectedFor()
		return
	}
	m.undo = nil
	a.requestCookies().putCookie(m.editKey, u, c)
	a.cancelCookieEdit()
}

// cookieDomainSnapshot keeps the exact cookies under one domain for undo.
func (a *app) cookieDomainSnapshot(domain string) map[string]storedCookie {
	items := map[string]storedCookie{}
	for _, item := range a.requestCookies().snapshot() {
		if cookieDomain(item) == domain {
			items[item.key] = item
		}
	}
	return items
}

// deleteCookieDomain removes every cookie of one domain card, and the card
// when the domain was only added for this dialog. Its records stay in the
// dialog's one undo row until the reader takes them back or changes another
// cookie; closing the dialog commits the deletion.
func (a *app) deleteCookieDomain(domain string) {
	items := a.cookieDomainSnapshot(domain)
	m := &a.cookieUI
	m.undo = nil
	a.requestCookies().clearDomain(domain)
	m.domains = slices.DeleteFunc(m.domains, func(d string) bool { return d == domain })
	if m.editing && m.editDomain == domain {
		a.cancelCookieEdit()
	}
	if len(items) > 0 {
		m.undo = &cookieUndo{domain: domain, items: items}
	}
}

// undoCookieDomain puts the exact records of the in-dialog deletion back.
func (a *app) undoCookieDomain() {
	m := &a.cookieUI
	pending := m.undo
	if pending == nil {
		return
	}
	m.undo = nil
	if err := a.requestCookies().restoreCookies(pending.items, map[string]storedCookie{}); err != nil {
		a.fail(locales.Cookies2(), err)
	}
}

// clearCookieJar empties the jar after the reader confirmed it.
func (a *app) clearCookieJar() {
	a.requestCookies().clear()
	m := &a.cookieUI
	m.undo = nil
	m.domains = nil
	a.cancelCookieEdit()
}

// cookieUndoRow is the one deletion this dialog can still take back. It sits
// at the top of the list, in place of the toast the screen behind it would
// otherwise show.
func (a *app) cookieUndoRow(t *ui.Theme) {
	pending := a.cookieUI.undo
	if pending == nil {
		return
	}
	p := uikit.Colors(t)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center), style.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusInner), style.Background(p.Window), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(p.Border)).Children(func() {
		uikit.Caption(locales.DeletedCookiesForDomain(pending.domain)).Grow(1).MinWidth(0).SingleLine()
		if uikit.LinkButton(locales.Undo()).Clicked() {
			a.undoCookieDomain()
		}
	})
}

func (a *app) cookiesModal(t *ui.Theme) {
	c := ui.Current()
	m := &a.cookieUI
	if !m.open {
		m.confirm, m.undo = false, nil
		return
	}
	p := uikit.Colors(t)
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&m.open, locales.Cookies2(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(540, height-80)).Children(func() {
			uikit.DialogTitle(locales.Cookies2())
			uikit.Meta(locales.SharedByRequestsRunnerScripts())
			keep := a.cookiePersistence
			if uikit.Checkbox(&keep, locales.KeepCookiesAfterQuitting()).Changed() {
				a.setCookiePersistence(keep)
			}
			hint := locales.CookiesInMemory()
			if a.cookiePersistence {
				hint = locales.CookiesPersistentSaved()
			}
			uikit.Hint(hint)
			if problem := a.requestCookies().problemText(); problem != "" {
				uikit.ErrorText(locales.CookieFileUnavailable(problem))
			}
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				if uikit.Input(&m.domainText).Label(locales.Domain()).Placeholder(locales.TypeADomainName()).
					AutoFocus().Changed() {
					m.domainProblem = ""
				}
				ui.Row().Style(style.NoShrink(true)).Disabled(strings.TrimSpace(m.domainText) == "").Children(func() {
					if uikit.LinkButton(locales.AddDomain(), plusIcon).Clicked() {
						a.addCookieDomain()
					}
				})
			})
			if m.domainProblem != "" {
				uikit.ErrorText(m.domainProblem)
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if m.editing {
				showDomain := m.editKey == "" && m.editDomain == ""
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusCard), style.Background(p.Window), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(p.Border)).Children(func() {
					title := locales.EditCookie()
					if m.editKey == "" {
						title = locales.AddCookie()
					}
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						uikit.BodyStrong(title).Grow(1)
						if m.editDomain != "" {
							uikit.Meta(m.editDomain).SingleLine()
						}
					})
					if showDomain {
						uikit.FormRow(locales.CookieDomain(), "", m.editDomainProblem, func() {
							if uikit.Input(&m.editDomain).Label(locales.CookieDomain()).Placeholder(locales.TypeADomainName()).
								AutoFocus().Changed() {
								m.editDomainProblem = ""
							}
						})
					}
					uikit.FormRow(locales.SetCookieLine(), "", m.problem, func() {
						area := uikit.TextArea(&m.draft).Height(64).Font(uikit.FontMono).Radius(uikit.RadiusControl).
							Label(locales.SetCookieLine())
						if !showDomain {
							area.AutoFocus()
						}
						if area.Changed() {
							m.problem = ""
						}
					})
					uikit.Hint(locales.CookieLineHint())
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						if m.editKey != "" && uikit.SecondaryButton(locales.Delete()).Clicked() {
							a.deleteEditedCookie()
						}
						ui.Spacer()
						if uikit.SecondaryButton(locales.Cancel()).Clicked() {
							a.cancelCookieEdit()
						}
						ui.Row().Style(style.NoShrink(true)).Disabled(strings.TrimSpace(m.draft) == "").Children(func() {
							if uikit.PrimaryButton(locales.Save()).Clicked() {
								a.saveCookieDraft()
							}
						})
					})
				})
			}
			a.cookieUndoRow(t)
			items := a.requestCookies().snapshot()
			groups := visibleCookieGroups(a.cookieGroups(items), m.domainText)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(groups) == 0 {
				ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					if strings.TrimSpace(m.domainText) != "" {
						uikit.EmptyState(locales.NoMatchingDomains(), locales.NoDomainsMatch(strings.TrimSpace(m.domainText)), nil)
						return
					}
					// The form already is the way to add one: a second Add
					// cookie below it would replace what is being typed.
					var addCookie func()
					if !m.editing {
						addCookie = func() {
							if uikit.PrimaryButton(locales.AddCookie()).Clicked() {
								a.startCookieAdd(a.cookieDialogHost())
							}
						}
					}
					uikit.EmptyState(locales.NoCookiesYet(), locales.NoCookiesYetHint(), addCookie)
				})
			} else {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
					for _, group := range groups {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Background(p.Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Key("cookie-domain:"+group.domain).Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Radius(uikit.RadiusCard), style.Background(p.Window), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(p.Border)).Children(func() {
							// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
								uikit.BodyStrong(group.domain).SingleLine().Grow(1).MinWidth(0)
								uikit.Meta(locales.CookieCount(len(group.items))).Shrink(0)
								if uikit.RowIconButton(locales.ClearCookiesForDomain(group.domain), locales.ClearCookiesForDomain(group.domain), lucide.Trash()).Clicked() {
									a.deleteCookieDomain(group.domain)
								}
							})
							// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
								for _, item := range group.items {
									tip := locales.CookieChipTip(item.cookie.Name, cookieDots(item.cookie.Value), item.cookie.Path)
									chip := uikit.ChipButton(item.cookie.Name, tip).Key(item.key).Children(func() {
										uikit.Caption(item.cookie.Name)
									})
									if chip.Clicked() {
										a.startCookieEdit(item)
									}
								}
								if uikit.LinkButton(locales.AddCookie(), plusIcon).Clicked() {
									a.startCookieAdd(group.domain)
								}
							})
						})
					}
				})
			}
			uikit.DialogFooter().Children(func() {
				ui.Row().Style(style.NoShrink(true)).Disabled(len(items) == 0).Children(func() {
					if uikit.SecondaryButton(locales.ClearAllCookies()).Clicked() {
						m.confirm = true
					}
				})
				ui.Spacer()
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					m.open = false
				}
			})
		})
	})
	if result := uikit.ConfirmDialog(&m.confirm, uikit.ConfirmOptions{
		Title:         locales.ClearAllCookiesQuestion(),
		Message:       locales.ClearAllCookiesMessage(),
		Severity:      uikit.SeverityDanger,
		Primary:       locales.ClearAll(),
		Cancel:        locales.Cancel(),
		PrimaryDanger: true,
	}); result != uikit.ConfirmNone {
		m.confirm = false
		if result == uikit.ConfirmPrimary {
			a.clearCookieJar()
		}
	}
}

// saveFlowCookies copies a captured exchange's Cookie and Set-Cookie values
// into the request workspace's jar for the exchange's URL. The request's
// cookies carry no domain or path, so they attach to that URL's host and path;
// response cookies keep the attributes the server sent.
func (a *app) saveFlowCookies(f flow) {
	u, err := url.Parse(f.url)
	if err != nil || u.Hostname() == "" {
		a.fail(locales.Cookies2(), fmt.Errorf("the captured exchange has no absolute URL"))
		return
	}
	var cookies []*http.Cookie
	for _, line := range f.reqHeader.Values("Cookie") {
		parsed, err := http.ParseCookie(line)
		if err != nil {
			continue
		}
		for _, c := range parsed {
			// The request header has no scope. A browser that sent it had at
			// least the request's directory, usually the whole host; Path "/"
			// is the useful host-only default and keeps sibling paths working.
			c.Path = "/"
			cookies = append(cookies, c)
		}
	}
	for _, line := range f.respHeader.Values("Set-Cookie") {
		parsed, err := http.ParseSetCookie(line)
		if err != nil {
			continue
		}
		cookies = append(cookies, parsed)
	}
	if len(cookies) == 0 {
		a.warn(locales.NoCookiesRecordedOnThis())
		return
	}
	a.requestCookies().SetCookies(u, cookies)
	a.done(locales.CookiesSavedToJar(len(cookies)))
}
