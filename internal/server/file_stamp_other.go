//go:build !linux

package server

import "os"

func sameChangeTime(_, _ os.FileInfo) bool { return true }
