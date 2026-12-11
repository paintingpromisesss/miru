# Verification: MIR-023 — exact ruleset routes

| Dimension | Evidence |
| --- | --- |
| Completeness | 4/4 tasks complete; three added requirements; no removals or renames. |
| Correctness | All three requirements covered through their public HTTP or browser entry points. One real standalone and one synthetic Nikki path were exercised. |
| Coherence | Source index and insertion position remain independent; MIR-015 checks guard the selected original row. No public raw configuration or provider source is introduced. |

## Results

- Originally the duplicate-name mutation returned 200 for a missing/mismatched expected row, and a valid second-row move was rejected with 409 because the guard compared the destination. The regression in internal/server/exact_route_test.go now passes: a mixed-case classical row moves alone, no-resolve is set/cleared without altering src, unknown flags or scalar formatting, and the original comment survives. Missing, stale, ambiguous, wrong-name, out-of-bounds and after-MATCH writes do not reach disk/apply. The Nikki API fixture preserves an inherited suffix.
- The initial real browser regression failed because GEOSITE was absent from the filter. web/route-editor-smoke.cjs now verifies both filters, selecting the second formatted route from Routes, explicit disambiguation from Installed, source/revision headers, classical creation, blank and canceled domain edits sending zero POSTs, and standalone target selection. Run via web/browser-smoke.cjs: passed, along with existing raw-editor and conflict scenarios.
- A bundled host build from scripts/build.sh native (Go 1.26 toolchain; Node 22.22.2) was exercised in Playwright Chromium against the official **Mihomo Meta v1.19.32 linux/amd64** binary, local file providers and loopback HTTP. Before the fix a correct route edit rolled back with HTTP 502 because the core reports TextRule, YamlRule and MrsRule rather than YAML config spellings. After the narrow format equivalence fix, changing the third row to REJECT, removing its no-resolve and moving it first committed successfully. Miru reread the expected four rows (including src); the **real controller** returned the matching ruleset destinations in order REJECT, Office. A different or unknown format still fails readiness. To repeat: provide both test executables via MIRU_BIN and MIHOMO_BIN to node web/real-route-smoke.cjs with Playwright/Chromium installed. The fixture never contacts a router or subscription.
- go test -short -race -count=1 -cover -timeout=90s ./..., go vet ./..., node web/check-ui.cjs, normal Playwright browser smoke, strict change validation, and git diff --check passed. Server statement coverage on this branch: 77.7%.

No critical issues or warnings in the checks run. Live OpenWrt/Nikki hardware, router performance, and release-level acceptance were not verified here; those are operator gates. No release, tag or archive was created.
