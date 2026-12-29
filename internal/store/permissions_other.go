//go:build !windows

package store

import "os"

// CreatePrivateTemp creates a file with mode 0600.
func CreatePrivateTemp(dir, prefix string) (*os.File, error) {
	return os.CreateTemp(dir, prefix+"*")
}
