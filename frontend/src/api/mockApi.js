const wait = (value, delay = 180) =>
  new Promise((resolve) => window.setTimeout(() => resolve(structuredClone(value)), delay))

const fail = (code, message, status = 400) => {
  const error = new Error(message)
  error.code = code
  error.status = status
  throw error
}

const VALID_STATUSES = ['RESERVED', 'COMMITTED', 'RELEASED']
const MAX_STOCK = 2147483647

let tenants = [
  { tenant_id: 1, tenant_name: 'Nexus Store' },
  { tenant_id: 2, tenant_name: 'Game Store' },
]

let products = [
  {
    product_id: 101,
    tenant_id: 1,
    sku: 'KB001',
    product_name: 'Keyboard',
    price: 990,
    actual_stock: 10,
  },
  {
    product_id: 102,
    tenant_id: 1,
    sku: 'MS001',
    product_name: 'Mouse',
    price: 490,
    actual_stock: 20,
  },
  {
    product_id: 103,
    tenant_id: 2,
    sku: 'CT001',
    product_name: 'Controller',
    price: 1590,
    actual_stock: 5,
  },
]

let reservations = [
  { reservation_id: 1001, product_id: 101, reserved_qty: 2, status: 'RESERVED' },
  { reservation_id: 1002, product_id: 101, reserved_qty: 1, status: 'RESERVED' },
  { reservation_id: 1003, product_id: 103, reserved_qty: 2, status: 'COMMITTED' },
]

// Matches sql/002_seed.sql under Model B: CT001 received 7, then 2 committed OUT -> 5.
let stockMovements = [
  {
    movement_id: 4,
    product_id: 103,
    movement_type: 'OUT',
    quantity: 2,
    stock_before: 7,
    stock_after: 5,
    created_at: new Date().toISOString(),
  },
  {
    movement_id: 3,
    product_id: 103,
    movement_type: 'IN',
    quantity: 7,
    stock_before: 0,
    stock_after: 7,
    created_at: new Date().toISOString(),
  },
  {
    movement_id: 2,
    product_id: 102,
    movement_type: 'IN',
    quantity: 20,
    stock_before: 0,
    stock_after: 20,
    created_at: new Date().toISOString(),
  },
  {
    movement_id: 1,
    product_id: 101,
    movement_type: 'IN',
    quantity: 10,
    stock_before: 0,
    stock_after: 10,
    created_at: new Date().toISOString(),
  },
]

const nextId = (records, key, fallback) =>
  records.length === 0 ? fallback : Math.max(...records.map((record) => record[key])) + 1

const reservedQtyForProduct = (productId, excludeReservationId = null) =>
  reservations
    .filter(
      (reservation) =>
        reservation.product_id === productId &&
        reservation.status === 'RESERVED' &&
        reservation.reservation_id !== excludeReservationId,
    )
    .reduce((sum, reservation) => sum + reservation.reserved_qty, 0)

const joinedProducts = () =>
  products.map((product) => ({
    ...product,
    tenant_name: tenants.find((tenant) => tenant.tenant_id === product.tenant_id)?.tenant_name ?? 'Unknown',
  }))

const joinedReservations = () =>
  reservations.map((reservation) => {
    const product = products.find((item) => item.product_id === reservation.product_id)
    const tenant = tenants.find((item) => item.tenant_id === product?.tenant_id)

    return {
      ...reservation,
      sku: product?.sku ?? 'Unknown',
      product_name: product?.product_name ?? 'Unknown',
      tenant_id: tenant?.tenant_id ?? null,
      tenant_name: tenant?.tenant_name ?? 'Unknown',
    }
  })

const joinedStockMovements = () =>
  stockMovements.map((movement) => {
    const product = products.find((item) => item.product_id === movement.product_id)
    const tenant = tenants.find((item) => item.tenant_id === product?.tenant_id)

    return {
      ...movement,
      product_name: product?.product_name ?? 'Unknown',
      sku: product?.sku ?? 'Unknown',
      tenant_id: tenant?.tenant_id ?? null,
      tenant_name: tenant?.tenant_name ?? 'Unknown',
    }
  })

