# Proposal

## Why

Miru can change a fallback group's priority on save, rewrite raw rules the form cannot represent, and leave QUIC blocks or broken references after route edits. MIR-006, MIR-008 and MIR-009 close these configuration integrity gaps before later editor and apply work builds on the same paths.

## What Changes

- Edit `proxies` and `use` independently in saved order. Preserve undiscovered members, unchanged YAML fields and existing `relay` groups; stop offering new `relay` groups.
- Keep raw rule text intact, reconcile automatic QUIC rules across route mutations, and keep Global QUIC visible in Advanced regardless of filters.
- Validate routing references and dependencies before saving, including inherited Nikki configuration. Report references that block a delete or rename rather than guessing replacements.
- Offer explicit insertion for rulesets and domain batches, warn about detectable shadowing, and guard terminal `MATCH` order in both modes.
- **BREAKING**: Requests that introduce routing conflicts, add a new `relay`, edit a managed QUIC line directly, or violate `MATCH` placement will be rejected rather than saved.

## Capabilities

### New Capabilities

- `routing-integrity`: Preserves group membership and raw rule text, maintains automatic QUIC, and checks routing dependencies and precedence before writing.

### Modified Capabilities

None.

## Impact

The existing `web/index.html` forms, routing endpoints, YAML editor, and offline Go and browser harnesses change. Keep the current persistence and apply lifecycle, provider patch semantics, and Nikki restart path. No new dependencies, general routing grammar engine, revision protocol, or Nikki profile generator.
