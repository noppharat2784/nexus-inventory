package stockmovement

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/noppharat2784/nexus-crud/internal/database"
)

var (
	ErrInsufficientStock     = errors.New("insufficient available stock")
	ErrInventoryInconsistent = errors.New("inventory state is inconsistent")
	ErrInvalidProductID      = errors.New("product_id must be > 0")
	ErrInvalidQuantity       = errors.New("quantity must be > 0")
	ErrInvalidMovementType   = errors.New("movement_type must be IN or OUT")
	ErrStockOverflow         = errors.New("resulting stock exceeds supported range")
)

type StockMovementListItem struct {
	MovementID   int64  `json:"movement_id"`
	ProductID    int64  `json:"product_id"`
	TenantID     int64  `json:"tenant_id"`
	TenantName   string `json:"tenant_name"`
	SKU          string `json:"sku"`
	ProductName  string `json:"product_name"`
	MovementType string `json:"movement_type"`
	Quantity     int    `json:"quantity"`
	StockBefore  int    `json:"stock_before"`
	StockAfter   int    `json:"stock_after"`
	CreatedAt    string `json:"created_at"`
}

type CreateStockMovementInput struct {
	ProductID    int64  `json:"product_id"`
	MovementType string `json:"movement_type"`
	Quantity     int    `json:"quantity"`
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func getByID(
	ctx context.Context,
	q queryRower,
	movementID int64,
) (StockMovementListItem, error) {
	var item StockMovementListItem

	err := q.QueryRow(
		ctx,
		`
		SELECT
			sm.movement_id,
			sm.product_id,
			p.tenant_id,
			t.tenant_name,
			p.sku,
			p.product_name,
			sm.movement_type,
			sm.quantity,
			sm.stock_before,
			sm.stock_after,
			sm.created_at::text
		FROM stock_movements sm
		JOIN products p
			ON p.product_id = sm.product_id
		JOIN tenants t
			ON t.tenant_id = p.tenant_id
		WHERE sm.movement_id = $1;
		`,
		movementID,
	).Scan(
		&item.MovementID,
		&item.ProductID,
		&item.TenantID,
		&item.TenantName,
		&item.SKU,
		&item.ProductName,
		&item.MovementType,
		&item.Quantity,
		&item.StockBefore,
		&item.StockAfter,
		&item.CreatedAt,
	)
	if err != nil {
		return StockMovementListItem{}, err
	}

	return item, nil
}

func List(
	ctx context.Context,
	db *pgxpool.Pool,
) ([]StockMovementListItem, error) {
	rows, err := db.Query(
		ctx,
		`
		SELECT
			sm.movement_id,
			sm.product_id,
			p.tenant_id,
			t.tenant_name,
			p.sku,
			p.product_name,
			sm.movement_type,
			sm.quantity,
			sm.stock_before,
			sm.stock_after,
			sm.created_at::text
		FROM stock_movements sm
		JOIN products p
			ON p.product_id = sm.product_id
		JOIN tenants t
			ON t.tenant_id = p.tenant_id
		ORDER BY sm.movement_id DESC;
		`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	movements := make([]StockMovementListItem, 0)

	for rows.Next() {
		var item StockMovementListItem

		if err := rows.Scan(
			&item.MovementID,
			&item.ProductID,
			&item.TenantID,
			&item.TenantName,
			&item.SKU,
			&item.ProductName,
			&item.MovementType,
			&item.Quantity,
			&item.StockBefore,
			&item.StockAfter,
			&item.CreatedAt,
		); err != nil {
			return nil, err
		}

		movements = append(movements, item)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return movements, nil
}

// Create records a stock movement and updates products.actual_stock atomically
// under a READ COMMITTED transaction anchored by SELECT ... FOR UPDATE on products.
// Under Model B, only reservations with status = 'RESERVED' reduce available stock.
func Create(
	ctx context.Context,
	db *pgxpool.Pool,
	input CreateStockMovementInput,
) (StockMovementListItem, error) {
	if input.ProductID <= 0 {
		return StockMovementListItem{}, ErrInvalidProductID
	}
	if input.Quantity <= 0 {
		return StockMovementListItem{}, ErrInvalidQuantity
	}
	if input.MovementType != "IN" && input.MovementType != "OUT" {
		return StockMovementListItem{}, ErrInvalidMovementType
	}

	tx, err := database.BeginReadCommitted(ctx, db)
	if err != nil {
		return StockMovementListItem{}, err
	}
	defer database.Rollback(ctx, tx)

	// Step 1: Acquire the common product row lock before reading reservations.
	var actualStock int
	err = tx.QueryRow(
		ctx,
		`
		SELECT actual_stock
		FROM products
		WHERE product_id = $1
		FOR UPDATE;
		`,
		input.ProductID,
	).Scan(&actualStock)
	if err != nil {
		return StockMovementListItem{}, err
	}

	stockBefore := actualStock
	var stockAfter int

	switch input.MovementType {
	case "IN":
		if input.Quantity > math.MaxInt32-stockBefore {
			return StockMovementListItem{}, ErrStockOverflow
		}
		stockAfter = stockBefore + input.Quantity

	case "OUT":
		// Step 2: Separate SQL read of active RESERVED holds after acquiring the lock.
		var reservedStock int
		err = tx.QueryRow(
			ctx,
			`
			SELECT COALESCE(SUM(reserved_qty), 0)
			FROM reservations
			WHERE product_id = $1
			  AND status = 'RESERVED';
			`,
			input.ProductID,
		).Scan(&reservedStock)
		if err != nil {
			return StockMovementListItem{}, err
		}

		if reservedStock < 0 || reservedStock > stockBefore {
			return StockMovementListItem{}, ErrInventoryInconsistent
		}

		availableStock := stockBefore - reservedStock
		if input.Quantity > availableStock {
			return StockMovementListItem{}, ErrInsufficientStock
		}

		stockAfter = stockBefore - input.Quantity
	default:
		return StockMovementListItem{}, ErrInvalidMovementType
	}

	// Step 3: Execute related writes within the same transaction.
	_, err = tx.Exec(
		ctx,
		`
		UPDATE products
		SET actual_stock = $1
		WHERE product_id = $2;
		`,
		stockAfter,
		input.ProductID,
	)
	if err != nil {
		return StockMovementListItem{}, err
	}

	var movementID int64
	err = tx.QueryRow(
		ctx,
		`
		INSERT INTO stock_movements (
			product_id,
			movement_type,
			quantity,
			stock_before,
			stock_after
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING movement_id;
		`,
		input.ProductID,
		input.MovementType,
		input.Quantity,
		stockBefore,
		stockAfter,
	).Scan(&movementID)
	if err != nil {
		return StockMovementListItem{}, err
	}

	// Step 4: Read response object inside the same transaction before committing.
	created, err := getByID(ctx, tx, movementID)
	if err != nil {
		return StockMovementListItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return StockMovementListItem{}, err
	}

	return created, nil
}

func GetByID(
	ctx context.Context,
	db *pgxpool.Pool,
	movementID int64,
) (StockMovementListItem, error) {
	return getByID(ctx, db, movementID)
}
