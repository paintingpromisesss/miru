package catalog

import (
	"net/http"
	"testing"
	"time"
)

func TestNewSourcesSharesDefaultWithoutMergingDifferentRefs(t *testing.T) {
	names := []struct{ repo, ref, name string }{
		{"MetaCubeX/meta-rules-dat", "meta", "metacubex"},
		{"paintingpromisesss/tachyon-mihomo", "generated", "tachyon"},
		{"MetaCubeX/meta-rules-dat", "custom-ref", ""},
	}
	for _, tc := range names {
		def, named := NewSources(tc.repo, tc.ref, "fixture-token", time.Minute, "http://127.0.0.1:8123")
		if tc.name != "" && def != named[tc.name] {
			t.Fatalf("default %s/%s is not named %s", tc.repo, tc.ref, tc.name)
		}
		if tc.name == "" && (def == named["metacubex"] || def == named["tachyon"]) {
			t.Fatal("different ref incorrectly shares cache")
		}
		for _, c := range []*Catalog{def, named["metacubex"], named["tachyon"]} {
			tr := c.client.Transport.(*http.Transport)
			req, _ := http.NewRequest("GET", c.BaseURL(), nil)
			proxy, err := tr.Proxy(req)
			if err != nil || proxy == nil || proxy.String() != "http://127.0.0.1:8123" || c.token != "fixture-token" {
				t.Fatalf("inconsistent configuration for %s", c.repo)
			}
		}
	}
}
