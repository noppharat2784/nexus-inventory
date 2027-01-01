package stockmovement

import (
	"errors"
	"testing"
)

func TestCreateInputValidation(t *testing.T) {
	tests := []struct {
		name    string
		input   CreateStockMovementInput
		wantErr error
	}{
		{"invalid product_id", CreateStockMovementInput{ProductID: 0, MovementType: "IN", Quantity: 1}, ErrInvalidProductID},
		{"negative product_id", CreateStockMovementInput{ProductID: -3, MovementType: "OUT", Quantity: 1}, ErrInvalidProductID},
		{"zero quantity", CreateStockMovementInput{ProductID: 1, MovementType: "IN", Quantity: 0}, ErrInvalidQuantity},
		{"negative quantity", CreateStockMovementInput{ProductID: 1, MovementType: "OUT", Quantity: -2}, ErrInvalidQuantity},
		{"invalid movement_type", CreateStockMovementInput{ProductID: 1, MovementType: "ADJUST", Quantity: 2}, ErrInvalidMovementType},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Create(t.Context(), nil, tc.input)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got error %v, want %v", err, tc.wantErr)
			}
		})
	}
}
