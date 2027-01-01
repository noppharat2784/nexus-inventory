package main

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/noppharat2784/nexus-crud/internal/product"
	"github.com/noppharat2784/nexus-crud/internal/reservation"
	"github.com/noppharat2784/nexus-crud/internal/stockmovement"
)

type dbOp string

const (
	opCreateProduct       dbOp = "create_product"
	opUpdateProduct       dbOp = "update_product"
	opDeleteProduct       dbOp = "delete_product"
	opCreateTenant        dbOp = "create_tenant"
	opUpdateTenant        dbOp = "update_tenant"
	opDeleteTenant        dbOp = "delete_tenant"
	opCreateReservation   dbOp = "create_reservation"
	opUpdateReservation   dbOp = "update_reservation"
	opDeleteReservation   dbOp = "delete_reservation"
	opCreateStockMovement dbOp = "create_stock_movement"
)

const (
	pgUniqueViolation     = "23505"
	pgForeignKeyViolation = "23503"
)

// classifyPGError maps PostgreSQL SQLSTATE codes according to the specific operation context.
// It returns (status, message, true) when the error maps to a known client response.
func classifyPGError(op dbOp, err error) (int, string, bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return 0, "", false
	}

	switch pgErr.Code {
	case pgUniqueViolation:
		if op == opCreateProduct || op == opUpdateProduct {
			return http.StatusConflict, "sku already exists for this tenant", true
		}

	case pgForeignKeyViolation:
		switch op {
		case opCreateProduct:
			return http.StatusNotFound, "tenant not found", true
		case opCreateReservation, opCreateStockMovement:
			return http.StatusNotFound, "product not found", true
		case opDeleteTenant:
			return http.StatusConflict, "cannot delete tenant while products still reference it", true
		case opDeleteProduct:
			return http.StatusConflict, "cannot delete product while reservations or stock movements still reference it", true
		}
	}

	return 0, "", false
}

func parsePositiveID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func writeProductError(w http.ResponseWriter, op dbOp, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "product not found", http.StatusNotFound)
		return
	case errors.Is(err, product.ErrTenantImmutable):
		http.Error(w, "product tenant_id cannot be reassigned", http.StatusConflict)
		return
	case errors.Is(err, product.ErrActualStockProtected):
		http.Error(w, "product actual_stock cannot be modified directly", http.StatusConflict)
		return
	}

	if status, msg, ok := classifyPGError(op, err); ok {
		http.Error(w, msg, status)
		return
	}

	log.Printf("%s: %v", op, err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func writeTenantError(w http.ResponseWriter, op dbOp, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "tenant not found", http.StatusNotFound)
		return
	}

	if status, msg, ok := classifyPGError(op, err); ok {
		http.Error(w, msg, status)
		return
	}

	log.Printf("%s: %v", op, err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func writeReservationError(w http.ResponseWriter, op dbOp, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "resource not found", http.StatusNotFound)
		return
	case errors.Is(err, reservation.ErrInvalidInitialStatus):
		http.Error(w, "reservation must be created with RESERVED status", http.StatusConflict)
		return
	case errors.Is(err, reservation.ErrInsufficientStock):
		http.Error(w, "reserved quantity exceeds available stock", http.StatusConflict)
		return
	case errors.Is(err, reservation.ErrInventoryInconsistent):
		http.Error(w, "inventory state is inconsistent", http.StatusConflict)
		return
	case errors.Is(err, reservation.ErrInvalidStatusTransition):
		http.Error(w, "invalid reservation status transition", http.StatusConflict)
		return
	case errors.Is(err, reservation.ErrAlreadyCommitted):
		http.Error(w, "reservation is already committed", http.StatusConflict)
		return
	case errors.Is(err, reservation.ErrQuantityChangeWithTerminalStatus):
		http.Error(w, "cannot change reserved_qty when transitioning to a terminal status", http.StatusConflict)
		return
	case errors.Is(err, reservation.ErrProductReassignment):
		http.Error(w, "reservation product_id cannot be reassigned", http.StatusConflict)
		return
	case errors.Is(err, reservation.ErrDeleteNonReleased):
		http.Error(w, "only RELEASED reservations can be deleted", http.StatusConflict)
		return
	}

	if status, msg, ok := classifyPGError(op, err); ok {
		http.Error(w, msg, status)
		return
	}

	log.Printf("%s: %v", op, err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func writeStockMovementError(w http.ResponseWriter, op dbOp, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "product not found", http.StatusNotFound)
		return
	case errors.Is(err, stockmovement.ErrInvalidProductID),
		errors.Is(err, stockmovement.ErrInvalidQuantity),
		errors.Is(err, stockmovement.ErrInvalidMovementType),
		errors.Is(err, stockmovement.ErrStockOverflow):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case errors.Is(err, stockmovement.ErrInsufficientStock):
		http.Error(w, "stock out exceeds available stock", http.StatusConflict)
		return
	case errors.Is(err, stockmovement.ErrInventoryInconsistent):
		http.Error(w, "inventory state is inconsistent", http.StatusConflict)
		return
	}

	if status, msg, ok := classifyPGError(op, err); ok {
		http.Error(w, msg, status)
		return
	}

	log.Printf("%s: %v", op, err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}
