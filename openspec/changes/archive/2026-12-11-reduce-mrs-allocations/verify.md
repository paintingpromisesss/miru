# MIR-017 verification

## Completeness and correctness

- `TestLargeDomainCompatibility` independently generates 44,096 and 73,000 effective rules, including UTF-8 labels and explicit suffixes with their redundant exact leaf. All names, order and header counts matched on both raw and zstd input; the same test passed on baseline `daadeeb`.
- `TestLargeIPCompatibility` checks all 73,000 prefixes from 36,500 disjoint IP ranges. The existing offline IPv4/IPv6 golden fixture still passes.
- `TestVisitMRS` covers deterministic sequences, a nil visitor (validate/count), retained strings, callback error and cancellation. The visitor returns actual emitted count; full `DecodeMRS` retains header count and sorted domain output for compatibility.
- Wire input/window and expanded rule/text budgets are separate. Table lengths must fit the actual buffer before indexing; trie walking and emission use fixed-depth buffers. Tests cover oversized raw/compressed data, incomplete tables, existing damaged/truncated fixtures, and the precise expanded budget boundaries.
- Normal suite: `go test -count=1 -cover ./...` passed. `go test -race -count=1 ./internal/mrs`, `go vet ./internal/mrs` and strict OpenSpec validation passed.

## Same-host benchmark

Linux/amd64, Intel Xeon Platinum 8573C, Go 1.26.11, GOMAXPROCS=2. Five interleaved before/after runs on CPUs 6,7, 8 measured decodes per sample. Medians; wall time is indicative on this shared host.

| Fixture | Base ns/op | New ns/op | Base B/op | New B/op | Base allocs/op | New allocs/op |
|---|---:|---:|---:|---:|---:|---:|
| 44,096 domain rules, raw | 41,906,258 | 23,103,498 | 6,450,998 | 2,211,902 | 63,876 | 78 |
| Same content, zstd | 40,817,786 | 23,647,339 | 7,391,976 | 4,138,936 | 63,903 | 112 |

Raw bytes/op fell 65.7%, compressed 44.0%; allocations fell by more than 500× in both cases. Both meet the MIR-017 targets. Run on a clean baseline checkout with **only** `internal/mrs/large_fixture_test.go` copied in, then on the candidate: `GOMAXPROCS=2 go test ./internal/mrs -run '^$' -bench '^BenchmarkDecode44096$' -benchmem -count=5 -benchtime=8x`. Fixture creation and compression are outside timed loops.

## Coherence and external spot checks

The materializer keeps one slice of accepted rules, with small bounded slabs for string backing; callback traversal does not retain those strings. Stable encoded-domain order is deliberate for callback traversal and distinct from lexicographic full decode. No HTTP or persistence changes are part of MIR-017.

As an additional local comparison (not required by offline CI), complete newline-terminated outputs from base and candidate had identical SHA-256 on five [upstream files at commit 8600f493](https://github.com/MetaCubeX/meta-rules-dat/tree/8600f4938937951c63ab77764e067cc0254ba858/geo): domain `category-ads-all` (917 rows), `geolocation-!cn` (27,260), `geolocation-cn` (5,573), `google` (1,053), and IP `telegram` (12). For example `google` declared 1,079, but emitted 1,053; both implementations produced `f84d3cd759fd70511ca85ac6ccfaed2d72aded3401dd1dcbbdbdf31c48b77579`.

No hardware RSS or v1.1 release acceptance is claimed here; MIR-019 measures the service, not Go benchmark allocations.
