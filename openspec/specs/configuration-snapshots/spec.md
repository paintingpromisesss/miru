# configuration-snapshots Specification

## Purpose

Expose one immutable configuration generation to concurrent readers without holding the writer during I/O.

## Requirements

### Requirement: Read configuration from one complete generation
Miru SHALL use a published immutable view for configuration-dependent reads and SHALL detect changes to the editable source and effective Nikki profile without reparsing unchanged files. Status polling SHALL use the published credentials without reparsing YAML.

#### Scenario: An external editor replaces the source
- **WHEN** a new valid configuration atomically replaces the old file
- **THEN** the next configuration read returns the new state; readers already using the previous generation see no mixture of generations

#### Scenario: External input is temporarily invalid
- **WHEN** a changed file cannot be parsed as a configuration mapping
- **THEN** the read reports a failure without publishing a partial generation

#### Scenario: Fetch or output is blocked
- **WHEN** a catalog or preview request is blocked on an upstream or a client
- **THEN** unrelated status and fast local mutations can finish before that request completes
