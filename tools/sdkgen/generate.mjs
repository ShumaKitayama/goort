import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { createClient } from '@hey-api/openapi-ts';

const require = createRequire(import.meta.url);
const __dirname = path.dirname(fileURLToPath(import.meta.url));
const cfg = JSON.parse(fs.readFileSync(path.join(__dirname, 'config.json'), 'utf8'));
const heyApiPkg = require('@hey-api/openapi-ts/package.json');
const tsPkg = require('typescript/package.json');

const RESERVED_IDENTIFIERS = new Set([
  'break', 'case', 'catch', 'class', 'const', 'continue', 'debugger', 'default',
  'delete', 'do', 'else', 'enum', 'export', 'extends', 'false', 'finally', 'for',
  'function', 'if', 'import', 'in', 'instanceof', 'new', 'null', 'return', 'super',
  'switch', 'this', 'throw', 'true', 'try', 'typeof', 'var', 'void', 'while', 'with',
  'as', 'implements', 'interface', 'let', 'package', 'private', 'protected', 'public',
  'static', 'yield', 'any', 'boolean', 'constructor', 'declare', 'get', 'module',
  'require', 'number', 'set', 'string', 'symbol', 'type', 'from', 'of', 'await', 'async',
  'createGoortClient', 'createApiClient', 'GoortClient', 'GoortClientConfig',
  'GoortCallOptions', 'GoortResult', 'GoortSuccess', 'GoortKnownProblem',
  'GoortUnknownProblem', 'GoortDecodeError', 'GoortTransportError', 'GoortAbortedError',
  'ProblemDetails', 'ClientOptions',
]);

function parseArgs(argv) {
  const out = { probe: false, input: '', outDir: '' };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === '--probe') {
      out.probe = true;
    } else if (a === '--input' && i + 1 < argv.length) {
      out.input = argv[++i];
    } else if (a.startsWith('--input=')) {
      out.input = a.slice('--input='.length);
    } else if (a === '--out' && i + 1 < argv.length) {
      out.outDir = argv[++i];
    } else if (a.startsWith('--out=')) {
      out.outDir = a.slice('--out='.length);
    } else {
      throw new Error(`unknown argument: ${a}`);
    }
  }
  return out;
}

function toCamelAndPascal(operationId) {
  const parts = operationId.split(/[^A-Za-z0-9]+/).filter(Boolean);
  if (parts.length === 0) {
    throw new Error(`operationId ${JSON.stringify(operationId)} produces empty identifier`);
  }
  const pascalParts = parts.map((p) => p.charAt(0).toUpperCase() + p.slice(1));
  const pascalName = pascalParts.join('');
  const camelName = pascalName.charAt(0).toLowerCase() + pascalName.slice(1);
  if (!/^[A-Za-z_$][A-Za-z0-9_$]*$/.test(camelName)) {
    throw new Error(`operationId ${JSON.stringify(operationId)} produces invalid identifier ${JSON.stringify(camelName)}`);
  }
  return { exportName: camelName, pascalName };
}

function extractDeclaredErrors(op) {
  const result = {};
  const responses = op.responses ?? {};
  const statusCodes = Object.keys(responses).sort();
  for (const status of statusCodes) {
    if (!/^[45]\d\d$/.test(status)) continue;
    const resp = responses[status];
    const schema = resp?.content?.['application/problem+json']?.schema;
    if (!schema) continue;
    const variants = [];
    const extractStringChoices = (prop) => {
      if (!prop || typeof prop !== 'object') return [];
      if (typeof prop.const === 'string') return [prop.const];
      if (Array.isArray(prop.enum)) {
        return prop.enum.filter((item) => typeof item === 'string');
      }
      return [];
    };
    const collectVariant = (s) => {
      if (!s || typeof s !== 'object') return;
      if (Array.isArray(s.oneOf)) {
        for (const sub of s.oneOf) collectVariant(sub);
        return;
      }
      if (Array.isArray(s.allOf)) {
        let props = {};
        for (const sub of s.allOf) {
          if (sub && typeof sub === 'object' && sub.properties) {
            props = { ...props, ...sub.properties };
          }
        }
        const code = props.code?.const;
        const types = extractStringChoices(props.type);
        const title = props.title?.const;
        if (typeof code === 'string' && types.length > 0 && typeof title === 'string') {
          variants.push({ code, types, title });
        }
        return;
      }
      if (s.properties) {
        const code = s.properties.code?.const;
        const types = extractStringChoices(s.properties.type);
        const title = s.properties.title?.const;
        if (typeof code === 'string' && types.length > 0 && typeof title === 'string') {
          variants.push({ code, types, title });
        }
      }
    };
    collectVariant(schema);
    if (variants.length > 0) {
      variants.sort((a, b) => a.code.localeCompare(b.code));
      result[Number(status)] = variants;
    }
  }
  return result;
}

