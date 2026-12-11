# Verification: MIR-014

| Dimension | Evidence |
| --- | --- |
| Completeness | 4/4 tasks; both new capabilities implemented. |
| Correctness | All four requirements exercised, including cancellation after commit, a fresh deadline for rollback, and simultaneous status/CRUD while remote preview or catalog I/O is blocked. |
| Coherence | Editable and effective source generations are separate from mutating AST state. Reader locks end before controller, output and file cache I/O. Incoming JSON is checked before transactional work; preview concurrency is shared per server. |

* `internal/server/snapshot.go` and `snapshots_test.go`: unchanged reads reuse the same published pointer; replacing an external editable file or effective Nikki fixture is observed. A malformed source cannot replace the last complete view. Local reads return the old generation during an unconfirmed apply.
* `internal/server/http_limits.go`, `preview.go` and `cmd/miru/main.go`: rejection of oversized/trailing JSON has no write side effects. Busy previews return 429; cancellation frees capacity.
* `internal/server/provider_confirmation.go`, `mihomo.go` and `transaction.go`: controller requests use bounded contexts. With a canceled HTTP request, a rejected apply still restores the original file and its recovery receives a separate deadline.
* On Linux/amd64, Go 1.26.11: `go test -short -race -count=1 -cover -timeout=90s ./...` passed, server package 76.9% covered. `go vet ./...` passed. The initial focused tests failed against the baseline (multiple objects accepted, reader held writer lock, previews unbounded and controller context lacked deadline), then passed after implementation.
* Built and started the actual CLI with a temporary standalone config and loopback controller. Verified invalid concurrency env rejected, CLI flag precedence, health GET/HEAD local, a successful persisted edit, trailing JSON HTTP 400, an oversized request HTTP 413, and an external file replacement.
* OpenSpec strict validation passed. No hardware run, release bump, archive or deployment is claimed; target-wide acceptance is separate.
