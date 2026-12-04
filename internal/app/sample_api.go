package app

// The sample API: a small collection the app answers itself through the
// collection mock server. A send goes through the capture proxy, so the same
// request people send appears in Live traffic. The collection's baseUrl
// Current value follows the mock's loopback URL; its Initial value stays empty.

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
)

// sampleBaseURLVariable is the collection variable every sample request uses.
// Its Initial value is empty in the library; the Current value is local.
const sampleBaseURLVariable = "baseUrl"

// sampleRequestOrder is the order list users see, not the file order: the
// tree groups the requests into folders, and this names the one to open.
var sampleRequestOrder = []string{
	"sample-list-users",
	"sample-get-user",
	"sample-create-user",
	"sample-update-user",
	"sample-delete-user",
	"sample-login",
	"sample-profile",
	"sample-passing-checks",
	"sample-failing-check",
	"sample-slow-response",
	"sample-server-error",
}

const (
	sampleUsersBody = `[{"id":1,"name":"Ada","email":"ada@example.com"},{"id":2,"name":"Grace","email":"grace@example.com"},{"id":3,"name":"Linus","email":"linus@example.com"}]`
	sampleUserBody  = `{"id":1,"name":"Ada","email":"ada@example.com"}`
)

// sampleCollection is the collection's requests and folders in the reader's
// language at seed time. The bodies are deliberately fake data.
func sampleCollection(name string, m locales.Messages) ([]savedRequest, []request.Folder) {
	basics := name + "/" + m.SampleBasicsFolder()
	auth := name + "/" + m.SampleAuthAndVariablesFolder()
	tests := name + "/" + m.SampleTestsFolder()
	debugging := name + "/" + m.SampleDebuggingFolder()
	folders := []request.Folder{
		{Path: name, Description: m.SampleApiDescription(), Variables: []request.Variable{{Name: sampleBaseURLVariable}}},
		{Path: basics},
		{Path: auth},
		{Path: tests},
		{Path: debugging},
	}
	requestAt := func(id, name, collection, method, path, description string) savedRequest {
		return savedRequest{Request: request.Request{
			ID: id, Name: name, Collection: collection, Method: method,
			URL:         "{{" + sampleBaseURLVariable + "}}" + path,
			Description: description,
			Auth:        request.Auth{Type: request.AuthInherit},
		}}
	}
	exampleOf := func(r savedRequest, status int, body string) request.Example {
		e := request.Example{
			ID: r.ID + "-response", Name: fmt.Sprintf("%d %s", status, http.StatusText(status)),
			Status: status, Body: body,
			Request: request.ExampleRequest{Method: r.Method, URL: r.URL, Headers: r.Headers, Body: r.Body},
		}
		if body != "" {
			e.Headers = "Content-Type: application/json"
		}
		return e
	}
	withExample := func(r savedRequest, status int, body string) savedRequest {
		r.Examples = []request.Example{exampleOf(r, status, body)}
		return r
	}

	list := withExample(requestAt("sample-list-users", m.SampleListUsers(), basics, "GET", "/users", m.SampleListUsersDescription()), 200, sampleUsersBody)
	get := withExample(requestAt("sample-get-user", m.SampleGetUser(), basics, "GET", "/users/1", m.SampleGetUserDescription()), 200, sampleUserBody)
	create := requestAt("sample-create-user", m.SampleCreateUser(), basics, "POST", "/users", m.SampleCreateUserDescription())
	create.Headers, create.Body = "Content-Type: application/json", `{"name":"Edsger","email":"edsger@example.com"}`
	create = withExample(create, 201, `{"id":4,"name":"Edsger","email":"edsger@example.com"}`)
	update := requestAt("sample-update-user", m.SampleUpdateUser(), basics, "PUT", "/users/1", m.SampleUpdateUserDescription())
	update.Headers, update.Body = "Content-Type: application/json", `{"name":"Ada Lovelace","email":"ada@example.com"}`
	update = withExample(update, 200, `{"id":1,"name":"Ada Lovelace","email":"ada@example.com"}`)
	deleteUser := requestAt("sample-delete-user", m.SampleDeleteUser(), basics, "DELETE", "/users/1", m.SampleDeleteUserDescription())
	deleteUser = withExample(deleteUser, 204, "")

	login := requestAt("sample-login", m.SampleLogIn(), auth, "POST", "/login", m.SampleLogInDescription())
	login.Headers, login.Body = "Content-Type: application/json", `{"email":"ada@example.com","password":"sample-password"}`
	login = withExample(login, 200, `{"access_token":"sample-token","token_type":"Bearer"}`)
	profile := requestAt("sample-profile", m.SampleGetMyProfile(), auth, "GET", "/me", m.SampleGetMyProfileDescription())
	profile.Headers = fmt.Sprintf("Authorization: Bearer {{response %q \"/access_token\"}}", m.SampleLogIn())
	profile = withExample(profile, 200, sampleUserBody)

	passing := requestAt("sample-passing-checks", m.SamplePassingChecks(), tests, "GET", "/users", m.SamplePassingChecksDescription())
	passing.Checks = request.Checks{Status: "200", JSON: `/0/email = "ada@example.com"`}
	passing.Post = `pm.test("three users", function () { pm.expect(pm.response.json().length).to.equal(3); });`
	passing = withExample(passing, 200, sampleUsersBody)
	failing := requestAt("sample-failing-check", m.SampleFailingCheck(), tests, "GET", "/users/1", m.SampleFailingCheckDescription())
	failing.Checks = request.Checks{Status: "200", JSON: `/name = "Grace"`}
	failing = withExample(failing, 200, sampleUserBody)

	slow := withExample(requestAt("sample-slow-response", m.SampleSlowResponse(), debugging, "GET", "/slow", m.SampleSlowResponseDescription()), 200, `{"status":"slow","delayMs":1500}`)
	slow.Examples[0].DelayMS = 1500
	serverError := withExample(requestAt("sample-server-error", m.SampleServerError(), debugging, "GET", "/error", m.SampleServerErrorDescription()), 500, `{"error":"Something went wrong","code":"sample_error"}`)

	// Passing checks deliberately shares GET /users with List users, and A
	// failing check shares GET /users/1 with Get a user. Both examples on a
	// shared route keep the same body as the first one, so either match still
	// gives each request its intended response.
	return []savedRequest{list, get, create, update, deleteUser, login, profile, passing, failing, slow, serverError}, folders
}

