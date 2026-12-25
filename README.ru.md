# Go SDK для DashaMail REST API v2

[Справочник 177 методов](ENDPOINTS.md) · [Документация DashaMail](https://dashamail.ru/api/) · [Примеры](examples/) · [Подготовка релиза](RELEASE.md)

SDK поддерживает все 177 операций зафиксированной спецификации REST API v2. В составе библиотеки
есть методы для адресных баз и подписчиков, сегментов, рассылок, автоматизаций, шаблонов, отчётов,
транзакционной почты, аккаунта, диалогов, обработки входящих, изображений, сайтов и виджетов.
Требуется Go 1.21 и новее. Используется стандартная библиотека Go.

## Установка

```sh
go get github.com/DashaMail/dashamail-rest-go@v0.1.0
```

## Первые запросы

Передайте ключ в переменной окружения `DASHAMAIL_API_KEY`. Для чтения баланса и адресных баз нужны соответствующие права.
Один экземпляр клиента можно использовать параллельно из разных горутин.

```go
package main

import (
    "context"
    "fmt"
    "log"
    "os"
    "time"

    dashamail "github.com/DashaMail/dashamail-rest-go"
)

func main() {
    client := dashamail.NewClient(os.Getenv("DASHAMAIL_API_KEY"))
    ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
    defer cancel()

    lists, err := client.GetLists(ctx, &dashamail.GetListsParams{
        Limit: dashamail.Int(10), Offset: dashamail.Int(0),
    })
    if err != nil {
        log.Fatal(err)
    }
    for _, list := range lists.Data {
        fmt.Println(list.ID, list.Name)
    }
}
```

Для необязательных полей используйте `dashamail.String("текст")` и `dashamail.Int(0)`.
Необязательные массивы также передаются указателем: `nil` исключает параметр, а указатель на
пустой срез отправляет `[]`. Например, `empty := []string{}; params := &dashamail.SiteUpdateParams{Domains: &empty}`
удаляет все дополнительные домены сайта. Флагам, которые включаются самим присутствием, передавайте
только `dashamail.Int(1)`. Для выключения такого флага оставьте его пустым. У переключателей
с двумя значениями можно явно передать ноль. Дополнительные поля адресной базы заполняйте
в `Merge` ключами вида `merge_1`, `merge_2`. Параметры, которые документация определяет как
JSON-строку, формируйте через `dashamail.JSONText`. Для выгрузки заявок и посетителей сайта
в CSV используйте `SiteLeadsCSV` и `SiteVisitorsCSV`: исходная таблица находится в `CSVResponse.CSV`.
Для локального файла импорта используйте `ImportMembersMultipart` — multipart-поле `import-file`;
JSON-метод `ImportMembers` остаётся для ссылки `file` и содержимого `content`.

## Примеры

| Команда | Действие | Дополнительные переменные |
| --- | --- | --- |
| `go run ./examples/balance` | Получить баланс и лимиты | — |
| `go run ./examples/lists` | Пройти по страницам адресных баз | — |
| `go run ./examples/send` | Отправить одно реальное письмо | `DASHAMAIL_TEST_FROM`, `DASHAMAIL_TEST_TO`, `DASHAMAIL_SEND_TEST=1` |
| `go run ./examples/status` | Проверить статус по ID транзакции | `DASHAMAIL_TRANSACTION_ID` |
| `go run ./examples/batch` | Добавить два адреса в тестовую базу | `DASHAMAIL_TEST_LIST_ID`, `DASHAMAIL_TEST_EMAIL_1`, `DASHAMAIL_TEST_EMAIL_2`, `DASHAMAIL_TEST_IMPORT=1` |

При отправке используйте подтверждённый адрес и согласованный тестовый ящик. Успешный ответ
`SendMessage` подтверждает приём запроса. Для проверки доставки передайте полученный
`TransactionID` в `CheckMessage`. События появляются с задержкой, поэтому сразу после отправки
возможен ответ 404 с кодом 4. Повторно запросите статус по тому же идентификатору.
При частичном импорте проверьте `AcceptedIDs()`, `AcceptedMembers()` и счётчики отклонённых адресов.

## Ошибки и совместимость

```go
var apiErr *dashamail.APIError
if errors.As(err, &apiErr) {
    fmt.Println(apiErr.StatusCode, apiErr.Code, apiErr.RetryAfter)
}
```

Тайм-аут по умолчанию составляет 30 секунд, ограничение на размер ответа — 64 МиБ.
Настройки задаются через `WithHTTPClient` и `WithResponseLimit`. Переадресации отключены.
Автоматического повтора отправки нет. При неопределённом результате проверьте журнал по идентификатору письма.

Структуры ответов основаны на примерах OpenAPI. В `Data` доступны известные поля, в `Meta` —
метаданные страниц, в `Raw` — исходная JSON-обёртка, включая нестандартные и новые поля.
Не записывайте в публичный лог содержимое `Raw` и `APIError.Details`: они могут содержать данные аккаунта.
Для оптимизации изображений доступны `OptimizeImage`, `OptimizeMultipart`,
`OptimizeImageBinary` и `OptimizeMultipartBinary`. Загружаемые файлы буферизуются в памяти.

## Разработка

```sh
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
python3 scripts/generate.py --check
python3 scripts/audit.py
```

Обычные тесты используют локальный HTTP-сервер. Для чтения данных реального аккаунта
установите `DASHAMAIL_LIVE=1` и ключ с правами чтения баланса, баз и рассылок, затем запустите
`go test -count=1 -run '^TestLive$' -v .`. Проверку сайтов включает `DASHAMAIL_LIVE_SITES=1`.
Укажите `DASHAMAIL_TRANSACTION_ID`, чтобы проверить статус имеющейся транзакции.

## Доставка транзакционных писем

После приёма одного запроса отправки сохраните собственный `MessageID` и выданный API
`TransactionID`. Они могут отличаться. Метод `CheckMessage` принимает `TransactionID`.
Для запроса журнала используйте `GetLogParams.MessageID` с исходным идентификатором.

```go
ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
defer cancel()
status, err := client.WaitForDelivery(ctx, transactionID, 5*time.Second)
if err != nil {
    return err
}
fmt.Println(status.Data.Data.Status, status.Data.Data.Statusname)
```

Метод опрашивает только статус ранее созданного письма. Серверу могут понадобиться несколько
секунд для индексации. В этот период возможен ответ HTTP 404 с кодом API 4. Метод ограничивает
ожидание сроком контекста и возвращает запись при доставке, открытии или окончательном отказе.
Всегда проверяйте сам статус: завершившийся опрос может вернуть и возврат. Отдельно проверяйте
событие `DELIVERED` по исходному идентификатору и адресу. Факт открытия не доказывает, что письмо
прочитал человек. При ошибке `ErrUnknownReceipt` сначала проверьте журнал, чтобы избежать дубля.

## Повторение независимых проверок

В обычном режиме `go test ./...` работает локально. Для следующих команд нужен ключ отдельного аккаунта
с правами на соответствующие операции в `DASHAMAIL_API_KEY`. Устанавливайте его через менеджер секретов.

| Тест | Способ запуска | Что проверяет |
| --- | --- | --- |
| Дополнительное чтение | `DASHAMAIL_AUDIT=readmore go test -count=1 -v -run '^TestAuditReadMore$' .` | Вебхуки, шаблоны, маршруты, транзакционная статистика, сегменты, рассылки. Для сводного отчёта укажите `DASHAMAIL_REPORTS=1` и используйте аккаунт с завершённой рассылкой. |
| Сайты | `DASHAMAIL_AUDIT=sites go test -count=1 -v -run '^TestAuditSites$' .` | Нужны право sites.read, существующий сайт и хотя бы один доступный отчёт. Отсутствующие данные 404/4 учитываются отдельно. |
| Изображения | `DASHAMAIL_AUDIT=images go test -count=1 -v -run '^TestAuditImages$' .` | Оптимизация синтетического PNG из base64 и multipart. |
| Проверка принятого письма | `DASHAMAIL_AUDIT=receipt go test -count=1 -v -run '^TestAuditReceipt$' .` | Задайте `DASHAMAIL_TRANSACTION_ID`, `DASHAMAIL_MESSAGE_ID`, `DASHAMAIL_TEST_TO`. Проверка читает статус и журнал без отправки. |
| Ограниченный токен | `DASHAMAIL_AUDIT=scope go test -count=1 -v -run '^TestAuditScope$' .` | Требует тестового ключа без sites.read, ожидает HTTP 403 и код 62. |

### Временные данные

Тест жизненного цикла меняет данные. Только для выделенного тестового аккаунта с отключёнными
автоматическими письмами. Определите `DASHAMAIL_TEST_DOMAIN` как принадлежащий вам тестовый домен
и укажите `DASHAMAIL_TEST_MUTATIONS=1`. Выполните `DASHAMAIL_AUDIT=lifecycle go test -count=1 -v -run '^TestAuditLifecycle$' .`.
Будет создана изолированная база с уникальным именем и синтетическими адресами, один сегмент, затем
пройдёт проверка удаления. При аварийном завершении процесса проверьте в кабинете оставшиеся объекты
с префиксом Go SDK audit. Для фоновых операций проверяйте TaskID после завершения фонового задания.

После запуска `go run ./examples/send` при тестировании сохраните идентификатор ответа.
Стандартный пример отправки сохраняет настройки доставки сервиса. Для ограниченного тестового аккаунта
проверьте права тестовым вызовом. В частности, отсутствие sites.read возвращает HTTP 403 и код 62.
Если у сайта отсутствует статистика, можно получить 404/4 при доступности воронки. SDK отдаёт эту ошибку приложению.

## Проверка исходников

В каталоге SDK запустите `go test -count=1 -v ./...`. Отдельный тест отказа
во всех 177 операциях — `go test -count=1 -run '^TestIndependentAPIRejections$' -v .`.
Для фаззинга запустите команды из каталога SDK:

```sh
go test -run '^$' -fuzz '^FuzzBatchNoPanic$' -fuzztime=15s .
go test -run '^$' -fuzz '^FuzzEnvelopeNoPanic$' -fuzztime=15s .
```

При вызове методов SDK проверяет значения флагов, для которых в спецификации указан способ включения. Для флагов присутствия значение 0 отклоняется до отправки, чтобы избежать случайного включения опции. Для resize и lossy разрешены оба значения, 0 и 1.

Лицензия MIT. Автор — DashaMail.
