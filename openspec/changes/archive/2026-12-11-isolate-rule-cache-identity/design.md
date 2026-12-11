## Decisions

1. An HTTP provider identity includes its whole URL (including subscription query), behavior and format. The existing editor atomically publishes both the source and a fresh path in one candidate; its existing recovery restores both fields. Generate opaque random cache names, not hashes of credentials. Keep new names under the configured root in all modes. File providers point to user-owned input, not a downloaded HTTP cache.
2. Keep the conventional filename for a first registration only when free. If an automatic name collides with existing bytes or a declared provider path, choose a fresh name; reject an explicit occupied path rather than silently ignoring it. Do not remove retired cache files: ownership may be shared, and deleting them would defeat rollback. Operators can review orphaned files separately.
3. Match catalog entries by exact source, not basename. Inspect only the declared root-confined regular cache file; browser clients use explicit backend facts. Saved routes indicate configured use, not confirmed core readiness. Different known raw sizes can prove bytes differ; equal/unknown sizes cannot prove equality. Do not download remote bytes for catalog/local reads.

## Risks and rollback

Editing sources can leave retired files until a deliberate cleanup; a failed candidate that wrote its own file must never be treated as the old cache. Cache observations are point-in-time and do not imply ownership of an untracked file. Device runtime parity is a separate MIR-016 acceptance boundary.
