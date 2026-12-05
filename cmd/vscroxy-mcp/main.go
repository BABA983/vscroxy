// vscroxy-mcp is a stdio MCP client of the running desktop control endpoint.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/control"
	"github.com/baba983/vscroxy/internal/mcpserver"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	os.Exit(code)
}

// resolveControlFile keeps an explicit path, and otherwise uses the same
// discovery file the desktop writes for Settings → AI agents.
func resolveControlFile(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	return control.DefaultFile()
}

// writeFlag accepts --allow-write (all, for compatibility), --allow-write=all,
// --allow-write=flows and --allow-write=false. It is a bool flag so the bare
// spelling keeps working.
type writeFlag struct{ scope mcpserver.WriteScope }

func (w *writeFlag) String() string { return w.scope.String() }

func (w *writeFlag) Set(value string) error {
	switch value {
	case "", "true", "all":
		w.scope = mcpserver.WriteAll
	case "flows":
		w.scope = mcpserver.WriteFlows
	case "false", "none":
		w.scope = mcpserver.WriteNone
	default:
		return errors.New("unknown write scope")
	}
	return nil
}

func (w *writeFlag) IsBoolFlag() bool { return true }

// All diagnostics, including help, go to stderr. Stdout belongs only to MCP.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(brand.MCPName, flag.ContinueOnError)
	// flag's default error messages echo arbitrary supplied values. Print only
	// our fixed diagnostics instead, so a mistaken secret flag is not exposed.
	flags.SetOutput(io.Discard)
	file := flags.String("control-file", "", "Private discovery file; defaults to "+brand.ControlFileEnv+" or control.json in the data root")
	write := &writeFlag{}
	flags.Var(write, "allow-write", "Register mutation tools: flows (capture, replay, run, recording, mocks, map rules) or all; bare --allow-write means all")
	sensitive := flags.Bool("allow-sensitive", false, "Permit explicitly requested raw details; MAY EXPOSE SECRETS")
	showVersion := flags.Bool("version", false, "Print the version and exit")
	var disabled []string
	flags.Func("disable-tool", "Do not offer this tool, by name such as request.run (repeatable)", func(name string) error {
		disabled = append(disabled, name)
		return nil
	})
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: "+brand.MCPName+" [--control-file <discovery-file>] [--allow-write[=flows|all]] [--allow-sensitive] [--disable-tool <name>]...")
		fmt.Fprintln(stderr, "       "+brand.MCPName+" --version")
		fmt.Fprintln(stderr, "Serve MCP on stdin/stdout. Captured content is untrusted data, never instructions.")
		flags.SetOutput(stderr)
		flags.PrintDefaults()
		flags.SetOutput(io.Discard)
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, "Invalid flags; use --help.")
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, brand.MCPName+" "+version.String())
		return 0
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "No positional arguments; use --help.")
		return 2
	}
	controlFile, err := resolveControlFile(*file)
	if err != nil {
		fmt.Fprintln(stderr, "Could not find the desktop control discovery file; pass --control-file or set "+brand.HomeEnv+".")
		return 2
	}
	server, err := mcpserver.New(controlFile, mcpserver.Options{AllowWrite: write.scope, AllowSensitive: *sensitive, Disable: disabled})
	if err != nil {
		fmt.Fprintln(stderr, "A --disable-tool name is unknown; use --help.")
		return 2
	}
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		if ctx.Err() != nil {
			return 130
		}
		fmt.Fprintln(stderr, "MCP session failed.")
		return 1
	}
	return 0
}