function resolveAuthMode(op, specObj) {
  const sec = op.security;
  if (!Array.isArray(sec) || sec.length === 0) {
    return 'none';
  }
  const schemes = specObj.components?.securitySchemes ?? {};
  for (const req of sec) {
    if (!req || typeof req !== 'object') continue;
    for (const key of Object.keys(req)) {
      const s = schemes[key];
      if (!s) continue;
      if (s.type === 'http' && s.scheme === 'bearer') return 'bearer';
      if (s.type === 'apiKey' && s.in === 'cookie') return 'cookie';
    }
  }
  return 'bearer';
}

function extractOperations(specObj) {
  const ops = [];
  const seenExportNames = new Map();
  const seenExportLower = new Map();
  const seenPascalNames = new Map();

  const paths = Object.keys(specObj.paths ?? {}).sort();
  const methodsOrder = ['get', 'post', 'put', 'patch', 'delete'];

  for (const p of paths) {
    const pathItem = specObj.paths[p];
    if (!pathItem || typeof pathItem !== 'object') continue;
    for (const m of methodsOrder) {
      const op = pathItem[m];
      if (!op || typeof op !== 'object') continue;
      const operationId = op.operationId;
      if (typeof operationId !== 'string' || operationId.trim() === '') {
        throw new Error(`missing operationId on ${m.toUpperCase()} ${p}`);
      }
      const { exportName, pascalName } = toCamelAndPascal(operationId);
      if (RESERVED_IDENTIFIERS.has(exportName)) {
        throw new Error(`operationId ${JSON.stringify(operationId)} collides with reserved identifier ${JSON.stringify(exportName)}`);
      }
      if (seenExportNames.has(exportName)) {
        throw new Error(`export name collision: ${operationId} and ${seenExportNames.get(exportName)} both map to ${exportName}`);
      }
      const lower = exportName.toLowerCase();
      if (seenExportLower.has(lower)) {
        throw new Error(`case-insensitive export name collision: ${operationId} and ${seenExportLower.get(lower)} both map to ${exportName}`);
      }
      if (seenPascalNames.has(pascalName)) {
        throw new Error(`type prefix collision: ${operationId} and ${seenPascalNames.get(pascalName)} both map to ${pascalName}`);
      }
      seenExportNames.set(exportName, operationId);
      seenExportLower.set(lower, operationId);
      seenPascalNames.set(pascalName, operationId);

      const params = Array.isArray(op.parameters) ? op.parameters : [];
      const hasPath = params.some((x) => x?.in === 'path');
      const hasQuery = params.some((x) => x?.in === 'query');
      const hasHeaders = params.some((x) => x?.in === 'header');
      const hasBody = Boolean(op.requestBody?.content?.['application/json']);

      const pathRequired = params.some((x) => x?.in === 'path' && x?.required);
      const queryRequired = params.some((x) => x?.in === 'query' && x?.required);
      const headersRequired = params.some((x) => x?.in === 'header' && x?.required);
      const bodyRequired = Boolean(op.requestBody?.required);
      const requiresInput = pathRequired || queryRequired || headersRequired || bodyRequired;

      const responses = op.responses ?? {};
      const successStatuses = Object.keys(responses)
        .filter((s) => /^2\d\d$/.test(s))
        .map((s) => Number(s))
        .sort((a, b) => a - b);

      const declaredErrors = extractDeclaredErrors(op);
      const authMode = resolveAuthMode(op, specObj);

      ops.push({
        operationId,
        method: m.toUpperCase(),
        path: p,
        exportName,
        pascalName,
        hasPath,
        hasQuery,
        hasHeaders,
        hasBody,
        queryRequired,
        headersRequired,
        bodyRequired,
        requiresInput,
        authMode,
        successStatuses,
        declaredErrors,
      });
    }
  }
  return ops;
}

