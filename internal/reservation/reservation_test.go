package reservation

import (
	"errors"
	"testing"
)

func TestIsValidStatus(t *testing.T) {
	for _, s := range []string{"RESERVED", "COMMITTED", "RELEASED"} {
		if !IsValidStatus(s) {
			t.Fatalf("expected %q to be valid", s)
		}
	}
	for _, s := range []string{"", "reserved", "CANCELLED", "PENDING"} {
		if IsValidStatus(s) {
			t.Fatalf("expected %q to be invalid", s)
		}
	}
}

func TestValidateCreateStatus(t *testing.T) {
	if err := ValidateCreateStatus("RESERVED"); err != nil {
		t.Fatalf("expected RESERVED allowed, got %v", err)
	}
	for _, s := range []string{"COMMITTED", "RELEASED", ""} {
		if err := ValidateCreateStatus(s); !errors.Is(err, ErrInvalidInitialStatus) {
			t.Fatalf("status %q: expected ErrInvalidInitialStatus, got %v", s, err)
		}
	}
}

func TestValidateUpdateTransition(t *testing.T) {
	tests := []struct {
		name             string
		currentProductID int64
		currentQty       int
		currentStatus    string
		input            UpdateReservationInput
		wantErr          error
	}{
		{
			name:             "RESERVED quantity update allowed",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RESERVED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 5, Status: "RESERVED"},
			wantErr:          nil,
		},
		{
			name:             "RESERVED to COMMITTED with same qty allowed",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RESERVED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 2, Status: "COMMITTED"},
			wantErr:          nil,
		},
		{
			name:             "RESERVED to RELEASED with same qty allowed",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RESERVED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 2, Status: "RELEASED"},
			wantErr:          nil,
		},
		{
			name:             "RESERVED to COMMITTED with qty change rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RESERVED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 3, Status: "COMMITTED"},
			wantErr:          ErrQuantityChangeWithTerminalStatus,
		},
		{
			name:             "RESERVED to RELEASED with qty change rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RESERVED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 1, Status: "RELEASED"},
			wantErr:          ErrQuantityChangeWithTerminalStatus,
		},
		{
			name:             "repeated commit rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "COMMITTED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 2, Status: "COMMITTED"},
			wantErr:          ErrAlreadyCommitted,
		},
		{
			name:             "COMMITTED to RESERVED rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "COMMITTED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 2, Status: "RESERVED"},
			wantErr:          ErrInvalidStatusTransition,
		},
		{
			name:             "COMMITTED to RELEASED rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "COMMITTED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 2, Status: "RELEASED"},
			wantErr:          ErrInvalidStatusTransition,
		},
		{
			name:             "RELEASED to RESERVED rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RELEASED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 2, Status: "RESERVED"},
			wantErr:          ErrInvalidStatusTransition,
		},
		{
			name:             "RELEASED to COMMITTED rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RELEASED",
			input:            UpdateReservationInput{ProductID: 10, ReservedQty: 2, Status: "COMMITTED"},
			wantErr:          ErrInvalidStatusTransition,
		},
		{
			name:             "product reassignment rejected",
			currentProductID: 10,
			currentQty:       2,
			currentStatus:    "RESERVED",
			input:            UpdateReservationInput{ProductID: 11, ReservedQty: 2, Status: "RESERVED"},
			wantErr:          ErrProductReassignment,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateUpdateTransition(tc.currentProductID, tc.currentQty, tc.currentStatus, tc.input)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got error %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestCanDelete(t *testing.T) {
	if err := CanDelete("RELEASED"); err != nil {
		t.Fatalf("expected RELEASED deletable, got %v", err)
	}
	for _, s := range []string{"RESERVED", "COMMITTED", ""} {
		if err := CanDelete(s); !errors.Is(err, ErrDeleteNonReleased) {
			t.Fatalf("status %q: expected ErrDeleteNonReleased, got %v", s, err)
		}
	}
}
