# System architecture

Nexus Inventory runs as a React application and a Go HTTP API backed by PostgreSQL. The diagram shows local development with the frontend configured for live API access. The browser can also run against the in-memory mock adapter.

```mermaid
flowchart LR
    subgraph Host["Developer workstation"]
        Browser["Browser: React UI"]
        Vite["Vite development server"]
        Client["HTTP client"]
        Browser -->|"Relative /api requests"| Vite
        Vite -->|"Proxy to localhost:8080"| Published["Loopback API port"]
        Client -->|"API requests or GET /healthz"| Published
    end
    subgraph Compose["Docker Compose project network"]
        subgraph APIContainer["API container"]
            HTTP["Go net/http handlers"]
            Domain["Product, reservation and stock movement operations"]
            Pool["pgxpool"]
            HTTP --> Domain --> Pool
            HTTP -->|"Readiness ping"| Pool
        end
        DB[("PostgreSQL 18.7: postgres:5432")]
        Pool -->|"SQL over Compose service DNS"| DB
    end
    Published -->|"Container port 8080"| HTTP
    DB --- Volume[("Project-scoped named volume")]
```

The local frontend proxy is defined in [Vite configuration](../frontend/vite.config.js). The [Compose configuration](../compose.yaml) exposes the API on loopback and keeps PostgreSQL on the project network.

## Reservation commit sequence

The diagram follows `COMMITTED` in [the reservation update implementation](../internal/reservation/reservation.go). On failure before commit, the transaction exits through deferred cleanup. A successful response follows PostgreSQL's commit acknowledgement.

```mermaid
sequenceDiagram
    participant C as HTTP client
    participant A as Go API
    participant P as pgxpool transaction
    participant D as PostgreSQL

    C->>A: PUT /api/reservations/{id} with COMMITTED
    A->>P: Begin READ COMMITTED
    P->>D: Look up reservation's Product ID
    P->>D: SELECT Product FOR UPDATE
    P->>D: SELECT Reservation FOR UPDATE
    P-->>A: Locked Product and Reservation state
    A->>A: Revalidate Product, status and quantity
    opt Transition is valid
        P->>D: Sum other RESERVED quantities in a fresh statement
        P-->>A: Active holds for capacity check
    end
    alt Valid transition and sufficient stock
        A->>P: Deduct actual stock and set COMMITTED
        P->>D: Update Product, update Reservation, insert one OUT
        P->>D: Read response details within transaction
        alt Writes and response read succeed
            P->>D: COMMIT
            D-->>P: Commit acknowledged
            P-->>A: Committed result
            A-->>C: 200 with updated reservation
        else Write or response read fails
            P->>D: ROLLBACK via bounded cleanup
            A-->>C: Error response
        end
    else Rejected transition or insufficient stock
        P->>D: ROLLBACK via bounded cleanup
        A-->>C: Error response
    end
```

See the [locking ADR](adr/0001-postgresql-inventory-locking.md) for create, release, and cross-operation behavior and the limits of the guarantee.
