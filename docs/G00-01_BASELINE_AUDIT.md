# Nexus Inventory — Task G00-01: Source Code & Correctness Baseline Audit

## 1. Executive Summary

This is a **read-only, evidence-based audit** of `c:\Dev\nexus-crud` on branch `integration/frontend-backend` at commit `8a70d01ab1c1f779134b5003c1d370ef6c9701f9`.

**Key findings (verified from source):**
- **Stock model:** `products.actual_stock` is the sole stored stock counter. `reserved_stock` and `available_stock` are **not stored** and **not exposed by any API endpoint**; availability is derived on demand as `actual_stock - COALESCE(SUM(reserved_qty) FILTER (WHERE status IN ('RESERVED', 'COMMITTED')), 0)`. Both `RESERVED` and `COMMITTED` consume availability without decrementing `actual_stock`.
- **Critical concurrency and correctness defects (verified in source):**
  1. **Reservation writes are non-transactional and unlocked (TOCTOU):** `POST /api/reservations` and `PUT /api/reservations/{id}` read derived available stock on one pool connection, validate in Go, and `INSERT`/`UPDATE` on a separate pool call with no transaction and no row lock. `reservation.GetAvailableStockForUpdate` is misleadingly named — it contains **no** `FOR UPDATE` clause.
  2. **Cross-path lock bypass:** Only `stockmovement.Create` wraps its read-check-write in a PostgreSQL transaction with `SELECT actual_stock ... FROM products WHERE product_id = $1 FOR UPDATE`. Because `reservation.Create`, `reservation.Update`, and `product.Update` do **not** acquire that row lock, they bypass `stockmovement.Create`'s lock completely. Concurrent `stockmovement.Create(OUT)` and `reservation.Create` can both succeed against the same pre-write availability.
  3. **Direct `actual_stock` and `tenant_id` overwrite:** `PUT /api/products/{id}` directly overwrites `actual_stock` and `tenant_id` with no transaction, no lock, no check against active reservations, and no `stock_movements` audit entry. It can drive `actual_stock` below active reservations and silently reassign a product's reservations and stock movements to another tenant.
  4. **No reservation state-transition or ownership enforcement:** `PUT /api/reservations/{id}` permits arbitrary transitions (including `RELEASED -> RESERVED`, `COMMITTED -> RESERVED`, `COMMITTED -> RELEASED`), arbitrary `reserved_qty` edits, and arbitrary `product_id` reassignment (even across tenants). `DELETE /api/reservations/{id}` deletes any row including `COMMITTED`.
- **No authentication or tenant authorization:** All routes operate globally without identity middleware or tenant scoping.
- **No backend tests, no Docker, no CI:** There are zero `*_test.go` files, no `Dockerfile`/`docker-compose.yml`, and no `.github/workflows`.
- **Live database schema is UNVERIFIED:** `DATABASE_URL` is not set in the shell environment, root `.env` does not exist, and `psql`/`pg_isready` are not installed.

---

## 2. Repository Baseline

