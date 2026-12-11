## ADDED Requirements

### Requirement: Provider source and filter form
Miru SHALL show one direct download route, preserve stored values on an unrelated edit, validate include and exclude regex expressions with Mihomo's syntax and prevent saving a new HTTP source with no URL.

#### Scenario: Redacted source URL
- **WHEN** a configured HTTP source is edited without entering a replacement URL
- **THEN** the URL is omitted from the form submission and its stored value is retained

#### Scenario: New HTTP source
- **WHEN** a new HTTP source has an empty URL
- **THEN** the form stays open and makes no write request

#### Scenario: Provider filter syntax
- **WHEN** any segment of a supplied provider filter is invalid
- **THEN** the change is rejected before publishing the profile
