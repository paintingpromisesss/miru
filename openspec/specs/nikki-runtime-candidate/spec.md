# nikki-runtime-candidate Specification

## Purpose

Recreate and validate the effective Nikki profile privately before writing a candidate.

## Requirements

### Requirement: Build the effective Nikki candidate without side effects
The candidate builder SHALL apply the installed UCI mixin generator using the same upstream merge ordering and normalization, including prefix routing and removal of obsolete mixin entries. It SHALL not publish either profile or modify the active controller.

#### Scenario: An inline provider or managed route is removed
- **WHEN** a candidate drops an entry and the existing profile can be reproduced
- **THEN** the reconstructed candidate uses only the new mixin and the inherited base and UCI entries

### Requirement: Validate an isolated candidate before publication
The builder SHALL reject unavailable sources, unexpected merge differences, or a failed Mihomo config test before returning a publishable result.

#### Scenario: The running profile cannot be reproduced
- **WHEN** the installed generator and inputs disagree with the running profile
- **THEN** the builder returns a diagnostic error and leaves working files unchanged
