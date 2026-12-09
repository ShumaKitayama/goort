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
const valibotPkg = JSON.parse(fs.readFileSync(path.join(__dirname, 'node_modules', 'valibot', 'package.json'), 'utf8'));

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
  'GoortValidationError', 'ProblemDetails', 'ClientOptions',
]);

const ALLOWED_SCHEMA_KEYWORDS = new Set([
  'title', 'description', 'default', 'examples', 'writeOnly', 'readOnly', 'deprecated',
  '$ref', '$id', '$schema', '$defs',
  'x-goort-privacy', 'x-goort-omission', 'x-goort-schema-fidelity', 'x-goort-wire-format',
  'x-goort-int64-range', 'x-goort-validation', 'x-goort-reliability',
  'allOf', 'oneOf', 'anyOf', 'type', 'const', 'enum',
  'minLength', 'maxLength', 'pattern', 'format',
  'minimum', 'maximum',
  'properties', 'required', 'additionalProperties',
  'items',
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

function resolveLocalSchema(schema, specObj, visiting = new Set()) {
  if (!schema || typeof schema !== 'object') return schema;
  if (typeof schema.$ref === 'string') {
    const ref = schema.$ref;
    const prefix = '#/components/schemas/';
    if (!ref.startsWith(prefix)) {
      throw new Error(`unsupported or external $ref ${JSON.stringify(ref)}`);
    }
    if (visiting.has(ref)) {
      throw new Error(`recursive $ref cycle detected at ${JSON.stringify(ref)}`);
    }
    const name = ref.slice(prefix.length);
    const target = specObj.components?.schemas?.[name];
    if (!target) {
      throw new Error(`unresolved local $ref ${JSON.stringify(ref)}`);
    }
    const nextVisiting = new Set(visiting);
    nextVisiting.add(ref);
    return resolveLocalSchema(target, specObj, nextVisiting);
  }
  return schema;
}

function checkSupportedKeywords(schema, where) {
  if (!schema || typeof schema !== 'object') return;
  for (const k of Object.keys(schema)) {
    if (!ALLOWED_SCHEMA_KEYWORDS.has(k)) {
      throw new Error(`unsupported JSON Schema keyword ${JSON.stringify(k)} at ${where}`);
    }
  }
}

function extractStringChoices(prop) {
  if (!prop || typeof prop !== 'object') return [];
  if (typeof prop.const === 'string') return [prop.const];
  if (Array.isArray(prop.enum)) {
    return prop.enum.filter((item) => typeof item === 'string');
  }
  return [];
}

function extractDeclaredErrors(op, specObj) {
  const result = {};
  const responses = op.responses ?? {};
  const statusCodes = Object.keys(responses).sort();
  for (const status of statusCodes) {
    if (!/^[45]\d\d$/.test(status)) continue;
    const resp = responses[status];
    const schema = resp?.content?.['application/problem+json']?.schema;
    if (!schema) continue;
    const variants = [];
    const collectVariant = (rawSub) => {
      const s = resolveLocalSchema(rawSub, specObj);
      if (!s || typeof s !== 'object') return;
      if (Array.isArray(s.oneOf)) {
        for (const sub of s.oneOf) collectVariant(sub);
        return;
      }
      if (Array.isArray(s.allOf)) {
        let props = {};
        let reqSet = new Set();
        for (const rawMember of s.allOf) {
          const sub = resolveLocalSchema(rawMember, specObj);
          if (sub && typeof sub === 'object') {
            if (sub.properties) {
              props = { ...props, ...sub.properties };
            }
            if (Array.isArray(sub.required)) {
              for (const r of sub.required) reqSet.add(r);
            }
          }
        }
        const code = props.code?.const;
        const types = extractStringChoices(props.type);
        const title = props.title?.const;
        if (typeof code === 'string' && types.length > 0 && typeof title === 'string') {
          variants.push({ code, types, title, properties: props, required: [...reqSet].sort() });
        }
        return;
      }
      if (s.properties) {
        const code = s.properties.code?.const;
        const types = extractStringChoices(s.properties.type);
        const title = s.properties.title?.const;
        if (typeof code === 'string' && types.length > 0 && typeof title === 'string') {
          variants.push({
            code,
            types,
            title,
            properties: s.properties,
            required: Array.isArray(s.required) ? [...s.required].sort() : [],
          });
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

function parsePositiveIntString(val) {
  if (typeof val !== 'string' || !/^[0-9]+$/.test(val)) return undefined;
  const n = Number(val);
  if (!Number.isSafeInteger(n) || n <= 0) return undefined;
  return n;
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
      const pathParams = params.filter((x) => x?.in === 'path');
      const queryParams = params.filter((x) => x?.in === 'query');
      const headerParams = params.filter((x) => x?.in === 'header');
      const bodySchema = op.requestBody?.content?.['application/json']?.schema;

      const hasPath = pathParams.length > 0;
      const hasQuery = queryParams.length > 0;
      const hasHeaders = headerParams.length > 0;
      const hasBody = Boolean(bodySchema);

      const pathRequired = pathParams.some((x) => x?.required);
      const queryRequired = queryParams.some((x) => x?.required);
      const headersRequired = headerParams.some((x) => x?.required);
      const bodyRequired = Boolean(op.requestBody?.required);
      const requiresInput = pathRequired || queryRequired || headersRequired || bodyRequired;

      const responses = op.responses ?? {};
      const successStatuses = Object.keys(responses)
        .filter((s) => /^2\d\d$/.test(s))
        .map((s) => Number(s))
        .sort((a, b) => a - b);

      if (successStatuses.length === 0) {
        throw new Error(`operation ${operationId} has no 2xx response`);
      }

      const declaredErrors = extractDeclaredErrors(op, specObj);
      const authMode = resolveAuthMode(op, specObj);

      const rel = op['x-goort-reliability'] ?? {};
      const maxBodyBytes = parsePositiveIntString(rel.maxBodyBytes);
      const maxResponseBytes = parsePositiveIntString(rel.maxResponseBytes);

      ops.push({
        operationId,
        method: m.toUpperCase(),
        path: p,
        exportName,
        pascalName,
        pathParams,
        queryParams,
        headerParams,
        bodySchema,
        responses,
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
        maxBodyBytes,
        maxResponseBytes,
      });
    }
  }
  return ops;
}

function recordCoverage(coverage, opId, section, status, fieldPath, constraint, enforcement, notes) {
  coverage.push({
    operationId: opId,
    section,
    ...(status !== undefined ? { status } : {}),
    path: fieldPath,
    constraint,
    enforcement,
    notes,
  });
}

function compileStringSchema(schema, ctx) {
  const pipes = ['v.string()'];
  const wireFmt = schema['x-goort-wire-format'];
  const int64Range = schema['x-goort-int64-range'];
  if (wireFmt === 'int64_string' || wireFmt === 'int64_text') {
    const pat = typeof schema.pattern === 'string' ? schema.pattern : '^-?[0-9]+$';
    const minStr = int64Range?.minimum ?? '-9223372036854775808';
    const maxStr = int64Range?.maximum ?? '9223372036854775807';
    pipes.push(`v.regex(${new RegExp(pat).toString()})`);
    pipes.push(`v.check((s) => isInt64InRange(s, ${minStr}n, ${maxStr}n), 'int64 out of range')`);
    recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, wireFmt, 'ENFORCED', `BigInt range [${minStr}, ${maxStr}]`);
  } else if (typeof schema.pattern === 'string') {
    pipes.push(`v.regex(${new RegExp(schema.pattern).toString()})`);
  }

  if (typeof schema.minLength === 'number') {
    pipes.push(`v.check((s) => runeLength(s) >= ${schema.minLength}, 'minLength')`);
    recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'minLength', 'ENFORCED', `runeLength >= ${schema.minLength}`);
  }
  if (typeof schema.maxLength === 'number') {
    pipes.push(`v.check((s) => runeLength(s) <= ${schema.maxLength}, 'maxLength')`);
    recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'maxLength', 'ENFORCED', `runeLength <= ${schema.maxLength}`);
  }

  const goVal = schema['x-goort-validation'];
  if (goVal === 'goort_uuid_parse' || schema.format === 'uuid') {
    pipes.push(`v.check(isGoUUID, 'invalid uuid')`);
    recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'uuid', 'ENFORCED', 'matches Go uuid.Parse hyphenated 36-char format');
  } else if (goVal === 'goort_mail_parse_address' || schema.format === 'email') {
    pipes.push(`v.check(isGoEmail, 'invalid email')`);
    recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'email', 'APPROXIMATE', 'matches Go validateEmailString ASCII/structure rules; rare quoted RFC5322 forms may differ');
  } else if (goVal === 'go_time_rfc3339' || schema.format === 'date-time') {
    pipes.push('v.isoTimestamp()');
    pipes.push(`v.check(isGoRFC3339, 'invalid date-time')`);
    recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'date-time', 'ENFORCED', 'RFC3339 / RFC3339Nano with timezone offset');
  }
  return pipes.length === 1 ? pipes[0] : `v.pipe(${pipes.join(', ')})`;
}

