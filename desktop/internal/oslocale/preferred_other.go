//go:build !windows && (!darwin || !cgo)

package oslocale

import "os"

// preferred reads the environment: the Linux desktop is deferred (SPEC §7.4),
// and a macOS build without cgo cannot ask CoreFoundation.
func preferred() []string { return fromEnv(os.Getenv) }
