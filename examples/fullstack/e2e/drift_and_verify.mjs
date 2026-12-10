import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const exampleDir = path.resolve(__dirname, '..');
const backendDir = path.join(exampleDir, 'backend');
const frontendDir = path.join(exampleDir, 'frontend');
const contractsDir = path.join(exampleDir, 'contracts');
const repoRoot = path.resolve(exampleDir, '..', '..');

function sha256File(p) {
  return crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex');
}

function hashTree(dir) {
  return Object.fromEntries(fs.readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter((entry) => entry.isFile())
    .map((entry) => path.join(entry.parentPath, entry.name))
    .sort()
    .map((file) => [path.relative(dir, file), sha256File(file)]));
}

const commands = [];
function runCmd(bin, args, cwd, extraEnv = {}, allowFail = false) {
  const command = { argv: [bin, ...args], cwd };
  commands.push(command);
  try {
    const stdout = execFileSync(bin, args, {
      cwd,
      env: { ...process.env, GOWORK: 'off', ...extraEnv },
      encoding: 'utf8',
    });
    command.exitCode = 0;
    return { exitCode: 0, stdout, stderr: '' };
  } catch (err) {
    command.exitCode = err.status;
    if (!allowFail || !Number.isInteger(err.status)) throw err;
    return {
      exitCode: err.status ?? 1,
      stdout: String(err.stdout ?? ''),
      stderr: String(err.stderr ?? ''),
    };
  }
}

