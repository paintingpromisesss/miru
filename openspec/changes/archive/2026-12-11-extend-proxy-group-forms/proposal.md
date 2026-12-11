## Why

MIR-024 closes gaps between editable group settings and Mihomo's actual YAML syntax. A group can already include every outbound or use sticky balancing, yet these choices are not exposed reliably. Blank categories and a duplicated DIRECT entry also make routine actions ambiguous.

## What Changes

- Round-trip independent include flags, sticky balancing and presence-aware filters. Reject invalid Mihomo filters before a configuration write.
- Distinguish an empty new HTTP provider from a redacted existing URL and avoid duplicate DIRECT choices.
- Use one normalized category identifier for menu, count, filter and row within the selected source. Keep preview/install IDs tied to that source's response.

## Capabilities

### New Capabilities
None.

### Modified Capabilities
- `routing-integrity`: advanced group controls and filter syntax.
- `provider-editing`: valid source selection, URL presence and provider filters.
- `ruleset-preview`: catalog category identity within the selected source.

## Impact

Go config editor, embedded UI, HTTP and browser regressions. Use the same regexp2 compiler as Mihomo for syntax checking; never match user regexes in Miru. No router operations, route rewrites or migration.
