## ADDED Requirements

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
