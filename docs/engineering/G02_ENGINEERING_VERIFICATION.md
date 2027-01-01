# G02-01 and G02-02 Engineering Verification

## Baseline and scope

Started on branch `integration/frontend-backend` at `8a70d01ab1c1f779134b5003c1d370ef6c9701f9`. The working tree already contained the G01-01 and accepted G02-00 changes and both prior source review ZIPs. The initial state is recorded in the source review package. Comparing the current files against the accepted G02-00 source archive found a change only in the PostgreSQL runner among the 18 existing archived source and report files.

| File | Scope |
| --- | --- |
| `cmd/web/verification_integration_test.go` | Reservation lifecycle over HTTP, real PostgreSQL error mapping, and shared committed-state assertions. |
| `cmd/web/rollback_integration_test.go` | Targeted insert and response-read rollback, plus cancellation while holding the Product lock. |
| `cmd/web/contention_integration_test.go` | Synchronized workers, reservation capacity, competing terminal transitions, and cross-operation tests. |
| `scripts/test-postgres-readiness.ps1` | Limit Go commands to first-party packages and add a targeted repeat option. |
| `docs/engineering/G02_ENGINEERING_VERIFICATION.md`, `docs/engineering/g02-evidence/` | Report and sanitized command output. |

All first-party Go sources are under `cmd/` and `internal/`, including the tagged `internal/testdb` package. The package scope excludes the third-party Go source nested under frontend dependencies. No changes to the production code, SQL schema, locking protocol, HTTP contract, or test pool were required for this verification.

## Reproduction and isolation

From the repository root on Windows PowerShell:

```powershell
go vet ./cmd/... ./internal/...
go test -race -count=1 -v ./cmd/... ./internal/...
& ./scripts/test-postgres-readiness.ps1 -PostgresBin 'C:/Program Files/PostgreSQL/18/bin' -ConcurrencyRuns 20
```

The existing runner initializes a new PostgreSQL 18.4 cluster in a temporary data directory with a loopback-only listener. The helper uses `TEST_DATABASE_URL` and verifies the dedicated database, role, ownership marker and effective search path before schema writes. Every independent scenario gets a fresh schema and generated fixture IDs. Fixtures commit before production operations run. The pool permits eight connections with a five-second connection timeout. Operations use bounded contexts, server statement and lock timeouts, and independent cleanup contexts where an operation may be canceled.

The runner executes both the full tagged suite and the targeted repeated suite with the race detector:

```powershell
go test -tags=integration -race -count=1 -v ./cmd/... ./internal/...
go test -tags=integration -race -count=20 -v -run '^(TestPostgresConcurrentReservationCapacity|TestPostgresConcurrentReservationTransitions|TestPostgresConcurrentCrossOperations)$' ./cmd/web
```

The full tagged suite runs twice, followed by the targeted repeat. The runner also attempts the readiness test with a deliberately incorrect marker and requires explicit failure before tearing down the disposable cluster.

## Checks and expected evidence

### Reservation lifecycle and errors

- `TestPostgresReservationLifecycle` checks HTTP 201 for creation, 200 for updates, 204 for deletion, and 400/404/409 rejections against valid fixtures. It checks stock, reservation IDs, quantities, status, and movement history after every successful transition or rejected write. Updating a quantity from 6 to 8 succeeds with another reservation holding 2 on stock of 10. Quantity 9 is rejected under the same conditions. The commit of 8 removes exactly 8 units and writes one OUT. Releasing the separate quantity-2 reservation frees the remaining hold without a ledger change.
- `TestPostgresConstraintErrorMapping` obtains actual SQLSTATE `23505` for duplicate SKU and `23503` for missing tenant and both referenced Product and Tenant deletion. The corresponding HTTP handlers return 409 for duplicate/reference conflicts and 404 for missing references. A deleted Product also produces the existing not-found response from reservation and stock movement creation. Independent SQL checks the surviving rows.
- `TestPostgresProductInputCompatibility` from G02-00 continues to check metadata-only and legacy compatible updates, including required protection for stock and tenant values.

