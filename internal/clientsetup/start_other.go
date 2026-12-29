//go:build !windows

package clientsetup

import (
	"encoding/json"
	"os"
	"strings"
	"syscall"
	"time"
)

// RunContainer replaces the launcher with Docker, retaining the terminal.
func RunContainer(argv []string) error {
	file := os.NewFile(3, "container environment")
	var env []string
	err := json.NewDecoder(file).Decode(&env)
	file.Close()
	if err != nil {
		return err
	}
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return syscall.Exec(argv[0], argv, os.Environ())
}

// startDetached launches a long-lived client and reaps it in the background.
// NewConsole is a Windows concern; other platforms start their terminal through
// a launcher that owns the window.
func startDetached(c Argv, bin string) error {
	cmd := c.command(bin)
	if err := cmd.Start(); err != nil {
		return err
	}
	// A terminal launcher may start successfully but fail to open its window.
	// Don't wait for the lifetime of a terminal that stays in the foreground.
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(250 * time.Millisecond):
		return nil
	}
}
