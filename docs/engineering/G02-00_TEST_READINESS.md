# G02-00 Test Readiness and Targeted Corrections

**Status — READY FOR REVIEW**

## Baseline

Branch `integration/frontend-backend` and HEAD `8a70d01ab1c1f779134b5003c1d370ef6c9701f9` match the G01-01 review baseline. The working copy already held the G01-01 implementation and evidence. Source inspection found the documented Model B logic, Product → Reservation lock ordering, explicit READ COMMITTED transactions, stock reads after locks, response reads before commit, and bounded rollback cleanup.

Initial `git status --short --untracked-files=all` recorded these changes before G02-00 edits.

```text
 M cmd/web/main.go
 M frontend/package-lock.json
 M frontend/src/api/inventoryApi.js
 M frontend/src/api/mockApi.js
 M frontend/src/components/forms/ProductForm.jsx
 M frontend/src/components/forms/ReservationForm.jsx
 M frontend/src/pages/ReservationsPage.jsx
 M internal/database/db.go
 M internal/product/product.go
 M internal/reservation/reservation.go
 M internal/stockmovement/stockmovement.go
 M sql/002_seed.sql
?? G01-01_SOURCE_REVIEW.zip
?? cmd/web/errors.go
?? cmd/web/errors_test.go
?? docs/G00-01_BASELINE_AUDIT.md
?? docs/engineering/G01-01_ATOMIC_INVENTORY_IMPLEMENTATION.md
?? internal/product/product_test.go
?? internal/reservation/reservation_test.go
?? internal/stockmovement/stockmovement_test.go
```

## Correction report

| Finding | G02-00 change and coverage |
| --- | --- |
| COR-01 | Mock Product Create accepts integer stock in `0..2147483647`, including the numeric strings produced by the form. The Node regression rejects negative, fractional, non-finite, and oversized values and compares the Product collection before and after rejection. |
| COR-02 | Mock Stock IN checks the remaining INT headroom before updating the Product or ledger. The Node regression reproduces the reported starting stock of 10 and requested IN quantity of 2147483647, verifies 400 and unchanged collections, and checks ordinary IN/OUT and an IN that lands exactly at INT32_MAX. |
| COR-03 | Product stock checks cover Create and explicit Update fields. Metadata validation counts Unicode code points for the three VARCHAR limits. The price check rejects the first value whose PostgreSQL two-decimal rounding would exceed DECIMAL(10,2). PostgreSQL still performs the rounding on stored values. The handler tests exercise negative, fractional, and overflowing stock, multibyte string lengths, and price overflow. The PostgreSQL HTTP smoke covers accepted boundary values, metadata-only updates, equal protected values, and 409 for valid differing stock or tenant fields. Unexpected SQLSTATE `22003` still maps to 500 through the existing error handler. |
| COR-04 | All seven JSON POST/PUT paths share a decoder that requires one object followed by EOF, permitting JSON whitespace. It preserves unknown fields and DTO semantics. The tests cover null, arrays, scalars, malformed JSON, additional values, and garbage. HTTP tests use a nil pool so any database call on rejected input fails immediately. |
| COR-05 | Snapshot assertions compare movements added after a captured baseline. Fresh-install seed assertions use a zero baseline because those fixtures explicitly record their initial IN movements. |

For general fixtures, `closing actual stock = opening actual stock + SUM(new IN) − SUM(new OUT)`. Opening stock may exist before the first movement. `CheckLedger` verifies retention of prior rows, the expected number of new movements, positive quantities, type, each stock-before/stock-after transition, and the final committed balance. The historical G01-01 evidence still contains its original global ledger assumption.

## G02-00 files

| File | Purpose |
| --- | --- |
| `cmd/web/main.go`, `cmd/web/input.go` | Wire the shared JSON decoder and input validations into the existing HTTP handlers. |
| `cmd/web/input_test.go` | Table-driven decoder, handler, input-boundary and HTTP 500 regressions. |
| `frontend/src/api/mockApi.js`, `frontend/src/api/mockApi.test.js`, `frontend/package.json` | Mock stock validation, ledger regressions, and Node test discovery. |
| `internal/testdb/database.go`, `internal/testdb/inventory.go` | Disposable database guard, schema lifecycle, committed fixtures, snapshots and assertions. |
| `cmd/web/readiness_integration_test.go` | Tagged schema, pool, fixture, seed and targeted HTTP readiness checks. |
| `scripts/test-postgres-readiness.ps1` | Provision and clean up an owned, ephemeral Windows PostgreSQL cluster and run the tagged tests. |
| `docs/engineering/G02-00_TEST_READINESS.md` | Baseline, reproducible commands, evidence and acceptance results. |

## Environment and database safety

The host is Windows amd64 with Go 1.26.5, `CGO_ENABLED=1`, GCC 15.2.0 (MinGW-w64), Node 24.19.0, npm 11.17.0 and existing frontend dependencies. Docker CLI 29.6.2 selected the `desktop-linux` context. The daemon pipe was absent, and `docker desktop start --timeout 55` exited 1 while waiting for startup. PostgreSQL 18.4 binaries were installed locally under `C:/Program Files/PostgreSQL/18/bin`. The verification runner uses those binaries to initialize its own PostgreSQL cluster.

