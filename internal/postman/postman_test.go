package postman_test

import (
	"encoding/hex"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/internal/request"
)

const shopCollection = `{
  "info": {
    "_postman_id": "c0ffee00-0000-4000-8000-000000000001",
    "name": "Shop API",
    "description": "Storefront endpoints.",
    "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"
  },
  "auth": {"type": "bearer", "bearer": [{"key": "token", "value": "{{token}}", "type": "string"}]},
  "event": [
    {"listen": "prerequest", "script": {"type": "text/javascript", "exec": ["pm.variables.set('ts', Date.now());", "console.log('root');"]}},
    {"listen": "test", "script": {"type": "text/javascript", "exec": "pm.test('ok', () => pm.response.to.be.ok);"}}
  ],
  "variable": [
    {"key": "baseUrl", "value": "https://shop.example.com", "type": "string"},
    {"key": "pageSize", "value": 20, "type": "number"},
    {"key": "legacy", "value": "v1", "disabled": true}
  ],
  "item": [
    {
      "name": "Orders/Returns",
      "description": {"content": "Order and return flows.", "type": "text/markdown"},
      "auth": {"type": "noauth"},
      "event": [
        {"listen": "prerequest", "script": {"exec": "console.log('orders');"}},
        {"listen": "test", "disabled": true, "script": {"exec": ["skipped();"]}}
      ],
      "variable": [{"key": "region", "value": "eu"}],
      "item": [
        {
          "id": "req-list-orders",
          "name": "List orders",
          "request": {
            "method": "GET",
            "header": [
              {"key": "Accept", "value": "application/json"},
              {"key": "X-Debug", "value": "1", "disabled": true}
            ],
            "url": {
              "raw": "{{baseUrl}}/orders?status=open",
              "host": ["{{baseUrl}}"],
              "path": ["orders"],
              "query": [{"key": "status", "value": "open"}, {"key": "page", "value": "2", "disabled": true}]
            }
          },
          "response": [
            {
              "id": "ex-open", "name": "Open orders", "status": "OK", "code": 200,
              "originalRequest": {"method": "get", "header": [{"key": "Accept", "value": "application/json"}], "url": {"raw": "{{baseUrl}}/orders?status=open"}},
              "header": [{"key": "Content-Type", "value": "application/json"}],
              "body": "[]"
            },
            {"code": 404, "originalRequest": "{{baseUrl}}/orders?status=gone", "body": "missing"},
            "not an example"
          ]
        },
        {
          "name": "Archive",
          "item": [
            {
              "name": "Get order",
              "request": {
                "method": "get",
                "header": [],
                "url": {
                  "raw": "{{baseUrl}}/orders/:orderId/items/:itemId",
                  "host": ["{{baseUrl}}"],
                  "path": ["orders", ":orderId", "items", ":itemId"],
                  "variable": [{"key": "orderId", "value": "42"}, {"key": "itemId", "value": ""}]
                },
                "auth": {"type": "apikey", "apikey": [
                  {"key": "in", "value": "query", "type": "string"},
                  {"key": "key", "value": "api_key", "type": "string"},
                  {"key": "value", "value": "{{apiKey}}", "type": "string"}
                ]}
              }
            }
          ]
        }
      ]
    },
    {
      "name": "Auth",
      "auth": {"type": "digest", "digest": [{"key": "username", "value": "shop"}]},
      "item": [
        {
          "id": "req-login",
          "name": "Login",
          "event": [{"listen": "test", "script": {"exec": ["const t = pm.response.json().token;", "pm.collectionVariables.set('token', t);"]}}],
          "request": {
            "method": "POST",
            "description": "Logs in.",
            "header": [],
            "body": {"mode": "raw", "raw": "{\"user\":\"{{user}}\"}", "options": {"raw": {"language": "json"}}},
            "url": "{{baseUrl}}/login",
            "auth": {"type": "noauth"}
          }
        },
        {
          "name": "Token",
          "request": {
            "method": "POST",
            "header": [{"key": "content-type", "value": "application/x-www-form-urlencoded"}],
            "body": {"mode": "urlencoded", "urlencoded": [
              {"key": "grant_type", "value": "password", "type": "text"},
              {"key": "scope", "value": "admin", "type": "text", "disabled": true}
            ]},
            "url": {"raw": "{{baseUrl}}/oauth/token"},
            "auth": {"type": "hawk", "hawk": [{"key": "authId", "value": "shop"}]}
          }
        }
      ]
    },
    {
      "name": "Upload avatar",
      "protocolProfileBehavior": {"disableBodyPruning": true},
      "request": {
        "method": "PUT",
        "body": {"mode": "formdata", "formdata": [
          {"key": "name", "value": "me", "type": "text"},
          {"key": "avatar", "type": "file", "src": "/tmp/avatar.png"}
        ]},
        "url": "{{baseUrl}}/me/avatar"
      }
    },
    {
      "name": "Upload firmware",
      "request": {
        "method": "POST",
        "body": {"mode": "file", "file": {"src": "/tmp/firmware.bin"}},
        "url": "{{baseUrl}}/firmware"
      }
    },
    {
      "name": "Search",
      "variable": [{"key": "q", "value": "boots"}],
      "request": {
        "method": "POST",
        "body": {"mode": "graphql", "graphql": {"query": "query($q: String) { search(q: $q) { id } }", "variables": "{\n  \"q\": \"shoes\"\n}"}},
        "url": {"raw": "{{baseUrl}}/graphql"}
      }
    },
    {"name": "Ping", "request": "https://shop.example.com/ping"},
    {
      "name": "Ping",
      "request": {
        "method": "HEAD",
        "header": "X-Trace: on\nAccept: */*",
        "url": {
          "protocol": "https",
          "host": ["shop", "example", "com"],
          "path": ["ping"],
          "query": [{"key": "deep", "value": "1"}, {"key": "verbose", "value": "true", "disabled": true}]
        }
      }
    }
  ]
}`

