package reservation

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/noppharat2784/nexus-crud/internal/database"
)

var (
	ErrInsufficientStock                = errors.New("reserved quantity exceeds available stock")
	ErrInventoryInconsistent            = errors.New("inventory state is inconsistent")
	ErrInvalidInitialStatus             = errors.New("reservation must be created with RESERVED status")
	ErrInvalidStatusTransition          = errors.New("invalid reservation status transition")
	ErrAlreadyCommitted                 = errors.New("reservation is already committed")
	ErrQuantityChangeWithTerminalStatus = errors.New("cannot change reserved_qty during terminal status transition")
	ErrProductReassignment              = errors.New("reservation product_id cannot be reassigned")
	ErrDeleteNonReleased                = errors.New("only RELEASED reservations can be deleted")
)

// ReservationListItem is the data shape returned by the API.
// Product and Tenant information comes from JOINs for display purposes.
type ReservationListItem struct {
	ReservationID int64  `json:"reservation_id"`
	ProductID     int64  `json:"product_id"`
	TenantID      int64  `json:"tenant_id"`
	TenantName    string `json:"tenant_name"`
	SKU           string `json:"sku"`
	ProductName   string `json:"product_name"`
	ReservedQty   int    `json:"reserved_qty"`
	Status        string `json:"status"`
}

// CreateReservationInput represents the JSON payload
// required to create a Reservation.
type CreateReservationInput struct {
	ProductID   int64  `json:"product_id"`
	ReservedQty int    `json:"reserved_qty"`
	Status      string `json:"status"`
}

// UpdateReservationInput represents the payload
// supplied when updating an existing Reservation.
type UpdateReservationInput struct {
	ProductID   int64  `json:"product_id"`
	ReservedQty int    `json:"reserved_qty"`
	Status      string `json:"status"`
}

// IsValidStatus reports whether status is one of the database-allowed reservation statuses.
func IsValidStatus(status string) bool {
	switch status {
	case "RESERVED", "COMMITTED", "RELEASED":
		return true
	default:
		return false
	}
}

// ValidateCreateStatus ensures new reservations are created only in RESERVED status.
func ValidateCreateStatus(status string) error {
	if status != "RESERVED" {
		return ErrInvalidInitialStatus
	}
	return nil
}

// ValidateUpdateTransition enforces Model B reservation lifecycle, ownership, and quantity rules.
func ValidateUpdateTransition(
	currentProductID int64,
	currentQty int,
	currentStatus string,
	input UpdateReservationInput,
) error {
	if input.ProductID != currentProductID {
		return ErrProductReassignment
	}

	switch currentStatus {
	case "COMMITTED":
		if input.Status == "COMMITTED" {
			return ErrAlreadyCommitted
		}
		return ErrInvalidStatusTransition

	case "RELEASED":
		return ErrInvalidStatusTransition

	case "RESERVED":
		switch input.Status {
		case "RESERVED":
			return nil
		case "COMMITTED", "RELEASED":
			if input.ReservedQty != currentQty {
				return ErrQuantityChangeWithTerminalStatus
			}
			return nil
		default:
			return ErrInvalidStatusTransition
		}

	default:
		return ErrInvalidStatusTransition
	}
}

