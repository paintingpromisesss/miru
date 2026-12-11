# release-artifacts Specification

## Purpose
Build and publish consistent, integrity-bound Miru bundles whose install behavior can be verified before users receive them.

## Requirements

### Requirement: Use a shared release build contract
Makefile, CI and release SHALL use a common Linux build contract for filenames, target flags, version stamping and embedded offline CSS. The CSS toolchain SHALL use a committed dependency lockfile. An RC build SHALL be able to stamp a version file without editing the tracked `VERSION`. Bundle validation SHALL include the installer and both init assets.

#### Scenario: Build the installation bundle
- **WHEN** the release build runs for a validated VERSION
- **THEN** it produces the canonical `amd64`, `arm64`, `arm`, `mips` and `mipsle` Linux assets and stamps the same VERSION into each; the installer selects these exact names
- **AND** bundled UI styles load without a CDN or remote fonts, and `install.sh`, `miru.init` and `miru.service` pass their respective checks

### Requirement: Publish only valid compressed variants
A `-upx` asset SHALL be staged for publication only if both compression and `upx -t` succeed for that exact file.

#### Scenario: Compression or its check fails
- **WHEN** compression or `upx -t` fails on a target
- **THEN** the candidate `-upx` file is excluded from both the bundle and its manifest, never replaced by a renamed uncompressed copy, and the omission is reported

### Requirement: Bind the exact bundle contents by checksum
Every published bundle SHALL carry a checksum manifest for the exact distributed payloads, including VERSION, the installer, both init assets and all shipped binaries. Publication SHALL confirm exact membership and hashes and bind the acceptance evidence to the manifest digest. The manifest SHALL NOT be treated as proof of publisher authenticity; detached signatures remain backlog work under `MIR-032`.

#### Scenario: Accepted output is modified after acceptance
- **WHEN** any staged asset, the manifest, or the bound release identity differs from what was accepted
- **THEN** publication stops without making the altered bundle public

### Requirement: Use one least-privileged release writer
All GitHub Actions dependencies SHALL be pinned by full commit SHA. Only the protected publishing job SHALL have release-write permissions. There SHALL be one serialized writer; reruns SHALL preserve public releases and tags rather than delete, force-move, or overwrite them.

#### Scenario: Identical or conflicting rerun
- **WHEN** a run encounters an existing public release
- **THEN** it is a no-op if commit, release classification and exact asset bytes match, and a blocking conflict otherwise, without changing that release or tag

### Requirement: Gate publication on offline and platform acceptance
Publication SHALL require passing reproducible offline regression checks and recorded acceptance of the exact accepted candidate on real systemd and OpenWrt/procd environments. Evidence SHALL be bound to the commit and manifest digest. Emulated OpenWrt results SHALL identify the image and architecture; shell and command fixtures SHALL NOT count as procd acceptance.

#### Scenario: OpenWrt evidence is missing or incomplete
- **WHEN** the fixture suite passes but installation, upgrade and rollback on an OpenWrt device or booted OpenWrt guest remain untested for the candidate
- **THEN** the release gate remains blocked and the evidence identifies what is unverified instead of claiming OpenWrt acceptance
