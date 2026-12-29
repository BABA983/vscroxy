package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/egoist/mygo/ui"
)

// imported is what a test compares of a saved request; the ID is new and
// random, so only its presence is checked.
type imported struct {
	Collection, Name, Method, URL, Headers, Body string
	Auth                                         request.Auth
}

func importedRequests(t *testing.T, list []savedRequest) []imported {
	t.Helper()
	var out []imported
	for _, r := range list {
		if r.ID == "" {
			t.Errorf("request %q has no ID", r.Name)
		}
		out = append(out, imported{r.Collection, r.Name, r.Method, r.URL, r.Headers, r.Body, r.Auth})
	}
	return out
}

const harFixture = `{"log":{"version":"1.2","creator":{"name":"test","version":"1"},"entries":[
{"startedDateTime":"2026-10-01T10:00:00Z","time":12,"request":{"method":"GET","url":"https://api.example.com/users?page=1","httpVersion":"HTTP/2",
 "headers":[{"name":":authority","value":"api.example.com"},{"name":"Authorization","value":"Bearer abc123"},{"name":"Accept","value":"application/json"}]},
 "response":{"status":200,"content":{"size":2,"mimeType":"application/json","text":"[]"}}},
{"startedDateTime":"2026-10-01T10:00:01Z","time":5,"request":{"method":"CONNECT","url":"api.example.com:443","headers":[]},"response":{"status":200,"content":{}}},
{"startedDateTime":"2026-10-01T10:00:02Z","time":30,"request":{"method":"POST","url":"https://api.example.com/users","headers":[
 {"name":"Content-Type","value":"application/json"},{"name":"Content-Length","value":"14"},{"name":"Connection","value":"keep-alive"}],
 "postData":{"mimeType":"application/json","text":"{\"name\":\"Ada\"}"}},"response":{"status":201,"content":{}}},
{"startedDateTime":"2026-10-01T10:00:03Z","time":8,"request":{"method":"POST","url":"https://cdn.example.org/upload","headers":[{"name":"Content-Type","value":"application/octet-stream"}],
 "postData":{"mimeType":"application/octet-stream","text":"//4A","encoding":"base64"}},"response":{"status":204,"content":{}}},
{"startedDateTime":"2026-10-01T10:00:04Z","time":9,"request":{"method":"GET","url":"https://api.example.com/users?page=2","headers":[]},"response":{"status":200,"content":{}}},
{"startedDateTime":"2026-10-01T10:00:05Z","time":3,"request":{"method":"GET","url":"wss://api.example.com/live","headers":[]},"response":{"status":101,"content":{}}},
{"startedDateTime":"2026-10-01T10:00:06Z","time":4,"request":{"method":"GET","url":"https://cdn.example.org/logo.png","headers":[]},"response":{"status":200,"content":{}}}
]}}`

func TestImportHARMakesACollectionLikeSaveAsRequest(t *testing.T) {
	a := libraryApp(t)
	a.requests = []savedRequest{{ID: "old", Name: "Kept", Collection: "traffic", Method: "GET", URL: "https://example.com"}}
	a.importData([]byte(harFixture), "/tmp/traffic.har")
	want := []imported{
		{Collection: "traffic", Name: "Kept", Method: "GET", URL: "https://example.com"},
		{Collection: "traffic 2", Name: "GET api.example.com/users", Method: "GET", URL: "https://api.example.com/users?page=1",
			Headers: "Accept: application/json", Auth: request.Auth{Type: "Bearer", Token: "abc123"}},
		{Collection: "traffic 2", Name: "POST api.example.com/users", Method: "POST", URL: "https://api.example.com/users",
			Headers: "Content-Type: application/json", Body: `{"name":"Ada"}`},
		{Collection: "traffic 2", Name: "GET api.example.com/users (2)", Method: "GET", URL: "https://api.example.com/users?page=2"},
		{Collection: "traffic 2", Name: "GET cdn.example.org/logo.png", Method: "GET", URL: "https://cdn.example.org/logo.png"},
	}
	if got := importedRequests(t, a.requests); !reflect.DeepEqual(got, want) {
		t.Fatalf("requests\n got %+v\nwant %+v", got, want)
	}
	if !a.importReport.open || a.importReport.title != "Imported “traffic 2” · 4 requests" {
		t.Fatalf("report %+v, message %q", a.importReport, a.message)
	}
	wantWarnings := []string{
		"1 entry skipped: CONNECT tunnel, no HTTP request to save",
		"1 entry skipped: non-UTF-8 request bodies cannot be opened in the text request editor",
		"1 entry skipped: WebSocket connection",
	}
	if !reflect.DeepEqual(a.importReport.lines, wantWarnings) {
		t.Errorf("warnings %q", a.importReport.lines)
	}
	// The library on disk holds them after a restart.
	reloaded, err := loadLibraryRequests(a.library.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded) != 5 {
		t.Errorf("reloaded %d requests", len(reloaded))
	}
}

func TestImportHARLimitsEntries(t *testing.T) {
	a := libraryApp(t)
	entry := `{"request":{"method":"GET","url":"https://api.example.com/n","headers":[]},"response":{"status":200,"content":{}}}`
	data := `{"log":{"entries":[` + strings.Repeat(entry+",", maxHAREntries+2) + entry + `]}}`
	a.importData([]byte(data), "many.har")
	if len(a.requests) != maxHAREntries || a.requests[maxHAREntries-1].Name != "GET api.example.com/n (1000)" {
		t.Fatalf("%d requests", len(a.requests))
	}
	if !reflect.DeepEqual(a.importReport.lines, []string{"3 entries beyond the first 1000 were not imported"}) {
		t.Errorf("warnings %q", a.importReport.lines)
	}
}

