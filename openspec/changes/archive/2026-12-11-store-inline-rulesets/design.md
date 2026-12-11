## Context

Both editable modes have the shared rule-providers mapping. Mihomo v1.19.1 or later supports in-memory classical providers and exposes their rule count through the controller.

## Goals / Non-Goals

Validate named sets without asking the engine to read arbitrary configurations or introducing a new runtime dependency. Keep the existing guarded transactional writer and avoid filesystem or network actions involving rule contents. Separate editing/persistence from route UX.

## Decisions

- A dedicated revisioned endpoint only edits inline entries. YAML stores the ordered payload under the existing rule-providers mapping; no cache or download options are added.
- Use the existing Nikki preflight, then check the version exposed by the configured controller. A missing version cannot confirm compatibility.
- Retain the exact order and row index for deterministic errors. Validate the rule kind, fields and syntax before saving; do not accept terminal rules, provider/sub-rule references or route destinations.
- For an inline provider, provider verification compares the controller count to the candidate payload count. It must not infer success from a reload acknowledgement.

## Risks / Trade-offs

The supported rule syntax is explicit, rather than forwarding arbitrary input to the core. Semantically unavailable geodata may still cause runtime apply to fail; that follows the normal rollback path. Hardware verification is deferred, not passed.
