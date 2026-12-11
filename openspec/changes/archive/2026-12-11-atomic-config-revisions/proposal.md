## Why

Miru currently replaces the working YAML before writing its backup, can silently change access metadata, and identifies visible rules by array position alone. An edit from a stale browser tab can therefore overwrite unrelated routing changes.

## What Changes

- Stage a complete file and publish only after a recovery backup is available. Preserve existing file ownership and mode on save and restore.
- Expose an opaque configuration revision and require it on configuration mutations. Positional operations also identify the exact expected rule.
- Refresh the editor on a conflict without replaying the old mutation.

## Capabilities

### New Capabilities
- `config-revisions`: verified backup ordering, file replacement, optimistic edits and conditional recovery.

### Modified Capabilities

## Impact

Configuration and rules APIs, the browser editor and file persistence. This is MIR-015. Does not change the Nikki restart strategy or claim platform acceptance.
