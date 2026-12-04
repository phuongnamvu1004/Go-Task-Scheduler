# Webhooks

A webhook job sends one HTTP request each time it runs. The code is in
`internal/scheduler/handler.go` (`handleWebhook`); workers call it (see [worker-pool.md](worker-pool.md)).

## The request

Built from the job's `task`:

```json
"task": {
  "url": "https://httpbin.org/post",
  "method": "POST",
  "headers": { "Authorization": "Bearer test-token", "Content-Type": "application/json" },
  "body": "{\"period\":\"daily\"}"
}
```

- `method`: `GET`, `POST`, `PUT`, `PATCH` or `DELETE`. `GET` can't have a body.
- `headers` are sent as given. No `Content-Type` is added for you: set it when you send a body.
- `User-Agent` is `Go-Task-Scheduler` unless the job sets its own.
- A `Host` header sets the request's host (Go would otherwise ignore it).
- Redirects are followed, up to 10; the final response decides the outcome.

## Timeout

`WEBHOOK_TIMEOUT` (default `30s`, any Go duration such as `10s` or `2m`) limits the whole request:
connecting, sending, and reading the response. All webhook jobs share one HTTP client, which keeps
connections open for reuse.

A request slower than its schedule's interval makes the next run skip (one run per job at a time).

## Outcome

| Result                 | Run    | Log                                                                      |
|------------------------|--------|--------------------------------------------------------------------------|
| 2xx                    | ok     | `job … webhook POST https://… → 201 in 132ms`                            |
| Any other status       | failed | `job … webhook failed: POST https://… → 503 in 40ms`                     |
| Timeout                | failed | `job … webhook failed: POST https://…: timeout after 30s`                |
| Network error          | failed | `job … webhook failed: POST https://…: dial tcp: lookup …: no such host` |
| Shutdown while sending | failed | `job … webhook cancelled: POST https://…: shutting down`                 |

Failed runs are not retried; the job runs again at its next scheduled time. The response body is read
(up to 64 KiB) and discarded; run history will store results later.

## Trying it with the seed jobs

`internal/platform/postgres/seeds/webhook_jobs.json` holds webhook jobs against public test services
([httpbin.org](https://httpbin.org), [postman-echo.com](https://postman-echo.com),
[jsonplaceholder.typicode.com](https://jsonplaceholder.typicode.com)), covering each outcome above:
2xx for every method, a redirect chain, a large response, a `503`, a 10-second delay, and an unknown
host. With the app running, create them all (needs `jq`):

```sh
jq -c '.[]' internal/platform/postgres/seeds/webhook_jobs.json | while read -r job; do
  curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:8080/jobs/webhook \
    -H 'Content-Type: application/json' -d "$job"
done
```

Most run every 1 to 10 minutes. Set `WEBHOOK_TIMEOUT=5s` to see the slow one time out. These are
shared public services: pause the jobs (`POST /jobs/webhook/{id}/pause`) when you're done.
