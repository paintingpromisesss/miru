## ADDED Requirements

### Requirement: Operators manage inline rulesets and routing together
Miru SHALL support create, edit, preview, export, disable, re-enable with chosen target/placement and deletion from Lists on standalone and compatible Nikki configurations. Payload and route changes SHALL be subject to one revision and committed atomically. Disabling SHALL retain the full payload, while disabling or deleting SHALL remove the matching direct routes and generated QUIC block without rewriting unrelated routes.

#### Scenario: Temporarily disable and re-enable a ruleset
- **WHEN** an operator disables routing for an inline set and later re-enables it at a different priority
- **THEN** the payload remains intact and the chosen route appears at its new position with its chosen target

#### Scenario: A stale or invalid edit
- **WHEN** the original revision changes or a submitted payload row is invalid
- **THEN** the configuration remains unchanged and the UI reports the conflict or one-based line diagnostic

### Requirement: Inline preview reads the configured payload
Miru SHALL page, search and export a registered inline ruleset directly from its ordered payload without opening a ruleset file or fetching a ruleset URL.

#### Scenario: Preview without a cache or remote source
- **WHEN** a configured inline set is selected by provider name
- **THEN** preview and export return the payload in its original order, and a changed payload rejects the previous version
