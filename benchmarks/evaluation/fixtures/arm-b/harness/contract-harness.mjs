import fs from 'node:fs';
import path from 'node:path';
import { OPENAPI_PATH, SDK_DIR, canonicalJSON, sha256, dumpLiveOpenAPI, resolveSchema,
  generateSDKFiles, writeSDK } from '../scripts/generate.mjs';

function checkCompatibilityInvariants(spec) {
  const errors = [];
  const tasksPath = spec.paths?.['/tenants/{tenantId}/tasks'];
  if (!tasksPath?.get) {
    errors.push('Missing required operation: GET /tenants/{tenantId}/tasks');
  } else {
    const op = tasksPath.get;
    const hasBearer = Array.isArray(op.security) && op.security.some((s) => Object.hasOwn(s, 'bearerAuth'));
    if (!hasBearer || spec.components?.securitySchemes?.bearerAuth?.scheme !== 'bearer') {
      errors.push('Operation GET /tenants/{tenantId}/tasks must require bearerAuth security scheme');
    }
    const respSchemaRaw = op.responses?.['200']?.content?.['application/json']?.schema;
    if (!respSchemaRaw) {
      errors.push('Operation GET /tenants/{tenantId}/tasks must define 200 application/json schema');
    } else {
      const respSchema = resolveSchema(respSchemaRaw, spec);
      const props = respSchema.properties ?? {};
      if (!props.tenantId || !props.items) {
        errors.push('GET /tenants/{tenantId}/tasks 200 schema must include tenantId and items');
      } else {
        const itemsSchema = resolveSchema(props.items, spec);
        const itemSchema = itemsSchema.items ? resolveSchema(itemsSchema.items, spec) : {};
        if (!itemSchema.properties?.id || !itemSchema.properties?.title) {
          errors.push('GET /tenants/{tenantId}/tasks items element must include id and title fields');
        }
      }
    }
  }
  return errors;
}

function main() {
  const args = new Set(process.argv.slice(2));
  const writeMode = args.has('--write');
  const checkMode = args.has('--check') || !writeMode;

  const liveSpec = dumpLiveOpenAPI();
  const liveText = canonicalJSON(liveSpec);

  if (writeMode) {
    writeSDK(liveSpec);
    return;
  }

  if (checkMode) {
    const failures = [];
    if (!fs.existsSync(OPENAPI_PATH)) {
      failures.push(`Missing committed OpenAPI file: ${OPENAPI_PATH}`);
    } else {
      const committedText = fs.readFileSync(OPENAPI_PATH, 'utf8');
      if (committedText !== liveText) {
        failures.push(
          `OpenAPI contract drift detected between live Go code and contracts/openapi.json (live=${sha256(liveText).slice(0, 12)}, committed=${sha256(committedText).slice(0, 12)}). Run: node harness/contract-harness.mjs --write`,
        );
      }
    }

    const expectedSDK = generateSDKFiles(liveSpec);
    for (const [name, expected] of Object.entries(expectedSDK)) {
      const target = path.join(SDK_DIR, name);
      if (!fs.existsSync(target)) {
        failures.push(`Missing generated SDK file frontend/src/gen/sdk/${name}. Run: node harness/contract-harness.mjs --write`);
        continue;
      }
      const actual = fs.readFileSync(target, 'utf8');
      if (actual !== expected) {
        failures.push(`SDK drift detected in frontend/src/gen/sdk/${name}. Run: node harness/contract-harness.mjs --write`);
      }
    }

    const compatErrors = checkCompatibilityInvariants(liveSpec);
    failures.push(...compatErrors);

    if (failures.length > 0) {
      console.error(JSON.stringify({ mode: 'check', status: 'FAIL', failures }, null, 2));
      console.error('Repair guidance: see AGENTS.md and docs/repair-guide.md.');
      process.exit(1);
    }

    console.log(
      JSON.stringify({
        mode: 'check',
        status: 'PASS',
        openapiSha256: sha256(liveText),
        checkedFiles: Object.keys(expectedSDK).sort(),
      }),
    );
  }
}

main();