function buildRuntimeSource() {
  return `// Code generated by goort gen sdk (${cfg.profile}). DO NOT EDIT.

export type GoortFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export interface GoortClientConfig {
  baseUrl: string;
  fetch?: GoortFetch;
  getBearerToken?: () => string | undefined | Promise<string | undefined>;
  credentials?: RequestCredentials;
  headers?: Record<string, string>;
}

export interface GoortCallOptions {
  signal?: AbortSignal;
  headers?: Record<string, string>;
}

export interface GoortSuccess<TData> {
  ok: true;
  kind: 'success';
  status: number;
  data: TData;
  headers: Headers;
}

export interface GoortKnownProblem<TProblem> {
  ok: false;
  kind: 'known_problem';
  status: number;
  problem: TProblem;
}

export interface GoortUnknownProblem {
  ok: false;
  kind: 'unknown_problem';
  status: number;
  code?: string;
  title?: string;
  problemType?: string;
  message: string;
}

export interface GoortDecodeError {
  ok: false;
  kind: 'decode_error';
  status: number;
  message: string;
}

export interface GoortTransportError {
  ok: false;
  kind: 'transport_error';
  message: string;
}

export interface GoortAbortedError {
  ok: false;
  kind: 'aborted';
  message: string;
}

export type GoortResult<TData, TKnownProblem> =
  | GoortSuccess<TData>
  | GoortKnownProblem<TKnownProblem>
  | GoortUnknownProblem
  | GoortDecodeError
  | GoortTransportError
  | GoortAbortedError;

export interface DeclaredErrorSpec {
  readonly code: string;
  readonly types: readonly string[];
  readonly title: string;
}

export interface OperationRuntimeSpec {
  readonly operationId: string;
  readonly method: string;
  readonly path: string;
  readonly authMode: 'none' | 'bearer' | 'cookie';
  readonly successStatuses: readonly number[];
  readonly declaredErrors: Readonly<Record<number, readonly DeclaredErrorSpec[]>>;
}

export interface RequestInputShape {
  path?: Readonly<Record<string, unknown>> | undefined;
  query?: Readonly<Record<string, unknown>> | undefined;
  headers?: Readonly<Record<string, unknown>> | undefined;
  body?: unknown;
}

export interface GoortClient {
  request<TData, TKnownProblem>(
    spec: OperationRuntimeSpec,
    input?: RequestInputShape,
    options?: GoortCallOptions,
  ): Promise<GoortResult<TData, TKnownProblem>>;
}

function validateBaseUrl(raw: string): URL {
  let u: URL;
  try {
    u = new URL(raw);
  } catch {
    throw new Error('invalid GOort baseUrl');
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') {
    throw new Error('GOort baseUrl must use http: or https:');
  }
  if (u.username !== '' || u.password !== '') {
    throw new Error('GOort baseUrl must not embed credentials');
  }
  return u;
}

function assertSafeHeaderEntry(name: string, value: string): void {
  if (/[\\r\\n\\0]/.test(name) || /[\\r\\n\\0]/.test(value)) {
    throw new Error(\`invalid header value for \${name}\`);
  }
  if (!/^[!#$%&'*+.^_\\\`|~0-9A-Za-z-]+$/.test(name)) {
    throw new Error(\`invalid header name: \${name}\`);
  }
}

function encodePathSegment(name: string, raw: unknown): string {
  if (raw === undefined || raw === null) {
    throw new Error(\`missing required path parameter: \${name}\`);
  }
  const s = String(raw);
  if (s === '' || s === '.' || s === '..') {
    throw new Error(\`invalid path parameter \${name}\`);
  }
  if (s.includes('/') || s.includes('\\\\') || /%2f|%5c/i.test(s)) {
    throw new Error(\`unsafe path separator in parameter \${name}\`);
  }
  return encodeURIComponent(s);
}

function buildRequestUrl(
  baseUrl: URL,
  pathTemplate: string,
  pathParams?: Readonly<Record<string, unknown>>,
  queryParams?: Readonly<Record<string, unknown>>,
): string {
  const resolvedPath = pathTemplate.replace(/\\{([^}]+)\\}/g, (_, key: string) => {
    const val = pathParams?.[key];
    return encodePathSegment(key, val);
  });
  const basePath = baseUrl.pathname.endsWith('/') ? baseUrl.pathname.slice(0, -1) : baseUrl.pathname;
  const relPath = resolvedPath.startsWith('/') ? resolvedPath : \`/\${resolvedPath}\`;
  const target = new URL(baseUrl.origin);
  target.pathname = \`\${basePath}\${relPath}\`;
  if (target.origin !== baseUrl.origin) {
    throw new Error('resolved request URL escaped baseUrl origin');
  }
  if (queryParams) {
    const keys = Object.keys(queryParams).sort();
    for (const k of keys) {
      const v = queryParams[k];
      if (v === undefined) continue;
      if (Array.isArray(v)) {
        for (const item of v) {
          if (item !== undefined) {
            target.searchParams.append(k, String(item));
          }
        }
      } else {
        target.searchParams.append(k, String(v));
      }
    }
  }
  return target.toString();
}

function isAbortError(err: unknown): boolean {
  if (err instanceof DOMException && err.name === 'AbortError') return true;
  if (err && typeof err === 'object' && 'name' in err && (err as { name?: unknown }).name === 'AbortError') {
    return true;
  }
  return false;
}

function contentTypeKind(headers: Headers): string {
  const raw = headers.get('content-type') ?? '';
  const semi = raw.indexOf(';');
  return (semi >= 0 ? raw.slice(0, semi) : raw).trim().toLowerCase();
}

export function createGoortClient(config: GoortClientConfig): GoortClient {
  const baseUrl = validateBaseUrl(config.baseUrl);
  const fetchImpl: GoortFetch = config.fetch ?? ((input, init) => globalThis.fetch(input, init));
  const defaultCredentials: RequestCredentials = config.credentials ?? 'same-origin';

  return {
    async request<TData, TKnownProblem>(
      spec: OperationRuntimeSpec,
      input?: RequestInputShape,
      options?: GoortCallOptions,
    ): Promise<GoortResult<TData, TKnownProblem>> {
      if (options?.signal?.aborted) {
        return { ok: false, kind: 'aborted', message: 'request aborted' };
      }

      let url: string;
      const reqHeaders = new Headers();
      try {
        url = buildRequestUrl(baseUrl, spec.path, input?.path, input?.query);
        if (config.headers) {
          for (const [k, v] of Object.entries(config.headers)) {
            assertSafeHeaderEntry(k, v);
            reqHeaders.set(k, v);
          }
        }
        if (options?.headers) {
          for (const [k, v] of Object.entries(options.headers)) {
            assertSafeHeaderEntry(k, v);
            reqHeaders.set(k, v);
          }
        }
        if (input?.headers) {
          for (const [k, v] of Object.entries(input.headers)) {
            if (v === undefined) continue;
            const sv = String(v);
            assertSafeHeaderEntry(k, sv);
            reqHeaders.set(k, sv);
          }
        }
        if (spec.authMode === 'none') {
          reqHeaders.delete('authorization');
        } else if (spec.authMode === 'bearer' && config.getBearerToken && !reqHeaders.has('authorization')) {
          let tok: string | undefined;
          try {
            tok = await config.getBearerToken();
          } catch {
            return {
              ok: false,
              kind: 'transport_error',
              message: 'authentication token unavailable',
            };
          }
          if (typeof tok === 'string' && tok !== '') {
            assertSafeHeaderEntry('Authorization', \`Bearer \${tok}\`);
            reqHeaders.set('Authorization', \`Bearer \${tok}\`);
          }
        }
      } catch {
        return {
          ok: false,
          kind: 'transport_error',
          message: 'invalid request',
        };
      }

      const init: RequestInit = {
        method: spec.method,
        headers: reqHeaders,
        credentials: defaultCredentials,
        redirect: 'manual',
      };
      if (options?.signal) {
        init.signal = options.signal;
      }
      if (input?.body !== undefined) {
        if (!reqHeaders.has('content-type')) {
          reqHeaders.set('Content-Type', 'application/json');
        }
        init.body = JSON.stringify(input.body);
      }

      let response: Response;
      try {
        response = await fetchImpl(url, init);
      } catch (err) {
        if (options?.signal?.aborted || isAbortError(err)) {
          return { ok: false, kind: 'aborted', message: 'request aborted' };
        }
        return { ok: false, kind: 'transport_error', message: 'network request failed' };
      }

      const ct = contentTypeKind(response.headers);

      if (spec.successStatuses.includes(response.status)) {
        if (response.status === 204) {
          return {
            ok: true,
            kind: 'success',
            status: 204,
            data: undefined as TData,
            headers: response.headers,
          };
        }
        if (ct !== 'application/json') {
          return {
            ok: false,
            kind: 'unknown_problem',
            status: response.status,
            message: 'unexpected content-type on success response',
          };
        }
        let text: string;
        try {
          text = await response.text();
        } catch (err) {
          if (options?.signal?.aborted || isAbortError(err)) {
            return { ok: false, kind: 'aborted', message: 'request aborted' };
          }
          return { ok: false, kind: 'decode_error', status: response.status, message: 'failed reading response body' };
        }
        if (text.trim() === '') {
          return { ok: false, kind: 'decode_error', status: response.status, message: 'empty JSON response body' };
        }
        try {
          const parsed = JSON.parse(text) as TData;
          return {
            ok: true,
            kind: 'success',
            status: response.status,
            data: parsed,
            headers: response.headers,
          };
        } catch {
          return { ok: false, kind: 'decode_error', status: response.status, message: 'invalid JSON response body' };
        }
      }

      const declared = spec.declaredErrors[response.status];
      if (declared && declared.length > 0 && ct === 'application/problem+json') {
        let text: string;
        try {
          text = await response.text();
        } catch (err) {
          if (options?.signal?.aborted || isAbortError(err)) {
            return { ok: false, kind: 'aborted', message: 'request aborted' };
          }
          return { ok: false, kind: 'decode_error', status: response.status, message: 'failed reading error body' };
        }
        let rawObj: unknown;
        try {
          rawObj = JSON.parse(text);
        } catch {
          return { ok: false, kind: 'decode_error', status: response.status, message: 'invalid JSON problem body' };
        }
        if (rawObj && typeof rawObj === 'object' && !Array.isArray(rawObj)) {
          const rec = rawObj as Record<string, unknown>;
          const matched = declared.find(
            (d) =>
              rec.status === response.status &&
              rec.code === d.code &&
              typeof rec.type === 'string' &&
              d.types.includes(rec.type) &&
              rec.title === d.title,
          );
          if (matched) {
            const problem: Record<string, unknown> = {
              status: response.status,
              code: matched.code,
              type: rec.type as string,
              title: matched.title,
            };
            if (typeof rec.detail === 'string') problem.detail = rec.detail;
            if (typeof rec.field === 'string') problem.field = rec.field;
            if (typeof rec.rule === 'string') problem.rule = rec.rule;
            return {
              ok: false,
              kind: 'known_problem',
              status: response.status,
              problem: problem as TKnownProblem,
            };
          }
        }
      }

      return {
        ok: false,
        kind: 'unknown_problem',
        status: response.status,
        message: \`unexpected HTTP \${response.status} response\`,
      };
    },
  };
}
`;
}

