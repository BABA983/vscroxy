package version

import "sync"

// OSVersion reports the installed OS version, or "" when unavailable. The OS
// cannot change during a run, so the bounded lookup happens at most once.
// It carries no machine name, user name or path.
var OSVersion = sync.OnceValue(osVersion)
