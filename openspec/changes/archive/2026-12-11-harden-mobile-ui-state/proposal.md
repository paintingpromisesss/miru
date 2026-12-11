## Why

MIR-028 prevents a finished request or debounce from interrupting an unrelated task. The web UI must remain usable with a keyboard and at 320 CSS pixels, not just on a desktop.

## What Changes

- Retain the last good local snapshot with a persistent read-only retry warning after a committed write cannot be reread. Scope async presentation to its originating view and dialog, and keep filters' focus, caret and scroll.
- Give dialogs accessible names, keyboard focus containment, Escape and focus return. Contain wide tables inside scrolling regions and provide usable touch targets, readable contrast and reduced motion.

## Capabilities

### New Capabilities
- `responsive-ui-state`: responsive and accessible browser navigation, dialogs and freshness.

### Modified Capabilities
None.

## Impact

Embedded UI and offline Chromium regressions. No configuration format, authentication, controller, or service changes.
