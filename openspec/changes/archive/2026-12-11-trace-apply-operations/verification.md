# MIR-031 verification — 2026-12-11

## Verified in software

- Go **1.26.12**, Linux/amd64: `go vet ./...`, `go test -race -cover ./... -count=1`, `git diff --check` and strict whole-tree OpenSpec validation passed.
- Real request paths with synthetic UCI, loopback HTTP controllers and temporary files distinguish preflight conflict, invalid YAML, unavailable controller, a 204 with unready providers, successful fallback after a failed hot request, and restore with unsuccessful recovery. Assertions check the *first* failure and both final and recovery outcomes. A manual HTTP provider update has its own ID and cannot leak its selector or controller credential into diagnostics.
- The same operation ID appears in response headers, retained JSON and structured logs. Tests cover an absent latest record, distinct consecutive IDs, concurrent reads/writes, 16-operation eviction, a 32-event limit, opaque revision and allowlisting even when strings supplied to the trace API resemble secrets.
- The combined Playwright suite (`node web/browser-smoke.cjs`) passed with the real compiled stylesheet. After provider failure followed by a successful liveness poll, opening **Apply details** displayed the original operation, first failure and stage durations. The 320px layout and concurrent provider interactions also passed.
- Deployment acceptance on physical systemd/OpenWrt (including PID, firewall continuity and retained live traffic) remains a separate post-v1.3.0 exercise. No user router, signed-in service, release tag or publication was touched by these checks.

To inspect a run or match sanitized logs, see `docs/apply-diagnostics.md`.
