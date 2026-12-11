# Preview and export a ruleset

Open **Preview** on a rule provider or catalog item. **Search all rules** searches the complete source, not only the current page. **Previous/Next** move through matching rules; **Copy page** copies just the visible rows. **Download full .txt** ignores the current filter and writes every decoded rule, one per line. Closing or replacing the preview cancels its pending work. A browser without a streaming file picker downloads one size-limited Blob instead.

## API

Both endpoints are protected JSON `POST` requests: use the same credentials and matching `Origin` as other admin actions. Select either one configured `provider` or a `catalog` and `item` from the current catalog response. Neither a URL nor a filesystem path is an accepted selector.

1. `POST /api/rules/preview` with `{"provider":"example"}`. The response includes `name`, `source`, `type`, `count` (all decoded rules), `matched`, `offset`, `limit`, `rules` and an opaque `version`. The default and maximum page size is 500.
2. For the next page, send `{"provider":"example","offset":500,"version":"<returned version>"}`. The zero-based offset is relative to the **matching** rules. For a fresh search on the same version use `{"provider":"example","search":"example.org","version":"<returned version>"}`. Search is a case-insensitive substring, at most 256 UTF-8 bytes. `rules: []` means no rows at that offset.
3. For the whole file, `POST /api/rules/preview/export` with `{"provider":"example","version":"<returned version>"}`. This returns `text/plain; charset=utf-8`, as an attachment, with no search, offset or limit. The export validates before starting to send content. The text is in source order for YAML/text, encoded range order for IP MRS, and deterministic trie order (not alphabetical) for domain MRS.

A continuation requires the version from the first page. The server checks the selector, resolved source and bytes each time; a changed source returns HTTP 409 with `code: source_changed`. Reopen from the first page. A stale catalog selection instead requires reloading the catalog and selecting the item again. Remote sources can be fetched on each request; there is no long-lived copy of the decoded rules in server memory. Overlapping previews and exports share the preview work limit; wait briefly if a request returns 429.

## Limits

Source bytes are capped at 8 MiB. YAML (`payload` sequence of scalars) is limited to 2 MiB of input to bound its parser tree. All formats limit decoded output to 200,000 rows, 64 KiB per rule and 24 MiB including newline separators; the MRS decoder also enforces its wire-format limits. Oversized or invalid decoded data fails rather than falling back to another format or downloading partial content. A failed transfer after a successful response (for example a network disconnect) should be retried.
