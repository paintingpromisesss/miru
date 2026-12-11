# Nikki preflight

Miru checks these settings before saving a Nikki edit or restarting Nikki from the Reload button. Check them in Nikki or in `/etc/config/nikki`:

| UCI setting | Required value | Why |
| --- | --- | --- |
| `nikki.config.core_only` | `0` or unset | Core-only mode skips the mixin. |
| `nikki.mixin.mixin_file_content` | `1` | Nikki must load the YAML file that Miru edits. |
| `nikki.mixin.rule` | `0` or unset | UCI-generated rules replace the mixin's rules. |

If Miru cannot read the settings, check that Nikki's UCI configuration is valid and its `ucode` runtime and `uci` module are installed. Correct the reported setting and retry. Failed preflight leaves the configuration, backup, and rule cache unchanged and does not restart Nikki. Standalone Mihomo does not use this check.

## What the status proves

For the operation ID, first failed stage, and fallback/rollback history, see [Apply diagnostics](apply-diagnostics.md).

Startup and `-check-config` validate the same absolute source path, one YAML mapping, admin listener and GitHub proxy selection. Check-only does not contact the core, bind a socket or create the rules cache. An empty source should be initialized with `{}`.

In Nikki mode, keep `MIRU_MIHOMO_API=auto` to rediscover the local controller port and secret when the generated profile appears or changes. A wildcard listener is contacted on loopback; a concrete discovered listener must belong to this host. Existing installations with an explicitly saved URL, including `http://127.0.0.1:9090`, keep that override. Set it to `auto` to enable discovery. `MIRU_MIHOMO_SECRET` remains an independent explicit override. Controller requests do not follow redirects.

A save, core confirmation and provider readiness are separate. The UI shows evidence for the last operation, not a deduction from the green controller ping. For a changed routing table Miru checks the controller's ordered rule projection, including deletions. For groups it checks controller-visible type, members and available fields. The controller does not expose every YAML-only flag or filter: in Nikki, exact values are checked in the generated file as well. Nikki also checks both provider maps, inherited suffix rules, and the `inet nikki` hooks and jump targets required by the enabled router/LAN, transport and DNS settings. The check is read-only and does not recreate nftables. An unready provider after a successful reload is still an error. When rollback is required, the API distinguishes a restored old file, failure to restore, failure to reapply it and an intervening external edit.

This check targets the [Nikki template at 9fa518b](https://github.com/nikkinikki-org/OpenWrt-nikki/blob/9fa518b7a188081855ee070eb9c1cb0dca59ccb7/nikki/files/ucode/hijack.ut) and the [Mihomo v1.19.32 controller rules representation](https://github.com/MetaCubeX/mihomo/blob/v1.19.32/hub/route/rules.go). Incompatible representations fail confirmation rather than count as success.

### Deferred hardware acceptance (after v1.3.0)

On an isolated OpenWrt/Nikki router with console access and backups, record the installed versions and enabled modes, create and delete the last managed rule, change a group and both kinds of provider, and verify that the generated file, controller and active nftables state agree. Check controller discovery after a port/secret change. Exercise failed apply and restoration in the same disposable setup. On standalone systemd repeat with the same candidate; collect sanitized outcomes only. Passing the fixture suite or a real *loopback* Mihomo binary does **not** substitute for these environment checks.
