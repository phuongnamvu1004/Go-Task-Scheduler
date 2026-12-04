# Changelog

All notable changes to this project are documented here.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## 2026-12-03 (SCRUM-8)

> **Status: verified with temporary tests (deleted): address table, local servers with the guard on
> and off, a redirect from an allowed server to loopback, `127.0.0.1.nip.io`, and proxy env vars
> ignored. Not yet run against the app.**

### Added

- **SSRF guard for webhooks** (SCRUM-8, `internal/scheduler/ssrf.go`). Webhook requests may only
  connect to public addresses. Refused: loopback, private (incl. `fc00::/7`), link-local (incl. cloud
  metadata `169.254.169.254`), unspecified, multicast, and reserved ranges (`0.0.0.0/8`,
  `100.64.0.0/10` incl. Alibaba Cloud metadata, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`).
  - Checked at connect time on the resolved IP (`net.Dialer.Control`), so DNS names pointing inside,
    DNS rebinding, IPv4-mapped IPv6 and redirects are covered. URLs are not checked at create time.
  - A refused connection is a failed run: `blocked: 127.0.0.1 is a loopback address (set
    WEBHOOK_ALLOW_PRIVATE=true to allow)`.
  - `WEBHOOK_ALLOW_PRIVATE` (default `false`) turns the guard off; the app logs a warning at startup.
- Seed jobs `internal/platform/postgres/seeds/ssrf_jobs.json` that the guard blocks, plus a public
  control job. Documented in `docs/webhooks.md`.

### Changed

- The webhook client ignores proxy env vars (`HTTP_PROXY`, `HTTPS_PROXY`); through a proxy, the guard
  would check the proxy's address instead of the target's.

## 2026-12-03

> **Status: verified with temporary tests (deleted) against local `httptest` servers; seed endpoints
> checked once with curl. Not yet run against the app.**

### Added

- **Webhook jobs send their request** (SCRUM-7). `handleWebhook` builds the request from the job's
  `task` (method, URL, headers, body) and sends it with one shared `http.Client`.
  - `WEBHOOK_TIMEOUT` (default `30s`, Go duration) limits the whole request, response included.
  - `User-Agent: Go-Task-Scheduler` unless the job sets one; a `Host` header sets the request host.
    Redirects are followed (up to 10). No `Content-Type` is added.
  - 2xx is a successful run; any other status, a timeout or a network error is a failed run. Every
    run logs its outcome with status code and duration (always, not only in debug builds). No retries.
  - The response body is read up to 64 KiB and discarded, so connections can be reused.
  - Runs get a context from the scheduler (`runCtx`), cancelled when `Run` returns; SCRUM-9 will
    cancel it on the shutdown timeout.
- `docs/webhooks.md`: request format, timeout, outcomes, how to load the seed jobs.

### Changed

- Seed jobs (`internal/platform/postgres/seeds/webhook_jobs.json`) now call real public test services
  (httpbin.org, postman-echo.com, jsonplaceholder.typicode.com) instead of `example.com` URLs, one per
  outcome: 2xx for each method, redirects, a large response, `503`, a slow endpoint, an unknown host.
- Handlers return an `error` and take a context; `dispatch` and `handleWebhook` are `Scheduler`
  methods. The debug "finished" line says `(ok)` or `(failed)`.
- `scheduler.New` takes `config.SchedulerConfig` instead of the worker count.
- The per-run `fired: webhook …` log line is replaced by the outcome line.

## 2026-11-15

> **Status: verified with a temporary test (deleted), not yet run against the app.**

### Added

- **Worker pool for job execution** (SCRUM-6). Cron no longer runs handlers itself:
  - `fire` (cron goroutine) only queues the run on a buffered channel (`runQueueSize`, 100). If the
    queue is full, the run is skipped and logged, so cron never blocks.
  - `WORKERS` goroutines (env `WORKERS`, default `4`, must be ≥ 1) take runs and call the handler for
    the task type (`dispatch`, moved from `fire`). A panicking handler is logged, not fatal.
  - One run per job at a time: a job that is still queued or running is skipped (and logged) when it
    is due again. This replaces `cron.SkipIfStillRunning`, which no longer helps once `fire` returns
    immediately. The check is per job ID, so it also covers a job updated mid-run.
  - On shutdown, `Run` stops cron, then lets the workers finish the queued runs and waits for them.
  - Debug builds (`make run-debug`) log each run with the worker number that took it, how long it
    waited in the queue, and how long it took (`debugf`, a no-op in normal builds). Skipped runs and
    panics are always logged.
- New file `internal/scheduler/worker.go`.

### Changed

- `scheduler.New` takes the worker count; `config.Config` has a `Scheduler` section.
- **Docs reorganized.** README.md is now a short index: intro, requirements, quick start, links to the
  guides, project structure. The rest moved to guides in `docs/`:
  - `docs/setup.md`: configuration, make targets, local Postgres, migrations, running, building,
    Swagger, debug build.
  - `docs/schedules.md`: cron syntax, time zones, DST, rules.
  - `docs/worker-pool.md` (new): how due jobs are queued and executed, `WORKERS`, logs, limits.
- **Swagger spec moved** from `docs/` to `docs/swagger/` (Go package `swagger`). `make swag` writes
  there; `internal/platform/http/docs_handler.go` imports the new path. The Swagger UI URL is unchanged.

### Fixed

- Setup docs referred to `compose.yaml`; the file is `docker-compose.yaml`.

## 2026-10-29

> **Status: tested manually.** Migrations `00001`/`00002` applied to the existing local database and a
> fresh schema; `make migrate-up`, `migrate-status` and `migrate-down` checked.

### Added

- **Per-job time zone** (SCRUM-2). Jobs have a `timezone` (IANA name, e.g. `Europe/Berlin`), default
  `UTC`; the schedule is evaluated in it.
  - API: `timezone` in the create request, the PATCH request (`""` resets to UTC) and every job
    response. An unknown zone, `Local`, or a `CRON_TZ=`/`TZ=` prefix in `schedule` returns `400`.
  - Migration `00002_add_timezone.sql`: `timezone TEXT NOT NULL DEFAULT 'UTC'`, so existing jobs get UTC.
  - `Job.CronSpec()` builds the cron spec as `CRON_TZ=<timezone> <schedule>`; `Job.Validate` parses
    that full spec, and the scheduler registers it with cron.
  - `cmd/scheduler/main.go` imports `time/tzdata`, embedding the time zone database (~450 KB) so zones
    also work in minimal Docker images that have none.
  - Debug `GET /debug/scheduler/pool` shows each job's `timezone`, and `next_run` in that zone.
  - Seed jobs in `seeds/webhook_jobs.json` have a `timezone` (mostly `UTC`, a few real zones).

### Changed

- `job.NewJob` and `Job.Update` take a `timezone` argument; `job.CreateInput` / `job.UpdateInput`
  have a `Timezone` field.

## 2026-10-28

### Added

- **Database migrations with [goose](https://github.com/pressly/goose)** (SCRUM-1).
  - Migrations are SQL files in `internal/platform/postgres/migrations/`, embedded into the binary
    and applied by `NewPool` on startup, before the scheduler loads jobs.
  - Applied versions are tracked in `goose_db_version` (in `DB_SCHEMA`). A Postgres advisory lock
    keeps two instances starting at the same time from running a migration twice.
  - `00001_create_jobs.sql` is the old `schema.sql`. It still uses `IF NOT EXISTS`, so databases
    created before this change adopt it without any changes to their tables.

- **`Makefile`** for common tasks (`make` lists them): `run`, `run-debug`, `check`, `swag`, `db-up`,
  `db-down`, `migrate-create name=...`, `migrate-up`, `migrate-status`, `migrate-down` (prints a
  warning and waits 5s). The `migrate-*` targets run the goose CLI pinned to the library version and
  read the same `DB_*` settings from `.env` as the app.

### Removed

- `internal/platform/postgres/schema.sql`; new schema changes go in a new migration file.

## 2026-10-26

### Added

- **Manual test run** against the running app and local Postgres with a `* * * * *` webhook job:
  create, get, patch `{"task":{"method":"POST"}}`, pause, resume, delete. After each step the pool was
  checked via `/debug/scheduler/pool` and the firing logs. All passed.
- **Scheduler, part 2: cron** using [robfig/cron v3](https://github.com/robfig/cron). Jobs fire on
  their schedule but are only logged; execution is a TODO (roadmap step 3).
  - Each pool entry now stores the cron `EntryID` it was registered under. Adding a job calls
    `cron.AddFunc`; updating it removes the old entry and adds a new one (cron can't update entries);
    pausing or deleting it calls `cron.Remove`.
  - `Run` starts cron, and on shutdown stops it and waits for runs in progress.
  - Cron runs in UTC, skips a run if the previous run of the same job is still going
    (`SkipIfStillRunning`), and logs panics in a run instead of crashing (`Recover`).
  - When a job is due, cron calls `fire` (in `scheduler.go`) on its own goroutine; it only uses the job
    snapshot captured at registration and never touches the pool. `fire` picks the handler for the
    job's task type with a type switch.
  - `internal/scheduler/handler.go` holds one handler per task type; `handleWebhook` logs
    `scheduler: job <id> (<name>) fired: webhook <METHOD> <URL>`. Sending the request is a TODO.
  - Debug `GET /debug/scheduler/pool` also shows each job's `entry_id` and `next_run`.

### Changed

- **Breaking:** updating a webhook job is now `PATCH /jobs/webhook/{id}` (was `PUT`), since the body is a
  partial update. `PUT` returns `405`.
- `Job.Validate` parses the schedule with `cron.ParseStandard`; an invalid schedule now returns `400`
  (resolves the TODO in `job.go`).

- **Scheduler debug endpoints**, only in builds with `-tags debug` (`go run -tags debug ./cmd/scheduler`):
  `POST /debug/scheduler/pause`, `GET /debug/scheduler/pending`, `GET /debug/scheduler/pool`,
  `POST /debug/scheduler/resume`. While paused, the scheduler keeps receiving changes but parks them
  in a pending list instead of applying them; resume applies them in arrival order.
  - Code is in `internal/scheduler/debug.go`; `debug_off.go` holds empty stand-ins for normal builds,
    where the debug state is 0 bytes and the routes don't exist (404).
  - The endpoints run their work on the scheduler's `Run` goroutine, so the pool still has a single owner.
  - Not in the Swagger docs, since they don't exist in normal builds.

## 2026-10-22

### Added

- **Scheduler, part 1: the job pool** (`internal/scheduler/`). Jobs are not executed yet.
  - On startup, before the HTTP server listens, `Load` fills an in-memory pool
    (`map[jobID]*entry`) with all active jobs.
  - `job.Service` notifies a `job.ChangeListener` after every successful create, update, pause,
    resume and delete. The scheduler implements it and queues each change on a channel.
  - `Run` (a background goroutine) applies the queued changes one at a time: adds or updates
    active jobs, removes paused or deleted ones, and ignores an update older than the one it holds.
  - Only the `Run` goroutine touches the pool, so it needs no lock.
- `job.ListFilter.Status`, used to load only active jobs.

- `GET /health` replaces `GET /healthz`: per-service status (currently `postgres`). Returns `503` if any
  service is down; error details are logged, not returned. Each check has a 2s timeout.
  New dependencies are added as one entry in the check map in `internal/app/app.go`.

### Changed

- Split `internal/job/http/` so handler files only hold routes and handlers. No behavior or API changes.
  - `job_dto.go`: `jobResponse`, `errorResponse`, `toJobResponse(s)`.
  - `webhook_dto.go`: `webhookJobRequest`, `webhookJobPatchRequest`, `webhookTaskPatchRequest`, `apply`.

### Fixed

- Swagger generation failed after the patch DTOs were renamed to `webhookJobPatchRequest` /
  `webhookTaskPatchRequest`: the `@Param` annotation on `Update` still referenced the old name.
  - `helpers.go` (was `respond.go`): `decodeJSON`, `writeJSON`, `writeError`, `writeBadRequest`.

## 2026-10-19

> **Status: tested manually on 2026-10-26.**

### Added

- Swagger UI at `/swagger` on the API port, using [swaggo](https://github.com/swaggo/swag).
  The spec in `docs/` is generated from handler annotations with
  `go tool swag init -g cmd/scheduler/main.go --parseInternal -o docs`.
- `swag` CLI pinned as a Go tool dependency in `go.mod` (`go tool swag`).

### Changed

- Job handlers moved to `internal/interfaces/http/jobs/`, one file per task type.
  `JobHandler` → `jobs.Handler`, `WebhookJobHandler` → `jobs.WebhookHandler`.
- Error responses use an `errorResponse` type (`{"error": "..."}`) so they appear in the API docs.
- `PUT /jobs/webhook/{id}` is now a partial update: only the fields in the body change.
- **Restructured by feature instead of by layer.** No behavior or API changes.
  - `internal/job/`: domain model and use cases (was `domain/job/` + `application/`).
    `application.JobService` → `job.Service`, with methods `Create`, `Get`, `List`, `Update`,
    `Pause`, `Resume`, `Delete` (was `CreateJob`, `GetJob`, ...).
  - `internal/job/task/`: `Task` interface and one file per task type (was `domain/job/task.go`,
    `webhook_task.go`). `job.TaskType` → `task.Type`, `job.TaskWebhook` → `task.TypeWebhook`,
    `job.WebhookTask` → `task.Webhook`, `job.HTTPMethod` → `task.HTTPMethod`.
  - `internal/job/postgres/`: job repository (was `infrastructure/persistence/postgres/`).
    `JobRepository` → `postgres.Repository`.
  - `internal/job/http/`: `/jobs` handlers (was `interfaces/http/jobs/`).
  - `internal/platform/postgres/`: connection pool, `schema.sql`, seed data.
  - `internal/platform/http/`: health check and Swagger UI handlers.

## 2026-10-15

> **Status: tested manually on 2026-10-26.** The endpoints and Postgres repository were run against
> the live app and database. There are no automated tests yet.

### Added

- **Job domain model** (`internal/domain/job`)
  - `Task` interface with `TaskType`, implemented by `WebhookTask` (URL, method, headers, body).
  - `Job` now holds a `Task`, with `NewJob`, `Validate`, `Update`, `Pause` and `Resume`.
  - `ErrNotFound` and `ErrInvalid` errors; all validation errors wrap `ErrInvalid`.
  - `ListFilter` for listing jobs by task type.
- **Job service** (`internal/application`): `CreateJob`, `GetJob`, `ListJobs`, `UpdateJob`,
  `PauseJob`, `ResumeJob`, `DeleteJob`. Works with any task type.
- **Postgres persistence** (`internal/infrastructure/persistence/postgres`)
  - `jobs` table in `schema.sql`, created on startup. Tasks are stored as `task_type` + `task_config` (JSONB).
  - `JobRepository` implementing create, update, find by ID, list and delete.
  - Task encoding/decoding by task type in `task_codec.go`.
- **HTTP endpoints** (`internal/interfaces/http`)
  - `GET /jobs` lists jobs of all task types.
  - Webhook jobs under `/jobs/webhook`: `POST /`, `GET /`, `GET /{id}`, `PUT /{id}`,
    `DELETE /{id}`, `POST /{id}/pause`, `POST /{id}/resume`.
  - Shared JSON request/response helpers with error mapping (`400` invalid input, `404` not found, `500` otherwise).
- Request logging and panic recovery middleware.

### Changed

- Switched the HTTP router from `net/http`'s `ServeMux` to [chi](https://github.com/go-chi/chi) for route groups.
  Each task type registers its routes in its own file under the `/jobs` group.
- `job.Repository`: `Save` split into `Create` and `Update`; `FindAll` takes a `ListFilter`.
- Code comments trimmed to be shorter and clearer.

### Known limitations

- Schedules are only checked for being non-empty; cron expressions are not validated yet.
- `schema.sql` only creates missing tables; column changes need a migration tool (e.g. goose).
- The scheduler loop that actually runs jobs is not implemented yet.
