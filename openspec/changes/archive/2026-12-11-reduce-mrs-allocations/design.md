## Context

The legacy reader calls binary.Read per word, collects raw reversed keys, sorts them, then builds a second slice with binary searches to drop implied exact domains. Existing IP ranges may expand to multiple prefixes.

## Goals / Non-Goals

Preserve the complete decoded output contract and expose callback traversal for future paged views. Router RSS, new HTTP endpoints, and UI controls are separate roadmap items.

## Decisions

- Bound the decompressed wire data, cursor lengths and zstd window. Read validated table lengths in bulk. Traverse encoded children deterministically, using one bounded key buffer. Detect a suffix counterpart via two child labels (dot and plus) rather than a second full collection.
- Emit immutable keys in small slabs, shared by the strings they contain but not pooled across requests. Full decode sorts its one returned domain slice. The new visitor emits deterministic trie order rather than collecting keys just to sort; IPs retain source order.
- Use deterministic, network-free fixture generation and independent expected strings. Run the same benchmark source on the base commit and candidate.

## Risks / Trade-offs

The parser must handle the compressed frame checksum, zero/unsupported header values, invalid table lengths, depth and cancellation. The callback may have received earlier rows if it returns an error; callers must discard partial results. The legacy materializing API still returns a nil result on errors.
