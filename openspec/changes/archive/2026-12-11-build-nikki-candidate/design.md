## Context

Nikki's start path (upstream commit 9fa518b) copies a selected file/cached subscription, deletes explicitly overwritten base keys, then merges base + file mixin + generated UCI YAML. Nikki prefixes its own rules, groups and proxies, then sets managed TUN flags.

## Goals / Non-Goals

Match the existing generated profile and validate prospective bytes. Do not fetch a subscription, start networking or change disk/runtime state.

## Decisions

- Run the installed UCI mixin generator and yq using fixed arguments. Use private temporary files and generic diagnostics that cannot expose controller secrets.
- Rebuild the previous editable mixin with the same base and generator snapshot. Compare the normalized result to the running file; if they differ, reject the candidate rather than relying on a guess or publishing it.
- Run the installed Mihomo CLI config test using the prepared temporary file and the same working home as Nikki. Caller retains responsibility for later publish/reload.

## Risks / Trade-offs

Unsupported Nikki packaging, missing local subscription cache, or drift since Nikki last rebuilt its profile prevents the new path. This is intentionally conservative. Runtime unattended deployment is out of scope.
