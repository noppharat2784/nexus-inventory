# G03-01 Container Infrastructure and Database Readiness

## Baseline and changes

Started on branch `integration/frontend-backend` at `8a70d01ab1c1f779134b5003c1d370ef6c9701f9`. The initial working tree contained the accepted G01/G02 changes and source-review evidence. The source review ZIP records that initial status. Inventory transactions, SQL schema and SQL seed remain as reviewed.

| Files | Change |
| --- | --- |
| `Dockerfile`, `.dockerignore` | Version-pinned Go builder, cached module download layer, static API executable, and a scratch runtime with a CA bundle and numeric user `65532:65532`. Build context is limited to the module and first-party application sources. |
| `compose.yaml`, `compose.demo.yaml`, `.env.example` | Local API and PostgreSQL project, named volume, dedicated network, and an explicit demo seed overlay. |
| `cmd/web/main.go`, `cmd/web/health.go` | Register `GET /healthz` against the existing pool. Sanitize database startup failure logging. |
| `cmd/web/health_test.go`, `cmd/web/health_integration_test.go` | Deadline and HTTP response checks, including real PostgreSQL and a closed pool. |

Docker CLI and Engine 29.10.2 and Docker Compose 5.8.1 were available. The ordinary sandbox could not access the Docker Desktop Linux-engine pipe. The approved Docker invocation reached the daemon.

## Architecture and local configuration

The API builds with `golang:1.26.12-bookworm`, compatible with the module's Go 1.26.5 minimum. The container listens on 8080 and publishes only a loopback host port, configurable with `NEXUS_API_PORT`. The API connects by Compose DNS to service `postgres`. The PostgreSQL connection URL has a fixed database, user, and service name. pgx reads the password from `PGPASSWORD`, supplied by Compose from the same `NEXUS_DB_PASSWORD` used for PostgreSQL initialization. This keeps the password out of the URL, including passwords with URL-reserved characters. The project uses local bridge networking and disables database TLS on that link. PostgreSQL has no host port. [Official Go image](https://hub.docker.com/_/golang), [Official PostgreSQL image](https://hub.docker.com/_/postgres).

The PostgreSQL service uses `postgres:18.7-bookworm` and mounts its project-scoped named volume at `/var/lib/postgresql`, the PostgreSQL 18 official image layout. The default data directory is `/var/lib/postgresql/18/docker`. The TCP healthcheck verifies the normal postmaster is accepting connections. The API starts after PostgreSQL is healthy. Its `/healthz` route checks the existing pool with a one-second deadline and returns JSON with `200 {"status":"ok"}` or `503 {"status":"unavailable"}`. This check covers database connectivity.

The base Compose file mounts only `sql/001_schema.sql` for initialization. The optional `compose.demo.yaml` overlay adds `sql/002_seed.sql` after the schema. The official image runs initialization scripts on an empty data directory. Restarts and container recreation reuse the existing volume. Updating credentials or adding the seed overlay after initialization does not update an existing PostgreSQL role or seed its tables. Use a fresh project and volume for demo fixtures.

## Reproduce

From the repository root in PowerShell, choose an available loopback port and a unique project name. The generated password is kept in the shell environment for these invocations. For repeated development use, copy `.env.example` to `.env` and replace the development placeholder with a project-specific password before the first startup.

```powershell
$env:NEXUS_DB_PASSWORD = [Guid]::NewGuid().ToString('N')
$env:NEXUS_API_PORT = '18080'
$project = 'nexus-g03-local-' + [Guid]::NewGuid().ToString('N').Substring(0,12)
$base = "http://127.0.0.1:$env:NEXUS_API_PORT"
docker compose -p $project config --quiet
docker compose -p $project build api
docker compose -p $project up -d --wait --wait-timeout 90
docker compose -p $project ps
docker compose -p $project exec -T postgres psql -U nexus -d nexus -v ON_ERROR_STOP=1 -c "SHOW server_version; SHOW data_directory; SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY 1;"
Invoke-WebRequest "$base/healthz"
$apiID = docker compose -p $project ps -q api
docker inspect --format '{{.Config.User}}' $apiID
Invoke-WebRequest "$base/api/tenants" -Method Post -ContentType 'application/json' -Body '{"tenant_name":"G03 container fixture"}'
Invoke-WebRequest "$base/api/tenants"
docker compose -p $project stop postgres
Invoke-WebRequest "$base/healthz" -SkipHttpErrorCheck
docker compose -p $project start postgres
# Poll /healthz until it returns 200 again.
docker compose -p $project up -d --force-recreate --wait --wait-timeout 90
Invoke-WebRequest "$base/api/tenants"
docker compose -p $project down
```

