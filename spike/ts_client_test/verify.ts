import assert from 'node:assert/strict';
import { createClient } from '@hey-api/client-fetch';
import { healthGet, meGet, ordersCreate } from './src/gen/sdk.gen.ts';

const baseUrl = process.env.GOORT_BASE_URL;
if (!baseUrl) {
  throw new Error('GOORT_BASE_URL is required');
}

const TENANT_ALPHA = '11111111-1111-4111-8111-111111111111';
const PRODUCT_ID = '44444444-4444-4444-8444-444444444444';
const IDEMPOTENCY_KEY = '33333333-3333-4333-8333-333333333333';
const AUTH_TOKEN = 'Bearer valid-alpha-orders-create';
const BIG_INT64 = '9007199254740993'; // > Number.MAX_SAFE_INTEGER (9007199254740991)

const client = createClient({ baseUrl });

async function main() {
  // 1. PublicGet: /api/health
  const healthRes = await healthGet({ client });
  assert.equal(healthRes.response.status, 200, `healthGet failed: ${healthRes.response.status} ${JSON.stringify(healthRes.error)}`);
  assert.deepEqual(healthRes.data, { status: 'ok' });

  // 2. AuthGet: /api/me
  const meRes = await meGet({
    client,
    headers: { Authorization: AUTH_TOKEN },
  });
  assert.equal(meRes.response.status, 200);
  assert.deepEqual(meRes.data, { subject: 'user-alpha' });

  // 3. TenantPost: int64 > MAX_SAFE_INTEGER + omitzero omitted
  const orderRes = await ordersCreate({
    client,
    path: { tenantId: TENANT_ALPHA },
    headers: {
      Authorization: AUTH_TOKEN,
      'Idempotency-Key': IDEMPOTENCY_KEY,
    },
    body: {
      productId: PRODUCT_ID,
      quantity: 2,
      amountMicros: BIG_INT64,
      contactEmail: 'buyer@example.test',
    },
  });
  assert.equal(orderRes.response.status, 201, `expected 201, got ${orderRes.response.status}: ${JSON.stringify(orderRes.error)}`);
  assert.equal(orderRes.data?.amountMicros, BIG_INT64);
  assert.equal('note' in (orderRes.data ?? {}), false, 'omitzero note should be omitted');
  assert.equal(orderRes.data?.status, 'CREATED');

  // 4. TenantPost: note = null
  const nullNoteRes = await ordersCreate({
    client,
    path: { tenantId: TENANT_ALPHA },
    headers: {
      Authorization: AUTH_TOKEN,
      'Idempotency-Key': IDEMPOTENCY_KEY,
    },
    body: {
      productId: PRODUCT_ID,
      quantity: 1,
      amountMicros: '100',
      note: null,
      contactEmail: 'buyer@example.test',
    },
  });
  assert.equal(nullNoteRes.response.status, 201);
  assert.equal('note' in (nullNoteRes.data ?? {}), false, 'null omitzero note should be omitted');

  // 5. Declared error: ORDER_OUT_OF_STOCK (409)
  const conflictRes = await ordersCreate({
    client,
    path: { tenantId: TENANT_ALPHA },
    headers: {
      Authorization: AUTH_TOKEN,
      'Idempotency-Key': IDEMPOTENCY_KEY,
    },
    body: {
      productId: PRODUCT_ID,
      quantity: 1,
      amountMicros: '100',
      note: 'trigger:out_of_stock',
      contactEmail: 'buyer@example.test',
    },
  });
  assert.equal(conflictRes.response.status, 409);
  assert.equal(conflictRes.error?.code, 'ORDER_OUT_OF_STOCK');
  assert.equal(conflictRes.error?.status, 409);

  // 6. Masked unknown internal error (500)
  const err500Res = await ordersCreate({
    client,
    path: { tenantId: TENANT_ALPHA },
    headers: {
      Authorization: AUTH_TOKEN,
      'Idempotency-Key': IDEMPOTENCY_KEY,
    },
    body: {
      productId: PRODUCT_ID,
      quantity: 1,
      amountMicros: '100',
      note: 'trigger:error:TS_SECRET_LEAK_CHECK',
      contactEmail: 'buyer@example.test',
    },
  });
  assert.equal(err500Res.response.status, 500);
  assert.equal(JSON.stringify(err500Res.error).includes('TS_SECRET_LEAK_CHECK'), false);

  console.log('TS_E2E_PASS: all 6 assertions succeeded');
}

main().catch((err) => {
  console.error('TS_E2E_FAIL:', err);
  process.exit(1);
});
