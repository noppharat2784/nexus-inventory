//go:build integration

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/noppharat2784/nexus-crud/internal/product"
	"github.com/noppharat2784/nexus-crud/internal/reservation"
	"github.com/noppharat2784/nexus-crud/internal/stockmovement"
	"github.com/noppharat2784/nexus-crud/internal/testdb"
)

func runConcurrent[T any](workers int, operation func(int) T) []T {
	start := make(chan struct{})
	results := make([]T, workers)
	var ready, done sync.WaitGroup
	ready.Add(workers)
	done.Add(workers)
	for i := range workers {
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			results[i] = operation(i)
		}()
	}
	ready.Wait()
	close(start)
	done.Wait()
	return results
}

func raceOperations(operations ...func() error) []error {
	return runConcurrent(len(operations), func(i int) error { return operations[i]() })
}

func TestPostgresConcurrentReservationCapacity(t *testing.T) {
	f := newVerificationFixture(t)
	before := f.snapshot(t)
	assertBalances(t, before, 10, 0)
	assertReservations(t, before)
	if f.pool.Config().MaxConns != 8 {
		t.Fatalf("pool MaxConns = %d, want 8", f.pool.Config().MaxConns)
	}
	ctx := testdb.Context(t)
	type result struct {
		row reservation.ReservationListItem
		err error
	}
	results := runConcurrent(50, func(_ int) result {
		row, err := f.create(ctx, 1)
		return result{row, err}
	})
	var expected []testdb.Reservation
	rejected, unexpected := 0, 0
	for i, result := range results {
		switch {
		case errors.Is(result.err, reservation.ErrInsufficientStock):
			rejected++
		case result.err == nil && result.row.ReservationID > 0 && result.row.ProductID == f.productID &&
			result.row.Status == "RESERVED" && result.row.ReservedQty == 1:
			expected = append(expected, testdb.Reservation{ID: result.row.ReservationID, Quantity: 1, Status: "RESERVED"})
		default:
			unexpected++
			t.Errorf("worker %d unexpected result: row=%+v error=%v", i, result.row, result.err)
		}
	}
	t.Logf("50 workers, pool max 8: success=%d insufficient=%d unexpected=%d", len(expected), rejected, unexpected)
	if len(expected) != 10 || rejected != 40 || unexpected != 0 {
		t.Fatal("unexpected concurrent reservation outcome")
	}
	slices.SortFunc(expected, func(a, b testdb.Reservation) int {
		return cmp.Compare(a.ID, b.ID)
	})
	after := f.snapshot(t)
	assertBalances(t, after, 10, 10)
	assertReservations(t, after, expected...)
	assertLedger(t, before, after)
	t.Log("actual/held/available=10/10/0, 10 reservation rows, zero new movements")
}

func TestPostgresConcurrentReservationTransitions(t *testing.T) {
	for _, tc := range []struct {
		name, secondStatus string
		conflict           error
	}{
		{"CommitCommit", "COMMITTED", reservation.ErrAlreadyCommitted},
		{"CommitRelease", "RELEASED", reservation.ErrInvalidStatusTransition},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVerificationFixture(t)
			id := f.reserve(t, 4)
			before := f.snapshot(t)
			ctx := testdb.Context(t)
			results := raceOperations(
				func() error { return f.update(ctx, id, 4, "COMMITTED") },
				func() error { return f.update(ctx, id, 4, tc.secondStatus) },
			)
			if (results[0] == nil) == (results[1] == nil) {
				t.Fatalf("want one success and one conflict, got %v", results)
			}
			winner := "COMMITTED"
			if results[0] != nil {
				assertError(t, results[0], tc.conflict)
				winner = tc.secondStatus
			} else {
				assertError(t, results[1], tc.conflict)
			}
			after := f.snapshot(t)
			assertReservations(t, after, testdb.Reservation{ID: id, Status: winner, Quantity: 4})
			if winner == "COMMITTED" {
				assertBalances(t, after, 6, 0)
				assertLedger(t, before, after, testdb.Movement{Type: "OUT", Quantity: 4, Before: 10, After: 6})
			} else {
				assertBalances(t, after, 10, 0)
				assertLedger(t, before, after)
			}
			t.Logf("winner=%s success=1 conflict=1 unexpected=0 actual/held/available=%d/%d/%d movements=%+v",
				winner, after.Actual, after.Reserved, after.Available, after.Movements)
		})
	}
}

