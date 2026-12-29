package app

// The Playground: a collection with one request per feature, sent to a local
// server the app runs (package playground). A send goes through the capture
// proxy, so the same request people send appears in Live traffic. The
// collection's address variables have Current values that follow the
// server's loopback ports; their Initial values stay empty.

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/baba983/vscroxy/internal/playground"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
)

// playgroundOrder is the collection's request IDs in reading order; the
// first one is what Open the Playground shows.
var playgroundOrder = sync.OnceValue(func() []string {
	requests, _ := playground.Collection("", "en")
	ids := make([]string, len(requests))
	for i, r := range requests {
		ids[i] = r.ID
	}
	return ids
})

// seedPlayground writes the Playground collection, in the reader's language,
// into the active library through the normal library save path. The caller
// decides whether this is a first launch or an explicit Open the Playground.
func (a *app) seedPlayground() error {
	if a.requestsProblem != "" {
		return errors.New(locales.ProblemLibraryUntouched(a.requestsProblem))
	}
	names := a.collectionNames()
	name := availableImportName(names, locales.PlaygroundName())
	for _, existing := range names {
		if strings.EqualFold(existing, name) {
			return errors.New(locales.ProblemLibraryCase(existing, name))
		}
	}
	requests, folders := playground.Collection(name, i18n.Locale())
	saved := make([]savedRequest, len(requests))
	for i, r := range requests {
		saved[i] = savedRequest{Request: r}
	}
	order := map[string][]string{}
	for _, f := range folders[1:] {
		parent := parentPath(f.Path)
		order[parent] = append(order[parent], nameOfPath(f.Path))
	}
	// Seeding a new collection must not re-encode or back up unrelated
	// requests, even when their files predate generated IDs.
	if a.library.root != "" {
		files, err := libraryFiles(saved, folders, order)
		if err != nil {
			return err
		}
		maps.Copy(files, a.library.known)
		if err := a.library.apply(files); err != nil {
			return err
		}
	}
	maps.Copy(order, a.library.folderOrder)
	a.library.folderOrder = order
	a.requests = append(a.requests, saved...)
	a.folders = append(a.folders, folders...)
	a.requestGen++
	a.refreshCollectionMocks()
	return nil
}

// seedPlaygroundOnFirstLaunch runs once, on the launch where settings did not
// exist yet. It leaves a library that already has the name alone, and the
// in-memory firstRun answer keeps it in step with the guide.
func (a *app) seedPlaygroundOnFirstLaunch() {
	if !a.firstRun || len(a.playgroundRequests()) > 0 || slices.Contains(a.collectionNames(), locales.PlaygroundName()) {
		return
	}
	if err := a.seedPlayground(); err != nil {
		a.fail(locales.PlaygroundName(), err)
	}
}

// playgroundPath is the collection the Playground requests live under, so a
// renamed collection still gets its server. Empty when none is loaded.
func (a *app) playgroundPath() (string, bool) {
	for _, r := range a.requests {
		if strings.HasPrefix(r.ID, playground.IDPrefix) {
			if path := collectionRoot(r.Collection); path != "" {
				return path, true
			}
		}
	}
	return "", false
}

// playgroundRequests lists the loaded Playground requests in their authored
// order, followed by any other request with the Playground's ID prefix.
func (a *app) playgroundRequests() []savedRequest {
	var out []savedRequest
	order := playgroundOrder()
	seen := make(map[string]bool, len(order))
	for _, id := range order {
		if at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == id }); at >= 0 {
			out = append(out, a.requests[at])
			seen[id] = true
		}
	}
	for _, r := range a.requests {
		if strings.HasPrefix(r.ID, playground.IDPrefix) && !seen[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

// startPlayground starts the server if needed and makes its addresses the
// collection's Current values. The write is skipped when they are already
// right, so a launch does not touch env.json.
func (a *app) startPlayground(path string) error {
	if a.playground == nil {
		s, err := playground.Start()
		if err != nil {
			return err
		}
		a.playground = s
	}
	var writes []request.Write
	for name, value := range a.playground.Variables() {
		// Older copies have no TLS lesson and may use httpsUrl themselves.
		if name == playground.VarHTTPSURL && !slices.ContainsFunc(a.requests, func(r savedRequest) bool {
			return strings.HasPrefix(r.ID, playground.IDPrefix+"learn-tls-") && collectionRoot(r.Collection) == path
		}) {
			continue
		}
		if a.folderCurrent[path][name] != value {
			writes = append(writes, request.Write{Scope: "collection", Path: path, Name: name, Value: value})
		}
	}
	if len(writes) == 0 {
		return nil
	}
	if a.envsProblem != "" {
		return errors.New(a.envsProblem)
	}
	a.applyWrites(writes)
	for _, w := range writes {
		if a.folderCurrent[path][w.Name] != w.Value {
			return errors.New(locales.ProblemPlaygroundSave(w.Name))
		}
	}
	return nil
}

// stopPlayground closes the server, if it runs.
func (a *app) stopPlayground() {
	if a.playground != nil {
		_ = a.playground.Close()
		a.playground = nil
	}
}

// playgroundFollowsLibrary runs the server while the library has a Playground
// request and stops it once the last one is gone: at launch, and after a
// deletion, its undo or its redo.
func (a *app) playgroundFollowsLibrary() {
	path, ok := a.playgroundPath()
	if !ok {
		a.stopPlayground()
		return
	}
	if err := a.startPlayground(path); err != nil {
		a.fail(locales.PlaygroundName(), err)
	}
}

// openPlayground is the one-button tour: seed the collection if it is gone,
// start its server, and open its first request in the editor.
func (a *app) openPlayground() {
	a.openLesson("")
}

func (a *app) openLesson(prefix string) {
	requests := a.playgroundRequests()
	if len(requests) == 0 {
		if err := a.seedPlayground(); err != nil {
			a.fail(locales.PlaygroundName(), err)
			return
		}
		requests = a.playgroundRequests()
	}
	if len(requests) == 0 {
		a.fail(locales.PlaygroundName(), errors.New(locales.ProblemPlaygroundEmpty()))
		return
	}
	path := collectionRoot(requests[0].Collection)
	if path == "" {
		a.fail(locales.PlaygroundName(), errors.New(locales.ProblemPlaygroundPath()))
		return
	}
	if err := a.startPlayground(path); err != nil {
		a.fail(locales.PlaygroundName(), err)
		return
	}
	for _, r := range requests {
		if strings.HasPrefix(r.ID, prefix) {
			a.openSaved(r.key())
			return
		}
	}
}
