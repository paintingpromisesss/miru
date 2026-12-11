# Proposal

## Why

The installer trusts checksums from the same place as the binaries, runs the candidate from `/tmp`, and can lose explicit settings or reset the legacy port during Nikki migration. Makefile, CI and two release-writing workflows disagree on how to build and publish what the installer consumes. `MIR-011` and `MIR-012` address this as one release-to-install contract; `MIR-001` remains a prerequisite for release acceptance, not work in this change.

For v1.0.1, checksum binding is the release trust gate. Detached signatures, an independent key channel and rotation are deferred to the `MIR-032` backlog item; this change does not require a verifier, a pinned key or any signature tool.

## What Changes

- Preserve explicitly supplied `MIRU_*` settings over `miru.env`, and retain the old port during automatic migration unless overridden. Keep interactive prompts available for settings not supplied by the operator.
- Document exact pre-release tags and the `armv8l` compatibility rule. Bound `wget` downloads; run preflight on an executable filesystem even when `/tmp` is `noexec`. Restore previous service state on failed activation or incorrect `/healthz` version.
- **BREAKING:** Require a checksum manifest for GitHub and local bundles alike, with an exact `VERSION`, the fixed official repository and an explicit `MIRU_ASSET_DIR` for a manually accepted RC. Checksums bind exact bytes but do not claim publisher authenticity. Failed verification never stops or replaces the installed service.
- Share the build contract for `miru-linux-arm` and the other targets, version stamping, build flags, and bundled offline CSS. Validate the two init assets and publish only genuine, tested UPX variants.
- Use one release writer with SHA-pinned Actions and narrowly scoped write access. A rerun must not delete or overwrite a published release; installer edits ship with a new version, not through an asset refresh. Publication keeps evidence and digest gates without destructive operations.

## Capabilities

### New Capabilities

- `release-installation`: checksum-verified release installation, settings migration, verification, and rollback on systemd and OpenWrt/procd.
- `release-artifacts`: shared build contract, checksum-bound bundle assembly, and repeatable publication and acceptance checks.

### Modified Capabilities

## Impact

`scripts/install.sh`, `scripts/miru.init`, `scripts/miru.service`, `Makefile`, `scripts/build.sh`, `VERSION` consumption, `cmd/miru` version stamping, the CSS build under `web/`, GitHub Actions, installation documentation, and offline/release acceptance tests. No Nikki or Mihomo configuration mutations, key creation, signing, or publication are authorized by this proposal.
