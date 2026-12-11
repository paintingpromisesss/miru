## Context

An authenticated POST resolves a catalog item or configured provider; the bytes are limited by the existing 8 MiB source cap. MIR-014 limits concurrent previews; MIR-017 introduces the cancellable MRS visitor.

## Goals / Non-Goals

Bound retained result strings, protect page identity when the source changes, and export a complete list without making the server assemble a second full-text payload. No server-side cursor/session cache and no new URL/file selectors.

## Decisions

- Pages use zero-based offsets into case-insensitive substring matches; count is the total rules and matched is total matches. A hash binds bytes, format and resolved selector/source identity. After page one supply the version, or obtain page one anew; changes return 409. Refetching remote content trades bandwidth for bounded persistent memory and fresh-source detection.
- Traverse compressed/raw MRS with VisitMRS, not DecodeMRS. Text visitors split line by line. YAML accepts a bounded payload sequence; limits on input, rules, single row and decoded size apply before expensive output. Filtered pages retain at most 500 matching strings.
- Export validates fixed source bytes in full before sending its attachment headers. A second traversal writes bounded chunks and checks client cancellation or write errors. The same guard and request-slot policy protects both routes. Export and preview follow identical order, not a global alphabetical sort of a complete domain trie.
- The dialog renders one page; debounced searches use the source version and AbortController. Late responses cannot overwrite another modal. Prefer a streamed file download when a browser file picker supports it; elsewhere allow one bounded Blob download, not DOM rendering of every rule.

## Risks / Trade-offs

Global sorting isn't retained for wire-format domain preview/export; all rules are preserved in deterministic trie order. A remote source may change before a second page; the UI asks to start again. A complete export traverses twice to avoid emitting a partial success on bad data. YAML parser metadata is bounded by the YAML input budget; the zero-materialized-result promise for MRS is stronger.
