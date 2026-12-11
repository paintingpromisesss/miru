package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Optional actual controller and runNikkiHot integration, no UCI/nft/init or production service.
func TestMiruHotPathRealLoopbackCore(t *testing.T) {
	core := os.Getenv("MIRU_TEST_MIHOMO")
	if core == "" || runtime.GOOS != "linux" {
		t.Skip("requires Linux and explicitly supplied trusted MIRU_TEST_MIHOMO")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(nonce[:])
	origin := "http://" + addr
	base := fmt.Sprintf("allow-lan: false\nmode: rule\nexternal-controller: %s\nsecret: %s\ndns: { enable: false }\ntun: { enable: false }\ngeo-auto-update: false\nlog-level: error\n", addr, key)
	old := []byte(base + "rules: [\"MATCH,DIRECT\"]\n")
	next := []byte(base + "rules: [\"DOMAIN,fixture.invalid,REJECT\",\"MATCH,DIRECT\"]\n")
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, core, "-d", dir, "-f", path)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	observe := func(context.Context) (nikkiRuntimeStamp, error) {
		raw, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", cmd.Process.Pid))
		if e != nil {
			return nikkiRuntimeStamp{}, e
		}
		i := strings.LastIndex(string(raw), ") ")
		if i < 0 {
			return nikkiRuntimeStamp{}, fmt.Errorf("bad process stat")
		}
		cols := strings.Fields(string(raw[i+2:]))
		if len(cols) <= 19 {
			return nikkiRuntimeStamp{}, fmt.Errorf("bad process fields")
		}
		return nikkiRuntimeStamp{pid: cmd.Process.Pid, started: cols[19]}, nil
	}
	before, err := observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{effectivePath: path, mihomoAPI: origin, mihomoSecret: key, httpClient: &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}}
	conn := controllerConnection{origin: origin, secret: key}
	ctx = context.WithValue(ctx, connectionCtxKey{}, conn)
	av, err := parseRoutingView(old, "standalone")
	if err != nil {
		t.Fatal(err)
	}
	bv, err := parseRoutingView(next, "standalone")
	if err != nil {
		t.Fatal(err)
	}
	for !s.activeMatches(ctx, av, av, av, true) {
		select {
		case <-ctx.Done():
			t.Fatal("initial active route not witnessed")
		case <-time.After(25 * time.Millisecond):
		}
	}
	method, reason, err := classifyNikkiApply(old, next)
	if err != nil || method != "nikki_hot_reload" {
		t.Fatal("wrong strategy", method, reason, err)
	}
	plan := &nikkiApplyPlan{candidate: nikkiCandidate{previous: old, next: next}, method: method, reason: reason, observe: observe}
	if err := s.runNikkiHot(ctx, plan, conn, av, bv, nil, before); err != nil {
		t.Fatal(err)
	}
	if !plan.runtimeTouched || plan.fallback || !s.activeMatches(ctx, av, bv, bv, true) {
		t.Fatal("failed to witness candidate in core")
	}
	if err := verifyCurrentFile(path, next); err != nil {
		t.Fatal(err)
	}
	t.Logf("classified hot; atomically published reload, core's active routes verified, same PID/generation %d/%s", before.pid, before.started)
}
