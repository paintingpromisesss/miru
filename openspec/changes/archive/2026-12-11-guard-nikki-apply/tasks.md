# Tasks

## 1. Keep catalog and preview responsive

- [x] 1.1 Capture request-local configuration inputs under a narrow lock for catalog, preview and status. Use channel-controlled tests to assert `/api/mihomo/status` completes while catalog or preview upstream I/O or a response writer remains blocked.
- [x] 1.2 Pass request context into catalog refresh and each upstream branch, and retain preview cancellation across fetch, local lookup and decode boundaries. With offline blocked-body fixtures, verify cancel reaches the transport, closes the body, makes no fallback request and preserves the last good catalog. Cover GitHub fallback and Tachyon context propagation.

## 2. Guard Nikki before writes

- [x] 2.1 Wire bounded UCI preflight into the shared mutation path and manual reload, without changing standalone. Use UCI fixtures to cover `core_only`, disabled or absent mixin file content, conflicting `mixin.rule`, unreadable settings, and compatible defaults. Assert rejection leaves mixin, backup and cache untouched and does not invoke restart. Document the settings operators must correct.

## 3. Confirm apply before displaying success

- [x] 3.1 Derive affected providers from saved edits and routing references and verify them through bounded authenticated controller reads after apply. With fake controller responses, cover eventual readiness, `200`/`204` with absent or unready providers, stale same-name state, rule and proxy providers, and an edit with no provider dependency.
- [x] 3.2 Route unconfirmed mutations through existing recovery and report unconfirmed manual reload without restoring. Verify exact file restoration on mutation failure, no deferred cache removal, and a distinct recovery error if reapply fails.
- [x] 3.3 Make browser apply/reload feedback reflect the API outcome and label saved routing and controller reachability separately. Add a browser smoke case for unconfirmed apply followed by a successful liveness poll, and assert that no apply-success message appears.

## 4. Verify the combined API contract

- [x] 4.1 Once integrated with `secure-admin-and-preview`, run offline regressions using cache-only catalog GET and the approved POST refresh and preview routes. Verify admin policy still applies, POST refresh/preview never enter the config mutation guard, and cancellation and status responsiveness hold on those routes. Run `go test -race ./internal/catalog ./internal/server`.
