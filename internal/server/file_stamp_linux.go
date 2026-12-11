//go:build linux

package server

import (
	"os"
	"syscall"
)

// Detect even same-size in-place edits followed by restoring mtime.
func sameChangeTime(a, b os.FileInfo) bool {
	first, ok1 := a.Sys().(*syscall.Stat_t)
	second, ok2 := b.Sys().(*syscall.Stat_t)
	return !ok1 || !ok2 || first.Ctim == second.Ctim
}
