# regression-ci Specification

## Purpose

Run reproducible software checks and isolate explicitly requested live catalog verification.

## Requirements

### Requirement: Software regression tests remain independent of live catalog data
CI SHALL run Go static checks, Go fixture tests under the race detector with coverage, and the Chromium smoke fixture. It SHALL use the normal release build entry point for Linux amd64, arm64, arm, mips and mipsle.

#### Scenario: An upstream catalog is unavailable
- **WHEN** normal regression checks run without live opt-in
- **THEN** they do not depend on upstream catalog availability

### Requirement: Live upstream checks explicitly report failures
Miru SHALL isolate live network tests behind explicit opt-in and SHALL report an upstream fetch error as failure.

#### Scenario: Live check fails to retrieve the catalog
- **WHEN** an explicitly requested live check receives a network or HTTP error
- **THEN** the test and workflow fail with a diagnostic result
