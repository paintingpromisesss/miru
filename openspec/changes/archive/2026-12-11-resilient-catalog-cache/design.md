## Context

The public catalog service has two named upstreams. The administrator may select one as the default or configure a third repository/ref. A GET is already a snapshot read, and a protected POST is the only explicit refresh.

## Goals / Non-Goals

Bound refresh fanout, retain last-success evidence, and avoid re-rendering an unrelated view. Do not fetch on passive reads, proxy credentials to raw public content, persist user data, or implement provider-cache invalidation here.

## Decisions

- A source factory pools the exact repo/ref matches. The server resolves both default and named imports to the same canonical listing and item IDs; a custom ref stays separate.
- A per-source flight tracks explicit waiters. The transport is canceled when its last interested caller leaves, not merely when the first client disconnects. Abandoned responses are never committed. Each explicit load uses one upstream operation; the MetaCubeX subtree is not retried as a second whole-tree request.
- A real upstream failure starts a 30-second cooldown using monotonic time. During this window POST returns the existing failure state without fetching; GET/HEAD never fetch. Failure does not advance generation or last-success time. Client cancellation alone does not trigger cooldown.
- The API distinguishes never loaded, failed without a cache, and stale with usable data. The visible view shows the last successful timestamp and failure warning; UI refresh completion must not render an unrelated screen.
- Transport tests use synthetic HTTP responses and a virtual clock for concurrent and timed cases. No dependency added.

## Risks / Trade-offs

The explicit retry may need to wait up to 30 seconds; advertise how long. Errors from the upstream are sanitized. Caches are memory-only and cold after restart. A custom source is not inferred to equal a well-known source with a different ref.
