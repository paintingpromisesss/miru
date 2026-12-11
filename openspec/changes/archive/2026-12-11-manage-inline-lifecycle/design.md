## Context

MIR-018 supplies paged previews, MIR-023 unambiguous routing/position handling and MIR-025 type, payload and runtime acceptance. A mutation already runs under one revision guard and atomic save/apply or rollback.

## Decisions

- On POST and PUT an optional `route` object carries `enabled`, `proxy_group`, optional `index` (before the original row) and optional `block_quic`. Omitting the route preserves it. A routing-only PUT leaves the original payload untouched. Explicit physical positions require the original rule header. Named edits of multiple direct routes are ambiguous and cannot silently retarget one; disabling/deleting explicitly removes all direct matches and their generated blocks. Unrelated references are preserved and normal integrity validation can refuse deletion.
- Read editing data from one immutable snapshot. The dialog pins its configuration revision, keeps a validation error in the form, and never overwrites unrelated external edits or a later dialog. The existing list summary does not carry potentially large payloads.
- Inline previews bind the provider and exact ordered rows into the source version and visit those rows directly. No rule cache access or outbound request is needed for either preview or export.

## Verification

Test HTTP lifecycle and persisted source for both YAML modes, missing/stale revision and bad row. Test the actual browser with a loopback binary, temporary files and a fixture controller; no live router or remote environment is necessary for host verification.
