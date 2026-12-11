# Verify: MIR-028 / harden-mobile-ui-state

| Dimension | Evidence |
| --- | --- |
| Completeness | 5/5 tasks; two added requirements. |
| Correctness | All five scenarios exercised in Chromium. Tests distinguish a committed edit with a failed read from a rejected stale revision. |
| Coherence | Presentation ownership uses the existing view/overlay and the read-only local endpoint; there are no new production dependencies or backend operations. |

## What was verified

- At 320×640 CSS px, Routes, Proxy groups, Advanced, Installed rulesets and Catalog stay within the viewport. Each wide table has its own horizontal scroll; measured primary controls are at least 44×44 px. With reduced motion enabled the spinner has no animation. The test composites computed foreground/background colors of visible nondisabled fixture text and requires 4.5:1 in those views and the custom domains dialog.
- Keyboard opening, the accessible name, forward/backward wrapping of Tab, Escape and focus return were tested. An active group draft survives both a late successful write and a late revision conflict from another dialog. Neither case cancels the server operation or replays it.
- A detached search timer cannot overwrite another tab. Filtering preserves the focused input’s selected range, window scroll and table offset. A catalog failure after leaving its view does not steal focus or show a stale toast. An older local response cannot replace a newer snapshot.
- A failed reread after a successful domains write leaves the snapshot and persistent stale notice visible. The Retry read action recovers with a GET and the count of mutation requests remains one.

## Reproduction

Use the locked web dependencies (`npm --prefix web ci --include=dev`) and Playwright's matching local Chromium. With Node 22.22.2, npm 10.9.7, Playwright 1.62.1, Chromium 151.0.7922.34, Go 1.26.11 and OpenSpec 2.3.0:

- `node web/mobile-smoke.cjs` and `node web/browser-smoke.cjs` passed. The mobile fixture compiles the project's pinned Tailwind CSS and rejects external page requests. The mobile checks also run as part of the full browser suite.
- `node web/check-ui.cjs`, `go test -count=1 -short ./...`, `go test -count=1 -short -race ./...`, `go vet ./...`, and `openspec validate harden-mobile-ui-state --strict` passed.
- Regression-first evidence: the former navigation target measured 36 px high; the group filters caused a 357 px document at 320 px; the superseded revision conflict erased the new dialog. The corresponding assertions now pass.

No critical issues, warnings or suggestions in these scoped software checks. Physical-device touch and screen-reader testing were not performed; the browser fixture is not a hardware or full WCAG certification. Release-wide checkpoint archival is separate.