// CanDelete reports whether a reservation with the given status may be hard-deleted.
func CanDelete(status string) error {
	if status != "RELEASED" {
		return ErrDeleteNonReleased
	}
	return nil
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func getByID(
	ctx context.Context,
	q queryRower,
	reservationID int64,
) (ReservationListItem, error) {
	var r ReservationListItem

	err := q.QueryRow(ctx, `
		SELECT
			r.reservation_id,
			r.product_id,
			p.tenant_id,
			t.tenant_name,
			p.sku,
			p.product_name,
			r.reserved_qty,
			r.status
		FROM reservations r
		JOIN products p
			ON r.product_id = p.product_id
		JOIN tenants t
			ON p.tenant_id = t.tenant_id
		WHERE r.reservation_id = $1;
	`, reservationID).Scan(
		&r.ReservationID,
		&r.ProductID,
		&r.TenantID,
		&r.TenantName,
		&r.SKU,
		&r.ProductName,
		&r.ReservedQty,
		&r.Status,
	)
	if err != nil {
		return ReservationListItem{}, err
	}

	return r, nil
}

// List returns all Reservations together with related Product and Tenant information.
func List(
	ctx context.Context,
	db *pgxpool.Pool,
) ([]ReservationListItem, error) {
	rows, err := db.Query(ctx, `
		SELECT
			r.reservation_id,
			r.product_id,
			p.tenant_id,
			t.tenant_name,
			p.sku,
			p.product_name,
			r.reserved_qty,
			r.status
		FROM reservations r
		JOIN products p
			ON r.product_id = p.product_id
		JOIN tenants t
			ON p.tenant_id = t.tenant_id
		ORDER BY r.reservation_id;
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reservations := make([]ReservationListItem, 0)

	for rows.Next() {
		var r ReservationListItem

		if err := rows.Scan(
			&r.ReservationID,
			&r.ProductID,
			&r.TenantID,
			&r.TenantName,
			&r.SKU,
			&r.ProductName,
			&r.ReservedQty,
			&r.Status,
		); err != nil {
			return nil, err
		}

		reservations = append(reservations, r)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return reservations, nil
}

// GetByID returns one Reservation by its primary key.
func GetByID(
	ctx context.Context,
	db *pgxpool.Pool,
	reservationID int64,
) (ReservationListItem, error) {
	return getByID(ctx, db, reservationID)
}

// Create validates available stock and inserts a RESERVED reservation atomically
// under a READ COMMITTED transaction anchored by SELECT ... FOR UPDATE on products.
func Create(
	ctx context.Context,
	db *pgxpool.Pool,
	input CreateReservationInput,
) (ReservationListItem, error) {
	if err := ValidateCreateStatus(input.Status); err != nil {
		return ReservationListItem{}, err
	}

	tx, err := database.BeginReadCommitted(ctx, db)
	if err != nil {
		return ReservationListItem{}, err
	}
	defer database.Rollback(ctx, tx)

	// Step 1: Lock the product row before reading reservation totals.
	var actualStock int
	err = tx.QueryRow(ctx, `
		SELECT actual_stock
		FROM products
		WHERE product_id = $1
		FOR UPDATE;
	`, input.ProductID).Scan(&actualStock)
	if err != nil {
		return ReservationListItem{}, err
	}

	// Step 2: Separate SQL read of active RESERVED stock after acquiring the lock.
	var reservedStock int
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(reserved_qty), 0)
		FROM reservations
		WHERE product_id = $1
		  AND status = 'RESERVED';
	`, input.ProductID).Scan(&reservedStock)
	if err != nil {
		return ReservationListItem{}, err
	}

	if reservedStock < 0 || reservedStock > actualStock {
		return ReservationListItem{}, ErrInventoryInconsistent
	}

	availableStock := actualStock - reservedStock
	if input.ReservedQty > availableStock {
		return ReservationListItem{}, ErrInsufficientStock
	}

	// Step 3: Insert the reservation inside the same transaction.
	var reservationID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO reservations (
			product_id,
			reserved_qty,
			status
		)
		VALUES ($1, $2, 'RESERVED')
		RETURNING reservation_id;
	`,
		input.ProductID,
		input.ReservedQty,
	).Scan(&reservationID)
	if err != nil {
		return ReservationListItem{}, err
	}

	// Step 4: Retrieve the response object inside the same transaction before committing.
	created, err := getByID(ctx, tx, reservationID)
	if err != nil {
		return ReservationListItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ReservationListItem{}, err
	}

	return created, nil
}

// Update enforces Model B lifecycle rules using strict Product -> Reservation lock ordering:
//  1. Discover product_id without acquiring a reservation lock.
//  2. Lock the product row (SELECT ... FOR UPDATE).
//  3. Re-read and lock the reservation row (SELECT ... FOR UPDATE).
//  4. Revalidate existence, product identity, quantity, status, and inventory invariants.
//  5. Execute all writes (including stock deduction and OUT movement on commit) in the same tx.
func Update(
	ctx context.Context,
	db *pgxpool.Pool,
	reservationID int64,
	input UpdateReservationInput,
) (ReservationListItem, error) {
	tx, err := database.BeginReadCommitted(ctx, db)
	if err != nil {
		return ReservationListItem{}, err
	}
	defer database.Rollback(ctx, tx)

	// Step 1: Discover product_id without locking the reservation row.
	var discoveredProductID int64
	err = tx.QueryRow(ctx, `
		SELECT product_id
		FROM reservations
		WHERE reservation_id = $1;
	`, reservationID).Scan(&discoveredProductID)
	if err != nil {
		return ReservationListItem{}, err
	}

	// Step 2: Lock the corresponding product row first.
	var actualStock int
	err = tx.QueryRow(ctx, `
		SELECT actual_stock
		FROM products
		WHERE product_id = $1
		FOR UPDATE;
	`, discoveredProductID).Scan(&actualStock)
	if err != nil {
		return ReservationListItem{}, err
	}

	// Step 3: Re-read and lock the reservation row inside the same transaction.
	var currentProductID int64
	var currentQty int
	var currentStatus string
	err = tx.QueryRow(ctx, `
		SELECT
			product_id,
			reserved_qty,
			status
		FROM reservations
		WHERE reservation_id = $1
		FOR UPDATE;
	`, reservationID).Scan(&currentProductID, &currentQty, &currentStatus)
	if err != nil {
		return ReservationListItem{}, err
	}

	if currentProductID != discoveredProductID {
		return ReservationListItem{}, ErrProductReassignment
	}

	// Step 4: Revalidate ownership, lifecycle transition, and quantity rules on locked state.
	if err := ValidateUpdateTransition(currentProductID, currentQty, currentStatus, input); err != nil {
		return ReservationListItem{}, err
	}

	// Step 5: Perform operation according to target status inside the same transaction.
	switch input.Status {
	case "RESERVED":
		// Quantity update on an active RESERVED reservation.
		var otherReserved int
		err = tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(reserved_qty), 0)
			FROM reservations
			WHERE product_id = $1
			  AND status = 'RESERVED'
			  AND reservation_id <> $2;
		`, currentProductID, reservationID).Scan(&otherReserved)
		if err != nil {
			return ReservationListItem{}, err
		}

		if otherReserved < 0 || otherReserved > actualStock {
			return ReservationListItem{}, ErrInventoryInconsistent
		}

		availableStock := actualStock - otherReserved
		if input.ReservedQty > availableStock {
			return ReservationListItem{}, ErrInsufficientStock
		}

		_, err = tx.Exec(ctx, `
			UPDATE reservations
			SET reserved_qty = $1
			WHERE reservation_id = $2;
		`, input.ReservedQty, reservationID)
		if err != nil {
			return ReservationListItem{}, err
		}

	case "COMMITTED":
		// Atomic commit: deduct actual_stock, transition to COMMITTED, insert one OUT movement.
		var otherReserved int
		err = tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(reserved_qty), 0)
			FROM reservations
			WHERE product_id = $1
			  AND status = 'RESERVED'
			  AND reservation_id <> $2;
		`, currentProductID, reservationID).Scan(&otherReserved)
		if err != nil {
			return ReservationListItem{}, err
		}

		if otherReserved < 0 || otherReserved > actualStock || actualStock-otherReserved < currentQty {
			return ReservationListItem{}, ErrInventoryInconsistent
		}

		stockBefore := actualStock
		stockAfter := actualStock - currentQty

		_, err = tx.Exec(ctx, `
			UPDATE products
			SET actual_stock = $1
			WHERE product_id = $2;
		`, stockAfter, currentProductID)
		if err != nil {
			return ReservationListItem{}, err
		}

		_, err = tx.Exec(ctx, `
			UPDATE reservations
			SET status = 'COMMITTED'
			WHERE reservation_id = $1;
		`, reservationID)
		if err != nil {
			return ReservationListItem{}, err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO stock_movements (
				product_id,
				movement_type,
				quantity,
				stock_before,
				stock_after
			)
			VALUES ($1, 'OUT', $2, $3, $4);
		`, currentProductID, currentQty, stockBefore, stockAfter)
		if err != nil {
			return ReservationListItem{}, err
		}

	case "RELEASED":
		// Release removes the active hold without modifying actual_stock or creating a movement.
		_, err = tx.Exec(ctx, `
			UPDATE reservations
			SET status = 'RELEASED'
			WHERE reservation_id = $1;
		`, reservationID)
		if err != nil {
			return ReservationListItem{}, err
		}
	}

	// Step 6: Retrieve the updated representation inside the same transaction before commit.
	updated, err := getByID(ctx, tx, reservationID)
	if err != nil {
		return ReservationListItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ReservationListItem{}, err
	}

	return updated, nil
}

