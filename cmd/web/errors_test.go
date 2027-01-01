package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestClassifyPGError(t *testing.T) {
	tests := []struct {
		name       string
		op         dbOp
		err        error
		wantStatus int
		wantOK     bool
	}{
		{
			name:       "duplicate SKU on product create -> 409",
			op:         opCreateProduct,
			err:        &pgconn.PgError{Code: "23505"},
			wantStatus: http.StatusConflict,
			wantOK:     true,
		},
		{
			name:       "duplicate SKU on product update -> 409",
			op:         opUpdateProduct,
			err:        &pgconn.PgError{Code: "23505"},
			wantStatus: http.StatusConflict,
			wantOK:     true,
		},
		{
			name:       "missing tenant FK on product create -> 404",
			op:         opCreateProduct,
			err:        &pgconn.PgError{Code: "23503"},
			wantStatus: http.StatusNotFound,
			wantOK:     true,
		},
		{
			name:       "missing product FK on reservation create -> 404",
			op:         opCreateReservation,
			err:        &pgconn.PgError{Code: "23503"},
			wantStatus: http.StatusNotFound,
			wantOK:     true,
		},
		{
			name:       "missing product FK on stock movement create -> 404",
			op:         opCreateStockMovement,
			err:        &pgconn.PgError{Code: "23503"},
			wantStatus: http.StatusNotFound,
			wantOK:     true,
		},
		{
			name:       "delete referenced tenant -> 409",
			op:         opDeleteTenant,
			err:        &pgconn.PgError{Code: "23503"},
			wantStatus: http.StatusConflict,
			wantOK:     true,
		},
		{
			name:       "delete referenced product -> 409",
			op:         opDeleteProduct,
			err:        &pgconn.PgError{Code: "23503"},
			wantStatus: http.StatusConflict,
			wantOK:     true,
		},
		{
			name:       "unexpected pg error falls back to 500",
			op:         opCreateProduct,
			err:        &pgconn.PgError{Code: "42P01"},
			wantStatus: 0,
			wantOK:     false,
		},
		{
			name:       "non-pg error falls back to 500",
			op:         opCreateProduct,
			err:        errors.New("boom"),
			wantStatus: 0,
			wantOK:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, _, ok := classifyPGError(tc.op, tc.err)
			if ok != tc.wantOK || status != tc.wantStatus {
				t.Fatalf("got (status=%d, ok=%v), want (status=%d, ok=%v)", status, ok, tc.wantStatus, tc.wantOK)
			}
		})
	}
}

func TestHTTPValidationWithoutDB(t *testing.T) {
	mux := newMux(nil)

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantSubstr string
	}{
		{"invalid product id 0", http.MethodGet, "/api/products/0", "", http.StatusBadRequest, "invalid product id"},
		{"invalid product id negative", http.MethodPut, "/api/products/-5", `{}`, http.StatusBadRequest, "invalid product id"},
		{"invalid reservation id 0", http.MethodGet, "/api/reservations/0", "", http.StatusBadRequest, "invalid reservation id"},
		{"invalid reservation id negative", http.MethodDelete, "/api/reservations/-1", "", http.StatusBadRequest, "invalid reservation id"},
		{"invalid tenant id 0", http.MethodPut, "/api/tenants/0", `{}`, http.StatusBadRequest, "invalid tenant id"},
		{"product update explicit null actual_stock", http.MethodPut, "/api/products/1", `{"sku":"KB001","product_name":"Keyboard","price":990,"actual_stock":null}`, http.StatusBadRequest, "invalid actual_stock"},
		{"product update explicit null tenant_id", http.MethodPut, "/api/products/1", `{"tenant_id":null,"sku":"KB001","product_name":"Keyboard","price":990}`, http.StatusBadRequest, "invalid tenant_id"},
		{"reservation create missing status", http.MethodPost, "/api/reservations", `{"product_id":1,"reserved_qty":2}`, http.StatusBadRequest, "reservation status is required"},
		{"reservation create unrecognized status", http.MethodPost, "/api/reservations", `{"product_id":1,"reserved_qty":2,"status":"PENDING"}`, http.StatusBadRequest, "invalid reservation status"},
		{"reservation create COMMITTED rejected with 409", http.MethodPost, "/api/reservations", `{"product_id":1,"reserved_qty":2,"status":"COMMITTED"}`, http.StatusConflict, "RESERVED"},
		{"reservation create RELEASED rejected with 409", http.MethodPost, "/api/reservations", `{"product_id":1,"reserved_qty":2,"status":"RELEASED"}`, http.StatusConflict, "RESERVED"},
		{"reservation update malformed json", http.MethodPut, "/api/reservations/1", `{bad`, http.StatusBadRequest, "invalid request body"},
		{"reservation update unrecognized status", http.MethodPut, "/api/reservations/1", `{"product_id":1,"reserved_qty":2,"status":"FOO"}`, http.StatusBadRequest, "invalid reservation status"},
		{"stock movement invalid type", http.MethodPost, "/api/stock-movements", `{"product_id":1,"movement_type":"ADJUST","quantity":2}`, http.StatusBadRequest, "movement_type"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%q)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantSubstr != "" && !strings.Contains(rec.Body.String(), tc.wantSubstr) {
				t.Fatalf("body = %q, want substring %q", rec.Body.String(), tc.wantSubstr)
			}
		})
	}
}
