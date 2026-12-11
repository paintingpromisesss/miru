## 1. Baseline and correctness
- [x] 1.1 Add an offline generator independent of the decoder, check 44,096 and 73,000 domain fixtures including UTF-8 and suffixes, and capture baseline allocation/time figures.

## 2. Bounded traversal
- [x] 2.1 Enforce aggregate wire/window/output limits; decode bitmap words in batches and traverse using one key path.
- [x] 2.2 Provide cancellable callback iteration for domain and IP ranges; preserve behavior of the materializing API.

## 3. Verify
- [x] 3.1 Check generated fixtures, cancellation and limit boundaries; run normal and race tests, strict OpenSpec validation and compare the benchmark to baseline.
