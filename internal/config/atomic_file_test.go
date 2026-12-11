//go:build unix

package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndRestorePreserveMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	old := []byte("rules: []\n")
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	editor, err := NewYAMLEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := editor.AddRuleRaw("MATCH,DIRECT", -1); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Fatalf("got mode %04o; want %04o", info.Mode().Perm(), want)
		}
	}
	t.Run("save", func(t *testing.T) {
		if err := editor.Save(); err != nil {
			t.Fatal(err)
		}
		check(t, 0640)
	})
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	t.Run("restore", func(t *testing.T) {
		if err := editor.Restore(old); err != nil {
			t.Fatal(err)
		}
		check(t, 0640)
	})
}

func TestBackupPrecedesConditionalPublication(t *testing.T) {
	dir := t.TempDir()
	path, backup := filepath.Join(dir, "config.yaml"), filepath.Join(dir, "config.yaml.miru.bak")
	old, candidate := []byte("rules: [old]\n"), []byte("rules: [candidate]\n")
	if err := os.WriteFile(path, old, 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("existing backup"), 0644); err != nil {
		t.Fatal(err)
	}
	fault := errors.New("injected failure after backup")
	err := AtomicBytesIf(path, candidate, func() error {
		if err := WritePrivateBackup(backup, old); err != nil {
			return err
		}
		return fault
	})
	if !errors.Is(err, fault) {
		t.Fatalf("got %v; want injected failure", err)
	}
	for _, name := range []string{path, backup} {
		got, err := os.ReadFile(name)
		if err != nil || string(got) != string(old) {
			t.Fatalf("%s = %q, %v; want old bytes", name, got, err)
		}
	}
	if info, err := os.Stat(backup); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("backup lost private mode: %v, %v", info, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatalf("staging leaked: %v, %v", files, err)
	}
}
