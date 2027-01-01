-- Fresh-install seed data consistent with Model B:
--   actual_stock reflects stock AFTER COMMITTED reservations have been deducted.
--   reserved_stock = SUM(reserved_qty) WHERE status = 'RESERVED'.
--   available_stock = actual_stock - reserved_stock.
--   Every seeded actual_stock reconciles with Stock_Movements.
--
-- DO NOT run this script against an existing database.

INSERT INTO Tenants (tenant_name)
VALUES
    ('Nexus Store'),
    ('Game Store');

INSERT INTO Products (
    tenant_id,
    sku,
    product_name,
    price,
    actual_stock
)
VALUES
(
    (SELECT tenant_id FROM Tenants WHERE tenant_name = 'Nexus Store' LIMIT 1),
    'KB001',
    'Keyboard',
    990.00,
    10
),
(
    (SELECT tenant_id FROM Tenants WHERE tenant_name = 'Nexus Store' LIMIT 1),
    'MS001',
    'Mouse',
    490.00,
    20
),
(
    (SELECT tenant_id FROM Tenants WHERE tenant_name = 'Game Store' LIMIT 1),
    'CT001',
    'Controller',
    1590.00,
    5
);

-- KB001: IN 10 (0 -> 10), RESERVED 2 + 1 = 3, available = 7
-- MS001: IN 20 (0 -> 20), RESERVED 0, available = 20
-- CT001: IN 7 (0 -> 7), OUT 2 (7 -> 5) from COMMITTED reservation, RESERVED 0, available = 5
INSERT INTO Stock_Movements (
    product_id,
    movement_type,
    quantity,
    stock_before,
    stock_after
)
VALUES
(
    (SELECT product_id FROM Products WHERE sku = 'KB001' LIMIT 1),
    'IN',
    10,
    0,
    10
),
(
    (SELECT product_id FROM Products WHERE sku = 'MS001' LIMIT 1),
    'IN',
    20,
    0,
    20
),
(
    (SELECT product_id FROM Products WHERE sku = 'CT001' LIMIT 1),
    'IN',
    7,
    0,
    7
),
(
    (SELECT product_id FROM Products WHERE sku = 'CT001' LIMIT 1),
    'OUT',
    2,
    7,
    5
);

INSERT INTO Reservations (
    product_id,
    reserved_qty,
    status
)
VALUES
(
    (SELECT product_id FROM Products WHERE sku = 'KB001' LIMIT 1),
    2,
    'RESERVED'
),
(
    (SELECT product_id FROM Products WHERE sku = 'KB001' LIMIT 1),
    1,
    'RESERVED'
),
(
    (SELECT product_id FROM Products WHERE sku = 'CT001' LIMIT 1),
    2,
    'COMMITTED'
);
