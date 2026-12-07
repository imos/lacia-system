//go:build !windows

package versions

import "github.com/imos/lacia-system/internal/effect/disk"

// SetAside does nothing: a new launcher is renamed over a running one,
// which keeps the file it started from.
func SetAside(*disk.Dir, string) error { return nil }
