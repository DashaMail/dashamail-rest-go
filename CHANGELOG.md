# Changelog

## 0.1.0 — 25 December 2026

- Initial DashaMail REST API v2 client with 177 operations.
- Context-aware calls, typed responses and API errors, partial batch results and image uploads.
- Offline contract tests, opt-in read-only tests and cross-platform CI.
- Independent Go REST v2 release audit: typed receipt validation, bounded transaction status polling, required delivery signals, positive batch IDs, validation of opt-in flags, strict negative deletion acknowledgements and regression tests.
- Opt-in list/segment lifecycle, read-only delivery correlation, real image round trips and API scope checks.
- `SiteUpdateParams.Domains` is `*[]string`: nil leaves domains unchanged, while a non-nil pointer to an empty slice clears them.
- All image optimization methods validate `resize` and `lossy` as 0/1 before sending a request.
- Client values mask the API key in all formatting paths.
- `SiteLeadsCSV` and `SiteVisitorsCSV` return raw `text/csv` exports; `format=csv` on the JSON methods is rejected early.
- `ImportMembersMultipart` uploads a local file through the documented `import-file` multipart field.
- Null response data and negative acknowledgements are rejected as errors; `merge_0` is validated as a presence flag.
