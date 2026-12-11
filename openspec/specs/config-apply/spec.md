# config-apply Specification

## Purpose
Prevent Miru from writing edits Nikki would ignore or override, and report apply success only when there is evidence of provider readiness.

## Requirements

### Requirement: Nikki preflight precedes configuration writes
Before a Nikki-mode mutation can write configuration, or manual reload can restart Nikki, Miru SHALL check the effective Nikki settings. It SHALL reject core-only operation, disabled mixin file content, UCI rule generation that replaces mixin rules, or an unreadable or invalid preflight result. The error SHALL identify the failing check without exposing credentials.

#### Scenario: Nikki ignores or overrides mixin rules
- **WHEN** a mutation is requested with `core_only` enabled, `mixin_file_content` disabled, or conflicting UCI rule generation enabled
- **THEN** the API rejects it before writing the mixin, updating the backup, deleting cached rules, or attempting restart

#### Scenario: Preflight cannot establish compatibility
- **WHEN** a required Nikki setting cannot be determined reliably during manual reload
- **THEN** the API reports a preflight error and does not restart Nikki

#### Scenario: Standalone mode
- **WHEN** a valid standalone mutation or manual reload is requested
- **THEN** it proceeds without checking Nikki UCI settings

### Requirement: Apply success requires provider readiness evidence
For a changed configuration or manual reload, Miru SHALL require bounded, post-apply readiness evidence for affected rule and proxy providers before reporting applied. A reload `200` or `204`, controller liveness, a saved rule reference, a file on disk, or a provider name alone SHALL NOT count as readiness. Missing, stale, invalid, or unavailable evidence SHALL produce an unconfirmed-apply error if not resolved within the apply deadline.

#### Scenario: Controller acknowledges before providers are ready
- **WHEN** the controller acknowledges reload but an affected provider remains unready or the controller cannot confirm it by the deadline
- **THEN** the API reports that apply was not confirmed and a mutation follows the existing recovery path
- **AND** the UI shows the actionable error rather than an applied-success message

#### Scenario: A provider changes without changing name
- **WHEN** a provider's source or settings change and the controller still exposes only the old provider state
- **THEN** that state does not confirm apply

#### Scenario: Affected providers are ready
- **WHEN** reload or restart succeeds and the controller supplies readiness evidence for the affected providers of the applied configuration within the deadline
- **THEN** the API and UI can report applied successfully

#### Scenario: Routing edit affects no provider
- **WHEN** a routing edit neither changes a provider nor introduces or changes a provider dependency
- **THEN** unrelated provider readiness does not block an otherwise successful apply

### Requirement: Saved routing and liveness do not imply runtime apply
The UI SHALL keep saved routing and controller reachability distinct from a confirmed apply outcome.

#### Scenario: Status polling after unconfirmed apply
- **WHEN** an apply cannot be confirmed and the controller later answers a liveness poll or the catalog shows a saved routing reference
- **THEN** the UI does not reinterpret the failed operation as applied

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
