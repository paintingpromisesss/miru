## ADDED Requirements

### Requirement: Catalog filters use consistent category identity
The category menu, counts, filters, and rows SHALL use the same category key from the selected source. Empty categories SHALL be shown as Other without changing the catalog or item identifier used for actions.

#### Scenario: Filter a source with uncategorized entries
- **WHEN** the user selects Other in a catalog
- **THEN** the count matches the displayed uncategorized entries and actions still identify the selected source and item
