# provider-source-safety Specification

## Purpose
Keeps Miru's provider and cache operations within their authorized file and network boundaries without returning stored credentials.

## Requirements

### Requirement: Public preview applies the same URL policy on every hop
Miru MUST validate the initial public preview destination and every redirect using one policy, allowing only absolute HTTP(S) URLs with a public destination, no userinfo or fragment, and no HTTPS downgrade. The connection MUST use a checked address. Preview MUST NOT use environment proxies or forward Miru credentials. Fetch time, redirects, and input bytes MUST remain bounded.

#### Scenario: Public fetch contract without live network
- **WHEN** a stub resolver and transport present an allowed initial destination and allowed redirect
- **THEN** the response can be decoded; if either hop is denied by policy, no connection is made to that hop and the caller receives a sanitized error

### Requirement: Provider sources are validated before write or reuse
Miru MUST validate source URLs and allowed paths for both provider kinds on create, merged edit, and Miru-driven reuse, before saving or applying. HTTP sources MUST pass public endpoint validation. Explicitly configured, root-confined `file` providers are the trusted local source; they MUST NOT silently fall back to a URL. Validation failures MUST NOT alter YAML or cache state.

#### Scenario: Existing provider and local source
- **WHEN** an operator changes only a provider's display or routing settings, or reuses its saved source in a Miru action
- **THEN** Miru validates the effective source, including any unchanged URL and path; a file provider with an allowed path remains usable without a network request

### Requirement: Cache operations stay inside their configured root
Miru MUST read, inspect, and delete rule cache entries using confinement enforced at operation time inside the configured `rulesDir`. Preview MUST read only bounded regular files. Unregister MUST NOT delete a guessed or shared cache path, and an apply failure MUST NOT delete cache data.

#### Scenario: Custom standalone cache root
- **WHEN** standalone uses a non-default `-rules-dir` and a provider references an allowed cache entry
- **THEN** preview or status uses that root and a permitted post-apply removal affects only the configured entry; references outside the root are refused

### Requirement: Provider and controller credentials stay write-only
Read APIs, logs, and UI errors MUST NOT disclose subscription URL credentials, proxy passwords, request credentials, or controller secrets. A partial edit MUST preserve omitted secret-bearing values and replace or clear them only on explicit valid input. Display metadata MUST NOT be interpreted as replacement values.

#### Scenario: Unrelated edit retains a stored subscription
- **WHEN** a saved URL contains a synthetic credential and the operator edits a different field
- **THEN** the YAML retains the original URL, read responses and diagnostics do not contain the credential, and an explicit valid replacement remains possible
