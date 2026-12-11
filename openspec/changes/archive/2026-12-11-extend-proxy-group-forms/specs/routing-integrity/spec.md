## ADDED Requirements

### Requirement: Advanced group controls preserve stored settings
Miru SHALL support `include-all`, `include-all-proxies`, `include-all-providers`, and the load-balance strategy `sticky-sessions`. A group edit SHALL validate supplied filter and exclude-filter segments using Mihomo syntax, preserve untouched fields and remove an optional filter on explicit empty input.

#### Scenario: Independent include options
- **WHEN** a user enables the aggregate flag or a separate include flag, or selects sticky-sessions
- **THEN** only changed group fields are sent and their values round-trip through YAML

#### Scenario: Explicit filter clear
- **WHEN** a user clears a group filter but leaves its exclusion unchanged
- **THEN** only the cleared filter is removed; reopening and saving without edits changes neither field

#### Scenario: Multiple filter patterns
- **WHEN** a submitted filter has backtick-delimited segments
- **THEN** supported lookarounds and inline flags are accepted and a malformed segment rejects the entire edit before writing
