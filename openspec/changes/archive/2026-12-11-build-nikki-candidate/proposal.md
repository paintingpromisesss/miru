## Why

Hot-reload must feed Mihomo the effective Nikki profile, not the editable mixin alone. An incorrect merge can silently leave inherited routes or removed providers running.

## What Changes

- Rebuild an isolated profile from the selected local file or cached subscription, the proposed file mixin and Nikki's active UCI generator.
- Follow the upstream yq merge order, overwrite rules and routing prefixes.
- Confirm the same generation reproduces the running profile before trusting the builder and run Mihomo config-check on the temporary candidate.

## Capabilities

### New Capabilities
- `nikki-runtime-candidate`: build and validate effective profiles without publishing.

### Modified Capabilities

## Impact

MIR-029. Does not publish the profile, update subscriptions, invoke the controller or restart the service. MIR-030 integrates the validated result.
