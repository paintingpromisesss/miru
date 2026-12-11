# router-memory-acceptance Specification

## Purpose

Measure comparable Miru preview memory on a low-memory OpenWrt ARM64 test platform.

## Requirements

### Requirement: Offline paired preview measurement
The measurement tool SHALL exercise a normally authenticated first-page preview against private instances that it starts on loopback, using identical local fixtures for both versions. It SHALL preserve process-specific VmRSS and RssAnon before, repeatedly during, and after single and paired previews, recording raw samples and run identity. It SHALL flag incomplete runs, not infer real hardware acceptance from workstation results.

#### Scenario: Compare two test binaries
- **WHEN** an operator supplies regular baseline and candidate binaries and the two verified MRS files on the same host
- **THEN** the tool gathers a fresh-process sample series for each version, fixture size and concurrency of one or two, without contacting any production service or modifying router settings

#### Scenario: Missing evidence
- **WHEN** a request, fixture check or sampling operation fails
- **THEN** the run returns nonzero and does not print an acceptance result

### Requirement: Document supported memory controls
The operator guide SHALL describe GOMEMLIMIT as a soft Go runtime memory target, not a hard cap on RSS, give configurations for procd and systemd, and recommend starting with a regular binary on low-memory routers.

#### Scenario: Review an ARM64 result
- **WHEN** a maintainer checks the 44,096-domain run
- **THEN** they can compare peak RssAnon increases under each concurrency level and review warm cycle trends and independent kernel/OOM evidence before accepting the hardware gate
