## ADDED Requirements

### Requirement: Check-config and serving share startup validation
Miru SHALL validate an unambiguous standalone configuration path, a readable YAML mapping, listener and proxy settings before either starting the service or reporting a successful check. Check-only execution SHALL NOT create the cache directory, contact the controller or bind a socket.

#### Scenario: An invalid input is rejected consistently
- **WHEN** a relative standalone path, non-mapping YAML, invalid listener or malformed proxy setting is supplied
- **THEN** both entry points reject it without making a network request or reporting success

### Requirement: Reload uses the current profile and controller
Miru SHALL use the same current run-profile generation for the discovered Nikki controller address and secret, honor explicitly configured overrides, and build manual reload expectations from the currently saved configuration.

#### Scenario: A runtime profile appears or changes
- **WHEN** Nikki creates or replaces the generated configuration with a different controller port or secret
- **THEN** the next readiness probe uses the new pair without requiring Miru to restart

#### Scenario: A user edits the source outside Miru
- **WHEN** a manual reload is requested after an external edit
- **THEN** reload confirmation uses the edited source, not a startup document

### Requirement: Runtime confirmation distinguishes saved, loaded and ready
Miru SHALL distinguish saved configuration, acknowledgement plus runtime routing evidence, and readiness of affected providers. Nikki readiness SHALL additionally require the generated profile to reflect the relevant added, changed and removed routing elements and the nftables hooks required by the active transparent-proxy settings. Missing evidence SHALL fail closed. Recovery failure SHALL be distinct from initial failure.

#### Scenario: Deleting the last managed rule
- **WHEN** the generated or active configuration still contains a deleted managed rule
- **THEN** the change is not reported as applied even when no managed rules remain

#### Scenario: Incomplete restart
- **WHEN** the controller returns but a managed group field, provider definition or required nftables hook is still stale
- **THEN** the timeout produces an unconfirmed apply rather than success

#### Scenario: Recovery cannot be verified
- **WHEN** a failed apply is followed by a failed recovery apply
- **THEN** the response distinguishes an unconfirmed recovery from successful recovery
