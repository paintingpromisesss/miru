## Context
Apply already spans validation, publication, controller/restart, provider confirmation, potential fallback and independent recovery. Liveness is not a timeline.

## Goals / Non-Goals
One evidence format for authenticated UI and structured local logs. No persistent database, private identifiers or third-party telemetry. Real-device observations remain a separately deferred activity.

## Decisions
Start traces within the serialized operation; propagate a trace handle even when apply/recovery detaches the HTTP context. Manual remote provider updates can use distinct handles concurrently. Retain the last 16 operations and at most 32 events each. Restrict method, reason, operation, status and failure fields to enumerated categories. Compute a revision token with the existing process-local keyed digest; never use arbitrary request headers. Read-only inspection is independent of parsing YAML and talking to the controller.

## Risks / Trade-offs
Restart discards history; old operations can be evicted. UI polling must be bounded and must not overwrite newer views with late responses. No attempt is made to reconstruct private parameters from debug output.
