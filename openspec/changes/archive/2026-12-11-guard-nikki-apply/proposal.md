# Proposal

## Why

Catalog and preview currently hold the configuration mutex while waiting for external data, blocking Mihomo status polling. MIR-013 also requires rejecting incompatible Nikki settings before writing and distinguishing controller acknowledgment from confirmed apply.

## What Changes

- Release configuration locks after collecting the catalog or preview inputs, before cache or network I/O, ruleset decoding, or response writing. Cancel request-owned work when the caller disconnects.
- Check Nikki's effective UCI settings before configuration mutations or manual restart. Reject `core_only`, disabled mixin file content, and enabled UCI rule generation that replaces mixin rules.
- Require bounded readiness confirmation for affected providers after reload or restart. An unconfirmed apply uses the existing error and mutation recovery flow, not the UI's applied-success path. Controller liveness and saved routing remain distinct from apply success.
- Leave route methods, authorization, and source identity to `secure-admin-and-preview`, which proposes POST for catalog refresh and preview. Do not introduce shared configuration snapshots, transactional publishing, revisions, or v1.1 service verification.

## Capabilities

### New Capabilities

- `catalog-and-preview-responsiveness`: Configuration lock boundaries and cancellation for catalog and ruleset preview operations.
- `config-apply`: Nikki preflight and truthful results for configuration apply and manual reload.

### Modified Capabilities

None in the published spec tree.

## Impact

`internal/server` routing, catalog, preview, configuration guard and Mihomo integration; `internal/catalog` fetch paths; existing browser mutation and reload feedback. No new dependency or configuration option. Clients that previously received success from a reload acknowledgment alone may now receive an unconfirmed-apply error.
