# Tasks

## 1. Shared build and test inputs

- [x] 1.1 Unify Makefile, CI and release build inputs (consume the agreed `MIR-001` toolchain); check all five output names, target settings, version linker stamp and native `-version` with a non-default test tag. Confirm the installer mapping uses `miru-linux-arm`.
- [x] 1.2 Lock the CSS toolchain and wire bundling through the common build without modifying the checkout; build with provisioned caches and egress blocked, then verify the built server's UI loads its styles without external assets or smoke-test substitutions.
- [x] 1.3 Establish and document a single offline test entry point using pinned tools and disposable roots. Verify both shell dialects are invoked, network egress is denied, and the staged `install.sh`, `miru.init` and `miru.service` pass shell and unit checks.

## 2. Authentication and installer behavior

- [x] 2.1 Require the manifest and strict checksum selection for online and offline bundles. Verify valid inputs pass and missing/malformed/duplicate/missing-row manifests, changed VERSION, binary or init bytes, wrong selected tag and a missing local asset directory stop before candidate execution or service/file mutation. Do not require `usign`, a pin or a signature file.
- [x] 2.2 Implement common tag validation, stable-only `latest`, fixed official repository URLs, BusyBox-compatible wget deadline and `armv8l` asset mapping. Check stable, pre-release and invalid tags, each architecture/variant, unavailable variants and elapsed time on a loopback stall. Document supported tags, watchdog prerequisites and ARM assumptions.
- [x] 2.3 Resolve explicit/saved/default settings by presence; keep legacy port unless overridden and retain prompts for unset settings. Use isolated Nikki and standalone fixtures plus a PTY to check conflicts, explicit empty optional values, missing TTY, `--yes`, `--configure`, auxiliary-only overrides and byte-unchanged YAML.
- [x] 2.4 Run read-only preflight from private executable staging and guard file, service and autostart rollback. Check rejection before mutation for wrong `-version` and invalid config; exercise noexec staging, start/health/version/enable failures, fresh cleanup, retained recovery copies on restore failure, and preservation of running/stopped and enabled/disabled states.
- [x] 2.5 Document manual same-artifact acceptance: compare the exact installer, manifest and asset digests through a trusted channel, use `MIRU_VERSION` plus an explicit `MIRU_ASSET_DIR` for a locally verified RC, and keep checksum limits (integrity, not publisher authenticity or freshness) explicit. Walk through the procedure using only test inputs and confirm release-adjacent checksums alone cannot establish trust.

## 3. Bundle and publishing gates

- [x] 3.1 Assemble the canonical manifest with VERSION, source commit, installer, init assets and binaries; test exact membership and digest checks, including compression/check failures that omit `-upx`. Verify real `upx -t` on every retained variant.
- [x] 3.2 Consolidate publication into one serialized protected writer, pin Actions and restrict permissions. Exercise a local fake publisher for missing evidence, wrong candidate binding, partial draft retry, identical public rerun and tag/asset/classification conflicts. Assert no deletion, force move, overwrite or public transition on failure.
- [ ] 3.3 Document the candidate acceptance checklist and evidence handoff. Rehearse on a systemd VM and a booted OpenWrt image or device with real BusyBox/procd using test candidates; record image, architecture, mount flags, version, service and rollback outcomes. Check the gate rejects substitute shell-fixture evidence and stops if either platform is missing.

## Release follow-up (separate maintainer authorization)

- Acceptance requires `MIR-001` and manually accepted same-artifact digests. Record fresh install, upgrade, reboot and HTTP failure/wrong-version rollback on the exact candidate in systemd and OpenWrt/procd, plus OpenWrt legacy migration. State what was not tested; a fixture-only rehearsal cannot clear the production gate.
- Detached release signatures, independent key distribution and rotation remain `MIR-032` backlog work. They must not weaken the mandatory checksum comparison when added.
- Do not ship a passwordless LAN access policy change without the explicit approval and migration checks in `secure-admin-and-preview` (MIR-004). Include an upgrade from the documented `MIRU_NO_AUTH=1` LAN setup in candidate acceptance.
- The protected publisher can act only after separately authorized approval and validation of the exact candidate. This proposal does not authorize key generation, signing, or publication.