- The runner creates a unique directory under the process temporary root, then runs `initdb` with UTF-8, dedicated credentials and SCRAM-SHA-256 authentication. It boots the new data directory in single-user mode to create `nexus_g02_test` and write a randomly generated ownership comment. `pg_ctl` then starts it on `127.0.0.1` with a dynamically selected high port.
- The helper validates the URL shape before connection and has no application database fallback. Each pooled connection checks the database, session and effective roles, database owner, exact ownership comment, and effective search path. Only a verified control connection creates a randomly named schema. The fixture pool supports eight connections, with a bounded connection timeout, query contexts and server statement and lock limits.
- Every `testdb.Open(t, seed)` gets a separate schema populated from `sql/001_schema.sql`, with `sql/002_seed.sql` applied when requested. Fixture inserts commit before returning generated IDs. Snapshots use direct SQL in a read-only, repeatable-read transaction and aggregate RESERVED rows separately from movement rows. Test cleanup closes the fixture pool and rechecks database identity before dropping its schema. The runner checks the temporary path and postmaster data directory and port before stopping and removing its cluster. No existing data directory or application volume is required.

Later tests can call `testdb.Open(t, false)`, create a Tenant and Product with the fixture helpers, and capture `testdb.Snapshot(t, pool, productID)` before invoking the production operation. Read a second snapshot afterwards, call `Check()` on the snapshot, and compare both snapshots with `testdb.CheckLedger(before, after, expectedMovementCount)`. The snapshots also expose individual reservation and movement rows for case-specific assertions.

## Reproduction

From the repository root in PowerShell:

```powershell
gofmt -w cmd/web/main.go cmd/web/input.go cmd/web/input_test.go cmd/web/readiness_integration_test.go internal/testdb/database.go internal/testdb/inventory.go
go vet ./...
go test -count=1 -v ./...
go test -race -count=1 -v ./...
& ./scripts/test-postgres-readiness.ps1 -PostgresBin 'C:/Program Files/PostgreSQL/18/bin'
```

The runner provisions and verifies the disposable target, executes `go test -tags=integration -race -count=1 -v ./...` twice, and runs an expected-failure check with a deliberately mismatched marker before teardown. In a separate PowerShell session, these commands exercise pre-connection rejection without starting a database. Each Go command should exit 1 with the guard diagnostic.

```powershell
Remove-Item Env:TEST_DATABASE_URL -ErrorAction SilentlyContinue
go test -tags=integration -count=1 -v ./cmd/web -run '^TestPostgresReadiness$'
$env:TEST_DATABASE_OWNER = [Guid]::NewGuid().ToString('N')
$env:TEST_DATABASE_URL = 'postgresql://nexus_g02_test:placeholder@127.0.0.1:5432/nexus_application?sslmode=disable'
go test -tags=integration -count=1 -v ./cmd/web -run '^TestPostgresReadiness$'
Remove-Item Env:TEST_DATABASE_URL, Env:TEST_DATABASE_OWNER -ErrorAction SilentlyContinue
```

From `frontend/`:

```powershell
npm.cmd test
npm.cmd run lint
npm.cmd run build
```

## Verification evidence

| Command | Exit | Result |
| --- | --- | --- |
| `gofmt -w …`, followed by `gofmt -l …` | 0 | PASS. No unformatted modified Go files were listed. |
| `go vet ./...` | 0 | PASS. No diagnostics. |
| `go test -count=1 -v ./...` | 0 | PASS. 13 top-level tests, 84 subtests, zero failures or skips. |
| `go test -race -count=1 -v ./...` | 0 | PASS. The same 13 top-level tests and 84 subtests ran with the race detector and produced zero failures or skips. |
| `npm.cmd test` | 0 | PASS. Five tests, zero failures or skips. |
| `npm.cmd run lint` | 0 | PASS. ESLint produced no diagnostics. |
| `npm.cmd run build` | 0 | PASS. Vite 8.3.0 transformed 620 modules. The minified JS bundle was 686.01 kB and triggered the chunk-size warning. |
| Tagged readiness with missing URL | 1 | Expected FAIL in `TestPostgresReadiness`: `TEST_DATABASE_URL must be set in integration mode`. |
| Tagged readiness with application database name in URL | 1 | Expected FAIL in `TestPostgresReadiness`: `unsafe TEST_DATABASE_URL: expected the dedicated loopback test database, role, port and sslmode=disable`. |
| `go test -tags=integration -race -count=1 -v ./...`, run 1 | 0 | PASS. 16 top-level tests, 94 subtests, zero failures or skips. PostgreSQL 18.4 returned simultaneous backend PIDs 33728 and 29060. |
| `go test -tags=integration -race -count=1 -v ./...`, run 2 | 0 | PASS. The same 16 top-level tests and 94 subtests ran with zero failures or skips. PostgreSQL 18.4 returned simultaneous backend PIDs 29724 and 30800. |
| Tagged readiness against the owned cluster with a wrong marker | 1 | Expected FAIL in `TestPostgresReadiness`: `PostgreSQL test database identity or ownership marker did not match`. |
| Disposable PostgreSQL runner | 0 | PASS. Both fresh test invocations and the negative ownership check completed. `pg_ctl` reported `server stopped` and temporary-directory cleanup completed. |

