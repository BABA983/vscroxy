//go:build linux || darwin

package system

import (
	"fmt"
	"strings"
	"testing"
)

// fakeCommands answers platform helpers from a table, so a readback runs
// against fixed output instead of this machine's settings.
func fakeCommands(t *testing.T, replies map[string]string) outputFunc {
	t.Helper()
	return func(name string, args ...string) ([]byte, error) {
		key := strings.Join(append([]string{name}, args...), " ")
		reply, ok := replies[key]
		if !ok {
			return nil, fmt.Errorf("unexpected command %q", key)
		}
		return []byte(reply), nil
	}
}
