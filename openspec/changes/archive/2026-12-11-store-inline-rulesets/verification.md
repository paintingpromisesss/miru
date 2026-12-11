# Verification — MIR-025

- HTTP tests executed actual mutation handlers with a synthetic controller. Unsupported v1.19.0 and invalid row 2 were rejected; a supported controller allowed create, read, update and deletion.
- Stored YAML retained the ordered classical payload without path, URL, interval or format keys. Provider readiness rejected both smaller and larger controller counts.
- The pinned Mihomo v1.19.32 parser accepted a generated profile containing domain, IPv6/no-resolve and nested conditions. No daemon, live catalog or router was used in this test.
- `MIRU_TEST_MIHOMO=... go test -short -race ./... -count=1`, `go vet ./...`, and strict OpenSpec validation passed.
