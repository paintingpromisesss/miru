# Verify: MIR-024 / extend-proxy-group-forms

| Dimension | Evidence |
| --- | --- |
| Completeness | 3/3 tasks; 3 added requirements across routing, provider editing, and catalog preview. |
| Correctness | All 7 scenarios have Go handler/config or browser coverage; a real pinned Mihomo binary also accepted a Miru-written group profile in test mode. |
| Coherence | Existing pointer-based YAML patches and secret-redacted response formats are retained; client and server share no duplicate regex implementation. |

- **Groups:** `internal/config/groups.go` and `internal/config/routing_dependencies.go` distinguish the three include switches and preserve significant pattern whitespace. `TestAdvancedGroupForms` covers field presence, explicit false/clear, null and round-trip YAML/API state. Both valid lookarounds and rejection of a malformed segment without a write are exercised. `TestRoutingViewDistinguishesAdvancedGroupSettings` covers effective comparison.
- **Providers:** `internal/config/validation.go` syntax-checks both patterns. `web/group-forms-smoke.cjs` exercises single DIRECT, untouched redacted HTTP URL and filter, and an empty new HTTP provider that generates no request.
- **Catalog:** The same Chromium test switches sources and filters for `Other`; the selected row action retains the source-provided item ID. `catalogFacet()` and `catalogFacetCounts()` in `web/index.html` supply the key for labels, counts and filtering.

## Reproduction

- Go **1.26.11**: `go test -count=1 -cover ./...`, `go vet ./...`, `go test -race -count=1 ./internal/config ./internal/server`.
- Node **22.22.2**, Playwright **1.62.1**, Chromium headless **151.0.7922.34**: `node web/check-ui.cjs` and `node web/browser-smoke.cjs`.
- Mihomo **v1.19.32** Linux amd64: `MIRU_TEST_MIHOMO=/absolute/path/to/mihomo go test -count=1 -v -run '^TestAdvancedGroupMihomoConfig$' ./internal/server`. This optional test runs `mihomo -t` against a disposable profile written by Miru's group HTTP handler. No remote provider is needed. It skips if the executable is not supplied.
- OpenSpec **2.3.0**: `openspec validate extend-proxy-group-forms --strict`.

All commands above passed. Before application, the new tests exposed an incorrect strategy selection, missing `include_all` readback, persistence of an explicitly cleared filter, and invalid patterns accepted as HTTP 200. No outstanding issue was found in the scoped software checks. A browser fixture and a core parser check do not verify a reload on a physical router. Release acceptance and bulk archive remain separate.
