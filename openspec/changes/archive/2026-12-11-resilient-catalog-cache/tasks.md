## 1. Source identity and refresh lifecycle

- [x] 1.1 Test and implement canonical factory and item identities for alias, named and custom sources.
- [x] 1.2 Test coalescing, waiter cancellation, failure cooldown and last-good retention using deterministic upstream fixtures; implement the per-source flight.

## 2. Catalog API and UI

- [x] 2.1 Return safe errors when no cache exists and preserve usable stale data, last-success time and retry metadata on failures.
- [x] 2.2 Show stale/error state and check active view before catalog rereads or deferred updates; exercise real browser UI against fixtures.

## 3. Verification

- [x] 3.1 Validate the OpenSpec change and run package, race and UI tests; document hardware/integration limits.