For an explicit seeded demo, choose a **new** project and an available port and run `docker compose -p $demoProject -f compose.yaml -f compose.demo.yaml up -d --build --wait`. Both examples retain the named volume on `down`.

```powershell
go vet ./cmd/... ./internal/...
go test -race -count=1 -v ./cmd/... ./internal/...
& ./scripts/test-postgres-readiness.ps1 -PostgresBin 'C:/Program Files/PostgreSQL/18/bin'
```

## Verification and acceptance

Live checks ran in project `nexus-g03-review-3c0d51473f50` on loopback port `56196`. The project was created for this task with a new named volume. The table records the completed checks.

| Check | Status | Actual evidence |
| --- | --- | --- |
| Compose configuration | PASS | Base and base-plus-demo `config --no-env-resolution` exited 0. Saved output redacts both password variables. The seed mount appears only with the demo overlay. |
| Multi-stage image build | PASS | `docker compose build api` exited 0. BuildKit pulled `golang:1.26.12-bookworm`, built `./cmd/web`, and exported the scratch runtime. |
| Fresh startup and schema | PASS | `up -d --wait --wait-timeout 90` and `ps` exited 0. PostgreSQL was healthy. `psql` reported PostgreSQL 18.7 and data directory `/var/lib/postgresql/18/docker`; it listed `products`, `reservations`, `stock_movements`, and `tenants`. |
| API connectivity and non-root configuration | PASS | The running API returned 200 on `/healthz` through its Compose-configured PostgreSQL connection. Container inspection reported user `65532:65532`. |
| API write and read | PASS | Tenant creation returned 201 with ID 1. An independent list request returned 200 and included the fixture. |
| Database outage and recovery | PASS | `stop postgres` exited 0 and the running API returned 503. `start postgres` exited 0 and the same API recovered to 200. |
| Persistence | PASS | `up -d --force-recreate --wait --wait-timeout 90` exited 0 and recreated both containers. Readiness returned 200 and a fresh API list returned the same fixture. |
| First-party vet and race tests | PASS | `go vet ./cmd/... ./internal/...` exited 0. `go test -race -count=1 -v ./cmd/... ./internal/...` exited 0 with 15 top-level tests, 86 subtests, and zero skips. `TestHealthHandler` and `TestHealthHandlerTimeout` passed. |
| Existing tagged PostgreSQL regression suite | PASS | The isolated PostgreSQL 18.4 runner exited 0. Each of its two `go test -tags=integration -race -count=1 -v ./cmd/... ./internal/...` runs passed 25 top-level tests and 114 subtests with zero skips. `TestPostgresHealthEndpoint` passed against a live pool and a closed pool. The intentional wrong-owner test exited 1 with the expected ownership error. |
| Cleanup and data isolation | PASS | `docker compose down` exited 0 and removed this project's containers and network. The dedicated volume `nexus-g03-review-3c0d51473f50_postgres-data` remains, along with the built image. The PostgreSQL 18.4 harness stopped and removed its separate temporary cluster. |

Logs: [Compose](g03-01-evidence/compose.log), [Go vet](g03-01-evidence/go-vet.log), [Go race tests](g03-01-evidence/go-race.log), and [tagged PostgreSQL tests](g03-01-evidence/go-postgres.log).

The demo overlay was validated through Compose configuration. Seed behavior was exercised by the existing PostgreSQL regression suite. The local Compose configuration uses the initialization role created by the official image and a loopback-only API port. Historical Model A cutover remains blocked pending authorized reconciliation.
