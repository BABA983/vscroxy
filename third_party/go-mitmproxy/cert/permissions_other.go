//go:build !windows

package cert

import "os"

func protectKey(path string) error { return os.Chmod(path, 0o600) }

func createCATemp(dir string, _ os.FileMode) (*os.File, error) {
	return os.CreateTemp(dir, ".vscroxy-ca-*")
}
