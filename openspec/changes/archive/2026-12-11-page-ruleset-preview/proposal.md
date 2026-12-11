## Why

MIR-018: previews currently decode an entire ruleset into strings, send every line as JSON, and render all of it even when the user only wants one rule. On a router this consumes RAM and bandwidth.

## What Changes

- Cap preview pages at 500 lines, filter over the full source, and bind subsequent pages to the source version.
- Provide a separate protected POST for complete text export; validate before starting and stop on cancellation.
- Keep existing selector, authentication, and format-validation contracts. Preserve ruleset contents but use deterministic encoded order for MRS so the API need not retain and sort every string.
- Replace client-side full-list rendering with a page, debounced search, and explicit full download.

## Capabilities

### New Capabilities

### Modified Capabilities
- `ruleset-preview`: limited full-source search and paging, deterministic source order, streamed complete export.

## Impact

Ruleset preview/export endpoints, source visitors, embedded preview dialog, browser and API tests. No change to config, services, provider fetch policy or ordinary DecodeMRS callers.