function buildSdkSource(ops, typesContent) {
  const typeExports = new Set();
  for (const m of typesContent.matchAll(/export type ([A-Za-z0-9_]+)\s*=/g)) {
    typeExports.add(m[1]);
  }

  const lines = [
    `// Code generated by goort gen sdk (${cfg.profile}). DO NOT EDIT.`,
    '',
    `import { createGoortClient, type GoortCallOptions, type GoortClient, type GoortClientConfig, type GoortResult, type OperationRuntimeSpec } from './goort-runtime.gen.js';`,
  ];

  const importedTypes = [];
  for (const op of ops) {
    const dataType = `${op.pascalName}Data`;
    const respType = `${op.pascalName}Response`;
    const errType = `${op.pascalName}Error`;
    if (typeExports.has(dataType)) importedTypes.push(dataType);
    if (typeExports.has(respType)) importedTypes.push(respType);
    if (typeExports.has(errType)) importedTypes.push(errType);
  }
  importedTypes.sort();
  if (importedTypes.length > 0) {
    lines.push(`import type { ${importedTypes.join(', ')} } from './types.gen.js';`);
  }
  lines.push('');

  for (const op of ops) {
    const dataType = `${op.pascalName}Data`;
    const respType = typeExports.has(`${op.pascalName}Response`) ? `${op.pascalName}Response` : 'void';
    const errType = typeExports.has(`${op.pascalName}Error`) ? `${op.pascalName}Error` : 'never';
    const inputTypeName = `${op.pascalName}Input`;

    const fields = [];
    if (op.hasPath) fields.push(`path: ${dataType}['path']`);
    if (op.hasQuery) fields.push(`query${op.queryRequired ? '' : '?'}: ${dataType}['query']`);
    if (op.hasHeaders) fields.push(`headers${op.headersRequired ? '' : '?'}: ${dataType}['headers']`);
    if (op.hasBody) fields.push(`body${op.bodyRequired ? '' : '?'}: ${dataType}['body']`);

    if (fields.length > 0) {
      lines.push(`export type ${inputTypeName} = {`);
      for (const f of fields) {
        lines.push(`  ${f};`);
      }
      lines.push('};');
    } else {
      lines.push(`export type ${inputTypeName} = Record<string, never>;`);
    }

    const specConst = `${op.exportName}Spec`;
    lines.push(`const ${specConst}: OperationRuntimeSpec = ${JSON.stringify({
      operationId: op.operationId,
      method: op.method,
      path: op.path,
      authMode: op.authMode,
      successStatuses: op.successStatuses,
      declaredErrors: op.declaredErrors,
    })};`);

    if (op.requiresInput) {
      lines.push(`export function ${op.exportName}(client: GoortClient, input: ${inputTypeName}, options?: GoortCallOptions): Promise<GoortResult<${respType}, ${errType}>> {`);
      lines.push(`  return client.request<${respType}, ${errType}>(${specConst}, input, options);`);
      lines.push('}');
    } else {
      lines.push(`export function ${op.exportName}(client: GoortClient, input?: ${inputTypeName}, options?: GoortCallOptions): Promise<GoortResult<${respType}, ${errType}>> {`);
      lines.push(`  return client.request<${respType}, ${errType}>(${specConst}, input, options);`);
      lines.push('}');
    }
    lines.push('');
  }

  lines.push('export function createApiClient(config: GoortClientConfig) {');
  lines.push('  const client = createGoortClient(config);');
  lines.push('  return {');
  lines.push('    client,');
  for (const op of ops) {
    const respType = typeExports.has(`${op.pascalName}Response`) ? `${op.pascalName}Response` : 'void';
    const errType = typeExports.has(`${op.pascalName}Error`) ? `${op.pascalName}Error` : 'never';
    const inputTypeName = `${op.pascalName}Input`;
    if (op.requiresInput) {
      lines.push(`    ${op.exportName}: (input: ${inputTypeName}, options?: GoortCallOptions): Promise<GoortResult<${respType}, ${errType}>> => ${op.exportName}(client, input, options),`);
    } else {
      lines.push(`    ${op.exportName}: (input?: ${inputTypeName}, options?: GoortCallOptions): Promise<GoortResult<${respType}, ${errType}>> => ${op.exportName}(client, input, options),`);
    }
  }
  lines.push('  };');
  lines.push('}');
  lines.push('');
  return lines.join('\n');
}

