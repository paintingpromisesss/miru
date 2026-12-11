# Installer compatibility

- `MIRU_VERSION` defaults to `latest`, which selects a stable release only. To install a pre-release, name the exact tag, for example `MIRU_VERSION=v1.0.1-rc.1`. Tags use `vMAJOR.MINOR.PATCH` with an optional SemVer pre-release suffix and no `+build` metadata. The installer accepts up to 255 bytes per tag. These rules describe what the installer accepts, not which releases exist.
- `armv7l` and `armv8l` select `miru-linux-arm`. The `armv8l` mapping is for a 32-bit environment with the instruction and floating-point support required by Go's `GOARM=7`. It does not select `arm64`. The installer checks that the binary can execute and report the expected version before replacing any files. An unavailable variant fails rather than silently switching variants.
- Online asset fetches use `curl` when available. The fallback requires `wget` with `-T` and a `timeout` applet or command supporting `-s KILL`. Each fetch has a 180-second total limit, including retries. Local `MIRU_ASSET_DIR` bundles do not need a downloader. Both online and offline installs require `SHA256SUMS` and check every consumed asset before candidate execution; see [Trust and verification](#trust-and-verification).

Explicitly supplied installer settings take precedence over `miru.env`. Empty optional credentials clear saved values; empty required settings are invalid. `MIRU_VERSION` and `MIRU_ASSET_DIR` apply only to the current invocation. A terminal remains interactive for unpinned choices unless `--yes` is supplied. Without a terminal the installer does not prompt. `--configure` revisits settings that were not explicitly supplied.

Automatic legacy Nikki migration keeps the saved port and access settings unless explicitly overridden. It replaces obsolete mode-specific defaults and does not edit Nikki or Mihomo YAML.

## Access migration

The installer defaults to password authentication. `MIRU_NO_AUTH=1` or the explicit no-password menu choice works on both loopback and LAN, with a warning that anyone who can reach the listener can administer Miru. A saved passwordless LAN setup remains passwordless on upgrade. Direct HTTP is unencrypted. An HTTPS `MIRU_ADMIN_ORIGIN` requires a password and loopback backend; a wildcard HTTP bind requires an explicit origin. The staged binary validates the chosen settings before any files or services are replaced.

## Trust and verification

Checksums are mandatory. The installer fetches `SHA256SUMS` for the selected tag from the fixed official GitHub repository, or copies it from an explicit `MIRU_ASSET_DIR`. It validates every manifest row and allowlisted flat filename, checks the selected `VERSION` against the manifest and requires its canonical value to equal the selected tag, then checks the selected binary and init asset before executing the candidate. A missing manifest, malformed, duplicate or unexpected row, changed `VERSION`, binary or init bytes, or a `VERSION` that differs from the selected tag stops the installer before candidate execution and before any service or installed-file change. There is no environment variable that selects another manifest or skips verification.

Checksums bind the exact bytes consumed. They do not prove who published those bytes or that they are fresh: a manifest fetched from the same place as the binaries only detects corruption and accidental mismatch. Detached release signatures are deferred to the `MIR-032` backlog item and are not required by this installer.

### Accept the exact artifact manually

Online resolution and checksum comparison cannot establish publisher authenticity. Before running a candidate as root, compare its exact bytes with a digest obtained through a channel the operator already trusts, for example a maintainer-issued release announcement. The accepted unit is the same immutable asset set for one tag: the installer, `VERSION`, `SHA256SUMS`, the matching init asset and the architecture binary.

For a release candidate, build once, record the manifest digest and asset hashes, and use that same unmodified set for platform acceptance and installation. Do not rebuild between acceptance and installation, and do not mix files from another candidate even when their versions look the same. A local directory is trusted only after this manual same-artifact check:

```sh
MIRU_VERSION=v1.0.1-rc.1 MIRU_ASSET_DIR=/path/to/verified-candidate sudo sh ./install.sh
```

Build an RC once from a clean checkout without changing the tracked `VERSION`:

```sh
rc=v1.0.1-rc.1
printf '%s\n' "$rc" > /tmp/miru-rc-version
MIRU_VERSION_FILE=/tmp/miru-rc-version make build-linux
rm -rf /tmp/miru-rc-bin /tmp/miru-rc-candidate
mkdir -p /tmp/miru-rc-bin
mv miru-linux-* /tmp/miru-rc-bin/
python3 scripts/assemble_bundle.py \
    --bin-dir /tmp/miru-rc-bin \
    --out /tmp/miru-rc-candidate \
    --version /tmp/miru-rc-version \
    --commit "$(git rev-parse HEAD)"
```

Record `sha256sum /tmp/miru-rc-candidate/SHA256SUMS` and the asset hashes, then use `/tmp/miru-rc-candidate` as the `MIRU_ASSET_DIR` for every acceptance run and the final install. Rebuilding invalidates that acceptance.

An installer copied from the release alone cannot authenticate itself: whoever controls that source can change the installer and the checksums together. A second file attached to the same release is not an independent channel.

### Offline transfer

Download the bundle on a connected machine: `VERSION`, `SHA256SUMS`, `install.sh`, the matching `miru.init` or `miru.service`, and the architecture binary. Record and compare their digests through the trusted channel described above, transfer the directory, and run the verified local installer with an explicit tag and asset directory:

```sh
sudo env MIRU_VERSION=v1.0.1-rc.1 MIRU_ASSET_DIR=/path/to/bundle sh ./install.sh
```

Local and online bundles use the same manifest, tag and asset checks. For `latest`, the local or remote `VERSION` is only an untrusted locator until it is rechecked against the manifest and the selected tag.

### Replay and legacy bundles

Checksums detect changed bytes, not replay or downgrade. A compromised `latest` locator can select an older valid release. Set `MIRU_VERSION` to an exact tag when the installed version matters; the installer does not claim freshness or downgrade prevention. Legacy bundles without a `SHA256SUMS` entry are rejected; there is no unsigned or checksum-free fallback.

Detached signatures, independent key distribution and rotation remain backlog work under `MIR-032`. Until that is implemented, release trust at the publisher boundary depends on the operator's manual same-artifact acceptance, not on a tool shipped in the bundle.

### Test the procedure with disposable inputs

Provision the pinned BusyBox, then run:

```sh
BUSYBOX=/path/to/busybox sh scripts/test-offline.sh
```

`scripts/test_installer.py` builds disposable manifests in an isolated installer copy and exercises valid and rejected bundles: missing or malformed manifests, missing or duplicate rows, changed `VERSION`, binary or init bytes, a manifest `VERSION` that differs from the selected tag, and an explicit asset directory that does not exist. These runs prove the installer rejects the listed bad inputs; they do not establish publisher authenticity or clear the production gate.

## Offline verification

`scripts/test-offline.sh` is the single offline entry point. It re-executes itself in `unshare -Urn` with only loopback available and refuses to continue if isolation or a pinned tool is missing:

```sh
BUSYBOX=/path/to/busybox sh scripts/test-offline.sh   # or: make test-offline
```

It stages `install.sh`, `miru.init` and `miru.service` in a disposable root; checks the two shell files with POSIX `sh -n` and BusyBox `ash -n`; verifies the unit with `systemd-analyze verify` after substituting the test root's executable and settings paths; then runs `scripts/test_installer.py` with both shell dialects over disposable manifests. Fixture assets and roots are temporary, the tests use only loopback for downloader and health probes, and no host service or repository file is modified.

Pinned tools for the Ubuntu 24.04 test image:

| Tool | Pin |
| --- | --- |
| BusyBox | 1.36.1 with `ash`, `awk`, `cat`, `cp`, `id`, `mktemp`, `rm`, `sed`, `sha256sum`, `timeout`, `uname`, `wc`, `wget` |
| systemd-analyze | 255 or newer |
| Python | 3.12 or newer |
| `unshare`, `ip` | distribution packages |

Provision BusyBox without installing host packages:

```sh
mkdir -p /tmp/miru-tools && cd /tmp/miru-tools
apt-get download busybox-static=1:1.36.1-6ubuntu3.1
dpkg-deb -x busybox-static_*.deb root
BUSYBOX=/tmp/miru-tools/root/usr/bin/busybox sh /path/to/miru/scripts/test-offline.sh
```

The fixtures use inert assets and command stubs. They do not execute a downloaded binary, touch the host service, or establish systemd/OpenWrt acceptance; recorded real-platform results are still required for release.

`scripts/test_bundle.py` assembles disposable bundles and checks exact manifest membership and digests. Provision `MIRU_TEST_UPX=/path/to/upx` to compress and test every retained `-upx` variant with real `upx -t`. Missing UPX is reported as a skipped check. No publishable bundle is involved.

`scripts/test_publish.py` verifies a disposable candidate's manifest, commit/tag and evidence bindings, then exercises the publication plan against a local fake publisher: missing evidence, wrong commit/tag/manifest binding, partial draft retry, identical public rerun and tag/asset/classification conflicts. It never contacts GitHub, deletes, force-moves, clobbers or publishes. The workflow accepts a committed `release-handoff/<tag>/evidence.json` only after the protected environment approval.
