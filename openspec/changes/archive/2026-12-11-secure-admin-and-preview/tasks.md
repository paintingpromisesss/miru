# Tasks

## 1. Admin access and migration (MIR-004)

- [x] 1.1 Share listener/access preflight between `cmd/miru` startup and `-check-config`; enforce Host, exact health exception, Basic auth, and Origin in that order. Cover default and explicit modes, IPv4/IPv6 authority, TLS proxy mapping, and denied requests with handler call counts in local tests.
- [x] 1.2 Split `internal/catalog` snapshot reads from explicit refresh and transition the API to GET/HEAD snapshot plus protected POST refresh. Use fixture counts to show cold/stale reads and legacy GET flags do not fetch, and authorized POST can populate the snapshot.
- [x] 1.3 Update `scripts/install.sh`, service settings, README and release notes for the approved access policy, migration choices, proxy setup and script client Origin. Preserve explicit passwordless LAN settings with their warning, accept legacy authenticated LAN settings without a new environment variable, and use offline staged assets and stub service managers to verify incompatible settings require a choice, unattended invalid upgrades leave the incumbent untouched, and supported upgrades preserve the port and roll back on failed health.

## 2. Provider sources and credentials (MIR-005; after MIR-001)

- [x] 2.1 Establish standalone and Nikki path mappings with fixtures; replace path-return checks in Miru reads, status and deferred deletes with rooted operations. Verify custom `-rules-dir`, allowed and refused fixture entries, unshared HTTP cache removal only after successful apply, and retention of file/shared caches.
- [x] 2.2 Share URL and path validation across rule/proxy provider create, merged edit and reuse. Reuse MIR-003/007 merge behavior once integrated. Test accepted and refused metadata with stubs, including that failed validation leaves YAML/cache unchanged and permitted local files require no fetch.
- [x] 2.3 Apply one URL policy and bounded transport to each preview hop. Exercise policy decisions and allowed requests with fake resolver/dial/redirect components; assert no dial for refused destinations, no inherited credentials/proxy, and bounded cancellation/response handling.
- [x] 2.4 Add read projections and sanitized diagnostics in provider, catalog, controller and apply paths. With dummy secrets, check API responses, logs and UI errors; verify omitted fields preserve stored URLs and unrelated YAML, and explicit valid replacements work without resubmitting display metadata.

## 3. Preview identity (MIR-010; after MIR-005, using MIR-004 action guard)

- [x] 3.1 Publish snapshot-scoped catalog item IDs and accept exactly one source selector on POST preview. Resolve catalog add presets server-side too. Preserve preview response fields and MIR-002 format/error behavior.
- [x] 3.2 Add an offline contract test with two catalogs, identical display names, distinct fixture data, and an unrelated same-name local file. Verify both previews, registered `file` preview, remote selection without proven cache, stale/unknown selector, and zero work for legacy GET.
- [x] 3.3 Update catalog, provider, and routing UI workflows together; verify with local browser fixtures that login, refresh, and each preview use the new methods/selectors, stale selections prompt a reload, and provider edits do not render or resubmit secrets. Preserve MIR-003/007 browser regressions.

## 4. Release acceptance for these tickets

- [x] 4.1 Record passing offline Go and browser contract checks plus staged migration checks. Use temporary fixtures and stub upstreams only: no live network destinations, exploit demonstrations, or vulnerability reproduction. Record remaining compatibility exceptions in release notes.
- [ ] 4.2 Record the remaining real-platform acceptance for the approved access policy, including explicit passwordless LAN compatibility, on both service layouts; require root-confined cache and safe credential contracts plus deterministic same-name preview selection before marking MIR-004/005/010 accepted. Do not treat these results as acceptance of the full `v1.0.1` roadmap.
