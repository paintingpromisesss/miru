## Why

MIR-020: a default catalog and its named equivalent can currently fetch separately with different proxy/token settings. A failed refresh should keep the last usable catalogue visible, not repeatedly contact upstream or silently show no entries.

## What Changes

- Reuse the canonical source, credentials, proxy and item identities through the default alias. Merge concurrent loads per source and pause retries briefly after an upstream failure.
- Preserve the last successful list and its timestamp when a refresh fails. Keep snapshot reads offline and show a useful error when no cache exists.
- Only reread catalog state after configuration edits if the catalog is actually open.

## Capabilities

### New Capabilities
- `resilient-catalog-cache`: per-source refresh coalescing, cooldown, and stale UI.

### Modified Capabilities

## Impact

Catalog construction, in-memory refresh behavior, catalog API and browser view. No persistent cache format, background timers, new credentials, or change in authorization.
