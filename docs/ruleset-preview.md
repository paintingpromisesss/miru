# Preview and export a ruleset

Open **Preview** on a rule provider or catalog item. **Search all rules** searches the complete source, not only the current page. **Previous/Next** move through matching rules; **Copy page** copies just the visible rows. **Download full .txt** ignores the current filter and writes every decoded rule, one per line. Closing or replacing the preview cancels its pending work. A browser without a streaming file picker downloads one size-limited Blob instead.

## MRS preview in the browser

For an MRS, Miru transfers the selected binary once. The browser decodes it in a dedicated worker and uses the same snapshot for search, pages, copying and text export. Closing the preview cancels an outstanding transfer and terminates the worker. Use **Download original .mrs** to save those exact bytes or **Open local .mrs** to inspect a file on the desktop without sending it to the router. Where a configured cached copy is available, choose **Cached file on router** explicitly; the default for an HTTP provider is the publisher. Neither file identifies the bytes currently loaded in Mihomo.

The raw transfer is capped at 16 MiB. In the browser, the decoded wire format is capped at 32 MiB, displayed rules at 2 million, and the complete text at 64 MiB. If the browser does not support worker/WASM or an available snapshot cannot be parsed, the UI keeps its original download and does not fall back to router-side MRS decoding. The existing JSON/text API remains available for legacy clients and lightweight non-MRS preview.

### Verify memory on OpenWrt

Use the same file on v1.3.0-rc.1 and the candidate, on the same router and at comparable background load. Try both a locally cached provider and an HTTP provider. Record the Miru PID and these counters before opening the modal, during repeated previews, and 30 and 60 seconds after closing it:

```sh
grep -E '^(VmRSS|RssAnon|VmHWM):' /proc/"$MIRU_PID"/status
grep -E '^(MemAvailable|Shmem):' /proc/meminfo
```

Include the first opening in a fresh browser session (the worker and WASM are initially uncached). Open Tachyon Spamhaus and a large domain set, then search, change page, export, close and repeat. In the network panel, each MRS opening should issue one raw snapshot request; search, paging and export must not call the legacy decoder endpoints. Record any timeouts/OOM and do not infer acceptance from the older Linux-only or Go allocation benchmarks. Aim for at most 2 MiB additional settled anonymous memory, with no upward trend.

### Build assets

Run `sh scripts/build-mrs-wasm.sh` after changing the Go decoder/adapter or toolchain, and `sh scripts/build-mrs-wasm.sh --check` to verify the generated, gzip-compressed release asset. Use the Go version pinned in `go.mod`.

## API

Both endpoints are protected JSON `POST` requests: use the same credentials and matching `Origin` as other admin actions. Select either one configured `provider` or a `catalog` and `item` from the current catalog response. Neither a URL nor a filesystem path is an accepted selector.

1. `POST /api/rules/preview` with `{"provider":"example"}`. The response includes `name`, `source`, `type`, `count` (all decoded rules), `matched`, `offset`, `limit`, `rules` and an opaque `version`. The default and maximum page size is 500.
2. For the next page, send `{"provider":"example","offset":500,"version":"<returned version>"}`. The zero-based offset is relative to the **matching** rules. For a fresh search on the same version use `{"provider":"example","search":"example.org","version":"<returned version>"}`. Search is a case-insensitive substring, at most 256 UTF-8 bytes. `rules: []` means no rows at that offset.
3. For the whole file, `POST /api/rules/preview/export` with `{"provider":"example","version":"<returned version>"}`. This returns `text/plain; charset=utf-8`, as an attachment, with no search, offset or limit. The export validates before starting to send content. The text is in source order for YAML/text, encoded range order for IP MRS, and deterministic trie order (not alphabetical) for domain MRS.

A continuation requires the version from the first page. The server checks the selector, resolved source and bytes each time; a changed source returns HTTP 409 with `code: source_changed`. Reopen from the first page. A stale catalog selection instead requires reloading the catalog and selecting the item again. Remote sources can be fetched on each request; there is no long-lived copy of the decoded rules in server memory. Overlapping previews and exports share the preview work limit; wait briefly if a request returns 429.

## Limits for the legacy preview/export endpoints

Source bytes are capped at 8 MiB. YAML (`payload` sequence of scalars) is limited to 2 MiB of input to bound its parser tree. All formats limit decoded output to 200,000 rows, 64 KiB per rule and 24 MiB including newline separators; the MRS decoder also enforces its wire-format limits. Oversized or invalid decoded data fails rather than falling back to another format or downloading partial content. A failed transfer after a successful response (for example a network disconnect) should be retried.
