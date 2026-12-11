## Context

The repository has deterministic Go fixtures and a Playwright smoke harness. A single upstream-catalog check currently runs by default and logs fetch errors without failing.

## Goals / Non-Goals

Exercise Go race detection, coverage, UI behavior and the five existing Linux targets. Keep fixture checks independent from the upstream catalog. Not a real service or hardware acceptance test.

## Decisions

- Pin Playwright in the existing browser tooling lockfile. Install browser dependencies in CI, then serve only the local test fixture; block unexpected browser network requests.
- Use `go test -short -race -cover` and `go vet` with pre-fetched modules. Assert the native binary reports the version; retain the existing test artifact name for ARM64.
- Keep live upstream checks behind an environment opt-in and a standalone workflow with manual dispatch. An upstream fetch failure produces a failing test, not a skip.

## Risks / Trade-offs

Browser dependency downloads are setup, not test input; setup failure blocks CI openly. Live checks intentionally do not gate normal PRs.