function copyDirFiltered(src, dst) {
  fs.mkdirSync(dst, { recursive: true });
  for (const entry of fs.readdirSync(src, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist' || entry.name === '.git') continue;
    const s = path.join(src, entry.name);
    const d = path.join(dst, entry.name);
    if (entry.isDirectory()) copyDirFiltered(s, d);
    else if (entry.isFile()) fs.copyFileSync(s, d);
  }
}

function main() {
  const outIdx = process.argv.indexOf('--out');
  const outPath =
    outIdx >= 0 && process.argv[outIdx + 1]
      ? path.resolve(process.argv[outIdx + 1])
      : path.join(repoRoot, 'docs/evidence/p1b2a/drift-results.json');

  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'goort-p1b2a-drift-'));
  try {
    const goortBin = path.join(tmp, 'goort');
    runCmd('go', ['build', '-mod=readonly', '-o', goortBin, './cmd/goort'], path.join(repoRoot, 'tools'));

    const sdkgenDir = process.env.GOORT_SDKGEN_DIR || '/tmp/goort-p1a4-tools';
    const goRootBin = path.join(execFileSync('go', ['env', 'GOROOT'], { encoding: 'utf8' }).trim(), 'bin');
    const env = {
      GOORT_SDKGEN_DIR: sdkgenDir,
      PATH: `${goRootBin}:${process.env.PATH || '/usr/bin:/bin'}`,
    };

    // DEV-04a: Two Fresh generations identical and match committed outputs
    const generation = {};
    for (const profile of ['bearer', 'cookie']) {
      const flags = ['--dir=' + backendDir, '--entrypoint=tasks-' + profile + '-api', '--auth-scheme=' + profile];
      if (profile === 'cookie') flags.push('--auth-cookie-name=goort_session');
      const openapi = path.join(contractsDir, 'openapi-' + profile + '.json');
      const sdk = path.join(frontendDir, 'src/gen/sdk-' + profile);
      const expected = { openapi: sha256File(openapi), sdk: hashTree(sdk) };
      runCmd(goortBin, ['gen', 'openapi', '--check', ...flags, '--out=' + openapi], repoRoot, env);
      runCmd(goortBin, ['gen', 'sdk', '--check', ...flags, '--out=' + sdk], repoRoot, env);
      for (const run of ['gen1', 'gen2']) {
        const dir = path.join(tmp, profile, run);
        fs.mkdirSync(dir, { recursive: true });
        const oaOut = path.join(dir, 'openapi.json');
        const sdkOut = path.join(dir, 'sdk');
        runCmd(goortBin, ['gen', 'openapi', ...flags, '--out=' + oaOut], repoRoot, env);
        runCmd(goortBin, ['gen', 'sdk', ...flags, '--out=' + sdkOut], repoRoot, env);
        assert.deepEqual({ openapi: sha256File(oaOut), sdk: hashTree(sdkOut) }, expected);
      }
      generation[profile] = expected;
    }
    runCmd(goortBin, ['snapshot', '--check', '--dir=' + backendDir], repoRoot, env);

    // DEV-04b: Disposable copy + controlled breaking change -> --check fails without mutating -> regenerate restores --check & tsc catches consumer break
    const disp = path.join(tmp, 'disposable');
    copyDirFiltered(exampleDir, disp);
    const dispBackend = path.join(disp, 'backend');
    const dispFrontend = path.join(disp, 'frontend');
    const goModPath = path.join(dispBackend, 'go.mod');
    fs.writeFileSync(goModPath, fs.readFileSync(goModPath, 'utf8').replace('replace github.com/ShumaKitayama/goort => ../../..', `replace github.com/ShumaKitayama/goort => ${repoRoot}`));
    fs.symlinkSync(path.join(frontendDir, 'node_modules'), path.join(dispFrontend, 'node_modules'));

    const storePath = path.join(dispBackend, 'internal/tasks/store.go');
    const source = fs.readFileSync(storePath, 'utf8');
    const changed = source.replace('`json:"title"`', '`json:"headline"`');
    assert.notEqual(changed, source);
    fs.writeFileSync(storePath, changed);
    const managed = () => ({
      contracts: hashTree(path.join(disp, 'contracts')),
      sdk: hashTree(path.join(dispFrontend, 'src/gen')),
      snapshots: hashTree(path.join(dispBackend, '.goort/contracts')),
    });
    const beforeCheck = managed();

    const oaCheckFail = runCmd(goortBin, ['gen', 'openapi', '--check', '--dir=' + dispBackend, '--entrypoint=tasks-bearer-api', '--auth-scheme=bearer', '--out=' + path.join(disp, 'contracts/openapi-bearer.json')], repoRoot, env, true);
    const sdkCheckFail = runCmd(goortBin, ['gen', 'sdk', '--check', '--dir=' + dispBackend, '--entrypoint=tasks-bearer-api', '--auth-scheme=bearer', '--out=' + path.join(dispFrontend, 'src/gen/sdk-bearer')], repoRoot, env, true);
    assert.notEqual(oaCheckFail.exitCode, 0);
    assert.notEqual(sdkCheckFail.exitCode, 0);
    assert.deepEqual(managed(), beforeCheck);

    // Explicit regenerate restores --check and breaks frontend consumer typecheck (t.title missing)
    runCmd(goortBin, ['gen', 'openapi', '--dir=' + dispBackend, '--entrypoint=tasks-bearer-api', '--auth-scheme=bearer', '--out=' + path.join(disp, 'contracts/openapi-bearer.json')], repoRoot, env);
    runCmd(goortBin, ['gen', 'sdk', '--dir=' + dispBackend, '--entrypoint=tasks-bearer-api', '--auth-scheme=bearer', '--out=' + path.join(dispFrontend, 'src/gen/sdk-bearer')], repoRoot, env);
    runCmd(goortBin, ['gen', 'openapi', '--check', '--dir=' + dispBackend, '--entrypoint=tasks-bearer-api', '--auth-scheme=bearer', '--out=' + path.join(disp, 'contracts/openapi-bearer.json')], repoRoot, env);
    runCmd(goortBin, ['gen', 'sdk', '--check', '--dir=' + dispBackend, '--entrypoint=tasks-bearer-api', '--auth-scheme=bearer', '--out=' + path.join(dispFrontend, 'src/gen/sdk-bearer')], repoRoot, env);

    const tscBreak = runCmd(path.join(dispFrontend, 'node_modules/.bin/tsc'), ['--noEmit'], dispFrontend, {}, true);
    assert.notEqual(tscBreak.exitCode, 0, 'breaking Go DTO rename must fail TS consumer typecheck');
    assert.match(tscBreak.stdout, /src\/App\.tsx.*Property 'title' does not exist/);

    // DEV-04c: goort verify --fast and configured --full on examples/fullstack/backend
    const fastRes = runCmd(goortBin, ['verify', '--fast', '--format=json', '--dir=' + backendDir], repoRoot, env);
    const fastEnv = JSON.parse(fastRes.stdout);
    assert.equal(fastEnv.status, 'PASS');
    assert.equal(fastEnv.data.trustTier, 0);

    const fullRes = runCmd(goortBin, [
      'verify', '--full', '--sequential', '--format=json',
      '--dir=' + backendDir,
      '--entrypoint=tasks-bearer-api',
      '--auth-scheme=bearer',
      '--contracts=' + path.join(backendDir, '.goort/contracts'),
      '--openapi=' + path.join(contractsDir, 'openapi-bearer.json'),
      '--sdk-dir=' + path.join(frontendDir, 'src/gen/sdk-bearer'),
      '--require-stage=snapshot_check,openapi_drift,sdk_drift,typescript_typecheck,go_build_vet_test',
    ], repoRoot, env);
    const fullEnv = JSON.parse(fullRes.stdout);
    assert.equal(fullEnv.status, 'PASS');
    assert.equal(fullEnv.data.trustTier, 0);

    const report = {
      dev04a_deterministicRegen: true,
      generation,
      dev04b_driftDetectedReadOnly: true,
      dev04b_regenRestoresCheck: true,
      dev04b_tsConsumerDetectsBreakingField: true,
      dev04c_fastStatus: fastEnv.status,
      dev04c_fastTrustTier: fastEnv.data.trustTier,
      dev04c_fastStages: fastEnv.data.stageResults.map((s) => ({ stageId: s.stageId, status: s.status })),
      dev04c_fullStatus: fullEnv.status,
      dev04c_fullTrustTier: fullEnv.data.trustTier,
      dev04c_fullStages: fullEnv.data.stageResults.map((s) => ({ stageId: s.stageId, status: s.status })),
      commands,
    };

    fs.mkdirSync(path.dirname(outPath), { recursive: true });
    fs.writeFileSync(outPath, JSON.stringify(report, null, 2) + '\n');
    console.log('drift_and_verify: ALL CHECKS PASSED');
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}

main();
