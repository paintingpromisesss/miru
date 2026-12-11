## Why

MIR-031 makes a failed configuration operation diagnosable without inspecting private configs, provider URLs or ad-hoc router logs. A confirmation error must identify its first failing stage even if a fallback later succeeds or recovery itself fails.

## What Changes

- Give each apply operation a random ID, a keyed revision and a bounded in-memory timeline shared by the admin UI and structured logs.
- Record selected method/reason, durations, provider readiness and independent fallback/recovery outcomes using a fixed vocabulary.
- Cover UCI conflict, invalid runtime candidate, controller loss, late providers, restart fallback and unsuccessful rollback with deterministic fixtures; leave device acceptance deferred.

## Capabilities

### New Capabilities
- `apply-diagnostics`: safe, correlated and bounded operation-level evidence.

### Modified Capabilities
None.

## Impact

Apply, manual reload and provider-update operation boundaries; new authenticated read-only diagnostic endpoint and UI. No external logging service, raw errors or config content.