const openAPIFixture = `openapi: 3.0.3
info:
  title: Pet Store
  version: "1.0"
servers:
  - url: https://petstore.example.com/v1
paths:
  /pets:
    get:
      tags: [pets]
      summary: List pets
      responses: {"200": {description: ok}}
    post:
      tags: [pets]
      operationId: createPet
      responses: {"201": {description: created}}
  /pets/{petId}:
    get:
      tags: [pets, admin]
      parameters:
        - {name: petId, in: path, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
  /stores:
    get:
      tags: [stores]
      summary: List pets
      responses: {"200": {description: ok}}
  /health:
    get:
      responses: {"200": {description: ok}}
`

func TestPasteCollectionWaitsForConfirmation(t *testing.T) {
	for format, source := range map[string]string{
		"OpenAPI": openAPIFixture,
		"Postman": `{"info":{"name":"Shop"},"item":[{"name":"Items","request":{"method":"GET","url":"https://example.test/items"}}]}`,
		".http":   "@base = https://example.test\n### Items\nGET {{base}}/items\n",
	} {
		t.Run(format, func(t *testing.T) {
			a := libraryApp(t)
			p, err := readImport([]byte(source), "")
			if err != nil {
				t.Fatal(err)
			}
			if p.format != format || len(a.requests) != 0 || len(a.folders) != 0 {
				t.Fatal("wrong format or preview modified library")
			}
			c := p.Collections[0]
			a.applyImport(p, true)
			if len(a.requests) != len(c.Requests) || len(a.requests) == 0 {
				t.Fatalf("preview: %d, imported: %d", len(c.Requests), len(a.requests))
			}
			if format == ".http" && a.inheritance(c.Name).Values(nil)["base"] != "https://example.test" {
				t.Fatal("lost collection variables")
			}
		})
	}
	if _, err := readImport([]byte(`{"values":[]}`), ""); err == nil {
		t.Fatal("accepted unrelated JSON")
	}
}

