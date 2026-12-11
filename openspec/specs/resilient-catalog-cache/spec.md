# resilient-catalog-cache Specification

## Purpose

Share a single cached upstream catalogue generation and keep the last successful data visible during failures.

## Requirements

### Requirement: One refresh operation per source
The server SHALL use the same source, transport settings, snapshot and item identity for the default alias and a named catalog with the same repository and ref. Concurrent refresh requests for one source SHALL share an upstream operation.

#### Scenario: An alias is refreshed while the named source is refreshing
- **WHEN** a refresh for a named catalog overlaps a refresh for its default alias
- **THEN** one remote operation updates both views with the same generation and last-success time

#### Scenario: One joined caller disconnects
- **WHEN** one waiting caller disconnects but another still needs the refresh
- **THEN** the remaining caller can receive the shared result; if all disconnect the fetch is canceled without marking the previous cache as failed

### Requirement: Preserve useful cache during failures
The service SHALL retain its last-good snapshot, generation and success timestamp when an upstream refresh fails. During the cooldown, retries SHALL NOT fetch upstream. Snapshot GET and HEAD SHALL never initiate a fetch.

#### Scenario: An upstream is temporarily unavailable
- **WHEN** refreshing fails after a previous success
- **THEN** the UI shows the last successful list, failure warning and last-success timestamp

#### Scenario: A source fails before its first success
- **WHEN** no cached data exists and refreshing fails
- **THEN** the UI shows an error rather than an empty success state and repeated reads do not contact the source

### Requirement: Only an open catalog follows configuration edits
The UI SHALL reread catalog snapshots after rule mutations only while the catalog is open.

#### Scenario: Edit from the routes view
- **WHEN** the administrator saves an edit outside of the catalog
- **THEN** the UI updates local configuration without requesting or rendering the closed catalog
