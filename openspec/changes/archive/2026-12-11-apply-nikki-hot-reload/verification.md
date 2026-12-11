# Verification — MIR-030

- Mock-staged readiness tests enforce the safe allowlist, one non-force request, at most one candidate restart fallback, digest handling of nft counters, and conditional runtime recovery. A changed external revision is left alone.
- Miru's hot dispatch and read-back ran against real Mihomo v1.19.32 with a fixed process identity witness. A separate repeatable test showed that an already open local SOCKS5-to-echo connection survived a non-force reload and a fresh connection was refused by the newly active rule. The real PID and process start time did not change.
- The systemd/OpenWrt service behavior, actual nftables chain identity and an established connection on the router are deferred to the agreed combined-branch hardware validation.
