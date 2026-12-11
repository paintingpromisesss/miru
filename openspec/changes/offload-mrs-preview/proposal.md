## Why

Miru v1.3.0-rc.1 still decodes MRS in the router process on every page, search and export. With Tachyon Spamhaus the Linux reproduction retained 20.2 MiB of anonymous memory after a series; a raw transfer prototype retained 0.6 MiB.

## What Changes

- Transfer a bounded byte snapshot of a selected MRS to a dedicated browser worker. Search, pagination and text export operate on that snapshot, not another router request.
- Expose the original binary download and distinguish the configured file/cache from the publisher. Keep existing API compatibility and non-MRS preview.
- Fix domain suffix rendering and separate structural and effective-rule bounds. Provide usable handling for sets over the client preview budget without falling back to router decoding.

## Capabilities

- Modify `ruleset-preview`.

## Impact

Admin API, embedded UI, MRS decoder and release packaging. No provider, routing or router config changes required.
