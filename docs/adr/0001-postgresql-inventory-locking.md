# ADR 0001 — Serialize inventory writes on the Product row

**Status** Accepted for the current single-PostgreSQL implementation.

## Context

Availability depends on physical stock and active holds. Concurrent reservation requests can both read the same available quantity and then each spend that capacity. A Stock OUT can compete for the same units. The invariant is per Product and must hold across all participating write paths.

## Decision

Use PostgreSQL `READ COMMITTED` transactions and lock the relevant Product row with `SELECT ... FOR UPDATE` before a stock-sensitive write. An update or deletion that starts with a Reservation ID first looks up its Product ID without locking the Reservation. It then locks the Product, locks and re-reads the Reservation, and revalidates the operation. The order is always Product → Reservation where both rows are needed.

Calculate availability with a separate statement after the lock is acquired. Under `READ COMMITTED`, that statement can see the prior lock holder's committed changes. Only `RESERVED` quantities count as holds. For quantity updates and commit validation, exclude the target reservation from the sum of other holds and validate its quantity against the capacity that remains.

| Operation | Transaction effect |
| --- | --- |
| Create or resize a reservation | Validate the requested hold against capacity and persist it as `RESERVED`. |
| Commit | Deduct the held quantity from actual stock, mark the Reservation `COMMITTED`, and insert one matching OUT movement together. |
| Release | Mark the Reservation `RELEASED` and free its hold. Actual stock and movement history stay unchanged. |

Terminal reservations are immutable. Deletion is permitted only for released reservations. Stock OUT uses the same Product lock and active-hold calculation. Product metadata updates acquire the Product lock and protect stock and tenant fields. A Product can be created with opening stock. Ledger checks therefore compare stock changes with movements recorded since a captured baseline.

The service reads the response representation within the transaction on write paths that return one, then commits before returning success. Deferred rollback uses a separate five-second cleanup deadline that survives request cancellation. The [rollback tests](../../cmd/web/rollback_integration_test.go) exercised failures during movement insertion, a missing response row, and cancellation while the Product lock was held.

## Alternatives and trade-offs

| Alternative | Trade-off |
| --- | --- |
| Check availability and then write without a shared lock | Simple to implement, with a window in which two requests can spend the same capacity. |
| Persist a reserved-stock counter and use a conditional update | Constant-time capacity checks, with an additional value that every reservation lifecycle write must keep in sync. |
| Use `SERIALIZABLE` and retry serialization failures | Broader database isolation, with retry logic and potentially more aborted work under contention. |

The chosen approach uses PostgreSQL as the coordination point and keeps holds derived from Reservation rows. Writes for a hot Product queue on its row lock, and active holds must be aggregated. The strategy was chosen for the per-Product invariant. See the [baseline alternatives](../G00-01_BASELINE_AUDIT.md) and [accepted implementation](../engineering/G01-01_ATOMIC_INVENTORY_IMPLEMENTATION.md).

## Correctness boundary

The invariant relies on participating application writes taking the same Product lock and running against the same PostgreSQL database. Writes that bypass that protocol can violate it. The tests inspect committed state independently, but their results cover the exercised scenarios. The API does not provide idempotent retries or resolve an ambiguous commit after a lost acknowledgement. A database using legacy reservation semantics needs audited reconciliation before cutover. [Gate 02 verification](../engineering/G02_ENGINEERING_VERIFICATION.md).
