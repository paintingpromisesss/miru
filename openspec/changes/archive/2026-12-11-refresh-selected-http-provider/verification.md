# Verification — MIR-027

- Controller contract checked against [Mihomo v1.19.32 provider router](https://github.com/MetaCubeX/mihomo/blob/v1.19.32/hub/route/provider.go): the per-provider PUT returns 204, a proxy provider has an individual GET, while rule status is available only in the collection.
- `TestSelectedManualRefreshNeverReloadsOrPublishes` checks both PUT paths with a space in the name, generation credentials, exact selected status, suppressed unrelated/private details, unchanged configuration, no backup, and no full apply.
- `TestManualRefreshRejectsUnsupportedSelectors`, `TestAdminPolicyOnCatalogRefreshAndPreview`: unknown/unsupported/unsafe providers, arbitrary URLs, stale references, wrong methods, unauthenticated and foreign/missing Origin requests cannot dispatch an update.
- Failure and concurrency tests cover redirects, deadlines, refusal, accepted-but-unverified metadata, stale external config, unmatched rule behavior, empty inventory, duplicate clicks (including after a disconnect), and an update during apply. Fixture controllers are loopback-only; no external provider is contacted.
- `web/provider-refresh-smoke.cjs` uses real Chromium: it checks visibility for HTTP vs. non-HTTP, the exact Origin, per-provider progress, duplicate suppression, a tab switch during a delayed update, and truthful timeout text. It observes no requests to config writes, catalog refresh or reload.

Verified with `go test -short -race -count=1 -cover ./...`, focused manual refresh/admin regressions under `-race -count=20`, `go vet ./...`, `node web/check-ui.cjs`, `node web/browser-smoke.cjs`, and `openspec validate --all --strict`. No physical router or live upstream required for these checks.
