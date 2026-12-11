# catalog-and-preview-responsiveness Specification

## Purpose
Keep Mihomo status polling responsive while catalog and ruleset preview operations wait on external data or a slow client.

## Requirements

### Requirement: Catalog and preview release the configuration lock before I/O
Catalog listing, catalog refresh, and ruleset preview SHALL hold configuration locks only while loading and copying the necessary configuration values. They SHALL NOT hold those locks while reading catalog or ruleset data, fetching upstream content, decoding it, or writing the response. This boundary SHALL apply regardless of HTTP method.

#### Scenario: Upstream request stalls
- **WHEN** an upstream catalog request or remote preview is blocked and the Mihomo controller responds normally
- **THEN** a concurrent `/api/mihomo/status` request completes before the upstream request is released

#### Scenario: A response write stalls
- **WHEN** a catalog or preview response is blocked on writing to its client
- **THEN** `/api/mihomo/status` can still complete before the response write is released

### Requirement: Catalog and preview stop request-owned work on cancellation
Catalog and preview SHALL propagate cancellation to upstream requests and response reads, close response bodies and local files, and stop processing canceled results. A canceled refresh SHALL NOT replace the last good catalog or its refresh metadata with a canceled result.

#### Scenario: Client disconnects during download
- **WHEN** a client cancels catalog refresh or remote preview while an upstream request or body read is blocked
- **THEN** the upstream request is canceled, the handler releases its request-owned resources, and it does not start another fetch or return a successful result
