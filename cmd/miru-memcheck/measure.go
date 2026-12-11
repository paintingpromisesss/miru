package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const samplePeriod = 10 * time.Millisecond

type memory struct{ RSS, Anon int64 }

func parseMemory(s string) (memory, error) {
	m := memory{-1, -1}
	for line := range strings.SplitSeq(s, "\n") {
		var field *int64
		switch {
		case strings.HasPrefix(line, "VmRSS:"):
			field = &m.RSS
		case strings.HasPrefix(line, "RssAnon:"):
			field = &m.Anon
		default:
			continue
		}
		v := strings.Fields(line)
		if len(v) != 3 || v[2] != "kB" {
			return memory{}, fmt.Errorf("unexpected /proc units")
		}
		n, err := strconv.ParseInt(v[1], 10, 64)
		if err != nil || n < 0 {
			return memory{}, fmt.Errorf("invalid /proc memory sample")
		}
		*field = n
	}
	if m.RSS < 0 || m.Anon < 0 {
		return memory{}, fmt.Errorf("VmRSS/RssAnon unavailable in /proc")
	}
	return m, nil
}

type measured struct{ PeakDelta int64 }

func measure(ctx context.Context, r *report, work, binary, role string, f fixture, workers, cycles int, settle time.Duration, o options) (measured, error) {
	p, err := start(ctx, work, binary, f, o)
	if err != nil {
		return measured{}, err
	}
	defer p.stop()
	p.requirePaged = role == "candidate" && !o.short
	started := time.Now()
	path := fmt.Sprintf("/proc/%d/status", p.cmd.Process.Pid)
	tag := func(event string) map[string]any {
		return map[string]any{"event": event, "role": role, "fixture": f.count, "concurrency": workers}
	}
	record := func(phase string, cycle int) (memory, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return memory{}, err
		}
		m, err := parseMemory(string(data))
		if err != nil {
			return memory{}, err
		}
		row := tag("sample")
		row["phase"] = phase
		row["cycle"] = cycle
		row["elapsed_ms"] = time.Since(started).Milliseconds()
		row["vmrss_kib"] = m.RSS
		row["rssanon_kib"] = m.Anon
		r.add(row)
		return m, r.err
	}
	waitIdle := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.done:
			return fmt.Errorf("measured process exited")
		case <-time.After(settle):
			return nil
		}
	}
	meta := tag("process")
	meta["pid"] = p.cmd.Process.Pid
	meta["health_version"] = p.version
	meta["fixture_sha256"] = f.hash
	r.add(meta)
	if err = waitIdle(); err != nil {
		return measured{}, err
	}
	before, err := record("before", -1)
	if err != nil {
		return measured{}, err
	}
	peak := before.Anon
	var postRSS, postAnon []int64
	var response bodyID
	for cycle := 0; cycle <= cycles; cycle++ {
		// Cycle zero warms up; keep it in the peak (cold path matters) but do
		// not use its idle value as evidence that the warmed working set grows.
		results := make(chan struct {
			id  bodyID
			err error
		}, workers)
		for range workers {
			go func() {
				id, err := p.preview(ctx, false, f)
				results <- struct {
					id  bodyID
					err error
				}{id, err}
			}()
		}
		tick := time.NewTicker(samplePeriod)
		sample := func() error { m, e := record("during", cycle); peak = max(peak, m.Anon); return e }
		if err := sample(); err != nil {
			tick.Stop()
			return measured{}, err
		}
		for remaining := workers; remaining > 0; {
			select {
			case <-ctx.Done():
				tick.Stop()
				return measured{}, ctx.Err()
			case <-p.done:
				tick.Stop()
				return measured{}, fmt.Errorf("measured process exited")
			case <-tick.C:
				if err := sample(); err != nil {
					tick.Stop()
					return measured{}, err
				}
			case res := <-results:
				if res.err != nil {
					tick.Stop()
					return measured{}, res.err
				}
				if response.hash == "" {
					response = res.id
				} else if response != res.id {
					tick.Stop()
					return measured{}, fmt.Errorf("preview body changed during the fixed-fixture series")
				}
				remaining--
			}
		}
		tick.Stop()
		m, err := record("end-request", cycle)
		if err != nil {
			return measured{}, err
		}
		peak = max(peak, m.Anon)
		if err = waitIdle(); err != nil {
			return measured{}, err
		}
		m, err = record("after-settle", cycle)
		if err != nil {
			return measured{}, err
		}
		peak = max(peak, m.Anon)
		if cycle > 0 {
			postRSS = append(postRSS, m.RSS)
			postAnon = append(postAnon, m.Anon)
		}
	}
	id, err := p.preview(ctx, true, f)
	if err != nil {
		return measured{}, fmt.Errorf("untimed content check: %w", err)
	}
	if id != response {
		return measured{}, fmt.Errorf("measured responses differ from validated content")
	}
	summary := tag("series")
	summary["before_rssanon_kib"] = before.Anon
	summary["peak_rssanon_kib"] = peak
	summary["warm_post_vmrss_kib"] = postRSS
	summary["warm_post_rssanon_kib"] = postAnon
	summary["response_bytes"] = id.length
	summary["response_sha256"] = id.hash
	r.add(summary)
	return measured{peak - before.Anon}, r.err
}
