## ADDED Requirements

### Requirement: Refresh exactly the selected configured HTTP provider
Miru SHALL accept manual updates only for an existing configured HTTP rule or proxy provider under the administrator's access and exact Origin policy. It SHALL send one PUT to the corresponding provider on the current controller, using server-resolved credentials. It SHALL NOT change YAML, restart the service, update the catalog, or accept a caller-supplied URL.

#### Scenario: Another click during a slow update
- **WHEN** an administrator requests the same kind/name while its update is pending
- **THEN** a second update is not issued and the pending action is visible

#### Scenario: An unsupported provider or untrusted origin
- **WHEN** an action targets an inline/file/unknown provider or comes from an unauthorized client
- **THEN** it is rejected without contacting the controller

### Requirement: Present scoped controller evidence
After a successful PUT, Miru SHALL reread the selected provider's status, return only its identity, count and reported update time, and distinguish unconfirmed status, timeout and failure from success. The UI SHALL show the action only for eligible HTTP providers and SHALL NOT repaint a different view or claim the contents changed.

#### Scenario: One provider succeeds
- **WHEN** the controller accepts the update and reports the requested HTTP provider and its ready entries
- **THEN** only that provider's controls and status are updated

#### Scenario: Status lookup fails after a successful update
- **WHEN** the PUT succeeds but provider evidence is absent or invalid
- **THEN** the UI reports that the controller accepted the action but the result cannot be confirmed
