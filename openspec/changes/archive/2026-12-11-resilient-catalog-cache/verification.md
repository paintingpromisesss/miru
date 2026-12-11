# MIR-020 verification

| Requirement | Evidence |
| --- | --- |
| Alias shares transport, cache, source identity; custom ref remains distinct | `internal/catalog/sources_test.go`, `TestCatalogAliasAndNamedViewUseSameItemID` |
| One upstream operation; cancellation only aborts work no one needs | `TestConcurrentRefreshOneUpstreamAndIndependentCancellation`, `TestMetaCubeXSubtreeFailureDoesNotRequestAnotherTree`, existing canceled-body tests |
| Failure cooldown does not change successful data, time or generation; warm recovery | `TestFailureCooldownPreservesSnapshotThenAllowsRetry` with Go virtual time and 30-second cooldown |
| Cold error and warm stale response; clean HEAD, no read egress | `TestCatalogFailureWithoutCacheSurvivesReads`, `TestCatalogSnapshotAndRefresh` |
| Visible stale data, last-success UTC timestamp, no cross-source leakage or rereads from hidden catalog | `web/catalog-cache-smoke.cjs` included in real Chromium browser smoke |

Observed red cases before implementation: two concurrent upstream calls; six requests through a failure cooldown; duplicate tree request on 404; divergent alias IDs; missing cold retry header; no visible stale marker; off-tab read and unrelated repaint. Each is now exercised by the suite.

Verified on Linux/amd64, Go 1.26.11: `go test -short -race -count=1 -cover ./...`, `go test -short -race -count=50 ./internal/catalog`, `go test -count=1 -cover ./...`, `go vet ./...`, `node web/check-ui.cjs`, `node web/browser-smoke.cjs`, and strict OpenSpec validation. Regression fixtures need no actual upstream. Live services and hardware are not used as release acceptance. No tag, release, or archive was created.