| Item | Verified Value |
|---|---|
| Branch | `integration/frontend-backend` |
| HEAD Commit | `8a70d01ab1c1f779134b5003c1d370ef6c9701f9` (`feat: add charts to Dashboard and Reports`) |
| Working Tree Status | `M frontend/package-lock.json` (1 insertion, 14 deletions — removes `"peer": true` lines; **preserved untouched**) |
| Go Version | `go version go1.26.5 windows/amd64` |
| Go Module | `github.com/noppharat2784/nexus-crud` (`go 1.26.5`) in [go.mod](file:///c:/Dev/nexus-crud/go.mod) |
| Direct Go Dependency | `github.com/jackc/pgx/v5 v5.11.0` |
| Indirect Go Dependencies | `pgpassfile v1.0.0`, `pgservicefile v0.0.0-20240606120523-5a60cdf6a761`, `puddle/v2 v2.2.2`, `golang.org/x/sync v0.17.0`, `golang.org/x/text v0.29.0` |
| Node Version | `v24.19.0` |
| Tools Present | `docker.exe` (`C:\Program Files\Docker\Docker\resources\bin\docker.exe`); `psql` NOT FOUND; `pg_isready` NOT FOUND |
| Docker / CI Files | **None** (no `Dockerfile`, `compose*.yml`, `.github/workflows`, or `Makefile`) |
| Documentation | [docs/NEXUS_CRUD_SHARED_CONTRACT.md](file:///c:/Dev/nexus-crud/docs/NEXUS_CRUD_SHARED_CONTRACT.md) (V1 baseline, 1588 lines); [README.md](file:///c:/Dev/nexus-crud/README.md) (0 bytes); [frontend/README.md](file:///c:/Dev/nexus-crud/frontend/README.md) (default Vite template); [frontend/CONTEXT.md](file:///c:/Dev/nexus-crud/frontend/CONTEXT.md); [frontend/AGENTS.md](file:///c:/Dev/nexus-crud/frontend/AGENTS.md) |
| Config / Env Files | [.gitignore](file:///c:/Dev/nexus-crud/.gitignore); `frontend/.env` (exists, 20 bytes, **not read for secret safety**); [frontend/.env.example](file:///c:/Dev/nexus-crud/frontend/.env.example) (`VITE_DATA_SOURCE=mock`); root `.env` does not exist; `DATABASE_URL` not set in shell env |

**Recent commit history (`git log -n 10 --oneline`):**
- `8a70d01` feat: add charts to Dashboard and Reports
- `f35b3a1` feat: add stock movement tracking
- `cd27976` feat: connect inventory context to backend API
- `83e8253` feat: add tenant CRUD and reservation stock validation
- `1d4f6d2` / `ab648a5` integration merges

**Relevant repository directory tree:**
```text
c:\Dev\nexus-crud/
├── cmd/web/main.go                    # Single backend entry point & all HTTP handlers (1173 lines)
├── internal/
│   ├── database/db.go                 # pgxpool initialization (29 lines)
│   ├── tenant/tenant.go               # Tenant SQL queries (146 lines)
│   ├── product/product.go             # Product SQL queries (221 lines)
│   ├── reservation/reservation.go     # Reservation SQL queries & derived availability (302 lines)
│   └── stockmovement/stockmovement.go # Stock movement ledger & tx+FOR UPDATE logic (265 lines)
├── sql/
│   ├── 001_schema.sql                 # DDL for 4 tables (61 lines)
│   ├── 002_seed.sql                   # Seed data for Tenants/Products/Reservations (55 lines)
│   └── 003_drop.sql                   # DROP TABLE IF EXISTS script (4 lines)
├── docs/NEXUS_CRUD_SHARED_CONTRACT.md # V1 shared contract (outdated vs stock_movements)
├── frontend/                          # React 19 + Vite 8 + Tailwind 4 + Recharts SPA
│   ├── src/api/{dataSource,inventoryApi,mockApi}.js
│   ├── src/context/InventoryContext.jsx
│   ├── src/components/{charts,forms,layout,ui}/
│   ├── src/lib/{inventoryAnalytics.js,inventoryAnalytics.test.js}
│   └── src/pages/{Dashboard,NotFound,ProductDetail,Products,Reports,Reservations,StockMovements,TenantDetail,Tenants}Page.jsx
├── go.mod / go.sum
├── README.md (empty)
└── .gitignore
```
*(Note: `frontend/.agents/` contains bundled agent skill markdown files unrelated to runtime.)*

---

## 3. Verified Current Architecture

The implemented runtime is a two-tier Go monolith + React SPA over PostgreSQL (no service layer, no interfaces, no middleware, no router library):

```text
Browser
  │
  ▼
React 19 SPA (Vite dev server :5173, proxies /api -> http://localhost:8080)
  │  VITE_DATA_SOURCE selects mockApi.js (default) or inventoryApi.js
  ▼ HTTP/JSON (plain-text errors on failure)
Go net/http DefaultServeMux (:8080, hardcoded) in cmd/web/main.go
  │  Direct calls with *pgxpool.Pool — no service/use-case layer
  ├── internal/tenant        (tenants CRUD minus GET-by-id)
  ├── internal/product       (products CRUD)
  ├── internal/reservation   (reservations CRUD + unlocked availability queries)
  └── internal/stockmovement (stock_movements list/get + tx/FOR UPDATE create)
  │
  ▼ pgx/v5 pgxpool
PostgreSQL (Tenants, Products, Reservations, Stock_Movements)
```

**Divergence from [docs/NEXUS_CRUD_SHARED_CONTRACT.md](file:///c:/Dev/nexus-crud/docs/NEXUS_CRUD_SHARED_CONTRACT.md):**
- The contract describes V1 with only 3 tables (`TENANTS`, `PRODUCTS`, `RESERVATIONS`); the code implements a 4th table `Stock_Movements` plus `/api/stock-movements` and `StockMovementsPage.jsx`.
- The contract §8 mandates JSON error envelopes `{ "error": { "code", "message" } }`; the Go server returns plain-text errors via `http.Error(...)`.
- The contract §18 lists `GET /api/tenants/{id}` and §24 lists `GET /api/reports/product-stock` & `GET /api/reports/reservations`; **none of those routes are implemented**.

---

## 4. Database Schema

**Sources inspected:** [sql/001_schema.sql](file:///c:/Dev/nexus-crud/sql/001_schema.sql), [sql/002_seed.sql](file:///c:/Dev/nexus-crud/sql/002_seed.sql), [sql/003_drop.sql](file:///c:/Dev/nexus-crud/sql/003_drop.sql), and all embedded SQL strings in `internal/**/*.go`.
**Migration tooling:** None. Only raw SQL scripts exist.
**Live database schema:** **UNVERIFIED** (no authorized read-only connection inspected; `DATABASE_URL` unset, `psql` not installed).

*(Note: Unquoted identifiers in [001_schema.sql](file:///c:/Dev/nexus-crud/sql/001_schema.sql) use MixedCase — `Tenants`, `Products`, `Stock_Movements`, `Reservations` — while Go queries and [003_drop.sql](file:///c:/Dev/nexus-crud/sql/003_drop.sql) use lowercase. PostgreSQL folds unquoted identifiers to lowercase, so they match.)*

### 4.1 Tables & Constraints ([sql/001_schema.sql](file:///c:/Dev/nexus-crud/sql/001_schema.sql))

| Table | Column | Type | Null | Default / Identity | Constraints & FKs |
|---|---|---|---|---|---|
| `Tenants` (L1-6) | `tenant_id` | `BIGINT` | NOT NULL | `GENERATED ALWAYS AS IDENTITY` | `PRIMARY KEY` |
| | `tenant_name` | `VARCHAR(100)` | NOT NULL | — | No `UNIQUE`, no blank-string `CHECK` |
| `Products` (L8-25) | `product_id` | `BIGINT` | NOT NULL | `GENERATED ALWAYS AS IDENTITY` | `PRIMARY KEY` |
| | `tenant_id` | `BIGINT` | NOT NULL | — | `FOREIGN KEY REFERENCES Tenants(tenant_id)` (default `NO ACTION` on delete/update) |
| | `sku` | `VARCHAR(50)` | NOT NULL | — | `UNIQUE (tenant_id, sku)` (L20) |
| | `product_name` | `VARCHAR(150)` | NOT NULL | — | — |
| | `price` | `DECIMAL(10,2)` | NOT NULL | — | `CHECK (price >= 0)` (L22) |
| | `actual_stock` | `INT` | NOT NULL | — | `CHECK (actual_stock >= 0)` (L23) |
| `Stock_Movements` (L27-43) | `movement_id` | `BIGINT` | NOT NULL | `GENERATED ALWAYS AS IDENTITY` | `PRIMARY KEY` |
| | `product_id` | `BIGINT` | NOT NULL | — | `FOREIGN KEY REFERENCES Products(product_id)` (default `NO ACTION` on delete/update) |
| | `movement_type` | `VARCHAR(10)` | NOT NULL | — | `CHECK (movement_type IN ('IN', 'OUT'))` (L39) |
| | `quantity` | `INT` | NOT NULL | — | `CHECK (quantity > 0)` (L40) |
| | `stock_before` | `INT` | NOT NULL | — | `CHECK (stock_before >= 0)` (L41) |
| | `stock_after` | `INT` | NOT NULL | — | `CHECK (stock_after >= 0)` (L42); **no arithmetic consistency check** (`IN`: `before + qty = after`, `OUT`: `before - qty = after`) |
| | `created_at` | `TIMESTAMP` | NOT NULL | `CURRENT_TIMESTAMP` | Timezone-naive `TIMESTAMP` (not `TIMESTAMPTZ`) |
| `Reservations` (L45-61) | `reservation_id` | `BIGINT` | NOT NULL | `GENERATED ALWAYS AS IDENTITY` | `PRIMARY KEY` |
| | `product_id` | `BIGINT` | NOT NULL | — | `FOREIGN KEY REFERENCES Products(product_id)` (default `NO ACTION` on delete/update) |
| | `reserved_qty` | `INT` | NOT NULL | — | `CHECK (reserved_qty > 0)` (L55) |
| | `status` | `VARCHAR(20)` | NOT NULL | — | `CHECK (status IN ('RESERVED', 'COMMITTED', 'RELEASED'))` (L57-59) |

### 4.2 Indexes, Deletion Behavior & Gaps
- **Explicit indexes:** None defined beyond implicit PK and `UNIQUE (tenant_id, sku)` indexes. There are **no indexes** on `Products(tenant_id)`, `Reservations(product_id)`, `Reservations(product_id, status)`, or `Stock_Movements(product_id)`.
- **Deletion behavior:** All three FKs omit `ON DELETE`, so PostgreSQL defaults to `NO ACTION` (blocks deleting a tenant that has products, or a product that has reservations or stock movements). Application handlers do not map SQLSTATE `23503` (FK violation), so blocked deletes return HTTP `500`.
- **Tenant isolation:** `Reservations` and `Stock_Movements` have **no `tenant_id` column**; tenant identity is derived via `JOIN products p ON ... JOIN tenants t ON p.tenant_id = t.tenant_id`. No composite `(tenant_id, product_id)` FK or RLS policy exists.
- **No timestamps on core tables:** `Tenants`, `Products`, and `Reservations` have no `created_at`/`updated_at` columns.
- **No `reserved_stock` or `available_stock` columns, views, triggers, or DB-level cross-row checks** (`SUM(active reserved_qty) <= actual_stock` is not enforced by PostgreSQL).
- **No `idempotency_key`, `expires_at`, or `version` columns.**

### 4.3 Seed Data ([sql/002_seed.sql](file:///c:/Dev/nexus-crud/sql/002_seed.sql))
- Tenants: `Nexus Store`, `Game Store`.
- Products: `KB001` (`Keyboard`, `990.00`, `actual_stock = 10`, Nexus Store), `MS001` (`Mouse`, `490.00`, `actual_stock = 20`, Nexus Store), `CT001` (`Controller`, `1590.00`, `actual_stock = 5`, Game Store).
- Reservations: `KB001` qty `2` (`RESERVED`), `KB001` qty `1` (`RESERVED`), `CT001` qty `2` (`COMMITTED`).
- Stock Movements: **None seeded.** (Notice `CT001` has `COMMITTED` qty `2` while `actual_stock = 5`, confirming committed reservations do not decrement `actual_stock` in seed data either.)
- Seed script uses `LIMIT 1` subqueries by `tenant_name` and `sku` (safe only on an empty DB; not idempotent with `ON CONFLICT`).

---

## 5. Implemented Operation Matrix

### 5.1 Tenants

| Method & Route | Status | Handler (`cmd/web/main.go`) | Repo Function (`internal/tenant/tenant.go`) | Tx / Lock | Tenant Scope | Notable Error Handling |
|---|---|---|---|---|---|---|
| `GET /api/tenants` | Implemented | L407-429 | `tenant.List` (L27-65) | None | None (all tenants) | 500 plain text |
| `POST /api/tenants` | Implemented | L431-484 | `tenant.Create` (L67-89) | None | None | 400 blank/invalid JSON; 500 on DB error |
| `GET /api/tenants/{id}` | **NOT IMPLEMENTED** | — (405 Method Not Allowed) | — | — | — | Listed in shared contract §18, missing in code |
| `PUT /api/tenants/{id}` | Implemented | L512-575 | `tenant.Update` (L91-119) | None | None | Checks `id <= 0` (400); 404 on 0 rows; 500 on DB error |
| `DELETE /api/tenants/{id}` | Implemented | L577-604 | `tenant.Delete` (L121-146) | None | None | Checks `id <= 0` (400); 404 on 0 rows; FK violation -> **500** (not 409) |

### 5.2 Products

| Method & Route | Status | Handler (`cmd/web/main.go`) | Repo Function (`internal/product/product.go`) | Tx / Lock | Tenant Scope | Notable Behavior & Error Handling |
|---|---|---|---|---|---|---|
| `GET /api/products` | Implemented | L47-70 | `product.List` (L39-87) | None | None (all tenants) | Returns `actual_stock` only (no derived reserved/available) |
| `POST /api/products` | Implemented | L73-176 | `product.Create` (L127-157) + `GetByID` (L89-124) | None (2 separate queries) | Body `tenant_id` (>0) | Validates non-empty `sku`/`product_name`, `price >= 0`, `actual_stock >= 0`; **duplicate SKU (23505) & bad FK (23503) -> 500** |
| `GET /api/products/{id}` | Implemented | L205-247 | `product.GetByID` (L89-124) | None | None | **Does not reject `id <= 0`** (returns 404 instead of 400) |
| `PUT /api/products/{id}` | Implemented | L249-365 | `product.Update` (L162-196) + `GetByID` | None (2 separate queries) | Body `tenant_id` (>0) | **Directly overwrites `actual_stock` AND `tenant_id`**; no reservation check; no `stock_movements` row; 404 on 0 rows; 23505/23503 -> 500 |
| `DELETE /api/products/{id}` | Implemented | L368-395 | `product.Delete` (L201-221) | None | None | Relying solely on DB FK `NO ACTION`; **blocked delete (existing reservations or stock movements) -> 500** (not 409) |

**Can product updates modify `actual_stock` directly?** **Yes.** [internal/product/product.go:168-177](file:///c:/Dev/nexus-crud/internal/product/product.go#L168-L177) executes:
```sql
UPDATE products
SET tenant_id = $1, sku = $2, product_name = $3, price = $4, actual_stock = $5
WHERE product_id = $6;
```
**Can product deletion affect existing reservations or stock movements?** In PostgreSQL, the default `NO ACTION` FK constraints block deletion with SQLSTATE `23503` (so existing rows are not cascaded or orphaned), **but** the Go handler does not map `23503` and returns HTTP `500` instead of `409`. No explicit app-level check or transaction exists.

### 5.3 Reservations

| Operation | Status | Route / Handler (`cmd/web/main.go`) | Repo Function (`internal/reservation/reservation.go`) |
|---|---|---|---|
| List reservations | Implemented | `GET /api/reservations` (L623-648) | `reservation.List` (L41-94) |
| Read single reservation | Implemented | `GET /api/reservations/{id}` (L809-844) | `reservation.GetByID` (L97-136) |
| Create reservation | Implemented | `POST /api/reservations` (L651-777) | `GetAvailableStock` (L143-175) -> `Create` (L221-247) -> `GetByID` |
| Update reservation | Implemented | `PUT /api/reservations/{id}` (L847-978) | `GetAvailableStockForUpdate` (L179-217) -> `Update` (L253-281) -> `GetByID` |
| Delete reservation | Implemented | `DELETE /api/reservations/{id}` (L981-1007) | `reservation.Delete` (L284-302) |
| Dedicated commit endpoint | **NOT IMPLEMENTED** | — (only arbitrary `status: "COMMITTED"` via `POST`/`PUT`) | — |
| Dedicated release/cancel endpoint | **NOT IMPLEMENTED** | — (only arbitrary `status: "RELEASED"` via `POST`/`PUT`) | — |
| Status transition validation | **NOT IMPLEMENTED** | Only `isValidReservationStatus` set membership (L23-30) | None |
| Quantity change restriction | **NOT IMPLEMENTED** | `PUT` replaces `reserved_qty` if `> 0` and passes unlocked check | None |
| Product reassignment restriction | **NOT IMPLEMENTED** | `PUT` replaces `product_id` unconditionally (can cross tenants) | None |

**End-to-end call traces for implemented Reservation operations:**

1. **`GET /api/reservations`**
   `HTTP GET /api/reservations` -> `DefaultServeMux` ([main.go:619](file:///c:/Dev/nexus-crud/cmd/web/main.go#L619)) -> inline handler (L623-648) -> no validation -> `reservation.List(r.Context(), db)` ([reservation.go:41-94](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L41-L94), `INNER JOIN products` + `INNER JOIN tenants`, `ORDER BY r.reservation_id`) -> `200 OK` `{ "data": [...] }`.
2. **`GET /api/reservations/{id}`**
   `HTTP GET /api/reservations/{id}` -> `DefaultServeMux` ([main.go:793](file:///c:/Dev/nexus-crud/cmd/web/main.go#L793)) -> `strconv.ParseInt` (L796; allows `<= 0`) -> `reservation.GetByID` ([reservation.go:97-136](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L97-L136)) -> `404` on `pgx.ErrNoRows`, else `200 OK` `{ "data": {...} }`.
3. **`POST /api/reservations`**
   `HTTP POST /api/reservations` -> `DefaultServeMux` (L619) -> JSON decode into `CreateReservationInput` (L655) -> uppercase+trim `Status` (L666-668) -> validate `ProductID > 0`, `ReservedQty > 0`, `isValidReservationStatus(Status)` (L670-695) -> **if `Status != "RELEASED"`**: `reservation.GetAvailableStock` (L700-704, **no tx, no lock**) -> `404` if product missing, **`409 Conflict`** if `ReservedQty > availableStock` (L724-731) -> `reservation.Create` (L734-738, separate pool query, **no tx, no lock**) -> `reservation.GetByID` (L751-755) -> `201 Created` `{ "data": {...} }`. *(Note: if `Status == "RELEASED"`, product existence is not checked, so a nonexistent `product_id` hits FK error -> `500`.)*
4. **`PUT /api/reservations/{id}`**
   `HTTP PUT /api/reservations/{id}` -> `DefaultServeMux` (L793) -> `strconv.ParseInt` (L796; allows `<= 0`) -> JSON decode `UpdateReservationInput` (L850) -> normalize `Status` (L859-861) -> validate `ProductID > 0`, `ReservedQty > 0`, `isValidReservationStatus` (L863-888) -> **if `Status != "RELEASED"`**: `reservation.GetAvailableStockForUpdate` (L893-898, **no tx, no lock**, excludes `r.reservation_id <> $2`) -> `404` if target product missing, **`409 Conflict`** if `ReservedQty > availableStock` (L918-925) -> `reservation.Update` (L928-933, overwrites `product_id`, `reserved_qty`, `status` with **no prior-row check, no transition check, no lock**) -> `404` on 0 rows -> `reservation.GetByID` (L953-957) -> `200 OK` `{ "data": {...} }`.
5. **`DELETE /api/reservations/{id}`**
   `HTTP DELETE /api/reservations/{id}` -> `DefaultServeMux` (L793) -> `strconv.ParseInt` (L796) -> `reservation.Delete` ([reservation.go:284-302](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L284-L302), unconditional `DELETE FROM reservations WHERE reservation_id = $1`) -> `404` on 0 rows, else `204 No Content`.

**Key excerpt — misleadingly named unlocked query ([internal/reservation/reservation.go:177-207](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L177-L207)):**
```go
// GetAvailableStockForUpdate calculates available stock while excluding
// the Reservation currently being edited.
func GetAvailableStockForUpdate(
	ctx context.Context,
	db *pgxpool.Pool,
	productID int64,
	reservationID int64,
) (int, error) {
	var availableStock int
	err := db.QueryRow(ctx, `
		SELECT
			p.actual_stock - COALESCE(
				SUM(r.reserved_qty) FILTER (
					WHERE r.status IN ('RESERVED', 'COMMITTED')
					AND r.reservation_id <> $2
				), 0
			) AS available_stock
		FROM products p
		LEFT JOIN reservations r ON r.product_id = p.product_id
		WHERE p.product_id = $1
		GROUP BY p.product_id, p.actual_stock;
	`, productID, reservationID).Scan(&availableStock)
```

### 5.4 Stock Movements & Other Routes

| Method & Route | Status | Handler (`cmd/web/main.go`) | Repo Function (`internal/stockmovement/stockmovement.go`) | Tx / Lock |
|---|---|---|---|---|
| `GET /api/stock-movements` | Implemented | L1020-1047 | `stockmovement.List` (L31-92) | None |
| `POST /api/stock-movements` | Implemented | L1049-1156 | `stockmovement.Create` (L94-210) + `GetByID` (L212-261) | **`db.Begin` + `SELECT ... FROM products FOR UPDATE`** |
| `GET /api/stock-movements/{id}` | **NOT IMPLEMENTED** | — | `GetByID` exists but has no HTTP route | — |
| `GET /api/reports/*` | **NOT IMPLEMENTED** | — | — | — |
| `GET /health` / `/healthz` | **NOT IMPLEMENTED** | — | — | — |

---

## 6. Reservation & Stock Semantics

| Aspect | Verified Behavior from Source |
|---|---|
| Meaning of `actual_stock` | Stored `INT NOT NULL CHECK (actual_stock >= 0)` on `products`. Represents total physical/recorded stock including units held by `RESERVED` and `COMMITTED` reservations. Directly editable via `PUT /api/products/{id}` and modified by `POST /api/stock-movements` (`IN` adds, `OUT` subtracts). |
| `reserved_stock` | **Derived only** (not stored, not exposed on API responses). Computed inside SQL only within `stockmovement.Create` (`OUT` branch) and subtracted inline in `reservation.GetAvailableStock*`. |
| `available_stock` | **Derived only** (not stored, not exposed on API responses). |
| Formula | `available_stock = p.actual_stock - COALESCE(SUM(r.reserved_qty) FILTER (WHERE r.status IN ('RESERVED', 'COMMITTED')), 0)` ([reservation.go:151-167](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L151-L167), [stockmovement.go:138-147](file:///c:/Dev/nexus-crud/internal/stockmovement/stockmovement.go#L138-L147)). |
| Statuses affecting availability | `RESERVED` and `COMMITTED` both reduce `available_stock`. `RELEASED` does not. |
| Does `COMMITTED` change `actual_stock`? | **No.** Verified in both `POST`/`PUT /api/reservations` (neither touches `products`) and `sql/002_seed.sql` (`CT001` has `actual_stock = 5` and `COMMITTED = 2`). |
| Does `RELEASED` restore availability? | **Yes (implicitly)**, because `RELEASED` is excluded from the `FILTER (WHERE status IN ('RESERVED', 'COMMITTED'))` clause. Deleting a reservation row also implicitly restores availability. |
| Are `stock_movements` rows created? | Only by `POST /api/stock-movements`. **Not** created by `POST /api/products`, `PUT /api/products/{id}`, or any reservation endpoint (`RESERVED`/`COMMITTED`/`RELEASED`). |
| Are status transitions validated? | **No.** Any status can be created initially (including `COMMITTED` or `RELEASED`) and updated to any other status. |

**SQL edge-case check on `GetAvailableStock` / `GetAvailableStockForUpdate` and `stockmovement.Create`:**
- **Products without reservations:** `LEFT JOIN reservations` produces 1 row with `r.reserved_qty = NULL`; `SUM` returns `NULL`; `COALESCE(..., 0)` returns `0`; `available_stock = p.actual_stock`. In `stockmovement.Create`, the aggregate subquery without `GROUP BY` always returns 1 row with `COALESCE(..., 0) = 0`.
- **Multiple reservations for one product:** All rows for `product_id = $1` are aggregated by `SUM`; `GROUP BY p.product_id, p.actual_stock` keeps `p.actual_stock` counted once.
- **NULL aggregation results:** Safely guarded by `COALESCE(..., 0)` in all 3 queries.
- **Released reservations:** Excluded by `FILTER (WHERE status IN ('RESERVED', 'COMMITTED'))`.
- **Committed reservations:** Included in subtracted sum (treated identically to `RESERVED` for availability).
- **Cross-tenant relationships:** Because `reservations` joins `products` by `product_id` and derives `tenant_id` from `p.tenant_id`, there cannot be a mismatched `tenant_id` stored inside `reservations` — **however**, `PUT /api/reservations/{id}` can move a reservation onto another tenant's `product_id`, and `PUT /api/products/{id}` can move a product (and all its reservations and movements) to another tenant.
- **Potential duplicate aggregation (fan-out):** None currently because each availability query joins only `products` -> `reservations` (1:N, single child table). Adding a second 1:N join (e.g., `stock_movements`) in the same query would cause fan-out duplication.

**Ambiguous / conflicting semantics found:**
1. **`COMMITTED` semantics:** The code treats `COMMITTED` as an active hold that still sits inside `actual_stock`, identical to `RESERVED`. Meanwhile `StockMovements` `OUT` decreases `actual_stock` independently without linking to any reservation. This leaves unresolved how a `COMMITTED` reservation fulfills stock (deduct via `OUT` movement + release? Or deduct `actual_stock` atomically on commit? Or remove `COMMITTED` from active sum once fulfilled?).
2. **`mockApi.js` vs Go backend disagreement:** `mockApi.js` rejects `OUT` only when `actual_stock - qty < 0` (ignoring reservations) and performs **zero** stock checks on reservation create/update — opposite of the Go backend.

---

## 7. Critical Write-Path Matrix

| Operation | Entry Point | File & Function | Tables / Columns Modified | Relevant SQL | Tx Boundary | Current Locking | Stock Validation | Tenant Validation | Failure & Rollback | Potential Invariant Violation |
|---|---|---|---|---|---|---|---|---|---|---|
| Create Product | `POST /api/products` | `main.go:73`, `product.Create` (`product.go:127`) | `products` (all cols) | `INSERT INTO products (...) VALUES (...) RETURNING product_id` | Auto-commit (separate from follow-up `GetByID`) | None | `actual_stock >= 0` (Go + DB CHECK) | `tenant_id > 0` (DB FK only; bad FK -> 500) | Single statement; if follow-up `GetByID` fails, row remains committed | Duplicate SKU returns 500; no initial `stock_movements` record |
| Update Product | `PUT /api/products/{id}` | `main.go:249`, `product.Update` (`product.go:162`) | `products` (`tenant_id`, `sku`, `product_name`, `price`, `actual_stock`) | `UPDATE products SET ... WHERE product_id = $6` | Auto-commit (separate from `GetByID`) | **None** | `actual_stock >= 0` only; **no reservation check** | `tenant_id > 0` only; **allows changing `tenant_id`** | Single statement; follow-up `GetByID` outside tx | **Sets `actual_stock < SUM(active reserved_qty)`**; bypasses `stockmovement` lock & ledger; **silently moves reservations/movements across tenants** |
| Delete Product | `DELETE /api/products/{id}` | `main.go:368`, `product.Delete` (`product.go:201`) | `products` (delete row) | `DELETE FROM products WHERE product_id = $1` | Auto-commit | None (row delete lock + FK check) | None | None | DB FK `NO ACTION` rolls back statement; Go returns **500** instead of 409 | Operational error-handling defect (500 on FK conflict) |
| Update Tenant | `PUT /api/tenants/{id}` | `main.go:512`, `tenant.Update` (`tenant.go:91`) | `tenants` (`tenant_name`) | `UPDATE tenants SET tenant_name = $1 WHERE tenant_id = $2` | Auto-commit | None | N/A | None | Single statement | No inventory invariant impact |
| Delete Tenant | `DELETE /api/tenants/{id}` | `main.go:577`, `tenant.Delete` (`tenant.go:121`) | `tenants` (delete row) | `DELETE FROM tenants WHERE tenant_id = $1` | Auto-commit | None | N/A | None | DB FK `NO ACTION` rejects if products exist; Go returns **500** | Error-handling defect (500 on FK conflict) |
| Create Reservation | `POST /api/reservations` | `main.go:651`, `reservation.GetAvailableStock` (`reservation.go:143`) + `reservation.Create` (`reservation.go:221`) | `reservations` (`product_id`, `reserved_qty`, `status`) | Read 1: `SELECT actual_stock - COALESCE(SUM...)`; Write 2: `INSERT INTO reservations (...)` | **None (2 separate pool calls)** | **None** | Unlocked pre-check if `status != 'RELEASED'` | **None** | No rollback between read and write; if follow-up `GetByID` fails, row remains committed | **Overselling** under concurrency with another reservation create/update, `stockmovement OUT`, or `product.Update` |
| Update Reservation | `PUT /api/reservations/{id}` | `main.go:847`, `reservation.GetAvailableStockForUpdate` (`reservation.go:179`) + `reservation.Update` (`reservation.go:253`) | `reservations` (`product_id`, `reserved_qty`, `status`) | Read 1: `SELECT ... AND r.reservation_id <> $2`; Write 2: `UPDATE reservations SET ... WHERE reservation_id = $4` | **None (2 separate pool calls)** | **None** (misleading name) | Unlocked pre-check if `status != 'RELEASED'` | **None; allows changing `product_id` across tenants** | No rollback between read and write; follow-up `GetByID` outside tx | **Overselling**, **invalid status transitions** (e.g. `RELEASED->COMMITTED`), **cross-tenant reassignment**, **lost update** |
| Delete Reservation | `DELETE /api/reservations/{id}` | `main.go:981`, `reservation.Delete` (`reservation.go:284`) | `reservations` (delete row) | `DELETE FROM reservations WHERE reservation_id = $1` | Auto-commit | None | None | None | Single statement | Can hard-delete `COMMITTED` reservations without audit trail |
| Create Stock Movement | `POST /api/stock-movements` | `main.go:1049`, `stockmovement.Create` (`stockmovement.go:94`) | `products` (`actual_stock`), `stock_movements` (insert row) | `SELECT actual_stock FROM products WHERE product_id = $1 FOR UPDATE`; `OUT`: `SELECT COALESCE(SUM...) FROM reservations`; `UPDATE products`; `INSERT INTO stock_movements` | **Single tx** (`db.Begin`, default `READ COMMITTED`) | **`FOR UPDATE` on `products` row** | Checked inside tx for `OUT` (`qty <= actual_stock - active_reserved`) | **None** | `defer _ = tx.Rollback(ctx)`; atomic commit | **Still bypassed** by unlocked `reservation.Create`, `reservation.Update`, and `product.Update`; `defer Rollback(ctx)` may fail silently if request `ctx` is canceled |

---

## 8. Transaction & Concurrency Audit

### 8.1 Verified Defects from Source Evidence (Category A)

1. **Non-atomic read-then-write on `POST /api/reservations`** ([cmd/web/main.go:699-747](file:///c:/Dev/nexus-crud/cmd/web/main.go#L699-L747)): Under concurrent requests, two callers both read `available_stock = 5`, both pass `reserved_qty <= 5`, and both insert — producing **overselling** (`SUM(active reserved_qty) > actual_stock`).
2. **Non-atomic read-then-write on `PUT /api/reservations/{id}`** ([cmd/web/main.go:892-951](file:///c:/Dev/nexus-crud/cmd/web/main.go#L892-L951), [internal/reservation/reservation.go:179-217](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L179-L217)): Same TOCTOU overselling defect plus **lost updates** (two concurrent `PUT`s overwrite `product_id`, `reserved_qty`, and `status` without locking the reservation row or checking its prior state). Also misleading function name `GetAvailableStockForUpdate` contains no `FOR UPDATE`.
3. **Locking asymmetry / cross-path bypass** ([internal/stockmovement/stockmovement.go:110-162](file:///c:/Dev/nexus-crud/internal/stockmovement/stockmovement.go#L110-L162) vs all other writers): `stockmovement.Create` acquires `FOR UPDATE` on `products`, but `reservation.Create` and `reservation.Update` do plain `SELECT`s (MVCC snapshots under `READ COMMITTED` do **not** block on `FOR UPDATE`). Thus:
   - `T1 (stockmovement OUT)` locks `products`, reads `reserved = 0`, checks `OUT <= actual_stock`.
   - `T2 (reservation Create)` reads unblocked `actual_stock` snapshot and inserts into `reservations`.
   - `T1` updates `actual_stock` and commits.
   - Result: **overselling** / `actual_stock < SUM(active reserved_qty)` even though `T1` held `FOR UPDATE`.
4. **Unchecked `actual_stock` overwrite via `PUT /api/products/{id}`** ([internal/product/product.go:168-177](file:///c:/Dev/nexus-crud/internal/product/product.go#L168-L177)): Bypasses locking, reservation balance checks, and `stock_movements` history. Can immediately violate `actual_stock >= SUM(active reserved_qty)` even under single-threaded execution.
5. **Unrestricted status transitions & `product_id` / `tenant_id` reassignment** ([cmd/web/main.go:847-951](file:///c:/Dev/nexus-crud/cmd/web/main.go#L847-L951), [cmd/web/main.go:249-318](file:///c:/Dev/nexus-crud/cmd/web/main.go#L249-L318)): Enables invalid reservation transitions, cross-tenant reservation reassignment, and moving a product with existing history across tenants.
6. **Follow-up `GetByID` reads outside transactions:** `POST`/`PUT` for products, reservations, and `POST /api/stock-movements` commit first and then issue a separate `GetByID` query. If the row is concurrently modified/deleted or `GetByID` fails, the API returns `500` even though the write already committed (partial error state vs response).
7. **Transaction isolation:** `stockmovement.Create` uses `db.Begin(ctx)` (default PostgreSQL `READ COMMITTED`). No explicit `TxOptions` are set anywhere. Note that `READ COMMITTED` **is** sufficient when *every* contending write path locks the same parent `products` row with `FOR UPDATE` before reading `reservations` and writing.

### 8.2 Potential Risks Requiring Verification / Tests (Category B)

- **`defer _ = tx.Rollback(ctx)` on canceled context** ([stockmovement.go:104-106](file:///c:/Dev/nexus-crud/internal/stockmovement/stockmovement.go#L104-L106)): If a client disconnects and `r.Context()` is canceled, `tx.Rollback(ctx)` receives an already-canceled context and its error is discarded. pgxpool typically destroys unhealthy connections, rolling back server-side, but this relies on driver behavior rather than a bounded cleanup context.
- **Deadlock risk once multi-row locking is added:** Not currently possible between two `stockmovement.Create` calls (single `product_id` lock each), **but** if `PUT /api/reservations/{id}` keeps supporting `product_id` reassignment and locks both old and new product rows, inconsistent lock order will deadlock under concurrent reverse moves (`A -> B` vs `B -> A`).
- **32-bit `INT` overflow in `stock_movements`:** Go `int` is 64-bit on `amd64` while PostgreSQL `actual_stock`, `quantity`, `stock_before`, `stock_after` are 32-bit `INT`. An `IN` movement overflowing `2,147,483,647` is caught by PostgreSQL (rolled back, HTTP `500`), not by Go validation.
- **Go memory data races vs database concurrency anomalies:** All Go handlers share only the concurrency-safe `*pgxpool.Pool` and stack-local variables; no mutable package-level Go state exists (other than immutable `ErrInsufficientStock`). Thus there is **no obvious Go memory data race** in source (not dynamically verified with `go test -race` because no tests exist). The severe defects above are **database-level concurrency anomalies** (MVCC read-then-write races, missing row locks, lost updates).

### 8.3 Missing Information (Category C)

- Actual live PostgreSQL schema, indexes, constraints, triggers, and PostgreSQL server version.
- Whether any database-level locks or transactions exist outside this repository.
- Intended business rule for `COMMITTED` reservations and `PUT /api/products/{id}` stock edits.

---

## 9. Database Connection & HTTP Findings

- **Driver & Pool** ([internal/database/db.go](file:///c:/Dev/nexus-crud/internal/database/db.go)): Uses `pgxpool.New(ctx, databaseURL)` with default config (no explicit `MaxConns`, `MinConns`, `MaxConnLifetime`, `HealthCheckPeriod`, or `ConnectTimeout`). `Open` validates `DATABASE_URL != ""`, pings PostgreSQL with `context.Background()` (no timeout), and closes the pool on ping failure.
- **Context propagation:** Request handlers pass `r.Context()` to DB calls, which is good, **except** there are no query timeouts, no server timeouts, and startup `Open` uses unbounded `context.Background()`.
- **HTTP server** ([cmd/web/main.go:1168-1172](file:///c:/Dev/nexus-crud/cmd/web/main.go#L1168-L1172)): Uses `http.DefaultServeMux` and `http.ListenAndServe(":8080", nil)`. Hardcoded port `:8080`, no `PORT` env var, no `ReadTimeout`/`ReadHeaderTimeout`/`WriteTimeout`/`IdleTimeout`, no graceful shutdown (`os.Signal` / `server.Shutdown`).
- **Middleware:** None (no panic recovery, request logging, CORS, body size limit via `http.MaxBytesReader`, auth, or tenant context).
- **Health endpoints:** **None.**
- **Error response format:** Plain text via `http.Error(...)` throughout; does **not** match the JSON error contract in [docs/NEXUS_CRUD_SHARED_CONTRACT.md](file:///c:/Dev/nexus-crud/docs/NEXUS_CRUD_SHARED_CONTRACT.md).
- **HTTP `409 Conflict` usage:** Used in exactly 3 places:
  1. `POST /api/reservations` ([main.go:728](file:///c:/Dev/nexus-crud/cmd/web/main.go#L728)): `"reserved quantity exceeds available stock"`
  2. `PUT /api/reservations/{id}` ([main.go:922](file:///c:/Dev/nexus-crud/cmd/web/main.go#L922)): `"reserved quantity exceeds available stock"`
  3. `POST /api/stock-movements` ([main.go:1113](file:///c:/Dev/nexus-crud/cmd/web/main.go#L1113)): `"stock out exceeds available stock"`
  - **Missing `409` mappings:** PostgreSQL `23505` (duplicate `(tenant_id, sku)`) and `23503` (FK violation on delete/insert) all return `500`.
- **Path ID validation inconsistency:** `/api/tenants/{id}` checks `err != nil || tenantID <= 0` ([main.go:502](file:///c:/Dev/nexus-crud/cmd/web/main.go#L502)); `/api/products/{id}` ([main.go:193](file:///c:/Dev/nexus-crud/cmd/web/main.go#L193)) and `/api/reservations/{id}` ([main.go:797](file:///c:/Dev/nexus-crud/cmd/web/main.go#L797)) only check `err != nil`.

---

## 10. Frontend Integration Findings

- **Stack & structure:** React `19.2.8`, React Router `7.18.4`, Vite `8.3.0`, Tailwind CSS `4.3.3`, Recharts `3.10.1` ([frontend/package.json](file:///c:/Dev/nexus-crud/frontend/package.json)). Vite proxies `/api` -> `http://localhost:8080` ([vite.config.js:10-14](file:///c:/Dev/nexus-crud/frontend/vite.config.js#L10-L14)).
- **Data source toggle:** [frontend/src/api/dataSource.js](file:///c:/Dev/nexus-crud/frontend/src/api/dataSource.js) defaults to `mockApi.js` unless `VITE_DATA_SOURCE=api`. (`frontend/.env` was not read to avoid disclosing env contents; `.env.example` specifies `mock`.)
- **API client:** [frontend/src/api/inventoryApi.js](file:///c:/Dev/nexus-crud/frontend/src/api/inventoryApi.js) exposes all 13 implemented backend endpoints (tenants list/create/update/delete, products list/create/update/delete, reservations list/create/update/delete, stock-movements list/create). Reads non-OK responses as plain text (`response.text()`), matching the current Go backend's `http.Error` output.
- **State management:** [InventoryContext.jsx](file:///c:/Dev/nexus-crud/frontend/src/context/InventoryContext.jsx) loads all 4 collections via `Promise.all` and re-fetches all 4 after every mutation.
- **Stock & reservation display:** Displays `actual_stock` (labeled "Stock" or "Current stock" on `StockMovementsPage.jsx:150`). Does **not** display derived `reserved_stock` or `available_stock`. `ReservationsPage.jsx:35-40` explicitly shows an amber warning that V1 is *"not concurrency-safe or overselling-safe"*.
- **Can the frontend invoke unsafe write paths? Yes:**
  1. `ProductForm.jsx` exposes editable `tenant_id` and `actual_stock` on edit (`PUT /api/products/{id}`), bypassing stock movements and reservation checks.
  2. `ReservationForm.jsx` exposes editable `product_id`, `reserved_qty`, and unrestricted `status` dropdown (`RESERVED`/`COMMITTED`/`RELEASED`) on both create and edit.
  3. `ReservationsPage.jsx` exposes hard `Delete` on reservations of any status, including `COMMITTED`.
- **Mock vs live API drift:** `mockApi.js` checks duplicate SKUs and FK delete conflicts (`409`) that the Go backend currently returns as `500`, **while** `mockApi.js` omits reservation stock checks and ignores reservations in `createStockMovement(OUT)` — the opposite of the Go backend.

---

## 11. Existing Tests & Actual Verification Results

### 11.1 Test Inventory

| Category | Present? | Files |
|---|---|---|
| Go unit tests | **None** | Zero `*_test.go` files |
| Go HTTP tests | **None** | — |
| DB integration tests | **None** | — |
| Concurrency tests | **None** | — |
| Rollback tests | **None** | — |
| Inventory invariant tests | **None** | — |
| Frontend unit tests | **Yes (3 tests)** | [frontend/src/lib/inventoryAnalytics.test.js](file:///c:/Dev/nexus-crud/frontend/src/lib/inventoryAnalytics.test.js) (pure analytics helpers only; no API/UI tests) |

### 11.2 Commands Executed & Actual Results

| Command | Result | Details |
|---|---|---|
| `go vet ./...` | **PASS** (exit 0) | No warnings or errors |
| `go test ./...` | **NO TEST FILES** (exit 0) | All 6 Go packages reported `[no test files]`; note it also scanned `frontend/node_modules/flatted/golang/pkg/flatted` (`[no test files]`) because `frontend/` has no `go.mod` boundary |
| `npm.cmd test` (in `frontend/`) | **PASS** (exit 0) | 3 passed, 0 failed, 0 skipped, 0 cancelled (`node --test src/lib/inventoryAnalytics.test.js`, 272 ms). *(Note: plain `npm` is blocked by PowerShell execution policy on `npm.ps1`.)* |
| `npm.cmd run lint` (in `frontend/`) | **PASS** (exit 0) | ESLint reported no errors |
| Live DB tests / schema inspection | **NOT EXECUTED** | `DATABASE_URL` not set in shell env; root `.env` missing; `psql`/`pg_isready` not installed. No DB-mutating commands were run. |
| `npm.cmd run build` | **NOT EXECUTED** | Avoided writing `frontend/dist` during read-only audit |
| `go test -race ./...` | **NOT EXECUTED** | No Go tests exist to exercise |

---

## 12. Correctness Boundary

**Authoritative source of stored facts:** PostgreSQL tables `products` (`actual_stock`), `reservations` (`reserved_qty`, `status`), and `stock_movements` (append-only ledger, though currently incomplete because `product.Update` bypasses it).

**Candidate inventory invariants:**
1. **Non-negative stock:** `products.actual_stock >= 0` (already enforced by DB `CHECK`).
2. **Positive quantities:** `reservations.reserved_qty > 0`, `stock_movements.quantity > 0` (already enforced by DB `CHECK`).
3. **No overselling:** For every `product_id`, `SUM(reservations.reserved_qty) WHERE status IN ('RESERVED', 'COMMITTED') <= products.actual_stock`. *(Currently NOT guaranteed under concurrency OR single-threaded `PUT /api/products/{id}`.)*
4. **Ledger consistency (if `stock_movements` is intended as full audit trail):** Every change to `products.actual_stock` creates a `stock_movements` row with `stock_after = stock_before + qty` (`IN`) or `stock_before - qty` (`OUT`). *(Currently violated by `PUT /api/products/{id}` and unseeded initial stock.)*
5. **Valid reservation lifecycle:** Only allowed status transitions execute (e.g., `RESERVED -> COMMITTED`, `RESERVED -> RELEASED`; terminal states immutable) and ownership (`product_id`, `tenant_id`) cannot be silently reassigned. *(Currently NOT enforced.)*
6. **Tenant ownership integrity:** A product with existing reservations/movements cannot silently change `tenant_id`, and a reservation cannot move to a product of a different tenant. *(Currently NOT enforced.)*

**Write paths requiring mutual coordination (must all serialize on the same lock anchor, `products` row):**
- `POST /api/stock-movements` (already locks `products` row `FOR UPDATE`)
- `POST /api/reservations` (currently **unlocked**)
- `PUT /api/reservations/{id}` (currently **unlocked**; if `product_id` changes are retained, **both** old and new product rows must be locked in ascending `product_id` order to prevent deadlocks)
- `PUT /api/products/{id}` (currently **unlocked**; must either forbid modifying `actual_stock`/`tenant_id` or lock the `products` row and validate against active reservations + record movement)
- `DELETE /api/products/{id}` (DB FK check prevents orphan delete; explicit lock/error mapping recommended)

**Atomic operations required:**
- Check available stock + insert reservation (`POST /api/reservations`)
- Lock reservation & product(s) + validate transition & availability + update reservation (`PUT /api/reservations/{id}`)
- Lock product + validate `actual_stock >= active_reserved` (+ optional movement row) + update product (`PUT /api/products/{id}`)
- Already atomic: `POST /api/stock-movements` (just needs sibling writers to share the same `FOR UPDATE` lock protocol)

**Unresolved business semantics:** See Section 16 (Open Design Decisions).

---

## 13. Risk Register

| Severity | ID | Finding | Evidence |
|---|---|---|---|
| **Critical** | R-01 | Concurrent overselling on `POST /api/reservations` (no tx, no lock) | `main.go:699-747`, `reservation.go:143-175, 221-247` |
| **Critical** | R-02 | Concurrent overselling & lost updates on `PUT /api/reservations/{id}` (no tx, no lock; misleadingly named `GetAvailableStockForUpdate`) | `main.go:892-951`, `reservation.go:179-217, 253-281` |
| **Critical** | R-03 | Cross-path lock bypass: `stockmovement.Create` `FOR UPDATE` does not serialize against unlocked reservation writes or product updates | `stockmovement.go:110-162` vs `reservation.go` & `product.go` |
| **Critical** | R-04 | `PUT /api/products/{id}` directly overwrites `actual_stock` below active reservations with no lock and no ledger record | `product.go:162-196`, `main.go:249-318` |
| **High** | R-05 | Arbitrary reservation status transitions, quantity edits, `product_id` reassignment (cross-tenant), and hard-delete of `COMMITTED` rows | `main.go:847-1007`, `reservation.go:253-302` |
| **High** | R-06 | `PUT /api/products/{id}` can reassign `tenant_id` on products with existing reservations/movements | `product.go:168-177` |
| **High** | R-07 | Zero Go unit/integration/concurrency/rollback tests; zero CI; live schema unverified | `go test ./...` output |
| **Medium** | R-08 | DB constraint errors (`23505` duplicate SKU, `23503` FK violations) return HTTP `500` instead of `409` / `400` / `404` | `main.go` handlers (no `*pgconn.PgError` inspection) |
| **Medium** | R-09 | Plain-text HTTP errors diverge from Shared Contract §8 JSON error envelope; no auth/tenant scoping | `main.go` (`http.Error`) vs `docs/NEXUS_CRUD_SHARED_CONTRACT.md` §8 |
| **Medium** | R-10 | `http.ListenAndServe(":8080", nil)` has no timeouts, no graceful shutdown, no `PORT` config, no health endpoint | `main.go:1168-1172`, `db.go:11-29` |
| **Medium** | R-11 | `mockApi.js` contradicts live backend rules (reservation check omitted; movement OUT ignores reservations) | `mockApi.js:183-262` |
| **Low** | R-12 | Missing FK indexes on `Products(tenant_id)`, `Reservations(product_id, status)`, `Stock_Movements(product_id)` | `sql/001_schema.sql` |
| **Low** | R-13 | `Stock_Movements.created_at` uses timezone-naive `TIMESTAMP` and lacks arithmetic `CHECK` constraints | `sql/001_schema.sql:27-43` |
| **Low** | R-14 | `/api/products/{id}` and `/api/reservations/{id}` accept `id <= 0` (returns 404 instead of 400); `defer tx.Rollback(ctx)` uses request context | `main.go:193, 797`, `stockmovement.go:104-106` |
| **Low** | R-15 | `go test ./...` scans `frontend/node_modules/flatted/golang/pkg/flatted` | `go test ./...` output |

---

## 14. Candidate Locking Strategies & Trade-offs

*(Presented for Engineering Owner decision — no final strategy selected here.)*

| Strategy | How It Applies to Nexus | Pros | Cons / Caveats |
|---|---|---|---|
| **A. Product-row `SELECT ... FOR UPDATE` under `READ COMMITTED`** | Every mutating path (`stockmovement.Create`, `reservation.Create`, `reservation.Update`, `product.Update`) begins a tx and executes `SELECT actual_stock FROM products WHERE product_id = $1 FOR UPDATE` **before** aggregating `reservations` and writing. | Matches the pattern already used in `stockmovement.Create`; simple to reason about; prevents overselling across **all** paths (reservations + movements + product updates) as long as every writer obeys it; no serialization-retry loop required. | Requires discipline so no write path skips the lock; `PUT /api/reservations/{id}` must lock **both** old & new `product_id` in ascending order if reassignment stays allowed; adds brief row-lock contention per hot SKU. |
| **B. Atomic conditional SQL update (`UPDATE ... WHERE ...`)** | Works cleanly if `reserved_stock` (or `available_stock`) is stored as a column on `products` (e.g., `UPDATE products SET reserved_stock = reserved_stock + $1 WHERE product_id = $2 AND actual_stock - reserved_stock >= $1`). | Single round-trip; impossible to forget separate check query. | **Cannot** be used directly for the current derived-sum schema without either adding a `reserved_stock` counter column (schema migration + keeping counter in sync with `reservations`) or combining it with a lock/subquery (PostgreSQL does not support a race-free subquery `SUM` check without locking the parent row anyway under `READ COMMITTED`). |
| **C. `SERIALIZABLE` isolation + retry loop** | Run critical transactions with `pgx.Serializable` and retry SQLSTATE `40001`. | Protects even against novel multi-table anomalies without manual lock ordering. | Requires bounded retry logic across Go handlers, adds abort overhead under contention, and is unnecessary complexity for a single-product-row invariant. |

---

## 15. Minimal Implementation Plan

Scoped strictly to the minimum engineering portfolio release (excludes Redis, TTL, idempotency, performance benchmarking, frontend redesign, new CRUD routes not required for correctness, and unrelated refactoring).

### Gate 01 — Data Correctness
*(Depends on Engineering Owner resolving Open Design Decisions in Section 16.)*

| Task | Reason | Affected Files | Deps | Acceptance Criteria | Verification | Effort |
|---|---|---|---|---|---|---|
| **G01-01** Unify product-row locking & transactions across all inventory write paths | Fix R-01, R-02, R-03, R-04 (`POST`/`PUT` reservations, `PUT` product) | `internal/reservation/reservation.go`, `internal/product/product.go`, `internal/stockmovement/stockmovement.go`, `cmd/web/main.go` | Decisions D1–D4 | Every write affecting `actual_stock` or active reservations runs in a single tx locking `products` row `FOR UPDATE` (in ascending `product_id` order if multi-product); `GetAvailableStockForUpdate` truly uses tx + lock or is replaced; `product.Update` cannot drop `actual_stock` below active reserved qty (or disables direct edit); follow-up reads occur inside tx or return committed state directly; `tx.Rollback` uses `context.WithoutCancel(ctx)` | Integration + concurrency tests in Gate 02 | **HIGH** |
| **G01-02** Enforce reservation state transitions & ownership rules | Fix R-05, R-06 | `internal/reservation/reservation.go`, `internal/product/product.go`, `cmd/web/main.go` | Decisions D1, D2, D5 | Invalid status transitions rejected with `409`; unauthorized `product_id`/`tenant_id` reassignment rejected with `409`/`400`; `DELETE` on `COMMITTED` guarded per D5 | Integration tests for each transition matrix cell | **MEDIUM** |
| **G01-03** Map PostgreSQL constraint errors & tighten handler validation | Fix R-08, R-14 | `cmd/web/main.go`, small helper if needed | None | SQLSTATE `23505` -> `409`, `23503` -> `409` (delete) or `400`/`404` (invalid FK ref); `id <= 0` -> `400` on products & reservations; `stockmovement.Create` returns error on unknown `MovementType` | HTTP + DB tests verifying status codes | **LOW** |
| **G01-04** Minimal server hardening (health check, timeouts, graceful shutdown, `PORT` env) | Fix R-10 (required for Docker & CI readiness) | `cmd/web/main.go`, `internal/database/db.go` | None | `GET /healthz` checks DB ping; `http.Server` timeouts set; `PORT` defaults to `8080`; graceful shutdown on `SIGINT`/`SIGTERM`; startup ping uses bounded context | Manual/CI smoke test | **LOW** |
| **G01-05** Schema baseline hardening (indexes, `CHECK` constraints) | Fix R-12, R-13 (optional minimal SQL delta) | `sql/001_schema.sql` (or additive `sql/004_*.sql` per owner) | Decision D6 | Indexes on `Products(tenant_id)`, `Reservations(product_id, status)`, `Stock_Movements(product_id)`; `Stock_Movements` arithmetic `CHECK` matches `IN`/`OUT` | Apply SQL cleanly on fresh PostgreSQL | **LOW** |

### Gate 02 — Engineering Verification

| Task | Reason | Affected Files | Deps | Acceptance Criteria | Verification | Effort |
|---|---|---|---|---|---|---|
| **G02-01** Pure unit tests for validation & transition helpers | Fast CI feedback without DB | `internal/**/*_test.go`, `cmd/web/*_test.go` | G01-01..03 | `go test ./cmd/... ./internal/...` exercises status transitions, validation rules, error mapping | `go test -race ./cmd/... ./internal/...` | **LOW** |
| **G02-02** PostgreSQL integration, rollback & invariant tests | Prove atomicity, rollback, constraints, and `409` mapping | `internal/*/*_test.go` (guarded by `TEST_DATABASE_URL`) | G01-01..05 | Tests cover: reservation create/update/delete, `product.Update` vs active reservations, `stockmovement` IN/OUT, forced rollback leaving zero partial writes, `actual_stock >= active_reserved` invariant | Pass against ephemeral PostgreSQL | **HIGH** |
| **G02-03** Concurrency stress tests (race against overselling) | Prove R-01, R-02, R-03 are fixed | `internal/reservation/*_test.go` | G02-02 | Parallel goroutines firing (a) `N` reservation creates, (b) reservation create vs `stockmovement OUT`, (c) concurrent reservation updates, (d) reservation create vs `product.Update`; invariant holds after every run with zero unexpected errors | `go test -race -count=10` against PostgreSQL | **HIGH** |

### Gate 03 — Container Infrastructure

| Task | Reason | Affected Files | Deps | Acceptance Criteria | Verification | Effort |
|---|---|---|---|---|---|---|
| **G03-01** Backend `Dockerfile` & `compose.yml` (Go API + PostgreSQL) | Reproducible local/CI runtime | `Dockerfile`, `compose.yml`, `.dockerignore` | G01-04 | `docker compose up` starts PostgreSQL with schema applied, starts Go API, `/healthz` returns 200; no secrets committed | Clean `docker compose up --build` + `/healthz` check | **MEDIUM** |

### Gate 04 — Continuous Integration

| Task | Reason | Affected Files | Deps | Acceptance Criteria | Verification | Effort |
|---|---|---|---|---|---|---|
| **G04-01** GitHub Actions workflow | Automated regression & concurrency gate | `.github/workflows/ci.yml` | G02-01..03, G03-01 | Runs `go vet ./cmd/... ./internal/...`, `go test -race ./cmd/... ./internal/...` with PostgreSQL service container, schema load, `go build ./cmd/web`, `npm ci && npm test && npm run lint && npm run build` | Green CI run on PR | **MEDIUM** |

### Gate 05 — Minimum Portfolio Release

| Task | Reason | Affected Files | Deps | Acceptance Criteria | Verification | Effort |
|---|---|---|---|---|---|---|
| **G05-01** Minimal `README.md` & release checklist | Currently `README.md` is 0 bytes; document verified architecture, invariants, run/test commands | `README.md` | G01–G04 | Fresh clone instructions verified end-to-end; documents stock model, locking strategy, known V1 non-goals (no auth/Redis/idempotency), CI status | Clean walkthrough from README | **LOW** |

---

## 16. Open Design Decisions

1. **D1 — `COMMITTED` reservation semantics:** Does `COMMITTED` remain an active hold inside `actual_stock` (current code), or should committing decrement `actual_stock` (and optionally insert a `Stock_Movements` `OUT` row) atomically?
2. **D2 — Allowed reservation state transitions:** Confirm exact DAG (e.g., only `RESERVED -> COMMITTED` and `RESERVED -> RELEASED`? Can `POST /api/reservations` create only `RESERVED`? Can `RELEASED` ever reopen?).
3. **D3 — Direct `actual_stock` editing on `PUT /api/products/{id}`:** Should `PUT /api/products/{id}` be (a) forbidden from changing `actual_stock` (forcing all changes through `stock_movements`), (b) allowed only under `FOR UPDATE` when `new_actual_stock >= active_reserved`, or (c) allowed and auto-record a `stock_movements` entry?
4. **D4 — Locking strategy selection:** Confirm Option A (product-row `SELECT ... FOR UPDATE` under `READ COMMITTED`) vs Option B (stored `reserved_stock` column + atomic conditional `UPDATE`) vs Option C (`SERIALIZABLE`).
5. **D5 — Product/tenant reassignment & `COMMITTED` deletion:** Should `PUT /api/reservations/{id}` forbid changing `product_id`, should `PUT /api/products/{id}` forbid changing `tenant_id` when child rows exist, and should `DELETE /api/reservations/{id}` forbid deleting `COMMITTED` rows?
6. **D6 — Schema & error contract:** Keep plain-text errors for minimal release or align to Shared Contract §8 JSON `{ "error": { "code", "message" } }`? Keep raw SQL numbering (`sql/004_*.sql`) or edit `001_schema.sql` directly?
7. **D7 — `go test ./...` scope:** Leave `frontend/node_modules` alone and scope commands to `./cmd/... ./internal/...`, or ignore it via tooling?

---

## 17. Evidence References

- **Git & env:** `git rev-parse`, `git status --short`, `git diff --stat`, `git log -n 10 --oneline`, `go version`, `node --version`.
- **SQL files:** [sql/001_schema.sql](file:///c:/Dev/nexus-crud/sql/001_schema.sql#L1-L61), [sql/002_seed.sql](file:///c:/Dev/nexus-crud/sql/002_seed.sql#L1-L55), [sql/003_drop.sql](file:///c:/Dev/nexus-crud/sql/003_drop.sql#L1-L4).
- **Go files:** [go.mod](file:///c:/Dev/nexus-crud/go.mod#L1-L13), [internal/database/db.go](file:///c:/Dev/nexus-crud/internal/database/db.go#L1-L29), [internal/tenant/tenant.go](file:///c:/Dev/nexus-crud/internal/tenant/tenant.go#L1-L146), [internal/product/product.go](file:///c:/Dev/nexus-crud/internal/product/product.go#L1-L221), [internal/reservation/reservation.go](file:///c:/Dev/nexus-crud/internal/reservation/reservation.go#L1-L302), [internal/stockmovement/stockmovement.go](file:///c:/Dev/nexus-crud/internal/stockmovement/stockmovement.go#L1-L265), [cmd/web/main.go](file:///c:/Dev/nexus-crud/cmd/web/main.go#L1-L1173).
- **Docs & frontend:** [docs/NEXUS_CRUD_SHARED_CONTRACT.md](file:///c:/Dev/nexus-crud/docs/NEXUS_CRUD_SHARED_CONTRACT.md), [frontend/package.json](file:///c:/Dev/nexus-crud/frontend/package.json), [frontend/vite.config.js](file:///c:/Dev/nexus-crud/frontend/vite.config.js), [frontend/src/api/dataSource.js](file:///c:/Dev/nexus-crud/frontend/src/api/dataSource.js), [frontend/src/api/inventoryApi.js](file:///c:/Dev/nexus-crud/frontend/src/api/inventoryApi.js), [frontend/src/api/mockApi.js](file:///c:/Dev/nexus-crud/frontend/src/api/mockApi.js), [frontend/src/context/InventoryContext.jsx](file:///c:/Dev/nexus-crud/frontend/src/context/InventoryContext.jsx), [frontend/src/components/forms/ProductForm.jsx](file:///c:/Dev/nexus-crud/frontend/src/components/forms/ProductForm.jsx), [frontend/src/components/forms/ReservationForm.jsx](file:///c:/Dev/nexus-crud/frontend/src/components/forms/ReservationForm.jsx), [frontend/src/pages/ReservationsPage.jsx](file:///c:/Dev/nexus-crud/frontend/src/pages/ReservationsPage.jsx), [frontend/src/pages/StockMovementsPage.jsx](file:///c:/Dev/nexus-crud/frontend/src/pages/StockMovementsPage.jsx), [frontend/src/lib/inventoryAnalytics.test.js](file:///c:/Dev/nexus-crud/frontend/src/lib/inventoryAnalytics.test.js).

---

## 18. Working Tree Integrity Confirmation

Confirmed via `git status --short` and `git diff --stat` at the end of the audit:
- `M frontend/package-lock.json` (`1 insertion(+), 14 deletions(-)`) — identical to the pre-audit baseline.
- No files created, modified, deleted, or staged.
- No branches switched, no commits created, no dependencies installed, no database touched, no secrets read or exposed.

---

GATE 00 AUDIT STATUS:
- COMPLETE FOR ARCHITECTURE REVIEW *(with live PostgreSQL schema and DB-backed runtime/concurrency behavior explicitly reported as unverified; awaiting Owner decisions D1–D7 before Gate 01 implementation)*.
