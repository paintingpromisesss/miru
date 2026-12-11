# config-revisions Specification

## Purpose

Publish complete configuration safely, reject stale route edits and preserve an externally updated revision during recovery.

## Requirements

### Requirement: Configuration is published atomically with a usable backup
Miru SHALL persist a recovery backup before replacing working configuration and SHALL preserve the source file ownership and permission bits on successful saves and restores.

#### Scenario: Failure before publication
- **WHEN** candidate publication fails after a backup is staged
- **THEN** the source remains complete and its prior bytes are recoverable from the backup

### Requirement: Stale mutations do not edit another revision
Miru SHALL expose a source revision, require it for configuration edits and require the expected source rule for a positional update, deletion or move. API indices SHALL NOT silently address another rule when the input contains invalid entries.

#### Scenario: A second client sends an edit based on old data
- **WHEN** a client sends an outdated revision or mismatched expected rule
- **THEN** the operation returns a conflict without writing or applying configuration
- **AND** the editor refreshes and asks for a new action without retrying the old one

#### Scenario: Someone edits the file during apply
- **WHEN** runtime apply fails and the source has changed since Miru published its candidate
- **THEN** Miru does not overwrite that newer source on rollback
