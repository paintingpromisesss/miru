## ADDED Requirements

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
