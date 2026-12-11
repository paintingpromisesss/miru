## Context

The group API already patches YAML by presence but lacks the aggregate flag; the browser currently synthesizes default values in some selects. Filters in Mihomo v1.19.32 are .NET-style patterns, not JavaScript or Go RE2.

## Goals / Non-Goals

Preserve omitted YAML, allow deliberate filter removal, and validate both provider and group filters before publishing. Retain the current response shape for catalogs and the redaction contract. Do not execute regexes, contact a controller for validation, change cache identity/cooldowns, or migrate existing configurations.

## Decisions

1. Add a pointer for `include-all` next to independent flags. Expose all three and the `sticky-sessions` strategy without resubmitting untouched settings. An empty filter in a patch removes its YAML key; omission or null keeps it.
2. Use `github.com/dlclark/regexp2` v1.12.0, options None, compiling each backtick-separated segment. This matches [Mihomo group code](https://github.com/MetaCubeX/mihomo/blob/v1.19.32/adapter/outboundgroup/groupbase.go) and [provider code](https://github.com/MetaCubeX/mihomo/blob/v1.19.32/adapter/provider/provider.go), unlike JavaScript or RE2. Keep the error local to the field/segment and do not echo user input.
3. The provider selector has one direct/default path; opening a form retains an explicit stored DIRECT or an undiscovered target. Accept an empty URL input only when retaining a configured secret or using a file provider. UI category normalization never changes server-issued item IDs.
4. Unknown existing balancing strategies remain visible; only a deliberate edit may replace one.

## Risks / Trade-offs

The regex parser adds code to the binary but avoids rejecting lookarounds or accepting invalid data. Pin the version matching the supported core, test without changing latency by not evaluating patterns. A redacted URL must not be copied back into writes.