const validateProductSku = (tenantId, skuValue, productId) => {
  const sku = skuValue.trim().toUpperCase()
  const duplicate = products.some(
    (product) =>
      product.product_id !== productId &&
      product.tenant_id === Number(tenantId) &&
      product.sku.toUpperCase() === sku,
  )

  if (duplicate) {
    fail('PRODUCT_SKU_CONFLICT', 'This SKU already exists for the selected tenant.', 409)
  }
}

export const inventoryApi = {
  async listTenants() {
    return wait({ data: tenants })
  },

  async listProducts() {
    return wait({ data: joinedProducts() })
  },

  async listReservations() {
    return wait({ data: joinedReservations() })
  },

  async listStockMovements() {
    return wait({ data: joinedStockMovements() })
  },

  async createTenant(values) {
    const tenant = {
      tenant_id: nextId(tenants, 'tenant_id', 1),
      tenant_name: values.tenant_name.trim(),
    }
    tenants = [...tenants, tenant]
    return wait({ data: tenant })
  },

  async updateTenant(tenantId, values) {
    const existing = tenants.find((tenant) => tenant.tenant_id === tenantId)
    if (!existing) fail('TENANT_NOT_FOUND', 'Tenant not found.', 404)

    tenants = tenants.map((tenant) =>
      tenant.tenant_id === tenantId
        ? { ...tenant, tenant_name: values.tenant_name.trim() }
        : tenant,
    )
    return wait({ data: tenants.find((tenant) => tenant.tenant_id === tenantId) })
  },

  async deleteTenant(tenantId) {
    const existing = tenants.find((tenant) => tenant.tenant_id === tenantId)
    if (!existing) fail('TENANT_NOT_FOUND', 'Tenant not found.', 404)

    if (products.some((product) => product.tenant_id === tenantId)) {
      fail('TENANT_HAS_PRODUCTS', 'Remove this tenant’s products before deleting the tenant.', 409)
    }
    tenants = tenants.filter((tenant) => tenant.tenant_id !== tenantId)
    return wait({ data: null })
  },

  async createProduct(values) {
    const openingStock = values.actual_stock
    const actualStock =
      typeof openingStock === 'number' || (typeof openingStock === 'string' && openingStock.trim())
        ? Number(openingStock)
        : NaN
    if (!Number.isInteger(actualStock) || actualStock < 0 || actualStock > MAX_STOCK) {
      fail('INVALID_ACTUAL_STOCK', 'actual_stock must be an integer between 0 and 2147483647', 400)
    }

    const tenantId = Number(values.tenant_id)
    if (!tenants.some((tenant) => tenant.tenant_id === tenantId)) {
      fail('TENANT_NOT_FOUND', 'tenant not found', 404)
    }
    validateProductSku(tenantId, values.sku)
    const product = {
      product_id: nextId(products, 'product_id', 101),
      tenant_id: tenantId,
      sku: values.sku.trim().toUpperCase(),
      product_name: values.product_name.trim(),
      price: Number(values.price),
      actual_stock: actualStock,
    }
    products = [...products, product]
    return wait({ data: joinedProducts().find((item) => item.product_id === product.product_id) })
  },

  async updateProduct(productId, values) {
    const existing = products.find((product) => product.product_id === productId)
    if (!existing) fail('PRODUCT_NOT_FOUND', 'product not found', 404)

    if (Object.prototype.hasOwnProperty.call(values, 'tenant_id')) {
      if (values.tenant_id === null) fail('INVALID_TENANT_ID', 'invalid tenant_id', 400)
      if (Number(values.tenant_id) !== existing.tenant_id) {
        fail('TENANT_IMMUTABLE', 'product tenant_id cannot be reassigned', 409)
      }
    }
    if (Object.prototype.hasOwnProperty.call(values, 'actual_stock')) {
      if (values.actual_stock === null) fail('INVALID_ACTUAL_STOCK', 'invalid actual_stock', 400)
      if (Number(values.actual_stock) !== existing.actual_stock) {
        fail('ACTUAL_STOCK_PROTECTED', 'product actual_stock cannot be modified directly', 409)
      }
    }

    validateProductSku(existing.tenant_id, values.sku, productId)
    products = products.map((product) =>
      product.product_id === productId
        ? {
            ...product,
            sku: values.sku.trim().toUpperCase(),
            product_name: values.product_name.trim(),
            price: Number(values.price),
          }
        : product,
    )
    return wait({ data: joinedProducts().find((item) => item.product_id === productId) })
  },

  async deleteProduct(productId) {
    const existing = products.find((product) => product.product_id === productId)
    if (!existing) fail('PRODUCT_NOT_FOUND', 'product not found', 404)

    if (
      reservations.some((reservation) => reservation.product_id === productId) ||
      stockMovements.some((movement) => movement.product_id === productId)
    ) {
      fail('PRODUCT_REFERENCED', 'cannot delete product while reservations or stock movements still reference it', 409)
    }
    products = products.filter((product) => product.product_id !== productId)
    return wait({ data: null })
  },

  async createReservation(values) {
    const productId = Number(values.product_id)
    const reservedQty = Number(values.reserved_qty)
    const status = String(values.status ?? '').trim().toUpperCase()

    if (!Number.isInteger(productId) || productId <= 0) fail('INVALID_PRODUCT_ID', 'invalid product_id', 400)
    if (!Number.isInteger(reservedQty) || reservedQty <= 0) fail('INVALID_QTY', 'reserved_qty must be > 0', 400)
    if (!status) fail('MISSING_STATUS', 'reservation status is required', 400)
    if (!VALID_STATUSES.includes(status)) fail('INVALID_STATUS', 'invalid reservation status', 400)
    if (status !== 'RESERVED') fail('INVALID_INITIAL_STATUS', 'reservation must be created with RESERVED status', 409)

    const product = products.find((item) => item.product_id === productId)
    if (!product) fail('PRODUCT_NOT_FOUND', 'resource not found', 404)

    const available = product.actual_stock - reservedQtyForProduct(productId)
    if (reservedQty > available) {
      fail('INSUFFICIENT_STOCK', 'reserved quantity exceeds available stock', 409)
    }

    const reservation = {
      reservation_id: nextId(reservations, 'reservation_id', 1001),
      product_id: productId,
      reserved_qty: reservedQty,
      status: 'RESERVED',
    }
    reservations = [...reservations, reservation]
    return wait({ data: joinedReservations().find((item) => item.reservation_id === reservation.reservation_id) })
  },

  async updateReservation(reservationId, values) {
    const existing = reservations.find((item) => item.reservation_id === reservationId)
    if (!existing) fail('RESERVATION_NOT_FOUND', 'resource not found', 404)

    const productId = Number(values.product_id)
    const reservedQty = Number(values.reserved_qty)
    const status = String(values.status ?? '').trim().toUpperCase()

    if (!Number.isInteger(productId) || productId <= 0) fail('INVALID_PRODUCT_ID', 'invalid product_id', 400)
    if (!Number.isInteger(reservedQty) || reservedQty <= 0) fail('INVALID_QTY', 'reserved_qty must be > 0', 400)
    if (!status) fail('MISSING_STATUS', 'reservation status is required', 400)
    if (!VALID_STATUSES.includes(status)) fail('INVALID_STATUS', 'invalid reservation status', 400)
    if (productId !== existing.product_id) fail('PRODUCT_REASSIGNMENT', 'reservation product_id cannot be reassigned', 409)

    if (existing.status === 'COMMITTED') {
      if (status === 'COMMITTED') fail('ALREADY_COMMITTED', 'reservation is already committed', 409)
      fail('INVALID_TRANSITION', 'invalid reservation status transition', 409)
    }
    if (existing.status === 'RELEASED') {
      fail('INVALID_TRANSITION', 'invalid reservation status transition', 409)
    }

    const product = products.find((item) => item.product_id === existing.product_id)
    if (!product) fail('PRODUCT_NOT_FOUND', 'resource not found', 404)

    const otherReserved = reservedQtyForProduct(existing.product_id, reservationId)

    if (status === 'RESERVED') {
      const available = product.actual_stock - otherReserved
      if (reservedQty > available) {
        fail('INSUFFICIENT_STOCK', 'reserved quantity exceeds available stock', 409)
      }
      reservations = reservations.map((item) =>
        item.reservation_id === reservationId
          ? { ...item, reserved_qty: reservedQty }
          : item,
      )
    } else {
      if (reservedQty !== existing.reserved_qty) {
        fail('QTY_CHANGE_TERMINAL', 'cannot change reserved_qty when transitioning to a terminal status', 409)
      }
      if (status === 'COMMITTED') {
        if (otherReserved > product.actual_stock || product.actual_stock - otherReserved < existing.reserved_qty) {
          fail('INCONSISTENT_INVENTORY', 'inventory state is inconsistent', 409)
        }
        const stockBefore = product.actual_stock
        const stockAfter = stockBefore - existing.reserved_qty
        products = products.map((item) =>
          item.product_id === product.product_id
            ? { ...item, actual_stock: stockAfter }
            : item,
        )
        const movement = {
          movement_id: nextId(stockMovements, 'movement_id', 1),
          product_id: product.product_id,
          movement_type: 'OUT',
          quantity: existing.reserved_qty,
          stock_before: stockBefore,
          stock_after: stockAfter,
          created_at: new Date().toISOString(),
        }
        stockMovements = [movement, ...stockMovements]
      }
      reservations = reservations.map((item) =>
        item.reservation_id === reservationId
          ? { ...item, status }
          : item,
      )
    }

    return wait({
      data: joinedReservations().find((item) => item.reservation_id === reservationId),
    })
  },

  async deleteReservation(reservationId) {
    const existing = reservations.find((item) => item.reservation_id === reservationId)
    if (!existing) fail('RESERVATION_NOT_FOUND', 'resource not found', 404)
    if (existing.status !== 'RELEASED') {
      fail('DELETE_NON_RELEASED', 'only RELEASED reservations can be deleted', 409)
    }

    reservations = reservations.filter(
      (reservation) => reservation.reservation_id !== reservationId,
    )
    return wait({ data: null })
  },

  async createStockMovement(values) {
    const productId = Number(values.product_id)
    const quantity = Number(values.quantity)
    const movementType = String(values.movement_type ?? '').trim().toUpperCase()
    const product = products.find((item) => item.product_id === productId)

    if (!Number.isInteger(productId) || productId <= 0) {
      fail('INVALID_PRODUCT_ID', 'product_id must be > 0', 400)
    }
    if (!Number.isInteger(quantity) || quantity <= 0) {
      fail('INVALID_QUANTITY', 'quantity must be > 0', 400)
    }
    if (!['IN', 'OUT'].includes(movementType)) {
      fail('INVALID_MOVEMENT_TYPE', 'movement_type must be IN or OUT', 400)
    }
    if (!product) {
      fail('PRODUCT_NOT_FOUND', 'product not found', 404)
    }

    const stockBefore = product.actual_stock
    let stockAfter = stockBefore

    if (movementType === 'IN') {
      if (quantity > MAX_STOCK - stockBefore) {
        fail('STOCK_OVERFLOW', 'stock in would exceed the maximum actual_stock', 400)
      }
      stockAfter = stockBefore + quantity
    } else {
      const reserved = reservedQtyForProduct(productId)
      const available = stockBefore - reserved
      if (quantity > available) {
        fail('INSUFFICIENT_STOCK', 'stock out exceeds available stock', 409)
      }
      stockAfter = stockBefore - quantity
    }

    products = products.map((item) =>
      item.product_id === productId
        ? { ...item, actual_stock: stockAfter }
        : item,
    )

    const movement = {
      movement_id: nextId(stockMovements, 'movement_id', 1),
      product_id: productId,
      movement_type: movementType,
      quantity,
      stock_before: stockBefore,
      stock_after: stockAfter,
      created_at: new Date().toISOString(),
    }

    stockMovements = [movement, ...stockMovements]
    return wait({ data: joinedStockMovements()[0] })
  },
}