function compileNumberSchema(schema, isInteger, ctx) {
  if (isInteger) {
    const min = typeof schema.minimum === 'number' ? schema.minimum : -2147483648;
    const max = typeof schema.maximum === 'number' ? schema.maximum : 2147483647;
    recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'int32', 'ENFORCED', `int32 [${min}, ${max}]`);
    return `v.pipe(v.number(), v.finite(), v.integer(), v.minValue(${min}), v.maxValue(${max}))`;
  }
  const pipes = ['v.number()', 'v.finite()'];
  if (typeof schema.minimum === 'number') {
    pipes.push(`v.minValue(${schema.minimum})`);
  }
  if (typeof schema.maximum === 'number') {
    pipes.push(`v.maxValue(${schema.maximum})`);
  }
  recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'float64', 'ENFORCED', 'finite float64');
  return `v.pipe(${pipes.join(', ')})`;
}

function compileSchemaToValibot(rawSchema, specObj, ctx) {
  const schema = resolveLocalSchema(rawSchema, specObj);
  if (!schema || typeof schema !== 'object') {
    throw new Error(`invalid schema at ${ctx.where}`);
  }
  checkSupportedKeywords(schema, ctx.where);

  const hasStringConstraints =
    schema.minLength !== undefined ||
    schema.maxLength !== undefined ||
    schema.pattern !== undefined ||
    schema.format !== undefined ||
    schema['x-goort-wire-format'] !== undefined ||
    schema['x-goort-int64-range'] !== undefined ||
    schema['x-goort-validation'] !== undefined;
  const hasNumberConstraints = schema.minimum !== undefined || schema.maximum !== undefined;
  const hasObjectConstraints =
    schema.properties !== undefined ||
    Array.isArray(schema.required) ||
    schema.additionalProperties !== undefined;
  const hasArrayConstraints = schema.items !== undefined;
  const hasConst = Object.hasOwn(schema, 'const');
  const hasEnum = Array.isArray(schema.enum);
  const hasType = schema.type !== undefined;
  const hasAnySibling =
    hasType || hasConst || hasEnum || hasStringConstraints || hasNumberConstraints || hasObjectConstraints || hasArrayConstraints;

  if (Array.isArray(schema.anyOf) && schema.anyOf.length === 2 && !hasAnySibling && !Array.isArray(schema.oneOf) && !Array.isArray(schema.allOf)) {
    const resolved = schema.anyOf.map((s) => resolveLocalSchema(s, specObj));
    const nullIdx = resolved.findIndex((s) => s?.type === 'null');
    if (nullIdx !== -1) {
      const nonNull = resolved[nullIdx === 0 ? 1 : 0];
      recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'nullable', 'ENFORCED', 'anyOf null union');
      return `v.nullable(${compileSchemaToValibot(nonNull, specObj, ctx)})`;
    }
  }

  const checks = [];

  if (Array.isArray(schema.anyOf)) {
    const members = schema.anyOf.map((s, idx) =>
      compileSchemaToValibot(s, specObj, { ...ctx, isInput: false, where: `${ctx.where}.anyOf[${idx}]` }),
    );
    checks.push(`v.union([${members.join(', ')}])`);
  }

  if (Array.isArray(schema.oneOf)) {
    const members = schema.oneOf.map((s, idx) =>
      compileSchemaToValibot(s, specObj, { ...ctx, isInput: false, where: `${ctx.where}.oneOf[${idx}]` }),
    );
    checks.push(`goortOneOf([${members.join(', ')}])`);
  }

  if (Array.isArray(schema.allOf)) {
    const members = schema.allOf.map((s, idx) =>
      compileSchemaToValibot(s, specObj, { ...ctx, isInput: false, where: `${ctx.where}.allOf[${idx}]` }),
    );
    checks.push(`goortAllOf([${members.join(', ')}])`);
  }

  if (hasConst) {
    checks.push(`v.literal(${JSON.stringify(schema.const)})`);
  }

  if (hasEnum) {
    const lits = schema.enum.map((item) => `v.literal(${JSON.stringify(item)})`);
    checks.push(lits.length === 1 ? lits[0] : `v.union([${lits.join(', ')}])`);
  }

  if (hasType) {
    switch (schema.type) {
      case 'null':
        checks.push('v.null()');
        break;
      case 'boolean':
        recordCoverage(ctx.coverage, ctx.operationId, ctx.section, ctx.status, ctx.fieldPath, 'boolean', 'ENFORCED', 'strict boolean');
        checks.push('v.boolean()');
        break;
      case 'integer':
        checks.push(compileNumberSchema(schema, true, ctx));
        break;
      case 'number':
        checks.push(compileNumberSchema(schema, false, ctx));
        break;
      case 'string':
        checks.push(compileStringSchema(schema, ctx));
        break;
      case 'array': {
        if (!schema.items) {
          throw new Error(`array schema missing items at ${ctx.where}`);
        }
        const itemExpr = compileSchemaToValibot(schema.items, specObj, {
          ...ctx,
          fieldPath: `${ctx.fieldPath}[]`,
          where: `${ctx.where}.items`,
        });
        checks.push(`v.array(${itemExpr})`);
        break;
      }
      case 'object': {
        const props = schema.properties ?? {};
        const req = Array.isArray(schema.required) ? [...schema.required].sort() : [];
        const baseCtx = checks.length > 0 ? { ...ctx, isInput: false } : ctx;
        checks.push(compileObjectProps(props, req, schema.additionalProperties, specObj, baseCtx));
        break;
      }
      default:
        throw new Error(`unsupported schema type ${JSON.stringify(schema.type)} at ${ctx.where}`);
    }
  } else {
    if (hasStringConstraints) {
      const strSchema = compileStringSchema(schema, ctx);
      checks.push(`v.union([v.custom<unknown>((x) => typeof x !== 'string'), ${strSchema}])`);
    }
    if (hasNumberConstraints) {
      const numSchema = compileNumberSchema(schema, false, ctx);
      checks.push(`v.union([v.custom<unknown>((x) => typeof x !== 'number'), ${numSchema}])`);
    }
    if (hasObjectConstraints) {
      const props = schema.properties ?? {};
      const req = Array.isArray(schema.required) ? [...schema.required].sort() : [];
      const baseCtx = checks.length > 0 ? { ...ctx, isInput: false } : ctx;
      const objSchema = compileObjectProps(props, req, schema.additionalProperties, specObj, baseCtx);
      checks.push(`v.union([v.custom<unknown>((x) => typeof x !== 'object' || x === null || Array.isArray(x)), ${objSchema}])`);
    }
    if (hasArrayConstraints) {
      const itemExpr = compileSchemaToValibot(schema.items, specObj, {
        ...ctx,
        fieldPath: `${ctx.fieldPath}[]`,
        where: `${ctx.where}.items`,
      });
      checks.push(`v.union([v.custom<unknown>((x) => !Array.isArray(x)), v.array(${itemExpr})])`);
    }
  }

  if (checks.length === 0) {
    throw new Error(`unsupported or empty schema at ${ctx.where}`);
  }
  return checks.length === 1 ? checks[0] : `goortAllOf([${checks.join(', ')}])`;
}

