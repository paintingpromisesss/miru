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
Предпросмотр MUST сохранять прежний вывод для валидных поддерживаемых `domain` и `ipcidr` MRS и сохранять поддержку YAML и обычного текста для небинарных источников.

#### Scenario: Valid domain or IP CIDR ruleset
- **WHEN** предпросмотр получает валидный MRS типа `domain` или `ipcidr`, укладывающийся в лимиты предпросмотра
- **THEN** API возвращает `200`, прежний тип, те же строки в прежнем порядке и `count`, равный длине списка

#### Scenario: Ordinary YAML or text ruleset
- **WHEN** источник не объявлен и не распознан как MRS и содержит поддерживаемый YAML или текст
- **THEN** предпросмотр возвращает его правила как прежде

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
