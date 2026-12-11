# provider-editing Specification

## Purpose
Безопасное и предсказуемое редактирование rule- и proxy-провайдеров: сохранение YAML, единая валидация POST/PUT, корректный `expected_status` и отображение полей как данных.

## Requirements

### Requirement: Expected status syntax

POST и PUT прокси-провайдера SHALL принимать `expected_status` строкой в формах одиночного кода (`204`), списка через `/` (`200/204`) и включающего диапазона (`200-299`). Каждый код SHALL быть целым от 100 до 599, диапазон SHALL быть возрастающим. JSON-число SHALL приниматься как совместимый синоним и сохраняться строкой. Пустая строка SHALL очищать ключ `expected-status`. Неверный синтаксис SHALL возвращать 4xx без изменения файла.

#### Scenario: Single status code

- **WHEN** клиент отправляет `health_check.expected_status` равным `"204"`
- **THEN** провайдер сохраняется, а в YAML остаётся строка `expected-status: "204"`

#### Scenario: Slash-separated statuses

- **WHEN** клиент отправляет `"200/204"`
- **THEN** значение принимается и сохраняется как строка

#### Scenario: Inclusive status range

- **WHEN** клиент отправляет `"200-299"`
- **THEN** значение принимается и сохраняется как строка

#### Scenario: Numeric JSON value is accepted for compatibility

- **WHEN** существующий клиент отправляет `health_check.expected_status` числом `204`
- **THEN** значение принимается и в YAML записывается строкой

#### Scenario: Empty expected status clears only that key

- **WHEN** PUT содержит `health_check.expected_status: ""`
- **THEN** ключ `expected-status` удаляется, остальные поля health check сохраняются

#### Scenario: Invalid expected status is rejected

- **WHEN** клиент отправляет `"2xx"`, `"0600"`, `"600"`, `"299-200"` или `"200/"`
- **THEN** API возвращает 4xx, а файл конфигурации остаётся байт-в-байт прежним

### Requirement: Provider fields render as data

UI SHALL отправлять `health_check.expected_status` строкой и выводить имя, URL, путь, фильтры и поля health check провайдера как экранированный текст. Сохранённые спецсимволы (`<`, `>`, `&`, кавычки) SHALL оставаться видимым текстом и не создавать новых элементов или обработчиков событий.

#### Scenario: Browser form submits expected status as a string

- **WHEN** браузерный smoke сохраняет health check со значением `200/204`
- **THEN** тело запроса содержит `expected_status` строкой, а не числом

#### Scenario: Benign markup-like characters stay text

- **WHEN** сохранённый провайдер содержит имя `sub<span data-miru-fixture>&"'` и URL с теми же символами
- **THEN** браузерный smoke видит эти символы в тексте строки, не находит элемент `[data-miru-fixture]` и не фиксирует ошибок страницы

### Requirement: Provider edits preserve YAML

Изменение управляемого поля провайдера SHALL сохранять комментарии и неуправляемые ключи того же YAML-отображения, включая `override`, `header`, `dialer-proxy`, `payload` и `size-limit`. Отсутствующие в запросе управляемые поля SHALL оставаться прежними; отсутствующие `format` и `url` SHALL добавляться, если пользователь задал их значение.

#### Scenario: Single field edit preserves comments and unknown keys

- **WHEN** существующий прокси-провайдер с комментариями и ключами `override`, `header`, `dialer-proxy`, `payload`, `size-limit` получает PUT только с новым `interval`
- **THEN** меняется только `interval`, а комментарии и перечисленные ключи остаются без изменений

#### Scenario: Missing rule-provider fields are added

- **WHEN** у rule-провайдера нет `format` и `url`, и PUT явно задаёт оба значения
- **THEN** ключи добавляются, а остальные ключи и комментарии сохраняются

#### Scenario: Health check partial edit

- **WHEN** PUT задаёт только `health_check.expected_status`
- **THEN** остальные поля health check и неизвестные ключи внутри `health-check` не меняются

### Requirement: Legacy numeric expected status is preserved

Старый YAML со скалярным числовым `expected-status` SHALL читаться как провайдер с этим значением. Правка соседнего поля SHALL NOT переписывать этот узел; строка появляется только при явном изменении `expected_status`.

#### Scenario: Read accepts an existing numeric value

- **WHEN** в конфигурации записано `expected-status: 204` без кавычек
- **THEN** провайдер присутствует в `GET /api/local` со значением `"204"`

#### Scenario: Neighboring edit keeps numeric YAML

