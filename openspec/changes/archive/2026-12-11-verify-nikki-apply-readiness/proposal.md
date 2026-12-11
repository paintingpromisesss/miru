## Why

MIR-016 closes the gap between a saved file, a restart acknowledgement and a usable router. A stale controller address, a rule left behind after deletion, or missing firewall hooks must not be reported as a successful apply.

## What Changes

- Validate the startup inputs before either serving requests or reporting a successful configuration check.
- Discover the address and credentials from the same current Nikki run profile; manual reload uses the current editable file.
- Confirm routing changes, generated group and provider definitions, required nftables state and provider readiness; distinguish these outcomes in the UI and retain a separate recovery result.
- Add deterministic readiness fixtures; reserve real standalone/systemd and OpenWrt acceptance for the post-v1.3.0 hardware pass.

## Capabilities

### New Capabilities
None.

### Modified Capabilities
- `config-apply`: startup validation, runtime controller discovery and positive confirmation for changed and removed routing state.

## Impact

CLI startup, server controller access and transaction verification, user-visible apply status, tests and operator documentation. No change to a running device or replacement of Nikki's restart in this milestone.
