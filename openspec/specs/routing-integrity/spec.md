# routing-integrity Specification

## Purpose
Keep Miru's configuration edits from silently changing routing priority, losing existing data, or leaving broken routing dependencies.

## Requirements

### Requirement: Preserve ordered group membership
The group editor SHALL show and edit `proxies` and `use` as independent ordered lists. An omitted list SHALL remain unchanged; an explicitly submitted list SHALL replace only that list in the submitted order, including explicit clearing. Existing inherited and undiscovered entries SHALL remain visible and retained unless explicitly removed.

#### Scenario: Save a fallback unchanged
- **WHEN** a fallback with `proxies: [VPN, DIRECT]` is opened and saved with discovery results in a different order
- **THEN** the saved order remains `[VPN, DIRECT]` and its provider list is unchanged

#### Scenario: Change one list without discovering all members
- **WHEN** a user reorders `use` or removes an undiscovered provider from it
- **THEN** only that requested list change is written, and unseen entries in `proxies` are retained

### Requirement: Preserve unchanged group settings
Group edits SHALL preserve untouched fields, comments and unknown YAML keys, and SHALL NOT synthesize `tolerance: 0` for other group types. Miru SHALL NOT offer or accept creation of `relay` or conversion to it; an existing `relay` can be edited without converting it.

#### Scenario: Edit an existing relay
- **WHEN** a saved `relay` has an unknown option and an operator changes an unrelated field
- **THEN** its type, unknown option and untouched fields remain unchanged

#### Scenario: Retain field presence
- **WHEN** a non-`url-test` group lacking `tolerance` is saved, or an existing group has an explicit zero left untouched
- **THEN** the missing key remains missing and the explicit zero remains present, respectively

### Requirement: Preserve raw rule text
Rules the visual form cannot represent without loss SHALL open in Raw with their original text. Opening, switching modes, or saving an unchanged rule SHALL NOT rewrite its scalar text; a raw save SHALL preserve the text submitted, using trimmed text only to detect blank input.

#### Scenario: Round-trip a complex or unsupported rule
- **WHEN** a rule with nested logical expressions, commas, significant scalar whitespace, an unselectable target, or extra options such as `src` is edited without changing its text
- **THEN** it opens in Raw and the saved scalar matches the original exactly

#### Scenario: Preserve a raw draft
- **WHEN** a raw draft cannot be shown in Visual without loss
- **THEN** the editor prevents the lossy switch and retains the draft

### Requirement: Reconcile per-ruleset automatic QUIC
After route mutations, each affected ruleset with automatic QUIC enabled and at least one editable top-level route SHALL have exactly one automatic block immediately before its first route. Miru SHALL remove that block when the last editable route is removed, without touching unrelated custom rules or enabling a block for another ruleset.

#### Scenario: Multiple routes through either editor
- **WHEN** raw add, edit, delete or move or a ruleset add, edit or unregister changes which route comes first or removes the last route
- **THEN** the block follows the first remaining route or disappears with the last, preserving ordinary rule order and text

#### Scenario: Retarget a raw row to another ruleset
- **WHEN** a raw edit replaces a route for ruleset A with a route for B
- **THEN** both sets are reconciled independently and A's QUIC setting is not transferred to B

#### Scenario: Manage a generated rule
- **WHEN** a caller attempts to add, change, delete or move a recognized automatic QUIC line directly through Raw
- **THEN** Miru rejects the mutation and points to the relevant QUIC control; unchanged reads and saves remain lossless

### Requirement: Keep Global QUIC effective and accessible
Advanced SHALL keep the Global QUIC control visible through search and filtering. While enabled, exactly one managed global block SHALL precede all editable routes. Changes to the global setting SHALL NOT implicitly change individual ruleset settings, and edits that omit the individual setting SHALL preserve it.

#### Scenario: Filter or insert at the top
- **WHEN** an Advanced filter returns no matches, or a route is inserted or moved to the top while Global QUIC is enabled
- **THEN** the control remains available and the managed global block remains first

### Requirement: Validate changed routing dependencies
Before writing, Miru SHALL reject newly introduced routing name collisions, duplicate group members or routes, unresolved recognized references, self-references and dependency cycles. It SHALL validate the pending source plus inherited Nikki runtime definitions and references, without counting the same managed element twice. Unchanged legacy entries SHALL NOT alone make unrelated edits fail.

#### Scenario: Cycle through an inherited group
- **WHEN** a managed group is edited to depend on an inherited Nikki group that already depends on the managed group
- **THEN** Miru rejects the edit with the cycle and does not write or apply it

#### Scenario: Reuse without duplicating a registration
- **WHEN** a ruleset route reuses the same registered provider under existing reuse rules
- **THEN** no duplicate registration is created; distinct routes to that provider are not duplicates merely because they share its name

