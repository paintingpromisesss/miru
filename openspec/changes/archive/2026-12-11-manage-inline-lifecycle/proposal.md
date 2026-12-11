## Why

MIR-025 stores inline providers but the operator cannot complete their lifecycle in Lists. Preview currently assumes the source is a URL or cache file. Removing just the provider can leave its direct route behind.

## What Changes

- Create and edit an ordered classical payload and optional route from Lists. Show line diagnostics and stale-revision feedback.
- Apply payload and route edits in one transaction. Disable removes the direct routes and their managed QUIC without removing the provider. Delete removes both; unrelated route references are not rewritten.
- Preview and export directly from the published in-memory payload, using the existing paging and source version contract.

## Capabilities

### New Capabilities
- `inline-rulesets`: user-facing lifecycle and atomic routing of inline providers (complements `store-inline-rulesets`).

### Modified Capabilities
- None.

## Impact

Existing revisioned `/api/inline-rulesets`, selector preview, and Lists. No separate cache, extra storage, new URL selector or router deployment.
