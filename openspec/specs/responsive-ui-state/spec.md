# responsive-ui-state Specification

## Purpose

Keep the routing editor usable on narrow touch screens and preserve current UI context across late responses.

## Requirements

### Requirement: Browser state ownership and recovery
Miru SHALL restrict asynchronous view updates to their initiating view and latest request, preserve filter focus, selection and scroll, and present a failed post-write read as stale local data without retrying the write.

#### Scenario: Superseded UI work
- **WHEN** a filter timer or response completes after its view or dialog is replaced
- **THEN** the new view and dialog remain intact and an older read cannot overwrite a newer snapshot

#### Scenario: Successful save and failed refresh
- **WHEN** a write succeeds but the local snapshot cannot be reread
- **THEN** the last snapshot stays visible with a persistent stale notice and a read-only retry

#### Scenario: Filtering in place
- **WHEN** a user filters a table with a focused control and a scrolled table
- **THEN** focus, caret and scroll positions are retained where content still permits them

### Requirement: Accessible layout and dialogs
Miru SHALL keep the page within 320 CSS pixels, provide local table scrolling, at least 44 CSS pixel primary touch controls, AA contrast for normal text and reduced nonessential motion. Dialogs SHALL have accessible names, retain keyboard focus, close on Escape and return focus to a usable trigger.

#### Scenario: Small viewport and reduced motion
- **WHEN** a user navigates all primary views at 320 CSS pixels with reduced motion enabled
- **THEN** the document does not scroll horizontally, tables scroll locally, primary touch targets are usable and optional animation is disabled

#### Scenario: Keyboard dialog lifecycle
- **WHEN** a keyboard user opens, traverses and dismisses a dialog
- **THEN** it exposes a name, focus stays inside until Escape and returns to the opener or a safe fallback