### Requirement: Guard referenced group and provider changes
Miru SHALL reject rename or deletion of a group, proxy provider or rule provider if a reference would remain broken. Errors SHALL list blocking reference locations, including inherited Nikki references. If required dependency data cannot be checked, Miru SHALL report why it cannot verify the change rather than assume there are no references.

#### Scenario: Report references without changing state
- **WHEN** a group or provider is referenced by a remaining group membership, routing rule, nested rule expression, or supported routing dependency field in either source or inherited runtime
- **THEN** the response lists the blocking locations, and the source file, cache and applied configuration are unchanged

#### Scenario: Unregister a ruleset with only managed routes
- **WHEN** unregistering a rule provider would remove its editable top-level routes and automatic QUIC block together, with no other references remaining
- **THEN** the operation can remove those routes and the provider together; removing just a route preserves registration

### Requirement: Place routes explicitly and warn about shadowing
Ruleset routing and custom-domain insertion SHALL let the operator choose a position in the editable sequence. A new route with no position SHALL default to before the first `MATCH`, or to the end if absent. An existing ruleset route SHALL keep its position if none is supplied. Miru SHALL reject invalid explicit positions and warn before saving when it can detect that an earlier rule covers the proposed route.

#### Scenario: Insert before a broader rule
- **WHEN** an operator chooses a position before an existing `DOMAIN-SUFFIX,example.org,DIRECT` for a batch including exact `api.example.org`, or routes a ruleset before a broader editable rule
- **THEN** the new routes are inserted there in submitted order; choosing after a detectable covering rule instead displays a warning naming that earlier rule

### Requirement: Protect terminal MATCH order
Standalone edits SHALL NOT delete an existing terminal `MATCH`, introduce a second one, move it earlier, or put a route after it. A new standalone `MATCH`, if needed, SHALL be the last route. Nikki edits SHALL NOT introduce a `MATCH` into `nikki-rules`; a legacy one can be removed but not rewritten or moved, and new routes SHALL NOT be inserted behind it.

#### Scenario: Reject bypasses through raw mutations
- **WHEN** raw add, update, delete or move would violate the applicable `MATCH` rule, including mixed case or surrounding whitespace
- **THEN** Miru rejects it before writing or applying, while an unchanged legacy Nikki `MATCH` does not block an unrelated valid edit

#### Scenario: Subscription fallback stays inherited
- **WHEN** Nikki's effective profile has a subscription `MATCH` after the editable rules
- **THEN** adding a managed route leaves that fallback untouched and never copies it into `nikki-rules`

### Requirement: Edit a selected ruleset route
Miru SHALL identify an existing editable RULE-SET route by its physical source index and exact original scalar within the submitted revision. Selecting a destination position SHALL NOT change that identity. Name-only mutations SHALL NOT choose between multiple matching rows.

#### Scenario: Move the second route
- **WHEN** a provider is used twice and the second route is selected and moved before the first with a new target
- **THEN** only the selected ordinary route changes and moves; other route text and relative order remain unchanged

#### Scenario: Conflicting source row
- **WHEN** the revision or expected original row does not match, or the requested route name differs from that row
- **THEN** no edit is saved or applied

### Requirement: Preserve ruleset options on structured edits
Miru SHALL support enabling and disabling no-resolve on any editable RULE-SET, including classical providers. Matching the keyword, rule type and options SHALL ignore case and surrounding whitespace, while provider names remain exact. Untouched fields and parameters SHALL retain their original scalar text and order.

#### Scenario: Toggle a flag on a formatted route
- **WHEN** an operator toggles no-resolve on a classical route containing src or other options, or changes the target without editing the flag
- **THEN** only the requested target or flag changes; an existing mixed-case flag is not duplicated

### Requirement: Offer usable route filters and domain defaults
Miru SHALL expose IP-CIDR6 and GEOSITE as explicit route filters. The domain form SHALL use a target from the current configuration, allow cancellation without changes, and never submit an empty list.

#### Scenario: Use a standalone configuration
- **WHEN** there is no Nikki-style proxy group and an operator opens the domain form
- **THEN** an available target is selected; blank submission or cancellation sends no write

### Requirement: Advanced group controls preserve stored settings
Miru SHALL support `include-all`, `include-all-proxies`, `include-all-providers`, and the load-balance strategy `sticky-sessions`. A group edit SHALL validate supplied filter and exclude-filter segments using Mihomo syntax, preserve untouched fields and remove an optional filter on explicit empty input.

#### Scenario: Independent include options
- **WHEN** a user enables the aggregate flag or a separate include flag, or selects sticky-sessions
- **THEN** only changed group fields are sent and their values round-trip through YAML

#### Scenario: Explicit filter clear
- **WHEN** a user clears a group filter but leaves its exclusion unchanged
- **THEN** only the cleared filter is removed; reopening and saving without edits changes neither field

#### Scenario: Multiple filter patterns
- **WHEN** a submitted filter has backtick-delimited segments
- **THEN** supported lookarounds and inline flags are accepted and a malformed segment rejects the entire edit before writing
