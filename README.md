# Nexus Inventory

Nexus Inventory is an inventory system built around a practical backend problem: two requests can both see the last units in stock unless checking and claiming availability happens atomically. The project follows that problem from PostgreSQL transactions through API behavior, contention testing, a local container setup, and a verified GitHub Actions run.

The application supports tenant and product management, stock IN and OUT movements, and reservations that can be committed or released. The React frontend includes inventory views and reports. It defaults to mock data and can use the live API during local development.

## Architecture

```mermaid
flowchart LR
    UI["React in the browser"] -->|"/api via Vite proxy"| API["Go HTTP API"]
    API --> Pool["pgx connection pool"]
    Pool --> DB[("PostgreSQL 18")]
```

The application uses Go's `net/http`, pgx v5, PostgreSQL, and a React frontend built with Vite. Docker Compose runs the API and PostgreSQL on a local network. A named volume stores PostgreSQL data. The frontend runs separately. See the [system and transaction diagrams](docs/architecture.md).

### How reservation correctness works

`available_stock = actual_stock âˆ’ SUM(reserved_qty for RESERVED reservations)`

| State | Effect |
| --- | --- |
| `RESERVED` | Holds availability while leaving actual stock unchanged. Quantity can be updated subject to available capacity. |
| `COMMITTED` | Deducts actual stock and records an OUT movement in the same transaction. The hold ends. |
| `RELEASED` | Ends the hold while leaving actual stock and movement history unchanged. |

Both terminal states are immutable. Only released reservations can be deleted. Stock-sensitive writes coordinate on the same Product row with `SELECT ... FOR UPDATE` under `READ COMMITTED`. Updates that need both locks acquire Product before Reservation. Availability is read in a fresh statement after locking, so a waiting request accounts for prior committed writes before it can claim stock. The [locking ADR](docs/adr/0001-postgresql-inventory-locking.md) explains the decision and rollback boundary.

## Run locally

Use Docker with Compose v2 or later. From the repository root, copy `.env.example` to `.env` and replace `NEXUS_DB_PASSWORD` with a local-only password. Keep the default API port `8080` if you plan to use the Vite proxy, which targets that port.

```powershell
Copy-Item .env.example .env
# Edit .env and replace the password placeholder before starting the stack.
docker compose config --quiet
docker compose up -d --build --wait
curl.exe --fail http://127.0.0.1:8080/healthz
curl.exe --fail http://127.0.0.1:8080/api/products
```

Start the frontend in a separate terminal from the repository root. Use Node.js 24 for the documented development setup. The reviewed dependency candidate clears the earlier high and critical npm audit findings. Three moderate findings remain in the development-only ESLint dependency path. See the [dependency remediation evidence](docs/engineering/G05-02R_DEPENDENCY_REMEDIATION.md).

```powershell
Set-Location frontend
npm.cmd ci
$env:VITE_DATA_SOURCE = 'api'
npm.cmd run dev
```

Use the URL printed by Vite. On Bash, use `cp` for the copy, `curl` and `npm` without `.exe` or `.cmd`, and `VITE_DATA_SOURCE=api npm run dev` for the frontend launch.

### Optional demo data

Stop the base stack before using the same API port. Choose a fresh project name and volume so PostgreSQL runs the demo initialization script after the schema.

```powershell
docker compose down
docker compose -p nexus-demo -f compose.yaml -f compose.demo.yaml up -d --build --wait
curl.exe --fail http://127.0.0.1:8080/api/products
# When finished:
docker compose -p nexus-demo -f compose.yaml -f compose.demo.yaml down
```

The base configuration initializes [the schema](sql/001_schema.sql) on an empty data directory. The demo overlay adds [the seed script](sql/002_seed.sql) at that same initialization point. Existing volumes keep their data across restarts and container recreation. `down` retains those volumes. Use a new project name if `nexus-demo` already has an initialized volume. See the [container verification report](docs/engineering/G03-01_CONTAINER_INFRASTRUCTURE.md).