Both ordinary Go executions reported PASS for these tests.

- HTTP and input: `TestClassifyPGError`, `TestHTTPValidationWithoutDB`, `TestDecodeJSONObject`, `TestHTTPRejectsTrailingJSONBeforeDatabase`, `TestHTTPInputBoundaries`, `TestInputBoundaryValuesAccepted`, `TestUnexpectedDatabaseFailureRemains500`.
- Inventory: `TestUpdateProductInput_ProtectedFieldPresence`, `TestIsValidStatus`, `TestValidateCreateStatus`, `TestValidateUpdateTransition`, `TestCanDelete`, `TestCreateInputValidation`.
- `TestDecodeJSONObject` ran ten cases. `TestHTTPRejectsTrailingJSONBeforeDatabase` ran 14 cases across the seven routes. `TestHTTPInputBoundaries` ran 16 POST/PUT cases. All passed.

The frontend run reported PASS for `mock Product Create validates opening stock before inserting a row`, `mock Stock IN prevents overflow without changing stock or the movement ledger`, `builds stock totals and keeps empty tenants`, `filters product stock for the selected tenant`, and `sums reserved quantities instead of reservation records`.

Both successful tagged runs reported PASS for the added PostgreSQL cases.

- `TestPostgresReadiness/connections_and_schema` acquired two live connections and verified the four tables and essential constraints. `TestPostgresReadiness/fixtures,_ledger_and_invariant` observed opening actual stock 10, RESERVED stock 3, and a new IN movement of 2 (10 → 12). It detected committed over-reservation and removed the test-owned invalid row.
- `TestPostgresModelBSeed` passed for `KB001`, `MS001`, and `CT001` in a fresh schema populated from the seed script. The controller fixture included a COMMITTED reservation for 2, an OUT movement of 2, and remaining actual stock 5.
- `TestPostgresProductInputCompatibility` passed for `metadata-only`, `matching_legacy_fields`, `different_stock`, `different_tenant`, and `invalid_protected_stock`. It independently confirmed no Product or Stock Movement from malformed requests.

The first tagged run reached PostgreSQL 18.4 and observed simultaneous backend PIDs 31784 and 30128. The fixtures, seed, and Product HTTP tests passed. The constraints check failed because PostgreSQL 18 also reports NOT NULL constraints in `pg_constraint`. The corrected check compares the essential primary key, foreign key, unique, and check constraints and verifies column nullability through `pg_attribute`. The initial runner refused teardown because it compared Windows data-directory paths with different slash styles. After that sandbox session exited, a filesystem check found neither its temporary cluster path nor its postmaster PID file. The updated runner normalizes the paths before checking ownership.

## Acceptance criteria

| Criterion | Status | Evidence |
| --- | --- | --- |
| AC-01 Targeted corrections | PASS | COR-01 through COR-05 implemented. |
| AC-02 Regression coverage | PASS | Mock regressions, Go input and HTTP tests, and PostgreSQL HTTP compatibility passed. |
| AC-03 Rejected requests preserve state | PASS | Mock collections and independently read PostgreSQL Product and movement state were checked. |
| AC-04 G01-01 architecture and API | PASS | Production transaction code was preserved. HTTP compatibility and Model B seed checks passed. |
| AC-05 Database safety | PASS | Missing URL, unsafe database name, and mismatched marker were rejected explicitly. |
| AC-06 Real PostgreSQL readiness | PASS | PostgreSQL 18.4 ran the actual DDL, seed, pool and fixture checks. |
| AC-07 Repeatable isolation | PASS | Two fresh invocations passed on the same disposable cluster with per-test schemas. The runner stopped and removed the cluster. |
| AC-08 No unexpected integration skips | PASS | Zero skips on both tagged runs. |
| AC-09 Backend, race detector and frontend verification | PASS | The final backend and frontend commands exited 0, including race-enabled unit and tagged tests. |
| AC-10 Engineering evidence | PASS | Git state, commands, test names, outcomes, initial failures, and scope limits recorded here. |

## Known limitations and next step

Readiness covers real PostgreSQL connectivity, schema and fixture operations, pool capacity, seed consistency, and the targeted HTTP regressions. Atomic Reservation transition coverage, transaction failure and rollback, and concurrency correctness belong to G02-01 and G02-02. The Go race detector checks Go memory races.

Existing Model A deployments remain blocked on an authorized audit and reconciliation of historical COMMITTED reservations. A historical opening balance can also explain differences between stored stock and the net of recorded movements. Preserve that distinction during the review of any historical data.

After independent review of G02-00, use the tagged harness for G02-01 to verify committed database state for reservation operations and the rollback cases. Capture a ledger baseline for every fixture before the operation under test.
