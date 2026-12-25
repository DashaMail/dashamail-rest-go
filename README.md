# DashaMail Go SDK · REST API v2

[Русская документация](README.ru.md) · [All 177 methods](ENDPOINTS.md) · [DashaMail documentation](https://dashamail.ru/api/)

An asynchronous application can share one Go client across goroutines. The SDK covers mailing lists,
subscriptions, segments, campaigns, automations, templates, reporting, transactional mail, account
settings, dialogs, inbound routing, image optimization, sites and widgets. All methods use
`context.Context`. Go 1.21+, standard library only.

## Install

Module path: `github.com/DashaMail/dashamail-rest-go`. Go 1.21 or later:

```sh
go get github.com/DashaMail/dashamail-rest-go@v0.1.0
```

## Read the balance

Set `DASHAMAIL_API_KEY` in the server environment. Use a scoped key and keep it out of source control.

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
    ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
    defer cancel()
    client := dashamail.NewClient(os.Getenv("DASHAMAIL_API_KEY"))
    balance, err := client.GetBalance(ctx)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(balance.Data.LimitMembers)
}
```

## Error handling and transport

Use `errors.As(err, &apiErr)` with `var apiErr *dashamail.APIError` to access
`StatusCode`, `Code`, `Message`, `Details` and `RetryAfter`. The client checks both HTTP
status and application errors inside successful HTTP responses. The default HTTP timeout is 30 s
and the response limit is 64 MiB. Configure these with `WithHTTPClient` and `WithResponseLimit`.
The SDK uses Bearer authentication, disables redirects, and does not automatically retry sends.
After an ambiguous timeout look up the message in the journal before considering another send.

## Data model

Required fields use values, optional strings and integers use pointers. Optional arrays use
pointers too: nil omits the field, while a non-nil pointer to an empty slice sends `[]`.
For example, `empty := []string{}; params := &dashamail.SiteUpdateParams{Domains: &empty}`
clears every additional site domain. `String("")` and `Int(0)` preserve explicit empty and zero values.
Omit a presence-only flag by leaving it nil.
For parameters documented as a JSON string, encode once with `JSONText`. Dynamic subscriber
fields go in `Merge`, e.g. `map[string]any{"merge_1":"Alex"}`. Use matching path and body
identifiers when both are required. The API's success models come from examples rather than
complete response schemas. Responses expose typed `Data`, unmodeled JSON in `Raw`, and
pagination in `Meta`. Inspect the rejection counters on batch success. Image uploads are buffered.
Use `SiteLeadsCSV` and `SiteVisitorsCSV` for the documented `format=csv` exports; they return
the raw table in `CSVResponse.CSV` and send `Accept: text/csv`.
Use `ImportMembersMultipart` to upload a local import file as the documented `import-file`
multipart field; the JSON `ImportMembers` method remains available for `file`/`content`.

## Examples and verification

Run `go run ./examples/balance` or `go run ./examples/lists` with an appropriate key.
The send and batch examples require separate explicit environment flags. The status example
checks a transaction without sending. See [README.ru.md](README.ru.md) and [RELEASE.md](RELEASE.md).

Run `go test ./...`, `go vet ./...`, `go test -race ./...`. The default tests are offline.
Generator checks require Python 3.10+ and gofmt: `python3 scripts/generate.py --check`
and `python3 scripts/audit.py`. The pinned OpenAPI contract lives in `spec/openapi.json`.

MIT License. Author: DashaMail.

## Transactional delivery

Store the original message ID and the API transaction ID separately. After one SendMessage call,
use CheckMessage for an immediate lookup or WaitForDelivery with a deadline and a positive interval.
The latter polls a GET only, including transient HTTP 404/code 4 during indexing. Inspect the returned
status for a terminal bounce. ErrUnknownReceipt means the response did not confirm a transaction ID.
Consult GetLog by the original message ID before attempting any resubmission. Run the existing
receipt test with DASHAMAIL_AUDIT=receipt as described in README.ru.md. Default tests never send mail.
