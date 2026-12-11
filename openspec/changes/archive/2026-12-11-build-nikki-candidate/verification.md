# Verification — MIR-029

A fixture executed the reference merge from
[Nikki's service source](https://github.com/nikkinikki-org/OpenWrt-nikki/blob/9fa518b7a188081855ee070eb9c1cb0dca59ccb7/nikki/files/nikki.init)
using yq v4.54.3. The builder reproduced the prior profile, then removed obsolete inline rules and retained the inherited route order. The pinned Mihomo v1.19.32 parser accepted the candidate. A divergent active profile, invalid candidate and cancelled request were rejected; temporary files were removed. The UCI generator input was synthetic (not an OpenWrt claim).
