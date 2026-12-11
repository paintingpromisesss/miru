# Release notes

## v1.0.1 (draft; not approved for release)

The access and checksum policies below are approved. Release publication still requires manual acceptance on systemd and OpenWrt/procd.

### Admin access and upgrades

Authentication is on by default. Explicit `-no-auth`, `MIRU_NO_AUTH=1`, or the matching installer choice still works on the LAN and warns that anyone who can reach the interface can administer Miru. Upgrades preserve existing explicit access settings, bind and port unless the operator changes them.

### Other operator-visible changes

- HTTPS requires a TLS-terminating reverse proxy that preserves `Host`, `Origin` and `Authorization`; Miru trusts only its static configuration.
- Admin requests other than GET/HEAD require exactly one matching `Origin`; script clients must send it.
- Catalog refresh is `POST /api/catalog/refresh`; preview is `POST /api/rules/preview`; catalog GET/HEAD reads only the published snapshot.

### Installer checks

The online installer downloads from the official GitHub repository. It checks the version, binary and service asset against `SHA256SUMS` before executing the candidate. The checksum check does not authenticate a compromised release source. Artifact signing via `usign` is deferred to `MIR-032` and is not required for v1.0.1. Run the [manual acceptance checklist](v1.0.1-rc-checklist.md) with the same bundle on both platforms.

### Known compatibility notes

- Miru validates preview and provider sources only at its own request boundary. It cannot constrain DNS resolution, redirects, or egress performed later by Mihomo/Nikki, including providers maintained outside Miru; enforce core egress separately.
- Private and special-use HTTP sources are refused. This release has no private HTTP allowlist; use an explicitly configured, root-confined `file` provider for local sources.
- Catalog and HTTP-provider previews do not reuse an existing HTTP cache without a trusted provenance record. They fetch the selected URL under the public policy or return a sanitized error; `file` providers preview their configured rooted path without a fetch.
- Existing custom standalone `-rules-dir` layouts or provider paths that do not map to the core's expected location are rejected rather than silently translated. No automatic cache migration, invalidation, or deletion runs; retain config backups and old cache files and repair paths manually.
- Secret-bearing subscription URLs (userinfo, path, or query) are write-only. The UI shows presence metadata and blank replacement fields; a displayed value is not a reusable credential.
- A wildcard or alternate-host listener needs an explicitly configured HTTP origin. Authorities that are not configured are rejected before routing.

The manual platform results are still pending. This file does not record release acceptance.