function compileObjectProps(props, reqList, additionalProperties, specObj, ctx) {
  const reqSet = new Set(reqList);
  const keys = Object.keys(props).sort();
  const isStrict = ctx.isInput || additionalProperties === false;
  const fn = isStrict ? 'v.strictObject' : 'v.looseObject';
  recordCoverage(
    ctx.coverage,
    ctx.operationId,
    ctx.section,
    ctx.status,
    ctx.fieldPath || '$',
    isStrict ? 'strictObject' : 'looseObject',
    'ENFORCED',
    isStrict ? 'rejects unknown properties' : 'validates known properties, preserves unknown properties',
  );
  if (keys.length === 0) {
    return `${fn}({})`;
  }
  const entries = keys.map((k) => {
    const childCtx = {
      ...ctx,
      fieldPath: ctx.fieldPath ? `${ctx.fieldPath}.${k}` : k,
      where: `${ctx.where}.properties.${k}`,
    };
    let expr = compileSchemaToValibot(props[k], specObj, childCtx);
    if (!reqSet.has(k)) {
      expr = `v.optional(${expr})`;
    }
    return `${JSON.stringify(k)}: ${expr}`;
  });
  return `${fn}({ ${entries.join(', ')} })`;
}

function buildValidatorsSource(ops, specObj) {
  const coverage = [];
  const lines = [
    `// Code generated by goort gen sdk (${cfg.profile}). DO NOT EDIT.`,
    '',
    `import * as v from 'valibot';`,
    `import { type AnyValibotSchema, type DeclaredErrorValidator, type OperationValidators } from './goort-runtime.gen.js';`,
    '',
    `function goortOneOf(schemas: readonly AnyValibotSchema[]): AnyValibotSchema {`,
    `  return v.custom<unknown>((input) => {`,
    `    let matches = 0;`,
    `    for (const s of schemas) {`,
    `      if (v.safeParse(s, input, { abortEarly: true }).success) {`,
    `        matches++;`,
    `        if (matches > 1) return false;`,
    `      }`,
    `    }`,
    `    return matches === 1;`,
    `  }, 'must match exactly one schema');`,
    `}`,
    '',
    `function goortAllOf(schemas: readonly AnyValibotSchema[]): AnyValibotSchema {`,
    `  return v.custom<unknown>((input) => {`,
    `    for (const s of schemas) {`,
    `      if (!v.safeParse(s, input, { abortEarly: true }).success) {`,
    `        return false;`,
    `      }`,
    `    }`,
    `    return true;`,
    `  }, 'must match all schemas');`,
    `}`,
    '',
    `function runeLength(s: string): number {`,
    `  return Array.from(s).length;`,
    `}`,
    '',
    `function isInt64InRange(s: string, minVal: bigint, maxVal: bigint): boolean {`,
    `  let sign = '';`,
    `  let rest = s;`,
    `  if (rest.startsWith('+')) return false;`,
    `  if (rest.startsWith('-')) {`,
    `    sign = '-';`,
    `    rest = rest.slice(1);`,
    `  }`,
    `  const digits = rest.replace(/^0+/, '') || '0';`,
    `  if (digits.length > 20) return false;`,
    `  try {`,
    `    const n = BigInt(sign + digits);`,
    `    return n >= minVal && n <= maxVal;`,
    `  } catch {`,
    `    return false;`,
    `  }`,
    `}`,
    '',
    `function isGoUUID(s: string): boolean {`,
    `  return /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/.test(s);`,
    `}`,
    '',
    `function isGoEmail(s: string): boolean {`,
    `  if (s === '' || /[\\s\\r\\n<>]/.test(s)) return false;`,
    `  const at = s.lastIndexOf('@');`,
    `  if (at <= 0 || at >= s.length - 1) return false;`,
    `  const local = s.slice(0, at);`,
    `  const domain = s.slice(at + 1);`,
    `  if (local.includes('@')) return false;`,
    `  if (!domain.includes('.') || domain.startsWith('.') || domain.endsWith('.')) return false;`,
    `  return true;`,
    `}`,
    '',
    `function isGoRFC3339(s: string): boolean {`,
    `  return /^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}(?:\\.\\d{1,9})?(?:Z|[+-]\\d{2}:\\d{2})$/.test(s);`,
    `}`,
    '',
  ];

  for (const op of ops) {
    const compileParamSection = (params, section) => {
      if (params.length === 0) return 'undefined';
      const sorted = [...params].sort((a, b) => a.name.localeCompare(b.name));
      const entries = sorted.map((p) => {
        const expr = compileSchemaToValibot(p.schema, specObj, {
          operationId: op.operationId,
          section,
          fieldPath: p.name,
          isInput: true,
          where: `${op.operationId}.${section}.${p.name}`,
          coverage,
        });
        return `${JSON.stringify(p.name)}: ${p.required ? expr : `v.optional(${expr})`}`;
      });
      return `v.strictObject({ ${entries.join(', ')} })`;
    };

    const pathExpr = compileParamSection(op.pathParams, 'path');
    const queryExpr = compileParamSection(op.queryParams, 'query');
    const headersExpr = compileParamSection(op.headerParams, 'headers');
    const bodyExpr = op.bodySchema
      ? compileSchemaToValibot(op.bodySchema, specObj, {
          operationId: op.operationId,
          section: 'body',
          fieldPath: '',
          isInput: true,
          where: `${op.operationId}.body`,
          coverage,
        })
      : 'undefined';

    const respEntries = [];
    for (const status of op.successStatuses) {
      if (status === 204) {
        respEntries.push(`204: v.void()`);
        recordCoverage(coverage, op.operationId, 'response', 204, '$', 'noContent', 'ENFORCED', '204 No Content without JSON.parse');
        continue;
      }
      const respObj = op.responses[String(status)];
      const jsonSchema = respObj?.content?.['application/json']?.schema;
      if (!jsonSchema) {
        throw new Error(`operation ${op.operationId} status ${status} missing application/json schema`);
      }
      const respExpr = compileSchemaToValibot(jsonSchema, specObj, {
        operationId: op.operationId,
        section: 'response',
        status,
        fieldPath: '',
        isInput: false,
        where: `${op.operationId}.response.${status}`,
        coverage,
      });
      respEntries.push(`${status}: ${respExpr}`);
    }

    const problemEntries = [];
    for (const statusStr of Object.keys(op.declaredErrors).sort((a, b) => Number(a) - Number(b))) {
      const status = Number(statusStr);
      const variants = op.declaredErrors[status];
      const variantCode = variants.map((pv) => {
        const typeExpr = pv.types.length === 1
          ? `v.literal(${JSON.stringify(pv.types[0])})`
          : `v.union([${pv.types.map((t) => `v.literal(${JSON.stringify(t)})`).join(', ')}])`;
        const propEntries = [
          `"status": v.literal(${status})`,
          `"code": v.literal(${JSON.stringify(pv.code)})`,
          `"type": ${typeExpr}`,
          `"title": v.literal(${JSON.stringify(pv.title)})`,
        ];
        const reqSet = new Set(pv.required ?? []);
        for (const optKey of ['detail', 'field', 'rule']) {
          if (pv.properties?.[optKey]) {
            const inner = compileSchemaToValibot(pv.properties[optKey], specObj, {
              operationId: op.operationId,
              section: 'problem',
              status,
              fieldPath: `${pv.code}.${optKey}`,
              isInput: false,
              where: `${op.operationId}.problem.${status}.${pv.code}.${optKey}`,
              coverage,
            });
            propEntries.push(`${JSON.stringify(optKey)}: ${reqSet.has(optKey) ? inner : `v.optional(${inner})`}`);
          }
        }
        recordCoverage(coverage, op.operationId, 'problem', status, pv.code, 'problemVariant', 'ENFORCED', 'matches status/code/type/title and optional fields');
        return `{ code: ${JSON.stringify(pv.code)}, types: ${JSON.stringify(pv.types)}, title: ${JSON.stringify(pv.title)}, schema: v.looseObject({ ${propEntries.join(', ')} }) }`;
      });
      problemEntries.push(`${status}: [${variantCode.join(', ')}]`);
    }

    lines.push(`export const ${op.exportName}Validators: OperationValidators = {`);
    lines.push(`  path: ${pathExpr},`);
    lines.push(`  pathRequired: ${op.pathParams.some((x) => Boolean(x?.required))},`);
    lines.push(`  query: ${queryExpr},`);
    lines.push(`  queryRequired: ${Boolean(op.queryRequired)},`);
    lines.push(`  headers: ${headersExpr},`);
    lines.push(`  headersRequired: ${Boolean(op.headersRequired)},`);
    lines.push(`  body: ${bodyExpr},`);
    lines.push(`  bodyRequired: ${Boolean(op.bodyRequired)},`);
    lines.push(`  responses: { ${respEntries.join(', ')} },`);
    lines.push(`  problems: { ${problemEntries.join(', ')} },`);
    lines.push(`};`);
    lines.push('');
  }

  return { content: lines.join('\n'), coverage };
}

