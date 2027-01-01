package product

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/noppharat2784/nexus-crud/internal/database"
)

var (
	ErrTenantImmutable      = errors.New("product tenant_id cannot be reassigned")
	ErrActualStockProtected = errors.New("product actual_stock cannot be modified directly")
)

type ProductListItem struct {
	ProductID   int64   `json:"product_id"`
	TenantID    int64   `json:"tenant_id"`
	TenantName  string  `json:"tenant_name"`
	SKU         string  `json:"sku"`
	ProductName string  `json:"product_name"`
	Price       float64 `json:"price"`
	ActualStock int     `json:"actual_stock"`
}

// CreateProductInput represents the JSON payload required to create a Product.
// product_id is omitted because PostgreSQL generates it.
type CreateProductInput struct {
	TenantID    int64   `json:"tenant_id"`
	SKU         string  `json:"sku"`
	ProductName string  `json:"product_name"`
	Price       float64 `json:"price"`
	ActualStock int     `json:"actual_stock"`
}

// OptionalInt64 distinguishes omitted JSON fields from explicit null and explicit integers.
type OptionalInt64 struct {
	Set   bool
	Valid bool
	Value int64
}

func (o *OptionalInt64) UnmarshalJSON(data []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Valid = false
		o.Value = 0
		return nil
	}
	var v int64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Valid = true
	o.Value = v
	return nil
}

// OptionalInt distinguishes omitted JSON fields from explicit null and explicit integers.
type OptionalInt struct {
	Set   bool
	Valid bool
	Value int
}

func (o *OptionalInt) UnmarshalJSON(data []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Valid = false
		o.Value = 0
		return nil
	}
	var v int
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Valid = true
	o.Value = v
	return nil
}

// UpdateProductInput allows metadata-only updates (sku, product_name, price).
// Protected fields tenant_id and actual_stock are optional for backward compatibility;
// when supplied they must match the current locked DB values or the update fails with 409.
type UpdateProductInput struct {
	TenantID    OptionalInt64 `json:"tenant_id"`
	SKU         string        `json:"sku"`
	ProductName string        `json:"product_name"`
	Price       float64       `json:"price"`
	ActualStock OptionalInt   `json:"actual_stock"`
}

// CheckProtectedFields compares any supplied protected fields against authoritative values.
func CheckProtectedFields(input UpdateProductInput, currentTenantID int64, currentActualStock int) error {
	if input.TenantID.Set && input.TenantID.Valid && input.TenantID.Value != currentTenantID {
		return ErrTenantImmutable
	}
	if input.ActualStock.Set && input.ActualStock.Valid && input.ActualStock.Value != currentActualStock {
		return ErrActualStockProtected
	}
	return nil
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func getByID(
	ctx context.Context,
	q queryRower,
	productID int64,
) (ProductListItem, error) {
	var p ProductListItem

	err := q.QueryRow(ctx, `
		SELECT
			p.product_id,
			p.tenant_id,
			t.tenant_name,
			p.sku,
			p.product_name,
			p.price,
			p.actual_stock
		FROM products p
		JOIN tenants t
			ON p.tenant_id = t.tenant_id
		WHERE p.product_id = $1;
	`, productID).Scan(
		&p.ProductID,
		&p.TenantID,
		&p.TenantName,
		&p.SKU,
		&p.ProductName,
		&p.Price,
		&p.ActualStock,
	)
	if err != nil {
		return ProductListItem{}, err
	}

	return p, nil
}

func List(ctx context.Context, db *pgxpool.Pool) ([]ProductListItem, error) {
	rows, err := db.Query(ctx, `
	SELECT
		p.product_id,
		p.tenant_id,
		t.tenant_name,
		p.sku,
		p.product_name,
		p.price,
		p.actual_stock
	FROM products p
	JOIN tenants t
		ON p.tenant_id = t.tenant_id
	ORDER BY p.product_id;
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	products := make([]ProductListItem, 0)

	for rows.Next() {
		var p ProductListItem

		err := rows.Scan(
			&p.ProductID,
			&p.TenantID,
			&p.TenantName,
			&p.SKU,
			&p.ProductName,
			&p.Price,
			&p.ActualStock,
		)
		if err != nil {
			return nil, err
		}
		products = append(products, p)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return products, nil
}

func GetByID(
	ctx context.Context,
	db *pgxpool.Pool,
	productID int64,
) (ProductListItem, error) {
	return getByID(ctx, db, productID)
}

// Create inserts a Product with initial stock and reads back the joined representation
// inside the same READ COMMITTED transaction before committing.
func Create(
	ctx context.Context,
	db *pgxpool.Pool,
	input CreateProductInput,
) (ProductListItem, error) {
	tx, err := database.BeginReadCommitted(ctx, db)
	if err != nil {
		return ProductListItem{}, err
	}
	defer database.Rollback(ctx, tx)

	var productID int64

	err = tx.QueryRow(ctx, `
		INSERT INTO products (
			tenant_id,
			sku,
			product_name,
			price,
			actual_stock
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING product_id;
	`,
		input.TenantID,
		input.SKU,
		input.ProductName,
		input.Price,
		input.ActualStock,
	).Scan(&productID)
	if err != nil {
		return ProductListItem{}, err
	}

	created, err := getByID(ctx, tx, productID)
	if err != nil {
		return ProductListItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ProductListItem{}, err
	}

	return created, nil
}

// Update modifies only permitted metadata columns (sku, product_name, price).
// Protected fields tenant_id and actual_stock are checked against the locked row
// inside the transaction and rejected with 409 if they differ from current DB state.
func Update(
	ctx context.Context,
	db *pgxpool.Pool,
	productID int64,
	input UpdateProductInput,
) (ProductListItem, error) {
	tx, err := database.BeginReadCommitted(ctx, db)
	if err != nil {
		return ProductListItem{}, err
	}
	defer database.Rollback(ctx, tx)

	// Step 1: Lock the product row and read authoritative protected values.
	var currentTenantID int64
	var currentActualStock int
	err = tx.QueryRow(ctx, `
		SELECT
			tenant_id,
			actual_stock
		FROM products
		WHERE product_id = $1
		FOR UPDATE;
	`, productID).Scan(&currentTenantID, &currentActualStock)
	if err != nil {
		return ProductListItem{}, err
	}

	// Step 2: Reject attempts to modify protected fields.
	if err := CheckProtectedFields(input, currentTenantID, currentActualStock); err != nil {
		return ProductListItem{}, err
	}

	// Step 3: Update only permitted metadata columns. Never include actual_stock or tenant_id.
	commandTag, err := tx.Exec(ctx, `
		UPDATE products
		SET
			sku = $1,
			product_name = $2,
			price = $3
		WHERE product_id = $4;
	`,
		input.SKU,
		input.ProductName,
		input.Price,
		productID,
	)
	if err != nil {
		return ProductListItem{}, err
	}

	if commandTag.RowsAffected() == 0 {
		return ProductListItem{}, pgx.ErrNoRows
	}

	// Step 4: Retrieve the updated representation inside the same transaction before commit.
	updated, err := getByID(ctx, tx, productID)
	if err != nil {
		return ProductListItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ProductListItem{}, err
	}

	return updated, nil
}

// Delete removes one Product by its primary key.
// Foreign key NO ACTION constraints prevent orphaned reservations or stock movements.
func Delete(
	ctx context.Context,
	db *pgxpool.Pool,
	productID int64,
) error {
	commandTag, err := db.Exec(ctx, `
		DELETE FROM products
		WHERE product_id = $1;
	`, productID)
	if err != nil {
		return err
	}

	if commandTag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}

	return nil
}
