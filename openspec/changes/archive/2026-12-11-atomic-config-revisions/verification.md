# Verification — MIR-015

- Baseline failing tests reproduced loss of mode 0640, absence of an API revision, and an unconditional recovery attempt over an external edit.
- The active API preserves existing modes and ownership on replacement, makes a private backup durable before publication, and does not apply when the backup cannot be created. Failure injection leaves old bytes in both files and no staged file.
- API tests cover missing and stale revisions, mismatched and matching rule anchors, keeping physical YAML indices with malformed rows, and preserving an external edit during failed apply.
- The Chromium browser fixture opens a positional edit under one revision, receives a typed 409 after the server changes, reloads the current snapshot and confirms no automatic retry.
- Verified on Linux/amd64, Go 1.26.11: `go test -short -race -cover -count=1 ./...`, `go vet ./...`, Playwright browser smoke and `openspec validate --all --strict`. Systemd/OpenWrt acceptance is tracked separately after v1.3.0.
