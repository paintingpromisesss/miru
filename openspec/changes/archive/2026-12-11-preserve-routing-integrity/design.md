# Design

## Context

- `web/index.html` builds a group's checkbox lists from discovery results, then submits checked entries in DOM order. `UpdateProxyGroup` preserves unknown mapping keys but rewrites or drops known ones on omission. `ProxyGroupEntry.Tolerance` currently marshals zero even when no field was edited.
- `openRawRuleModal` starts in Visual and writes a reconstructed preview into the raw input on initialization. The raw handlers and editor trim submitted text. `SetQuicRule` places a block before the last route; raw update, delete and move bypass it. Ruleset PUT sends `block_quic: false` under Global QUIC even when no per-set change was requested.
- `routingTargets` unions discovered names with Nikki's runtime names. It cannot detect dependencies, distinguish managed copies from inherited entries, or report a failed runtime read. Nikki applies editable `nikki-rules` as a prefix; `restartNikki` already verifies that prefix after apply. `/api/domains` and `/api/rules` currently use implicit placement before `MATCH`.

## Goals / Non-Goals

**Goals:** Use the existing forms, YAML nodes and guarded write path. Check the result before writing or starting apply, and return actionable references without printing raw YAML or provider URLs.

**Non-Goals:** Full Mihomo grammar or semantic reachability, renaming with cascading rewrites, new group fields, editing inherited Nikki rules, simulating the full Nikki build, revision tokens or a persistence/apply redesign.

## Decisions

### Patch group nodes from explicit edits

Reuse the presence-aware approach from `preserve-provider-edits`, not its provider-specific validation or defaults. Keep the existing JSON field names and `old_name` selector. For PUT, omitted or null fields are unchanged, `[]` deliberately clears a list, and an explicit zero or false is distinct from omission. Patch only changed keys; reuse retained list item nodes so comments on members survive reordering. On create, write only provided/applicable fields; never manufacture a tolerance value. A legacy `relay` is a retain-only type option, not a new choice. Do not silently drop hidden fields on type change.

Initialize list state from saved YAML, not discovery. Use independent add/remove and up/down controls in the existing modal; discovery offers additions but neither supplies order nor filters saved entries. Validate additions and duplicate introductions only, so merely retaining or reordering an undiscovered legacy member does not break the save. Compared with adding sort controls over the existing checkboxes, saved-list state handles undiscovered entries and explicit empty lists directly.

### Inspect raw syntax without serializing it

Keep the original scalar and the current raw draft separate from the Visual preview. Enter Visual for an existing rule only when the visible controls can represent it and the reconstruction exactly matches the text, including target and options. Use a textarea for Raw if needed to preserve existing line breaks. Compare unchanged text before mutating the YAML node; do not call Save or apply for an unchanged raw edit. For a changed raw save, preserve the supplied text and reject blank input without trimming the stored value.

On the server, use a small parenthesis-aware inspector for top-level fields and known nested logical predicates. It yields reference locations, rule kind, payload, target and remaining parameters for validation; it does not regenerate the scalar. In structured target edits, replace only the target token and preserve other fields, whitespace and options. Type keywords are case-insensitive; compare reference names as identifiers, without lowercasing the whole rule or confusing prefix matches. Keep existing case-insensitive collision guards where the editor already uses them. Treat unsupported syntax as opaque, not as evidence that no reference exists; do not turn Raw into a whitelist. A complete parser or using the display parser to rewrite rules would add scope and risk further loss.

### Reconcile QUIC on the completed route mutation

Share one reconciliation step across raw POST/PUT/DELETE/move, ruleset POST/PUT/DELETE, domain insertion and the global toggle. Capture recognized automatic settings before the mutation, apply explicit toggle changes, then reconcile the candidate before save. Match only the existing generated shapes (including harmless token spacing and keyword case variants), with exact provider identity. Keep one existing automatic node per enabled affected set, move it immediately before the first surviving editable top-level route, or remove it when no such route remains. Enabling per-set QUIC without a route is an error. The first managed global block stays at the front while enabled. Preserve the relative order/text of all ordinary nodes and inherited rule text. Do not normalize unrelated custom rules, or infer a per-set setting from Global QUIC. Structured PUT must distinguish an omitted per-set flag from explicit false; the UI omits it when Global QUIC hides or disables that choice.

Generated expressions have no owner marker today. Treat exact managed shapes as reserved on the editable side: an unchanged Raw save is allowed, but direct create, edit, delete or move of those nodes must use the corresponding QUIC control instead. This avoids adding YAML metadata or guessing ownership from nearby rules. A hand-written equivalent in the reserved shape is indistinguishable and follows the same policy; similar but non-matching expressions remain ordinary raw rules.

### Validate a routing candidate with a read-only Nikki overlay

Under the existing serialized edit guard, take one before view, capture one runtime read where needed, and validate the pending routing changes before any handler calls Save, schedules deletion, or applies. Use the current reload-on-rejection behavior to discard in-memory changes; no new disk transaction. Route-specific errors can use the current JSON error flow with a 4xx response. Check the delta against the original view so an unrelated legacy defect is not an excuse to rewrite it or block all work.

