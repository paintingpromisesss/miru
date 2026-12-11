## Context

The writer owns one editable revision. A separate Nikki candidate builder reproduces the active profile before validating new bytes. The restart readiness path already verifies effective config, core routing, provider status and firewall rules.

## Goals / Non-Goals

Hot-reload routing-only differences without changing the engine process or touching nftables. Keep restarts for network and unsupported changes. Do not silently overwrite an intervening external change.

## Decisions

- Compare parsed effective YAML, not raw diffs. The explicit allowlist is rules, proxy groups and rule/proxy-provider definitions. Unknown sections choose restart.
- For hot-reload, require a local controller, inspect running PID identity and the Nikki nft topology, publish the candidate with a source check, and submit one force=false request. Confirm runtime/readback before success.
- A failed hot attempt can use the existing bounded restart readiness path once. Recovery restores only an unchanged or semantically known effective revision and checks reapply of the previous editable configuration.
- Process continuity and an active connection on OpenWrt remain a separate post-v1.3.0 test, alongside failure and restart acceptance.

## Risks / Trade-offs

Drift or invalid candidates fail closed before writes. Fallback may briefly interrupt traffic; the operation reports that separately. External writers are not process-locked by Miru.