## API overview

| Resource | Methods |
| --- | --- |
| `/api/tenants` Â· `/api/tenants/{id}` | Collection GET, POST Â· Item PUT, DELETE |
| `/api/products` Â· `/api/products/{id}` | Collection GET, POST Â· Item GET, PUT, DELETE |
| `/api/reservations` Â· `/api/reservations/{id}` | Collection GET, POST Â· Item GET, PUT, DELETE |
| `/api/stock-movements` | GET, POST |
| `/healthz` | GET |

`GET /healthz` checks PostgreSQL connectivity with a one-second deadline. It returns `200 {"status":"ok"}` when the database responds and `503 {"status":"unavailable"}` when the check fails. It measures readiness for database-backed requests.

## Tests and verification

From the repository root, with Go 1.26.5 or a compatible newer Go release and a C compiler for the race detector:

```powershell
go vet ./cmd/... ./internal/...
go test -race -count=1 -v ./cmd/... ./internal/...
# Windows, with a local PostgreSQL installation. Supply its bin directory.
& ./scripts/test-postgres-readiness.ps1 -PostgresBin 'C:/Program Files/PostgreSQL/18/bin'
```

The PostgreSQL runner provisions a disposable cluster and runs the tagged suite. The tagged tests require `TEST_DATABASE_URL` and `TEST_DATABASE_OWNER` for a verified test instance. Use the [test database setup](docs/engineering/G02-00_TEST_READINESS.md) or the [CI service configuration](.github/workflows/ci.yml). From `frontend/`, run `npm.cmd test`, `npm.cmd run lint`, and `npm.cmd run build`.

- **Gate 02:** 50 workers competed for 10 units. Ten reservations succeeded, 40 were rejected for insufficient stock, and no unexpected errors occurred. All 20 targeted contention repetitions produced that result. The suite covered competing terminal transitions, overlapping stock and reservation operations, rollback, and independent inventory and movement-ledger checks. [Gate 02 evidence](docs/engineering/G02_ENGINEERING_VERIFICATION.md).
- **Gate 03:** The local container build, readiness during database outage and recovery, and data persistence across container recreation were verified. [Gate 03 evidence](docs/engineering/G03-01_CONTAINER_INFRASTRUCTURE.md).
- **Gate 04:** The GitHub Actions push run for commit `86d4a2d6a7e8e3118e54b74194da6cd93bcebb6a` on `integration/frontend-backend` passed vet, race-enabled unit and PostgreSQL integration tests, all 17 required PostgreSQL test events with zero skipped tests, and the Docker image build. [Remote verification report](docs/engineering/G04-02_REMOTE_CI_VERIFICATION.md), [GitHub Actions run](https://github.com/noppharat2784/nexus-inventory/actions/runs/53123528079).

Go's race detector checks memory access within the Go process. The PostgreSQL contention cases exercise specific database interleavings and invariants. [Verification scope and release checks](docs/engineering/G05-01_PORTFOLIO_RELEASE_READINESS.md).

## Repository structure

| Path | Contents |
| --- | --- |
| [`cmd/web/`](cmd/web/) | HTTP server, handlers, health endpoint and integration tests |
| [`internal/`](internal/) | PostgreSQL data access, inventory transactions and test fixtures |
| [`frontend/`](frontend/) | React UI, mock and live API adapters |
| [`sql/`](sql/) | Schema and demo fixtures |
| [`scripts/`](scripts/) | Disposable PostgreSQL test runner |
| [`docs/`](docs/) | Architecture, decisions and engineering evidence |

## Limitations and roadmap

The API has no production authentication or authorization layer. Writes have no idempotency guarantee or recovery mechanism for ambiguous commits. Legacy reservation semantics require an audited reconciliation before an existing database can adopt the current model.

Compose is scoped to local development. Frontend containerization and production cloud deployment have not been verified or included as release capabilities. Future work includes production access control, idempotency and commit recovery, a legacy migration plan, Redis, reservation TTL, and performance benchmarking.
