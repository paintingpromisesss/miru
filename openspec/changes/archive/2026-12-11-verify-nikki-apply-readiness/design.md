## Context
Controller liveness, a PUT acknowledgement and a matching prefix of zero rules can all succeed on a stale restart. Nikki merges the editable mixin into an independently produced run configuration; its base rules and groups must not be deleted or mistaken for managed data.

## Goals / Non-Goals
Keep Nikki's native restart. Do not treat synthetic execution as OpenWrt acceptance. Hot-reload planning and operation histories belong to later tickets.

## Decisions
Use the existing serialized mutation and revision-aware rollback. Pass old and new source bytes to readiness; check both the generated projection and controller-visible changes, preserving inherited entries. Match the controller's published representation rather than assuming it exposes YAML-only fields. Read controller address and secret as one generation, restrict automatic discovery to local addresses and do not follow redirects with credentials. Check the real nftables table with a read-only command only when Nikki enables the applicable hooks. Group and rule providers keep separate confirmation endpoints. Expose operation evidence separately from liveness.

## Risks / Trade-offs
Unrepresentable or missing runtime evidence must not result in false success. Unknown upstream representations may produce a diagnostic rather than a successful apply. File and controller checks are bounded within an operation; any recovery has an independent deadline. Full device acceptance, including real nftables setup, is explicitly deferred to the final hardware pass.
