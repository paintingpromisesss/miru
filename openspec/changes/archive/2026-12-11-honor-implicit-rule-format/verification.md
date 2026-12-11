# Verification — legacy rule-provider format

- Upstream [v1.19.32 ParseRuleFormat](https://github.com/MetaCubeX/mihomo/blob/v1.19.32/constant/provider/interface.go#L169-L180) maps missing format to YAML. The [core config parser](https://github.com/MetaCubeX/mihomo/blob/v1.19.32/rules/provider/parse.go) passes the configured value through that parser.
- `TestImplicitYAMLIdentityMatchesCoreWithoutChangingCache` failed first (YAML catalog item not marked registered), then passed. It additionally checks MRS registration cannot adopt the old source, spelling out YAML preserves the exact path, and changing to MRS does rotate it.
- On the integrated v1.2 feature set, this same code passed `go test -short -race -count=1 -cover ./...`, focused cache/manual-update checks under `-race -count=20`, `go vet ./...`, UI syntax and Chromium (inline lifecycle, provider updates, 320px suite). No physical device or live provider was used.
