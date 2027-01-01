//go:build integration

package testdb

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func CreateTenant(t testing.TB, pool *pgxpool.Pool, name string) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(Context(t), "INSERT INTO tenants (tenant_name) VALUES ($1) RETURNING tenant_id", name).Scan(&id)
	if err != nil {
		t.Fatalf("insert test tenant: %v", err)
	}
	return id
}

func CreateProduct(t testing.TB, pool *pgxpool.Pool, tenantID int64, sku string, openingStock int) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(Context(t), `
		INSERT INTO products (tenant_id, sku, product_name, price, actual_stock)
		VALUES ($1, $2, $2, 1.00, $3) RETURNING product_id`, tenantID, sku, openingStock).Scan(&id)
	if err != nil {
		t.Fatalf("insert test product: %v", err)
	}
	return id
}

type Reservation struct {
	ID       int64
	Quantity int64
	Status   string
}

type Movement struct {
	ID       int64
	Type     string
	Quantity int64
	Before   int64
	After    int64
}

type Inventory struct {
	Actual       int64
	Reserved     int64
	Available    int64
	Reservations []Reservation
	Movements    []Movement
}

// Snapshot reads committed state directly in a consistent, read-only snapshot.
func Snapshot(t testing.TB, pool *pgxpool.Pool, productID int64) Inventory {
	t.Helper()
	ctx := Context(t)
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatalf("begin inventory snapshot: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var state Inventory
	err = tx.QueryRow(ctx, `
		SELECT actual_stock, held.quantity, actual_stock::bigint - held.quantity
		FROM products p
		CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(reserved_qty), 0) AS quantity FROM reservations
			WHERE product_id = p.product_id AND status = 'RESERVED'
		) held
		WHERE p.product_id = $1`, productID).Scan(&state.Actual, &state.Reserved, &state.Available)
	if err != nil {
		t.Fatalf("read inventory balances: %v", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT reservation_id, reserved_qty, status FROM reservations
		WHERE product_id = $1 ORDER BY reservation_id`, productID)
	if err != nil {
		t.Fatalf("query test reservations: %v", err)
	}
	state.Reservations, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Reservation])
	if err != nil {
		t.Fatalf("read test reservations: %v", err)
	}
	rows, err = tx.Query(ctx, `
		SELECT movement_id, movement_type, quantity, stock_before, stock_after FROM stock_movements
		WHERE product_id = $1 ORDER BY movement_id`, productID)
	if err != nil {
		t.Fatalf("query test movements: %v", err)
	}
	state.Movements, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Movement])
	if err != nil {
		t.Fatalf("read test movements: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("finish inventory snapshot: %v", err)
	}
	return state
}

func (state Inventory) Check() error {
	if state.Actual < 0 || state.Reserved < 0 || state.Reserved > state.Actual ||
		state.Available != state.Actual-state.Reserved {
		return fmt.Errorf("inventory invariant violated (actual=%d, reserved=%d, available=%d)",
			state.Actual, state.Reserved, state.Available)
	}
	var held int64
	for _, row := range state.Reservations {
		if row.Status == "RESERVED" {
			held += row.Quantity
		}
	}
	if held != state.Reserved {
		return fmt.Errorf("RESERVED rows sum to %d, snapshot reserved=%d", held, state.Reserved)
	}
	return nil
}

// CheckLedger starts at the captured actual balance, which may include opening
// stock without an IN movement. It verifies each new movement in ledger order.
func CheckLedger(before, after Inventory, wantNewCount int) error {
	if len(after.Movements) != len(before.Movements)+wantNewCount {
		return fmt.Errorf("movement counts before=%d after=%d, want %d new", len(before.Movements), len(after.Movements), wantNewCount)
	}
	if len(after.Movements) < len(before.Movements) ||
		!slices.Equal(before.Movements, after.Movements[:len(before.Movements)]) {
		return fmt.Errorf("prior ledger rows changed")
	}
	balance := before.Actual
	for _, row := range after.Movements[len(before.Movements):] {
		if row.Quantity <= 0 || row.Before != balance {
			return fmt.Errorf("invalid movement quantity or stock_before: %+v (expected stock_before=%d)", row, balance)
		}
		switch row.Type {
		case "IN":
			balance += row.Quantity
		case "OUT":
			balance -= row.Quantity
		default:
			return fmt.Errorf("invalid movement type: %+v", row)
		}
		if row.After != balance || balance < 0 {
			return fmt.Errorf("invalid stock_after: %+v (expected %d)", row, balance)
		}
	}
	if balance != after.Actual {
		return fmt.Errorf("closing actual stock=%d, ledger from baseline=%d", after.Actual, balance)
	}
	return nil
}