func TestImportConflictCopyAndMerge(t *testing.T) {
	a := libraryApp(t)
	read := func(path string) *importPlan {
		t.Helper()
		p, err := readImport([]byte(`{"info":{"name":"Shop"},"variable":[{"key":"region","value":"eu"}],"item":[{"name":"Orders","item":[{"id":"stable","name":"List","request":{"method":"GET","url":"https://example.test/`+path+`"}}]}]}`), "wrong.http")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a.applyImport(read("first"), true)
	p := read("second")
	if len(a.importConflicts(p, false)) == 0 || p.Collections[0].Name != "Shop" {
		t.Fatal("missing conflict or preview mutated plan")
	}
	a.applyImport(p, true)
	if len(a.requests) != 2 || a.requests[0].ID == a.requests[1].ID || a.requests[1].Collection != "Shop 2/Orders" || a.inheritance("Shop 2/Orders").Values(nil)["region"] != "eu" {
		t.Fatal("copy lost nested path, identity or variables")
	}
	a.applyImport(read("updated"), false)
	if len(a.requests) != 2 || a.requests[0].URL != "https://example.test/updated" || a.requests[1].URL != "https://example.test/second" {
		t.Fatal("merge did not target the original request")
	}
}

func TestImportVariableConflicts(t *testing.T) {
	a := libraryApp(t)
	a.envs = []environment{{Name: "Dev", Vars: map[string]string{"region": "old"}}}
	a.globals = map[string]string{"region": "old"}
	for _, scope := range []string{"environment", "globals"} {
		p, err := readImport([]byte(`{"name":"Dev","_postman_variable_scope":"`+scope+`","values":[{"key":"region","value":"new"},{"key":"added","value":"yes"}]}`), "")
		if err != nil {
			t.Fatal(err)
		}
		if len(a.importConflicts(p, false)) != 1 {
			t.Fatalf("missing %s conflict", scope)
		}
		a.applyImport(p, true)
	}
	if len(a.envs) != 2 || a.envs[0].Vars["region"] != "old" || a.envs[1].Name != "Dev 2" || a.envs[1].Vars["region"] != "new" || a.globals["region"] != "old" || a.globals["added"] != "yes" {
		t.Fatal("keep both must preserve existing values and import new keys")
	}
}

func TestImportOpenAPIMakesACollectionWithAFolderPerTag(t *testing.T) {
	a := libraryApp(t)
	a.importData([]byte(openAPIFixture), "petstore.yaml")
	base := "https://petstore.example.com/v1"
	want := []imported{
		{Collection: "Pet Store", Name: "GET /health", Method: "GET", URL: base + "/health"},
		{Collection: "Pet Store/pets", Name: "List pets", Method: "GET", URL: base + "/pets"},
		{Collection: "Pet Store/pets", Name: "createPet", Method: "POST", URL: base + "/pets"},
		{Collection: "Pet Store/pets", Name: "GET /pets/{petId}", Method: "GET", URL: base + "/pets/{{petId}}"},
		{Collection: "Pet Store/stores", Name: "List pets", Method: "GET", URL: base + "/stores"},
	}
	for i := range want {
		want[i].Auth.Type = request.AuthInherit
	}
	if got := importedRequests(t, a.requests); !reflect.DeepEqual(got, want) {
		t.Fatalf("requests\n got %+v\nwant %+v", got, want)
	}
	if a.message != "Imported “Pet Store” · 5 requests" || len(a.folders) != 0 {
		t.Errorf("message %q, folders %+v", a.message, a.folders)
	}
	// Importing it again makes a second collection; the API editor's
	// button does the same for the contract it shows.
	a.importData([]byte(openAPIFixture), "petstore.yaml")
	if len(a.requests) != 10 || a.requests[9].Collection != "Pet Store 2/stores" {
		t.Errorf("second import %+v", importedRequests(t, a.requests[5:]))
	}
}

func TestImportOpenAPIWithoutServerAddsBaseURLVariable(t *testing.T) {
	a := libraryApp(t)
	a.importData([]byte(`{"openapi":"3.1.0","info":{"title":"Tiny","version":"1"},"paths":{"/ping":{"get":{"tags":["ops"],"responses":{"200":{"description":"ok"}}}}}}`), "tiny.json")
	if got := importedRequests(t, a.requests); !reflect.DeepEqual(got, []imported{{Collection: "Tiny/ops", Name: "GET /ping", Method: "GET", URL: "{{base_url}}/ping", Auth: request.Auth{Type: request.AuthInherit}}}) {
		t.Fatalf("requests %+v", got)
	}
	if !reflect.DeepEqual(a.folders, []request.Folder{{Path: "Tiny", Variables: []request.Variable{{Name: "base_url"}}}}) {
		t.Errorf("folders %+v", a.folders)
	}
	if _, ok := a.inheritance("Tiny/ops").Values(nil)["base_url"]; !ok {
		t.Errorf("base_url is not a collection variable: %+v", a.folders)
	}
}

func TestImportRejectsUnknownFilesListingEveryKind(t *testing.T) {
	a := libraryApp(t)
	a.importData([]byte(`{"foo":"bar"}`), "unknown.json")
	if !strings.HasPrefix(a.message, "Import: not a supported file (Postman, Insomnia, Hoppscotch, Thunder Client, SoapUI, JMeter, Swagger 2, HAR, OpenAPI 3.0/3.1)") || len(a.requests) != 0 {
		t.Errorf("message %q, requests %d", a.message, len(a.requests))
	}
}

func TestImportSwagger2Collection(t *testing.T) {
	a := libraryApp(t)
	a.importData([]byte(`swagger: "2.0"
info: {title: Tiny, version: "1"}
host: api.example.com
basePath: /v1
schemes: [https]
paths:
  /ping:
    get:
      tags: [ops]
      responses: {"200": {description: ok}}
`), "tiny.yaml")
	want := []imported{{Collection: "Tiny/ops", Name: "GET /ping", Method: "GET", URL: "https://api.example.com/v1/ping", Auth: request.Auth{Type: request.AuthInherit}}}
	if got := importedRequests(t, a.requests); !reflect.DeepEqual(got, want) {
		t.Fatalf("requests\n got %+v\nwant %+v", got, want)
	}
	if !strings.HasPrefix(a.requests[0].ID, "swagger2-") {
		t.Errorf("Swagger 2 request ID %q is not stable", a.requests[0].ID)
	}
	if a.message != "Imported “Tiny” · 1 request" || a.importReport.open {
		t.Errorf("message %q, report %+v", a.message, a.importReport)
	}
}

func TestImportInsomniaV4CollectionAndEnvironment(t *testing.T) {
	a := libraryApp(t)
	data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", "insomnia-v4.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.importData(data, "insomnia.json")
	if len(a.requests) != 4 || a.requests[0].Collection != "Shop API/Orders" || a.requests[0].URL != "{{base_url}}/orders?page=1" {
		t.Fatalf("requests %+v", importedRequests(t, a.requests))
	}
	if len(a.envs) != 2 || a.envs[1].Name != "Staging" || a.envs[1].Vars["token"] != "staging-token" {
		t.Errorf("environments %+v", a.envs)
	}
	if !a.importReport.open || !strings.Contains(strings.Join(a.importReport.lines, "\n"), "with a description") {
		t.Errorf("report %+v", a.importReport)
	}
	var orders *request.Folder
	for i := range a.folders {
		if a.folders[i].Path == "Shop API/Orders" {
			orders = &a.folders[i]
		}
	}
	if orders == nil || orders.Auth.Type != "Basic" {
		t.Errorf("folders %+v", a.folders)
	}
	// Importing the same export again updates the same requests.
	a.importData(data, "insomnia.json")
	if len(a.requests) != 4 {
		t.Errorf("re-import made %d requests", len(a.requests))
	}
}

func TestImportHoppscotchCollection(t *testing.T) {
	a := libraryApp(t)
	data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", "hoppscotch.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.importData(data, "hoppscotch.json")
	if len(a.requests) != 4 || a.requests[0].Collection != "Echo/Users" || a.requests[0].URL != "https://echo.example.com/users?page=1" {
		t.Fatalf("requests %+v", importedRequests(t, a.requests))
	}
	if !a.importReport.open || !strings.Contains(strings.Join(a.importReport.lines, "\n"), "collection headers were dropped") {
		t.Errorf("report %+v", a.importReport)
	}
}

func TestImportHoppscotchEnvironment(t *testing.T) {
	a := libraryApp(t)
	data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", "hoppscotch-env.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.importData(data, "hoppscotch-env.json")
	if len(a.envs) != 2 || a.envs[0].Name != "Dev" || a.envs[0].Current["token"] != "dev-token" || !a.envs[0].Credentials["token"] || a.envs[0].Vars["token"] != "" || a.envs[1].Name != "Prod" {
		t.Fatalf("environments %+v", a.envs)
	}
	if !a.importReport.open || a.importReport.title != "Imported 2 environments" {
		t.Errorf("report %+v, message %q", a.importReport, a.message)
	}
}

// Importing environments must not drop the local values of the other scopes
// from env.json. The new environment's own Current values stay local.
func TestImportEnvironmentKeepsOtherLocalScopes(t *testing.T) {
	a := libraryApp(t)
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.activeEnv = "Local"
	a.envs = []environment{{Name: "Local", Vars: map[string]string{"base": "https://initial"}}}
	a.globals = map[string]string{"team": "team-initial"}
	a.globalsCurrent = map[string]string{"team": "team-local"}
	a.folderCurrent = map[string]map[string]string{"Shop": {"base": "folder-local"}}
	a.folderCredentials = map[string]map[string]bool{"Shop": {"token": true}}
	if err := a.saveLocalEnvs(); err != nil {
		t.Fatal(err)
	}
	a.importThirdParty(imports.Result{Environments: []imports.Environment{{
		Name: "Imported", Values: map[string]string{"base": "https://imported"},
		Current: map[string]string{"token": "secret"}, Credentials: map[string]bool{"token": true},
	}}}, "Import environment")
	f, err := loadEnvs(&store.File{Path: a.envsPath})
	if err != nil {
		t.Fatal(err)
	}
	if f.GlobalsCurrent["team"] != "team-local" || f.FolderCurrent["Shop"]["base"] != "folder-local" || !f.FolderCredentials["Shop"]["token"] {
		t.Fatalf("other local scopes were dropped: %+v", f)
	}
	var imported *environment
	for i := range f.Envs {
		if f.Envs[i].Name == "Imported" {
			imported = &f.Envs[i]
		}
	}
	if imported == nil || imported.Vars["base"] != "https://imported" || imported.Current["token"] != "secret" || !imported.Credentials["token"] {
		t.Fatalf("imported environment = %+v", imported)
	}
}

// Re-importing a collection replaces its settings; the old path-keyed Current
// values must not attach to the new requests.
func TestImportReplacingCollectionDropsOldCurrent(t *testing.T) {
	a := libraryApp(t)
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.requests = []savedRequest{{ID: "old", Name: "Old", Collection: "Shop", Method: "GET", URL: "https://old.example.com"}}
	a.folders = []request.Folder{{Path: "Shop", Variables: []request.Variable{{Name: "base", Initial: "shared"}}}}
	a.folderCurrent = map[string]map[string]string{
		"Shop":      {"base": "old-local"},
		"Shop/Old":  {"nested": "old-nested"},
		"Elsewhere": {"keep": "elsewhere-local"},
	}
	a.folderCredentials = map[string]map[string]bool{"Shop": {"token": true}, "Elsewhere": {"token": true}}
	a.importThirdParty(imports.Result{Collections: []imports.Collection{{
		Name: "Shop", Requests: []request.Request{{Name: "New", Method: "GET", URL: "https://new.example.com"}},
	}}}, "Import collection")
	if _, ok := a.folderCurrent["Shop"]; ok {
		t.Errorf("replaced collection kept Current values: %+v", a.folderCurrent)
	}
	if _, ok := a.folderCurrent["Shop/Old"]; ok {
		t.Errorf("replaced collection kept a descendant's Current values: %+v", a.folderCurrent)
	}
	if _, ok := a.folderCredentials["Shop"]; ok {
		t.Errorf("replaced collection kept credential marks: %+v", a.folderCredentials)
	}
	if a.folderCurrent["Elsewhere"]["keep"] != "elsewhere-local" || !a.folderCredentials["Elsewhere"]["token"] {
		t.Errorf("an unrelated collection's Current values changed: %+v / %+v", a.folderCurrent, a.folderCredentials)
	}
}

// A Postman collection import replaces its saved settings. The old
// path-keyed Current value must not keep overriding the new Initial value.
func TestPostmanReimportDropsOldFolderCurrent(t *testing.T) {
	a := libraryApp(t)
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.requests = []savedRequest{{ID: "r1", Name: "List", Collection: "Shop", Method: "GET", URL: "https://old.example.com"}}
	a.folders = []request.Folder{{Path: "Shop", Variables: []request.Variable{{Name: "base", Initial: "old-shared"}}}}
	a.folderCurrent = map[string]map[string]string{"Shop": {"base": "OLD-LOCAL"}}
	a.folderCredentials = map[string]map[string]bool{"Shop": {"token": true}}
	a.importData([]byte(`{"info":{"name":"Shop","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
"variable":[{"key":"base","value":"new-shared"}],
"item":[{"id":"r1","name":"List","request":{"method":"GET","url":"{{base}}/orders"}}]}`), "shop.json")
	if got := a.inheritance("Shop").Values(nil)["base"]; got != "new-shared" {
		t.Fatalf("effective base = %q, want new-shared", got)
	}
	if _, ok := a.folderCurrent["Shop"]; ok {
		t.Errorf("re-import kept the old Current value: %+v", a.folderCurrent)
	}
	if _, ok := a.folderCredentials["Shop"]; ok {
		t.Errorf("re-import kept old credential marks: %+v", a.folderCredentials)
	}
	f, err := loadEnvs(&store.File{Path: a.envsPath})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.FolderCurrent["Shop"]; ok {
		t.Errorf("env.json kept the old Current value: %+v", f.FolderCurrent)
	}
}

// Hoppscotch secret folder variables belong only in env.json. The library
// gets Initial rows only, with no empty row for a local-only secret.
func TestHoppscotchFolderSecretStaysOutOfLibrary(t *testing.T) {
	a := libraryApp(t)
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.importData([]byte(`{"v":12,"name":"Echo","folders":[{"v":12,"name":"Users",
"variables":[{"key":"token","initialValue":"","currentValue":"secret-value","secret":true}],
"requests":[{"v":"17","id":"r1","name":"List","method":"GET","endpoint":"https://echo.example.com/users"}]}]}`), "hoppscotch.json")
	if got := a.folderCurrent["Echo/Users"]["token"]; got != "secret-value" {
		t.Fatalf("local secret = %q, want secret-value; folders %+v", got, a.folders)
	}
	for _, folder := range a.folders {
		for _, v := range folder.Variables {
			if v.Name == "token" || v.Current != "" || v.Local || v.Credential {
				t.Fatalf("library folder holds a local value: %+v", folder.Variables)
			}
		}
	}
	data, err := os.ReadFile(filepath.Join(a.library.root, "Echo", "Users", "folder.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret-value") || strings.Contains(string(data), `"name": "token"`) || strings.Contains(string(data), `"name":"token"`) {
		t.Fatalf("folder.json contains a local secret row: %s", data)
	}
}

func TestImportBrunoDirectory(t *testing.T) {
	a := libraryApp(t)
	a.envsPath = filepath.Join(t.TempDir(), "environments.json")
	result, err := imports.ReadBrunoDir(filepath.Join("..", "imports", "testdata", "bruno"))
	if err != nil {
		t.Fatal(err)
	}
	a.importThirdParty(result, "Import Bruno collection")
	if len(a.requests) != 6 || len(a.envs) != 1 || a.envs[0].Name != "Dev" {
		t.Fatalf("requests %+v, environments %+v", importedRequests(t, a.requests), a.envs)
	}
	var users *request.Folder
	for i := range a.folders {
		if a.folders[i].Path == "Bruno Shop/Users" {
			users = &a.folders[i]
		}
	}
	if users == nil || users.Auth.Type != "Basic" || len(users.Variables) != 1 {
		t.Errorf("folders %+v", a.folders)
	}
	a.importThirdParty(result, "Import Bruno collection")
	if len(a.requests) != 6 {
		t.Errorf("re-import made %d requests", len(a.requests))
	}
}

func TestSaveChosenRowsToCollection(t *testing.T) {
	a := libraryApp(t)
	a.flows = append(a.flows,
		flow{id: 3, method: "CONNECT", scheme: "https", host: "api.example.com:443", url: "https://api.example.com:443", status: 200, kind: "connect"},
		flow{id: 4, method: "GET", scheme: "https", host: "cdn.example.org", path: "/app.js?v=2", url: "https://cdn.example.org/app.js?v=2", status: 200,
			reqHeader: map[string][]string{"Authorization": {"Bearer xyz"}}},
	)
	a.applyFilter()
	for id := range 4 {
		a.chosen.Add(id + 1)
	}
	tt := newTester(t, a.view, 1200, 760)
	if err := tt.RightClick("api.example.com/login"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Save 4 requests to collection…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	if !tt.HasText("Save 4 requests to collection") || !a.bulkSaveUI.perHost || a.bulkSaveUI.name != "Captured api.example.com" {
		t.Fatalf("dialog %+v", a.bulkSaveUI)
	}
	if err := tt.Click("Collection name"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Shop")
	if err := tt.Click("Save requests"); err != nil {
		t.Fatal(err)
	}
	want := []imported{
		{Collection: "Shop/api.example.com", Name: "GET api.example.com/projects", Method: "GET", URL: "https://api.example.com/projects", Headers: "Accept: application/json"},
		{Collection: "Shop/api.example.com", Name: "POST api.example.com/login", Method: "POST", URL: "https://api.example.com/login"},
		{Collection: "Shop/cdn.example.org", Name: "GET cdn.example.org/app.js", Method: "GET", URL: "https://cdn.example.org/app.js?v=2", Auth: request.Auth{Type: "Bearer", Token: "xyz"}},
	}
	if got := importedRequests(t, a.requests); !reflect.DeepEqual(got, want) {
		t.Fatalf("requests\n got %+v\nwant %+v", got, want)
	}
	if a.requests[0].Source == nil {
		t.Error("the capture source was not kept, as Save as request keeps it")
	}
	if a.bulkSaveUI.open || !a.importReport.open || a.importReport.title != "Saved 3 requests to “Shop”; not sent" ||
		!reflect.DeepEqual(a.importReport.lines, []string{"1 row skipped: CONNECT tunnel, no HTTP request to save"}) {
		t.Errorf("report %+v", a.importReport)
	}
	// Saving the same rows again appends to the collection, each name kept
	// unique within its folder.
	a.saveFlowsToCollection(a.selectedFlows()[:1], "Shop", false)
	a.saveFlowsToCollection(a.selectedFlows()[:1], "Shop", true)
	if n := len(a.requests); n != 5 || a.requests[3].Collection != "Shop" || a.requests[3].Name != "GET api.example.com/projects" ||
		a.requests[4].Name != "GET api.example.com/projects (2)" {
		t.Errorf("appended %+v", importedRequests(t, a.requests[3:]))
	}
}

func TestImportCharlesCaptureAppendsFlows(t *testing.T) {
	a := workspaceApp()
	data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", "charles-session.chlsj"))
	if err != nil {
		t.Fatal(err)
	}
	a.importCaptureData(data, "charles-session.chlsj")
	if len(a.flows) != 6 {
		t.Fatalf("%d flows: %+v", len(a.flows), a.flows)
	}
	imported := a.flows[2]
	if imported.id != 3 || imported.url != "https://api.example.com/projects?page=1" || imported.status != 200 ||
		imported.reqHeader.Get("X-Trace") == "" || imported.respHeader.Get("Content-Encoding") != "gzip" {
		t.Errorf("imported flow = %+v", imported)
	}
	if got := imported.reqHeader.Values("X-Trace"); !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Errorf("X-Trace = %q", got)
	}
	if string(imported.reqBody) != `{"name":"Ada"}` || string(imported.resBody) != `{"id":73}` {
		t.Errorf("bodies = %q/%q", imported.reqBody, imported.resBody)
	}
	if imported.timing == nil || imported.timing.TotalNS != 45_000_000 {
		t.Errorf("timing = %+v", imported.timing)
	}
	if a.pickedID != 3 {
		t.Errorf("picked = %d, want the first imported exchange", a.pickedID)
	}
	if a.importReport.open || !strings.Contains(a.message, "4 exchanges") {
		t.Fatalf("report = %+v, message %q", a.importReport, a.message)
	}
	if frames := a.frames[a.flows[4].id]; len(frames) != 3 {
		t.Errorf("Charles WebSocket frames = %+v", frames)
	}
}

func TestImportProxymanCaptureAddsWebSocketFrames(t *testing.T) {
	a := workspaceApp()
	dir := t.TempDir()
	for name, fixture := range map[string]string{
		"request_0_1001": "proxyman-request_0_1001.json",
		"request_1_1002": "proxyman-request_1_1002.json",
		"request_2_1003": "proxyman-request_2_1003.json",
		"request_3_1004": "proxyman-request_3_1004.json",
	} {
		data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", fixture))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	result, err := imports.ReadProxymanDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.addCaptureImport(result, dir)
	if len(a.flows) != 6 {
		t.Fatalf("%d flows", len(a.flows))
	}
	websocket := a.flows[3]
	if websocket.id != 4 || websocket.kind != "ws" || websocket.url != "wss://ws.example.com/socket" {
		t.Fatalf("WebSocket = %+v", websocket)
	}
	frames := a.frames[websocket.id]
	if len(frames) != 4 {
		t.Fatalf("%d frames: %+v", len(frames), frames)
	}
	if frames[0].direction != "out" || frames[0].kind != "text" || frames[0].data != "hello" ||
		frames[2].direction != "in" || frames[2].kind != "binary" || !bytes.Equal([]byte(frames[2].data), []byte{0x00, 0xff, 0xfe, 0x01}) {
		t.Errorf("frames = %+v", frames)
	}
	if a.flows[4].conn.error != "Could not connect to the server" || a.flows[4].conn.errorStage != "HTTP" {
		t.Errorf("failure = %+v", a.flows[4].conn)
	}
	if a.importReport.open || !strings.Contains(a.message, "4 exchanges") {
		t.Errorf("report = %+v, message %q", a.importReport, a.message)
	}
}

func TestImportNativeCharlesExplainsTheConversion(t *testing.T) {
	a := workspaceApp()
	a.importCaptureData([]byte{0xAC, 0xED, 0x00, 0x05, 0x00}, "native.chls")
	if len(a.flows) != 2 {
		t.Fatalf("native session changed the table: %+v", a.flows)
	}
	for _, want := range []string{"Java-serialized", ".chlsj", "HAR"} {
		if !strings.Contains(a.message, want) {
			t.Errorf("message %q does not mention %q", a.message, want)
		}
	}
}

func TestDroppedImportKindRoutesByFormat(t *testing.T) {
	for _, test := range []struct {
		path string
		dir  bool
		want droppedKind
	}{
		{"traffic.har", false, droppedHAR},
		{"traffic.HAR", false, droppedHAR},
		{"traffic.json", false, droppedData},
		{"thunder.json", false, droppedData},
		{"project.xml", false, droppedData},
		{"plan.jmx", false, droppedData},
		{"session.chlsj", false, droppedCapture},
		{"session.chlsx", false, droppedCapture},
		{"session.chlz", false, droppedCapture},
		{"session.chls", false, droppedCapture},
		{"log.proxymanlogv2", false, droppedCapture},
		{"log.proxymanlog", false, droppedCapture},
		{"log.proxymanlog", true, droppedCaptureDir},
		{"notes.txt", false, droppedUnknown},
		{"folder.har", true, droppedUnknown},
	} {
		if got := droppedImportKind(test.path, test.dir); got != test.want {
			t.Errorf("droppedImportKind(%q, %v) = %v, want %v", test.path, test.dir, got, test.want)
		}
	}
}

func TestImportCharlesSettingsAddsRulesSSLAndNoCaching(t *testing.T) {
	a, srv := captureIDApp(t)
	a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
	a.sslPath = filepath.Join(t.TempDir(), "ssl.json")
	a.rules = []capture.Rule{{Name: "Keep", Type: capture.RuleBlock, Match: "keep.example"}}
	a.sslHosts = "keep.example"
	data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", "charles-settings.xml"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := imports.ReadCharlesSettings(data, "charles-settings.xml")
	if err != nil {
		t.Fatal(err)
	}
	a.applyCharlesSettings(result, "charles-settings.xml")

	// The existing rule stays first; the three mapped rules follow in order.
	if len(a.rules) != 4 || a.rules[0].Name != "Keep" || a.rules[1].Type != capture.RuleMapLocal || a.rules[2].Type != capture.RuleMapRemote || a.rules[3].Type != capture.RuleBlock {
		t.Fatalf("rules = %+v", a.rules)
	}
	if !strings.Contains(a.sslHosts, "keep.example") || !strings.Contains(a.sslHosts, "api.example.test") || a.sslAll {
		t.Errorf("SSL hosts = %q, all = %v", a.sslHosts, a.sslAll)
	}
	if !srv.NoCaching() {
		t.Error("No Caching was not turned on")
	}
	if !a.importReport.open || !strings.Contains(strings.Join(a.importReport.lines, "\n"), "Breakpoints: not imported") {
		t.Errorf("report = %+v", a.importReport)
	}
	if !strings.Contains(a.importReport.title, "3 rules") {
		t.Errorf("report title = %q", a.importReport.title)
	}
}

func captureIDApp(t *testing.T) (*app, *capture.Server) {
	t.Helper()
	a := workspaceApp()
	a.flows, a.visible, a.frames = nil, nil, nil
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	a.srv = srv
	return a, srv
}

func nextLiveFlowID(t *testing.T, srv *capture.Server) int {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("live"))
	}))
	t.Cleanup(upstream.Close)
	proxyURL, err := url.Parse("http://" + srv.Addr())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	t.Cleanup(client.CloseIdleConnections)
	response, err := client.Get(upstream.URL + "/live")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	select {
	case live := <-srv.Flows():
		return live.ID
	case <-time.After(5 * time.Second):
		t.Fatal("live capture did not publish a flow")
		return 0
	}
}

