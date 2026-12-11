# nikki-hot-apply Specification

## Purpose

Apply eligible routing changes without restarting while keeping a checked fallback and conditional recovery path.

## Requirements

### Requirement: Hot apply is limited to validated routing changes
Miru SHALL validate an effective Nikki candidate before changing the source. It SHALL use one non-force controller reload only for allowlisted routing differences; changes to DNS, listeners, TUN, ports, controller, or other sections SHALL select the normal restart.

#### Scenario: An allowlisted route changes
- **WHEN** the installed Nikki profile is reproducible and ready for hot apply
- **THEN** Miru atomically publishes the validated runtime profile and verifies the active routing, provider evidence and process/firewall identity

### Requirement: Nikki apply supports bounded fallback and recovery
Miru SHALL perform no more than one fallback restart for the candidate and SHALL restore the prior source and effective state after a failed apply when doing so cannot overwrite a more recent change.

#### Scenario: Hot reload and fallback fail
- **WHEN** the candidate fails both hot and restart readiness
- **THEN** Miru attempts verified recovery of the previous revision and reports any separate rollback failure