// Delete removes one Reservation only when its status is RELEASED,
// preserving COMMITTED history and using Product -> Reservation lock ordering.
func Delete(
	ctx context.Context,
	db *pgxpool.Pool,
	reservationID int64,
) error {
	tx, err := database.BeginReadCommitted(ctx, db)
	if err != nil {
		return err
	}
	defer database.Rollback(ctx, tx)

	// Step 1: Discover product_id without locking the reservation row.
	var discoveredProductID int64
	err = tx.QueryRow(ctx, `
		SELECT product_id
		FROM reservations
		WHERE reservation_id = $1;
	`, reservationID).Scan(&discoveredProductID)
	if err != nil {
		return err
	}

	// Step 2: Lock the product row first.
	var actualStock int
	err = tx.QueryRow(ctx, `
		SELECT actual_stock
		FROM products
		WHERE product_id = $1
		FOR UPDATE;
	`, discoveredProductID).Scan(&actualStock)
	if err != nil {
		return err
	}

	// Step 3: Re-read and lock the reservation row.
	var currentProductID int64
	var currentStatus string
	err = tx.QueryRow(ctx, `
		SELECT product_id, status
		FROM reservations
		WHERE reservation_id = $1
		FOR UPDATE;
	`, reservationID).Scan(&currentProductID, &currentStatus)
	if err != nil {
		return err
	}

	if currentProductID != discoveredProductID {
		return ErrProductReassignment
	}

	// Step 4: Only RELEASED reservations may be hard-deleted.
	if err := CanDelete(currentStatus); err != nil {
		return err
	}

	commandTag, err := tx.Exec(ctx, `
		DELETE FROM reservations
		WHERE reservation_id = $1;
	`, reservationID)
	if err != nil {
		return err
	}

	if commandTag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}

	return tx.Commit(ctx)
}
