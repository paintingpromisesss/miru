package catalog

import (
	"os"
	"testing"
	"time"
)

func TestCatalogLiveFetch(t *testing.T) {
	if testing.Short() || os.Getenv("MIRU_LIVE_TESTS") != "1" {
		t.Skip("set MIRU_LIVE_TESTS=1 to run this live upstream test")
	}

	cat := NewCatalog("MetaCubeX/meta-rules-dat", "meta", "", 1*time.Hour, "")
	files, err := cat.fetchTree(t.Context())
	if err != nil {
		t.Fatalf("catalog fetch failed: %v", err)
	}

	if len(files) == 0 {
		t.Fatalf("expected files from catalog, got 0")
	}

	foundGoogle := false
	foundYoutube := false
	for _, f := range files {
		if f.Name == "google" {
			foundGoogle = true
		}
		if f.Name == "youtube" {
			foundYoutube = true
		}
	}

	if !foundGoogle {
		t.Errorf("expected to find 'google' in catalog, but not found among %d rules", len(files))
	}
	if !foundYoutube {
		t.Errorf("expected to find 'youtube' in catalog, but not found among %d rules", len(files))
	}
	t.Logf("Successfully fetched %d rulesets (found google: %v, youtube: %v)", len(files), foundGoogle, foundYoutube)
}
