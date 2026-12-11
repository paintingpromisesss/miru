## ADDED Requirements

### Requirement: Browser-local MRS preview
The Miru UI SHALL use a protected bounded byte stream for recognized MRS sources and SHALL search, paginate and export the same byte snapshot in the browser without additional router decode requests.

#### Scenario: Search and close an MRS preview
- **WHEN** an administrator opens a supported MRS, searches and changes pages
- **THEN** the browser processes one source snapshot and returns all matching rules through bounded pages
- **AND** closing the preview cancels transfers and releases browser-owned state

#### Scenario: Unsupported browser or source exceeds the preview budget
- **WHEN** the worker cannot decode the selected MRS
- **THEN** the UI explains the failure and offers the original file when obtainable
- **AND** it does not force the router to decode the MRS

#### Scenario: Domain suffix and source identity
- **WHEN** a selected snapshot contains a suffix-only pattern or is loaded from a router cache
- **THEN** the preview preserves the rule's canonical semantics and labels the actual file source, without equating it with the core's in-memory snapshot
