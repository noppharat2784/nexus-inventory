//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/noppharat2784/nexus-crud/internal/product"
	"github.com/noppharat2784/nexus-crud/internal/stockmovement"
	"github.com/noppharat2784/nexus-crud/internal/testdb"
)

func TestPostgresReadiness(t *testing.T) {
	pool := testdb.Open(t, false)
	t.Run("connections and schema", func(t *testing.T) {
		ctx := testdb.Context(t)
		first, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer first.Release()
		second, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer second.Release()

		var version string
		var firstPID, secondPID int
		if err := first.QueryRow(ctx, "SELECT current_setting('server_version'), pg_backend_pid()").Scan(&version, &firstPID); err != nil {
			t.Fatal(err)
		}
		if err := second.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&secondPID); err != nil {
			t.Fatal(err)
		}
		if firstPID == secondPID {
			t.Fatalf("expected distinct PostgreSQL backend PIDs, both were %d", firstPID)
		}
		t.Logf("PostgreSQL %s; simultaneous backend PIDs %d and %d", version, firstPID, secondPID)

		for table, expected := range map[string][]string{
			"tenants":         {"tenants_pkey"},
			"products":        {"products_actual_stock_check", "products_pkey", "products_price_check", "products_tenant_id_fkey", "products_tenant_id_sku_key"},
			"reservations":    {"reservations_pkey", "reservations_product_id_fkey", "reservations_reserved_qty_check", "reservations_status_check"},
			"stock_movements": {"stock_movements_movement_type_check", "stock_movements_pkey", "stock_movements_product_id_fkey", "stock_movements_quantity_check", "stock_movements_stock_after_check", "stock_movements_stock_before_check"},
		} {
			var actual []string
			var allNotNull bool
			err := first.QueryRow(ctx, `
				SELECT
					(SELECT array_agg(conname::text ORDER BY conname::text COLLATE "C")
					 FROM pg_constraint WHERE conrelid = to_regclass($1) AND convalidated
					 AND contype IN ('p', 'f', 'u', 'c')),
					(SELECT COALESCE(bool_and(attnotnull), false)
					 FROM pg_attribute WHERE attrelid = to_regclass($1) AND attnum > 0 AND NOT attisdropped)`,
				table).Scan(&actual, &allNotNull)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(actual, expected) {
				t.Errorf("%s constraints: got %v, want %v", table, actual, expected)
			}
			if !allNotNull {
				t.Errorf("%s has missing or nullable columns", table)
			}
		}
	})

	t.Run("fixtures, ledger and invariant", func(t *testing.T) {
		ctx := testdb.Context(t)
		tenantID := testdb.CreateTenant(t, pool, "Readiness tenant")
		productID := testdb.CreateProduct(t, pool, tenantID, "OPENING", 10)
		if _, err := pool.Exec(ctx, `
			INSERT INTO reservations (product_id, reserved_qty, status)
			VALUES ($1, 3, 'RESERVED'), ($1, 8, 'RELEASED')`, productID); err != nil {
			t.Fatal(err)
		}
		before := testdb.Snapshot(t, pool, productID)
		if err := before.Check(); err != nil {
			t.Fatal(err)
		}
		if before.Actual != 10 || before.Reserved != 3 || before.Available != 7 ||
			len(before.Reservations) != 2 || len(before.Movements) != 0 {
			t.Fatalf("unexpected opening stock snapshot: %+v", before)
		}
		if _, err := stockmovement.Create(ctx, pool, stockmovement.CreateStockMovementInput{
			ProductID: productID, MovementType: "IN", Quantity: 2,
		}); err != nil {
			t.Fatal(err)
		}
		after := testdb.Snapshot(t, pool, productID)
		if err := after.Check(); err != nil {
			t.Fatal(err)
		}
		if err := testdb.CheckLedger(before, after, 1); err != nil {
			t.Fatal(err)
		}
		move := after.Movements[0]
		if move.Type != "IN" || move.Quantity != 2 || move.Before != 10 || move.After != 12 {
			t.Fatalf("unexpected committed movement: %+v", move)
		}

		var invalidID int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO reservations (product_id, reserved_qty, status) VALUES ($1, 10, 'RESERVED')
			RETURNING reservation_id`, productID).Scan(&invalidID); err != nil {
			t.Fatal(err)
		}
		invalid := testdb.Snapshot(t, pool, productID)
		result, err := pool.Exec(ctx, "DELETE FROM reservations WHERE reservation_id = $1 AND product_id = $2", invalidID, productID)
		if err != nil || result.RowsAffected() != 1 {
			t.Fatalf("remove invalid fixture: affected=%d err=%v", result.RowsAffected(), err)
		}
		if invalid.Reserved != 13 || invalid.Available != -1 || invalid.Check() == nil {
			t.Fatalf("expected assertion to reject over-reservation: %+v", invalid)
		}
		restored := testdb.Snapshot(t, pool, productID)
		if err := restored.Check(); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(restored.Reservations, after.Reservations) {
			t.Fatalf("invalid reservation was not isolated: %+v", restored.Reservations)
		}
		t.Log("opening stock 10, held 3, new IN 2 (10 → 12); over-reservation detected and removed")
	})
}

func TestPostgresModelBSeed(t *testing.T) {
	pool := testdb.Open(t, true)
	for _, tc := range []struct {
		sku                         string
		actual, reserved, available int64
		moves                       []testdb.Movement
	}{
		{"KB001", 10, 3, 7, []testdb.Movement{{Type: "IN", Quantity: 10, Before: 0, After: 10}}},
		{"MS001", 20, 0, 20, []testdb.Movement{{Type: "IN", Quantity: 20, Before: 0, After: 20}}},
		{"CT001", 5, 0, 5, []testdb.Movement{{Type: "IN", Quantity: 7, Before: 0, After: 7}, {Type: "OUT", Quantity: 2, Before: 7, After: 5}}},
	} {
		t.Run(tc.sku, func(t *testing.T) {
			var id int64
			if err := pool.QueryRow(testdb.Context(t), "SELECT product_id FROM products WHERE sku = $1", tc.sku).Scan(&id); err != nil {
				t.Fatal(err)
			}
			state := testdb.Snapshot(t, pool, id)
			if err := state.Check(); err != nil {
				t.Fatal(err)
			}
			if state.Actual != tc.actual || state.Reserved != tc.reserved || state.Available != tc.available {
				t.Fatalf("unexpected seed inventory: %+v", state)
			}
			if err := testdb.CheckLedger(testdb.Inventory{}, state, len(tc.moves)); err != nil {
				t.Fatal(err)
			}
			for i, movement := range state.Movements {
				movement.ID = 0
				if movement != tc.moves[i] {
					t.Errorf("got movement %+v, want %+v", movement, tc.moves[i])
				}
			}
			if tc.sku == "CT001" && (len(state.Reservations) != 1 || state.Reservations[0].Status != "COMMITTED" || state.Reservations[0].Quantity != 2) {
				t.Fatalf("unexpected seed committed reservation: %+v", state.Reservations)
			}
		})
	}
}

func TestPostgresProductInputCompatibility(t *testing.T) {
	pool := testdb.Open(t, false)
	ctx := testdb.Context(t)
	handler := newMux(pool)
	send := func(t *testing.T, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx))
		if rec.Code != status {
			t.Fatalf("%s %s: got %d %q, want %d", method, path, rec.Code, rec.Body.String(), status)
		}
		return rec
	}

	tenantName := strings.Repeat("界", 100)
	tenant := send(t, http.MethodPost, "/api/tenants", fmt.Sprintf(`{"tenant_name":%q}`, tenantName), http.StatusCreated)
	var tenantCreated struct {
		Data struct {
			ID int64 `json:"tenant_id"`
		}
	}
	if err := json.Unmarshal(tenant.Body.Bytes(), &tenantCreated); err != nil {
		t.Fatal(err)
	}
	tenantID := tenantCreated.Data.ID
	otherTenant := testdb.CreateTenant(t, pool, "Other tenant")
	sku, name := strings.Repeat("界", 50), strings.Repeat("界", 150)
	createBody := fmt.Sprintf(`{"tenant_id":%d,"sku":%q,"product_name":%q,"price":99999999.994,"actual_stock":%d}`, tenantID, sku, name, math.MaxInt32)
	rec := send(t, http.MethodPost, "/api/products", createBody+" \n\t", http.StatusCreated)
	var created struct{ Data product.ProductListItem }
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id := created.Data.ProductID
	path := fmt.Sprintf("/api/products/%d", id)
	before := testdb.Snapshot(t, pool, id)
	if before.Actual != math.MaxInt32 || len(before.Movements) != 0 || created.Data.Price != 99999999.99 {
		t.Fatalf("unexpected opening balance or rounded price: balance=%+v price=%v", before, created.Data.Price)
	}

	metadata := fmt.Sprintf(`"sku":%q,"product_name":"Updated","price":2`, sku)
	for _, tc := range []struct {
		name, fields string
		status       int
	}{
		{"metadata-only", "", http.StatusOK},
		{"matching legacy fields", fmt.Sprintf(`,"tenant_id":%d,"actual_stock":%d`, tenantID, math.MaxInt32), http.StatusOK},
		{"different stock", `,"actual_stock":0`, http.StatusConflict},
		{"different tenant", fmt.Sprintf(`,"tenant_id":%d`, otherTenant), http.StatusConflict},
		{"invalid protected stock", `,"actual_stock":2147483648`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			send(t, http.MethodPut, path, "{"+metadata+tc.fields+"}", tc.status)
		})
	}
	rejectedProduct := strings.Replace(createBody, sku, "REJECTED", 1)
	send(t, http.MethodPost, "/api/products", rejectedProduct+` {}`, http.StatusBadRequest)
	send(t, http.MethodPost, "/api/stock-movements", fmt.Sprintf(`{"product_id":%d,"movement_type":"OUT","quantity":1}x`, id), http.StatusBadRequest)
	var count, persistedTenant int64
	var persistedName string
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM products").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT tenant_id, product_name FROM products WHERE product_id = $1", id).Scan(&persistedTenant, &persistedName); err != nil {
		t.Fatal(err)
	}
	if count != 1 || persistedTenant != tenantID || persistedName != "Updated" {
		t.Fatalf("unexpected product state: count=%d tenant=%d name=%q", count, persistedTenant, persistedName)
	}
	if err := testdb.CheckLedger(before, testdb.Snapshot(t, pool, id), 0); err != nil {
		t.Fatal(err)
	}
}
