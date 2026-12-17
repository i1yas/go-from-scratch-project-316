# Парсер сайтов (Go)

[![Linter and tests](https://github.com/i1yas/go-from-scratch-project-316/actions/workflows/ci.yml/badge.svg)](https://github.com/i1yas/go-from-scratch-project-316/actions/workflows/ci.yml)
[![hexlet-check](https://github.com/i1yas/go-from-scratch-project-316/actions/workflows/hexlet-check.yml/badge.svg)](https://github.com/i1yas/go-from-scratch-project-316/actions)

Утилита для обхода и анализа сайтов

## Установка

Требуется Go 1.26.11

```bash
git clone https://github.com/i1yas/go-from-scratch-project-316.git
cd go-from-scratch-project-316
make build
```

## Использование

### Обход сайта, параметры по умолчанию

```bash
./bin/hexlet-go-crawler http://mysite/page
```

<details>
<summary>Вывод команды</summary>

```json
{
    "root_url": "http://mysite/page",
    "depth": 10,
    "generated_at": "2026-11-29T19:38:07Z",
    "pages": [
        {
            "url": "http://mysite/page",
            "depth": 0,
            "http_status": 200,
            "status": "ok",
            "seo": {
                "has_title": true,
                "has_description": true,
                "has_h1": true,
                "title": "Example page",
                "description": "This is page description"
            },
            "assets": [
                {
                    "url": "http://mysite/logo.png",
                    "type": "image",
                    "size_bytes": 0,
                    "status_code": 400,
                    "error": "bad request"
                },
                {
                    "url": "http://mysite/script.js",
                    "type": "script",
                    "size_bytes": 3464,
                    "status_code": 200
                },
                {
                    "url": "http://mysite/common.css",
                    "type": "style",
                    "size_bytes": 516,
                    "status_code": 200
                },
                {
                    "url": "http://mysite/special.css",
                    "type": "style",
                    "size_bytes": 124,
                    "status_code": 200
                }
            ],
            "broken_links": [
                {
                    "url": "http://mysite/broken",
                    "status_code": 400,
                    "error": "bad request"
                },
                {
                    "url": "http://mysite/logo.png",
                    "status_code": 400,
                    "error": "bad request"
                }
            ],
            "discovered_at": "2026-11-29T19:38:07Z"
        },
        {
            "url": "http://mysite/about",
            "depth": 1,
            "http_status": 200,
            "status": "ok",
            "seo": {
                "has_title": false,
                "has_description": false,
                "has_h1": false,
                "title": "",
                "description": ""
            },
            "assets": [
                {
                    "url": "http://mysite/common.css",
                    "type": "style",
                    "size_bytes": 516,
                    "status_code": 200
                }
            ],
            "broken_links": [],
            "discovered_at": "2026-11-29T19:38:07Z"
        },
        {
            "url": "http://mysite/contacts",
            "depth": 2,
            "http_status": 200,
            "status": "ok",
            "seo": {
                "has_title": true,
                "has_description": false,
                "has_h1": false,
                "title": "Contacts",
                "description": ""
            },
            "assets": [
                {
                    "url": "http://mysite/common.css",
                    "type": "style",
                    "size_bytes": 516,
                    "status_code": 200
                },
                {
                    "url": "http://mysite/special.css",
                    "type": "style",
                    "size_bytes": 124,
                    "status_code": 200
                }
            ],
            "broken_links": [],
            "discovered_at": "2026-11-29T19:38:07Z"
        },
        {
            "url": "http://mysite/empty",
            "depth": 3,
            "http_status": 200,
            "status": "ok",
            "seo": {
                "has_title": false,
                "has_description": false,
                "has_h1": false,
                "title": "",
                "description": ""
            },
            "assets": [],
            "broken_links": [],
            "discovered_at": "2026-11-29T19:38:07Z"
        }
    ]
}
```

</details>

### Ограничение глубины обхода

```bash
./bin/hexlet-go-crawler http://mysite/page --depth 1
```

<details>
<summary>Вывод команды</summary>

```json
{
    "root_url": "http://mysite/page",
    "depth": 1,
    "generated_at": "2026-11-29T19:51:01Z",
    "pages": [
        {
            "url": "http://mysite/page",
            "depth": 0,
            "http_status": 200,
            "status": "ok",
            "seo": {
                "has_title": true,
                "has_description": true,
                "has_h1": true,
                "title": "Example page",
                "description": "This is page description"
            },
            "assets": [
                {
                    "url": "http://mysite/logo.png",
                    "type": "image",
                    "size_bytes": 0,
                    "status_code": 400,
                    "error": "bad request"
                },
                {
                    "url": "http://mysite/script.js",
                    "type": "script",
                    "size_bytes": 3464,
                    "status_code": 200
                },
                {
                    "url": "http://mysite/common.css",
                    "type": "style",
                    "size_bytes": 516,
                    "status_code": 200
                },
                {
                    "url": "http://mysite/special.css",
                    "type": "style",
                    "size_bytes": 124,
                    "status_code": 200
                }
            ],
            "broken_links": [
                {
                    "url": "http://mysite/broken",
                    "status_code": 400,
                    "error": "bad request"
                },
                {
                    "url": "http://mysite/logo.png",
                    "status_code": 400,
                    "error": "bad request"
                }
            ],
            "discovered_at": "2026-11-29T19:51:01Z"
        },
        {
            "url": "http://mysite/about",
            "depth": 1,
            "http_status": 200,
            "status": "ok",
            "seo": {
                "has_title": false,
                "has_description": false,
                "has_h1": false,
                "title": "",
                "description": ""
            },
            "assets": [],
            "broken_links": [],
            "discovered_at": "2026-11-29T19:51:01Z"
        }
    ]
}
```

</details>

### Проверка страницы без обхода вложенных ссылок

```bash
./bin/hexlet-go-crawler http://mysite/page --depth 0
```

<details>
<summary>Вывод команды</summary>

```json
{
    "root_url": "http://mysite/page",
    "depth": 0,
    "generated_at": "2026-11-29T19:51:12Z",
    "pages": [
        {
            "url": "http://mysite/page",
            "depth": 0,
            "http_status": 200,
            "status": "ok",
            "seo": {
                "has_title": true,
                "has_description": true,
                "has_h1": true,
                "title": "Example page",
                "description": "This is page description"
            },
            "assets": [],
            "broken_links": [],
            "discovered_at": "2026-11-29T19:51:12Z"
        }
    ]
}
```

</details>

### Обход с задержкой

Задержка задается в формате `<amount><unit>` (например `100ms`, `20s`, `1m`)

```bash
./bin/hexlet-go-crawler http://mysite/page --delay 200ms
```

### Обход с заданным таймаутом

Таймаут запроса задается в формате `<amount><unit>` (например `100ms`, `20s`, `1m`)

Нулевой таймаут (`0s`) означает отсутствие ограничения времени выполнения запроса.

```bash
./bin/hexlet-go-crawler http://mysite/page --timeout 5s
```

### Обход с указанием RPS

Заданный RPS будет конвертирован в задержку (`--delay`). Если указаны одновременно `--rps` и `--delay`, приоритет имеет `--rps`.

```bash
./bin/hexlet-go-crawler http://mysite/page --rps 10
```

### Количество повторных попыток

```bash
./bin/hexlet-go-crawler http://mysite/page --retries 3
```

### Обход с указанием количества воркеров

[Подробнее про воркеры](#воркеры-и-порядок-обхода).

```bash
./bin/hexlet-go-crawler http://mysite/page --workers 2
```

## Особенности обхода

Способ проверки страницы зависит от того, является ли она внутренней или внешней:

- внутренние страницы загружаются GET-запросом
- внешние страницы сначала проверяются HEAD-запросом, если требуется, выполняется повторная проверка GET-запросом ([подробнее](#переключение-с-head-на-get))
- ресурсы проверяются HEAD-запросом. Если ответ содержит один из кодов переключения, выполняется повторная проверка методом GET
- анализ содержимого: для внутренних страниц проверка SEO и парсинг ссылок, для ресурсов — подсчет размера тела
- вложенные ссылки добавляются в очередь обхода

### Начальная страница

Начальная страница всегда попадает в список страниц `pages`. Исключение: контекст завершился до запуска анализа.
При ошибке страница попадает в отчет с информацией об ошибке (`status`, `http_status`, `error`).

### Анализ содержимого страниц

Утилита анализирует только внутренние страницы с Content-Type документа. Если внутренняя страница перенаправляет на внешнюю, содержимое конечной страницы не анализируется.

Документом считается HTML, RSS-лента и XML.

Поддерживаемые Content-Type:

- `text/html` - HTML
- `application/rss+xml` - RSS
- `application/xml` - XML
- `text/atom+xml` - Atom (аналог RSS)
- `text/xml` - XML

### Внешние ссылки

- Внешние страницы проверяются на доступность, но не анализируются
- Внешние ресурсы анализируются также как внутренние

Внутренними считаются ссылки с той же схемой, хостом и портом, что и у начального адреса.

При начальном адресе `http://domain.com` внешними считаются ссылки:
- `http://other.com` - другой домен;
- `http://sub.domain.com` - другой поддомен;
- `https://domain.com` - другая схема;
- `http://domain.com:8080` - другой порт.

### Перенаправления

Максимальное количество последовательных перенаправлений - 10.

Задержка между перенаправлениями такая же, как [задержка между запросами](#задержка-между-запросами).

### Задержка между запросами

Указанная задержка гарантирует минимальное время между началом соседних запросов.

Задержка общая для всех доменов.

### Подсчет размера ресурса

Размер ресурса подсчитывается на основе Content-Length, если он не указан, проверяется фактический размер тела ответа.

### Переключение с HEAD на GET

Для внешних страниц и ресурсов сначала выполняется HEAD-запрос. Если ответ содержит один из перечисленных ниже HTTP-кодов, выполняется повторная проверка методом GET.

HTTP-коды переключения на GET: `400`, `401`, `403`, `404`, `405`, `501`.

### Повторные попытки

Повторная попытка выполняется в следующих случаях:

- Получена сетевая ошибка таймаута (в том числе при установке соединения и TLS handshake).
- Соединение было сброшено или прервано (ECONNRESET, ECONNABORTED)
- Не удалось установить соединение (ECONNREFUSED)
- Запись в соединение завершилась ошибкой (EPIPE)
- Соединение было неожиданно прервано во время чтения ответа
- Получен HTTP-ответ с кодом 429 или 5xx.

Другие сетевые ошибки и HTTP-ответы автоматически не считаются поводом для повторной попытки.

#### Задержка между повторными попытками (backoff)

Задержка между повторными попытками увеличивается экспоненциально:

- Если `--delay` не указан, начальная задержка составляет 50ms и далее удваивается с каждой попыткой: 50ms, 100ms, 200ms, 400ms и т. д.
- Если `--delay` указан, начальная задержка равна его значению и далее удваивается с каждой попыткой: `delay`, `2 * delay`, `4 * delay`, `8 * delay` и т. д.

### Воркеры и порядок обхода

Обработка ссылок выполняется параллельно несколькими воркерами.
Каждый воркер одновременно обрабатывает одну ссылку: проверяет её доступность, загружает содержимое и анализирует его.

Обход выполняется в ширину (BFS): уровни вложенности обрабатываются последовательно, ссылки внутри одного уровня — параллельно.

- Сначала обрабатывается начальный адрес (depth=0).
- Затем все найденные на нём внутренние ссылки (depth=1).
- Затем ссылки, найденные на предыдущем уровне (depth=2), и так далее.

Переход к следующему уровню происходит только после завершения обработки всех ссылок текущего уровня.

Задержка между запросами общая для всех воркеров.

## Флаги

| Флаг           | По умолчанию       | Описание                                                                  |
| -------------- | ------------------ | ------------------------------------------------------------------------- |
| `--depth`      | 10                 | Максимальная глубина обхода                                               |
| `--retries`    | 1                  | Количество [повторных попыток](#повторные-попытки) при неуспешном запросе |
| `--delay`      | 0s                 | Минимальная [задержка между запросами](#задержка-между-запросами)         |
| `--timeout`    | 15s                | Таймаут запроса                                                           |
| `--rps`        |                    | RPS, количество запросов в секунду, переопределяет `--delay`              |
| `--user-agent` | Go-http-client/1.1 | Значение заголовка User-Agent в запросе                                   |
| `--workers`    | 4                  | Количество [воркеров](#воркеры-и-порядок-обхода)                          |
| `--help`, `-h` |                    | Справка о команде                                                         |

## Отчет обхода

Утилита выводит отчет в виде валидного JSON.

Отчет включает в себя страницы, страница включает в себя найденные на ней ресурсы и нерабочие ссылки.

### Отчет

- `root_url` - начальный адрес обхода
- `depth` - заданная глубина обхода
- `generated_at` - время формирования отчета, UTC в формате ISO 8601 (RFC 3339)
- `pages` - страницы, полученные за время обхода

### Страница

- `url` - адрес страницы
- `depth` - глубина страницы
- `http_status` - код ответа страницы
- `status` - статус ответа: при нормальном завершении запроса - текстовая часть статуса ответа (`"ok"`, `"not found"`), при ошибке - `"error"`
- `error` - ошибка при запросе к странице; только для корневой страницы (depth=0), иначе попадает в `broken_links`
- `seo` - результат проверки требований SEO
- `assets` - ресурсы страницы: картинки, скрипты, стили
- `broken_links` - нерабочие ссылки
- `discovered_at` - время обнаружения страницы, UTC в формате ISO 8601 (RFC 3339)

### Ресурс

- `url` - адрес ресурса
- `type` - тип ресурса: `"script"`, `"style"`, `"image"`, `"other"`
- `size_bytes` - размер ресурса в байтах ([способ подсчета](#подсчет-размера-ресурса))
- `status_code` - код ответа
- `error` - ошибка при запросе к ресурсу

### Нерабочая ссылка

Ссылка, запрос к которой завершился неуспешно.

- `url` - адрес ссылки
- `status_code` - код ответа
- `error` - ошибка при запросе

### Поле `error`

В поле записывается текст ошибки запроса. Возможные причины ошибки:

- Сетевая ошибка, например, соединение закрыто до получения ответа
- Таймаут запроса
- Ошибка HTTPS
- Другие причины.

Если получен ответ с кодом >= 400, записывается текстовая часть статуса.

## Команды Makefile

| Команда         | Описание                                                       |
| --------------- | -------------------------------------------------------------- |
| `build`         | Собирает приложение в исполняемый файл `bin/hexlet-go-crawler` |
| `run`           | Запускает команду без сборки, ожидает переменную `URL` на вход |
| `lint`          | Проверяет код линтером                                         |
| `lint-fix`      | Исправляет ошибки линтера                                      |
| `format`        | Форматирует код                                                |
| `test`          | Запускает тесты                                                |
| `coverage`      | Показывает покрытие тестов в терминале                         |
| `coverage-html` | Показывает покрытие тестов в виде HTML-отчета                  |
| `clean`         | Удаляет артефакты                                              |
