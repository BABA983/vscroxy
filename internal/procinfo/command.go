//go:build darwin || windows

package procinfo

import "time"

// commandTimeout bounds the platform commands a batch lookup runs. Close
// joins the batch workers, so a hung lsof/netstat cannot hold up shutdown.
// Linux reads /proc and runs no command.
const commandTimeout = 2 * time.Second
