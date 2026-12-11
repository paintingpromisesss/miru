# apply-diagnostics Specification

## Purpose

Correlate configuration and provider operations with bounded, secret-free stage evidence.

## Requirements

### Requirement: Apply traces correlate the operation without exposing private data
Configuration apply, manual reload and provider refresh SHALL emit the same operation ID in the admin UI and local logs. Their bounded traces SHALL report opaque revision, method/reason, stage durations, provider readiness, fallback and rollback when available. They SHALL contain only allowlisted metadata; raw configs, URLs, credentials, names, bodies and external error messages are forbidden.

#### Scenario: The UI inspects a completed operation
- **WHEN** an administrator requests its operation ID while the record is retained
- **THEN** the returned trace and log events share that ID and contain only bounded, allowlisted metadata

#### Scenario: A second operation starts
- **WHEN** another admin requests diagnostics for a still-retained operation ID
- **THEN** that exact operation can be inspected without accidentally showing outcome data for the newer operation

### Requirement: Diagnostic evidence preserves the first failed stage
The trace SHALL keep the first failing stage and safe failure class even if fallback or recovery completes. An unsuccessful rollback SHALL be distinct from initial failure, successful recovery and a newer revision left untouched.

#### Scenario: Initial apply is rejected
- **WHEN** UCI preflight conflicts, the candidate is invalid, the controller is unavailable, or providers remain unready
- **THEN** the first failing stage distinguishes the respective causes without requiring access to the private configuration

#### Scenario: Hot reload falls back
- **WHEN** a single fallback restart succeeds or fails
- **THEN** its outcome is observable independently of the original hot-reload failure

#### Scenario: Rollback fails
- **WHEN** restoration or recovery apply fails
- **THEN** the first failure and subsequent rollback outcome are both retained
