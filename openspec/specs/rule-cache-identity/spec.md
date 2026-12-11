# rule-cache-identity Specification

## Purpose

Keep distinct provider sources and cache evidence separate so a source edit cannot reuse stale bytes.

## Requirements

### Requirement: HTTP source changes isolate local cache bytes
Miru SHALL assign an unused path under the approved cache directory when an HTTP rule provider's URL, behavior or format changes. Routing-only edits and identical source updates SHALL retain the existing path. Miru SHALL NOT move, truncate, remove or reuse old-source bytes during a source change.

#### Scenario: An edit fails after the core opens the candidate cache
- **WHEN** a core writes candidate cache data then fails to apply and the previous configuration is restored
- **THEN** the old provider again points to its original cache and the old bytes are unaffected

#### Scenario: The cache is shared, absent, or retained from a deletion
- **WHEN** a provider is edited under a common path or a new provider is added with an occupied default path
- **THEN** the new source is isolated from other or unowned bytes, even if a configured path has no file yet

### Requirement: Cache version uncertainty is explicit
Miru SHALL distinguish saved provider registration and routing from a regular file present at the matched provider's exact confined path. It SHALL NOT infer a cache from the item name, an unrelated path, or a cache directory listing. Without a trusted content/version match, equal sizes or missing metadata SHALL be reported as unknown, not current.

#### Scenario: Registered but no configured cache path
- **WHEN** a provider's source matches the catalog item but its path is absent, even if a same-named file exists
- **THEN** registration and any saved route are reported and no cache badge appears

#### Scenario: Cache bytes exist at the configured path
- **WHEN** the configured cache exists and repository bytes have equal or unknown size
- **THEN** the UI reports that bytes exist and that their version comparison is unknown

#### Scenario: Two same-named items have different source identities
- **WHEN** the saved provider matches the URL, behavior and format of just one item
- **THEN** only that item inherits its registration, route and cache status
