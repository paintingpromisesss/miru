# admin-access Specification

## Purpose
Defines how operators connect to Miru and which requests can read admin data or start work.

## Requirements

### Requirement: Admin startup requires explicit access settings
Miru MUST default to loopback and require a password unless passwordless access is explicitly enabled. `-no-auth` / `MIRU_NO_AUTH=1` MUST allow passwordless LAN access and emit a visible risk warning. Startup and `-check-config` MUST reject contradictory or incomplete settings.

#### Scenario: Loopback login and explicit opt-in
- **WHEN** the default listener has a password, or an operator explicitly enables passwordless mode on a literal loopback or LAN address without a password
- **THEN** the first configuration authenticates UI and API with the `miru` Basic credentials, and the others permit access without Basic credentials only after the explicit opt-in and warn that a network-reachable passwordless listener is unauthenticated

#### Scenario: Authenticated LAN and HTTPS proxy
- **WHEN** the operator configures direct LAN HTTP with a password or sets an HTTPS admin origin for a reverse proxy
- **THEN** direct LAN HTTP works without a new opt-in variable, and HTTPS proxy mode requires a password and a loopback backend

#### Scenario: Invalid legacy configuration
- **WHEN** startup or preflight receives a missing password without opt-in, passwordless settings that also supply a password, a loopback cleartext opt-in, or a non-loopback HTTPS proxy origin
- **THEN** it fails with migration guidance without starting the listener or printing credential values

### Requirement: Upgrade preserves access until the operator changes it
An upgrade MUST preserve the saved access mode and settings, including explicit passwordless LAN access and legacy authenticated LAN settings, unless the operator explicitly chooses a compatible replacement. Noninteractive upgrades with genuinely incompatible settings MUST stop before service or file changes and explain the available migration paths.

#### Scenario: Unattended upgrade of a documented legacy LAN setup
- **WHEN** saved settings enable `MIRU_NO_AUTH=1` on a LAN address and an unattended upgrade supplies no replacement settings
- **THEN** the installer retains the LAN bind, port and passwordless mode, repeats the risk warning, and leaves the service running under the preserved settings

### Requirement: Request authority is checked before routing
Miru MUST admit only configured Host authorities, including the effective port, before health, UI, or API handling. Admin UI and API MUST enforce the configured authentication mode; missing or invalid Basic credentials return `401`. Forwarded headers MUST NOT add trusted authorities or origins.

#### Scenario: Installer health probe
- **WHEN** a GET to `/healthz` uses the allowed backend authority
- **THEN** it returns only `miru <version>` without credentials and with `Cache-Control: no-store`; an unlisted authority is rejected before this response

### Requirement: Admin actions require a trusted Origin
Every admin request other than GET or HEAD MUST supply exactly one valid Origin matching a configured scheme, host, and effective port. Missing, opaque, malformed, or mismatched Origin MUST return `403` for an otherwise admitted request without starting the action. Miru MUST NOT grant cross-origin access through CORS.

#### Scenario: Scheme and port matter
- **WHEN** an authenticated action carries the configured origin
- **THEN** it can reach its handler; the same host with the wrong scheme or port, or no Origin, cannot

### Requirement: Catalog reads and preview actions use distinct methods
Catalog GET/HEAD MUST read only the published snapshot. Explicit refresh uses POST `/api/catalog/refresh`, and preview uses POST `/api/rules/preview`. Legacy GET refresh flags MUST be rejected without work; GET/HEAD preview MUST return `405` without reading files or downloading data.

#### Scenario: First load and refresh
- **WHEN** the UI reads an empty or stale catalog snapshot
- **THEN** GET does not contact the upstream, and the UI offers an explicit refresh that uses the protected POST and displays the returned snapshot or a sanitized error
