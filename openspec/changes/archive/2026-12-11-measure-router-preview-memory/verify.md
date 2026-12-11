# MIR-019 verification: tooling ready; physical gate deferred

## Offline correctness

- Fresh temporary regeneration using `TestMemoryFixtureManifest` matched both committed files and `SHA256SUMS` byte-for-byte; `sha256sum -c SHA256SUMS` passed. The pinned fixtures contain 44,096 and 73,000 effective rules. The Go unit test also checks reproducibility in each normal test run.
- `go test -count=1 -cover ./...`, `go test -race -count=1 ./cmd/miru-memcheck ./internal/mrs`, `go vet ./cmd/miru-memcheck` and strict OpenSpec validation passed with Go 1.26.11. A stripped, static `linux/arm64` measurement tool was built using the documented command. Cross-compiling is not device execution.
- The offline installer tests under `/bin/sh` passed the settings/PTY and loopback selection suite and all simulated activation/rollback cases (15 systemd, 14 procd). The settings regression checks old `48MiB`, explicit `64MiB`, and explicit clearing. These shell fixtures do not replace either real service manager.

## Entry-point exercise (Linux/amd64, not router acceptance)

Ran the non-short protocol with `-gomemlimit 48MiB` against a baseline built from `daadeeb` (binary SHA-256 `8722552f7d4010cfc4a8adf7301b4ad8f64058ffebe95e8f355f8f9279cc50db`) and the MIR-018 candidate (binary SHA-256 `b903f78413eefc375e99b094ac2c1027d39f322e5257508251cb722f8e9c1bb8`). Both used normal authenticated HTTP preview and local fixtures only. There were 8 fresh processes, 5 measured cycles after each warmup, 428 memory samples, 8 validated series, 4 paired comparisons and a `complete` record. Reusing the report path returned nonzero without changing it.

- 44,096: baseline response 1,284,305 bytes vs. candidate 14,750 bytes (500 rows).
- 73,000: baseline response 2,126,150 bytes vs. candidate 14,752 bytes (500 rows).
- Individual and paired responses matched their own out-of-band validation hashes, including every row in the old responses. Raw benchmark files are machine-dependent and not checked into the repository.

## Remaining operator gate

Run `docs/router-memory.md` for real regular-build baseline/candidate binaries on the same physical ARM64/OpenWrt 256 MB test device. A workstation result **does not establish** 30% lower 44k peak-RssAnon increase, absence of OOM or a warm-cycle RSS plateau on that device. Review all three with saved raw runs and kernel/OOM evidence before marking the first MIR-019 roadmap checkbox complete. This verifier did not use any router, alter production services, sign a binary or publish a release.
