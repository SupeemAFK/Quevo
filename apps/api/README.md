# Quevo API

A Go API using Gin and GORM, organized as a feature-first modular monolith. It exposes `GET /api/v1/health` and sign-in, sign-out, and current-user endpoints under `/api/v1/auth`. Health does not use the database. Auth endpoints use the `users` and `sessions` tables from the versioned migrations; see [the authentication contract](../../docs/design/authentication.md). OpenAPI 3.1 JSON is served at `/openapi.json`, and Swagger UI is served at `/swagger/`.

## Run

Requires Go 1.26, as specified in `go.mod`. From this directory:

```sh
go run ./cmd/server
```

The server listens on `:8080` by default. Configuration loads an optional `.env` file from the current directory; exported environment values take precedence. `.env.example` lists the supported variables. The server, migration command, and seed command use the same configuration.

`DATABASE_URL` is optional. When it is set, the app creates a GORM PostgreSQL connection pool without pinging the database at startup. The health endpoint therefore remains available if PostgreSQL is offline. No schema or migrations are created automatically.

## Database setup

Apply versioned migrations explicitly, then seed synthetic demo accounts. Run from `apps/api` with PostgreSQL available:

```sh
make migrate-up
make seed-demo
```

The seed creates one UTC demo branch, one active service, a customer, an operator, and the operator's service authorization. It generates a random password for each new account and stores the bcrypt hash in PostgreSQL. Run it in a private terminal and save the generated login details when they appear. Rerunning the seed preserves existing passwords.

Run `go run ./cmd/seed -bank-catalog` after the demo seed to add the five synthetic banking services and their sample forms. This adds missing services to the demo branch and preserves existing service definitions and operator assignments.

## Logging

Zap writes structured JSON for application and HTTP request logs. Request logs include the method, matched route, status, and latency; query strings are omitted. Panic recovery also logs a stack trace.

## Environment variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `PORT` | `8080` | HTTP listen port |
| `DATABASE_URL` | unset | PostgreSQL connection URL; leave unset to disable database initialization |
| `TICKET_DOCUMENTS_BUCKET` | unset | Private Google Cloud Storage bucket for ticket attachments; leave unset to disable document uploads |
| `DB_MAX_IDLE_CONNS` | `5` | Maximum idle database connections |
| `DB_MAX_OPEN_CONNS` | `10` | Maximum open database connections |
| `TICKET_FEEDBACK_WINDOW` | `168h` | Time after completion during which the owner can submit feedback |
| `WAIT_ESTIMATE_LOOKBACK` | `168h` | Maximum age of recent completed tickets used to estimate wait |
| `DB_CONN_MAX_LIFETIME` | `30m` | Maximum lifetime for a pooled database connection |
| `SESSION_TTL` | `12h` | Lifetime for newly created sessions |

Ticket-document uploads use Application Default Credentials. On Cloud Run, grant the runtime service account object access on this bucket; for local uploads, configure ADC and set the bucket name without a `gs://` prefix. Uploaded bytes stay in private object storage, while PostgreSQL stores ticket ownership and document metadata. Existing database-stored documents remain readable. See [document storage and deployment setup](../../docs/document-storage.md).

## Endpoint

```sh
curl http://localhost:8080/api/v1/health
curl http://localhost:8080/swagger/
curl http://localhost:8080/openapi.json
```

Swagger UI and the OpenAPI document are available without signing in in local development and on the production API service. The deployed URL and access policy are recorded in the [Lab 5 deployment guide](../../docs/labs/lab-05/deployment.md#swagger-access-policy). API endpoint authentication and role checks remain in force when requests are sent from Swagger UI.

Response:

```json
{"status":"healthy"}
```

## Check and build

```sh
go test ./...
go vet ./...
go build -o /tmp/quevo-api ./cmd/server
```

The health handler does not connect to PostgreSQL.

## Architecture

- `cmd/server` loads configuration and starts the HTTP server.
- `internal/app` wires optional infrastructure and configures the HTTP server and router.
- `internal/platform/config` parses and validates environment variables.
- `internal/platform/database` owns the reusable PostgreSQL pool, versioned migrations, and demo seed logic.
- `internal/platform/objectstorage` implements private Google Cloud Storage access for ticket attachments.
- `internal/auth` verifies credentials, stores opaque server-side sessions, and enforces session and role checks.
- `internal/health` owns the current HTTP handler and route registration.
- `internal/queue/realtime.go` streams authorized queue-change hints over SSE. A PostgreSQL listener receives commit-aware notifications from `ticket_events` and `ticket_handoffs`; normal REST reads remain the source of truth.

Queue update streams use the existing API and PostgreSQL deployment; they do not require a separate Cloud Run service. Each API instance listens on the PostgreSQL notification channel and fans updates out to the customer who owns the changed ticket, operators with a current grant for its queue, and operators whose only access is their assigned in-flight ticket. Assigned-only streams receive notifications for that ticket only. The web app proxies the stream using its existing HttpOnly session cookie. Streams rotate before the API's write deadline; the browser reconnects normally, while streams closed by a transient HTTP failure retry with a capped backoff. The client also keeps its 10-second refetch as a fallback.

Future features should live in their own `internal/<feature>` package. A feature should add handler, service, repository, model, and DTO files only when needed, then expose a route-registration function that `internal/app/router.go` calls with a group under `/api/v1`. Keep cross-feature wiring explicit and avoid placeholder interfaces until a concrete use requires them.


Regenerate the OpenAPI spec after changing endpoint annotations or response types with `make generate-openapi` from this directory. The generated JSON is embedded into the API binary and served by the API itself.
