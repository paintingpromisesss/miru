## Why

CI currently skips browser behavior and can treat a failed live catalog fetch as a passing test. The packaging workflow should exercise the target architectures without relying on third-party data for normal regressions.

## What Changes

- Make non-live Go and Chromium regression suites the pull request gate.
- Cross-build and check the same release targets independently.
- Move the upstream catalog test to explicit live opt-in and fail on fetch errors.

## Capabilities

### New Capabilities
- `regression-ci`: deterministic offline regression and separately dispatched live diagnostics.

### Modified Capabilities

## Impact

MIR-022. Changes GitHub Actions, browser test tooling and local test commands. Does not publish releases or certify hardware behavior.
