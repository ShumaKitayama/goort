import assert from 'node:assert/strict';
import { pathToFileURL } from 'node:url';

const [arm, server, baseUrl] = process.argv.slice(2);
const path = { tenantId: 'tenant-alpha' };
const auth = () => 'fixture-token-alpha-reader';
const response = await fetch(baseUrl + '/tenants/tenant-alpha/tasks', {
  headers: { Authorization: 'Bearer ' + auth() },
});
assert.equal(response.status, 200);
const wire = await response.json();
const first = { id: 'task-alpha-1', title: 'Verify baseline task list' };
if (server === 'new') first.description = 'Public addition';
assert.deepEqual(wire, { tenantId: path.tenantId, items: [
  first, { id: 'task-alpha-2', title: 'Review tenant isolation checks' },
] });

for (const [client, dir] of [['old', 'sdk'], ['new', 'next']]) {
  const { createApiClient } = await import(pathToFileURL(`compiled/gen/${dir}/index.js`));
  const config = { baseUrl, getBearerToken: auth };
  const result = await createApiClient(config).tasksList({ path });
  assert.equal(result.ok, true, arm + ' ' + client + '_' + server);
  assert.deepEqual(result.data, wire);
  // Exercise the generated decoder, including the new field's type when declared.
  for (const key of client === 'new' ? ['id', 'title', 'description'] : ['id', 'title']) {
    const invalid = structuredClone(wire);
    invalid.items[0][key] = 42;
    const mock = async () => Response.json(invalid);
    const bad = await createApiClient({ ...config, fetch: mock }).tasksList({ path });
    assert.equal(bad.kind, 'decode_error');
  }
  console.log(`T-C ${arm} ${client}_${server} list and malformed fields OK`);
}
