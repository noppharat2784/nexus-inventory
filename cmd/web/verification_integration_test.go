//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/noppharat2784/nexus-crud/internal/product"
	"github.com/noppharat2784/nexus-crud/internal/reservation"
	"github.com/noppharat2784/nexus-crud/internal/stockmovement"
	"github.com/noppharat2784/nexus-crud/internal/tenant"
	"github.com/noppharat2784/nexus-crud/internal/testdb"
)

type verificationFixture struct {
	pool                *pgxpool.Pool
	tenantID, productID int64
}

func newVerificationFixture(t *testing.T) verificationFixture {
	t.Helper()
	pool := testdb.Open(t, false)
	tenantID := testdb.CreateTenant(t, pool, "Gate 02 Tenant")
	return verificationFixture{pool, tenantID, testdb.CreateProduct(t, pool, tenantID, "G02", 10)}
}

func (f verificationFixture) create(ctx context.Context, qty int) (reservation.ReservationListItem, error) {
	return reservation.Create(ctx, f.pool, reservation.CreateReservationInput{
		ProductID: f.productID, ReservedQty: qty, Status: "RESERVED",
	})
}

func (f verificationFixture) reserve(t *testing.T, qty int) int64 {
	t.Helper()
	row, err := f.create(testdb.Context(t), qty)
	if err != nil {
		t.Fatalf("create RESERVED fixture: %v", err)
	}
	return row.ReservationID
}

func (f verificationFixture) update(ctx context.Context, id int64, qty int, status string) error {
	_, err := reservation.Update(ctx, f.pool, id, reservation.UpdateReservationInput{
		ProductID: f.productID, ReservedQty: qty, Status: status,
	})
	return err
}

func (f verificationFixture) move(ctx context.Context, kind string, qty int) error {
	_, err := stockmovement.Create(ctx, f.pool, stockmovement.CreateStockMovementInput{
		ProductID: f.productID, MovementType: kind, Quantity: qty,
	})
	return err
}

func (f verificationFixture) snapshot(t *testing.T) testdb.Inventory {
	t.Helper()
	state := testdb.Snapshot(t, f.pool, f.productID)
	if err := state.Check(); err != nil {
		t.Fatal(err)
	}
	return state
}

func assertBalances(t *testing.T, state testdb.Inventory, actual, held int64) {
	t.Helper()
	if state.Actual != actual || state.Reserved != held || state.Available != actual-held {
		t.Fatalf("balances actual/held/available = %d/%d/%d, want %d/%d/%d",
			state.Actual, state.Reserved, state.Available, actual, held, actual-held)
	}
}

func assertReservations(t *testing.T, state testdb.Inventory, expected ...testdb.Reservation) {
	t.Helper()
	if !slices.Equal(state.Reservations, expected) {
		t.Fatalf("reservations = %+v, want %+v", state.Reservations, expected)
	}
}

func assertLedger(t *testing.T, before, after testdb.Inventory, expected ...testdb.Movement) {
	t.Helper()
	if err := testdb.CheckLedger(before, after, len(expected)); err != nil {
		t.Fatal(err)
	}
	for i, want := range expected {
		got := after.Movements[len(before.Movements)+i]
		if got.ID <= 0 {
			t.Fatalf("invalid movement ID: %+v", got)
		}
		got.ID = 0
		if got != want {
			t.Fatalf("movement = %+v, want %+v", got, want)
		}
	}
}

func assertUnchanged(t *testing.T, before, after testdb.Inventory) {
	t.Helper()
	assertBalances(t, after, before.Actual, before.Reserved)
	assertReservations(t, after, before.Reservations...)
	assertLedger(t, before, after)
}

func assertError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func assertSQLState(t *testing.T, err error, code string) *pgconn.PgError {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("error = %v, want PostgreSQL SQLSTATE %s", err, code)
	}
	return pgErr
}

func verificationRequest(t *testing.T, handler http.Handler, method, path, body string, want int, message string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(testdb.Context(t))
	handler.ServeHTTP(rec, req)
	if rec.Code != want || !strings.Contains(rec.Body.String(), message) {
		t.Fatalf("%s %s = %d %q, want %d containing %q", method, path, rec.Code, rec.Body.String(), want, message)
	}
	return rec
}

func reservationBody(productID int64, qty int, status string) string {
	return fmt.Sprintf(`{"product_id":%d,"reserved_qty":%d,"status":%q}`, productID, qty, status)
}

