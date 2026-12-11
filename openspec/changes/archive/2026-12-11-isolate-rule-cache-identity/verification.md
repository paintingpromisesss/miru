# Verification — MIR-021

| Acceptance | Evidence |
| --- | --- |
| Identity changes / no-op edits | `TestHTTPCacheIdentityTransitions`: changing URL (including its token), behavior or format points the core at a fresh, absent, confined path. Same source and route-only edits retain their path. The file provider sharing the original path and the original bytes are unchanged. |
| Failed candidate and rollback | `TestCacheIdentityRecoversBytesAfterFailedApply`: the substitute core reads the actual published YAML, writes different bytes to the declared path, then fails. Recovery reads the old bytes from the old path; the restored source is byte-for-byte identical. This test overwrote the old bytes before the fix. |
| Existing or reserved names | `TestNewHTTPCacheDoesNotAdoptOccupiedPaths`, `TestEffectiveReservationsIncludeOtherProviderTypes`: reserve files, other rule/proxy providers, inherited Nikki paths and directory aliases even before bytes exist. Rejected explicit paths cause no mutation. |
| Truthful read/UI | `TestCatalogCacheStatusRequiresExactSourceAndPath`, `TestInstalledCacheFactsUseConfiguredConfinedPath`, existing catalog/deletion tests and Chromium: no cache inference from a basename, missing path or external symlink; registration/routing are separate; an equal or unknown remote size yields unknown; a known size mismatch is visible. |

Go 1.26.11: `go test -short -race -count=1 -cover ./...`, focused cache regressions under `-race -count=20`, `go vet ./...`, `node web/check-ui.cjs`, `node web/browser-smoke.cjs` with Chromium, and `openspec validate --all --strict`. Tests use temporary directories, substituted core/controller or browser fixtures, not a physical router. Disused files are deliberately retained for other consumers or rollback; no equality claim is made without a verified version.
