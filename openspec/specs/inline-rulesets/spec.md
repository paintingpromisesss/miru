# inline-rulesets Specification

## Purpose

Store, inspect and route user-created classical rule sets directly in versioned Miru YAML.

## Requirements

### Requirement: Classical inline sets persist in the active YAML
Miru SHALL store a named inline classical provider in standalone or Nikki editable YAML without path, URL, interval, or cache operations.

#### Scenario: An inline set is created or edited
- **WHEN** a compatible controller and valid payload are available
- **THEN** the exact ordered payload persists with type inline and behavior classical

### Requirement: Inline validation precedes publication
Miru SHALL refuse an unsupported or unconfirmed Mihomo version, conflicting Nikki preflight, and invalid payload before publishing. Malformed rules and forbidden routing constructs SHALL include the original one-based row.

#### Scenario: A route destination is included in payload
- **WHEN** a user submits a row containing a route destination, forbidden provider reference or malformed expression
- **THEN** the server identifies the row and does not change the YAML

### Requirement: Inline apply requires exact rule count
A readiness report SHALL not confirm an inline provider when its rule count differs from the submitted payload count.

#### Scenario: The controller drops a rule
- **WHEN** runtime reports a count lower or higher than the candidate count
- **THEN** the configuration is not reported as successfully applied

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