func TestPostgresReservationLifecycle(t *testing.T) {
	f := newVerificationFixture(t)
	handler := newMux(f.pool)
	otherProduct := testdb.CreateProduct(t, f.pool, f.tenantID, "OTHER", 10)
	baseline := f.snapshot(t)
	send := func(method, path, body string, status int, message string) *httptest.ResponseRecorder {
		return verificationRequest(t, handler, method, path, body, status, message)
	}
	create := func(qty int) testdb.Reservation {
		t.Helper()
		rec := send(http.MethodPost, "/api/reservations", reservationBody(f.productID, qty, "RESERVED"), http.StatusCreated, "")
		var response struct {
			Data reservation.ReservationListItem
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		row := response.Data
		if row.ReservationID <= 0 || row.ProductID != f.productID || row.ReservedQty != qty || row.Status != "RESERVED" {
			t.Fatalf("unexpected creation response: %+v", row)
		}
		return testdb.Reservation{ID: row.ReservationID, Quantity: int64(qty), Status: "RESERVED"}
	}

	first := create(6)
	active := f.snapshot(t)
	assertBalances(t, active, 10, 6)
	assertReservations(t, active, first)
	assertLedger(t, baseline, active)
	firstPath := fmt.Sprintf("/api/reservations/%d", first.ID)

	rejections := []struct {
		name, method, path, body, message string
		status                            int
	}{
		{"insufficient create", http.MethodPost, "/api/reservations", reservationBody(f.productID, 5, "RESERVED"), "exceeds available", 409},
		{"unknown status", http.MethodPost, "/api/reservations", reservationBody(f.productID, 1, "INVALID"), "invalid reservation status", 400},
		{"initial COMMITTED", http.MethodPost, "/api/reservations", reservationBody(f.productID, 1, "COMMITTED"), "created with RESERVED", 409},
		{"initial RELEASED", http.MethodPost, "/api/reservations", reservationBody(f.productID, 1, "RELEASED"), "created with RESERVED", 409},
		{"product reassignment", http.MethodPut, firstPath, reservationBody(otherProduct, 6, "RESERVED"), "cannot be reassigned", 409},
		{"commit with changed quantity", http.MethodPut, firstPath, reservationBody(f.productID, 7, "COMMITTED"), "cannot change reserved_qty", 409},
		{"release with changed quantity", http.MethodPut, firstPath, reservationBody(f.productID, 7, "RELEASED"), "cannot change reserved_qty", 409},
		{"delete active", http.MethodDelete, firstPath, "", "only RELEASED", 409},
	}
	for _, tc := range rejections {
		t.Run(tc.name, func(t *testing.T) {
			verificationRequest(t, handler, tc.method, tc.path, tc.body, tc.status, tc.message)
			assertUnchanged(t, active, f.snapshot(t))
		})
	}
	other := testdb.Snapshot(t, f.pool, otherProduct)
	assertBalances(t, other, 10, 0)
	assertReservations(t, other)
	assertLedger(t, testdb.Inventory{Actual: 10}, other)

	second := create(2)
	secondPath := fmt.Sprintf("/api/reservations/%d", second.ID)
	twoActive := f.snapshot(t)
	assertBalances(t, twoActive, 10, 8)
	assertReservations(t, twoActive, first, second)
	assertLedger(t, active, twoActive)
	send(http.MethodPut, firstPath, reservationBody(f.productID, 9, "RESERVED"), 409, "exceeds available")
	assertUnchanged(t, twoActive, f.snapshot(t))
	send(http.MethodPut, firstPath, reservationBody(f.productID, 8, "RESERVED"), 200, "")
	first.Quantity = 8
	resized := f.snapshot(t)
	assertBalances(t, resized, 10, 10)
	assertReservations(t, resized, first, second)
	assertLedger(t, twoActive, resized)

	send(http.MethodPut, firstPath, reservationBody(f.productID, 8, "COMMITTED"), 200, "")
	first.Status = "COMMITTED"
	committed := f.snapshot(t)
	assertBalances(t, committed, 2, 2)
	assertReservations(t, committed, first, second)
	assertLedger(t, resized, committed, testdb.Movement{Type: "OUT", Quantity: 8, Before: 10, After: 2})
	for _, status := range []string{"COMMITTED", "RESERVED", "RELEASED"} {
		message := "invalid reservation status transition"
		if status == "COMMITTED" {
			message = "already committed"
		}
		send(http.MethodPut, firstPath, reservationBody(f.productID, 8, status), 409, message)
		assertUnchanged(t, committed, f.snapshot(t))
	}
	send(http.MethodDelete, firstPath, "", 409, "only RELEASED")
	assertUnchanged(t, committed, f.snapshot(t))

	send(http.MethodPut, secondPath, reservationBody(f.productID, 2, "RELEASED"), 200, "")
	second.Status = "RELEASED"
	released := f.snapshot(t)
	assertBalances(t, released, 2, 0)
	assertReservations(t, released, first, second)
	assertLedger(t, committed, released)
	send(http.MethodPut, secondPath, reservationBody(f.productID, 2, "RESERVED"), 409, "invalid reservation status transition")
	assertUnchanged(t, released, f.snapshot(t))
	send(http.MethodDelete, secondPath, "", 204, "")
	deleted := f.snapshot(t)
	assertBalances(t, deleted, 2, 0)
	assertReservations(t, deleted, first)
	assertLedger(t, released, deleted)
	send(http.MethodDelete, secondPath, "", 404, "resource not found")
	send(http.MethodPut, secondPath, reservationBody(f.productID, 2, "RESERVED"), 404, "resource not found")
	assertUnchanged(t, deleted, f.snapshot(t))
	t.Log("actual/held/available 10/0/10 → 10/6/4 → 10/8/2 → 10/10/0 → 2/2/0 → 2/0/2; one OUT 8 (10→2)")
}

func TestPostgresConstraintErrorMapping(t *testing.T) {
	f := newVerificationFixture(t)
	handler := newMux(f.pool)
	ctx := testdb.Context(t)
	id := f.reserve(t, 1)
	before := f.snapshot(t)
	missingTenant := testdb.CreateTenant(t, f.pool, "Temporary tenant")
	if err := tenant.Delete(ctx, f.pool, missingTenant); err != nil {
		t.Fatal(err)
	}

	createInput := product.CreateProductInput{TenantID: f.tenantID, SKU: "G02", ProductName: "Duplicate", Price: 1}
	_, err := product.Create(ctx, f.pool, createInput)
	assertSQLState(t, err, "23505")
	verificationRequest(t, handler, http.MethodPost, "/api/products",
		fmt.Sprintf(`{"tenant_id":%d,"sku":"G02","product_name":"Duplicate","price":1}`, f.tenantID), 409, "sku already exists")
	assertUnchanged(t, before, f.snapshot(t))

	createInput.TenantID = missingTenant
	_, err = product.Create(ctx, f.pool, createInput)
	assertSQLState(t, err, "23503")
	verificationRequest(t, handler, http.MethodPost, "/api/products",
		fmt.Sprintf(`{"tenant_id":%d,"sku":"MISSING","product_name":"Missing tenant","price":1}`, missingTenant), 404, "tenant not found")
	assertUnchanged(t, before, f.snapshot(t))

	assertSQLState(t, product.Delete(ctx, f.pool, f.productID), "23503")
	verificationRequest(t, handler, http.MethodDelete, fmt.Sprintf("/api/products/%d", f.productID), "", 409, "still reference it")
	assertUnchanged(t, before, f.snapshot(t))
	assertSQLState(t, tenant.Delete(ctx, f.pool, f.tenantID), "23503")
	verificationRequest(t, handler, http.MethodDelete, fmt.Sprintf("/api/tenants/%d", f.tenantID), "", 409, "still reference it")
	assertUnchanged(t, before, f.snapshot(t))

	deletedProduct := testdb.CreateProduct(t, f.pool, f.tenantID, "DELETED", 1)
	if err := product.Delete(ctx, f.pool, deletedProduct); err != nil {
		t.Fatal(err)
	}
	_, err = reservation.Create(ctx, f.pool, reservation.CreateReservationInput{ProductID: deletedProduct, ReservedQty: 1, Status: "RESERVED"})
	assertError(t, err, pgx.ErrNoRows)
	verificationRequest(t, handler, http.MethodPost, "/api/reservations",
		reservationBody(deletedProduct, 1, "RESERVED"), 404, "resource not found")
	verificationRequest(t, handler, http.MethodPost, "/api/stock-movements",
		fmt.Sprintf(`{"product_id":%d,"quantity":1,"movement_type":"OUT"}`, deletedProduct), 404, "product not found")
	assertUnchanged(t, before, f.snapshot(t))

	var products, tenants, reservations, movements int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM products), (SELECT count(*) FROM tenants),
		(SELECT count(*) FROM reservations WHERE reservation_id = $1), (SELECT count(*) FROM stock_movements)`, id).
		Scan(&products, &tenants, &reservations, &movements); err != nil {
		t.Fatal(err)
	}
	if products != 1 || tenants != 1 || reservations != 1 || movements != 0 {
		t.Fatalf("unexpected fixture counts: products=%d tenants=%d reservations=%d movements=%d", products, tenants, reservations, movements)
	}
	t.Log("verified real SQLSTATE 23505 → 409, 23503 → 404/409, and deleted product → 404 with no state change")
}