Build namespaces for outbound targets (built-ins, proxies, groups), proxy providers and rule providers; do not infer identities from the deduplicated picker. Include effective-only entries and references. For Nikki, identify a managed copy against the **before** source, not the candidate: match a proven editable rule prefix occurrence-for-occurrence and compare named definitions by kind, name and routing-relevant data. Replace proven copies with the pending source definitions, retaining the runtime suffix and inherited entities. Never drop remaining rows just because their text/name matches a managed row; if provenance, shape, or the runtime snapshot cannot be verified for a change requiring inherited data, reject with a diagnostic, rather than guess the merge. No writes to the runtime file and no UCI/profile synthesis. Local no-ops and edits that leave routing identities, definitions' dependencies and references untouched need no runtime check.

Collect references from group `proxies` and `use`, route targets, top-level and nested `RULE-SET` predicates, named `sub-rules` and their route references, and recognized outbound dependency fields (for example `dialer-proxy`, provider `proxy`, and `override.dialer-proxy`). Check name and membership collisions, exact duplicate routes after harmless token normalization, and cycles involving affected edges with an ordinary graph walk. A newly unresolved recognized edge is rejected; unknown references already stored remain unless explicitly removed. For a destructive change, list surviving blocking source/runtime locations; if an opaque dependent construct prevents verification, report its location without guessing from substring matches. Do not echo a raw config or secrets. Retain the existing explicit `/api/rules` unregister operation as a combined removal of the provider, its editable top-level routes and its automatic block only if the candidate leaves no others referencing it. Never silently rewrite inherited, nested or custom routes. Ordinary raw deletion still removes only the route and any automatic consequences. Keep existing exact provider reuse; do not turn a registration conflict into overwrite.

### Use the current editable sequence as the placement contract

Extend `/api/rules` POST/PUT and `/api/domains` POST with optional `index`, the zero-based position before a row in the current editable sequence (`len` is the end only when legal). For insertions, omitted or `-1` keeps the before-`MATCH` default. For an existing structured route, omitted or `-1` retains its current position; an explicit index repositions the same first route the structured action already targets, compensating for removal at its old position. Keep domain batches contiguous in submitted order, skipping already-present identical rows. Reuse the placement choices in the raw form; exclude managed QUIC rows as anchors in the UI. Reconciliation owns generated-node positions, not user-selected ordinary precedence. Reject out-of-range, noninteger, or unsafe positions instead of silently appending. If the existing read list cannot represent the YAML sequence one-for-one, reject positional mutations instead of targeting a different node; revisions and general index representation are MIR-015.

Warn in the forms before submission for clear cases visible in the editable prefix above the chosen position: exact domain coverage, DNS-label-boundary parent suffixes, an earlier unconditional fallback, and a matching ruleset predicate with the same options. Ignore the row being moved and generated QUIC rules for this advisory. Do not fetch rule providers to guess overlap or add a preview endpoint. The server enforces placement even when the UI is bypassed.

Use the same `MATCH` check for raw add/edit/delete/move and structured insertions; check a trimmed, case-insensitive keyword without rewriting it. Preserve an existing standalone terminal fallback (its target can be edited in place); never introduce a second fallback or new shadowed rows after it. In Nikki, reject new or changed `MATCH` rows in the editable prefix rather than assuming a subscription has no rules. A legacy one may remain unchanged or be removed; do not automatically delete or reposition it. Allow corrective edits without insisting that unrelated pre-existing order defects be repaired first.

## Risks / Trade-offs

- Nikki's generated file can be absent, stale or merged in an unsupported way. Reject affected edits when inherited data cannot be verified; do not claim this is MIR-029's equivalent-profile validation. Fixture both matched prefixes and ambiguous overlays.
- Conservative parsing and shadow warnings catch known forms, not general semantic overlap. Opaque potentially relevant syntax can block a destructive edit; preserve it and report the location. Runtime/apply regressions still require real Nikki testing later.
- Exact-shape QUIC ownership may classify a manually authored equivalent as managed. Keep the existing recognizer's contract narrow and test near matches, provider name case, and distinct custom rules. QUIC normalization repositions only managed lines in response to relevant edits, not on reads or no-op saves.

## Cross-change coordination

- `preserve-provider-edits` (MIR-003/007): keep its patch semantics, validation and cache defaults. Routing references wrap delete/rename and rule registration, not provider field validation. Merge shared `settings.go`, `rules.go`, provider forms and browser fixture edits without reverting them.
- `secure-admin-and-preview` (MIR-004/005/010): use its existing guarded request, safe cache and sanitized provider paths; dependency errors must not expose secrets. Coordinate the shared catalog-to-route submit flow, `/api/rules`, `/api/local` and smoke mock methods. Do not introduce a GET side effect or copy provider URLs into warnings.
- `guard-nikki-apply` (MIR-013): compose checks under its guard, before publication; it owns UCI preflight and readiness, not the reference overlay. Coordinate `transaction.go`, `mihomo.go`, Nikki fixtures and no-op apply expectations. MIR-015 later owns revisions/stale positional requests, MIR-016 apply verification, MIR-023 exact ruleset row edits and flag UI, and MIR-024 expanded group fields.
- `verify-release-installation` and MIR-022 own CI/toolchain changes. Extend the current harnesses here without adding a separate browser runner or changing CI/release jobs.

## Migration Plan

No bulk rewrite. Existing YAML and legacy entries remain as read; only explicit edits and their managed QUIC consequences affect stored routing. Clients should use existing QUIC controls instead of editing managed lines and omit insertion position for legacy default behavior. Reverting the binary needs no schema conversion; it also reverts these safeguards.
