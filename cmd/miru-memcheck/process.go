package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type process struct {
	requirePaged           bool
	cmd                    *exec.Cmd
	done                   chan struct{}
	url, password, version string
	client                 *http.Client
}

func start(ctx context.Context, work, binary string, fixture fixture, o options) (*process, error) {
	// Probe the requested loopback port before launch. The child's fresh random
	// credential and its live PID are both checked; a different server cannot
	// silently stand in for the one under measurement.
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", o.port))
	if err != nil {
		return nil, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return nil, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	cfg := filepath.Join(work, "config.yaml")
	yaml := fmt.Sprintf("rule-providers:\n  bench:\n    type: file\n    behavior: domain\n    format: mrs\n    path: ./rules/%s\nrules:\n  - MATCH,DIRECT\n", fixture.name())
	if err := os.WriteFile(cfg, []byte(yaml), 0600); err != nil {
		return nil, err
	}
	var pw [24]byte
	if _, err := rand.Read(pw[:]); err != nil {
		return nil, err
	}
	p := process{done: make(chan struct{}), url: "http://" + addr, password: hex.EncodeToString(pw[:]), client: &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{Proxy: nil, MaxConnsPerHost: 2}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	p.cmd = exec.CommandContext(ctx, binary, "-mode", "standalone", "-config", cfg, "-rules-dir", filepath.Join(work, "rules"), "-bind", "127.0.0.1", "-port", fmt.Sprint(port), "-github-proxy", "none", "-mihomo-api", "http://127.0.0.1:1")
	// No ambient proxy, admin secret, catalog token, GODEBUG or no-auth setting.
	p.cmd.Dir = work
	p.cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + work, "MIRU_PASSWORD=" + p.password}
	if o.limit != "" {
		p.cmd.Env = append(p.cmd.Env, "GOMEMLIMIT="+o.limit)
	}
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	go func() { _ = p.cmd.Wait(); close(p.done) }()
	ready, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	for {
		select {
		case <-ready.Done():
			p.stop()
			return nil, fmt.Errorf("readiness: %w", ready.Err())
		case <-p.done:
			p.stop()
			return nil, fmt.Errorf("child exited before becoming ready; check binary/platform and GOMEMLIMIT")
		default:
		}
		req, _ := http.NewRequestWithContext(ready, "GET", p.url+"/healthz", nil)
		if resp, err := p.client.Do(req); err == nil {
			b, readErr := io.ReadAll(io.LimitReader(resp.Body, 257))
			resp.Body.Close()
			if resp.StatusCode == 200 && readErr == nil && len(b) <= 256 && strings.HasPrefix(string(b), "miru ") {
				p.version = strings.TrimSpace(string(b))
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", p.url+"/api/local", nil)
	resp, err := p.client.Do(req)
	if err != nil {
		p.stop()
		return nil, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		p.stop()
		return nil, fmt.Errorf("expected 401 without test credentials, got %d", resp.StatusCode)
	}
	return &p, nil
}
func (p *process) stop() {
	select {
	case <-p.done:
	default:
		_ = p.cmd.Process.Kill()
		<-p.done
	}
	p.client.CloseIdleConnections()
}

type bodyID struct {
	hash   string
	length int64
}

func (p *process) preview(ctx context.Context, check bool, f fixture) (bodyID, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", p.url+"/api/rules/preview", strings.NewReader(`{"provider":"bench"}`))
	if err != nil {
		return bodyID{}, err
	}
	req.SetBasicAuth("miru", p.password)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", p.url)
	resp, err := p.client.Do(req)
	if err != nil {
		return bodyID{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return bodyID{}, fmt.Errorf("preview HTTP %d", resp.StatusCode)
	}
	// Consume the entire body without buffering a legacy full-size result.
	// For measured requests, hash only; stream JSON validation is untimed.
	const maxBody = 8 << 20
	limit := &io.LimitedReader{R: resp.Body, N: maxBody + 1}
	h := sha256.New()
	reader := io.TeeReader(limit, h)
	if check {
		if err := validatePreview(reader, f, p.requirePaged); err != nil {
			return bodyID{}, err
		}
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return bodyID{}, err
	}
	n := maxBody + 1 - limit.N
	if n == 0 || n > maxBody {
		return bodyID{}, fmt.Errorf("empty or oversized preview")
	}
	return bodyID{fmt.Sprintf("%x", h.Sum(nil)), n}, nil
}

// validatePreview reads at most a single rule value at a time; it does not
// build the response's []string slice in the (also memory-constrained) client.
func validatePreview(r io.Reader, f fixture, requirePaged bool) error {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return fmt.Errorf("invalid preview object")
	}
	var name, source, kind, version string
	var count, rows int
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		switch key {
		case "name":
			err = dec.Decode(&name)
		case "source":
			err = dec.Decode(&source)
		case "type":
			err = dec.Decode(&kind)
		case "count":
			err = dec.Decode(&count)
		case "version":
			err = dec.Decode(&version)
		case "rules":
			tok, err = dec.Token()
			if err != nil || tok != json.Delim('[') {
				return fmt.Errorf("invalid rules")
			}
			for dec.More() {
				var s string
				if err = dec.Decode(&s); err != nil {
					return err
				}
				if s == "" {
					return fmt.Errorf("empty rule")
				}
				rows++
			}
			_, err = dec.Token()
		default:
			var ignored json.RawMessage
			err = dec.Decode(&ignored)
		}
		if err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("trailing preview data")
	}
	if requirePaged && version == "" {
		return fmt.Errorf("candidate returned a legacy full-list response, not the versioned first page")
	}
	expected := f.count
	if version != "" {
		b, e := hex.DecodeString(version)
		if e != nil || len(b) != 32 {
			return fmt.Errorf("invalid preview version")
		}
		expected = min(500, expected)
	}
	if name != "bench" || source != "local" || kind != "domain" || count != f.count || rows != expected {
		return fmt.Errorf("unexpected preview: type=%s count=%d rows=%d, expected domain/%d/%d", kind, count, rows, f.count, expected)
	}
	return nil
}