- **WHEN** PUT меняет `interval`, не задавая `expected_status`
- **THEN** в файле остаётся прежний `expected-status: 204`, без перезаписи в строку

### Requirement: Omitted and empty provider fields

PUT SHALL сохранять значение управляемого поля, если ключ отсутствует или равен `null`; `null` SHALL NOT означать удаление. Явная пустая строка SHALL очищать только необязательные строки `filter`, `exclude-filter`, `exclude-type`, `proxy` и `health-check.expected-status`. Для остальных строк пустое значение SHALL трактоваться как отсутствие изменения. POST SHALL по-прежнему требовать обязательные поля нового провайдера.

#### Scenario: Omitted field keeps previous value

- **WHEN** PUT содержит только `name` и `expected_status`
- **THEN** ранее заданные `url`, `path`, фильтры и остальные поля сохраняются

#### Scenario: Null does not delete a health check

- **WHEN** PUT содержит `"health_check": null`
- **THEN** ключ `health-check` и его поля остаются без изменений

#### Scenario: Empty string clears a listed optional string

- **WHEN** PUT содержит `"filter": ""`
- **THEN** ключ `filter` удаляется из YAML

#### Scenario: Empty string does not clear a non-listed field

- **WHEN** PUT содержит `"path": ""` или `"url": ""`
- **THEN** соответствующий ключ сохраняет прежнее значение

### Requirement: Shared provider write validation

POST и PUT обоих видов провайдеров SHALL применять одинаковые проверки имени, обязательных полей и типа. PUT SHALL проверять запись после слияния с текущими полями, до любой мутации. Ошибка SHALL возвращать 4xx без изменения файла.

#### Scenario: Invalid rule-provider compatibility rejected on POST and PUT

- **WHEN** POST или PUT задаёт rule-провайдер с `behavior: classical` и `format: mrs`
- **THEN** оба метода возвращают 4xx, а YAML не меняется

#### Scenario: Supported rule-provider values

- **WHEN** POST или PUT проверяет итоговую запись rule-провайдера
- **THEN** допустимые `behavior`: `domain`, `ipcidr`, `classical`; допустимые `format`: `mrs`, `text`, `yaml`; для `http` обязателен URL

#### Scenario: Merged PUT is validated before writing

- **WHEN** существующий provider имеет `behavior: domain` и `format: mrs`, а PUT меняет только `behavior` на `classical`
- **THEN** итоговая запись отклоняется как несовместимая, а существующий YAML не меняется

#### Scenario: Invalid proxy-provider type rejected

- **WHEN** POST или PUT задаёт `type`, отличный от `http` и `file`, или `http` без URL
- **THEN** оба метода возвращают 4xx, а YAML не меняется

#### Scenario: Invalid name rejected consistently

- **WHEN** имя провайдера пустое, состоит только из пробелов или содержит `/`, `\`, NUL или перевод строки
- **THEN** POST и PUT возвращают 4xx без записи

### Requirement: Unique default proxy-provider cache path

Новый proxy-провайдер, создаваемый через POST без явного `path`, SHALL получать путь кеша по умолчанию, выведенный из имени. Два новых провайдера с разными именами SHALL NOT получать один и тот же путь по умолчанию. PUT без пути, с `null` или пустым `path` SHALL сохранять существующий путь; явно заданный непустой путь SHALL обрабатываться как раньше, без новых проверок конфликтов или confinement.

#### Scenario: Two providers get distinct defaults

- **WHEN** два прокси-провайдера создаются через POST без `path`
- **THEN** их сохранённые пути различаются и каждый содержит своё имя

#### Scenario: PUT without path preserves the existing path

- **WHEN** PUT не содержит `path`
- **THEN** сохранённый ранее путь не меняется

#### Scenario: UI omits default path for new providers

- **WHEN** пользователь открывает форму добавления провайдера и не меняет путь
- **THEN** UI не отправляет общий фиксированный `path`, позволяя серверу вывести значение из имени

### Requirement: Provider source and filter form
Miru SHALL show one direct download route, preserve stored values on an unrelated edit, validate include and exclude regex expressions with Mihomo's syntax and prevent saving a new HTTP source with no URL.

#### Scenario: Redacted source URL
- **WHEN** a configured HTTP source is edited without entering a replacement URL
- **THEN** the URL is omitted from the form submission and its stored value is retained

#### Scenario: New HTTP source
- **WHEN** a new HTTP source has an empty URL
- **THEN** the form stays open and makes no write request

#### Scenario: Provider filter syntax
- **WHEN** any segment of a supplied provider filter is invalid
- **THEN** the change is rejected before publishing the profile
