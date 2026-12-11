# Nikki preflight

Miru checks these settings before saving a Nikki edit or restarting Nikki from the Reload button. Check them in Nikki or in `/etc/config/nikki`:

| UCI setting | Required value | Why |
| --- | --- | --- |
| `nikki.config.core_only` | `0` or unset | Core-only mode skips the mixin. |
| `nikki.mixin.mixin_file_content` | `1` | Nikki must load the YAML file that Miru edits. |
| `nikki.mixin.rule` | `0` or unset | UCI-generated rules replace the mixin's rules. |

If Miru cannot read the settings, check that Nikki's UCI configuration is valid and its `ucode` runtime and `uci` module are installed. Correct the reported setting and retry. Failed preflight leaves the configuration, backup, and rule cache unchanged and does not restart Nikki. Standalone Mihomo does not use this check.
