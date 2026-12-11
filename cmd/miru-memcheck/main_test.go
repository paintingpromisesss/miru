package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemoryStatusRequiresBothValues(t *testing.T) {
	v, err := parseMemory("VmRSS:\t123 kB\nRssAnon: 99 kB\n")
	if err != nil || v.RSS != 123 || v.Anon != 99 {
		t.Fatalf("%+v %v", v, err)
	}
	for _, s := range []string{"VmRSS: 123 kB", "VmRSS: 123 MB\nRssAnon: 1 kB\n", "RssAnon: 36 kB\nVmRSS: -1 kB\n"} {
		if _, err := parseMemory(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}
func TestFixtureCopy(t *testing.T) {
	dir := t.TempDir()
	if err := prepareFixtures(filepath.Join("..", "..", "internal", "mrs", "testdata", "memory"), dir); err != nil {
		t.Fatal(err)
	}
	if err := prepareFixtures(dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fixtures[0].name()), []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareFixtures(dir, t.TempDir()); err == nil {
		t.Fatal("unapproved fixture accepted")
	}
}
func TestResponseValidation(t *testing.T) {
	f := fixture{count: 3}
	for _, json := range []string{
		`{"rules":["a","b","c"],"name":"bench","count":3,"source":"local","type":"domain"}`,
		`{"name":"bench","source":"local","type":"domain","count":3,"version":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","rules":["a","b","c"]}`,
	} {
		if err := validatePreview(strings.NewReader(json), f, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, json := range []string{`{"rules":[3],"name":"bench","count":3,"source":"local","type":"domain"}`, `{"rules":["a"],"name":"bench","count":3,"source":"local","type":"domain"}`, `{"error":"unknown provider"}`} {
		if err := validatePreview(strings.NewReader(json), f, false); err == nil {
			t.Fatal("accepted invalid preview")
		}
	}
}

func TestHardwareCandidateRequiresFirstPage(t *testing.T) {
	response := `{"rules":["a"],"name":"bench","count":1,"source":"local","type":"domain"}`
	if validatePreview(strings.NewReader(response), fixture{count: 1}, true) == nil {
		t.Fatal("unpaged candidate accepted")
	}
}
