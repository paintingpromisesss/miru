## Why

MIR-023 fixes a mismatch: a provider name can identify several top-level RULE-SET rows. The old editor displayed one row's target and rewrote the first match. Domain and route forms must also remain usable without Nikki-specific names.

## What Changes

- Select an exact source row in the Routes, Installed and catalog editing flows; independently choose a destination position.
- **BREAKING**: name-only requests targeting multiple routes now fail instead of guessing. A unique legacy route remains editable.
- Toggle no-resolve on any RULE-SET (including classical) without normalizing unrelated options. Expose IPv6 CIDR and GEOSITE filters; validate the domain form before submission.

## Capabilities

### New Capabilities
None.

### Modified Capabilities
- `routing-integrity`: exact ruleset editing, preserved parameters, route filters and valid domain form defaults.

## Impact

Extends PUT /api/rules and the existing YAML scalar editor. Reuses MIR-015 revision and expected-row headers, existing apply and QUIC reconciliation. No dependencies, controller changes, or router writes outside the existing transaction.
