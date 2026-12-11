# Apply diagnostics

Open **Apply details** in Miru after a configuration change, manual reload or HTTP provider refresh. A row is labelled with its operation ID and final status; opening the panel also works after reloading the page. A green controller ping does not change any operation outcome.

- Read **First failure** first. For example, `preflight / uci_conflict` precedes any save; `controller / controller_unavailable` means the reload could not be acknowledged; `providers / provider_unready` means later provider confirmation failed. An invalid profile is distinct from an unavailable controller.
- **Method / reason** explains the selected path. **Fallback** reports whether the candidate got another attempt using the native restart. **Rollback** reports whether the old source was recovered, recovery failed, or a separately changed revision was left alone. A later successful fallback can coexist with a recorded initial failure. The first failure never gets replaced by a recovery failure.
- **Stage duration** is time spent in the named stage; **elapsed** is time since that operation started. Provider readiness during recovery is shown separately.
- Copy the operation ID to match local structured log entries with `msg=miru.apply`. The logged revision is a keyed, process-local identifier, not the config or its raw hash.

The authenticated endpoints `GET /api/operations/latest` and `GET /api/operations/<id>` return the same allowlisted evidence. At most 16 operations and 32 recent events per operation are kept in process memory; older IDs return 404. Restart clears these records. The latest endpoint returns `{"operation":null}` when there is no history. The panel polls only while visible, expanded and waiting for an operation. Neither diagnostic read calls the controller. No names, IPs, provider URLs, YAML, request bodies, remote error text or credentials are recorded in the operation history.
