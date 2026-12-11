## Why

Mihomo interprets an omitted rule-provider format as YAML. Miru historically projected MRS for old config entries, so the registered source, cache and manual refresh could disagree. This is a compatibility correction after the v1.2 software checkpoint; do not rewrite its archive.

## What Changes

Use the pinned engine's existing-provider default when reading config and matching identity. Do not change the default *explicitly written* to a new Miru rule provider.

## Capabilities

### New Capabilities
- None.

### Modified Capabilities
- `provider-refresh`: match the format of a legacy HTTP provider consistently across catalog, registration, cache and controller evidence.

## Impact

Read projection, exact-source cache identity and add/edit compatibility. No migration, deletion, restart, or change to inline payload semantics.
