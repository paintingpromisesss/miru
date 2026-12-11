## Why

Custom rules should be stored in a named classical provider without a separate file, subscription URL, or database.

## What Changes

- Add revision-protected server CRUD for local inline rule providers.
- Reject unsupported core versions and malformed rows before persisting.
- Confirm the exact affected provider rule count after runtime application.

## Capabilities

### New Capabilities
- `inline-rulesets`: inline provider persistence and validation.

### Modified Capabilities

## Impact

MIR-025. Editing, routing controls and paginated preview UI are extended separately in MIR-026.
