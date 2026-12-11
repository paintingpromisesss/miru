## ADDED Requirements

### Requirement: Match the pinned engine's implicit rule format
For an existing HTTP rule provider with no explicit format, Miru SHALL use the engine's YAML default when presenting the source, matching catalog entries, reusing a provider registration, rotating its cache path or confirming controller metadata.

#### Scenario: An existing rule provider omits its format
- **WHEN** a configured HTTP rule provider has no explicit format
- **THEN** it matches the YAML variant of its source, cannot be reused for MRS, and retains its cache when YAML is made explicit
