## ADDED Requirements

### Requirement: Bounded MRS iteration
The decoder SHALL support deterministic, cancellable iteration over raw or compressed domain and IP MRS without retaining a list of every rule. It SHALL preserve the sorted domain order of the existing materializing API, suppressing a plain domain only when its explicit suffix rule also exists. The decoder SHALL bound the decompression window, total wire bytes, number of rules, trie depth and expanded output before growing beyond the corresponding limit.

#### Scenario: Iterate a large versioned source
- **WHEN** a caller visits the same valid MRS twice without cancellation
- **THEN** it receives identical sequences including UTF-8 suffix rules and expanded IP prefixes, without retaining every rule string

#### Scenario: Callback or caller stops traversal
- **WHEN** the visitor returns an error or the context is cancelled
- **THEN** traversal stops and returns the error, not a successful partial result

#### Scenario: Compare a full domain preview
- **WHEN** a 44,096-domain offline fixture is fully decoded on the same host and Go toolchain as the baseline
- **THEN** sorted output is unchanged while allocated bytes per operation decrease by at least 40% and allocations decrease by at least a factor of three