func TestCaptureImportReservesIDsAgainstLiveTraffic(t *testing.T) {
	a, srv := captureIDApp(t)
	dir := t.TempDir()
	for name, fixture := range map[string]string{
		"request_0_1001": "proxyman-request_0_1001.json",
		"request_1_1002": "proxyman-request_1_1002.json",
		"request_2_1003": "proxyman-request_2_1003.json",
		"request_3_1004": "proxyman-request_3_1004.json",
	} {
		data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", fixture))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	result, err := imports.ReadProxymanDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.addCaptureImport(result, dir)
	websocket := a.flows[1]
	if websocket.id != 2 || len(a.frames[websocket.id]) != 4 {
		t.Fatalf("imported WebSocket = %+v frames %+v", websocket, a.frames[websocket.id])
	}
	before := len(a.frames[websocket.id])
	liveID := nextLiveFlowID(t, srv)
	if liveID <= 4 {
		t.Fatalf("live flow ID = %d; imported IDs were 1 through 4", liveID)
	}
	a.addFrame(capture.FrameEvent{FlowID: liveID, Frame: capture.Frame{Seq: 1, Direction: "in", Kind: "text", Data: "live"}})
	if got := len(a.frames[websocket.id]); got != before {
		t.Fatalf("live frame leaked into imported flow: %d frames, want %d", got, before)
	}
	if got := len(a.frames[liveID]); got != 1 {
		t.Fatalf("live flow has %d frames, want 1", got)
	}
}

func TestHARImportReservesIDsAgainstLiveTraffic(t *testing.T) {
	a, srv := captureIDApp(t)
	a.addHARFlows([]flow{{method: "GET", scheme: "https", host: "api.example.com", path: "/imported", url: "https://api.example.com/imported", status: 200}})
	if len(a.flows) != 1 || a.flows[0].id != 1 {
		t.Fatalf("imported flows = %+v", a.flows)
	}
	if liveID := nextLiveFlowID(t, srv); liveID <= 1 {
		t.Fatalf("live flow ID = %d; the HAR row used ID 1", liveID)
	}
}

// A .http file becomes one collection, with its @variables as the
// collection's Initial values.
func TestImportHTTPFile(t *testing.T) {
	a := libraryApp(t)
	a.importData([]byte("@baseUrl = https://api.example.com\n\n### List\nGET {{baseUrl}}/items\nAccept: application/json\n\n### Create\nPOST {{baseUrl}}/items\nContent-Type: application/json\n\n{\"name\":\"Demo\"}\n"), "shop.http")
	want := []imported{
		{Collection: "shop", Name: "List", Method: "GET", URL: "{{baseUrl}}/items", Headers: "Accept: application/json"},
		{Collection: "shop", Name: "Create", Method: "POST", URL: "{{baseUrl}}/items", Headers: "Content-Type: application/json", Body: "{\"name\":\"Demo\"}"},
	}
	if got := importedRequests(t, a.requests); !reflect.DeepEqual(got, want) {
		t.Fatalf("requests\n got %+v\nwant %+v", got, want)
	}
	if len(a.folders) != 1 || a.folders[0].Path != "shop" || len(a.folders[0].Variables) != 1 || a.folders[0].Variables[0].Initial != "https://api.example.com" {
		t.Fatalf("folders = %+v", a.folders)
	}
	if a.message != "Imported “shop” · 2 requests" {
		t.Fatalf("message = %q", a.message)
	}
}

// A collection and an open request export as .http files; the collection
// export leaves other collections out and carries its variables.
func TestExportHTTPCollectionAndDocument(t *testing.T) {
	a := libraryApp(t)
	a.requests = []savedRequest{
		{ID: "a", Name: "List", Collection: "Shop", Method: "GET", URL: "{{base}}/items", Headers: "Accept: application/json"},
		{ID: "b", Name: "Other", Collection: "Other", Method: "GET", URL: "https://other.example.com"},
	}
	a.folders = []request.Folder{{Path: "Shop", Variables: []request.Variable{{Name: "base", Initial: "https://api.example.com"}}}}
	a.exportHTTPCollection("Shop")
	if !a.exportUI.open || a.exportUI.file != "Shop.http" {
		t.Fatalf("export = %+v", a.exportUI)
	}
	text := string(a.exportUI.data)
	if !strings.Contains(text, "@base = https://api.example.com") || !strings.Contains(text, "### List") || strings.Contains(text, "Other") {
		t.Fatalf("collection export = %q", text)
	}
	a.exportHTTPDocument(&requestDocument{composeName: "List", composeCollection: "Shop", composeMethod: "GET", composeURL: "{{base}}/items"})
	if a.exportUI.file != "List.http" || !strings.Contains(string(a.exportUI.data), "GET {{base}}/items") {
		t.Fatalf("document export = %+v", a.exportUI)
	}
}

func TestHTTPExportRedaction(t *testing.T) {
	data := []byte("@base = https://api.example.com\n\n### List\nGET {{base}}/items?token=secret\nAuthorization: Bearer secret\nAccept: application/json\n\n{\"secret\":\"body\"}\n")
	out, err := redactHTTPFile(data, safeExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, leaked := range []string{"Bearer secret", "token=secret", "body"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("redacted export still holds %q: %q", leaked, text)
		}
	}
	if !strings.Contains(text, "Accept: application/json") || !strings.Contains(text, "token=REDACTED") || !strings.Contains(text, "@base = [REDACTED]") {
		t.Fatalf("redacted export = %q", text)
	}
	same, err := redactHTTPFile(data, exportOptions{})
	if err != nil || !bytes.Equal(same, data) {
		t.Fatalf("unredacted export changed: %v, %q", err, same)
	}
}

func TestImportThunderSoapUIAndJMeter(t *testing.T) {
	for _, tc := range []struct {
		name, file, data string
	}{
		{"thunder", "thunder.json", `{"client":"Thunder Client","collectionName":"Thunder","requests":[{"_id":"t1","name":"List","url":"https://api.example.com/items","method":"GET"}]}`},
		{"soapui", "shop.xml", `<con:soapui-project xmlns:con="http://eviware.com/soapui/config" name="Soap"><con:restService name="API"><con:basePath>https://api.example.com</con:basePath><con:restResource name="Items" path="/items"><con:restMethod name="GET"><con:request id="s1" name="List" mediaType="application/json"><con:requestContent/></con:request></con:restMethod></con:restResource></con:restService></con:soapui-project>`},
		{"jmeter", "plan.jmx", `<jmeterTestPlan><hashTree><HTTPSamplerProxy testname="List"><stringProp name="HTTPSampler.domain">api.example.com</stringProp><stringProp name="HTTPSampler.path">/items</stringProp><stringProp name="HTTPSampler.method">GET</stringProp></HTTPSamplerProxy></hashTree></jmeterTestPlan>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := libraryApp(t)
			a.importData([]byte(tc.data), tc.file)
			if len(a.requests) != 1 || a.requests[0].Method != "GET" || a.requests[0].URL == "" {
				t.Fatalf("requests = %+v, message %q", importedRequests(t, a.requests), a.message)
			}
		})
	}
}

func TestDownloadImportURL(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"client":"Thunder Client","collectionName":"Remote","requests":[]}`))
	}))
	defer upstream.Close()
	data, name, err := downloadImportURLContext(t.Context(), upstream.Client(), upstream.URL+"/collection.json")
	if err != nil || name != "collection.json" || !strings.Contains(string(data), "Thunder Client") {
		t.Fatalf("data=%q name=%q err=%v", data, name, err)
	}
	if _, _, err := downloadImportURLContext(t.Context(), upstream.Client(), "file:///tmp/x.json"); err == nil || !strings.Contains(err.Error(), "http") {
		t.Fatalf("non-HTTP URL error = %v", err)
	}
	if _, _, err := downloadImportURLContext(t.Context(), upstream.Client(), upstream.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404 error = %v", err)
	}
}
