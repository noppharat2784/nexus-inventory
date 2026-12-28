# Nexus Inventory

**Backend Systems Engineering · Database Transactions · Inventory Correctness**

Nexus Inventory is a Go and PostgreSQL inventory management prototype built to explore the engineering challenges of maintaining accurate inventory data, particularly when multiple operations compete for the same stock.

The project provides a practical foundation for an ongoing research initiative on concurrent stock reservation, durable state, and failure recovery.

> **Project status:** Implemented CRUD prototype / ongoing architecture research. This repository is an educational engineering project, not a production-ready inventory service.

## Repository branches

| Branch | Purpose |
| --- | --- |
| [`main`](https://github.com/noppharat2784/nexus-inventory/tree/main) | Core Go/PostgreSQL backend foundation and initial frontend setup |
| [`integration/frontend-backend`](https://github.com/noppharat2784/nexus-inventory/tree/integration/frontend-backend) | Latest integrated prototype, including stock movements, live API integration, dashboards, and frontend analytics tests |

**Start with the integration branch** to explore the full-stack implementation described below.

## What the prototype does

- Manage tenants, products, and reservation records through a Go HTTP/JSON API.
- Persist inventory data in PostgreSQL with relational constraints and parameterized SQL.
- Calculate stock availability from actual stock and active reservations.
- Record inbound and outbound stock movements, including quantities before and after each movement.
- Use PostgreSQL transactions and row-level locking for stock movement operations.
- Explore inventory totals, reservation quantities, and tenant-level information through a React dashboard.
- Switch between mock data and the live backend during frontend development.

### Technology stack

| Layer | Technology |
| --- | --- |
| Backend | Go, `net/http` |
| Database | PostgreSQL, pgx / pgxpool |
| Interface | React, Vite, Tailwind CSS |
| Analytics UI | Recharts |
| API | HTTP / JSON |
| Testing | Node.js test runner, ESLint |

## System architecture

The integrated prototype is a single Go backend organized into domain packages. React communicates with the backend through HTTP/JSON; the backend accesses PostgreSQL through a connection pool.

```mermaid
flowchart LR
    UI["React SPA"]
    Mock["Mock API"]
    API["Go HTTP API"]
    DB[("PostgreSQL")]
    UI -->|"API mode"| API
    UI -.->|"Mock mode"| Mock
    API -->|"pgxpool / SQL"| DB
```

In development, Vite proxies requests under `/api` to the Go server on port `8080`. Mock mode does not require a database or backend server.

## Database design

The integrated version models four related entities:

```mermaid
erDiagram
    TENANTS ||--o{ PRODUCTS : owns
    PRODUCTS ||--o{ RESERVATIONS : has
    PRODUCTS ||--o{ STOCK_MOVEMENTS : records

    TENANTS {
        bigint tenant_id PK
        varchar tenant_name
    }
    PRODUCTS {
        bigint product_id PK
        bigint tenant_id FK
        varchar sku
        varchar product_name
        decimal price
        int actual_stock
    }
    RESERVATIONS {
        bigint reservation_id PK
        bigint product_id FK
        int reserved_qty
        varchar status
    }
    STOCK_MOVEMENTS {
        bigint movement_id PK
        bigint product_id FK
        varchar movement_type
        int quantity
        int stock_before
        int stock_after
        timestamp created_at
    }
```

Key integrity rules include foreign keys, unique SKUs within a tenant, non-negative prices and actual stock, positive quantities, and constrained reservation and movement statuses.

The tenant relationship is a data-modelling feature; it does not imply production-grade tenant isolation or authentication.

## Engineering focus: transactional stock movements

Stock movements are more than simple CRUD updates. The integrated implementation uses an explicit PostgreSQL transaction to coordinate the change to a product's stock and the corresponding movement record.

```mermaid
flowchart TD
    A[Begin transaction] --> B["Lock product row (SELECT FOR UPDATE)"]
    B --> C[Calculate stock change]
    C --> D{"Valid movement?"}
    D -->|No| R[Rollback / reject]
    D -->|Yes| E[Update product stock]
    E --> F[Insert movement record]
    F --> G[Commit transaction]
    E -.->|Error| R
    F -.->|Error| R
```

The outbound stock path checks available stock against active reservation quantities. The stock update and movement record are committed together, reducing the risk of partial writes within this transaction.

Implementation: [`internal/stockmovement/stockmovement.go`](https://github.com/noppharat2784/nexus-inventory/blob/integration/frontend-backend/internal/stockmovement/stockmovement.go).

**Scope of the guarantee:** the stock movement transaction does not make all reservation and product-update paths concurrency-safe. Basic reservation validation and its subsequent write are separate operations in the current prototype.

## API reference

Endpoints below refer to the integrated implementation.

| Resource | Collection endpoint | Item endpoint |
| --- | --- | --- |
| Products | `GET /api/products`, `POST /api/products` | `GET`, `PUT`, `DELETE /api/products/{id}` |
| Tenants | `GET /api/tenants`, `POST /api/tenants` | `PUT`, `DELETE /api/tenants/{id}` |
| Reservations | `GET /api/reservations`, `POST /api/reservations` | `GET`, `PUT`, `DELETE /api/reservations/{id}` |
| Stock movements | `GET /api/stock-movements`, `POST /api/stock-movements` | — |

The API generally returns a JSON object with a `data` field on successful reads and writes, and HTTP `204 No Content` for successful deletes. Current error responses are plain text with HTTP status codes.

## Getting started

### Prerequisites

- Go (the module declares Go 1.26.5)
- PostgreSQL with the command-line client (`psql`)
- Node.js 24 and npm (recommended for the frontend toolchain)
- Git

### 1. Clone the integrated version

```bash
git clone --branch integration/frontend-backend https://github.com/noppharat2784/nexus-inventory.git
cd nexus-inventory
```

If you already have the repository locally, fetch the branch and switch to it instead.

### 2. Prepare a local database

Start PostgreSQL, then create a new **development database** and load the schema and sample data. Replace `postgres` with your local PostgreSQL user if necessary.

```bash
createdb -U postgres nexus_inventory
psql -U postgres -d nexus_inventory -v ON_ERROR_STOP=1 -f sql/001_schema.sql
psql -U postgres -d nexus_inventory -v ON_ERROR_STOP=1 -f sql/002_seed.sql
```

The SQL files initialize a fresh database; they are not repeatable migrations. Do not run them against a production or existing database without reviewing its contents.

### 3. Start the Go backend

Set the `DATABASE_URL` environment variable using your own development database credentials. Replace `YOUR_PASSWORD` with the actual password (URL-encode special characters if necessary). Never commit credentials to Git.

**Windows PowerShell**

```powershell
$env:DATABASE_URL = "postgresql://postgres:YOUR_PASSWORD@localhost:5432/nexus_inventory?sslmode=disable"
go run ./cmd/web
```

**macOS / Linux**

```bash
export DATABASE_URL="postgresql://postgres:YOUR_PASSWORD@localhost:5432/nexus_inventory?sslmode=disable"
go run ./cmd/web
```

The development API listens on `http://localhost:8080`.

Verify that seeded products are accessible:

```bash
curl http://localhost:8080/api/products
```

### 4. Start the frontend

Open a second terminal in the repository root.

```bash
cd frontend
npm ci
```

Create a local file named `.env.local` in the frontend directory:

```dotenv
VITE_DATA_SOURCE=api
```

Then start the development server:

```bash
npm run dev
```

Open the local URL printed by Vite (typically `http://localhost:5173`).

For frontend-only exploration without PostgreSQL, set `VITE_DATA_SOURCE=mock` instead. Mock mode is the default. Restart the Vite server after changing the environment setting.

## Testing and quality checks

From the repository root:

```bash
go test ./...
```

From `frontend/`:

```bash
npm test
npm run lint
npm run build
```

The integrated frontend includes three automated analytics test cases covering stock totals, tenant-level filtering, and reservation quantity aggregation. Backend integration, concurrency, failure-recovery, end-to-end, and load-testing coverage remain development priorities. `go test ./...` can check compilation of packages without test files; it is not a substitute for database integration testing.

## Repository structure

The following layout describes the integrated branch:

```text
nexus-inventory/
├── cmd/web/             # Go HTTP server and request handlers
├── internal/
│   ├── database/        # PostgreSQL connection and pool
│   ├── product/         # Product queries and mutations
│   ├── tenant/          # Tenant management
│   ├── reservation/     # Reservation records and availability queries
│   └── stockmovement/   # Transactional stock movement logic
├── sql/                 # Database schema and seed scripts
├── frontend/
│   ├── src/api/         # Live and mock API adapters
│   ├── src/context/     # Shared inventory state
│   ├── src/components/  # Forms, layout, UI and charts
│   ├── src/pages/       # Inventory views and reports
│   └── src/lib/         # Analytics logic and tests
└── docs/                # Shared project and API contract
```

See the [shared contract](https://github.com/noppharat2784/nexus-inventory/blob/integration/frontend-backend/docs/NEXUS_CRUD_SHARED_CONTRACT.md) for original team boundaries and V1 design decisions.

## Research direction

Inventory correctness extends beyond preventing negative stock. A system may appear to have a valid stock count while accepting more reservations than the available inventory permits.

Nexus research investigates how to compare two architectures under equivalent durable business semantics:

| Architecture | Proposed design |
| --- | --- |
| PostgreSQL baseline | Go and PostgreSQL-based atomic durable reservations |
| Redis-assisted architecture | Go and PostgreSQL as the durable source of record, with Redis-assisted runtime reservation coordination |

The intended evaluation focuses on:

- **Performance:** throughput, tail latency, and contention.
- **Correctness:** overselling, duplicate requests, idempotency, and stock invariants.
- **Recovery:** handling failures around durable commit and finalization.

These are research objectives, not completed features or measured results of this repository. Redis, production authentication, complete concurrency-safe reservations, durable idempotency, recovery orchestration, CI/CD, and cloud operationalization are not claimed as implemented here.

## Project context

Nexus Inventory is a collaborative computer science project developed as an engineering foundation for studying inventory systems, relational databases, concurrency, and reliability.

The prototype prioritizes learning, explicit system boundaries, and transparent engineering trade-offs over unsupported claims of production readiness.

**Current focus:** reproducible full-stack execution, stronger correctness tests, and a disciplined transition from CRUD functionality to concurrency-aware inventory architecture.
