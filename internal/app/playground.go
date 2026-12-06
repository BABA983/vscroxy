package app

// The Playground: a collection with one request per feature, sent to a local
// server the app runs (package playground). A send goes through the capture
// proxy, so the same request people send appears in Live traffic. The
// collection's address variables have Current values that follow the
// server's loopback ports; their Initial values stay empty.

import (
	"errors"
	"fmt"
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
	name := locales.PlaygroundName()
	if slices.Contains(a.collectionNames(), name) {
		name = a.newCollectionName(name)
	}
	requests, folders := playground.Collection(name, i18n.Locale())
	saved := make([]savedRequest, len(requests))
	for i, r := range requests {
		saved[i] = savedRequest{Request: r}
	}
	previous := a.library.folderOrder
	order := maps.Clone(previous)
	if order == nil {
		order = map[string][]string{}
	}
	for _, f := range folders[1:] {
		parent := parentPath(f.Path)
		order[parent] = append(order[parent], nameOfPath(f.Path))
	}
	a.library.folderOrder = order
	if err := a.writeLibrary(append(slices.Clone(a.requests), saved...), append(slices.Clone(a.folders), folders...)); err != nil {
		a.library.folderOrder = previous
		return err
	}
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
			return fmt.Errorf("could not save %s in the collection's Current values", w.Name)
		}
	}
	return nil
}

// stopPlayground closes the server; the app calls it on quit.
func (a *app) stopPlayground() {
	if a.playground != nil {
		_ = a.playground.Close()
		a.playground = nil
	}
}

// startPlaygroundForLoadedLibrary keeps the Playground's server running after
// a restart; it is quiet at launch and stops when the app quits.
func (a *app) startPlaygroundForLoadedLibrary() {
	path, ok := a.playgroundPath()
	if !ok {
		return
	}
	if err := a.startPlayground(path); err != nil {
		a.fail(locales.PlaygroundName(), err)
	}
}

// openPlayground is the one-button tour: seed the collection if it is gone,
// start its server, and open its first request in the editor.
func (a *app) openPlayground() {
	requests := a.playgroundRequests()
	if len(requests) == 0 {
		if err := a.seedPlayground(); err != nil {
			a.fail(locales.PlaygroundName(), err)
			return
		}
		requests = a.playgroundRequests()
	}
	if len(requests) == 0 {
		a.fail(locales.PlaygroundName(), errors.New("the Playground collection has no requests"))
		return
	}
	path := collectionRoot(requests[0].Collection)
	if path == "" {
		a.fail(locales.PlaygroundName(), errors.New("the Playground collection has no collection path"))
		return
	}
	if err := a.startPlayground(path); err != nil {
		a.fail(locales.PlaygroundName(), err)
		return
	}
	a.openSaved(requests[0].key())
}
