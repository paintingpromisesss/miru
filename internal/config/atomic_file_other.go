//go:build !unix

package config

import "os"

func preserveOwner(_ *os.File, _ os.FileInfo) error { return nil }
func syncBackupDir(_ string) error                  { return nil }
