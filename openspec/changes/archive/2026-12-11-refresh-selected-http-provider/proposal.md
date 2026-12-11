## Why

MIR-027: operators need to request an update of one configured HTTP rule/proxy provider without a YAML change, catalog refresh or Nikki restart. A controller response alone is not evidence that a different provider or a new version is ready.

## What Changes

- Add a same-origin protected manual action that addresses only a configured HTTP provider by kind and exact name, deduplicates in-flight requests and bounds controller work.
- Show a separate refresh action and selected provider's reported entry count/time in the installed rules/proxy views. Surface delays and incomplete evidence instead of reporting success.

## Capabilities

### New Capabilities
- `provider-refresh`: per-provider manual HTTP refresh and feedback.

### Modified Capabilities
- None.

## Impact

Admin API, current-generation controller transport, installed rulesets and proxy providers. No YAML writes, changes to cache ownership, automatic polling, release actions, or controller restarts.
