# release-installation Specification

## Purpose
Install and update Miru from checksum-verified release assets without losing working settings or service state on failure.

## Requirements

### Requirement: Verify the release before executing any candidate asset
The installer SHALL require a checksum manifest for both online and local bundles. It SHALL validate the manifest and the exact release VERSION, binary variant and init asset before executing the candidate or changing installed Miru state. A local RC SHALL use an explicit `MIRU_ASSET_DIR` and the same manually accepted artifact set that was tested. Checksums SHALL bind exact bytes; the installer SHALL NOT claim that release-adjacent checksums authenticate the publisher.

#### Scenario: Verify an offline bundle
- **WHEN** an operator runs the installer with an explicit `MIRU_ASSET_DIR`, an explicit matching tag and a complete manifest for the requested platform
- **THEN** preflight runs on the staged, checksum-verified bytes without downloading anything

#### Scenario: Install the manually accepted RC artifacts
- **WHEN** an operator installs with `MIRU_VERSION` and `MIRU_ASSET_DIR` pointing at the exact candidate whose manifest and asset digests were accepted through a trusted channel
- **THEN** the installer consumes that same unmodified set and does not substitute a different build or version

#### Scenario: Reject missing or inconsistent verification inputs
- **WHEN** the manifest is missing, invalid, contains a missing, duplicated or unexpected entry, an asset differs from its digest, or the manifest VERSION does not match the selected tag
- **THEN** installation exits nonzero with an actionable error before candidate execution, leaving installed files and service state unchanged

### Requirement: Respect operator settings during install and migration
The installer SHALL prefer explicitly supplied supported `MIRU_*` settings over saved values and use defaults only after resolving overrides and migration. A terminal SHALL remain interactive for unset options unless `--yes` is used; no-terminal runs SHALL NOT prompt.

#### Scenario: Legacy Nikki migration preserves the listening port
- **WHEN** saved legacy settings qualify for automatic Nikki migration and no port override is supplied
- **THEN** the installer uses Nikki defaults for obsolete mode-dependent settings, preserves the saved port and does not edit the Nikki or Mihomo YAML

#### Scenario: Explicit settings win
- **WHEN** explicit mode, port or other supported settings conflict with saved values, including during reconfiguration
- **THEN** explicit settings win and are validated rather than silently replaced; options supplied explicitly are not changed by prompts

#### Scenario: An auxiliary setting leaves prompts active
- **WHEN** a terminal is available, `--yes` is absent and the operator supplies only an auxiliary override such as `MIRU_UPX`
- **THEN** prompts for remaining setup choices and confirmation are still available

### Requirement: Select documented release and platform assets
The installer SHALL support exact `vMAJOR.MINOR.PATCH` tags and `v`-prefixed SemVer pre-release tags without build metadata. `latest` SHALL select only stable releases. Online assets SHALL come from the fixed official GitHub repository. Platform selection SHALL use documented compatible assets and fail clearly for unsupported platforms or missing variants.

#### Scenario: Explicit pre-release and ARM asset selection
- **WHEN** an exact supported pre-release tag is requested on an `armv8l` target with an ARMv7-compatible 32-bit userspace and the CPU features required by `GOARM=7`
- **THEN** the installer selects `miru-linux-arm` or its explicitly selected UPX variant from that exact tag, not an ARM64 binary

#### Scenario: Bounded wget fetch on either platform
- **WHEN** `wget` is used and the remote transfer stalls or repeatedly fails
- **THEN** the installer exits within a documented per-fetch deadline, including retries, without modifying the working installation or retrying with verification disabled

### Requirement: Activate and roll back safely
The installer SHALL work without executing from `/tmp` and SHALL report success only when the service is active, `/healthz` returns the requested version and autostart is enabled. Preflight failures SHALL leave the original state untouched; activation failures SHALL restore previous Miru files, running state and autostart state, or report an explicit rollback failure.

#### Scenario: Install and upgrade with noexec temporary storage
- **WHEN** a checksum-verified candidate on a supported systemd or OpenWrt/procd system passes version and configuration preflight and becomes healthy
- **THEN** installation or upgrade succeeds even when `/tmp` is mounted `noexec`, and the installed service reports the selected version

#### Scenario: Preflight reports the wrong binary version
- **WHEN** a checksum-valid binary reports a different version from its release VERSION
- **THEN** the installer exits before stopping or replacing the incumbent

#### Scenario: Health failure or wrong running version
- **WHEN** the candidate cannot start, `/healthz` never succeeds, `/healthz` returns another version, or enabling autostart fails after activation begins
- **THEN** installation exits nonzero and restores the previous binary, init asset, settings, running and autostart state, or removes new installation files and registration when no previous installation existed
