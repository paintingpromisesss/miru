# MIR-018 verification

**Scope:** candidate host build with MIR-014's shared guard and immutable config view (`914c006`) and MIR-017's MRS visitor (`6e76195`). No physical router, live Mihomo, or external catalog was used. This is code/host acceptance, not an OpenWrt RAM or release measurement.

| Acceptance | Verification |
| --- | --- |
| At most 500 entries, stable pages, filtered/empty results, changed source | `TestPagedPreviewSearchAndVersion` exercises the registered HTTP handler with 1,243 rules, an oversized requested page, matches beyond row 1,200 and a file changed between requests. A missing continuation version is rejected; stale preview and export return 409. |
| Full validated text export in preview order | `TestPreviewExportFullAndValidated` uses text, YAML, domain MRS and IP MRS. It checks attachment headers and exact bytes. Invalid declared MRS returns JSON rather than starting an attachment. |
| Bounded & cancellable results | `TestPreviewBoundsApplyAcrossFormats` exercises single-rule, YAML input and expanded-output limits. `TestPreviewExportStopsAfterFirstChunkOnCancel` cancels a real handler invocation via its output writer and checks that no further chunks are emitted. `previewSource.visit` invokes `mrs.VisitMRS`; paging retains only a page, not all MRS rules. |
| Browser behavior | `web/browser-smoke.cjs` exercised 500 first-page rows out of 502, next page, a case-insensitive server API search beyond that first page, full-file download bytes despite a one-row filter, and cancellation of an outstanding search when opening another dialog. Existing catalog selector/stale recovery tests passed. |
| Real process | Built `./cmd/miru` and started a loopback listener with a temporary file provider and fixture HTTP Basic credentials. POSTs with matching Origin returned 500 entries of 1,253, the last 253 at offset 1,000, a case-insensitive last-row search hit, a byte-identical full export, and 409 after replacing the source file. |

`go test -count=1 -race -cover ./...`, `go vet ./...`, `node web/check-ui.cjs`, `node web/browser-smoke.cjs` (headless Chromium), `openspec validate page-ruleset-preview --strict` and `git diff --check` passed. Before application, the paging test saw all 1,243 rules; the export endpoint returned 404 and the browser test could not find the next-page control.

There is no cursor cache: remote sources are resolved/fetched per request, and exports validate before traversing a second time. No claim is made about peak memory on ARM64 or throughput to a slow real client. The UI download test uses the Blob fallback; the streaming File System Access branch is not tested against an operating system file chooser.
