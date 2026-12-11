// Command miru-memcheck measures disposable Miru processes, never an installed
// service. Build it on a workstation and copy it to the Linux test device.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

type fixture struct {
	count int
	hash  string
}

func (f fixture) name() string { return fmt.Sprintf("domains-%d.mrs", f.count) }

var fixtures = []fixture{{44096, "d9e8ac4a4d917d3d1d9d1566559576c40bf0ede4210011bc3a694254f719901d"}, {73000, "5554e401ae7947f1282b9a5564cfcedcea3b9dd5c0bd713cbfc11cf543445141"}}

func prepareFixtures(src, dst string) error {
	for _, x := range fixtures {
		p := filepath.Join(src, x.name())
		s, err := os.Stat(p)
		if err != nil {
			return err
		}
		if !s.Mode().IsRegular() || s.Size() > 128<<10 {
			return fmt.Errorf("unexpected fixture: %s", x.name())
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != x.hash {
			return fmt.Errorf("fixture digest mismatch: %s", x.name())
		}
		if err := os.WriteFile(filepath.Join(dst, x.name()), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

type options struct {
	base, candidate, fixtures, out, limit string
	port                                  int
	short                                 bool
}
type report struct {
	output *bufio.Writer
	err    error
}

func (r *report) add(m map[string]any) {
	if r.err == nil {
		r.err = json.NewEncoder(r.output).Encode(m)
	}
}
func digest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func main() {
	var o options
	flag.StringVar(&o.base, "baseline", "", "trusted baseline Miru binary (unpacked, regular build)")
	flag.StringVar(&o.candidate, "candidate", "", "trusted candidate Miru binary (unpacked, regular build)")
	flag.StringVar(&o.fixtures, "fixtures", "", "directory containing both pinned MRS fixtures")
	flag.StringVar(&o.out, "out", "", "new JSONL report path; never overwritten")
	flag.StringVar(&o.limit, "gomemlimit", "", "identical optional Go runtime soft limit for both servers, e.g. 48MiB")
	flag.IntVar(&o.port, "port", 0, "unused loopback test port; 0 picks one automatically")
	flag.BoolVar(&o.short, "rehearsal", false, "short smoke run, not hardware acceptance")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, o); err != nil {
		fmt.Fprintln(os.Stderr, "miru-memcheck:", err)
		os.Exit(1)
	}
}
func run(ctx context.Context, o options) (runErr error) {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("Linux /proc is required")
	}
	if o.base == "" || o.candidate == "" || o.fixtures == "" || o.out == "" {
		return fmt.Errorf("supply -baseline, -candidate, -fixtures, and -out")
	}
	if o.port != 0 && (o.port < 1024 || o.port > 65535) {
		return fmt.Errorf("test port must be 0 or 1024..65535")
	}
	type executable struct{ label, path, hash string }
	bins := make([]executable, 0, 2)
	for i, p := range []string{o.base, o.candidate} {
		abs, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		fi, err := os.Stat(abs)
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() || fi.Mode().Perm()&0111 == 0 || strings.HasSuffix(abs, "-upx") {
			return fmt.Errorf("supply a regular executable, not an UPX variant")
		}
		h, err := digest(abs)
		if err != nil {
			return err
		}
		bins = append(bins, executable{[]string{"baseline", "candidate"}[i], abs, h})
	}
	if !o.short && bins[0].hash == bins[1].hash {
		return fmt.Errorf("use distinct baseline/candidate builds (or -rehearsal for a smoke test)")
	}
	work, err := os.MkdirTemp("", "miru-memory-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	rules := filepath.Join(work, "rules")
	if err = os.Mkdir(rules, 0700); err != nil {
		return err
	}
	if err = prepareFixtures(o.fixtures, rules); err != nil {
		return err
	}
	f, err := os.OpenFile(o.out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	r := report{output: bufio.NewWriter(f)}
	defer func() {
		if runErr != nil {
			r.add(map[string]any{"event": "incomplete", "error": runErr.Error()})
		}
		if e := r.output.Flush(); runErr == nil {
			runErr = e
		}
		if e := f.Close(); runErr == nil {
			runErr = e
		}
	}()
	hostInfo := func(path string) string { b, _ := os.ReadFile(path); return strings.TrimSpace(string(b)) }
	mem := ""
	for line := range strings.SplitSeq(hostInfo("/proc/meminfo"), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			mem = line
		}
	}
	osVersion := hostInfo("/etc/openwrt_version")
	cycles, settle := 5, time.Second
	if o.short {
		cycles, settle = 2, 75*time.Millisecond
	}
	r.add(map[string]any{"event": "protocol", "protocol": 1, "utc": time.Now().UTC(), "arch": runtime.GOARCH, "kernel": hostInfo("/proc/sys/kernel/osrelease"), "openwrt_version": osVersion, "device_memtotal": mem, "rehearsal": o.short, "tool_go": runtime.Version(), "gomemlimit": o.limit, "cycles_after_warmup": cycles, "settle_ms": settle.Milliseconds(), "sample_ms": samplePeriod.Milliseconds(), "baseline_sha256": bins[0].hash, "candidate_sha256": bins[1].hash})
	for _, fixture := range fixtures {
		for _, workers := range []int{1, 2} {
			delta := [2]int64{}
			for i, b := range bins {
				if err := ctx.Err(); err != nil {
					return err
				}
				evidence, err := measure(ctx, &r, work, b.path, b.label, fixture, workers, cycles, settle, o)
				if err != nil {
					return fmt.Errorf("%s %d domains concurrency %d: %w", b.label, fixture.count, workers, err)
				}
				delta[i] = evidence.PeakDelta
				if r.err != nil {
					return r.err
				}
				if err = r.output.Flush(); err != nil {
					return err
				}
			}
			row := map[string]any{"event": "comparison", "fixture": fixture.count, "concurrency": workers, "baseline_peak_anon_delta_kib": delta[0], "candidate_peak_anon_delta_kib": delta[1]}
			if delta[0] > 0 {
				row["reduction_percent"] = 100 * (1 - float64(delta[1])/float64(delta[0]))
			}
			r.add(row)
		}
	}
	r.add(map[string]any{"event": "complete", "hardware_acceptance": "manual; review platform, peaks, warmed cycles, and kernel OOM evidence"})
	return r.err
}
