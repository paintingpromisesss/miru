# Miru

<div align="center">

**Lightweight Mihomo Rule & MRS Manager with Embedded Web UI for OpenWrt Routers**

[![Go Version](https://img.shields.io/github/go-mod/go-version/paintingpromisesss/miru?style=flat-square)](https://go.dev/)
[![Release](https://img.shields.io/github/v/release/paintingpromisesss/miru?style=flat-square)](https://github.com/paintingpromisesss/miru/releases)
[![License](https://img.shields.io/github/license/paintingpromisesss/miru?style=flat-square)](LICENSE)

[Features](#features) • [Installation](#installation) • [CLI Flags](#configuration--cli-flags) • [API](#api-endpoints) • [Building](#building-from-source)

</div>

---

**Miru** is a self-contained, ultra-lightweight rule manager designed for the **Mihomo** (Clash.Meta) core running on resource-constrained embedded Linux systems and OpenWrt routers.

It provides a modern, fast Web UI embedded directly into a single static Go binary without third-party web frameworks or heavy runtime dependencies. Released binaries include local CSS and require no frontend CDN.

---

## Features

- **Two operating modes:** standalone Mihomo and native Nikki mixin integration.
- **Embedded Web UI:** vanilla JavaScript, locally bundled Tailwind CSS, a single Go executable.
- **YAML AST editing:** edits routing configuration using a YAML AST, with atomic writes, configuration backups and rollback on apply failure.
- **Ruleset catalogs:** Tachyon and MetaCubeX, with search, preview, installation and routing to any available target.
- **Custom routing:** bulk domains, custom URL lists (MRS, YAML, text), ordered raw rules, proxy groups and proxy providers.
- **Independent states:** installed, routed and cached are distinct; removing a route does not unregister its ruleset.
- **Service integration:** procd on OpenWrt and systemd on Linux. Authentication is on by default; explicit passwordless access remains available on loopback and LAN.

## Operating modes

| | Standalone | Nikki |
|---|---|---|
| Editable file | `/etc/mihomo/config.yaml` | `/etc/nikki/mixin.yaml` |
| Rules | `rules` | `nikki-rules` |
| Proxy groups | `proxy-groups` | `nikki-proxy-groups` |
| Cache directory | `/etc/mihomo/rules` | `/etc/nikki/run/ruleset` |
| Apply | Mihomo controller reload | Nikki service restart |
| Default catalog | MetaCubeX | Tachyon |

Nikki requires mixin file content to be enabled. Miru reads its runtime configuration for inherited targets and never edits the generated runtime file or subscription. Nikki applies configuration changes by restarting its service.

---

## Supported Router Platforms

| Platform / SoC | Architecture | Typical Devices |
|---|---|---|
| MediaTek Filogic 820 / 830, Rockchip RK35xx | `linux/arm64` | GL.iNet MT3000, Netis NX31, NanoPi R5S, RPi 4/5 |
| MediaTek MT7621, MT7628, MT7620 | `linux/mipsle` (`GOMIPS=softfloat`) | Xiaomi R3G / 4A Gigabit, Keenetic, DIR-615 |
| Atheros AR7xxx, AR9xxx, QCA95xx | `linux/mips` (`GOMIPS=softfloat`) | TP-Link Archer C7, WR1043ND |
| Cortex-A7, Cortex-A9 | `linux/arm` (ARMv7) | Linksys WRT1900AC, ASUS RT-AC86U |
| x86-64 | `linux/amd64` | Intel N100 / J4125 Mini PCs, PC Engines APU, Proxmox |

> [!NOTE]
> All MIPS builds are compiled with `GOMIPS=softfloat` for compatibility on popular routers lacking hardware FPU units.

---

## Installation

### Checksum-verified installation (recommended)

Miru releases are installed from a checksum-verified bundle. The installer fetches `SHA256SUMS` from the official repository, verifies the exact release `VERSION`, and checks the selected binary and init asset before running any candidate. Checksums detect changed bytes but do not prove publisher identity; detached signatures are deferred to `MIR-032`. There is no checksum-free fallback.

Checksums from the release cannot establish who published it. Before running the installer as root, compare its exact bytes with a digest from a maintainer channel you already trust, then run the verified file:

```sh
sha256sum install.sh
sudo sh ./install.sh
```

For an RC or offline set, accept one immutable artifact set by its manifest and asset digests, then install that same directory with an explicit tag. See [docs/installer.md](docs/installer.md) for manual same-artifact acceptance, offline transfer and replay limits.

The interactive installer detects the architecture and operating mode, offers Standard or UPX builds, and guides you through network access, port and authentication using numbered menus. Advanced settings expose configuration paths, cache directory, controller and GitHub proxy. On OpenWrt it suggests the LAN address when available. It verifies SHA-256 checksums and the expected version, validates startup settings, installs the service, checks health and enables autostart. If startup fails, the installer restores the previous installation files. It does not modify the VPN configuration.

Upgrades preserve the saved access settings unless you change them. Authentication is on by default. Choosing no password explicitly prints a warning: anyone who can reach the listener can administer Miru.

For unattended installation after verifying the installer, use a password. Direct LAN HTTP is unencrypted:

```sh
MIRU_MODE=nikki MIRU_BIND=192.168.0.1 MIRU_PASSWORD='choose-a-password' sh ./install.sh --yes
```

To opt out on an isolated trusted LAN, set `MIRU_NO_AUTH=1` explicitly:

```sh
MIRU_MODE=nikki MIRU_BIND=192.168.0.1 MIRU_NO_AUTH=1 sh ./install.sh --yes
```

Use `MIRU_PASSWORD` to enable HTTP Basic authentication (username `miru`). Never expose the plain HTTP interface publicly. For HTTPS, terminate TLS in a reverse proxy that preserves `Host`, `Origin` and `Authorization`, keep the Miru backend on loopback with a password, and set `MIRU_ADMIN_ORIGIN` to the single public HTTPS origin. A wildcard HTTP bind needs an explicit `MIRU_ADMIN_ORIGIN` instead of admitting arbitrary Host values.

### Build variants

| Variant | Asset | Trade-off |
|---|---|---|
| Standard | `miru-linux-<arch>` | Recommended; no runtime decompression |
| UPX | `miru-linux-<arch>-upx` | Reduced storage footprint; additional decompression overhead at startup |

Actual sizes vary by architecture and version; see [release assets](https://github.com/paintingpromisesss/miru/releases/latest). Select the variant in the installer, or use `MIRU_UPX=1 sh ./install.sh --yes` for unattended installation. The selected variant is retained on updates.

### Update or reconfigure

Run the installer again and choose Update to retain your configuration, or Reconfigure to change it. You can switch between Standard and UPX without changing routing settings. Use `sh ./install.sh --configure` to open the configuration wizard directly. For offline installation, copy `VERSION`, `SHA256SUMS`, `install.sh`, the appropriate service file (`miru.init` or `miru.service`) and your architecture's binary from one accepted release into a directory, then use an explicit tag:

```sh
MIRU_VERSION=v1.0.1-rc.1 MIRU_ASSET_DIR=/tmp/miru-release sh /tmp/miru-release/install.sh
```

| Installer option | Purpose |
|---|---|
| `--yes` | Skip interactive prompts |
| `--configure` | Reconfigure an existing installation |
| `MIRU_VERSION` | Select release (default: latest) |
| `MIRU_ASSET_DIR` | Use local release files instead of downloads |
| `MIRU_UPX=1` | Select UPX binary |

### Service management

| Action | OpenWrt | systemd |
|---|---|---|
| Start | `/etc/init.d/miru start` | `systemctl start miru` |
| Stop | `/etc/init.d/miru stop` | `systemctl stop miru` |
| Restart | `/etc/init.d/miru restart` | `systemctl restart miru` |
| Enable autostart | `/etc/init.d/miru enable` | `systemctl enable miru` |
| Logs | `logread -e miru` | `journalctl -u miru -f` |

Settings are stored in `/etc/miru/miru.env` (mode 0600). Edit the file and restart the service to change settings. The installer displays the selected web address and port; the default CLI port is 8787.

---

## Configuration & CLI Flags

| Flag | Environment | Default / purpose |
|---|---|---|
| `-mode` | `MIRU_MODE` | standalone; nikki supported |
| `-bind` | `MIRU_BIND` | 127.0.0.1 |
| `-port` | `MIRU_PORT` | 8787 |
| `-config` | `MIRU_CONFIG` | Mode-specific YAML path |
| `-rules-dir` | `MIRU_RULES_DIR` | Mode-specific cache path |
| `-mihomo-api` | `MIRU_MIHOMO_API` | http://127.0.0.1:9090 |
| `-mihomo-secret` | `MIRU_MIHOMO_SECRET` | Auto-read if omitted |
| `-github-token` | `MIRU_GITHUB_TOKEN` | Optional GitHub token |
| `-github-proxy` | `MIRU_GITHUB_PROXY` | auto in standalone; none in Nikki |
| `-catalog-repo` | — | Mode-specific catalog repository |
| `-catalog-ref` | — | meta / generated |
| `-catalog-ttl` | — | 12h |
| `-no-auth` | `MIRU_NO_AUTH` | false; explicit passwordless access, including LAN |
| — | `MIRU_PASSWORD` | HTTP Basic password; required unless passwordless access is enabled |
| — | `MIRU_ALLOW_INSECURE_HTTP` | optional cleartext setting; not required for existing LAN configurations |
| — | `MIRU_ADMIN_ORIGIN` | Single `http(s)://host[:port]` origin; HTTPS proxy or wildcard HTTP bind |
| `-check-config` | — | Validate configuration and exit |
| `-version` | — | Print version and exit |

CLI flags override environment variables. Example manual startup:

```sh
MIRU_PASSWORD='choose-a-password' ./miru -mode nikki -bind 192.168.0.1 -port 8787
```

With `-bind 192.168.0.1`, either set `MIRU_PASSWORD` or explicitly select `-no-auth` / `MIRU_NO_AUTH=1`. Direct HTTP exposes admin traffic to the LAN without encryption.

---

## API Endpoints

API responses are JSON; the health endpoint returns plain text. Authenticate with HTTP Basic when enabled. Every admin request other than GET or HEAD must send exactly one `Origin` header matching the configured scheme, host and effective port; script clients send it alongside their credentials. Missing or mismatched Origin returns `403` before the action starts.

| Method & Path | Description |
|---|---|
| `GET /api/local` | Current state: parsed rules, rule-providers, proxy groups, and local disk files |
| `GET /api/catalog` | Published catalog snapshot; `source=default/tachyon/metacubex`; never fetches on a cold or stale read |
| `POST /api/catalog/refresh` | Explicit protected refresh of the selected catalog snapshot |
| `POST /api/rules` | Register rule-provider and add `RULE-SET` before `MATCH`; optional `index` selects the position |
| `DELETE /api/rules` | Delete rule and provider (`?name=<name>&delete_file=true` to purge disk file) |
| `PUT /api/rules` | Edit ruleset routing and provider settings; optional `index` repositions the first matching route |
| `POST /api/rules/preview` | Preview exactly one catalog item or registered rule-provider selector |
| `POST /api/domains` | Add a contiguous batch of domain routes before `MATCH`, or at an optional `index` |
| `POST/PUT/DELETE /api/raw-rules` | Edit individual routes; `index` is required for updates and deletes |
| `POST /api/raw-rules/move` | Reorder routes |
| `POST/PUT/DELETE /api/proxy-groups` | Manage proxy groups |
| `POST/PUT/DELETE /api/proxy-providers` | Manage proxy sources |
| `POST /api/quic/global` | Toggle global QUIC blocking |
| `POST /api/reload` | Apply configuration using current mode |
| `GET /api/mihomo/status` | Core status |
| `GET /healthz` | Service health/version (no credentials required) |
| `GET /` | Embedded single-page Web UI |

### Provider write semantics

`POST/PUT /api/proxy-providers` and `PUT /api/rules` update only the managed
fields present in the request. Omitted fields and explicit `null` keep their
current value; a partial PUT therefore preserves the rest of the provider.
Comments and unknown YAML keys are kept.

`health_check.expected_status` is a string supporting `204`, `200/204`, and
inclusive ranges such as `200-299`. A JSON number is accepted for compatibility
and stored as a string. An explicit empty string removes only that key. Empty
strings also clear only `filter`, `exclude_filter`, `exclude_type`, and `proxy`;
for other strings an empty value means "no change".

A new proxy provider created with `POST` and no `path` gets a default derived
from its name. `PUT` without `path`, with `null`, or with an empty `path` keeps
the existing path.

### Example: Adding a Rule via cURL

```sh
curl -X POST http://127.0.0.1:8787/api/rules \
  -H "Content-Type: application/json" \
  -d '{
    "name": "youtube",
    "behavior": "domain",
    "format": "mrs",
    "url": "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/youtube.mrs",
    "proxy_group": "PROXY"
  }'
```

### Route placement and reserved rows

`POST /api/rules` and `POST /api/domains` accept an optional zero-based
`index`. Omit it, or send `-1`, to insert before the first `MATCH` (or at the
end when no fallback exists). Later positions are rejected when they would put
a route after `MATCH` or add a second fallback. `PUT /api/rules` accepts the
same optional `index` and moves the first matching route; omitting it keeps the
current position. A domain batch remains contiguous and skips domains already
present.

```sh
curl -X POST http://127.0.0.1:8787/api/rules \
  -H "Content-Type: application/json" \
  -d '{
    "name": "youtube",
    "behavior": "domain",
    "format": "mrs",
    "url": "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/youtube.mrs",
    "proxy_group": "PROXY",
    "index": 0
  }'
```

Automatic QUIC rows (`AND,((RULE-SET,...` and the global
`AND,((NETWORK,udp)...` form) are reserved: manage them with the QUIC controls,
not `/api/raw-rules`. Unchanged raw saves of those rows are allowed. In Nikki
mode the editable `nikki-rules` must not gain a `MATCH`; an existing legacy
fallback may be removed but not rewritten or moved, and the subscription
fallback stays inherited.

---

## Building from Source

Requires Go 1.26.11 or later. Node.js is needed only at build time to bundle local CSS.

```sh
# Clone repository
git clone https://github.com/paintingpromisesss/miru.git
cd miru

# Bundle CSS for offline use (modifies web/index.html)
npx --yes --package=tailwindcss@3.4.17 tailwindcss -i web/tailwind.css -o /tmp/miru-tailwind.css --content web/index.html --minify
node web/bundle-css.cjs /tmp/miru-tailwind.css

# Native build
make build

# Cross-compile for OpenWrt targets
make build-linux-arm64    # ARM64 (MediaTek Filogic, RPi 4/5)
make build-linux-mipsle   # MIPSLE (MT7621 with softfloat)
make build-linux-mips     # MIPS Big-Endian (Atheros)
make build-linux-armv7    # ARMv7
make build-linux-amd64    # x86-64
```

---

## License

MIT License. See [LICENSE](LICENSE) for details.
