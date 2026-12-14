import { execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ROOT_DIR = path.resolve(__dirname, '..');
const BACKEND_DIR = path.join(ROOT_DIR, 'backend');
const OPENAPI_PATH = path.join(ROOT_DIR, 'contracts', 'openapi.json');
const SDK_DIR = path.join(ROOT_DIR, 'frontend', 'src', 'gen', 'sdk');

function canonicalSort(value) {
  if (Array.isArray(value)) {
    return value.map(canonicalSort);
  }
  if (value && typeof value === 'object') {
    const out = {};
    for (const key of Object.keys(value).sort()) {
      out[key] = canonicalSort(value[key]);
    }
    return out;
  }
  return value;
}

function canonicalJSON(value) {
  return `${JSON.stringify(canonicalSort(value), null, 2)}\n`;
}

function sha256(text) {
  return crypto.createHash('sha256').update(text, 'utf8').digest('hex');
}

function dumpLiveOpenAPI() {
  const raw = execFileSync(
    'go',
    ['run', '-mod=readonly', './cmd/server', '--dump-openapi'],
    {
      cwd: BACKEND_DIR,
      env: { ...process.env, GOWORK: 'off' },
      encoding: 'utf8',
      maxBuffer: 8 * 1024 * 1024,
    },
  );
  return JSON.parse(raw);
}

function toCamelCase(operationId) {
  const parts = String(operationId)
    .split(/[^A-Za-z0-9]+/)
    .filter(Boolean);
  if (parts.length === 0) {
    throw new Error(`Invalid operationId: ${operationId}`);
  }
  return parts
    .map((p, idx) =>
      idx === 0 ? p.charAt(0).toLowerCase() + p.slice(1) : p.charAt(0).toUpperCase() + p.slice(1),
    )
    .join('');
}

function toPascalCase(operationId) {
  const camel = toCamelCase(operationId);
  return camel.charAt(0).toUpperCase() + camel.slice(1);
}

function resolveSchema(schema, spec, seen = new Set()) {
  if (!schema || typeof schema !== 'object') {
    return {};
  }
  if (typeof schema.$ref === 'string') {
    const prefix = '#/components/schemas/';
    if (!schema.$ref.startsWith(prefix)) {
      throw new Error(`Unsupported external $ref: ${schema.$ref}`);
    }
    if (seen.has(schema.$ref)) {
      throw new Error(`Recursive $ref cycle detected: ${schema.$ref}`);
    }
    const name = schema.$ref.slice(prefix.length);
    const resolved = spec.components?.schemas?.[name];
    if (!resolved) {
      throw new Error(`Unresolved $ref: ${schema.$ref}`);
    }
    const next = new Set(seen);
    next.add(schema.$ref);
    return resolveSchema(resolved, spec, next);
  }
  return schema;
}

function schemaToTsType(rawSchema, spec, seen = new Set()) {
  const s = resolveSchema(rawSchema, spec, seen);
  if (Array.isArray(s.type)) {
    const nonNull = s.type.filter((t) => t !== 'null');
    const hasNull = s.type.includes('null');
    const base = nonNull.length === 1 ? schemaToTsType({ ...s, type: nonNull[0] }, spec, seen) : 'unknown';
    return hasNull ? `${base} | null` : base;
  }
  if (s.type === 'string') {
    return 'string';
  }
  if (s.type === 'integer' || s.type === 'number') {
    return 'number';
  }
  if (s.type === 'boolean') {
    return 'boolean';
  }
  if (s.type === 'array') {
    const itemType = s.items ? schemaToTsType(s.items, spec, seen) : 'unknown';
    return `Array<${itemType}>`;
  }
  if (s.type === 'object' || s.properties) {
    const props = s.properties ?? {};
    const req = new Set(Array.isArray(s.required) ? s.required : []);
    const entries = Object.keys(props)
      .sort()
      .map((k) => {
        const opt = req.has(k) ? '' : '?';
        const val = schemaToTsType(props[k], spec, seen);
        return `${JSON.stringify(k)}${opt}: ${val};`;
      });
    return entries.length === 0 ? 'Record<string, unknown>' : `{ ${entries.join(' ')} }`;
  }
  return 'unknown';
}

function schemaToValibotExpr(rawSchema, spec, response = false, seen = new Set()) {
  const s = resolveSchema(rawSchema, spec, seen);
  if (Array.isArray(s.type)) {
    const nonNull = s.type.filter((t) => t !== 'null');
    const hasNull = s.type.includes('null');
    const base = nonNull.length === 1 ? schemaToValibotExpr({ ...s, type: nonNull[0] }, spec, response, seen) : 'v.unknown()';
    return hasNull ? `v.nullable(${base})` : base;
  }
  if (s.type === 'string') {
    const pipes = ['v.string()'];
    if (typeof s.minLength === 'number') {
      pipes.push(`v.minLength(${s.minLength})`);
    }
    if (typeof s.maxLength === 'number') {
      pipes.push(`v.maxLength(${s.maxLength})`);
    }
    return pipes.length === 1 ? pipes[0] : `v.pipe(${pipes.join(', ')})`;
  }
  if (s.type === 'integer') {
    const pipes = ['v.number()', 'v.integer()'];
    if (typeof s.minimum === 'number') {
      pipes.push(`v.minValue(${s.minimum})`);
    }
    if (typeof s.maximum === 'number') {
      pipes.push(`v.maxValue(${s.maximum})`);
    }
    return `v.pipe(${pipes.join(', ')})`;
  }
  if (s.type === 'number') {
    return 'v.number()';
  }
  if (s.type === 'boolean') {
    return 'v.boolean()';
  }
  if (s.type === 'array') {
    const itemExpr = s.items ? schemaToValibotExpr(s.items, spec, response, seen) : 'v.unknown()';
    return `v.array(${itemExpr})`;
  }
  if (s.type === 'object' || s.properties) {
    const props = s.properties ?? {};
    const req = new Set(Array.isArray(s.required) ? s.required : []);
    const entries = Object.keys(props)
      .sort()
      .map((k) => {
        const inner = schemaToValibotExpr(props[k], spec, response, seen);
        const wrapped = req.has(k) ? inner : `v.optional(${inner})`;
        return `${JSON.stringify(k)}: ${wrapped}`;
      });
    // Preserve additive response fields while respecting closed request schemas.
    const ctor = !response && s.additionalProperties === false ? 'v.strictObject' : 'v.looseObject';
    return `${ctor}({ ${entries.join(', ')} })`;
  }
  return 'v.unknown()';
}

function collectOperations(spec) {
  const ops = [];
  const methods = ['get', 'post', 'put', 'patch', 'delete'];
  for (const routePath of Object.keys(spec.paths ?? {}).sort()) {
    const pathItem = spec.paths[routePath] ?? {};
    for (const method of methods) {
      const op = pathItem[method];
      if (!op) {
        continue;
      }
      const operationId = op.operationId || `${method}_${routePath}`;
      const pathParams = (op.parameters ?? []).filter((p) => p.in === 'path');
      const queryParams = (op.parameters ?? []).filter((p) => p.in === 'query');
      const bodySchema = op.requestBody?.content?.['application/json']?.schema ?? null;
      const responses = op.responses ?? {};
      const successStatuses = Object.keys(responses)
        .filter((s) => /^2\d\d$/.test(s))
        .sort();
      const primarySuccess = successStatuses[0] ?? '200';
      const successSchema = responses[primarySuccess]?.content?.['application/json']?.schema ?? null;
      const hasBearer = Array.isArray(op.security) && op.security.some((s) => Object.hasOwn(s, 'bearerAuth'));
      ops.push({
        operationId,
        exportName: toCamelCase(operationId),
        pascalName: toPascalCase(operationId),
        method: method.toUpperCase(),
        path: routePath,
        authMode: hasBearer ? 'bearer' : 'none',
        pathParams,
        queryParams,
        bodySchema,
        successStatuses: successStatuses.map(Number),
        primarySuccess: Number(primarySuccess),
        successSchema,
      });
    }
  }
  return ops;
}

function buildRuntimeTS() {
  return `// Code generated by scripts/generate.mjs. DO NOT EDIT.

import * as v from 'valibot';

export const DEFAULT_MAX_RESPONSE_BYTES = 8 * 1024 * 1024;

export type HarnessFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export interface ApiClientConfig {
  baseUrl: string;
  fetch?: HarnessFetch;
  getBearerToken?: () => string | Promise<string | undefined> | undefined;
  headers?: Record<string, string>;
  maxResponseBytes?: number;
}

export interface CallOptions {
  signal?: AbortSignal;
  headers?: Record<string, string>;
}

export interface ProblemDetails {
  type?: string;
  title?: string;
  status: number;
  detail?: string;
  code?: string;
  errors?: Array<{ message?: string; location?: string; value?: unknown }> | null;
}

export type ApiResult<TData> =
  | { ok: true; kind: 'success'; status: number; data: TData; headers: Headers }
  | { ok: false; kind: 'known_problem'; status: number; problem: ProblemDetails }
  | { ok: false; kind: 'unknown_problem'; status: number; code?: string; title?: string; message: string }
  | { ok: false; kind: 'decode_error'; status: number; message: string }
  | { ok: false; kind: 'transport_error'; message: string }
  | { ok: false; kind: 'aborted'; message: string }
  | { ok: false; kind: 'validation_error'; operationId: string; section: 'path' | 'query' | 'body'; message: string };

export type AnyValibotSchema = v.BaseSchema<unknown, unknown, v.BaseIssue<unknown>>;

export interface OperationSpec {
  readonly operationId: string;
  readonly method: string;
  readonly path: string;
  readonly authMode: 'none' | 'bearer';
  readonly successStatuses: readonly number[];
  readonly pathValidator?: AnyValibotSchema | undefined;
  readonly queryValidator?: AnyValibotSchema | undefined;
  readonly bodyValidator?: AnyValibotSchema | undefined;
  readonly responseValidator?: AnyValibotSchema | undefined;
}

export interface ApiClient {
  readonly baseUrl: string;
  readonly fetch: HarnessFetch;
  readonly getBearerToken?: () => string | Promise<string | undefined> | undefined;
  readonly headers: Record<string, string>;
  readonly maxResponseBytes: number;
}

export function createClient(config: ApiClientConfig): ApiClient {
  return {
    baseUrl: config.baseUrl.replace(/\\/+$/, ''),
    fetch: config.fetch ?? globalThis.fetch.bind(globalThis),
    ...(config.getBearerToken ? { getBearerToken: config.getBearerToken } : {}),
    headers: { ...(config.headers ?? {}) },
    maxResponseBytes: config.maxResponseBytes ?? DEFAULT_MAX_RESPONSE_BYTES,
  };
}

export async function executeOperation<TData>(
  client: ApiClient,
  spec: OperationSpec,
  input?: { path?: Record<string, unknown>; query?: Record<string, unknown>; body?: unknown },
  options?: CallOptions,
): Promise<ApiResult<TData>> {
  let resolvedPath = spec.path;
  if (spec.pathValidator) {
    const parsed = v.safeParse(spec.pathValidator, input?.path ?? {});
    if (!parsed.success) {
      return {
        ok: false,
        kind: 'validation_error',
        operationId: spec.operationId,
        section: 'path',
        message: parsed.issues[0]?.message ?? 'Invalid path parameters',
      };
    }
    const pathObj = parsed.output as Record<string, unknown>;
    resolvedPath = spec.path.replace(/\\{([^}]+)\\}/g, (_, key: string) => encodeURIComponent(String(pathObj[key] ?? '')));
  }

  let querySuffix = '';
  if (spec.queryValidator && input?.query) {
    const parsed = v.safeParse(spec.queryValidator, input.query);
    if (!parsed.success) {
      return {
        ok: false,
        kind: 'validation_error',
        operationId: spec.operationId,
        section: 'query',
        message: parsed.issues[0]?.message ?? 'Invalid query parameters',
      };
    }
    const qs = new URLSearchParams();
    for (const [k, val] of Object.entries(parsed.output as Record<string, unknown>)) {
      if (val !== undefined && val !== null) {
        qs.set(k, String(val));
      }
    }
    const encoded = qs.toString();
    if (encoded !== '') {
      querySuffix = '?' + encoded;
    }
  }

  let bodyText: string | undefined;
  if (spec.bodyValidator) {
    const parsed = v.safeParse(spec.bodyValidator, input?.body);
    if (!parsed.success) {
      return {
        ok: false,
        kind: 'validation_error',
        operationId: spec.operationId,
        section: 'body',
        message: parsed.issues[0]?.message ?? 'Invalid request body',
      };
    }
    bodyText = JSON.stringify(parsed.output);
  }

  const headers: Record<string, string> = {
    Accept: 'application/json, application/problem+json',
    ...client.headers,
    ...(options?.headers ?? {}),
  };
  if (bodyText !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  if (spec.authMode === 'bearer' && client.getBearerToken) {
    const tok = await client.getBearerToken();
    if (tok) {
      headers['Authorization'] = \`Bearer \${tok}\`;
    }
  }

  let response: Response;
  try {
    const init: RequestInit = {
      method: spec.method,
      headers,
    };
    if (bodyText !== undefined) {
      init.body = bodyText;
    }
    if (options?.signal) {
      init.signal = options.signal;
    }
    response = await client.fetch(\`\${client.baseUrl}\${resolvedPath}\${querySuffix}\`, init);
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return { ok: false, kind: 'aborted', message: err.message || 'Request aborted' };
    }
    if (options?.signal?.aborted) {
      return { ok: false, kind: 'aborted', message: 'Request aborted' };
    }
    return {
      ok: false,
      kind: 'transport_error',
      message: err instanceof Error ? err.message : String(err),
    };
  }

  const rawText = await response.text();
  if (rawText.length > client.maxResponseBytes) {
    return { ok: false, kind: 'decode_error', status: response.status, message: 'Response exceeds maxResponseBytes' };
  }

  if (spec.successStatuses.includes(response.status)) {
    if (response.status === 204 || !spec.responseValidator) {
      return { ok: true, kind: 'success', status: response.status, data: undefined as TData, headers: response.headers };
    }
    let decoded: unknown;
    try {
      decoded = JSON.parse(rawText);
    } catch {
      return { ok: false, kind: 'decode_error', status: response.status, message: 'Invalid JSON response' };
    }
    const parsed = v.safeParse(spec.responseValidator, decoded);
    if (!parsed.success) {
      return {
        ok: false,
        kind: 'decode_error',
        status: response.status,
        message: parsed.issues[0]?.message ?? 'Response schema mismatch',
      };
    }
    return { ok: true, kind: 'success', status: response.status, data: parsed.output as TData, headers: response.headers };
  }

  try {
    const errJson = JSON.parse(rawText) as ProblemDetails;
    if (errJson && typeof errJson === 'object' && typeof errJson.status === 'number') {
      return { ok: false, kind: 'known_problem', status: response.status, problem: errJson };
    }
  } catch {
    // fall through to unknown_problem
  }
  return {
    ok: false,
    kind: 'unknown_problem',
    status: response.status,
    message: rawText || \`HTTP \${response.status}\`,
  };
}
`;
}

function generateSDKFiles(spec) {
  const ops = collectOperations(spec);
  const typeLines = [
    '// Code generated by scripts/generate.mjs. DO NOT EDIT.',
    '',
  ];
  const validatorLines = [
    '// Code generated by scripts/generate.mjs. DO NOT EDIT.',
    '',
    "import * as v from 'valibot';",
    '',
  ];
  const sdkLines = [
    '// Code generated by scripts/generate.mjs. DO NOT EDIT.',
    '',
    "import { createClient, executeOperation, type ApiClient, type ApiClientConfig, type ApiResult, type CallOptions, type OperationSpec } from './runtime.js';",
    "import * as validators from './valibot.gen.js';",
    'import type * as types from "./types.gen.js";',
    '',
  ];
  const indexExports = [
    "export { createClient, DEFAULT_MAX_RESPONSE_BYTES, type ApiClient, type ApiClientConfig, type ApiResult, type CallOptions, type HarnessFetch, type ProblemDetails } from './runtime.js';",
    '\nexport { createApiClient',
  ];

  const clientMethods = [];
  for (const op of ops) {
    const inputParts = [];
    if (op.pathParams.length > 0) {
      const fields = op.pathParams
        .map((p) => `${JSON.stringify(p.name)}${p.required ? '' : '?'}: ${schemaToTsType(p.schema ?? { type: 'string' }, spec)};`)
        .join(' ');
      typeLines.push(`export type ${op.pascalName}Path = { ${fields} };`);
      const vFields = op.pathParams
        .map((p) => {
          const expr = schemaToValibotExpr(p.schema ?? { type: 'string' }, spec);
          return `${JSON.stringify(p.name)}: ${p.required ? expr : `v.optional(${expr})`}`;
        })
        .join(', ');
      validatorLines.push(`export const v${op.pascalName}Path = v.strictObject({ ${vFields} });`);
      inputParts.push(`path: types.${op.pascalName}Path`);
    }
    if (op.queryParams.length > 0) {
      const fields = op.queryParams
        .map((p) => `${JSON.stringify(p.name)}${p.required ? '' : '?'}: ${schemaToTsType(p.schema ?? { type: 'string' }, spec)};`)
        .join(' ');
      typeLines.push(`export type ${op.pascalName}Query = { ${fields} };`);
      const vFields = op.queryParams
        .map((p) => {
          const expr = schemaToValibotExpr(p.schema ?? { type: 'string' }, spec);
          return `${JSON.stringify(p.name)}: ${p.required ? expr : `v.optional(${expr})`}`;
        })
        .join(', ');
      validatorLines.push(`export const v${op.pascalName}Query = v.strictObject({ ${vFields} });`);
      inputParts.push(`query?: types.${op.pascalName}Query`);
    }
    if (op.bodySchema) {
      typeLines.push(`export type ${op.pascalName}Body = ${schemaToTsType(op.bodySchema, spec)};`);
      validatorLines.push(`export const v${op.pascalName}Body = ${schemaToValibotExpr(op.bodySchema, spec)};`);
      inputParts.push(`body: types.${op.pascalName}Body`);
    }
    const respType = op.successSchema ? schemaToTsType(op.successSchema, spec) : 'void';
    typeLines.push(`export type ${op.pascalName}Response = ${respType};`);
    if (op.successSchema) {
      validatorLines.push(`export const v${op.pascalName}Response = ${schemaToValibotExpr(op.successSchema, spec, true)};`);
    }

    const inputTypeName = `${op.pascalName}Input`;
    const inputDef = inputParts.length === 0 ? 'Record<string, never>' : `{ ${inputParts.join('; ')} }`;
    const inputParam = inputParts.length === 0 ? `input?: ${inputTypeName}` : `input: ${inputTypeName}`;
    sdkLines.push(`export type ${inputTypeName} = ${inputDef};`);
    sdkLines.push(`const ${op.exportName}Spec: OperationSpec = {`);
    sdkLines.push(`  operationId: ${JSON.stringify(op.operationId)},`);
    sdkLines.push(`  method: ${JSON.stringify(op.method)},`);
    sdkLines.push(`  path: ${JSON.stringify(op.path)},`);
    sdkLines.push(`  authMode: ${JSON.stringify(op.authMode)},`);
    sdkLines.push(`  successStatuses: ${JSON.stringify(op.successStatuses)},`);
    if (op.pathParams.length > 0) sdkLines.push(`  pathValidator: validators.v${op.pascalName}Path,`);
    if (op.queryParams.length > 0) sdkLines.push(`  queryValidator: validators.v${op.pascalName}Query,`);
    if (op.bodySchema) sdkLines.push(`  bodyValidator: validators.v${op.pascalName}Body,`);
    if (op.successSchema) sdkLines.push(`  responseValidator: validators.v${op.pascalName}Response,`);
    sdkLines.push('};');
    sdkLines.push(
      `export function ${op.exportName}(client: ApiClient, ${inputParam}, options?: CallOptions): Promise<ApiResult<types.${op.pascalName}Response>> {`,
    );
    sdkLines.push(
      `  return executeOperation<types.${op.pascalName}Response>(client, ${op.exportName}Spec, input as { path?: Record<string, unknown>; query?: Record<string, unknown>; body?: unknown }, options);`,
    );
    sdkLines.push('}');
    sdkLines.push('');

    indexExports.push(`, ${op.exportName}, type ${inputTypeName}`);
    clientMethods.push(
      `    ${op.exportName}: (${inputParam}, options?: CallOptions): Promise<ApiResult<types.${op.pascalName}Response>> => ${op.exportName}(client, input, options),`,
    );
  }

  sdkLines.push('export function createApiClient(config: ApiClientConfig) {');
  sdkLines.push('  const client = createClient(config);');
  sdkLines.push('  return {');
  sdkLines.push('    client,');
  sdkLines.push(...clientMethods);
  sdkLines.push('  };');
  sdkLines.push('}');

  const typeExportNames = ops.map((op) => `${op.pascalName}Response`).join(', ');
  const indexContent = [
    '// Code generated by scripts/generate.mjs. DO NOT EDIT.',
    '',
    indexExports.join('') + " } from './sdk.gen.js';",
    `export type { ${typeExportNames} } from './types.gen.js';`,
    '',
  ].join('\n');

  return {
    'runtime.ts': buildRuntimeTS(),
    'types.gen.ts': `${typeLines.join('\n')}\n`,
    'valibot.gen.ts': `${validatorLines.join('\n')}\n`,
    'sdk.gen.ts': `${sdkLines.join('\n')}\n`,
    'index.ts': indexContent,
  };
}


export { OPENAPI_PATH, SDK_DIR, canonicalJSON, sha256, dumpLiveOpenAPI, resolveSchema, generateSDKFiles };

export function writeSDK(liveSpec) {
    const liveText = canonicalJSON(liveSpec);
    fs.mkdirSync(path.dirname(OPENAPI_PATH), { recursive: true });
    fs.writeFileSync(OPENAPI_PATH, liveText, 'utf8');
    const sdkFiles = generateSDKFiles(liveSpec);
    fs.mkdirSync(SDK_DIR, { recursive: true });
    for (const [name, content] of Object.entries(sdkFiles)) {
      fs.writeFileSync(path.join(SDK_DIR, name), content, 'utf8');
    }
    console.log(
      JSON.stringify({
        mode: 'write',
        status: 'PASS',
        openapiSha256: sha256(liveText),
        sdkFiles: Object.keys(sdkFiles).sort(),
      }),
    );

}

if (process.argv[1] === fileURLToPath(import.meta.url)) writeSDK(dumpLiveOpenAPI());
