package main

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/noppharat2784/nexus-crud/internal/product"
)

func TestDecodeJSONObject(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"object", `{"sku":"A","actual_stock":0,"extra":true}`, true},
		{"whitespace", " \n\t{\"sku\":\"A\",\"actual_stock\":0} \r\n\t", true},
		{"empty body", "", false},
		{"malformed object", `{"sku":}`, false},
		{"second object", `{"sku":"A"}{}`, false},
		{"second null", `{"sku":"A"} null`, false},
		{"trailing garbage", `{"sku":"A"} x`, false},
		{"null", "null", false},
		{"array", "[]", false},
		{"scalar", "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var input product.UpdateProductInput
			err := decodeJSONObject(strings.NewReader(tc.body), &input)
			if (err == nil) != tc.valid {
				t.Fatalf("decode error = %v, want valid = %v", err, tc.valid)
			}
			if tc.valid && (input.SKU != "A" || !input.ActualStock.Set || !input.ActualStock.Valid || input.ActualStock.Value != 0 || input.TenantID.Set) {
				t.Fatalf("unexpected decoded fields: %+v", input)
			}
		})
	}
}

func TestHTTPRejectsTrailingJSONBeforeDatabase(t *testing.T) {
	// A nil pool makes any unintended database call fail the test.
	mux := newMux(nil)
	for _, route := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/products", `{"tenant_id":1,"sku":"SKU","product_name":"Name"}`},
		{http.MethodPut, "/api/products/1", `{"sku":"SKU","product_name":"Name"}`},
		{http.MethodPost, "/api/tenants", `{"tenant_name":"Tenant"}`},
		{http.MethodPut, "/api/tenants/1", `{"tenant_name":"Tenant"}`},
		{http.MethodPost, "/api/reservations", `{"product_id":1,"reserved_qty":1,"status":"RESERVED"}`},
		{http.MethodPut, "/api/reservations/1", `{"product_id":1,"reserved_qty":1,"status":"RESERVED"}`},
		{http.MethodPost, "/api/stock-movements", `{"product_id":1,"quantity":1,"movement_type":"IN"}`},
	} {
		for _, suffix := range []string{" {}", " garbage"} {
			t.Run(route.method+route.path+suffix, func(t *testing.T) {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest(route.method, route.path, strings.NewReader(route.body+suffix)))
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "body") {
					t.Fatalf("got %d %q, want body error with status 400", rec.Code, rec.Body.String())
				}
			})
		}
	}
}

func TestHTTPInputBoundaries(t *testing.T) {
	mux := newMux(nil)
	productBody := func(sku, name, price, stock string) string {
		return fmt.Sprintf(`{"tenant_id":1,"sku":%q,"product_name":%q,"price":%s,"actual_stock":%s}`, sku, name, price, stock)
	}
	routes := []struct{ method, productPath, tenantPath string }{
		{http.MethodPost, "/api/products", "/api/tenants"},
		{http.MethodPut, "/api/products/1", "/api/tenants/1"},
	}
	for _, route := range routes {
		for _, tc := range []struct{ name, path, body, field string }{
			{"negative stock", route.productPath, productBody("A", "B", "1", "-1"), "actual_stock"},
			{"stock overflow", route.productPath, productBody("A", "B", "1", "2147483648"), "actual_stock"},
			{"fractional stock", route.productPath, productBody("A", "B", "1", "1.5"), "body"},
			{"SKU too long", route.productPath, productBody(strings.Repeat("界", 51), "B", "1", "0"), "sku"},
			{"product name too long", route.productPath, productBody("A", strings.Repeat("界", 151), "1", "0"), "product_name"},
			{"price rounding overflow", route.productPath, productBody("A", "B", "99999999.995", "0"), "price"},
			{"price above maximum", route.productPath, productBody("A", "B", "100000000", "0"), "price"},
			{"tenant name too long", route.tenantPath, fmt.Sprintf(`{"tenant_name":%q}`, strings.Repeat("界", 101)), "tenant_name"},
		} {
			t.Run(route.method+"/"+tc.name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest(route.method, tc.path, strings.NewReader(tc.body)))
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.field) {
					t.Fatalf("got %d %q, want 400 mentioning %s", rec.Code, rec.Body.String(), tc.field)
				}
			})
		}
	}
}

func TestInputBoundaryValuesAccepted(t *testing.T) {
	for _, stock := range []int{0, math.MaxInt32} {
		if !validActualStock(stock) {
			t.Errorf("stock %d rejected", stock)
		}
	}
	if err := productMetadataError(strings.Repeat("界", 50), strings.Repeat("界", 150), 99999999.994); err != "" {
		t.Error(err)
	}
	if err := tenantNameError(strings.Repeat("界", 100)); err != "" {
		t.Error(err)
	}
}

func TestUnexpectedDatabaseFailureRemains500(t *testing.T) {
	rec := httptest.NewRecorder()
	writeProductError(rec, opCreateProduct, &pgconn.PgError{Code: "22003"})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d, want 500", rec.Code)
	}
}