### Transaction rollback

| Subtest of `TestPostgresTransactionRollback` | Mechanism and independently verified result |
| --- | --- |
| `ReservationCommitInsert` | Fixture-scoped BEFORE INSERT trigger returns `P0201` only after seeing stock 6 and the reservation COMMITTED inside the same transaction. The caller receives the exact marker error. Committed state stays at actual/held/available 10/4/6, with the reservation still RESERVED for 4 and no OUT. |
| `StockMovementInsert` | Fixture-scoped BEFORE INSERT trigger returns `P0202` only after seeing the stock update from 10 to 13. Committed state stays at 10/2/8 with no movement. |
| `PreCommitResponseRead` | Fixture-scoped AFTER INSERT trigger removes the just-inserted movement. A test sequence proves the trigger deleted the row returned by INSERT. Production readback returns `pgx.ErrNoRows`, and the preceding stock change rolls back. This exercises a missing response row inside the transaction. |
| `CancellationReleasesProductLock` | A BEFORE INSERT trigger waits on a test-owned advisory lock after the production transaction updates stock. An observer confirms the blocker with `pg_blocking_pids` and gets `55P03` on independent Product NOWAIT acquisition. After client cancellation, the operation returns `context.Canceled` within five seconds, the independent lock acquisition succeeds, and the entire committed inventory snapshot is unchanged. |

Every rollback compares the committed actual stock, RESERVED total, available stock, reservation rows and movement rows to the captured baseline. Fixture injection is confined to the isolated schema.

### Contention checks

- `TestPostgresConcurrentReservationCapacity` starts 50 workers behind a ready barrier and releases them with a common signal. The outcomes are domain results from `reservation.Create`; the lifecycle HTTP test separately exercises its insufficient-stock 409 mapping. Database assertions compare the generated reservation IDs against committed rows, require exactly 10 RESERVED units and 10 rows, and require closing actual/held/available of 10/10/0 with zero movements.
- `TestPostgresConcurrentReservationTransitions/CommitCommit` requires one success and one `ErrAlreadyCommitted`, a COMMITTED row for 4, closing actual/held/available of 6/0/6, and one OUT of 4 (10→6). `CommitRelease` requires one success and one `ErrInvalidStatusTransition`. COMMITTED leaves 6/0/6 with one OUT; RELEASED leaves 10/0/10 with zero new movements.
- `TestPostgresConcurrentCrossOperations` exercises `ReservationCreateVsStockOut`, `QuantityUpdateVsReservationCreate`, `ProductDeleteVsReservationCreate`, and `StockInOutAndMetadata`. Each race rejects invalid outcome combinations. The deletion case queries Product existence, reservation and movement counts, and orphan rows directly. The metadata case requires all three concurrent operations to succeed, confirms 12/6/6 and the two matching ledger rows, then independently checks the 409 stale protected-stock rejection and persisted metadata.

The readiness check observed distinct backend PIDs. The cancellation scenario observed real PostgreSQL lock contention on the Product row and confirmed lock release. The 50 workers shared an eight-connection pool.

## Results

| Execution | Exit | Result |
| --- | --- | --- |
| First-party `go vet` | 0 | PASS, no diagnostics. |
| First-party unit tests with `-race -count=1` | 0 | PASS, 13 top-level tests and 84 subtests, zero skips. |
| Full tagged PostgreSQL suite with `-race -count=1`, run 1 | 0 | PASS, 22 top-level tests and 112 subtests, zero skips. PostgreSQL 18.4 returned distinct backend PIDs 3772 and 8216. |
| Full tagged PostgreSQL suite with `-race -count=1`, run 2 | 0 | PASS, 22 top-level tests and 112 subtests, zero skips. PostgreSQL 18.4 returned distinct backend PIDs 17752 and 30360. |
| Targeted contention suite with `-race -count=20` | 0 | PASS, each selected top-level test appeared exactly 20 times, for 60 top-level passes and 120 subtest passes. Zero skips or unexpected errors. |
| Readiness test with deliberately mismatched ownership marker | 1 | Expected FAIL before fixture writes. The runner matched the ownership rejection and stopped its disposable cluster. |

