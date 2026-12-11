package mrs

import (
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

var memoryFixtureDir = flag.String("miru-memory-fixture-dir", "", "reproduce benchmark fixtures in an empty directory")

func TestMemoryFixtureManifest(t *testing.T) {
	var manifest bytes.Buffer
	out := *memoryFixtureDir
	if out != "" {
		files, err := os.ReadDir(out)
		if err != nil || len(files) != 0 {
			t.Fatalf("expected an existing empty fixture directory: %v", err)
		}
	}
	for _, n := range []int{44096, 73000} {
		raw, _ := makeDomainFixture(n)
		data := compressedFixture(t, raw)
		name := fmt.Sprintf("domains-%d.mrs", n)
		fmt.Fprintf(&manifest, "%x  %s\n", sha256.Sum256(data), name)
		if out != "" {
			if err := os.WriteFile(filepath.Join(out, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		} else {
			existing, err := os.ReadFile(filepath.Join("testdata/memory", name))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, existing) {
				t.Fatalf("pinned fixture differs: %s", name)
			}
		}
	}
	if out != "" {
		if err := os.WriteFile(filepath.Join(out, "SHA256SUMS"), manifest.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	saved, err := os.ReadFile("testdata/memory/SHA256SUMS")
	if err != nil || !bytes.Equal(saved, manifest.Bytes()) {
		t.Fatal("pinned fixture manifest differs", err)
	}
}
