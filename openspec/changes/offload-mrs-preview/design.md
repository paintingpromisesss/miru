## Decisions

POST /api/rules/preview/mrs accepts only the existing authorized selector and streams one MRS snapshot; 415 denotes a non-MRS source and permits UI use of the existing non-MRS path. Retain the old JSON/text APIs for existing callers, never silently decode MRS server-side on the new UI path. Gate downloads, upstream redirects, byte budgets and cancellation through existing preview policy. Pass contents to a single worker, terminate on close/replacement, and limit retained data in both runtimes. Stream worker/WASM assets from the embedded filesystem rather than cloning the whole module into Go heap. Browsers without worker/WASM still get an original-file download. Existing clients continue to function.

Verify exact output against pinned Mihomo, including suffix-only wildcards and Spamhaus; permit a larger bounded transfer than server decode solely on the new path. Test browser and Linux RSS; do not claim ARM64 acceptance until measured on hardware.
