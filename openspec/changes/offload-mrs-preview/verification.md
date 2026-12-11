## Software verification

- OpenSpec strict validation, full short Go race suite and Go vet passed; JS/WASM vet and bridge tests passed. Generated WASM reproduces under Go 1.26.12.
- Existing browser smoke (including 320px compiled UI) and new Chromium smoke passed. The new smoke checks raw and text downloads, filter/page semantics, abandonment, local files, no-WASM fallback and zero legacy calls for MRS.
- Chromium against the bundled Linux/amd64 candidate actually opened Tachyon Spamhaus (20,134 CIDRs, 690 for the literal /24 filter) and ru_blocked_all (1,699,671 domain rules, 217 for telegram). The raw downloads matched the input; full Spamhaus text matched Mihomo v1.19.32 byte for byte.
- Independently compared the decoder exports to pinned Mihomo for those two inputs, Tachyon russia_inside, and MetaCubeX cn. All rows matched (after sorting domain output to compare the rule sets). The suffix-only test distinguishes a bare leading dot from a plus wildcard.
- Ordinary static binaries built for linux/amd64, arm64, arm, mips and mipsle via the release build script. Bundle/publish regression scripts passed without optional UPX.

## Linux/amd64 memory observation

Fresh authenticated standalone processes, loopback and local files. Measure process RssAnon before activity, at ~2 ms intervals during a cold load of worker JS, Go glue and WASM plus 24 source downloads, and again after 30 seconds.

| Fixture | Baseline KiB | Sampled peak KiB | Settled at 30 s KiB | Settled delta |
| --- | ---: | ---: | ---: | ---: |
| Tachyon et_spamhaus_block-ipcidr | 1,472 | 3,212 | 3,264 | +1.75 MiB |
| Tachyon ru_blocked_all-domain | 1,484 | 3,328 | 3,328 | +1.80 MiB |

Previous rc.1 backend preview on the same host retained +20.2 MiB for Spamhaus after repeated preview, paging and export. The new UI makes these latter operations exclusively browser-local. This is not a hardware result, a browser RSS claim, or a guarantee for other upstream HTTP conditions.

## Deferred

Physical OpenWrt ARM64 comparison at equal conditions (including first uncached load, local/cache versus remote, 30 and 60 s plateaus, system MemAvailable/OOM) remains open. No router or production config was modified. Do not archive this change as hardware accepted.
