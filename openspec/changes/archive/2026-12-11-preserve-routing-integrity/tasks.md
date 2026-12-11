# Tasks

## 1. Ordered groups (MIR-006)

- [x] 1.1 Patch only changed group fields in `internal/config/groups.go` and decode presence in `/api/proxy-groups`. Extend the existing YAML editor tests and a handler test to cover ordered `[VPN, DIRECT]`, independent lists, omitted versus empty lists, zero versus omitted tolerance, comments and unknown keys, and retain-only `relay`.
- [x] 1.2 Use saved ordered lists and dirty fields in `openProxyGroupModal`. Extend `web/browser-smoke.cjs` with fallback no-op save, list reorder and explicit removal, including inherited and undiscovered members; verify no new `relay` option and legacy edit retains its type.

## 2. Raw rule fidelity and QUIC (MIR-008)

- [x] 2.1 Add the bounded rule inspector and lossless scalar handling in config and raw handlers, sharing inspection with existing structured target edits. Test nested/unsupported syntax, extra options, whitespace, and an unchanged raw PUT that leaves file bytes and apply count unchanged.
- [x] 2.2 Keep raw draft and visual preview independent in `openRawRuleModal`. Extend the browser harness to assert Raw opens with exact text for nested/unsupported rules, blocks a lossy mode switch, and submits the exact original on no-op Save.
- [x] 2.3 Centralize automatic QUIC reconciliation for `/api/raw-rules` POST/PUT/DELETE/move, `/api/rules` POST/PUT/DELETE, `/api/domains` POST and `/api/quic/global`. Extend the current Go QUIC tests and drive each path through `httptest`: first/middle/last route, A-to-B edit, duplicate or displaced blocks, same-prefix/custom expressions, distinct identifier casing, reserved-line mutations, top insert/move under global block, and explicit versus omitted flags. Assert exact text and order of ordinary rows.
- [x] 2.4 Keep Global QUIC outside filtered Advanced results, and omit the disabled per-set flag in structured forms. Extend the browser smoke with an empty-results filter, a Global QUIC toggle, and an unrelated ruleset edit while Global QUIC is on; assert the card remains reachable and the edit does not submit a per-set disable.

## 3. Dependency safety (MIR-009)

- [x] 3.1 Build before/candidate routing views from YAML nodes, including a read-only overlay for effective Nikki, and check changed dependency edges. Add offline fixtures for duplicate identities/members/routes, self-reference, cycles through groups and provider dependencies, inherited-only targets/providers, a managed runtime copy, and stale, missing or ambiguous runtime data.
- [x] 3.2 Wire pre-save validation into existing route and group/provider mutations without replacing provider patches or the transaction guard. Test rename/delete blockers for `proxies`, `use`, route targets, nested `RULE-SET`, managed ruleset unregister with surviving inherited references, and opaque syntax. Assert diagnostic locations, byte-identical sources, untouched cache and zero apply calls on rejection; prove safe unregister, provider reuse, and a successful inherited-target edit.

## 4. Placement and MATCH (MIR-009)

- [x] 4.1 Reuse safe position resolution for structured rulesets, domains and Raw, and enforce `MATCH` guards on every applicable mutation. Update API examples for optional `index` and reserved rows. Extend Go tests for default versus explicit placement, contiguous ordered domains, malformed/range indexes, positional edits against malformed sequences, global/per-set QUIC interactions, standalone fallback add/edit/delete/move cases, and Nikki legacy `MATCH` removal plus rejection of new mixin fallbacks. Update Nikki fixtures to represent a matching mixin prefix and subscription suffix where a valid effective view is required.
- [x] 4.2 Reuse the placement control in the existing Rulesets and Domains forms. Test browser selection and submitted index (including catalog Route), plus an advisory for earlier covering rules with DNS suffix boundary and non-overlap cases. Verify the server rejects invalid order even when an API caller bypasses the form.

## 5. Integration checks

- [x] 5.1 Run `go test -count=1 ./...`, `node web/check-ui.cjs` and `node web/browser-smoke.cjs` with the existing Playwright installation. Verify existing provider-edit, route remove/re-route and Nikki rollback coverage still passes; keep the browser fixture offline and fail on page errors or unexpected requests.