func TestPostgresConcurrentCrossOperations(t *testing.T) {
	t.Run("ReservationCreateVsStockOut", func(t *testing.T) {
		f := newVerificationFixture(t)
		before := f.snapshot(t)
		ctx := testdb.Context(t)
		var created reservation.ReservationListItem
		results := raceOperations(
			func() error {
				var err error
				created, err = f.create(ctx, 7)
				return err
			},
			func() error { return f.move(ctx, "OUT", 5) },
		)
		after := f.snapshot(t)
		if results[0] == nil {
			assertError(t, results[1], stockmovement.ErrInsufficientStock)
			assertBalances(t, after, 10, 7)
			assertReservations(t, after, testdb.Reservation{ID: created.ReservationID, Status: "RESERVED", Quantity: 7})
			assertLedger(t, before, after)
			t.Log("winner=reservation actual/held/available=10/7/3 movements=0")
		} else {
			assertError(t, results[0], reservation.ErrInsufficientStock)
			assertError(t, results[1], nil)
			assertBalances(t, after, 5, 0)
			assertReservations(t, after)
			assertLedger(t, before, after, testdb.Movement{Type: "OUT", Quantity: 5, Before: 10, After: 5})
			t.Log("winner=stock-out actual/held/available=5/0/5 movements=1 OUT 5 (10→5)")
		}
	})
	t.Run("QuantityUpdateVsReservationCreate", func(t *testing.T) {
		f := newVerificationFixture(t)
		id := f.reserve(t, 3)
		before := f.snapshot(t)
		ctx := testdb.Context(t)
		var created reservation.ReservationListItem
		results := raceOperations(
			func() error { return f.update(ctx, id, 7, "RESERVED") },
			func() error {
				var err error
				created, err = f.create(ctx, 5)
				return err
			},
		)
		after := f.snapshot(t)
		if results[0] == nil {
			assertError(t, results[1], reservation.ErrInsufficientStock)
			assertBalances(t, after, 10, 7)
			assertReservations(t, after, testdb.Reservation{ID: id, Status: "RESERVED", Quantity: 7})
			t.Log("winner=quantity-update actual/held/available=10/7/3 rows=1")
		} else {
			assertError(t, results[0], reservation.ErrInsufficientStock)
			assertError(t, results[1], nil)
			assertBalances(t, after, 10, 8)
			assertReservations(t, after, testdb.Reservation{ID: id, Status: "RESERVED", Quantity: 3},
				testdb.Reservation{ID: created.ReservationID, Status: "RESERVED", Quantity: 5})
			t.Log("winner=reservation-create actual/held/available=10/8/2 rows=2")
		}
		assertLedger(t, before, after)
	})
	t.Run("ProductDeleteVsReservationCreate", func(t *testing.T) {
		f := newVerificationFixture(t)
		before := f.snapshot(t)
		ctx := testdb.Context(t)
		var created reservation.ReservationListItem
		results := raceOperations(
			func() error { return product.Delete(ctx, f.pool, f.productID) },
			func() error {
				var err error
				created, err = f.create(ctx, 3)
				return err
			},
		)
		var exists bool
		var reservations, movements, orphans int
		if err := f.pool.QueryRow(ctx, `SELECT
			EXISTS(SELECT 1 FROM products WHERE product_id = $1),
			(SELECT count(*) FROM reservations WHERE product_id = $1),
			(SELECT count(*) FROM stock_movements WHERE product_id = $1),
			(SELECT count(*) FROM reservations r WHERE NOT EXISTS
				(SELECT 1 FROM products p WHERE p.product_id = r.product_id))`,
			f.productID).Scan(&exists, &reservations, &movements, &orphans); err != nil {
			t.Fatal(err)
		}
		if movements != 0 || orphans != 0 {
			t.Fatalf("movements=%d orphan reservations=%d, want zero", movements, orphans)
		}
		if results[0] == nil {
			assertError(t, results[1], pgx.ErrNoRows)
			if exists || reservations != 0 {
				t.Fatalf("deleted product exists=%v, reservations=%d", exists, reservations)
			}
			t.Log("winner=product-delete reservation rejected as not found (404 mapping), no orphan")
		} else {
			assertSQLState(t, results[0], "23503")
			assertError(t, results[1], nil)
			if !exists || reservations != 1 {
				t.Fatalf("referenced product exists=%v, reservations=%d", exists, reservations)
			}
			after := f.snapshot(t)
			assertBalances(t, after, 10, 3)
			assertReservations(t, after, testdb.Reservation{ID: created.ReservationID, Status: "RESERVED", Quantity: 3})
			assertLedger(t, before, after)
			t.Log("winner=reservation-create product delete rejected with 23503 (409 mapping), no orphan")
		}
	})
	t.Run("StockInOutAndMetadata", func(t *testing.T) {
		f := newVerificationFixture(t)
		id := f.reserve(t, 6)
		before := f.snapshot(t)
		ctx := testdb.Context(t)
		results := raceOperations(
			func() error { return f.move(ctx, "IN", 6) },
			func() error { return f.move(ctx, "OUT", 4) },
			func() error { return updateMetadata(ctx, f) },
		)
		for _, err := range results {
			assertError(t, err, nil)
		}
		after := f.snapshot(t)
		assertBalances(t, after, 12, 6)
		assertReservations(t, after, testdb.Reservation{ID: id, Status: "RESERVED", Quantity: 6})
		if len(after.Movements) != 2 {
			t.Fatalf("expected two movements, got %+v", after.Movements)
		}
		inFirst := after.Movements[0].Type == "IN"
		if inFirst {
			assertLedger(t, before, after, testdb.Movement{Type: "IN", Quantity: 6, Before: 10, After: 16},
				testdb.Movement{Type: "OUT", Quantity: 4, Before: 16, After: 12})
		} else {
			assertLedger(t, before, after, testdb.Movement{Type: "OUT", Quantity: 4, Before: 10, After: 6},
				testdb.Movement{Type: "IN", Quantity: 6, Before: 6, After: 12})
		}
		body := fmt.Sprintf(`{"sku":"STALE","product_name":"Stale","price":4,"actual_stock":%d}`, before.Actual)
		verificationRequest(t, newMux(f.pool), http.MethodPut, fmt.Sprintf("/api/products/%d", f.productID),
			body, 409, "cannot be modified directly")
		assertUnchanged(t, after, f.snapshot(t))
		var tenantID int64
		var sku, name, price string
		if err := f.pool.QueryRow(ctx, "SELECT tenant_id, sku, product_name, price::text FROM products WHERE product_id = $1", f.productID).
			Scan(&tenantID, &sku, &name, &price); err != nil {
			t.Fatal(err)
		}
		if tenantID != f.tenantID || sku != "UPDATED" || name != "Updated metadata" || price != "2.00" {
			t.Fatalf("unexpected persisted metadata: tenant=%d sku=%q name=%q price=%q", tenantID, sku, name, price)
		}
		t.Logf("all three succeeded, stale metadata 409; actual/held/available=12/6/6 movement order=%s,%s",
			after.Movements[0].Type, after.Movements[1].Type)
	})
}

func updateMetadata(ctx context.Context, f verificationFixture) error {
	_, err := product.Update(ctx, f.pool, f.productID, product.UpdateProductInput{
		SKU: "UPDATED", ProductName: "Updated metadata", Price: 2,
	})
	return err
}