function buildRuntimeSource() {
  return `// Code generated by goort gen sdk (${cfg.profile}). DO NOT EDIT.

import * as v from 'valibot';

export const DEFAULT_MAX_RESPONSE_BYTES = 8 * 1024 * 1024;
const MAX_JSON_DEPTH = 64;

export type GoortFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export interface GoortClientConfig {
  baseUrl: string;
  fetch?: GoortFetch;
  getBearerToken?: () => string | Promise<string | undefined> | undefined;
  credentials?: RequestCredentials;
  headers?: Record<string, string>;
  maxResponseBytes?: number;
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

export type GoortDecodeReason =
  | 'INVALID_JSON'
  | 'INVALID_UTF8'
  | 'EMPTY_BODY'
  | 'READ_FAILED'
  | 'SCHEMA_MISMATCH'
  | 'RESPONSE_TOO_LARGE'
  | 'AMBIGUOUS_PROBLEM';

export interface GoortDecodeError {
  ok: false;
  kind: 'decode_error';
  status: number;
  reason: GoortDecodeReason;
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

export interface GoortValidationError {
  ok: false;
  kind: 'validation_error';
  operationId: string;
  section: 'path' | 'query' | 'headers' | 'body' | 'request';
  field?: string;
  rule?: string;
  message: string;
}

export type GoortResult<TData, TKnownProblem> =
  | GoortSuccess<TData>
  | GoortKnownProblem<TKnownProblem>
  | GoortUnknownProblem
  | GoortDecodeError
  | GoortTransportError
  | GoortAbortedError
  | GoortValidationError;

export interface DeclaredErrorSpec {
  readonly code: string;
  readonly types: readonly string[];
  readonly title: string;
}

export type AnyValibotSchema = v.BaseSchema<unknown, unknown, v.BaseIssue<unknown>>;

export interface DeclaredErrorValidator {
  readonly code: string;
  readonly types: readonly string[];
  readonly title: string;
  readonly schema: AnyValibotSchema;
}

export interface OperationValidators {
  readonly path?: AnyValibotSchema | undefined;
  readonly pathRequired?: boolean;
  readonly query?: AnyValibotSchema | undefined;
  readonly queryRequired?: boolean;
  readonly headers?: AnyValibotSchema | undefined;
  readonly headersRequired?: boolean;
  readonly body?: AnyValibotSchema | undefined;
  readonly bodyRequired?: boolean;
  readonly responses: Readonly<Record<number, AnyValibotSchema>>;
  readonly problems: Readonly<Record<number, readonly DeclaredErrorValidator[]>>;
}

export interface OperationRuntimeSpec {
  readonly operationId: string;
  readonly method: string;
  readonly path: string;
  readonly authMode: 'none' | 'bearer' | 'cookie';
  readonly successStatuses: readonly number[];
  readonly declaredErrors: Readonly<Record<number, readonly DeclaredErrorSpec[]>>;
  readonly validators: OperationValidators;
  readonly maxBodyBytes?: number | undefined;
  readonly maxResponseBytes?: number | undefined;
}

export interface RequestInputShape {
  path?: Readonly<Record<string, unknown>> | undefined;
  query?: Readonly<Record<string, unknown>> | undefined;
  headers?: Readonly<Record<string, unknown>> | undefined;
  body?: unknown;
}

const VALIDATED_SPEC_SET = new WeakSet<OperationRuntimeSpec>();

export function registerValidatedSpec(spec: OperationRuntimeSpec): OperationRuntimeSpec {
  VALIDATED_SPEC_SET.add(spec);
  return spec;
}

export interface GoortClient {
  rawRequest(
    method: string,
    path: string,
    input?: RequestInputShape,
    options?: GoortCallOptions,
  ): Promise<GoortResult<unknown, unknown>>;
}

const CLIENT_EXECUTOR = new WeakMap<
  GoortClient,
  <TData, TKnownProblem>(
    spec: OperationRuntimeSpec,
    input?: RequestInputShape,
    options?: GoortCallOptions,
  ) => Promise<GoortResult<TData, TKnownProblem>>
>();

export function executeValidated<TData, TKnownProblem>(
  client: GoortClient,
  spec: OperationRuntimeSpec,
  input?: RequestInputShape,
  options?: GoortCallOptions,
): Promise<GoortResult<TData, TKnownProblem>> {
  const exec = CLIENT_EXECUTOR.get(client);
  if (!exec || !VALIDATED_SPEC_SET.has(spec)) {
    return Promise.resolve({
      ok: false,
      kind: 'validation_error',
      operationId: typeof spec?.operationId === 'string' ? spec.operationId : 'unknown',
      section: 'request',
      message: 'untrusted operation specification',
    });
  }
  return exec<TData, TKnownProblem>(spec, input, options);
}

function isAbortError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false;
  const name = (err as { name?: unknown }).name;
  return name === 'AbortError' || name === 'TimeoutError';
}

function assertSafeHeaderEntry(name: string, value: string): void {
  if (name === '' || /[\\r\\n\\0:]/.test(name) || !/^[!#$%&'*+\\-.^_\`|~0-9A-Za-z]+$/.test(name)) {
    throw new Error('unsafe header name');
  }
  if (/[\\r\\n\\0]/.test(value)) {
    throw new Error('unsafe header value');
  }
}

function encodePathSegment(raw: unknown): string {
  const s = String(raw);
  if (s === '' || s === '.' || s === '..' || s.includes('/') || s.includes('\\\\') || /[\\r\\n\\0]/.test(s)) {
    throw new Error('unsafe path parameter');
  }
  return encodeURIComponent(s);
}

function buildRequestUrl(
  baseUrl: string,
  pathTemplate: string,
  pathParams: Readonly<Record<string, unknown>> | undefined,
  queryParams: Readonly<Record<string, unknown>> | undefined,
): string {
  const resolvedPath = pathTemplate.replace(/\\{([^}]+)\\}/g, (_, key: string) => {
    if (!pathParams || !Object.hasOwn(pathParams, key) || pathParams[key] === undefined || pathParams[key] === null) {
      throw new Error('missing required path parameter');
    }
    return encodePathSegment(pathParams[key]);
  });

  const normalizedBase = baseUrl.endsWith('/') ? baseUrl.slice(0, -1) : baseUrl;
  const search = new URLSearchParams();
  if (queryParams) {
    for (const key of Object.keys(queryParams).sort()) {
      const val = queryParams[key];
      if (val === undefined) continue;
      if (val === null) {
        throw new Error('null query parameter');
      }
      search.append(key, String(val));
    }
  }
  const qs = search.toString();
  return qs ? \`\${normalizedBase}\${resolvedPath}?\${qs}\` : \`\${normalizedBase}\${resolvedPath}\`;
}

function contentTypeKind(headers: Headers): string {
  const raw = headers.get('content-type') ?? '';
  return raw.split(';', 1)[0]?.trim().toLowerCase() ?? '';
}

function isPlainObject(val: unknown): val is Record<string, unknown> {
  if (typeof val !== 'object' || val === null || Array.isArray(val)) return false;
  const proto = Object.getPrototypeOf(val);
  return proto === Object.prototype || proto === null;
}

function assertSafeJsValue(val: unknown, depth: number, seen: Set<object>): string | null {
  if (depth > MAX_JSON_DEPTH) return 'max_depth';
  if (val === null || val === undefined) return null;
  const t = typeof val;
  if (t === 'string' || t === 'boolean') return null;
  if (t === 'number') {
    return Number.isFinite(val) ? null : 'non_finite_number';
  }
  if (t === 'bigint' || t === 'function' || t === 'symbol') {
    return 'unsupported_js_type';
  }
  if (t !== 'object') return 'unsupported_js_type';

  const obj = val as object;
  if (seen.has(obj)) return 'circular_reference';
  seen.add(obj);
  try {
    if (Array.isArray(obj)) {
      for (let i = 0; i < obj.length; i++) {
        if (!Object.hasOwn(obj, i)) return 'sparse_array';
        const err = assertSafeJsValue(obj[i], depth + 1, seen);
        if (err) return err;
      }
      return null;
    }
    if (!isPlainObject(obj)) {
      return 'non_plain_object';
    }
    if (Object.hasOwn(obj, 'toJSON')) {
      return 'custom_tojson';
    }
    for (const key of Object.keys(obj)) {
      const desc = Object.getOwnPropertyDescriptor(obj, key);
      if (desc && typeof desc.get === 'function') {
        return 'accessor_property';
      }
      const err = assertSafeJsValue((obj as Record<string, unknown>)[key], depth + 1, seen);
      if (err) return err;
    }
    return null;
  } finally {
    seen.delete(obj);
  }
}

function checkJsonDepth(val: unknown, depth = 0): boolean {
  if (depth > MAX_JSON_DEPTH) return false;
  if (val === null || typeof val !== 'object') return true;
  if (Array.isArray(val)) {
    for (let i = 0; i < val.length; i++) {
      if (!checkJsonDepth(val[i], depth + 1)) return false;
    }
    return true;
  }
  for (const key of Object.keys(val as Record<string, unknown>)) {
    if (!checkJsonDepth((val as Record<string, unknown>)[key], depth + 1)) return false;
  }
  return true;
}

function extractIssueField(issue: v.BaseIssue<unknown>): string | undefined {
  if (!issue.path || issue.path.length === 0) return undefined;
  const parts: string[] = [];
  for (const seg of issue.path) {
    if (typeof seg.key === 'string' || typeof seg.key === 'number') {
      parts.push(String(seg.key));
    }
  }
  return parts.length > 0 ? parts.join('.') : undefined;
}

function makeValidationError(
  operationId: string,
  section: GoortValidationError['section'],
  field?: string,
  rule?: string,
): GoortValidationError {
  return {
    ok: false,
    kind: 'validation_error',
    operationId,
    section,
    ...(field ? { field } : {}),
    ...(rule ? { rule } : {}),
    message: \`request validation failed in \${section}\`,
  };
}

function validateSection(
  operationId: string,
  section: 'path' | 'query' | 'headers' | 'body',
  schema: AnyValibotSchema | undefined,
  required: boolean,
  value: unknown,
): GoortValidationError | null {
  if (!schema) {
    if (value !== undefined) {
      return makeValidationError(operationId, section, undefined, 'unexpected_section');
    }
    return null;
  }
  if (value === undefined) {
    if (!required) {
      return null;
    }
    return makeValidationError(operationId, section, undefined, 'required');
  }
  const safetyErr = assertSafeJsValue(value, 0, new Set());
  if (safetyErr) {
    return makeValidationError(operationId, section, undefined, safetyErr);
  }
  if (section === 'headers' && isPlainObject(value)) {
    const seenLower = new Set<string>();
    for (const k of Object.keys(value)) {
      const lower = k.toLowerCase();
      if (seenLower.has(lower)) {
        return makeValidationError(operationId, 'headers', k, 'duplicate_header_case');
      }
      seenLower.add(lower);
    }
  }
  const parsed = v.safeParse(schema, value, { abortEarly: true });
  if (!parsed.success) {
    const first = parsed.issues[0];
    const field = first ? extractIssueField(first) : undefined;
    return makeValidationError(operationId, section, field, 'schema_mismatch');
  }
  return null;
}

async function readBoundedBody(
  response: Response,
  maxBytes: number,
  signal?: AbortSignal,
): Promise<{ ok: true; text: string } | { ok: false; err: GoortDecodeError | GoortAbortedError }> {
  if (signal?.aborted) {
    try { await response.body?.cancel(); } catch {}
    return { ok: false, err: { ok: false, kind: 'aborted', message: 'request aborted' } };
  }

  let total = 0;
  const chunks: Uint8Array[] = [];

  if (response.body) {
    const reader = response.body.getReader();
    try {
      while (true) {
        if (signal?.aborted) {
          try { await reader.cancel(); } catch {}
          return { ok: false, err: { ok: false, kind: 'aborted', message: 'request aborted' } };
        }
        const step = await reader.read();
        if (step.done) break;
        const chunk = step.value;
        if (chunk) {
          total += chunk.byteLength;
          if (total > maxBytes) {
            try { await reader.cancel(); } catch {}
            return {
              ok: false,
              err: {
                ok: false,
                kind: 'decode_error',
                status: response.status,
                reason: 'RESPONSE_TOO_LARGE',
                message: 'response body exceeded byte limit',
              },
            };
          }
          chunks.push(chunk);
        }
      }
    } catch (err) {
      try { await reader.cancel(); } catch {}
      if (signal?.aborted || isAbortError(err)) {
        return { ok: false, err: { ok: false, kind: 'aborted', message: 'request aborted' } };
      }
      return {
        ok: false,
        err: {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'READ_FAILED',
          message: 'failed reading response body',
        },
      };
    }
  } else {
    let ab: ArrayBuffer;
    try {
      ab = await response.arrayBuffer();
    } catch (err) {
      if (signal?.aborted || isAbortError(err)) {
        return { ok: false, err: { ok: false, kind: 'aborted', message: 'request aborted' } };
      }
      return {
        ok: false,
        err: {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'READ_FAILED',
          message: 'failed reading response body',
        },
      };
    }
    total = ab.byteLength;
    if (total > maxBytes) {
      return {
        ok: false,
        err: {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'RESPONSE_TOO_LARGE',
          message: 'response body exceeded byte limit',
        },
      };
    }
    chunks.push(new Uint8Array(ab));
  }

  const merged = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    merged.set(c, offset);
    offset += c.byteLength;
  }

  try {
    const decoder = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true });
    return { ok: true, text: decoder.decode(merged) };
  } catch {
    return {
      ok: false,
      err: {
        ok: false,
        kind: 'decode_error',
        status: response.status,
        reason: 'INVALID_UTF8',
        message: 'invalid UTF-8 response body',
      },
    };
  }
}

export function createGoortClient(config: GoortClientConfig): GoortClient {
  const fetchImpl = config.fetch ?? globalThis.fetch;
  if (typeof fetchImpl !== 'function') {
    throw new Error('fetch implementation is required');
  }
  const baseUrl = config.baseUrl;
  const defaultCredentials = config.credentials ?? 'same-origin';
  const configuredCap = config.maxResponseBytes ?? DEFAULT_MAX_RESPONSE_BYTES;
  const validClientCap = typeof configuredCap === 'number' && Number.isSafeInteger(configuredCap) && configuredCap > 0;

  async function runTransport(
    spec: OperationRuntimeSpec | null,
    method: string,
    pathTemplate: string,
    input?: RequestInputShape,
    options?: GoortCallOptions,
  ): Promise<GoortResult<unknown, unknown>> {
    if (!validClientCap) {
      return { ok: false, kind: 'transport_error', message: 'invalid client maxResponseBytes configuration' };
    }
    if (options?.signal?.aborted) {
      return { ok: false, kind: 'aborted', message: 'request aborted' };
    }

    if (spec) {
      if (input !== undefined && !isPlainObject(input)) {
        return makeValidationError(spec.operationId, 'request', undefined, 'invalid_input_shape');
      }
      const allowedKeys = new Set(['path', 'query', 'headers', 'body']);
      if (input) {
        for (const k of Object.keys(input)) {
          if (!allowedKeys.has(k)) {
            return makeValidationError(spec.operationId, 'request', k, 'unexpected_section');
          }
        }
      }
      if (spec.validators.path || input?.path !== undefined) {
        const err = validateSection(spec.operationId, 'path', spec.validators.path, Boolean(spec.validators.pathRequired), input?.path);
        if (err) return err;
      }
      if (spec.validators.query || input?.query !== undefined) {
        const err = validateSection(spec.operationId, 'query', spec.validators.query, Boolean(spec.validators.queryRequired), input?.query);
        if (err) return err;
      }
      if (spec.validators.headers || input?.headers !== undefined) {
        const err = validateSection(spec.operationId, 'headers', spec.validators.headers, Boolean(spec.validators.headersRequired), input?.headers);
        if (err) return err;
      }
      if (spec.validators.body || input?.body !== undefined) {
        const err = validateSection(spec.operationId, 'body', spec.validators.body, Boolean(spec.validators.bodyRequired), input?.body);
        if (err) return err;
      }
    }

    let serializedBody: string | undefined;
    if (input?.body !== undefined) {
      try {
        serializedBody = JSON.stringify(input.body);
      } catch {
        return spec
          ? makeValidationError(spec.operationId, 'body', undefined, 'serialization_failed')
          : { ok: false, kind: 'transport_error', message: 'invalid request body' };
      }
      if (typeof serializedBody !== 'string') {
        return spec
          ? makeValidationError(spec.operationId, 'body', undefined, 'serialization_failed')
          : { ok: false, kind: 'transport_error', message: 'invalid request body' };
      }
      if (spec?.maxBodyBytes !== undefined) {
        const utf8Bytes = new TextEncoder().encode(serializedBody).byteLength;
        if (utf8Bytes > spec.maxBodyBytes) {
          return makeValidationError(spec.operationId, 'body', undefined, 'max_body_bytes');
        }
      }
    }

    let url: string;
    const reqHeaders = new Headers();
    const declaredHeaderNames = new Set<string>();
    if (input?.headers && isPlainObject(input.headers)) {
      for (const k of Object.keys(input.headers)) {
        declaredHeaderNames.add(k.toLowerCase());
      }
    }

    try {
      url = buildRequestUrl(baseUrl, pathTemplate, input?.path, input?.query);
      if (config.headers) {
        for (const [k, v] of Object.entries(config.headers)) {
          assertSafeHeaderEntry(k, v);
          if (!declaredHeaderNames.has(k.toLowerCase())) {
            reqHeaders.set(k, v);
          }
        }
      }
      if (options?.headers) {
        for (const [k, v] of Object.entries(options.headers)) {
          assertSafeHeaderEntry(k, v);
          if (!declaredHeaderNames.has(k.toLowerCase())) {
            reqHeaders.set(k, v);
          }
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
      if (spec) {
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
          if (options?.signal?.aborted) {
            return { ok: false, kind: 'aborted', message: 'request aborted' };
          }
          if (typeof tok === 'string' && tok !== '') {
            assertSafeHeaderEntry('Authorization', \`Bearer \${tok}\`);
            reqHeaders.set('Authorization', \`Bearer \${tok}\`);
          }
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
      method,
      headers: reqHeaders,
      credentials: defaultCredentials,
      redirect: 'manual',
    };
    if (options?.signal) {
      init.signal = options.signal;
    }
    if (serializedBody !== undefined) {
      if (!reqHeaders.has('content-type')) {
        reqHeaders.set('Content-Type', 'application/json');
      }
      init.body = serializedBody;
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

    const effectiveCap = spec?.maxResponseBytes !== undefined
      ? Math.min(configuredCap, spec.maxResponseBytes)
      : configuredCap;
    const ct = contentTypeKind(response.headers);

    if (!spec) {
      // Unvalidated rawRequest path (outside schema guarantees)
      if (response.status === 204) {
        try { await response.body?.cancel(); } catch {}
        return { ok: true, kind: 'success', status: 204, data: undefined, headers: response.headers };
      }
      const bodyRes = await readBoundedBody(response, effectiveCap, options?.signal);
      if (!bodyRes.ok) return bodyRes.err;
      if (ct !== 'application/json') {
        return { ok: false, kind: 'unknown_problem', status: response.status, message: 'unexpected content-type' };
      }
      try {
        return { ok: true, kind: 'success', status: response.status, data: JSON.parse(bodyRes.text) as unknown, headers: response.headers };
      } catch {
        return { ok: false, kind: 'decode_error', status: response.status, reason: 'INVALID_JSON', message: 'invalid JSON response body' };
      }
    }

    if (spec.successStatuses.includes(response.status)) {
      if (response.status === 204) {
        try { await response.body?.cancel(); } catch {}
        return {
          ok: true,
          kind: 'success',
          status: 204,
          data: undefined,
          headers: response.headers,
        };
      }
      if (ct !== 'application/json') {
        try { await response.body?.cancel(); } catch {}
        return {
          ok: false,
          kind: 'unknown_problem',
          status: response.status,
          message: 'unexpected content-type on success response',
        };
      }
      const bodyRes = await readBoundedBody(response, effectiveCap, options?.signal);
      if (!bodyRes.ok) {
        return bodyRes.err;
      }
      if (bodyRes.text.trim() === '') {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'EMPTY_BODY',
          message: 'empty JSON response body',
        };
      }
      let parsedJSON: unknown;
      try {
        parsedJSON = JSON.parse(bodyRes.text);
      } catch {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'INVALID_JSON',
          message: 'invalid JSON response body',
        };
      }
      if (!checkJsonDepth(parsedJSON)) {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'SCHEMA_MISMATCH',
          message: 'response JSON exceeded nesting depth limit',
        };
      }
      const validator = spec.validators.responses[response.status];
      if (!validator) {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'SCHEMA_MISMATCH',
          message: 'missing response validator',
        };
      }
      let checked: v.SafeParseResult<AnyValibotSchema>;
      try {
        checked = v.safeParse(validator, parsedJSON, { abortEarly: true });
      } catch {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'SCHEMA_MISMATCH',
          message: 'response validation failed',
        };
      }
      if (!checked.success) {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'SCHEMA_MISMATCH',
          message: 'response did not match schema contract',
        };
      }
      return {
        ok: true,
        kind: 'success',
        status: response.status,
        data: checked.output,
        headers: response.headers,
      };
    }

    const problemVariants = spec.validators.problems[response.status];
    if (problemVariants && problemVariants.length > 0 && ct === 'application/problem+json') {
      const bodyRes = await readBoundedBody(response, effectiveCap, options?.signal);
      if (!bodyRes.ok) {
        return bodyRes.err;
      }
      let rawObj: unknown;
      try {
        rawObj = JSON.parse(bodyRes.text);
      } catch {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'INVALID_JSON',
          message: 'invalid JSON problem body',
        };
      }
      if (!checkJsonDepth(rawObj)) {
        return {
          ok: false,
          kind: 'decode_error',
          status: response.status,
          reason: 'SCHEMA_MISMATCH',
          message: 'problem JSON exceeded nesting depth limit',
        };
      }
      if (isPlainObject(rawObj)) {
        const candidates = problemVariants.filter(
          (pv) =>
            rawObj.status === response.status &&
            rawObj.code === pv.code &&
            typeof rawObj.type === 'string' &&
            pv.types.includes(rawObj.type) &&
            rawObj.title === pv.title,
        );
        if (candidates.length > 1) {
          return {
            ok: false,
            kind: 'decode_error',
            status: response.status,
            reason: 'AMBIGUOUS_PROBLEM',
            message: 'ambiguous problem variant match',
          };
        }
        if (candidates.length === 1) {
          const checked = v.safeParse(candidates[0].schema, rawObj, { abortEarly: true });
          if (!checked.success) {
            return {
              ok: false,
              kind: 'decode_error',
              status: response.status,
              reason: 'SCHEMA_MISMATCH',
              message: 'known problem body failed schema validation',
            };
          }
          const matched = candidates[0];
          const problem: Record<string, unknown> = {
            status: response.status,
            code: matched.code,
            type: rawObj.type as string,
            title: matched.title,
          };
          if (typeof rawObj.detail === 'string') problem.detail = rawObj.detail;
          if (typeof rawObj.field === 'string') problem.field = rawObj.field;
          if (typeof rawObj.rule === 'string') problem.rule = rawObj.rule;
          return {
            ok: false,
            kind: 'known_problem',
            status: response.status,
            problem,
          };
        }
      }
      return {
        ok: false,
        kind: 'unknown_problem',
        status: response.status,
        message: \`unexpected HTTP \${response.status} response\`,
      };
    }

    try { await response.body?.cancel(); } catch {}
    return {
      ok: false,
      kind: 'unknown_problem',
      status: response.status,
      message: \`unexpected HTTP \${response.status} response\`,
    };
  }

  const client: GoortClient = {
    rawRequest(
      method: string,
      pathTemplate: string,
      input?: RequestInputShape,
      options?: GoortCallOptions,
    ): Promise<GoortResult<unknown, unknown>> {
      return runTransport(null, method, pathTemplate, input, options);
    },
  };

  CLIENT_EXECUTOR.set(
    client,
    <TData, TKnownProblem>(
      spec: OperationRuntimeSpec,
      input?: RequestInputShape,
      options?: GoortCallOptions,
    ): Promise<GoortResult<TData, TKnownProblem>> =>
      runTransport(spec, spec.method, spec.path, input, options) as Promise<GoortResult<TData, TKnownProblem>>,
  );

  return client;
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
    `import { createGoortClient, executeValidated, registerValidatedSpec, type GoortCallOptions, type GoortClient, type GoortClientConfig, type GoortResult, type OperationRuntimeSpec } from './goort-runtime.gen.js';`,
  ];

  const validatorImports = ops.map((op) => `${op.exportName}Validators`).sort();
  if (validatorImports.length > 0) {
    lines.push(`import { ${validatorImports.join(', ')} } from './goort-validators.gen.js';`);
  }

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

    const declaredErrorsForSpec = {};
    for (const statusStr of Object.keys(op.declaredErrors).sort((a, b) => Number(a) - Number(b))) {
      const status = Number(statusStr);
      declaredErrorsForSpec[status] = op.declaredErrors[status].map((v) => ({
        code: v.code,
        types: v.types,
        title: v.title,
      }));
    }

    const specConst = `${op.exportName}Spec`;
    lines.push(`const ${specConst}: OperationRuntimeSpec = registerValidatedSpec({`);
    lines.push(`  operationId: ${JSON.stringify(op.operationId)},`);
    lines.push(`  method: ${JSON.stringify(op.method)},`);
    lines.push(`  path: ${JSON.stringify(op.path)},`);
    lines.push(`  authMode: ${JSON.stringify(op.authMode)},`);
    lines.push(`  successStatuses: ${JSON.stringify(op.successStatuses)},`);
    lines.push(`  declaredErrors: ${JSON.stringify(declaredErrorsForSpec)},`);
    lines.push(`  validators: ${op.exportName}Validators,`);
    if (op.maxBodyBytes !== undefined) {
      lines.push(`  maxBodyBytes: ${op.maxBodyBytes},`);
    }
    if (op.maxResponseBytes !== undefined) {
      lines.push(`  maxResponseBytes: ${op.maxResponseBytes},`);
    }
    lines.push(`});`);

    if (op.requiresInput) {
      lines.push(`export function ${op.exportName}(client: GoortClient, input: ${inputTypeName}, options?: GoortCallOptions): Promise<GoortResult<${respType}, ${errType}>> {`);
      lines.push(`  return executeValidated<${respType}, ${errType}>(client, ${specConst}, input, options);`);
      lines.push('}');
    } else {
      lines.push(`export function ${op.exportName}(client: GoortClient, input?: ${inputTypeName}, options?: GoortCallOptions): Promise<GoortResult<${respType}, ${errType}>> {`);
      lines.push(`  return executeValidated<${respType}, ${errType}>(client, ${specConst}, input, options);`);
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
    `export { createGoortClient, DEFAULT_MAX_RESPONSE_BYTES, type GoortAbortedError, type GoortCallOptions, type GoortClient, type GoortClientConfig, type GoortDecodeError, type GoortDecodeReason, type GoortFetch, type GoortKnownProblem, type GoortResult, type GoortSuccess, type GoortTransportError, type GoortUnknownProblem, type GoortValidationError } from './goort-runtime.gen.js';`,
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
      validatorPackage: valibotPkg.name,
      validatorVersion: valibotPkg.version,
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
    plugins: ['@hey-api/typescript', 'valibot'],
    logs: { level: 'silent' },
  });

  const typesPath = path.join(args.outDir, 'types.gen.ts');
  const typesContent = fs.existsSync(typesPath)
    ? fs.readFileSync(typesPath, 'utf8').replace(/\r\n/g, '\n')
    : '// This file is auto-generated by @hey-api/openapi-ts\n';

  const valibotPath = path.join(args.outDir, 'valibot.gen.ts');
  const valibotContent = fs.existsSync(valibotPath)
    ? fs.readFileSync(valibotPath, 'utf8').replace(/\r\n/g, '\n')
    : '// This file is auto-generated by @hey-api/openapi-ts\n';

  for (const entry of fs.readdirSync(args.outDir)) {
    if (entry !== 'types.gen.ts' && entry !== 'valibot.gen.ts') {
      fs.rmSync(path.join(args.outDir, entry), { recursive: true, force: true });
    }
  }

  const { content: validatorsContent, coverage } = buildValidatorsSource(ops, specObj);

  fs.writeFileSync(typesPath, typesContent, 'utf8');
  fs.writeFileSync(valibotPath, valibotContent, 'utf8');
  fs.writeFileSync(path.join(args.outDir, 'goort-runtime.gen.ts'), buildRuntimeSource(), 'utf8');
  fs.writeFileSync(path.join(args.outDir, 'goort-validators.gen.ts'), validatorsContent, 'utf8');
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
    runtimeRequestValidation: 'ENFORCED',
    runtimeResponseValidation: 'ENFORCED',
    validationCoverage: coverage,
    decoderPolicy: {
      utf8: 'fatal',
      duplicateJsonMembers: 'UNCHECKED_NATIVE_JSON_PARSE',
      defaultMaxResponseBytes: 8388608,
      unknownOutputFields: 'PRESERVED_UNVALIDATED',
      unknownInputFields: 'REJECTED',
      errorRedaction: 'FIXED_SAFE_MESSAGES_NO_HEADERS_NO_RAW_VALUES',
    },
  }) + '\n');
}

main().catch((err) => {
  process.stderr.write((err && err.stack ? err.stack : String(err)) + '\n');
  process.exit(1);
});