The table below summarizes the targeted repetitions only. Every capacity run produced 10 successful reservations, 40 insufficient-stock rejections and zero unexpected errors, totaling 200/800/0 worker outcomes. Every two-operation race produced one success and one expected rejection.

| Concurrent scenario | Observed outcomes in 20 repetitions | Committed state and ledger |
| --- | --- | --- |
| 50-worker reservation capacity | 20 at 10/40/0 | Actual/held/available 10/10/0, ten RESERVED rows, no movements. |
| Commit vs Commit | Commit wins 20; repeated commit rejected 20 | 6/0/6, COMMITTED quantity 4, one OUT of 4 (10→6) in each run. |
| Commit vs Release | Commit wins 10; release wins 10 | Commit 6/0/6 and one OUT of 4 (10→6); release 10/0/10 and no movement. |
| Reservation Create vs Stock OUT | Reservation wins 12; Stock OUT wins 8 | Reservation 10/7/3 with no movement; OUT 5/0/5 with one OUT of 5 (10→5). |
| Quantity Update vs Reservation Create | Update wins 12; create wins 8 | Update 10/7/3 with one RESERVED row; create 10/8/2 with the original quantity 3 plus the new quantity 5; neither produces a movement. |
| Product Delete vs Reservation Create | Delete wins 7; create wins 13 | Seven products deleted with no children. Thirteen products retained at 10/3/7 with one reservation each and deletion returning real SQLSTATE 23503. Zero orphans. |
| Stock IN/OUT and metadata | All three succeed in all 20; IN first 11 and OUT first 9; stale update rejected 20 | Closing 12/6/6. Ledger IN 6 then OUT 4, or OUT 4 then IN 6, with validated stock-before and stock-after. Metadata, stock and the reservation remain consistent. |

Both full tagged runs also passed the contention scenarios, giving 22 executions per scenario overall. Both independently confirmed the reservation lifecycle stock sequence `10/0/10 → 10/6/4 → 10/8/2 → 10/10/0 → 2/2/0 → 2/0/2`, one OUT of 8 (10→2), and no additional movements from release, deletion or rejected actions.

Sanitized outputs are in [go-vet.log](g02-evidence/go-vet.log), [go-unit-race.log](g02-evidence/go-unit-race.log), and [postgres-live.log](g02-evidence/postgres-live.log). Two piped log-capture attempts stalled during startup and were canceled. The PostgreSQL log contains console output from the completed direct run.

## Acceptance and limitations

| Acceptance criteria | Result |
| --- | --- |
| 1–3 PostgreSQL execution, lifecycle and rollback | PASS. PostgreSQL 18.4 ran both full suites, including all four dynamic rollback scenarios. |
| 4–6 Capacity, no double deduction and cross-operation outcomes | PASS. All 20 targeted repetitions met the exact capacity distribution and accepted business outcomes. Both branches of each two-outcome race were observed. |
| 7–8 Inventory and baseline-relative ledger | PASS. Independent committed snapshots and direct referential checks matched the expected balances, rows and movements. |
| 9 Safe isolation and cleanup | PASS. Guarded fixture schemas passed cleanup, the wrong owner was rejected, and the runner shut down its owned cluster. |
| 10–11 Go race detector, errors and skips | PASS. The race-enabled unit, full tagged and repeated tests succeeded. Zero unexpected test errors or skips. |

No required dynamic scenario was deferred. The response-read case covers a missing row inside the transaction. Network failures and ambiguous commit outcomes remain outside the exercised failure modes. The race detector checks Go memory access. The repeated PostgreSQL scenarios supply the database contention evidence. Existing Model A cutover remains blocked pending an authorized reconciliation of historical COMMITTED reservations.

The evidence is ready for independent review and Engineering Owner acceptance.
