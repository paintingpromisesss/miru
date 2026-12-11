# Proposal

## Why

Read requests reparse unchanged YAML and share mutable editor state with writes. MIR-014 needs a consistent read view without holding the writer during slow HTTP work and predictable CPU/memory use when a browser sends concurrent previews.

## What Changes

- Publish immutable read snapshots, refresh on external config changes, and use only already published controller settings for status polls.
- Bound incoming bodies, upstream requests, listener timeouts and concurrent previews. Reject oversized bodies and trailing JSON before a mutation can stage a change.
- Complete committed apply and recovery under their own deadlines, independent of the requesting browser.

## Capabilities

### New Capabilities
- `configuration-snapshots`: visibility of coherent configuration generations to readers and status polling.
- `request-limits`: API input, preview concurrency and transaction deadline semantics.

### Modified Capabilities
None; existing catalog/preview responsiveness requirements continue to apply.

## Impact

Server read endpoints, HTTP listener and transaction guard. New optional preview concurrency setting. No version bump, release gate, hardware access or change to routing policy.
