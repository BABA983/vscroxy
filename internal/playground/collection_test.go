package playground_test

import (
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/playground"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
)

// TestCollectionRunPasses runs every request a collection run sends (HTTP,
// WebSocket, GraphQL subscriptions, Socket.IO and gRPC) against a real
// playground, in both languages, as the Run menu does: every test passes, and
// only the gRPC error request, which fails on purpose, counts as failed.
func TestCollectionRunPasses(t *testing.T) {
	if testing.Short() {
		t.Skip("sends the whole collection")
	}
	pg, err := playground.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Close() })
	proxy, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := proxy.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proxy.Close() })

	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			requests, folders := playground.Collection("Playground", lang)
			for name, value := range pg.Variables() {
				for i, v := range folders[0].Variables {
					if v.Name == name {
						folders[0].Variables[i].Current = value
					}
				}
			}
			tokens := &request.Tokens{}
			var steps []runner.Step
			for _, r := range requests {
				if !r.Runnable() {
					continue
				}
				var under []request.Folder
				for _, f := range folders {
					if r.Collection == f.Path || strings.HasPrefix(r.Collection, f.Path+"/") {
						under = append(under, f)
					}
				}
				steps = append(steps, runner.Step{Request: r, Context: request.Context{Folders: under, Tokens: tokens}})
			}
			jar, _ := cookiejar.New(nil)
			summary, err := runner.Run(t.Context(), proxy, steps, runner.Options{Iterations: 1, Cookies: jar}, func(res runner.Result) error {
				r := steps[res.Index].Request
				if res.Execution.Err != nil && r.ID != playground.IDPrefix+"grpc-error" {
					t.Errorf("%s/%s: %s: %v", r.Collection, r.Name, res.Execution.Stage, res.Execution.Err)
				}
				if res.Execution.Failed() && r.ID != playground.IDPrefix+"grpc-error" {
					t.Errorf("%s/%s counts as failed", r.Collection, r.Name)
				}
				if len(res.Execution.Tests) == 0 {
					t.Errorf("%s/%s has no tests", r.Collection, r.Name)
				}
				for _, test := range res.Execution.Tests {
					if !test.Pass {
						t.Errorf("%s/%s: %q failed: %s", r.Collection, r.Name, test.Name, test.Error)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if summary.Completed != len(steps) || summary.Failed != 1 {
				t.Errorf("completed %d of %d requests, %d failed, want only the gRPC error", summary.Completed, len(steps), summary.Failed)
			}
		})
	}
}
