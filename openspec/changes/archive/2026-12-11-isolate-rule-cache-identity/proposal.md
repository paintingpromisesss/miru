## Why

MIR-021: updating an HTTP rule provider can reuse bytes downloaded for its previous URL, behavior, or format. A matching filename (or size) also makes a catalog item look cached or current when its source is unrelated.

## What Changes

- Rotate the configured path for an HTTP provider when its source identity changes, preserving its old cache for other consumers and rollback.
- Do not silently adopt pre-existing or reserved cache paths on new registrations.
- Determine registration/routing from the saved source and cache existence from its exact configured path. Report size differences separately; equal size does not establish a version match.

## Capabilities

### New Capabilities
- `rule-cache-identity`: transactional HTTP rule-provider cache identity and truthful catalog/installed status.

### Modified Capabilities
- None.

## Impact

Rule-provider edits/adds, catalog and installed responses, and their UI badges. No public credentials, new network requests, cache database, modifications to router services, or release automation.