function buildIndexSource(ops, typesContent) {
  const lines = [
    `// Code generated by goort gen sdk (${cfg.profile}). DO NOT EDIT.`,
    '',
    `export { createGoortClient, type DeclaredErrorSpec, type GoortAbortedError, type GoortCallOptions, type GoortClient, type GoortClientConfig, type GoortDecodeError, type GoortFetch, type GoortKnownProblem, type GoortResult, type GoortSuccess, type GoortTransportError, type GoortUnknownProblem, type OperationRuntimeSpec } from './goort-runtime.gen.js';`,
  ];
  const sdkExports = ['createApiClient'];
  for (const op of ops) {
    sdkExports.push(op.exportName, `type ${op.pascalName}Input`);
  }
  lines.push(`export { ${sdkExports.join(', ')} } from './sdk.gen.js';`);

  const typeNames = [];
  for (const m of typesContent.matchAll(/export type ([A-Za-z0-9_]+)\s*=/g)) {
    typeNames.push(m[1]);
  }
  typeNames.sort();
  if (typeNames.length > 0) {
    lines.push(`export type { ${typeNames.join(', ')} } from './types.gen.js';`);
  }
  lines.push('');
  return lines.join('\n');
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  if (args.probe) {
    process.stdout.write(JSON.stringify({
      package: heyApiPkg.name,
      version: heyApiPkg.version,
      typescriptVersion: tsPkg.version,
      nodeVersion: process.version,
      profile: cfg.profile,
    }) + '\n');
    return;
  }

  if (!args.input || !args.outDir) {
    throw new Error('--input and --out are required');
  }
  const specRaw = fs.readFileSync(args.input, 'utf8');
  const specObj = JSON.parse(specRaw);
  if (!specObj || typeof specObj !== 'object' || !specObj.openapi || !specObj.paths) {
    throw new Error('input is not a valid OpenAPI document');
  }

  const ops = extractOperations(specObj);
  fs.mkdirSync(args.outDir, { recursive: true });

  await createClient({
    input: specObj,
    output: {
      path: args.outDir,
      postProcess: [],
    },
    plugins: ['@hey-api/typescript'],
    logs: { level: 'silent' },
  });

  // Keep only deterministic types.gen.ts from @hey-api/typescript, then write GOort runtime/SDK/index.
  const typesPath = path.join(args.outDir, 'types.gen.ts');
  const typesContent = fs.existsSync(typesPath)
    ? fs.readFileSync(typesPath, 'utf8').replace(/\r\n/g, '\n')
    : '// This file is auto-generated by @hey-api/openapi-ts\n';

  for (const entry of fs.readdirSync(args.outDir)) {
    if (entry !== 'types.gen.ts') {
      fs.rmSync(path.join(args.outDir, entry), { recursive: true, force: true });
    }
  }

  fs.writeFileSync(typesPath, typesContent, 'utf8');
  fs.writeFileSync(path.join(args.outDir, 'goort-runtime.gen.ts'), buildRuntimeSource(), 'utf8');
  fs.writeFileSync(path.join(args.outDir, 'sdk.gen.ts'), buildSdkSource(ops, typesContent), 'utf8');
  fs.writeFileSync(path.join(args.outDir, 'index.ts'), buildIndexSource(ops, typesContent), 'utf8');

  process.stdout.write(JSON.stringify({
    operations: ops.map((op) => ({
      operationId: op.operationId,
      method: op.method,
      path: op.path,
      exportName: op.exportName,
      authMode: op.authMode,
    })),
  }) + '\n');
}

main().catch((err) => {
  process.stderr.write((err instanceof Error ? err.message : String(err)) + '\n');
  process.exit(1);
});
