## MODIFIED Requirements

### Requirement: Supported ruleset previews remain compatible
Preview SHALL preserve all supported MRS domain/IPCIDR strings and support YAML payloads and plain text. The response SHALL keep name, source, type, total count and a rules array, now limited to a page. For one source version, preview and full export SHALL use the same deterministic traversal order; domain trie order need not be alphabetical.

#### Scenario: Valid domain or IP CIDR ruleset
- **WHEN** previewing a supported MRS file
- **THEN** the response reports the original decoded type and total count and the selected page of rules

#### Scenario: Ordinary YAML or text ruleset
- **WHEN** a YAML payload or plain text source fits the limits
- **THEN** the preview returns its rules in source order

## ADDED Requirements

### Requirement: Search spans the versioned source and results are bounded
Preview SHALL retain and emit no more than 500 rules per page while filtering the full source. Text and YAML SHALL have input and decoded output limits. A changed source SHALL NOT supply a continuation of an older version.

#### Scenario: A match beyond the first page
- **WHEN** a search term matches only a later line in a ruleset
- **THEN** the match is returned when querying page one of the filtered results

#### Scenario: Source changes between requests
- **WHEN** the client submits a previous version after bytes or source identity change
- **THEN** the response is a 409 and no rows from the new version are spliced into the old page

### Requirement: Full text export is a separate cancellable stream
Miru SHALL export a selector's complete validated rules on a separate authenticated POST, independent of pagination or search. MRS preview and export SHALL NOT allocate a full rules-string slice. Cancellation SHALL stop iteration; a decode failure SHALL NOT start a successful attachment.

#### Scenario: Full download
- **WHEN** a limited page is displayed and the user downloads the full ruleset
- **THEN** the export returns all validated rules in source traversal order, not just the current page or search matches

#### Scenario: User closes or changes preview
- **WHEN** a request is abandoned or an older response arrives late
- **THEN** the abandoned request is cancelled and cannot replace another dialog's content
