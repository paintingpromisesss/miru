## Context

The configuration writer already serializes Miru edits. MIR-014 provides an immutable projection for reads. Carry the exact editable source revision on that projection, not a revision of a mutable AST or the effective Nikki profile.

## Goals / Non-Goals

Preserve source-file metadata and atomically replace complete bytes. Reject stale configuration intents and avoid rolling back edits made independently during apply. Runtime controller/profile parity is outside this change.

## Decisions

- Revision is a keyed token for a digest of exact source bytes. Include it in the local snapshot; require it as a request header for config mutations. Positional changes additionally carry the exact expected source rule. Mark ambiguous mixed/invalid YAML sequences non-editable by index rather than translating a compressed list.
- Stage candidate and backup in the target directory. Capture source permissions and ownership; never widen backup permissions past owner read/write. Finish and sync the backup before renaming the candidate. A pre-publish hook is used by tests to inject failure and by transactions to recheck original source bytes. Restore similarly rechecks the published candidate while serialized with other Miru writes. Uncooperative external writers are not process-locked by the OS; the check catches observed differences just before replacement, not a cross-process compare-and-swap.
- Conflict responses cause the UI to refresh; stale intents are not replayed. Preserve the revision tied to the view that initiated the edit, not a subsequently polled value.

## Risks / Trade-offs

Strict API preconditions require CLI/API clients to read the revision first. Recovery can decline when it observes a competing write; the backup is left for manual resolution. File atomics do not imply live router validation.
