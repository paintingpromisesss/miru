## Why

Changes to routing and rule providers should not disrupt active connections when the current Nikki profile can be safely hot-reloaded.

## What Changes

- Choose hot-reload only for allowlisted effective differences; network changes use the normal restart.
- Apply the validated runtime candidate and verify live routing, affected providers, process and firewall identity.
- Attempt at most one checked restart fallback. Restore both the editable source and runtime profile after failure when they are still owned by the transaction.

## Capabilities

### New Capabilities
- `nikki-hot-apply`: conservative hot-reload, fallback and recovery.

### Modified Capabilities

## Impact

MIR-030. Changes the Nikki mutation pipeline without changing standalone behavior or automatically publishing a release.
