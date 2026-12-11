## Context

The embedded single-page UI reuses DOM ids and a dialog overlay. Network reads, local mutations and debounce timers may finish after those nodes have been replaced. A removed trigger can no longer receive focus directly.

## Goals / Non-Goals

Keep response ownership explicit without a UI framework. Keep the last good snapshot and distinguish a successful save from a failed reread. No backend retry of a write, portal automation or release operation.

## Decisions

- Use monotonic read generations, a navigation generation and actual dialog/element identity. A current mutation may close only its own dialog. Retry reads only the local state; never resubmit a mutation.
- Keep an editor's dialog outside the views and provide one focus/keyboard coordinator for all dialogs, including the preview. On render retain stable focus targets, text selection and container scroll; never steal focus from another element.
- Fit the shell, wrap controls, scroll wide tables individually, use legible dark-theme text and honor reduced-motion preferences. Exercise the actual embedded stylesheet, not an unstyled HTML fixture.

## Risks / Trade-offs

On a narrow screen, some table columns intentionally require local horizontal scrolling. If a clicked row disappears, return focus to current navigation rather than a different row. Late writes may still succeed; their server result is not cancelled by navigation.