func TestReadCollection(t *testing.T) {
	got, err := postman.ReadCollection([]byte(shopCollection))
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Shop API" {
		t.Errorf("Name = %q, want Shop API", got.Name)
	}
	inherit := request.Auth{Type: request.AuthInherit}
	orders := "Shop API/Orders∕Returns"
	want := []request.Request{
		{
			ID: "req-list-orders", Name: "List orders", Collection: orders, Method: "GET",
			URL:        "{{baseUrl}}/orders?status=open",
			HeaderList: []request.Field{{Name: "Accept", Value: "application/json"}, {Name: "X-Debug", Value: "1", Disabled: true}},
			Headers:    "Accept: application/json", Auth: inherit,
			Examples: []request.Example{
				{
					ID: "ex-open", Name: "Open orders", Status: 200, Headers: "Content-Type: application/json", Body: "[]",
					Request: request.ExampleRequest{Method: "GET", URL: "{{baseUrl}}/orders?status=open", Headers: "Accept: application/json"},
				},
				{Name: "404 Not Found", Status: 404, Body: "missing", Request: request.ExampleRequest{Method: "GET", URL: "{{baseUrl}}/orders?status=gone"}},
			},
		},
		{
			Name: "Get order", Collection: orders + "/Archive", Method: "GET",
			URL:           "{{baseUrl}}/orders/:orderId/items/:itemId",
			PathVariables: []request.Field{{Name: "orderId", Value: "42"}, {Name: "itemId"}},
			Auth:          request.Auth{Type: "API key", Key: "api_key", Value: "{{apiKey}}", Location: "Query"},
		},
		{
			ID: "req-login", Name: "Login", Collection: "Shop API/Auth", Method: "POST", URL: "{{baseUrl}}/login",
			BodyMode: "Raw", Body: `{"user":"{{user}}"}`, Description: "Logs in.",
			HeaderList: []request.Field{{Name: "Content-Type", Value: "application/json"}},
			Headers:    "Content-Type: application/json",
			Post:       "const t = pm.response.json().token;\npm.collectionVariables.set('token', t);",
		},
		{
			Name: "Token", Collection: "Shop API/Auth", Method: "POST", URL: "{{baseUrl}}/oauth/token",
			HeaderList: []request.Field{{Name: "content-type", Value: "application/x-www-form-urlencoded"}},
			Headers:    "content-type: application/x-www-form-urlencoded",
			BodyMode:   "URL encoded",
			Form:       []request.Field{{Name: "grant_type", Value: "password"}, {Name: "scope", Value: "admin", Disabled: true}},
			Auth:       request.Auth{Type: request.AuthHawk, Hawk: request.HawkAuth{AuthID: "shop", Algorithm: "SHA256"}},
		},
		{
			Name: "Upload avatar", Collection: "Shop API", Method: "PUT", URL: "{{baseUrl}}/me/avatar",
			BodyMode: "Multipart",
			Form:     []request.Field{{Name: "name", Value: "me"}, {Name: "avatar", Value: "/tmp/avatar.png", File: true}},
			Auth:     inherit,
		},
		{
			Name: "Upload firmware", Collection: "Shop API", Method: "POST", URL: "{{baseUrl}}/firmware",
			BodyMode: "Binary", BodyFile: "/tmp/firmware.bin", Auth: inherit,
		},
		{
			Name: "Search", Collection: "Shop API", Method: "POST", URL: "{{baseUrl}}/graphql",
			BodyMode: "GraphQL", GraphQL: request.GraphQLBody{Query: "query($q: String) { search(q: $q) { id } }", Variables: "{\n  \"q\": \"shoes\"\n}"},
			Auth: inherit,
		},
		{Name: "Ping", Collection: "Shop API", Method: "GET", URL: "https://shop.example.com/ping", Auth: inherit},
		{
			Name: "Ping", Collection: "Shop API", Method: "HEAD", URL: "https://shop.example.com/ping?deep=1",
			HeaderList: []request.Field{{Name: "X-Trace", Value: "on"}, {Name: "Accept", Value: "*/*"}},
			Headers:    "X-Trace: on\nAccept: */*", Auth: inherit,
		},
	}
	if len(got.Requests) != len(want) {
		t.Fatalf("got %d requests, want %d: %+v", len(got.Requests), len(want), got.Requests)
	}
	again, err := postman.ReadCollection([]byte(shopCollection))
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for i, r := range got.Requests {
		if want[i].ID == "" {
			// Generated: stable across imports, distinct, and the documented shape.
			if again.Requests[i].ID != r.ID {
				t.Errorf("request %d: ID %q changed to %q on re-import", i, r.ID, again.Requests[i].ID)
			}
			hexID, ok := strings.CutPrefix(r.ID, "postman-")
			if _, err := hex.DecodeString(hexID); !ok || err != nil || len(hexID) != 64 {
				t.Errorf("request %d: generated ID %q is not postman-<sha256 hex>", i, r.ID)
			}
			r.ID = ""
		}
		r.Examples = slices.Clone(r.Examples)
		for j, e := range r.Examples {
			if j < len(want[i].Examples) && want[i].Examples[j].ID == "" {
				if hexID, ok := strings.CutPrefix(e.ID, "postman-"); !ok || len(hexID) != 64 || again.Requests[i].Examples[j].ID != e.ID {
					t.Errorf("request %d example %d: generated ID %q is not stable postman-<sha256 hex>", i, j, e.ID)
				}
				r.Examples[j].ID = ""
			}
		}
		if ids[got.Requests[i].ID] {
			t.Errorf("request %d: duplicate ID %q", i, got.Requests[i].ID)
		}
		ids[got.Requests[i].ID] = true
		if !reflect.DeepEqual(r, want[i]) {
			t.Errorf("request %d:\n got %+v\nwant %+v", i, r, want[i])
		}
	}

	wantFolders := []request.Folder{
		{
			Path: "Shop API", Description: "Storefront endpoints.",
			Auth: request.Auth{Type: "Bearer", Token: "{{token}}"},
			Pre:  "pm.variables.set('ts', Date.now());\nconsole.log('root');",
			Post: "pm.test('ok', () => pm.response.to.be.ok);",
			Variables: []request.Variable{
				{Name: "baseUrl", Initial: "https://shop.example.com"},
				{Name: "pageSize", Initial: "20"},
				{Name: "legacy", Initial: "v1", Disabled: true},
			},
		},
		{
			Path: orders, Description: "Order and return flows.", Auth: request.Auth{Type: "None"},
			Pre: "console.log('orders');", Variables: []request.Variable{{Name: "region", Initial: "eu"}},
		},
		{Path: "Shop API/Auth", Auth: request.Auth{Type: request.AuthDigest, Username: "shop"}},
	}
	if !reflect.DeepEqual(got.Folders, wantFolders) {
		t.Errorf("Folders:\n got %+v\nwant %+v", got.Folders, wantFolders)
	}

	wantWarnings := []string{
		"Dropped 1 request variable",
		"Dropped 1 saved example that is unreadable or over 5 MiB",
		"Dropped 2 disabled query parameters",
		"Dropped protocol profile, certificate or proxy settings on 1 item",
		"Skipped 1 disabled script",
	}
	if !slices.Equal(got.Warnings, wantWarnings) {
		t.Errorf("Warnings:\n got %q\nwant %q", got.Warnings, wantWarnings)
	}
}

func TestReadCollectionV20(t *testing.T) {
	// v2.0 auth parameters are objects, and the collection's auth is set.
	got, err := postman.ReadCollection([]byte(`{
  "info": {"name": "Legacy", "schema": "https://schema.getpostman.com/json/collection/v2.0.0/collection.json"},
  "auth": {"type": "basic", "basic": {"username": "admin", "password": "secret"}},
  "item": [{"id": "1", "name": "Who", "request": {"url": "https://example.com/who", "auth": {"type": "bearer", "bearer": {"token": "abc"}}}}]
}`))
	if err != nil {
		t.Fatal(err)
	}
	wantFolders := []request.Folder{{Path: "Legacy", Auth: request.Auth{Type: "Basic", Username: "admin", Password: "secret"}}}
	if !reflect.DeepEqual(got.Folders, wantFolders) {
		t.Errorf("Folders = %+v, want %+v", got.Folders, wantFolders)
	}
	want := []request.Request{{ID: "1", Name: "Who", Collection: "Legacy", Method: "GET", URL: "https://example.com/who", Auth: request.Auth{Type: "Bearer", Token: "abc"}}}
	if !reflect.DeepEqual(got.Requests, want) {
		t.Errorf("Requests = %+v, want %+v", got.Requests, want)
	}
}

