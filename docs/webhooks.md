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
- Proxy settings from the environment (`HTTP_PROXY`, `HTTPS_PROXY`) are ignored, so the address check
  below always sees the real target.

## Timeout

`WEBHOOK_TIMEOUT` (default `30s`, any Go duration such as `10s` or `2m`) limits the whole request:
connecting, sending, and reading the response. All webhook jobs share one HTTP client, which keeps
connections open for reuse.

A request slower than its schedule's interval makes the next run skip (one run per job at a time).

## Blocked addresses (SSRF guard)

A webhook could otherwise reach services inside the server's network that the outside can't: cloud
metadata (`169.254.169.254`, which hands out cloud credentials), admin panels on `localhost`, routers
on `192.168.x`. This is server-side request forgery (SSRF). So by default, webhooks may only connect
to public addresses. Refused:

| Kind | Ranges |
|---|---|
| Loopback | `127.0.0.0/8`, `::1` |
| Private | `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7` |
| Link-local (incl. cloud metadata) | `169.254.0.0/16`, `fe80::/10` |
| Unspecified | `0.0.0.0`, `::` |
| Multicast | `224.0.0.0/4`, `ff00::/8` |
| Reserved | `0.0.0.0/8`, `100.64.0.0/10` (incl. Alibaba Cloud metadata), `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4` |

The check runs when connecting, on the IP the name resolved to, and again for every redirect. A
public URL that redirects inside, a DNS name pointing to `127.0.0.1`, or an address written as
`[::ffff:127.0.0.1]` is refused too. The URL itself is not checked when the job is created, so a
blocked job is accepted by the API and fails when it runs.

`WEBHOOK_ALLOW_PRIVATE=true` turns the guard off, for local development or for calling LAN services
(a NAS, Home Assistant, ...) from a self-hosted instance. The app logs a warning at startup when it's
on. The code is in `internal/scheduler/ssrf.go`.

## Outcome

| Result                 | Run    | Log                                                                      |
|------------------------|--------|--------------------------------------------------------------------------|
| 2xx                    | ok     | `job … webhook POST https://… → 201 in 132ms`                            |
| Any other status       | failed | `job … webhook failed: POST https://… → 503 in 40ms`                     |
| Timeout                | failed | `job … webhook failed: POST https://…: timeout after 30s`                |
| Network error          | failed | `job … webhook failed: POST https://…: dial tcp: lookup …: no such host` |
| Blocked address        | failed | `job … webhook failed: GET http://…: blocked: 127.0.0.1 is a loopback address (set WEBHOOK_ALLOW_PRIVATE=true to allow)` |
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

`seeds/ssrf_jobs.json` tries the guard: loopback by IP, by name, as IPv6 and IPv4-mapped IPv6, a DNS
name resolving to `127.0.0.1` (`nip.io`), `0.0.0.0`, a `DELETE` on the app's own API, cloud metadata
addresses, private networks, and one public URL as a control. Load it the same way. They run every
minute and all fail with `blocked: …`, except the control. They assume the app is on port `8080`.

With `WEBHOOK_ALLOW_PRIVATE=true` the same jobs show what the guard prevents: the loopback ones reach
the app's own `/health` (`200`), the `DELETE` reaches its API (`404`, the ID is made up), and the
metadata and private ones time out or fail to connect (unless your network has those hosts).

Public redirect services (httpbin.org, httpbingo.org) refuse to redirect to internal addresses
themselves, so there is no seed for the redirect case; it's covered by the guard all the same.
