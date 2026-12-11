# ruleset-preview Specification

## Purpose
Предпросмотр наборов правил показывает содержимое поддерживаемых форматов и сообщает о повреждённых MRS вместо отображения бинарных данных как текста.

## Requirements

### Requirement: Invalid MRS is rejected as binary input
Предпросмотр MUST отклонять повреждённый, усечённый или неподдерживаемый вход, если источник объявлен как MRS или вход распознан как MRS. Он MUST возвращать JSON-ошибку `422` без паники, частичного списка правил и повторного разбора как YAML или текст.

#### Scenario: Declared MRS lacks a complete signature
- **WHEN** предпросмотр получает непустой усечённый или повреждённый файл от источника, объявленного как MRS
- **THEN** API возвращает JSON-ошибку `422` без списка правил

#### Scenario: Detected binary input cannot be decoded
- **WHEN** явно не маркированный источник отдаёт данные, распознанные как MRS, но их версия не поддерживается или содержимое не проходит проверку границ
- **THEN** API возвращает JSON-ошибку `422` без перехода к текстовому разбору

### Requirement: Supported ruleset previews remain compatible
Preview SHALL preserve all supported MRS domain/IPCIDR strings and support YAML payloads and plain text. The response SHALL keep name, source, type, total count and a rules array, now limited to a page. For one source version, preview and full export SHALL use the same deterministic traversal order; domain trie order need not be alphabetical.

#### Scenario: Valid domain or IP CIDR ruleset
- **WHEN** previewing a supported MRS file
- **THEN** the response reports the original decoded type and total count and the selected page of rules

#### Scenario: Ordinary YAML or text ruleset
- **WHEN** a YAML payload or plain text source fits the limits
- **THEN** the preview returns its rules in source order

### Requirement: Preview resolves exactly one source on the server
Preview MUST accept exactly one selector: a catalog ID with a snapshot-scoped item ID, or a registered rule-provider ID. It MUST resolve the stored source server-side and MUST reject caller-supplied URLs and paths. Unknown or stale selections MUST NOT trigger file or network access.

#### Scenario: Same display name in two catalogs
- **WHEN** two catalogs list same-named rulesets with distinct sources
- **THEN** previewing each item returns its own rules even if a same-named provider or cache file exists locally

#### Scenario: Selection no longer resolves
- **WHEN** a previously selected catalog item is no longer in the current snapshot, or a provider ID is unknown
- **THEN** preview reports the missing or stale selection and the UI offers to reload rather than guessing a replacement

### Requirement: Catalog registration uses the selected catalog source
Registration from a catalog preset MUST resolve the same catalog and item selector on the server, subject to provider validation, without requiring the UI to echo the stored source URL. Manual provider creation retains its explicit source input.

#### Scenario: Register a chosen catalog item
- **WHEN** the operator registers one of two same-named catalog items
- **THEN** the provider is registered using the chosen item's source, not the other item's source or a display field

### Requirement: Local preview data requires confirmed source association
Preview MUST read a file only if it belongs to the selected source. A configured file provider's authorized path establishes the association for that provider. Catalog and HTTP-provider previews MUST fetch their selected URL when no trusted cache provenance exists. Name, basename, size, path alone for HTTP providers, and current URL equality MUST NOT prove provenance.

#### Scenario: HTTP provider has a cache of unknown provenance
- **WHEN** an HTTP provider has a local cache file with no verified source binding
- **THEN** preview fetches the provider's configured URL under the public policy or returns an error; it does not show the cached bytes

#### Scenario: Registered file provider
- **WHEN** an authorized file provider's configured path contains a valid ruleset
- **THEN** preview reports `source: local` and decodes that file without dialing a remote source

### Requirement: Preview identity preserves the decoder contract
Successful previews MUST retain `name`, `source`, `type`, `count`, and `rules`. Format selection MUST come from the resolved source and its data, not from an unrelated local provider or caller hint. Malformed declared or detected MRS MUST continue to return `422` without text fallback.

#### Scenario: Resolved source supplies the format
- **WHEN** the selected entry declares MRS and its bytes are not a valid MRS ruleset
- **THEN** preview returns a sanitized `422` without a partial rules list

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

### Requirement: Search spans the versioned source and results are bounded
Preview SHALL retain and emit no more than 500 rules per page while filtering the full source. Text and YAML SHALL have input and decoded output limits. A changed source SHALL NOT supply a continuation of an older version.

#### Scenario: A match beyond the first page
- **WHEN** a search term matches only a later line in a ruleset
- **THEN** the match is returned when querying page one of the filtered results

#### Scenario: Source changes between requests
- **WHEN** the client submits a previous version after bytes or source identity change
- **THEN** the response is a 409 and no rows from the new version are spliced into the old page

### Requirement: Full text export is a separate cancellable stream
Miru SHALL export a selector's complete validated rules on a separate authenticated POST, independent of pagination or search. MRS preview and export SHALL NOT allocate a full rules-string slice. Cancellation SHALL stop iteration; a decode failure SHALL NOT start a successful attachment.

#### Scenario: Full download
- **WHEN** a limited page is displayed and the user downloads the full ruleset
- **THEN** the export returns all validated rules in source traversal order, not just the current page or search matches

#### Scenario: User closes or changes preview
- **WHEN** a request is abandoned or an older response arrives late
- **THEN** the abandoned request is cancelled and cannot replace another dialog's content

### Requirement: Catalog filters use consistent category identity
The category menu, counts, filters, and rows SHALL use the same category key from the selected source. Empty categories SHALL be shown as Other without changing the catalog or item identifier used for actions.

#### Scenario: Filter a source with uncategorized entries
- **WHEN** the user selects Other in a catalog
- **THEN** the count matches the displayed uncategorized entries and actions still identify the selected source and item