func TestReadCollectionOAuth2(t *testing.T) {
	got, err := postman.ReadCollection([]byte(`{
  "info": {"name": "Identity", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "auth": {"type": "oauth2", "oauth2": [
    {"key": "authUrl", "value": "https://id.example.com/authorize", "type": "string"},
    {"key": "accessTokenUrl", "value": "https://id.example.com/token", "type": "string"},
    {"key": "clientId", "value": "web", "type": "string"},
    {"key": "redirect_uri", "value": "https://oauth.pstmn.io/v1/callback", "type": "string"},
    {"key": "useBrowser", "value": true, "type": "boolean"},
    {"key": "tokenName", "value": "web token", "type": "string"},
    {"key": "addTokenTo", "value": "header", "type": "string"}
  ]},
  "item": [
    {
      "name": "Partners",
      "auth": {"type": "oauth2", "oauth2": [
        {"key": "grant_type", "value": "client_credentials", "type": "string"},
        {"key": "accessTokenUrl", "value": "https://id.example.com/token", "type": "string"},
        {"key": "clientId", "value": "partner", "type": "string"},
        {"key": "clientSecret", "value": "{{partnerSecret}}", "type": "string"},
        {"key": "scope", "value": "orders:read", "type": "string"},
        {"key": "client_authentication", "value": "body", "type": "string"},
        {"key": "redirect_uri", "value": "https://oauth.pstmn.io/v1/callback", "type": "string"},
        {"key": "addTokenTo", "value": "queryParams", "type": "string"},
        {"key": "tokenRequestParams", "value": [{"key": "audience", "value": "orders"}], "type": "any"}
      ]},
      "item": [{"id": "partner", "name": "Partner orders", "request": {"url": "https://api.example.com/partner"}}]
    },
    {
      "name": "Legacy",
      "auth": {"type": "oauth2", "oauth2": [{"key": "grant_type", "value": "implicit"}, {"key": "authUrl", "value": "https://id.example.com/authorize"}]},
      "item": [{"id": "legacy", "name": "Legacy me", "request": {"url": "https://api.example.com/me"}}]
    },
    {
      "id": "pkce", "name": "Me (PKCE)",
      "request": {"url": "https://api.example.com/me", "auth": {"type": "oauth2", "oauth2": [
        {"key": "grant_type", "value": "authorization_code_with_pkce", "type": "string"},
        {"key": "authUrl", "value": "https://id.example.com/authorize", "type": "string"},
        {"key": "accessTokenUrl", "value": "https://id.example.com/token", "type": "string"},
        {"key": "clientId", "value": "cli", "type": "string"},
        {"key": "clientSecret", "value": "", "type": "string"},
        {"key": "scope", "value": "openid profile", "type": "string"},
        {"key": "redirect_uri", "value": "http://localhost:8080/callback", "type": "string"},
        {"key": "client_authentication", "value": "header", "type": "string"},
        {"key": "headerPrefix", "value": "Token", "type": "string"},
        {"key": "challengeAlgorithm", "value": "S256", "type": "string"},
        {"key": "code_verifier", "value": "abc", "type": "string"},
        {"key": "state", "value": "xyz", "type": "string"},
        {"key": "accessToken", "value": "eyJ.leaked.token", "type": "string"}
      ]}}
    },
    {
      "id": "code-https", "name": "Me (code)",
      "request": {"url": "https://api.example.com/me", "auth": {"type": "oauth2", "oauth2": [
        {"key": "grant_type", "value": "authorization_code"},
        {"key": "accessTokenUrl", "value": "https://id.example.com/token"},
        {"key": "clientId", "value": "cli"},
        {"key": "redirect_uri", "value": "https://127.0.0.1/callback"}
      ]}}
    },
    {
      "id": "password", "name": "Me (password, v2.0 object form)",
      "request": {"url": "https://api.example.com/me", "auth": {"type": "oauth2", "oauth2": {
        "grant_type": "password_credentials", "accessTokenUrl": "https://id.example.com/token", "clientId": "cli",
        "username": "{{user}}", "password": "{{password}}", "redirect_uri": "http://[::1]:9000/cb"
      }}}
    },
    {
      "id": "implicit", "name": "Me (implicit)",
      "request": {"url": "https://api.example.com/me", "auth": {"type": "oauth2", "oauth2": [{"key": "grant_type", "value": "implicit"}]}}
    }
  ]
}`))
	if err != nil {
		t.Fatal(err)
	}
	oauth2 := func(o request.OAuth2) request.Auth { return request.Auth{Type: request.AuthOAuth2, OAuth2: o} }
	wantFolders := []request.Folder{
		{Path: "Identity", Auth: oauth2(request.OAuth2{
			Grant: request.GrantAuthorizationCode, AuthURL: "https://id.example.com/authorize",
			TokenURL: "https://id.example.com/token", ClientID: "web",
		})},
		{Path: "Identity/Partners", Auth: oauth2(request.OAuth2{
			Grant: request.GrantClientCredentials, TokenURL: "https://id.example.com/token", ClientID: "partner",
			ClientSecret: "{{partnerSecret}}", Scope: "orders:read", ClientAuth: "Body",
		})},
		{Path: "Identity/Legacy", Auth: oauth2(request.OAuth2{Grant: request.GrantImplicit, AuthURL: "https://id.example.com/authorize"})},
	}
	if !reflect.DeepEqual(got.Folders, wantFolders) {
		t.Errorf("Folders:\n got %+v\nwant %+v", got.Folders, wantFolders)
	}
	wantAuth := map[string]request.Auth{
		"partner": {Type: request.AuthInherit},
		"legacy":  {Type: request.AuthInherit},
		"pkce": oauth2(request.OAuth2{
			Grant: request.GrantAuthorizationCodePKCE, AuthURL: "https://id.example.com/authorize",
			TokenURL: "https://id.example.com/token", ClientID: "cli", Scope: "openid profile",
			RedirectURL: "http://localhost:8080/callback", HeaderPrefix: "Token",
		}),
		"code-https": oauth2(request.OAuth2{Grant: request.GrantAuthorizationCode, TokenURL: "https://id.example.com/token", ClientID: "cli"}),
		"password": oauth2(request.OAuth2{
			Grant: request.GrantPassword, TokenURL: "https://id.example.com/token", ClientID: "cli",
			Username: "{{user}}", Password: "{{password}}", RedirectURL: "http://[::1]:9000/cb",
		}),
		"implicit": oauth2(request.OAuth2{Grant: request.GrantImplicit}),
	}
	if len(got.Requests) != len(wantAuth) {
		t.Fatalf("got %d requests, want %d", len(got.Requests), len(wantAuth))
	}
	for _, r := range got.Requests {
		if want, ok := wantAuth[r.ID]; !ok || !reflect.DeepEqual(r.Auth, want) {
			t.Errorf("request %s: Auth = %+v, want %+v", r.ID, r.Auth, want)
		}
	}
	// The collection's and the code request's callbacks are not loopback
	// addresses; the client credentials folder never opens a browser.
	wantWarnings := []string{
		"1 OAuth 2.0 configuration adds the token to the query; vscroxy sends it in the Authorization header",
		"2 OAuth 2.0 callback URLs are not loopback addresses; vscroxy signs in through http://127.0.0.1 instead",
	}
	if !slices.Equal(got.Warnings, wantWarnings) {
		t.Errorf("Warnings:\n got %q\nwant %q", got.Warnings, wantWarnings)
	}

	collection, err := postman.ReadCollection([]byte(`{"info": {"name": "Old", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "auth": {"type": "oauth2", "oauth2": [{"key": "grant_type", "value": "implicit"}]}, "item": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(collection.Warnings) != 0 {
		t.Errorf("collection Warnings = %q, want none", collection.Warnings)
	}
}

func TestReadCollectionDigestAWSJWT(t *testing.T) {
	got, err := postman.ReadCollection([]byte(`{
  "info": {"name": "Signed", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "auth": {"type": "jwt", "jwt": {"algorithm": "HS512", "secret": "c2VjcmV0", "isSecretBase64Encoded": true, "payload": "{\"sub\": \"{{user}}\"}"}},
  "item": [
    {
      "name": "Legacy",
      "auth": {"type": "digest", "digest": [
        {"key": "username", "value": "{{user}}", "type": "string"},
        {"key": "password", "value": "{{vault:pw}}", "type": "string"},
        {"key": "realm", "value": "shop", "type": "string"},
        {"key": "nonce", "value": "abc", "type": "string"},
        {"key": "algorithm", "value": "SHA-256", "type": "string"},
        {"key": "qop", "value": "auth", "type": "string"},
        {"key": "nc", "value": "00000002", "type": "string"},
        {"key": "cnonce", "value": "xyz", "type": "string"},
        {"key": "opaque", "value": "op", "type": "string"},
        {"key": "disableRetryRequest", "value": true, "type": "boolean"}
      ]},
      "item": [{"id": "digest", "name": "Who", "request": {"url": "https://example.com/who"}}]
    },
    {
      "id": "aws", "name": "List", "request": {"url": "https://iam.amazonaws.com/?Action=ListUsers", "auth": {"type": "awsv4", "awsv4": [
        {"key": "accessKey", "value": "{{awsKey}}", "type": "string"},
        {"key": "secretKey", "value": "{{vault:aws}}", "type": "string"},
        {"key": "region", "value": "eu-west-1", "type": "string"},
        {"key": "service", "value": "iam", "type": "string"},
        {"key": "sessionToken", "value": "tok", "type": "string"},
        {"key": "addAuthDataToQuery", "value": true, "type": "boolean"}
      ]}}
    },
    {
      "id": "jwt", "name": "Token", "request": {"url": "https://example.com/me", "auth": {"type": "jwt", "jwt": [
        {"key": "algorithm", "value": "RS256", "type": "string"},
        {"key": "isSecretBase64Encoded", "value": false, "type": "boolean"},
        {"key": "privateKey", "value": "{{key}}", "type": "string"},
        {"key": "payload", "value": "{\"iss\": \"me\"}", "type": "string"},
        {"key": "addTokenTo", "value": "queryParam", "type": "string"},
        {"key": "headerPrefix", "value": "JWT", "type": "string"},
        {"key": "queryParamKey", "value": "jwt", "type": "string"},
        {"key": "header", "value": "{\"kid\": \"1\"}", "type": "string"}
      ]}}
    },
    {"id": "eddsa", "name": "Ed", "request": {"url": "https://example.com/ed", "auth": {"type": "jwt", "jwt": [{"key": "algorithm", "value": "EdDSA"}]}}}
  ]
}`))
	if err != nil {
		t.Fatal(err)
	}
	wantFolders := []request.Folder{
		{Path: "Signed", Auth: request.Auth{Type: request.AuthJWT, JWT: request.JWTAuth{Algorithm: "HS512", Secret: "c2VjcmV0", SecretBase64: true, Payload: `{"sub": "{{user}}"}`}}},
		{Path: "Signed/Legacy", Auth: request.Auth{Type: request.AuthDigest, Username: "{{user}}", Password: "{{vault:pw}}"}},
	}
	if !reflect.DeepEqual(got.Folders, wantFolders) {
		t.Errorf("Folders:\n got %+v\nwant %+v", got.Folders, wantFolders)
	}
	wantAuth := map[string]request.Auth{
		"digest": {Type: request.AuthInherit},
		"aws":    {Type: request.AuthAWS, AWS: request.AWSAuth{AccessKey: "{{awsKey}}", SecretKey: "{{vault:aws}}", Region: "eu-west-1", Service: "iam", SessionToken: "tok"}},
		"jwt": {Type: request.AuthJWT, JWT: request.JWTAuth{Algorithm: "RS256", PrivateKey: "{{key}}", Payload: `{"iss": "me"}`,
			Header: `{"kid": "1"}`, Prefix: "JWT", AddTo: "Query", QueryParam: "jwt"}},
		"eddsa": {},
	}
	if len(got.Requests) != len(wantAuth) {
		t.Fatalf("got %d requests, want %d", len(got.Requests), len(wantAuth))
	}
	for _, r := range got.Requests {
		if want, ok := wantAuth[r.ID]; !ok || !reflect.DeepEqual(r.Auth, want) {
			t.Errorf("request %s auth:\n got %+v\nwant %+v", r.ID, r.Auth, want)
		}
	}
	wantWarnings := []string{
		"1 AWS Signature configuration adds the signature to the query; vscroxy sends it in headers",
		"1 Digest auth configuration does not retry after the server's challenge; vscroxy always answers the challenge",
		"1 request uses a JWT signed with EdDSA; imported as no auth",
	}
	if !slices.Equal(got.Warnings, wantWarnings) {
		t.Errorf("Warnings:\n got %q\nwant %q", got.Warnings, wantWarnings)
	}
}

func TestDigestAWSJWTRoundTrip(t *testing.T) {
	folders := []request.Folder{
		{Path: "Signed", Auth: request.Auth{Type: request.AuthDigest, Username: "{{user}}", Password: "{{vault:pw}}"}},
	}
	jwt := request.JWTAuth{Algorithm: "ES384", Secret: "c2VjcmV0", SecretBase64: true, PrivateKey: "{{vault:jwt-key}}",
		Payload: "{\n  \"sub\": \"{{user}}\"\n}", Header: `{"kid":"k1"}`, Prefix: "JWT", AddTo: "Query", QueryParam: "jwt"}
	requests := []request.Request{
		{ID: "aws", Name: "AWS", Collection: "Signed", Method: "GET", URL: "https://s3.amazonaws.com/b", Auth: request.Auth{Type: request.AuthAWS, AWS: request.AWSAuth{
			AccessKey: "{{key}}", SecretKey: "{{vault:aws}}", Region: "eu-west-1", Service: "s3", SessionToken: "tok"}}},
		{ID: "jwt", Name: "JWT", Collection: "Signed", Method: "GET", URL: "https://example.com/", Auth: request.Auth{Type: request.AuthJWT, JWT: jwt}},
		// Empty JWT fields are written as the values they mean.
		{ID: "jwt-defaults", Name: "JWT defaults", Collection: "Signed", Method: "GET", URL: "https://example.com/", Auth: request.Auth{Type: request.AuthJWT}},
	}
	data, warnings, err := postman.WriteCollection("Signed", requests, folders)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	compact := strings.Join(strings.Fields(string(data)), "")
	for _, s := range []string{`"type":"digest"`, `"type":"awsv4"`, `"key":"isSecretBase64Encoded","value":true,"type":"boolean"`, `"key":"addTokenTo","value":"queryParam"`} {
		if !strings.Contains(compact, s) {
			t.Errorf("export lacks %q:\n%s", s, data)
		}
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 0 {
		t.Errorf("re-import warnings = %q", got.Warnings)
	}
	if !reflect.DeepEqual(got.Folders, folders) {
		t.Errorf("Folders:\n got %+v\nwant %+v", got.Folders, folders)
	}
	requests[2].Auth.JWT = request.JWTAuth{Algorithm: "HS256", Payload: "{}", Header: "{}", Prefix: "Bearer", QueryParam: "token"}
	if !reflect.DeepEqual(got.Requests, requests) {
		t.Errorf("Requests:\n got %+v\nwant %+v", got.Requests, requests)
	}
}

func TestOAuth1HawkEdgeGridRoundTrip(t *testing.T) {
	requests := []request.Request{
		{ID: "oauth1", Name: "OAuth 1.0", Collection: "Signed", Method: "POST", URL: "https://api.example.com/upload",
			Auth: request.Auth{Type: request.AuthOAuth1, OAuth1: request.OAuth1Auth{
				ConsumerKey: "{{ck}}", ConsumerSecret: "{{vault:cs}}", Token: "token", TokenSecret: "{{vault:ts}}",
				PrivateKey: "{{vault:key}}", SignatureMethod: "HMAC-SHA256", Timestamp: "137131201", Nonce: "7d8f3e4a",
				Version: "1.0", Realm: "Example", AddTo: "Header", IncludeBodyHash: true, AddEmptyParamsToSign: true,
				Callback: "https://client.example.com/cb", Verifier: "verifier",
			}}},
		{ID: "oauth1-auto", Name: "OAuth 1.0 auto", Collection: "Signed", Method: "POST", URL: "https://api.example.com/form",
			Auth: request.Auth{Type: request.AuthOAuth1, OAuth1: request.OAuth1Auth{
				ConsumerKey: "ck", ConsumerSecret: "cs", SignatureMethod: "HMAC-SHA1", Version: "1.0", AddTo: "Auto",
			}}},
		{ID: "hawk", Name: "Hawk", Collection: "Signed", Method: "GET", URL: "https://api.example.com/me",
			Auth: request.Auth{Type: request.AuthHawk, Hawk: request.HawkAuth{
				AuthID: "dh37fgj492je", AuthKey: "{{vault:hawk}}", Algorithm: "SHA256", User: "ann",
				Timestamp: "1353832234", Nonce: "j4h3g2", ExtraData: "some-app-ext-data",
				App: "24s23423f34dx", Delegation: "234sz34tww3sd", IncludePayloadHash: true,
			}}},
		{ID: "edgegrid", Name: "EdgeGrid", Collection: "Signed", Method: "GET", URL: "https://api.example.com/check",
			Auth: request.Auth{Type: request.AuthEdgeGrid, EdgeGrid: request.EdgeGridAuth{
				AccessToken: "{{access}}", ClientToken: "{{client}}", ClientSecret: "{{vault:secret}}",
				BaseURL: "https://control.akamai.com", Nonce: "nonce", Timestamp: "20160804T07:00:00+0000",
				HeadersToSign: "X-Test1,X-Test2",
			}}},
	}
	data, warnings, err := postman.WriteCollection("Signed", requests, nil)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	compact := strings.Join(strings.Fields(string(data)), "")
	for _, s := range []string{
		`"type":"oauth1"`, `"type":"hawk"`, `"type":"edgegrid"`,
		`"key":"includeBodyHash","value":true,"type":"boolean"`,
		`"key":"includePayloadHash","value":true,"type":"boolean"`,
		`"key":"addParamsToHeader","value":true,"type":"boolean"`,
		`"key":"headersToSign","value":"X-Test1,X-Test2","type":"string"`,
	} {
		if !strings.Contains(compact, s) {
			t.Errorf("export lacks %q:\n%s", s, data)
		}
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 0 {
		t.Errorf("re-import warnings = %q", got.Warnings)
	}
	if !reflect.DeepEqual(got.Requests, requests) {
		t.Errorf("Requests:\n got %+v\nwant %+v", got.Requests, requests)
	}
}

func TestNTLMReadAndWrite(t *testing.T) {
	data := []byte(`{
  "info": {"name": "Windows", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "item": [{"name": "NTLM", "request": {"url": "https://example.com/", "auth": {"type": "ntlm", "ntlm": [
    {"key": "username", "value": "ann"}, {"key": "password", "value": "{{vault:pw}}"},
    {"key": "domain", "value": "EXAMPLE"}, {"key": "workstation", "value": "PC"},
    {"key": "disableRetryRequest", "value": true, "type": "boolean"}
  ]}}}]
}`)
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	want := request.Auth{Type: request.AuthNTLM, NTLM: request.NTLMAuth{
		Username: "ann", Password: "{{vault:pw}}", Domain: "EXAMPLE", Workstation: "PC", DisableRetry: true,
	}}
	if len(got.Requests) != 1 || !reflect.DeepEqual(got.Requests[0].Auth, want) {
		t.Fatalf("NTLM request = %+v", got.Requests)
	}
	if len(got.Warnings) != 0 {
		t.Errorf("warnings = %q", got.Warnings)
	}

	requests := []request.Request{{ID: "ntlm", Name: "NTLM", Collection: "Windows", Method: "GET", URL: "https://example.com/", Auth: want}}
	exported, warnings, err := postman.WriteCollection("Windows", requests, nil)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	compact := strings.Join(strings.Fields(string(exported)), "")
	for _, text := range []string{`"type":"ntlm"`, `"key":"disableRetryRequest","value":true,"type":"boolean"`, `"key":"domain","value":"EXAMPLE"`} {
		if !strings.Contains(compact, text) {
			t.Errorf("export lacks %q:\n%s", text, exported)
		}
	}
	again, err := postman.ReadCollection(exported)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Warnings) != 0 || !reflect.DeepEqual(again.Requests, requests) {
		t.Errorf("re-import = %+v, warnings %q", again.Requests, again.Warnings)
	}
}

func TestReadCollectionRejects(t *testing.T) {
	for _, tt := range []struct{ name, data, want string }{
		{"v1", `{"id": "x", "name": "Old", "order": [], "requests": [{"id": "r", "url": "https://example.com"}]}`, "v1 is not supported"},
		{"environment", `{"name": "Staging", "values": []}`, "not a Postman collection"},
		{"unknown schema", `{"info": {"name": "X", "schema": "https://schema.getpostman.com/json/collection/v3.0.0/collection.json"}, "item": []}`, "unsupported Postman collection schema"},
		{"not JSON", `name: x`, "not a Postman collection"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := postman.ReadCollection([]byte(tt.data))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestCollectionRoundTrip(t *testing.T) {
	folders := []request.Folder{
		{
			Path: "Shop", Description: "Root notes.", Auth: request.Auth{Type: "Basic", Username: "u", Password: "p"},
			Pre: "first();\nsecond();", Variables: []request.Variable{{Name: "host", Initial: "example.com"}, {Name: "off", Initial: "1", Disabled: true}},
		},
		{Path: "Shop/Orders∕Returns", Auth: request.Auth{Type: "None"}, Post: "after();"},
		{Path: "Shop/Orders∕Returns/Deep", Description: "Deep.", Auth: request.Auth{Type: "API key", Key: "X-Key", Value: "{{key}}", Location: "Header"}},
		{Path: "Shop/Partners", Auth: request.Auth{Type: request.AuthOAuth2, OAuth2: request.OAuth2{
			Grant: request.GrantClientCredentials, TokenURL: "https://id.example.com/token", ClientID: "svc",
			ClientSecret: "{{vault:partner-secret}}", Scope: "read write", ClientAuth: "Body",
		}}},
		{Path: "Shopping", Description: "Another collection."},
	}
	requests := []request.Request{
		{
			ID: "r1", Name: "List", Collection: "Shop/Orders∕Returns", Method: "GET",
			URL:        "https://{{host}}:8443/orders/{{id}}?a=1&b#frag",
			HeaderList: []request.Field{{Name: "Accept", Value: "*/*"}, {Name: "X-Off", Value: "1", Disabled: true}},
			Headers:    "Accept: */*", Auth: request.Auth{Type: request.AuthInherit},
		},
		{
			ID: "r2", Name: "Create", Collection: "Shop", Method: "POST", URL: "{{base}}/orders",
			BodyMode: "Raw", Body: `{"a": 1}`,
			HeaderList: []request.Field{{Name: "Content-Type", Value: "application/json"}},
			Headers:    "Content-Type: application/json", Pre: "pre();", Post: "post();\ncheck();",
			Examples: []request.Example{{
				ID: "e1", Name: "Created", Status: 201, Headers: "Content-Type: application/json\nLocation: /orders/7", Body: `{"id":7}`,
				Request: request.ExampleRequest{Method: "POST", URL: "{{base}}/orders", Headers: "Content-Type: application/json", Body: `{"a": 1}`},
			}},
		},
		{
			ID: "r3", Name: "Form", Collection: "Shop/Orders∕Returns/Deep", Method: "POST", URL: "{{base}}/form",
			BodyMode: "URL encoded", Form: []request.Field{{Name: "a", Value: "1"}, {Name: "b", Value: "2", Disabled: true}},
			Auth: request.Auth{Type: "Bearer", Token: "t"},
		},
		{
			ID: "r4", Name: "Upload", Collection: "Shop/Empty/Inner", Method: "PUT", URL: "{{base}}/upload",
			BodyMode: "Multipart", Form: []request.Field{
				{Name: "f", Value: "/tmp/x.png", File: true, ContentType: "image/png"},
				{Name: "t", Value: "v", ContentType: "text/plain", Disabled: true},
			},
			Auth: request.Auth{Type: "Basic", Username: "a", Password: "b"},
		},
		{
			ID: "r5", Name: "Text", Collection: "Shop", Method: "POST", URL: "http://localhost/echo",
			BodyMode: "Raw", Body: "plain text",
			HeaderList: []request.Field{{Name: "Content-Type", Value: "text/plain"}},
			Headers:    "Content-Type: text/plain",
			Auth:       request.Auth{Type: "API key", Key: "k", Value: "v", Location: "Query"},
		},
		{
			ID: "r6", Name: "Checked", Collection: "Shop", Method: "DELETE", URL: "{{base}}/x", Headers: "A: 1\nB: 2",
			Checks: request.Checks{Status: "204"},
		},
		{ID: "r7", Name: "Partner orders", Collection: "Shop/Partners", Method: "GET", URL: "{{base}}/partner", Auth: request.Auth{Type: request.AuthInherit}},
		{
			ID: "r8", Name: "PKCE default", Collection: "Shop", Method: "GET", URL: "{{base}}/me",
			Auth: request.Auth{Type: request.AuthOAuth2, Token: "transient-access-token", OAuth2: request.OAuth2{
				AuthURL: "https://id.example.com/authorize", TokenURL: "https://id.example.com/token", ClientID: "app",
				Scope: "openid", RedirectURL: "http://127.0.0.1:8765/callback", HeaderPrefix: "Token",
			}},
		},
		{
			ID: "r9", Name: "Code", Collection: "Shop", Method: "GET", URL: "{{base}}/me",
			Auth: request.Auth{Type: request.AuthOAuth2, OAuth2: request.OAuth2{
				Grant: request.GrantAuthorizationCode, AuthURL: "https://id.example.com/authorize", TokenURL: "https://id.example.com/token",
				ClientID: "app", ClientSecret: "s3cret",
			}},
		},
		{
			ID: "r10", Name: "Password", Collection: "Shop", Method: "GET", URL: "{{base}}/me",
			Auth: request.Auth{Type: request.AuthOAuth2, OAuth2: request.OAuth2{
				Grant: request.GrantPassword, TokenURL: "https://id.example.com/token", ClientID: "app",
				Username: "{{user}}", Password: "{{password}}", ClientAuth: "Body",
			}},
		},
		{
			ID: "r11", Name: "Binary", Collection: "Shop", Method: "PUT", URL: "{{base}}/firmware",
			BodyMode: "Binary", BodyFile: "{{files}}/../firmware.bin",
		},
		{ID: "other", Name: "Elsewhere", Collection: "Shopping", Method: "GET", URL: "https://example.com"},
	}
	data, warnings, err := postman.WriteCollection("Shop", requests, folders)
	if err == nil && (!strings.Contains(string(data), `"contentType"`) || !strings.Contains(string(data), "image/png") || !strings.Contains(string(data), "text/plain")) {
		t.Fatalf("a multipart part's content type was not written: %s", data)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %q, want none: valid checks export as pm.test", warnings)
	}
	for _, s := range []string{"{\n  \"info\": {", `"name": "Orders/Returns"`, `"schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"`} {
		if !strings.Contains(string(data), s) {
			t.Errorf("export lacks %q:\n%s", s, data)
		}
	}
	if strings.Contains(string(data), "transient-access-token") {
		t.Errorf("export contains the OAuth 2.0 access token:\n%s", data)
	}
	if postman.Detect(data) != postman.KindCollection {
		t.Errorf("Detect(export) = %q", postman.Detect(data))
	}

	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Shop" {
		t.Errorf("Name = %q", got.Name)
	}
	if len(got.Warnings) != 0 {
		t.Errorf("re-import warnings = %q", got.Warnings)
	}
	// Folders come first at each level, sorted by name; requests keep their order.
	var order []string
	for _, r := range got.Requests {
		order = append(order, r.ID)
	}
	if want := []string{"r4", "r3", "r1", "r7", "r2", "r5", "r6", "r8", "r9", "r10", "r11"}; !slices.Equal(order, want) {
		t.Errorf("request order = %q, want %q", order, want)
	}
	want := map[string]request.Request{}
	for _, r := range requests[:11] {
		want[r.ID] = r
	}
	// The access token is never exported, and the default grant comes back named.
	r8 := want["r8"]
	r8.Auth.Token, r8.Auth.OAuth2.Grant = "", request.GrantAuthorizationCodePKCE
	want["r8"] = r8
	r6 := want["r6"]
	// Checks come back as the test script they were exported as.
	checks, err := r6.Checks.Script()
	if err != nil {
		t.Fatal(err)
	}
	r6.HeaderList, r6.Checks, r6.Post = []request.Field{{Name: "A", Value: "1"}, {Name: "B", Value: "2"}}, request.Checks{}, checks
	want["r6"] = r6
	for _, r := range got.Requests {
		if !reflect.DeepEqual(r, want[r.ID]) {
			t.Errorf("request %s:\n got %+v\nwant %+v", r.ID, r, want[r.ID])
		}
	}
	if !reflect.DeepEqual(got.Folders, folders[:4]) {
		t.Errorf("Folders:\n got %+v\nwant %+v", got.Folders, folders[:4])
	}
}

func TestGraphQLBodyConversion(t *testing.T) {
	const query = " \nquery {{operation}}($id: ID!) {\n  node(id: $id) { id }\n}\n "
	for _, tt := range []struct{ name, fields, want string }{
		{"string", `"variables":" \n{\n  \"id\": \"{{id}}\"\n}\t "`, " \n{\n  \"id\": \"{{id}}\"\n}\t "},
		{"template expression", `"variables":"{\"id\": {{id}}}"`, `{"id": {{id}}}`},
		{"whole template", `"variables":" {{variables}} "`, " {{variables}} "},
		{"invalid JSON string", `"variables":" {not JSON "`, " {not JSON "},
		{"object", "\"variables\":{\n  \"id\" : \"{{id}}\", \"nested\": { \"n\": 1e2 }\n}", "{\n  \"id\" : \"{{id}}\", \"nested\": { \"n\": 1e2 }\n}"},
		{"array", `"variables":[ 1, "{{id}}" ]`, `[ 1, "{{id}}" ]`},
		{"number", `"variables":1e2`, "1e2"},
		{"true", `"variables":true`, "true"},
		{"false", `"variables":false`, "false"},
		{"null string", `"variables":"null"`, "null"},
		{"empty string", `"variables":""`, ""},
		{"whitespace string", `"variables":" \n\t "`, " \n\t "},
		{"null", `"variables":null`, ""},
		{"absent", ``, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			encodedQuery, err := json.Marshal(query)
			if err != nil {
				t.Fatal(err)
			}
			fields := `"query":` + string(encodedQuery)
			if tt.fields != "" {
				fields += "," + tt.fields
			}
			input := `{"info":{"name":"GraphQL"},"item":[{"id":"gql","name":"Query","request":{"method":"POST","url":"{{base}}/graphql","body":{"mode":"graphql","raw":"inactive raw","file":{"src":"inactive.bin"},"formdata":[{"key":"inactive","value":"form"}],"graphql":{` + fields + `}}}}]}`
			got, err := postman.ReadCollection([]byte(input))
			if err != nil || len(got.Requests) != 1 || len(got.Warnings) != 0 {
				t.Fatalf("import = %+v, %v", got, err)
			}
			want := request.Request{
				ID: "gql", Name: "Query", Collection: "GraphQL", Method: "POST", URL: "{{base}}/graphql",
				BodyMode: "GraphQL", GraphQL: request.GraphQLBody{Query: query, Variables: tt.want},
				Auth: request.Auth{Type: request.AuthInherit},
			}
			if !reflect.DeepEqual(got.Requests[0], want) {
				t.Fatalf("import:\n got %+v\nwant %+v", got.Requests[0], want)
			}
			// Export only the active editor, without reading files, validating
			// variables or turning templates into a raw JSON envelope.
			got.Requests[0].Body = "inactive raw"
			got.Requests[0].BodyFile = "/nonexistent/inactive.bin"
			got.Requests[0].Form = []request.Field{{Name: "inactive", Value: "form"}}
			data, warnings, err := postman.WriteCollection(got.Name, got.Requests, nil)
			if err != nil || len(warnings) != 0 {
				t.Fatalf("export: %v, warnings %q", err, warnings)
			}
			var out struct {
				Item []struct {
					Request struct {
						Body map[string]any `json:"body"`
					} `json:"request"`
				} `json:"item"`
			}
			if err := json.Unmarshal(data, &out); err != nil {
				t.Fatal(err)
			}
			wantBody := map[string]any{"mode": "graphql", "graphql": map[string]any{"query": query, "variables": tt.want}}
			if len(out.Item) != 1 || !reflect.DeepEqual(out.Item[0].Request.Body, wantBody) {
				t.Fatalf("export must contain only mode and graphql strings:\n%s", data)
			}
			again, err := postman.ReadCollection(data)
			if err != nil || len(again.Requests) != 1 || len(again.Warnings) != 0 {
				t.Fatalf("re-import = %+v, %v", again, err)
			}
			if !reflect.DeepEqual(again.Requests[0], want) {
				t.Errorf("round trip:\n got %+v\nwant %+v", again.Requests[0], want)
			}
		})
	}
}

func TestGraphQLOperationNameConversion(t *testing.T) {
	input := `{"info":{"name":"GraphQL"},"item":[{"id":"gql","name":"Query","request":{"method":"POST","url":"{{base}}/graphql","body":{"mode":"graphql","graphql":{"query":"query Read { a } mutation Write { b }","variables":"{}","operationName":"Write"}}}}]}`
	got, err := postman.ReadCollection([]byte(input))
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("import = %+v, %v", got, err)
	}
	if got.Requests[0].GraphQL.OperationName != "Write" {
		t.Fatalf("imported operationName = %q", got.Requests[0].GraphQL.OperationName)
	}
	data, warnings, err := postman.WriteCollection(got.Name, got.Requests, nil)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("export: %v, %q", err, warnings)
	}
	if !strings.Contains(string(data), `"operationName": "Write"`) {
		t.Fatalf("export lost operationName:\n%s", data)
	}
	again, err := postman.ReadCollection(data)
	if err != nil || len(again.Requests) != 1 || again.Requests[0].GraphQL.OperationName != "Write" {
		t.Fatalf("round trip = %+v, %v", again, err)
	}
}

func TestGraphQLBodyBlankAndInactive(t *testing.T) {
	for _, tt := range []struct{ name, body, mode string }{
		{"missing fields", `{"mode":"graphql","graphql":{}}`, "GraphQL"},
		{"null graphql", `{"mode":"graphql","graphql":null}`, "GraphQL"},
		{"missing graphql", `{"mode":"graphql"}`, "GraphQL"},
		{"disabled", `{"mode":"graphql","disabled":true,"graphql":{"query":"{{query}}","variables":"{{vars}}"}}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := `{"info":{"name":"GraphQL"},"item":[{"id":"gql","name":"Blank","request":{"body":` + tt.body + `}}]}`
			got, err := postman.ReadCollection([]byte(input))
			if err != nil || len(got.Requests) != 1 || len(got.Warnings) != 0 {
				t.Fatalf("import = %+v, %v", got, err)
			}
			want := request.Request{ID: "gql", Name: "Blank", Collection: "GraphQL", Method: "GET", BodyMode: tt.mode, Auth: request.Auth{Type: request.AuthInherit}}
			if !reflect.DeepEqual(got.Requests[0], want) {
				t.Fatalf("import:\n got %+v\nwant %+v", got.Requests[0], want)
			}
			data, warnings, err := postman.WriteCollection(got.Name, got.Requests, nil)
			if err != nil || len(warnings) != 0 {
				t.Fatalf("export: %v, warnings %q", err, warnings)
			}
			if tt.mode == "GraphQL" {
				if !strings.Contains(string(data), `"query": ""`) || !strings.Contains(string(data), `"variables": ""`) {
					t.Errorf("blank GraphQL must export both string fields:\n%s", data)
				}
			} else if strings.Contains(string(data), `"body"`) {
				t.Errorf("disabled GraphQL body was exported:\n%s", data)
			}
		})
	}
	for _, mode := range []string{"", "raw", "file", "urlencoded", "formdata"} {
		t.Run("inactive in "+mode, func(t *testing.T) {
			input := `{"info":{"name":"GraphQL"},"item":[{"id":"other","name":"Other","request":{"body":{"mode":"` + mode + `","raw":"raw text","options":{"raw":{"language":"text"}},"file":{"src":"file.bin"},"urlencoded":[{"key":"a","value":"b"}],"formdata":[{"key":"a","value":"b"}],"graphql":{"query":"inactive query","variables":"inactive variables"}}}}]}`
			got, err := postman.ReadCollection([]byte(input))
			if err != nil || len(got.Requests) != 1 || len(got.Warnings) != 0 {
				t.Fatalf("import = %+v, %v", got, err)
			}
			want := got.Requests[0]
			if want.GraphQL != (request.GraphQLBody{}) {
				t.Fatalf("inactive GraphQL imported: %+v", want)
			}
			got.Requests[0].GraphQL = request.GraphQLBody{Query: "inactive query", Variables: "inactive variables"}
			data, warnings, err := postman.WriteCollection(got.Name, got.Requests, nil)
			if err != nil || len(warnings) != 0 {
				t.Fatalf("export: %v, warnings %q", err, warnings)
			}
			if strings.Contains(string(data), `"graphql"`) || strings.Contains(string(data), "inactive") {
				t.Fatalf("inactive GraphQL exported:\n%s", data)
			}
			again, err := postman.ReadCollection(data)
			if err != nil || len(again.Requests) != 1 || len(again.Warnings) != 0 {
				t.Fatalf("re-import = %+v, %v", again, err)
			}
			if !reflect.DeepEqual(again.Requests[0], want) {
				t.Errorf("round trip:\n got %+v\nwant %+v", again.Requests[0], want)
			}
		})
	}
}

func TestBinaryBodyConversion(t *testing.T) {
	for _, tt := range []struct{ name, file, want string }{
		{"absolute", `{"src":"/nonexistent/vscroxy/firmware.bin"}`, "/nonexistent/vscroxy/firmware.bin"},
		{"relative", `{"src":"../files/./firmware.bin"}`, "../files/./firmware.bin"},
		{"windows", `{"src":"C:\\files\\firmware.bin"}`, `C:\files\firmware.bin`},
		{"variables", `{"src":" {{directory}}/{{filename}} "}`, " {{directory}}/{{filename}} "},
		{"empty", `{"src":""}`, ""},
		{"null src", `{"src":null}`, ""},
		{"missing src", `{}`, ""},
		{"null file", `null`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := `{"info":{"name":"Files"},"item":[{"id":"file","name":"Upload","request":{"method":"POST","url":"{{base}}/upload","body":{"mode":"file","raw":"inactive raw body","file":` + tt.file + `}}}]}`
			got, err := postman.ReadCollection([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Requests) != 1 || len(got.Warnings) != 0 {
				t.Fatalf("import = %+v", got)
			}
			r := got.Requests[0]
			if r.BodyMode != "Binary" || r.BodyFile != tt.want || r.Body != "" || len(r.HeaderList) != 0 {
				t.Fatalf("binary body = %+v", r)
			}
			// Inactive raw and form editors must never leak into the file body.
			got.Requests[0].Body = "inactive raw body"
			got.Requests[0].Form = []request.Field{{Name: "inactive", Value: "form"}}
			data, warnings, err := postman.WriteCollection(got.Name, got.Requests, nil)
			if err != nil || len(warnings) != 0 {
				t.Fatalf("export: %v, warnings %q", err, warnings)
			}
			var out struct {
				Item []struct {
					Request struct {
						Body map[string]any `json:"body"`
					} `json:"request"`
				} `json:"item"`
			}
			if err := json.Unmarshal(data, &out); err != nil {
				t.Fatal(err)
			}
			wantBody := map[string]any{"mode": "file", "file": map[string]any{"src": tt.want}}
			if len(out.Item) != 1 || !reflect.DeepEqual(out.Item[0].Request.Body, wantBody) {
				t.Fatalf("export must contain only mode and file.src:\n%s", data)
			}
			again, err := postman.ReadCollection(data)
			if err != nil || len(again.Warnings) != 0 || len(again.Requests) != 1 {
				t.Fatalf("re-import = %+v, %v", again, err)
			}
			if !reflect.DeepEqual(again.Requests[0], r) {
				t.Errorf("round trip:\n got %+v\nwant %+v", again.Requests[0], r)
			}
		})
	}
}

func TestBinaryBodyInactive(t *testing.T) {
	got, err := postman.ReadCollection([]byte(`{"info":{"name":"Files"},"item":[{"name":"Disabled","request":{"body":{"mode":"file","disabled":true,"file":{"src":"{{path}}"}}}}]}`))
	if err != nil || len(got.Requests) != 1 || len(got.Warnings) != 0 {
		t.Fatalf("import = %+v, %v", got, err)
	}
	if r := got.Requests[0]; r.BodyMode != "" || r.BodyFile != "" || r.Body != "" {
		t.Errorf("disabled body was imported: %+v", r)
	}
	for _, mode := range []string{"", "Raw"} {
		t.Run(mode, func(t *testing.T) {
			r := request.Request{Name: "Raw", Collection: "Files", BodyMode: mode, Body: "raw text", BodyFile: "{{inactive}}"}
			data, warnings, err := postman.WriteCollection("Files", []request.Request{r}, nil)
			if err != nil || len(warnings) != 0 {
				t.Fatalf("export: %v, warnings %q", err, warnings)
			}
			if strings.Contains(string(data), `"file"`) || strings.Contains(string(data), "{{inactive}}") {
				t.Fatalf("raw export contains inactive binary path:\n%s", data)
			}
			again, err := postman.ReadCollection(data)
			if err != nil || len(again.Requests) != 1 {
				t.Fatalf("re-import = %+v, %v", again, err)
			}
			if r := again.Requests[0]; r.BodyMode != "Raw" || r.Body != "raw text" || r.BodyFile != "" {
				t.Errorf("raw body = %+v", r)
			}
		})
	}
}

func TestWriteCollectionWarnsAboutInvalidChecks(t *testing.T) {
	r := request.Request{ID: "r", Name: "Bad", Collection: "Shop", Method: "GET", URL: "https://x.test", Post: "// mine", Checks: request.Checks{Status: "abc"}}
	r.TokenSources = []request.TokenSource{{Environment: "Local", Variable: "token"}}
	data, warnings, err := postman.WriteCollection("Shop", []request.Request{r}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Invalid checks on 1 request are not exported", "Native pre-setup token invalidation on 1 request is not exported; script fallback remains but cannot cover inherited or compilation failures"}; !slices.Equal(warnings, want) {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
	got, err := postman.ReadCollection(data)
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Post != "// mine" {
		t.Fatalf("the request's own script must survive without the checks: %+v, %v", got.Requests, err)
	}
}

func TestWriteCollectionSkipsProtocolCallsWithoutChangingHTTP(t *testing.T) {
	requests := []request.Request{
		{Name: "Echo", Collection: "Shop", Protocol: "gRPC", URL: "https://grpc.example", Body: `"message"`},
		{Name: "Outside", Collection: "Other", Protocol: "gRPC"},
		{Name: "List", Collection: "Shop", Method: "GET", URL: "https://http.example/items"},
	}
	data, warnings, err := postman.WriteCollection("Shop", requests, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(warnings, []string{"Skipped 1 gRPC request; Postman Collection v2.1 only supports HTTP requests"}) {
		t.Fatalf("warnings: %q", warnings)
	}
	got, err := postman.ReadCollection(data)
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Name != "List" || got.Requests[0].URL != "https://http.example/items" {
		t.Fatalf("protocol call exported as HTTP or HTTP lost: %+v, %v", got, err)
	}
}

func TestWriteCollectionRejectsEmptyName(t *testing.T) {
	if _, _, err := postman.WriteCollection("", nil, nil); err == nil {
		t.Error("WriteCollection with no name succeeded")
	}
}

func TestEnvironmentRoundTrip(t *testing.T) {
	for _, globals := range []bool{false, true} {
		values := map[string]string{"token": "abc", "baseUrl": "https://example.com", "empty": ""}
		data, err := postman.WriteEnvironment("Staging", values, globals)
		if err != nil {
			t.Fatal(err)
		}
		wantKind := postman.KindEnvironment
		if globals {
			wantKind = postman.KindGlobals
		}
		if kind := postman.Detect(data); kind != wantKind {
			t.Errorf("Detect = %q, want %q", kind, wantKind)
		}
		if b, e := strings.Index(string(data), `"baseUrl"`), strings.Index(string(data), `"token"`); b < 0 || b > e {
			t.Errorf("values are not sorted by key:\n%s", data)
		}
		got, err := postman.ReadEnvironment(data)
		if err != nil {
			t.Fatal(err)
		}
		want := postman.Environment{Name: "Staging", Globals: globals, Values: values}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}

func TestReadEnvironment(t *testing.T) {
	got, err := postman.ReadEnvironment([]byte(`{
  "id": "5f1d",
  "name": "Production",
  "values": [
    {"key": "host", "value": "api.example.com", "type": "default", "enabled": true},
    {"key": "retries", "value": 3, "type": "default", "enabled": true},
    {"key": "debug", "value": false},
    {"key": "password", "value": "hunter2", "type": "secret", "enabled": true},
    {"key": "old", "value": "x", "enabled": false}
  ],
  "_postman_variable_scope": "environment"
}`))
	if err != nil {
		t.Fatal(err)
	}
	want := postman.Environment{
		Name:     "Production",
		Values:   map[string]string{"host": "api.example.com", "retries": "3", "debug": "false", "password": "hunter2"},
		Warnings: []string{"Skipped 1 disabled variable"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if _, err := postman.ReadEnvironment([]byte(shopCollection)); err == nil {
		t.Error("ReadEnvironment accepted a collection")
	}
}

func TestDetect(t *testing.T) {
	for _, tt := range []struct {
		name, data string
		want       postman.Kind
	}{
		{"v2.1 collection", shopCollection, postman.KindCollection},
		{"v2.0 collection", `{"info": {"name": "A", "schema": "https://schema.getpostman.com/json/collection/v2.0.0/collection.json"}}`, postman.KindCollection},
		{"items without schema", `{"info": {"name": "A"}, "item": []}`, postman.KindCollection},
		{"environment", `{"name": "Staging", "values": [{"key": "a", "value": "1"}]}`, postman.KindEnvironment},
		{"environment scope", `{"name": "Staging", "values": [], "_postman_variable_scope": "environment"}`, postman.KindEnvironment},
		{"globals", `{"name": "Globals", "values": [], "_postman_variable_scope": "globals"}`, postman.KindGlobals},
		{"v1 collection", `{"id": "x", "name": "Old", "requests": []}`, ""},
		{"OpenAPI", `{"openapi": "3.1.0", "info": {"title": "A"}}`, ""},
		{"array", `[]`, ""},
		{"not JSON", `values:`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := postman.Detect([]byte(tt.data)); got != tt.want {
				t.Errorf("Detect = %q, want %q", got, tt.want)
			}
		})
	}
}

// Descriptions and the protocol profile behavior Postman can express survive
// export and import at the collection, folder and request levels.
func TestDescriptionAndTransferSettingsRoundTrip(t *testing.T) {
	verify, followOff, followOn := false, false, true
	folders := []request.Folder{
		{Path: "Docs", Description: "# Collection\n\nWelcome to **Docs**."},
		{Path: "Docs/Folder", Description: "Folder notes.",
			Settings: request.Settings{VerifyTLS: &verify}},
	}
	requests := []request.Request{
		{ID: "one", Name: "One", Collection: "Docs", Method: "GET", URL: "https://example.com/one",
			Description: "## Request\n\nDoes a thing.",
			Settings: request.Settings{
				FollowRedirects: &followOff,
				MaxRedirects:    new(4),
			}},
		{ID: "two", Name: "Two", Collection: "Docs/Folder", Method: "GET", URL: "https://example.com/two",
			Description: "Plain text.",
			Settings: request.Settings{
				FollowRedirects: &followOn,
				MaxRedirects:    new(2),
				VerifyTLS:       &verify,
			}},
	}
	data, warnings, err := postman.WriteCollection("Docs", requests, folders)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	compact := strings.Join(strings.Fields(string(data)), "")
	for _, s := range []string{
		`"followRedirects":false`, `"maxRedirects":4`, `"strictSSL":false`,
	} {
		if !strings.Contains(compact, s) {
			t.Errorf("export lacks %q:\n%s", s, data)
		}
	}
	for _, s := range []string{
		`# Collection\n\nWelcome to **Docs**.`,
		`## Request\n\nDoes a thing.`,
	} {
		if !strings.Contains(string(data), s) {
			t.Errorf("export lacks description %q:\n%s", s, data)
		}
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 0 {
		t.Errorf("re-import warnings = %q", got.Warnings)
	}
	if !reflect.DeepEqual(got.Folders, folders) {
		t.Errorf("Folders:\n got %+v\nwant %+v", got.Folders, folders)
	}
	if len(got.Requests) != len(requests) {
		t.Fatalf("got %d requests, want %d", len(got.Requests), len(requests))
	}
	byID := map[string]request.Request{}
	for _, r := range got.Requests {
		byID[r.ID] = r
	}
	for _, want := range requests {
		if !reflect.DeepEqual(byID[want.ID], want) {
			t.Errorf("request %q:\n got %+v\nwant %+v", want.ID, byID[want.ID], want)
		}
	}
}

// Row descriptions on headers, query parameters and form bodies survive a
// Postman export and import.
func TestRowDescriptionsRoundTrip(t *testing.T) {
	r := request.Request{
		ID: "rows", Name: "Rows", Collection: "Shop", Method: "POST",
		URL:               "https://example.com/items?tag=one&tag=two",
		QueryDescriptions: []string{"First tag", "Second tag"},
		HeaderList:        []request.Field{{Name: "X-Trace", Value: "1", Description: "Trace this call"}},
		BodyMode:          "URL encoded",
		Form:              []request.Field{{Name: "name", Value: "widget", Description: "Display name"}},
	}
	data, warnings, err := postman.WriteCollection("Shop", []request.Request{r}, nil)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	compact := strings.Join(strings.Fields(string(data)), "")
	for _, want := range []string{
		`"description":"Firsttag"`, `"description":"Secondtag"`,
		`"description":"Tracethiscall"`, `"description":"Displayname"`,
	} {
		if !strings.Contains(compact, want) {
			t.Errorf("export lacks %s:\n%s", want, data)
		}
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || !slices.Equal(got.Requests[0].QueryDescriptions, r.QueryDescriptions) ||
		len(got.Requests[0].HeaderList) != 1 || got.Requests[0].HeaderList[0].Description != "Trace this call" ||
		len(got.Requests[0].Form) != 1 || got.Requests[0].Form[0].Description != "Display name" {
		t.Fatalf("round trip = %+v", got.Requests)
	}
}

// A folder's maxRedirects and a request's followRedirects are separate
// Postman fields; enabling following at the request keeps the folder's limit.
// maxRedirects 0 means "do not follow", not "use the default".
func TestPostmanRedirectSettingsInheritIndependently(t *testing.T) {
	data := []byte(`{
		"info": {"name": "Shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
		"item": [{
			"name": "Folder",
			"protocolProfileBehavior": {"maxRedirects": 3},
			"item": [
				{"name": "Follow", "request": {"method": "GET", "url": "https://example.com/follow"},
				 "protocolProfileBehavior": {"followRedirects": true}},
				{"name": "Never", "request": {"method": "GET", "url": "https://example.com/never"},
				 "protocolProfileBehavior": {"followRedirects": true, "maxRedirects": 0}}
			]
		}]
	}`)
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 0 {
		t.Fatalf("warnings = %q", got.Warnings)
	}
	byName := map[string]request.Request{}
	for _, r := range got.Requests {
		byName[r.Name] = r
	}
	follow := byName["Follow"]
	effective := request.Context{Folders: request.Chain(got.Folders, follow.Collection)}.InheritSettings(follow.Settings)
	if !effective.Follows() || effective.RedirectLimit() != 3 {
		t.Fatalf("folder max 3 + request follow = %+v, want following three hops", effective)
	}
	never := byName["Never"]
	if never.Settings.Follows() || never.Settings.MaxRedirects != nil {
		t.Fatalf("maxRedirects 0 = %+v, want following off without a pinned maximum", never.Settings)
	}
}

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

// A path variable keeps its :name segment and its value through export and
// import, so the value stays editable after a Postman round trip.
func TestPathVariablesRoundTrip(t *testing.T) {
	requests := []request.Request{{ID: "order", Name: "Order", Collection: "Shop", Method: "GET",
		URL:           "{{baseUrl}}/orders/:orderId/items/:itemId?expand=1",
		PathVariables: []request.Field{{Name: "orderId", Value: "42"}, {Name: "itemId"}}}}
	data, warnings, err := postman.WriteCollection("Shop", requests, nil)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	if compact := strings.Join(strings.Fields(string(data)), ""); !strings.Contains(compact, `"variable":[{"key":"orderId","value":"42","type":"string"},{"key":"itemId","value":"","type":"string"}]`) {
		t.Errorf("export lacks the path variables:\n%s", data)
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 {
		t.Fatalf("requests: %+v", got.Requests)
	}
	r := got.Requests[0]
	if r.URL != requests[0].URL || !reflect.DeepEqual(r.PathVariables, requests[0].PathVariables) {
		t.Errorf("round trip: URL %q, path variables %+v", r.URL, r.PathVariables)
	}
}

// disableCookies and disableUrlEncoding are Postman protocolProfileBehavior
// switches; the app keeps them per request and writes them back.
func TestPostmanCookieAndURLEncodingProfileRoundTrip(t *testing.T) {
	disable := true
	requests := []request.Request{{ID: "list", Name: "List", Collection: "Shop", Method: "GET",
		URL: "https://example.com/items?q=a b", Settings: request.Settings{DisableCookies: &disable, DisableURLEncoding: &disable}}}
	data, warnings, err := postman.WriteCollection("Shop", requests, nil)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	compact := strings.Join(strings.Fields(string(data)), "")
	if !strings.Contains(compact, `"protocolProfileBehavior":{"disableCookies":true,"disableUrlEncoding":true}`) {
		t.Fatalf("export lacks the profile switches:\n%s", data)
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 {
		t.Fatalf("requests: %+v", got.Requests)
	}
	s := got.Requests[0].Settings
	if s.DisableCookies == nil || !*s.DisableCookies || s.DisableURLEncoding == nil || !*s.DisableURLEncoding {
		t.Fatalf("round trip settings = %+v, want both switches on", s)
	}
}

// A v2.1 form-data part keeps its own content type, and one file part may
// list several sources. The import keeps the text, the content type and the
// first file, and reports every other value it dropped.
func TestReadCollectionReportsFormDataDrops(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "v2-formdata.postman_collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	wantWarnings := []string{
		"Dropped 2 extra form-data files; imported the first file of each part",
	}
	if !slices.Equal(got.Warnings, wantWarnings) {
		t.Errorf("Warnings:\n got %q\nwant %q", got.Warnings, wantWarnings)
	}
	if len(got.Requests) != 1 {
		t.Fatalf("requests: %+v", got.Requests)
	}
	wantForm := []request.Field{
		{Name: "title", Value: "Quarterly report", ContentType: "text/plain"},
		{Name: "files", Value: "/home/me/a.csv", File: true, ContentType: "text/csv"},
		{Name: "note", Value: "No content type here"},
	}
	if !slices.Equal(got.Requests[0].Form, wantForm) {
		t.Errorf("Form:\n got %+v\nwant %+v", got.Requests[0].Form, wantForm)
	}
}

// Atlassian ASAP auth keeps Postman's alg/kid/iss/aud/sub/exp/privateKey/
// claims parameters through export and import.
func TestPostmanASAPAuthRoundTrip(t *testing.T) {
	requests := []request.Request{{ID: "asap", Name: "ASAP", Collection: "Shop", Method: "GET", URL: "https://api.example.com/",
		Auth: request.Auth{Type: request.AuthASAP, ASAP: request.ASAPAuth{
			Algorithm: "PS256", Issuer: "svc", Audience: "api", KeyID: "key-1",
			PrivateKey: "-----BEGIN PRIVATE KEY-----\nkey\n-----END PRIVATE KEY-----",
			Subject:    "user-1", Claims: `{"scope":"read"}`, Expiry: 120,
		}}}}
	data, warnings, err := postman.WriteCollection("Shop", requests, nil)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, warnings %q", err, warnings)
	}
	compact := strings.Join(strings.Fields(string(data)), "")
	for _, want := range []string{`"type":"asap"`, `"key":"alg","value":"PS256"`, `"key":"kid","value":"key-1"`, `"key":"exp","value":"120"`, `"key":"claims","value":"{\"scope\":\"read\"}"`} {
		if !strings.Contains(compact, want) {
			t.Errorf("export lacks %s:\n%s", want, data)
		}
	}
	got, err := postman.ReadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 {
		t.Fatalf("requests: %+v", got.Requests)
	}
	a := got.Requests[0].Auth
	if a.Type != request.AuthASAP || a.ASAP.Algorithm != "PS256" || a.ASAP.Issuer != "svc" || a.ASAP.Audience != "api" ||
		a.ASAP.KeyID != "key-1" || a.ASAP.Subject != "user-1" || a.ASAP.Expiry != 120 || a.ASAP.Claims != `{"scope":"read"}` {
		t.Fatalf("round trip auth = %+v", a)
	}
}
