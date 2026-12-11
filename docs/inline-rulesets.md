# Inline rulesets

Under **Rulesets → Installed**, choose **New inline ruleset**. Enter a stable name and one classical condition per line, for example:

```text
DOMAIN,chat.example.org
DOMAIN-SUFFIX,media.example.org
IP-CIDR,192.0.2.0/24,no-resolve
```

Do not put a destination inside a payload line: choose the destination under **Enable routing** instead. Choose a position before an existing rule or leave the default (before the terminal `MATCH` in standalone, at the end of the managed rules in Nikki if there is no `MATCH`). Conditions, target, priority and the optional automatic QUIC block are saved in one revision-checked edit. Invalid conditions report their original line number before anything is written.

**View** searches or exports the published in-memory payload; no ruleset file, download or URL is needed. **Manage inline** edits a saved set. Turning routing off keeps the payload and removes all its direct routes and their automatic QUIC block. Turn it back on and choose a new target/position. **Delete ruleset…** asks before removing the provider and those routes. Custom expressions elsewhere that reference the provider are not rewritten; resolve a dependency reported on deletion first. To change only one of several direct routes use the individual row in **Routes**.

Both modes require a compatible live Mihomo (v1.19.1 or later). Nikki additionally requires compatible mixin settings. A revision conflict means the dialog was based on an older configuration; reopen it from the refreshed list and review before saving again. A successful provider edit includes the configured runtime confirmation, not just a YAML file write.

## API

`GET /api/inline-rulesets?name=work` returns the ordered `payload` and the configuration `revision`. For `POST`, `PUT`, or `DELETE`, supply a matching `Origin`, usual credentials and `If-Match` from that read or `/api/local`.

- Create an unrouted set: `POST /api/inline-rulesets` with `{"name":"work","payload":["DOMAIN,lab.example.org"]}`.
- Edit the payload (`PUT`) or edit only its route: `{"name":"work","route":{"enabled":true,"proxy_group":"DIRECT","block_quic":true,"index":0}}`. An explicit zero-based `index` means *before* that row in the original sequence; send the URL-encoded original scalar in `X-Miru-Expected-Rule` (empty for end). Omit `index` to keep an existing position or use the default for a new route. Omitting `route` preserves all routing settings; omitting `payload` on a route-only update preserves each condition.
- Disable: `PUT` with `{"name":"work","route":{"enabled":false}}`. Delete: `DELETE /api/inline-rulesets?name=work`.
- Preview: `POST /api/rules/preview` with `{"provider":"work"}`. Same paging, source-version pinning and [full export](ruleset-preview.md) as other providers. The source is reported as `inline`.
