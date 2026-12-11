# Proposal

## Why

Miru needs an explicit admin access policy and a preview that reads only the source the operator selected. Ship the access, provider safety, and source identity changes together for the `v1.0.1` roadmap so the new preview actions inherit the same request and data boundaries as other admin actions.

## What Changes

- MIR-004: Require a password by default, preserve explicit passwordless access including LAN with a visible risk warning, validate Host before routing, and require a trusted Origin for admin actions. Preserve the installer health contract.
- MIR-005: Keep cache operations inside the configured root, validate provider sources before write or reuse, enforce public preview URL policy throughout the fetch, and keep credentials out of read responses and diagnostics without losing them on edits.
- MIR-010: Select a catalog item by catalog and item ID, or a registered provider by its ID. Use local data only when its association with the selected source can be confirmed.
- **BREAKING (API)**: Catalog GET becomes snapshot-only; refresh and preview use POST. Existing clients must send a trusted Origin and stop treating displayed URLs as reusable credentials.
- **Compatibility**: Explicit `-no-auth` / `MIRU_NO_AUTH=1` and the installer selection remain supported, including on a LAN listener, with a visible warning. Existing authenticated LAN settings remain valid without a new environment variable; upgrades preserve the chosen access mode and settings.
- Out of scope: native TLS termination, CSRF token sessions, remote HTTP cache provenance storage, automatic cache migration/invalidation, manual provider updates, and preview pagination.

## Capabilities

### New Capabilities

- `admin-access`: Listener, request authorization, and read/action separation.
- `provider-source-safety`: URL and cache boundaries and write-only credentials.
- `ruleset-preview`: Adds source selection to the capability introduced by the unarchived `harden-mrs-decoding` delta; no published baseline exists yet and no decoder requirement changes.

### Modified Capabilities

None in the published spec tree.

## Impact

Touches startup, installer/service settings, catalog and preview API, provider validation and response mapping, cache operations, and the embedded browser client. MIR-004 has no upstream roadmap dependency. MIR-005 requires MIR-001; MIR-010 requires MIR-005. Reuse the MIR-003/007 partial-edit contract once integrated, and preserve the existing MIR-002 decoder contract. Full release acceptance remains subject to the roadmap's other `v1.0.1` gates.
