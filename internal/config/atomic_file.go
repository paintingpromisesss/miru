package config

import (
	"fmt"
	"os"
	"path/filepath"
)

func AtomicBytes(path string, data []byte) error {
	return AtomicBytesIf(path, data, nil)
}

// AtomicBytesIf replaces a regular file using an adjacent temporary file.
// beforeCommit can reject the replacement after staging, immediately before
// rename. It does not lock writers that do not coordinate with Miru.
func AtomicBytesIf(path string, data []byte, beforeCommit func() error) error {
	return replaceFile(path, data, true, beforeCommit)
}

// WritePrivateBackup writes completed recovery bytes without inheriting the
// source or an earlier backup's permissions.
func WritePrivateBackup(path string, data []byte) error {
	if err := replaceFile(path, data, false, nil); err != nil {
		return err
	}
	return syncBackupDir(filepath.Dir(path))
}

func replaceFile(path string, data []byte, preserve bool, beforeCommit func() error) error {
	info, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("replace configuration: destination is not a regular file")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".miru-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if preserve && info != nil {
		if err = preserveOwner(tmp, info); err != nil {
			return fmt.Errorf("preserve configuration owner: %w", err)
		}
		mode := info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
		if err = tmp.Chmod(mode); err != nil {
			return fmt.Errorf("preserve configuration mode: %w", err)
		}
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if beforeCommit != nil {
		if err = beforeCommit(); err != nil {
			return err
		}
	}
	return os.Rename(tmp.Name(), path)
}
