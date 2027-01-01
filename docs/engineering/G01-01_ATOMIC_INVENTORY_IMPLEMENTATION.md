# Nexus Inventory — G01-01: Atomic Inventory Write Paths (Implementation Evidence)

> **Status:** Implementation complete for architecture & code review. **NOT proven concurrency-safe** until real PostgreSQL integration and concurrency tests pass in Gate 02. **NOT cleared for deployment against an existing Model A database** until legacy-data verification and reconciliation are completed.

---

## 1. Baseline Git HEAD & Working Tree State

- **Branch:** `integration/frontend-backend`
- **Git HEAD:** `8a70d01ab1c1f779134b5003c1d370ef6c9701f9` (`feat: add charts to Dashboard and Reports`)
- **Pre-existing working tree state (matched [G00-01_BASELINE_AUDIT.md](file:///c:/Dev/nexus-crud/docs/G00-01_BASELINE_AUDIT.md)):**
  - `M frontend/package-lock.json` (`1 insertion(+), 14 deletions(-)`) — **preserved untouched**
  - `?? docs/G00-01_BASELINE_AUDIT.md` — **preserved untouched**
- **Discrepancies vs audited baseline:** None.
- **Database environment observed (no credentials read or exposed):**
  - `DATABASE_URL`: NOT SET
  - `TEST_DATABASE_URL`: NOT SET
  - Docker Desktop daemon: NOT running (`failed to connect to the docker API at npipe:////./pipe/dockerDesktopLinuxEngine`)
  - No disposable PostgreSQL instance available; **zero database connections or mutations performed**.

---

## 2. Implementation Summary

Implemented Model B inventory semantics and transactional product-row locking across all existing critical write paths without adding new routes, dependencies, or out-of-scope features:

- Explicit `READ COMMITTED` transactions (`pgx.TxOptions{IsoLevel: pgx.ReadCommitted}`) and bounded rollback cleanup (`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`) in `internal/database/db.go`.
- Common product-row `SELECT ... FOR UPDATE` lock anchor across `product.Update`, `reservation.Create`, `reservation.Update`, `reservation.Delete`, and `stockmovement.Create`.
- Strict **Product → Reservation** lock ordering on `reservation.Update` and `reservation.Delete`.
- Separate SQL statements for (1) lock acquisition and (2) reservation aggregation after lock acquisition.
- Model B active-hold definition: `status = 'RESERVED'` only. `COMMITTED` reservations atomically deduct `products.actual_stock`, transition to `COMMITTED`, and insert exactly one `OUT` row into `stock_movements` inside the same transaction.
- Metadata-only `UPDATE products SET sku = $1, product_name = $2, price = $3 WHERE product_id = $4` with presence-aware JSON decoding (`OptionalInt64` / `OptionalInt`) distinguishing omitted fields, explicit `null` (`400`), and explicit values (`409` if unequal to locked DB value).
- Transactional read-after-write: `POST`/`PUT` handlers retrieve their response DTOs via `getByID(ctx, tx, ...)` **before** `tx.Commit(ctx)`.
- Operation-context PostgreSQL error mapping using `errors.As` with `*pgconn.PgError` (`23505` → `409`, `23503` delete → `409`, `23503` create → `404`, unexpected → `500` plain text).
- Removed misleading unlocked `GetAvailableStock` and `GetAvailableStockForUpdate` helpers from `internal/reservation`.
- Updated fresh-install `sql/002_seed.sql` and `frontend/src/api/mockApi.js` for Model B consistency (including `IN` and `CT001` `OUT` movements so ledger matches `actual_stock = 5`).
- Minimal frontend compatibility updates to `inventoryApi.js`, `ProductForm.jsx`, `ReservationForm.jsx`, and `ReservationsPage.jsx`.

---

## 3. Changed Files and Reasons

| File | Status | Reason |
|---|---|---|
| [internal/database/db.go](file:///c:/Dev/nexus-crud/internal/database/db.go) | Modified | Added `BeginReadCommitted` (`pgx.ReadCommitted`) and `Rollback` (`context.WithoutCancel` + 5 s timeout) |
| [internal/product/product.go](file:///c:/Dev/nexus-crud/internal/product/product.go) | Modified | Added `OptionalInt64`/`OptionalInt` presence-aware DTO fields, `CheckProtectedFields`, transactional `Create` (read-after-write in tx), transactional locked metadata-only `Update` |
| [internal/reservation/reservation.go](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go) | Modified | Removed unlocked availability helpers; added `IsValidStatus`, `ValidateCreateStatus`, `ValidateUpdateTransition`, `CanDelete`; implemented transactional `Create`, `Update` (qty edit, atomic commit with `OUT` movement, release), and `Delete` (`RELEASED` only) using `Product → Reservation` lock ordering |
| [internal/stockmovement/stockmovement.go](file:///c:/Dev/nexus-crud/internal/stockmovement/stockmovement.go) | Modified | Switched to `BeginReadCommitted`/`Rollback`, validated inputs inside `Create`, added `math.MaxInt32` overflow check on `IN`, switched `OUT` filter to `status = 'RESERVED'` only, added `ErrInventoryInconsistent`, moved `getByID` inside tx before commit |
| [cmd/web/errors.go](file:///c:/Dev/nexus-crud/cmd/web/errors.go) | Added | `parsePositiveID`, `classifyPGError` (`*pgconn.PgError` SQLSTATE mapping by operation context), and domain error writers preserving plain-text contract |
| [cmd/web/main.go](file:///c:/Dev/nexus-crud/cmd/web/main.go) | Modified | Extracted `newMux(db)` for `httptest` coverage; fixed `id <= 0` validation on products/reservations; rejected missing/unrecognized reservation status (`400`) and non-`RESERVED` creation (`409`); rejected explicit `null` protected fields (`400`); removed post-commit pool `GetByID` calls |
| [sql/002_seed.sql](file:///c:/Dev/nexus-crud/sql/002_seed.sql) | Modified | Updated fresh-install fixtures to Model B: seeded `IN` movements for `KB001` (`0→10`), `MS001` (`0→20`), `CT001` (`0→7`) and `OUT` movement for `CT001` (`7→5`) matching `COMMITTED` qty `2` |
| [frontend/src/api/inventoryApi.js](file:///c:/Dev/nexus-crud/frontend/src/api/inventoryApi.js) | Modified | Omitted `tenant_id` and `actual_stock` from `updateProduct` PUT payload |
| [frontend/src/components/forms/ProductForm.jsx](file:///c:/Dev/nexus-crud/frontend/src/components/forms/ProductForm.jsx) | Modified | Disabled `tenant_id` and `actual_stock` on edit and omitted them from submitted payload |
| [frontend/src/components/forms/ReservationForm.jsx](file:///c:/Dev/nexus-crud/frontend/src/components/forms/ReservationForm.jsx) | Modified | Locked create status to `RESERVED`; disabled `product_id` on edit; locked `reserved_qty` when transitioning to `COMMITTED`/`RELEASED`; disabled editing terminal reservations |
| [frontend/src/pages/ReservationsPage.jsx](file:///c:/Dev/nexus-crud/frontend/src/pages/ReservationsPage.jsx) | Modified | Exposed `Edit` only for `RESERVED`, `Delete` only for `RELEASED`, updated notice copy without claiming Gate 02 concurrency proof |
| [frontend/src/api/mockApi.js](file:///c:/Dev/nexus-crud/frontend/src/api/mockApi.js) | Modified | Aligned mock seed data (including Model B movements) and rules with backend (protected fields, lifecycle, `RESERVED`-only availability, `RELEASED`-only delete, `sku` on `joinedReservations`) |
| [internal/product/product_test.go](file:///c:/Dev/nexus-crud/internal/product/product_test.go) | Added | Unit tests for `OptionalInt64`/`OptionalInt` JSON decoding and `CheckProtectedFields` |
| [internal/reservation/reservation_test.go](file:///c:/Dev/nexus-crud/internal/reservation/reservation_test.go) | Added | Unit tests for `IsValidStatus`, `ValidateCreateStatus`, `ValidateUpdateTransition`, `CanDelete` |
| [internal/stockmovement/stockmovement_test.go](file:///c:/Dev/nexus-crud/internal/stockmovement/stockmovement_test.go) | Added | Unit tests for `stockmovement.Create` input validation |
| [cmd/web/errors_test.go](file:///c:/Dev/nexus-crud/cmd/web/errors_test.go) | Added | Unit tests for `classifyPGError` and HTTP handler validation via `httptest` |

*Pre-existing `frontend/package-lock.json` and `docs/G00-01_BASELINE_AUDIT.md` were untouched.*

---

## 4. Before / After Critical Write-Path Matrix

| Operation | Before (G00-01 Baseline) | After (G01-01 Model B) |
|---|---|---|
| `POST /api/products` | Auto-commit insert + separate pool `GetByID`; duplicate SKU / bad FK → `500` | `READ COMMITTED` tx: `INSERT ... RETURNING product_id` + in-tx `getByID` → `tx.Commit`; `23505` → `409`, `23503` → `404` |
| `PUT /api/products/{id}` | Unlocked overwrite of `tenant_id`, `sku`, `product_name`, `price`, `actual_stock`; no reservation check; separate pool `GetByID` | `READ COMMITTED` tx: lock `products` `FOR UPDATE` → compare optional `tenant_id`/`actual_stock` (409 on change, 400 on explicit `null`/invalid) → metadata-only `UPDATE` (`sku`, `product_name`, `price`) → in-tx `getByID` → `tx.Commit` |
| `DELETE /api/products/{id}` | Single `DELETE`; FK `23503` → `500` | Single `DELETE` (PG row lock + FK `NO ACTION` prevents orphans and serializes with `FOR UPDATE`); `23503` → `409` |
| `DELETE /api/tenants/{id}` | Single `DELETE`; FK `23503` → `500` | Single `DELETE` (PG FK `NO ACTION`); `23503` → `409` |
| `POST /api/reservations` | Any status accepted; unlocked `GetAvailableStock` (`RESERVED`+`COMMITTED`) then separate `INSERT` then separate `GetByID` | `RESERVED` only (`409` for `COMMITTED`/`RELEASED`, `400` for missing/unknown); `READ COMMITTED` tx: lock `products` `FOR UPDATE` → separate `SUM` (`status = 'RESERVED'`) → validate invariant & stock → `INSERT` → in-tx `getByID` → `tx.Commit` |
| `PUT /api/reservations/{id}` (qty update) | Unlocked `GetAvailableStockForUpdate` then separate `UPDATE` overwriting `product_id`/`qty`/`status` then separate `GetByID` | `READ COMMITTED` tx: discover `product_id` (no lock) → lock `products` `FOR UPDATE` → lock `reservations` `FOR UPDATE` → verify identity, `RESERVED` status, no `product_id` change → separate `SUM` (`status = 'RESERVED' AND reservation_id <> $2`) → validate → `UPDATE reserved_qty` → in-tx `getByID` → `tx.Commit` |
| `PUT /api/reservations/{id}` (commit) | Just overwrote `status = 'COMMITTED'`, no stock deduction, no movement, no transition check | Same `Product → Reservation` lock order → require `RESERVED` and unchanged `reserved_qty` → validate `otherReserved <= actualStock` and `actualStock - otherReserved >= currentQty` → `UPDATE products` deduct → `UPDATE reservations` `COMMITTED` → `INSERT stock_movements` `'OUT'` → in-tx `getByID` → `tx.Commit` |
| `PUT /api/reservations/{id}` (release) | Overwrote `status = 'RELEASED'` from any status with any qty | Same `Product → Reservation` lock order → require `RESERVED` and unchanged `reserved_qty` → `UPDATE reservations` `RELEASED` (no stock change, no movement) → in-tx `getByID` → `tx.Commit` |
| `DELETE /api/reservations/{id}` | Deleted any row including `COMMITTED` | Same `Product → Reservation` lock order → require `status = 'RELEASED'` (`409` otherwise) → `DELETE` → `tx.Commit` |
| `POST /api/stock-movements` | `db.Begin` (default isolation), `FOR UPDATE` product, `OUT` summed `RESERVED`+`COMMITTED`, `defer tx.Rollback(ctx)`, separate post-commit `GetByID`, no direct input validation | Explicit `BeginReadCommitted`, bounded `database.Rollback`, input + `math.MaxInt32` overflow validation, `FOR UPDATE` product → separate `SUM` (`status = 'RESERVED'`), `ErrInventoryInconsistent` check, `UPDATE products` + `INSERT stock_movements` + in-tx `getByID` → `tx.Commit` |

---

## 5. Actual Transaction Boundaries

Every inventory-mutating operation uses `database.BeginReadCommitted(ctx, db)` and `defer database.Rollback(ctx, tx)`:

- `product.Create` ([product.go:205-250](file:///c:/Dev/nexus-crud/internal/product/product.go#L205-L250))
- `product.Update` ([product.go:254-319](file:///c:/Dev/nexus-crud/internal/product/product.go#L254-L319))
- `reservation.Create` ([reservation.go:228-305](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L228-L305))
- `reservation.Update` ([reservation.go:313-484](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L313-L484))
- `reservation.Delete` ([reservation.go:488-545](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L488-L545))
- `stockmovement.Create` ([stockmovement.go:163-291](file:///c:/Dev/nexus-crud/internal/stockmovement/stockmovement.go#L163-L291))

No pool-level `db.Exec` or `db.QueryRow` calls occur inside any of these transactions.

---

## 6. Actual Lock Ordering

- **Common lock anchor:** `products` row via `SELECT ... FROM products WHERE product_id = $1 FOR UPDATE`.
- **Single-entity paths** (`product.Update`, `reservation.Create`, `stockmovement.Create`): lock `products(product_id)` `FOR UPDATE`, then execute all dependent reads/writes.
- **Reservation mutation paths** (`reservation.Update`, `reservation.Delete`): strict **Product → Reservation** order:
  1. `SELECT product_id FROM reservations WHERE reservation_id = $1;` *(no lock)*
  2. `SELECT actual_stock FROM products WHERE product_id = $1 FOR UPDATE;`
  3. `SELECT product_id, ... FROM reservations WHERE reservation_id = $1 FOR UPDATE;`
  4. Verify `currentProductID == discoveredProductID` (prevents acting on stale discovery if product identity had changed).
- **Multi-product locking:** None needed because `product_id` reassignment is forbidden (`ErrProductReassignment` → `409`).
- **Delete/FK interactions:**
  - `DELETE FROM products WHERE product_id = $1` takes an exclusive row lock on `products(product_id)` and checks referencing FKs (`reservations`, `stock_movements`). Against a concurrent `SELECT ... FROM products FOR UPDATE` in `reservation.Create` or `stockmovement.Create`: whichever locks `products` first wins; if the writer commits a child row, `DELETE` fails with SQLSTATE `23503` (`409`); if `DELETE` commits first, the waiting writer sees `pgx.ErrNoRows` (`404`). No orphan rows are possible.
  - `DELETE FROM tenants WHERE tenant_id = $1` conflicts only with `INSERT INTO products` (`FOR KEY SHARE` on `tenants`) via FK `NO ACTION` (`23503` → `409`), never intersecting the `products → reservations` lock order.

---

## 7. SQL Used for Stock Validation

Always executed as a **separate SQL statement inside the transaction after acquiring `SELECT ... FROM products WHERE product_id = $1 FOR UPDATE`**:

- **`reservation.Create` and `stockmovement.Create` (`OUT`):**
  ```sql
  SELECT COALESCE(SUM(reserved_qty), 0)
  FROM reservations
  WHERE product_id = $1
    AND status = 'RESERVED';
  ```
- **`reservation.Update` (`RESERVED` qty update and `COMMITTED` consistency check):**
  ```sql
  SELECT COALESCE(SUM(reserved_qty), 0)
  FROM reservations
  WHERE product_id = $1
    AND status = 'RESERVED'
    AND reservation_id <> $2;
  ```

---

## 8. Reservation Lifecycle Enforcement

Enforced in backend Go inside the locked transaction ([reservation.go:54-116](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L54-L116)):

- `POST /api/reservations`: missing/blank or unrecognized status → `400`; `COMMITTED` or `RELEASED` → `409` (`ErrInvalidInitialStatus`).
- `PUT /api/reservations/{id}`:
  - `input.ProductID != currentProductID` → `409` (`ErrProductReassignment`).
  - `RESERVED → RESERVED` (qty change): allowed if `input.ReservedQty <= actualStock - otherReserved`; else `409`.
  - `RESERVED → COMMITTED`: requires `input.ReservedQty == currentQty` (else `409` `ErrQuantityChangeWithTerminalStatus`); deducts `actual_stock`, sets `COMMITTED`, inserts one `OUT` `stock_movements` row atomically.
  - `RESERVED → RELEASED`: requires `input.ReservedQty == currentQty` (else `409`); sets `RELEASED` without modifying `actual_stock` or inserting a movement.
  - `COMMITTED → COMMITTED`: `409` (`ErrAlreadyCommitted`), no stock deduction.
  - `COMMITTED → RESERVED` / `RELEASED`: `409` (`ErrInvalidStatusTransition`).
  - `RELEASED → *`: `409` (`ErrInvalidStatusTransition`).
- `DELETE /api/reservations/{id}`: allowed only when `status == 'RELEASED'`; `RESERVED`/`COMMITTED` → `409` (`ErrDeleteNonReleased`).

---

## 9. Commit and Rollback Behavior

- Every write function uses `defer database.Rollback(ctx, tx)`, where `database.Rollback` uses `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)` so client request cancellation does not skip rollback cleanup.
- Response DTOs (`ProductListItem`, `ReservationListItem`, `StockMovementListItem`) are fetched via `getByID(ctx, tx, id)` **inside** the transaction before `tx.Commit(ctx)`. If retrieval fails, `tx.Commit` is never reached and `defer` rolls back all changes.
- `tx.Commit(ctx)` errors are always returned (never swallowed). HTTP success responses are sent only after `tx.Commit(ctx)` returns `nil`.
- **Known limitation (not eliminated in G01-01):** A network drop or process crash during/immediately after PostgreSQL processes `COMMIT` can still produce an ambiguous client outcome. Idempotency keys are explicitly out of scope for G01-01.

---

## 10. HTTP Error Mapping

Implemented in [cmd/web/errors.go](file:///c:/Dev/nexus-crud/cmd/web/errors.go) (preserves plain-text `http.Error` contract; raw PostgreSQL errors are logged server-side and never returned to clients):

- **400 Bad Request:** malformed JSON, invalid/non-positive path IDs (`<= 0` on products/tenants/reservations), invalid/non-positive input IDs, invalid quantities/price, explicit `null` or out-of-range protected fields (`tenant_id`, `actual_stock`) on product update, missing/blank or unrecognized reservation status, invalid `movement_type`, `ErrStockOverflow`.
- **404 Not Found:** `pgx.ErrNoRows`, SQLSTATE `23503` on create (`opCreateProduct` → missing tenant, `opCreateReservation`/`opCreateStockMovement` → missing product).
- **409 Conflict:** insufficient stock, inconsistent inventory, SQLSTATE `23505` duplicate `(tenant_id, sku)`, non-`RESERVED` creation, invalid lifecycle transitions, repeated commit, `product_id` reassignment, `tenant_id` reassignment, direct `actual_stock` modification, quantity change with terminal transition, deleting non-`RELEASED` reservation, SQLSTATE `23503` deleting referenced tenant/product.
- **500 Internal Server Error:** all other unexpected errors (generic `"internal server error"`).

---

## 11. Frontend Compatibility Changes

Minimal edits only (no UI redesign):

- `inventoryApi.js`: `updateProduct` sends only `{ sku, product_name, price }`.
- `ProductForm.jsx`: disables `tenant_id` and `actual_stock` during edit and omits them from the submitted payload.
- `ReservationForm.jsx`: restricts create status to `RESERVED`; disables `product_id` on edit; locks `reserved_qty` to `initialValue.reserved_qty` whenever switching to `COMMITTED` or `RELEASED`; disables editing terminal rows.
- `ReservationsPage.jsx`: shows `Edit` only for `RESERVED` and `Delete` only for `RELEASED` (`Locked` text for `COMMITTED`).
- `mockApi.js`: updated seed movements to match `sql/002_seed.sql` (`CT001`: `IN 7`, `OUT 2` → `5`) and enforces Model B rules (protected fields, lifecycle, `RESERVED`-only availability, `RELEASED`-only delete, `sku` in `joinedReservations`).

---

## 12. Legacy-Data & Migration Findings

> [!CAUTION]
> **DEPLOYMENT BLOCKER for existing databases:** Model B **must NOT** be deployed against an existing Model A database until historical `COMMITTED` reservations and `stock_movements` have been audited and reconciled. Changing the filter from `('RESERVED', 'COMMITTED')` to `('RESERVED')` without reconciling existing data will overstate `available_stock` for any `COMMITTED` row whose stock was never deducted under Model A.

- **Fresh-install fixtures updated:** [sql/002_seed.sql](file:///c:/Dev/nexus-crud/sql/002_seed.sql) now includes `IN` movements (`KB001: 0→10`, `MS001: 0→20`, `CT001: 0→7`) and an `OUT` movement (`CT001: 7→5`) matching the seeded `COMMITTED` reservation of qty `2`.
- **Existing databases untouched:** No automatic deduction, no destructive SQL, no `003_drop.sql` execution, no DB reset.

**Read-only diagnostic queries (run against a backup/staging copy or authorized read-only session before cutover):**

```sql
-- 1. List products with historical COMMITTED reservations and total committed quantity.
SELECT p.product_id, p.sku, p.actual_stock,
       COALESCE(SUM(r.reserved_qty) FILTER (WHERE r.status = 'COMMITTED'), 0) AS committed_qty,
       COALESCE(SUM(r.reserved_qty) FILTER (WHERE r.status = 'RESERVED'), 0)  AS reserved_qty
FROM products p
LEFT JOIN reservations r ON r.product_id = p.product_id
GROUP BY p.product_id, p.sku, p.actual_stock
ORDER BY p.product_id;

-- 2. Compare net movement ledger against stored actual_stock.
SELECT p.product_id, p.sku, p.actual_stock,
       COALESCE(SUM(CASE WHEN sm.movement_type = 'IN' THEN sm.quantity ELSE -sm.quantity END), 0) AS net_movements
FROM products p
LEFT JOIN stock_movements sm ON sm.product_id = p.product_id
GROUP BY p.product_id, p.sku, p.actual_stock
ORDER BY p.product_id;

-- 3. Detect products already violating Model B invariant (reserved_stock > actual_stock).
SELECT p.product_id, p.sku, p.actual_stock,
       SUM(r.reserved_qty) AS reserved_qty
FROM products p
JOIN reservations r ON r.product_id = p.product_id AND r.status = 'RESERVED'
GROUP BY p.product_id, p.sku, p.actual_stock
HAVING SUM(r.reserved_qty) > p.actual_stock;
```

**Reconciliation preconditions & procedure (requires explicit Owner sign-off):**
1. Take a verified full backup and freeze write traffic.
2. Run Queries 1–3; classify every historical `COMMITTED` reservation as either **(a) already deducted** (e.g., via manual `PUT /api/products/{id}` or `OUT` movement) or **(b) never deducted** (pure Model A hold).
3. For category (b), explicitly deduct `actual_stock` and insert a matching `OUT` `stock_movements` row inside one transaction per product (abort if `actual_stock < committed_qty + reserved_qty`).
4. For category (a), do **not** deduct again.
5. Re-run Queries 2–3 to verify `actual_stock >= reserved_qty` for every product before enabling Model B traffic.
6. If any row cannot be confidently classified as (a) or (b), **stop — deployment remains blocked**.

---

## 13. Verification Commands & Actual Results

| Command | Exit | Result |
|---|---|---|
| `gofmt -w cmd/web/main.go cmd/web/errors.go cmd/web/errors_test.go internal/database/db.go internal/product/product.go internal/product/product_test.go internal/reservation/reservation.go internal/reservation/reservation_test.go internal/stockmovement/stockmovement.go internal/stockmovement/stockmovement_test.go` | `0` | Cleanly formatted |
| `go vet ./cmd/... ./internal/...` | `0` | No warnings or errors |
| `go test -v ./cmd/... ./internal/...` | `0` | **8 top-level unit/HTTP tests (44 subtests) PASS, 0 FAIL, 0 SKIP** (`cmd/web`: 2 tests / 23 subtests; `internal/product`: 1 test / 5 subtests; `internal/reservation`: 4 tests / 11 subtests; `internal/stockmovement`: 1 test / 5 subtests; `internal/database` & `internal/tenant`: `[no test files]`) |
| `go build -o web.exe ./cmd/web` *(binary deleted after check)* | `0` | Compiled cleanly |
| `npm.cmd test` (initial & final, in `frontend/`) | `0` | **3 passed, 0 failed, 0 skipped** (`node --test src/lib/inventoryAnalytics.test.js`) |
| `npm.cmd run lint` (initial & final, in `frontend/`) | `0` | ESLint passed with 0 errors |
| `npm.cmd run build` (initial run) | `1` | **FAILED** — typo import `'../ui/Button.jsx'` in `ReservationsPage.jsx` |
| `npm.cmd run build` (after fixing import to `'../components/ui/Button.jsx'`) | `0` | **PASS** — built `dist/` in 384 ms (620 modules; standard Vite >500 kB chunk warning only) |
| Real PostgreSQL integration & concurrency tests | — | **NOT EXECUTED** — no `TEST_DATABASE_URL` and Docker daemon not running |

*(Note: `npm.cmd` was used per Addendum A5 because PowerShell execution policy blocks `npm.ps1`.)*

---

## 14. Remaining Risks & Blockers

1. **No live PostgreSQL verification yet (Gate 02 blocker):** SQL syntax, `FOR UPDATE` locking, FK error codes (`23505`/`23503`), rollback on pre-commit read failure, and race-free concurrency have **not** been executed against a real PostgreSQL instance.
2. **Legacy database deployment blocker:** Existing Model A databases cannot safely run Model B until historical `COMMITTED` rows are classified and reconciled (Section 12).
3. **Ambiguous commit outcomes & no idempotency:** Out of scope for G01-01; client retries on network drop during `COMMIT` are not deduplicated.
4. **No authentication / request-level tenant isolation:** Out of scope for G01-01.
5. **Pre-existing non-G01 items deferred:** Health endpoint (`/healthz`), server timeouts/graceful shutdown, Dockerfile/Compose, GitHub Actions CI, `README.md`, and `sql/001_schema.sql` FK indexes / arithmetic `CHECK` constraints remain for subsequent gates.
6. **Addendum A7 DB-backed cases not dynamically verified yet:** Items 1–3 (full DB round-trip), 4 (`23505` from PG), 5 (`23503` from PG), 9 (DB double-commit), 10 (DB delete non-RELEASED), 11 (DB terminal qty change), and 12 (forced pre-commit read failure rollback) are covered by unit/validation tests only where possible; full DB execution belongs to Gate 02.

---

## 15. Git Diff Summary

```text
 M cmd/web/main.go
 M frontend/package-lock.json          (pre-existing user change, untouched)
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
?? cmd/web/errors.go
?? cmd/web/errors_test.go
?? docs/G00-01_BASELINE_AUDIT.md     (pre-existing untracked audit report)
?? docs/engineering/G01-01_ATOMIC_INVENTORY_IMPLEMENTATION.md
?? internal/product/product_test.go
?? internal/reservation/reservation_test.go
?? internal/stockmovement/stockmovement_test.go
```

`git diff --stat`: 12 modified tracked files (1241 insertions, 1229 deletions; includes untouched `frontend/package-lock.json` `15 +-`).

---

## 16. Recommended Next Gate 02 Verification Tasks

1. Start a disposable PostgreSQL container and load `sql/001_schema.sql` + `sql/002_seed.sql`.
2. Add `TEST_DATABASE_URL`-guarded integration tests verifying all 12 Addendum A7 scenarios end-to-end against real PostgreSQL (including real SQLSTATE `23505`/`23503`, metadata-only `PUT /api/products/{id}`, stale legacy payload rejection, double-commit rejection, and rollback on forced failure).
3. Add concurrency tests (`go test -race -count=10`) racing:
   - `N` concurrent `POST /api/reservations` against limited stock
   - `POST /api/reservations` vs `POST /api/stock-movements` (`OUT`)
   - Concurrent `PUT /api/reservations/{id}` commits on the same reservation (verify exactly one `OUT` movement and single deduction)
   - Concurrent `PUT /api/reservations/{id}` qty increases and `PUT /api/products/{id}` metadata updates
4. Assert Model B invariants after every test run: `actual_stock >= 0`, `reserved_stock <= actual_stock`, and `net_movements == actual_stock`.

---

## 17. Addendum V1.1 Compliance Checklist

| Addendum Item | Status | Notes |
|---|---|---|
| A1 Product Update DTO & Protected Fields | Compliant | `OptionalInt64`/`OptionalInt`; metadata-only SQL `UPDATE`; locked comparison; `409` on change; `400` on explicit `null` |
| A2 Transactional Read-after-write | Compliant | `getByID(ctx, tx, ...)` runs inside tx before `tx.Commit`; ambiguous commit limitation documented |
| A3 Explicit HTTP Error Contract | Compliant | Plain-text `400`/`404`/`409`/`500` rules implemented in `cmd/web/errors.go` & `main.go` |
| A4 PostgreSQL Error Classification | Compliant | `errors.As` with `*pgconn.PgError`; operation-scoped `23505`/`23503` mapping |
| A5 Windows Verification Environment | Compliant | Used `npm.cmd` without changing execution policy |
| A6 Legacy Data Deployment Guard | Compliant | Existing DBs untouched; read-only diagnostics + reconciliation plan + blocker notice documented |
| A7 Additional Regression Coverage | Partial (DB unavailable) | Unit + `httptest` validation tests implemented and passed; DB-backed cases require Gate 02 PostgreSQL |
| A8 Final Evidence | Compliant | Documented in this report; no commit, push, deploy, or existing DB mutation |

---

## 18. Key Source Excerpts for Review

**Transaction & bounded rollback ([internal/database/db.go:16-27](file:///c:/Dev/nexus-crud/internal/database/db.go#L16-L27)):**
```go
func BeginReadCommitted(ctx context.Context, db *pgxpool.Pool) (pgx.Tx, error) {
	return db.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
}

func Rollback(ctx context.Context, tx pgx.Tx) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), RollbackTimeout)
	defer cancel()
	_ = tx.Rollback(cleanupCtx)
}
```

**Metadata-only locked product update ([internal/product/product.go:265-296](file:///c:/Dev/nexus-crud/internal/product/product.go#L265-L296)):**
```go
	var currentTenantID int64
	var currentActualStock int
	err = tx.QueryRow(ctx, `
		SELECT tenant_id, actual_stock
		FROM products
		WHERE product_id = $1
		FOR UPDATE;
	`, productID).Scan(&currentTenantID, &currentActualStock)
	if err != nil {
		return ProductListItem{}, err
	}

	if err := CheckProtectedFields(input, currentTenantID, currentActualStock); err != nil {
		return ProductListItem{}, err
	}

	commandTag, err := tx.Exec(ctx, `
		UPDATE products
		SET sku = $1, product_name = $2, price = $3
		WHERE product_id = $4;
	`, input.SKU, input.ProductName, input.Price, productID)
```

**Product → Reservation lock ordering & atomic commit ([internal/reservation/reservation.go:326-445](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L326-L445)):**
```go
	// Step 1: Discover product_id without locking the reservation row.
	var discoveredProductID int64
	err = tx.QueryRow(ctx, `
		SELECT product_id FROM reservations WHERE reservation_id = $1;
	`, reservationID).Scan(&discoveredProductID)

	// Step 2: Lock the corresponding product row first.
	var actualStock int
	err = tx.QueryRow(ctx, `
		SELECT actual_stock FROM products WHERE product_id = $1 FOR UPDATE;
	`, discoveredProductID).Scan(&actualStock)

	// Step 3: Re-read and lock the reservation row inside the same transaction.
	var currentProductID int64
	var currentQty int
	var currentStatus string
	err = tx.QueryRow(ctx, `
		SELECT product_id, reserved_qty, status
		FROM reservations
		WHERE reservation_id = $1
		FOR UPDATE;
	`, reservationID).Scan(&currentProductID, &currentQty, &currentStatus)
	if currentProductID != discoveredProductID {
		return ReservationListItem{}, ErrProductReassignment
	}
```
