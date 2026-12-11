## Context

The public generation already supplies physical rule slots and revision checks. Structured requests previously used the same index to identify an insertion point and guard a write, then found the first matching provider name; Raw already addresses individual rows.

## Goals / Non-Goals

Target and move the selected scalar under existing transaction, placement and QUIC policies. Keep compatible behavior for a single legacy route and fresh registration. Do not invent durable IDs, change provider identity, transform nested rules or implement the inline provider lifecycle here.

## Decisions

- Add optional `route_index` to PUT /api/rules. `index` continues to mean *before this original position*; missing/-1 means keep an existing position. For exact edits X-Miru-Expected-Rule matches the source, not the destination; If-Match covers both. Legacy explicit insertion guards keep their meaning.
- Modify the selected existing YAML node (including its style and comments); normalize only for comparisons. Unspecified no_resolve leaves the scalar alone; enabling adds the flag only if absent, disabling removes matching flag tokens only. Provider-wide QUIC remains tied to the provider.
- The Routes editor opens by physical index. Provider-level entry points show the matching rows; when no exact row is implied and there are several, require a choice. Use the same frozen revision and original text for the write.
- Use one list for standard types and the filter options. Domain inputs default to a discovered target (prefer the existing named VPN when actually present), cancel locally and guard blank submissions.

- Confirm provider format against the configuration token or the equivalent published Mihomo wire spelling (TextRule, YamlRule, MrsRule). The real v1.19.32 controller uses the latter; a different or unknown format must still fail readiness.

## Risks / Trade-offs

Name-only clients cannot safely choose between duplicate routes, so return an actionable conflict instead of preserving the old first-match behavior. The full-file revision invalidates edits after unrelated local changes; that conservative rejection is intentional.
