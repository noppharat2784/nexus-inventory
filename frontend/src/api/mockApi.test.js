import assert from 'node:assert/strict'
import { setTimeout } from 'node:timers'
import { test } from 'node:test'

import { inventoryApi } from './mockApi.js'

const MAX_STOCK = 2147483647
const productInput = {
  tenant_id: '1',
  sku: 'G02-PRODUCT',
  product_name: 'Test Product',
  price: '1.00',
}

// Keep the mock asynchronous without waiting for the UI delay in Node.
globalThis.window = { setTimeout: (callback) => setTimeout(callback, 0) }

test('mock Product Create validates opening stock before inserting a row', async () => {
  const before = await inventoryApi.listProducts()
  for (const actual_stock of [-1, 1.5, MAX_STOCK + 1, NaN, Infinity, -Infinity, '', null]) {
    await assert.rejects(
      inventoryApi.createProduct({ ...productInput, actual_stock }),
      { status: 400, code: 'INVALID_ACTUAL_STOCK' },
    )
  }
  assert.deepEqual(await inventoryApi.listProducts(), before)

  for (const [index, actual_stock] of [0, '10', MAX_STOCK].entries()) {
    const { data } = await inventoryApi.createProduct({
      ...productInput,
      sku: `${productInput.sku}-${index}`,
      actual_stock,
    })
    assert.equal(data.actual_stock, Number(actual_stock))
  }
  assert.equal((await inventoryApi.listProducts()).data.length, before.data.length + 3)
})

test('mock Stock IN prevents overflow without changing stock or the movement ledger', async () => {
  const { data: product } = await inventoryApi.createProduct({
    ...productInput, sku: 'G02-MOVEMENTS', actual_stock: 10,
  })
  const beforeProducts = await inventoryApi.listProducts()
  const beforeMovements = await inventoryApi.listStockMovements()
  const move = (movement_type, quantity) => inventoryApi.createStockMovement({
    product_id: product.product_id, movement_type, quantity,
  })

  await assert.rejects(move('IN', MAX_STOCK), { status: 400 })
  assert.deepEqual(await inventoryApi.listProducts(), beforeProducts)
  assert.deepEqual(await inventoryApi.listStockMovements(), beforeMovements)

  const expected = [
    { movement_type: 'IN', quantity: 3, stock_before: 10, stock_after: 13 },
    { movement_type: 'OUT', quantity: 3, stock_before: 13, stock_after: 10 },
    { movement_type: 'IN', quantity: MAX_STOCK - 10, stock_before: 10, stock_after: MAX_STOCK },
  ]
  for (const { movement_type, quantity } of expected) {
    await move(movement_type, quantity)
  }
  const { data: movements } = await inventoryApi.listStockMovements()
  const newMovements = movements.filter((item) => item.product_id === product.product_id).reverse()
  assert.deepEqual(newMovements.map(({ movement_type, quantity, stock_before, stock_after }) => ({
    movement_type, quantity, stock_before, stock_after,
  })), expected)
  const { data: products } = await inventoryApi.listProducts()
  assert.equal(products.find((item) => item.product_id === product.product_id).actual_stock, MAX_STOCK)
})
