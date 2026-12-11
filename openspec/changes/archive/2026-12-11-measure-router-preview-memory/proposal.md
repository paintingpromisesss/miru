## Why

MIR-019 asks whether an ordinary Miru binary fits a 256 MB ARM64 router while people use the actual preview UI/API. Benchmarks of a Go function on a workstation cannot answer that question. Provide an offline, reproducible comparison the operator can run on a spare device after the candidate is ready.

## What Changes

- Supply deterministic pinned 44,096- and 73,000-domain fixtures and a fixture reproduction procedure.
- Add a small Linux-only bench client that starts test copies of baseline/candidate on loopback with an ephemeral password, measures their own process status during real preview requests, and records the before/during/after samples. No production service, controller, Internet source, or configuration is used.
- Document the comparison, trend/OOM caveats, normal-vs-UPX trade-off and soft Go memory limit for both service managers.

## Capabilities

### New Capabilities
- `router-memory-acceptance`: reproducible offline memory measurement and operator controls.

### Modified Capabilities

## Impact

Developer tooling, fixed test data and operator documentation. No runtime GC calls, persistent service edits or changed default memory limit.
