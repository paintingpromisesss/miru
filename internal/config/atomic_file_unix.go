//go:build unix

package config

import (
	"os"
	"syscall"
)

func preserveOwner(file *os.File, old os.FileInfo) error {
	prior := old.Sys().(*syscall.Stat_t)
	info, err := file.Stat()
	if err != nil {
		return err
	}
	current := info.Sys().(*syscall.Stat_t)
	if prior.Uid == current.Uid && prior.Gid == current.Gid {
		return nil
	}
	return file.Chown(int(prior.Uid), int(prior.Gid))
}

func syncBackupDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
