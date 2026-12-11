## Why

MIR-017: a single router preview currently allocates two whole domain lists, constructs temporary search keys and reads bitmap words individually. Preparing for bounded previews requires a way to iterate rules without retaining them all.

## What Changes

- Read MRS tables in bulk with bounded decompression and traversal.
- Keep existing decoded domain ordering and suffix semantics; expose deterministic callback iteration without a second list.
- Compare the current implementation with the baseline using the same offline 44,096-domain fixture, and check compatibility on a second large fixture plus IP ranges.

## Capabilities

### New Capabilities

### Modified Capabilities

- `ruleset-preview`: bounded, allocation-conscious traversal of raw and zstd MRS.

## Impact

Only the internal MRS decoder and its tests. No HTTP, on-disk, router or release changes.
