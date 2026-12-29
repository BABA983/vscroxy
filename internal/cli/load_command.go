package cli

import (
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/store"
)

func loadCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("load", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: "+brand.CLIName+" load [options] <collections-root | postman.json>\nClosed workload: each user repeats the selected HTTP(S) steps with private state.")
		flags.PrintDefaults()
	}
	folder := flags.String("folder", "", "Collection/folder path to load (includes children)")
	envPath := flags.String("env", "", "Explicit native env.json or Postman environment/globals file")
	envName := flags.String("environment", "", "Environment name in --env; defaults to its active environment")
	jsonPath := flags.String("report-json", "", "Write a private aggregate-only JSON report (no raw details)")
	comparePath := flags.String("compare-before", "", "Compare against a previous load JSON report")
	passIf := flags.String("pass-if", "", "Pass conditions, such as p95<500ms,errors<1% (comma-separated)")
	opts := runner.LoadOptions{}
	flags.IntVar(&opts.Users, "users", 1, "Concurrent users (1–64)")
	flags.DurationVar(&opts.Duration, "duration", 30*time.Second, "Load duration (1s–10m)")
	flags.DurationVar(&opts.Timeout, "request-timeout", 30*time.Second, "Per-request timeout (positive, up to 1m)")
	flags.IntVar(&opts.MaxAttempts, "max-attempts", 100000, "Total attempt budget across users (1–1000000)")
	flags.BoolVar(&opts.StopOnFailure, "bail", false, "Stop all users after a failed attempt")
	flags.StringVar(&opts.Profile, "profile", "constant", "Load profile: constant, ramp or spike")
	flags.IntVar(&opts.RampSeconds, "ramp", 0, "Seconds a ramp takes to reach --users")
	flags.IntVar(&opts.SpikeUsers, "spike-users", 0, "Extra users in a spike")
	flags.IntVar(&opts.SpikeSeconds, "spike-seconds", 0, "Seconds the spike lasts")
	flags.IntVar(&opts.SpikeAtSeconds, "spike-at", 0, "Seconds into the run when the spike starts")
	var dataPaths []string
	flags.Func("data", "CSV or JSON rows for one virtual user (repeat for each user)", func(s string) error {
		dataPaths = append(dataPaths, s)
		return nil
	})
	opts.Vars = map[string]string{}
	flags.Func("var", "Environment override KEY=VALUE (repeatable; use --env for secrets)", func(s string) error {
		key, value, ok := strings.Cut(s, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return errors.New("expected KEY=VALUE")
		}
		opts.Vars[key] = value
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	// The engine accepts zero defaults for programmatic callers, but explicit
	// zero on the command line is almost always a mistaken bound.
	if flags.NArg() != 1 || opts.Timeout <= 0 || opts.MaxAttempts <= 0 || opts.Validate() != nil {
		fmt.Fprintln(stderr, "Provide one collection input, 1–64 users, 1s–10m duration, a positive request timeout up to 1m, 1–1000000 max attempts, and a valid profile.")
		return 2
	}
	thresholds, err := runner.ParseThresholds(*passIf)
	if err != nil {
		fmt.Fprintln(stderr, "Could not read --pass-if:", err)
		return 2
	}
	opts.Thresholds = thresholds
	for _, path := range dataPaths {
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			var rows []map[string]string
			rows, readErr = request.ReadIterationData(path, data)
			if readErr == nil {
				opts.Data = append(opts.Data, rows)
			}
		}
		if readErr != nil {
			fmt.Fprintln(stderr, "Could not load --data:", readErr)
			return 2
		}
	}
	var previous *runner.LoadReport
	if *comparePath != "" {
		data, readErr := os.ReadFile(*comparePath)
		if readErr == nil {
			var report runner.LoadReport
			if readErr = json.Unmarshal(data, &report); readErr == nil && report.Version != 1 {
				readErr = errors.New("unsupported report version")
			}
			previous = &report
		}
		if readErr != nil {
			fmt.Fprintln(stderr, "Could not read the previous load report.")
			return 2
		}
	}
	requests, folders, warnings, err := loadCollection(flags.Arg(0), *folder)
	if err != nil {
		fmt.Fprintln(stderr, "Could not load collection; check the input and folder selection.")
		return 2
	}
	if len(warnings) > 0 {
		// Import warnings can quote untrusted format names; never echo input.
		if _, err := fmt.Fprintf(stderr, "Import warning: %d unsupported feature categories were omitted or adapted.\n", len(warnings)); err != nil {
			return 2
		}
	}
	name, values, globals, err := readEnvironment(*envPath, *envName)
	if err != nil {
		fmt.Fprintln(stderr, "Could not load environment; check --env and --environment.")
		return 2
	}
	maps.Copy(values, opts.Vars)
	opts.Vars = values
	if *jsonPath != "" {
		inputs := append([]string{flags.Arg(0), *envPath, *comparePath}, dataPaths...)
		inputs = append(inputs, uploadInputs(requests, folders, globals, values, slices.Concat(opts.Data...))...)
		if err := checkOutputs([]string{*jsonPath}, inputs); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	root, err := os.MkdirTemp("", brand.Name+"-load-")
	if err != nil {
		fmt.Fprintln(stderr, "Could not create temporary runtime.")
		return 2
	}
	defer os.RemoveAll(root)
	// capture.New installs a process-local DNS resolver. Restore it after
	// closing the temporary server, including on setup errors.
	resolver := net.DefaultResolver
	defer func() { net.DefaultResolver = resolver }()
	srv, err := capture.New("127.0.0.1:0", root)
	if err != nil {
		fmt.Fprintln(stderr, "Could not create isolated proxy.")
		return 2
	}
	defer srv.Close()
	certificates, err := loadCertificates(*jsonPath)
	if err != nil {
		fmt.Fprintln(stderr, "Could not load certificate settings:", err)
		return 2
	}
	srv.SetCertificates(certificates)
	if err := srv.Start(); err != nil {
		fmt.Fprintln(stderr, "Could not start isolated proxy.")
		return 2
	}
	steps := make([]runner.Step, len(requests))
	for i, r := range requests {
		steps[i] = runner.Step{Request: r, Context: request.Context{Environment: name, Folders: request.Chain(folders, r.Collection), Globals: globals, Certificates: certificates}}
	}
	// RunLoad suppresses recording (including auxiliary sends), owns per-user
	// cookies/tokens/state, and returns aggregates, not individual executions.
	report, runErr := runner.RunLoad(ctx, srv, steps, opts, nil)
	if !report.Done {
		fmt.Fprintln(stderr, "Could not start load; select 1–200 HTTP(S) requests.")
		return 2
	}
	code := 0
	switch {
	case errors.Is(runErr, context.Canceled):
		code = 130
	case errors.Is(runErr, context.DeadlineExceeded):
		code = 124
	case runErr != nil:
		code = 2
	case report.Total.Failed > 0:
		code = 1
	}
	if previous != nil {
		comparison := runner.CompareLoad(*previous, report)
		report.Comparison = &comparison
		if _, err := fmt.Fprintf(stdout, "Compared with %s: P95 %.3f → %.3f ms (%+.1f%%)\n", previous.StartedAt.Format(time.RFC3339), comparison.Total.Before, comparison.Total.After, comparison.Total.ChangePercent); err != nil {
			return 2
		}
	}
	for _, threshold := range report.Thresholds {
		state := "PASS"
		if !threshold.Pass {
			state = "FAIL"
		}
		if _, err := fmt.Fprintf(stdout, "Threshold %s = %.3f (%s)\n", threshold.Text, threshold.Got, state); err != nil {
			return 2
		}
		if !threshold.Pass && code == 0 {
			code = 1
		}
	}
	if *jsonPath != "" {
		data, err := json.Marshal(report)
		if err == nil {
			err = store.WriteFile(*jsonPath, data)
		}
		if err != nil {
			fmt.Fprintln(stderr, "Could not write report.")
			code = 2
		}
	}
	if runErr != nil {
		if _, err := fmt.Fprintln(stderr, "Load incomplete:", report.Reason); err != nil {
			code = 2
		}
	}
	m := report.Total
	if _, err := fmt.Fprintf(stdout, "Load %s · %d users · %d completed · %d failed · %d skipped · %d interrupted\nThroughput: %.2f completed/s · execution latency: P50 %.3f ms · P95 %.3f ms · P99 %.3f ms\nScope: closed workload; latency includes scripts/auth/network/checks for completed attempts (including failures), excludes skips and load interruptions; throughput is completed attempts / elapsed time. Primary response counts/bytes exclude redirects and auxiliary traffic.\n", report.Reason, report.Users, m.Completed, m.Failed, m.Skipped, m.Interrupted, m.RequestsPerSec, m.P50Millis, m.P95Millis, m.P99Millis); err != nil {
		return 2
	}
	return code
}

// In addition to canonical path/ancestor checks, compare identities: a report
// outside a collection can still be a hard link to a request or folder file.
func aliasesInput(output string, inputs []string) (bool, error) {
	outInfo, outErr := os.Stat(output)
	if outErr != nil && !errors.Is(outErr, os.ErrNotExist) {
		return false, outErr
	}
	for _, input := range inputs {
		if input == "" {
			continue
		}
		if overlaps(output, input) {
			return true, nil
		}
		if outErr != nil {
			continue // a nonexistent destination cannot be a hard link
		}
		info, err := os.Stat(input)
		if errors.Is(err, os.ErrNotExist) {
			continue // optional profile files and other report destinations
		}
		if err != nil {
			return false, err
		}
		if os.SameFile(outInfo, info) {
			return true, nil
		}
		if !info.IsDir() {
			continue
		}
		root, err := filepath.EvalSymlinks(input)
		if err != nil {
			return false, err
		}
		alias := false
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			info, err := os.Stat(path)
			if errors.Is(err, os.ErrNotExist) {
				return nil // ignored dangling symlink, not a hard link
			}
			if err != nil {
				return err
			}
			if os.SameFile(outInfo, info) {
				alias = true
				return fs.SkipAll
			}
			return nil
		})
		if err != nil || alias {
			return alias, err
		}
	}
	return false, nil
}
