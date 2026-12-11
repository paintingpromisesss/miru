# request-limits Specification

## Purpose

Bound JSON and preview work while allowing committed runtime changes to finish independently of browser requests.

## Requirements

### Requirement: Bound incoming HTTP work
Miru SHALL reject API request bodies larger than 1 MiB and multiple JSON values without executing the operation. HTTP server reads, writes and idle connections, as well as requests to remote services, SHALL have finite deadlines.

#### Scenario: A second object follows a valid edit
- **WHEN** a client sends one valid edit followed by another JSON value
- **THEN** Miru rejects the request before changing the configuration or running apply

### Requirement: Bound concurrent previews
Miru SHALL limit concurrent previews to a positive configurable number. Requests beyond this limit SHALL receive 429, and cancellation SHALL release the slot when request-owned processing ends.

#### Scenario: Preview slots exhausted
- **WHEN** all configured previews are busy and another preview is requested
- **THEN** it is rejected without opening a new upstream; another preview can start after a canceled request exits

### Requirement: Finish committed mutations independently
Miru SHALL bound each post-commit apply and recovery by its own deadline independent of the original request's cancellation.

#### Scenario: The browser disconnects during apply
- **WHEN** the server has committed an edit and the caller disconnects
- **THEN** the pending apply or necessary recovery continues under its own deadline and preserves transaction ordering
