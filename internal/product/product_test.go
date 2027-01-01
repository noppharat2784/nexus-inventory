package product

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestUpdateProductInput_ProtectedFieldPresence(t *testing.T) {
	t.Run("omitted protected fields", func(t *testing.T) {
		var input UpdateProductInput
		if err := json.Unmarshal([]byte(`{"sku":"KB001","product_name":"Keyboard","price":990}`), &input); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if input.TenantID.Set || input.ActualStock.Set {
			t.Fatalf("expected omitted fields to have Set=false, got tenant=%+v stock=%+v", input.TenantID, input.ActualStock)
		}
		if err := CheckProtectedFields(input, 1, 10); err != nil {
			t.Fatalf("expected nil error for omitted fields, got %v", err)
		}
	})

	t.Run("explicit null protected fields", func(t *testing.T) {
		var input UpdateProductInput
		if err := json.Unmarshal([]byte(`{"tenant_id":null,"sku":"KB001","product_name":"Keyboard","price":990,"actual_stock":null}`), &input); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !input.TenantID.Set || input.TenantID.Valid {
			t.Fatalf("expected tenant_id Set=true Valid=false, got %+v", input.TenantID)
		}
		if !input.ActualStock.Set || input.ActualStock.Valid {
			t.Fatalf("expected actual_stock Set=true Valid=false, got %+v", input.ActualStock)
		}
	})

	t.Run("explicit zero actual_stock conflicts with positive current stock", func(t *testing.T) {
		var input UpdateProductInput
		if err := json.Unmarshal([]byte(`{"sku":"KB001","product_name":"Keyboard","price":990,"actual_stock":0}`), &input); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !input.ActualStock.Set || !input.ActualStock.Valid || input.ActualStock.Value != 0 {
			t.Fatalf("expected actual_stock Set=true Valid=true Value=0, got %+v", input.ActualStock)
		}
		if err := CheckProtectedFields(input, 1, 10); !errors.Is(err, ErrActualStockProtected) {
			t.Fatalf("expected ErrActualStockProtected, got %v", err)
		}
		if err := CheckProtectedFields(input, 1, 0); err != nil {
			t.Fatalf("expected matching zero actual_stock to be accepted, got %v", err)
		}
	})

	t.Run("matching legacy tenant_id and actual_stock are accepted", func(t *testing.T) {
		var input UpdateProductInput
		if err := json.Unmarshal([]byte(`{"tenant_id":2,"sku":"CT001","product_name":"Controller","price":1590,"actual_stock":5}`), &input); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if err := CheckProtectedFields(input, 2, 5); err != nil {
			t.Fatalf("expected nil error for matching protected fields, got %v", err)
		}
	})

	t.Run("different tenant_id returns ErrTenantImmutable", func(t *testing.T) {
		var input UpdateProductInput
		if err := json.Unmarshal([]byte(`{"tenant_id":99,"sku":"CT001","product_name":"Controller","price":1590}`), &input); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if err := CheckProtectedFields(input, 2, 5); !errors.Is(err, ErrTenantImmutable) {
			t.Fatalf("expected ErrTenantImmutable, got %v", err)
		}
	})
}
