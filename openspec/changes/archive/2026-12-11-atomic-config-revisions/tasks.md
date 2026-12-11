## 1. File publication

- [x] 1.1 Test and preserve file ownership/mode across replace and restore; keep temporary files private until commit.
- [x] 1.2 Publish recovery backup first, then replace staged bytes. Inject failure between backup and candidate commit and verify unchanged source.

## 2. Revision preconditions

- [x] 2.1 Return exact source revision from the immutable snapshot and reject missing/stale revision before changes.
- [x] 2.2 Verify expected positional rule; reject ambiguous indices when malformed YAML entries make positional correspondence uncertain.
- [x] 2.3 Condition rollback on the candidate still being current, including a concurrent external edit test.

## 3. UI and verification

- [x] 3.1 Bind a revision and expected rule to each originating UI edit, refresh on conflicts without replay.
- [x] 3.2 Run two-client, external-edit and browser regressions; validate change and run the test suite under race detection.