// seedSampleCollection writes the sample collection into the active library
// through the normal library save path. The caller decides whether this is a
// first launch or an explicit "Try the sample API".
func (a *app) seedSampleCollection() error {
	m := locales.In(i18n.Locale())
	name := m.SampleApiName()
	if slices.Contains(a.collectionNames(), name) {
		name = a.newCollectionName(name)
	}
	requests, folders := sampleCollection(name, m)
	previous := a.library.folderOrder
	order := maps.Clone(previous)
	if order == nil {
		order = map[string][]string{}
	}
	var children []string
	for _, f := range folders {
		if parentPath(f.Path) == name {
			children = append(children, nameOfPath(f.Path))
		}
	}
	order[name] = children
	a.library.folderOrder = order
	if err := a.writeLibrary(append(slices.Clone(a.requests), requests...), append(slices.Clone(a.folders), folders...)); err != nil {
		a.library.folderOrder = previous
		return err
	}
	return nil
}

// seedSampleCollectionOnFirstLaunch runs once, on the launch where settings
// did not exist yet. It leaves a library that already has the sample name
// alone, and the in-memory firstRun answer keeps it in step with the guide.
func (a *app) seedSampleCollectionOnFirstLaunch() {
	if !a.firstRun || len(a.sampleRequests()) > 0 || slices.Contains(a.collectionNames(), locales.SampleApiName()) {
		return
	}
	if err := a.seedSampleCollection(); err != nil {
		a.fail(locales.SampleApiName(), err)
	}
}

// sampleCollectionPath is the collection the sample requests live under, so a
// renamed collection still gets its mock. Empty when no sample request is
// loaded.
func (a *app) sampleCollectionPath() (string, bool) {
	for _, r := range a.requests {
		if strings.HasPrefix(r.ID, "sample-") {
			if path := collectionRoot(r.Collection); path != "" {
				return path, true
			}
		}
	}
	return "", false
}

// sampleRequests lists the loaded sample requests in their authored order,
// followed by any sample request outside the known definitions.
func (a *app) sampleRequests() []savedRequest {
	var out []savedRequest
	seen := make(map[string]bool, len(sampleRequestOrder))
	for _, id := range sampleRequestOrder {
		if at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == id }); at >= 0 {
			out = append(out, a.requests[at])
			seen[id] = true
		}
	}
	for _, r := range a.requests {
		if strings.HasPrefix(r.ID, "sample-") && !seen[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

// startSampleMock starts the sample collection's mock if needed and makes its
// URL the collection's local baseUrl. The write is skipped when the value is
// already right, so a launch does not touch env.json.
func (a *app) startSampleMock(path string) (*collectionMock, error) {
	m, err := a.startCollectionMockQuiet(path)
	if err != nil {
		return nil, err
	}
	if a.folderCurrent[path][sampleBaseURLVariable] != m.url {
		if a.envsProblem != "" {
			return nil, errors.New(a.envsProblem)
		}
		a.applyWrites([]request.Write{{Scope: "collection", Path: path, Name: sampleBaseURLVariable, Value: m.url}})
		if a.folderCurrent[path][sampleBaseURLVariable] != m.url {
			return nil, fmt.Errorf("could not save %s in the collection's Current values", sampleBaseURLVariable)
		}
	}
	a.refreshCollectionMocks()
	return m, nil
}

// startSampleMockForLoadedLibrary keeps a sample collection's mock running
// after a restart; it is quiet at launch and stops with the other mocks.
func (a *app) startSampleMockForLoadedLibrary() {
	path, ok := a.sampleCollectionPath()
	if !ok {
		return
	}
	if _, err := a.startSampleMock(path); err != nil {
		a.fail(locales.SampleApiName(), err)
	}
}

// trySampleAPI is the one-button sample: seed it if it is gone, start its
// local mock, and open its first request in the editor.
func (a *app) trySampleAPI() {
	requests := a.sampleRequests()
	if len(requests) == 0 {
		if err := a.seedSampleCollection(); err != nil {
			a.fail(locales.SampleApiName(), err)
			return
		}
		requests = a.sampleRequests()
	}
	if len(requests) == 0 {
		a.fail(locales.SampleApiName(), errors.New("the sample collection has no requests"))
		return
	}
	path := collectionRoot(requests[0].Collection)
	if path == "" {
		a.fail(locales.SampleApiName(), errors.New("the sample collection has no collection path"))
		return
	}
	if _, err := a.startSampleMock(path); err != nil {
		a.fail(locales.SampleApiName(), err)
		return
	}
	a.openSaved(requests[0].key())
}
