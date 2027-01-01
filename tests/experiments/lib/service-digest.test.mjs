import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {fileURLToPath} from 'node:url';

import {readKdeCheckout} from '../../../packages/docs/plugins/experiment-records/kde.mjs';
import {archiveName, campaigns, digest, manifestName, newManifest, packArchive} from '../../../packages/docs/plugins/experiment-records/records.mjs';

const driver = fileURLToPath(new URL('./release-records.sh', import.meta.url));
const service = '1.11.0-rc.23';
const alpine = '1.11.0-rc.22';
// Published dispat rc.23 asset and the executable in Alpine rc.22, linux/amd64.
const expected = 'f1bab283cab274c5215ffbef08fa6fd2d4cc3cf963e4fde0c8ae05901b71802f';
const obsolete = 'b'.repeat(64);
const tag = 'services/dispat/v' + service;
const asset = {name: 'dispat-linux-amd64', digest: 'sha256:' + expected, state: 'uploaded', size: 123, id: 1};
const metadata = {tag_name: tag, draft: false, assets: [{...asset, name: 'dispat-linux-arm64', digest: 'sha256:' + obsolete}, asset]};

async function fixture(t) {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'experiment-service-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const cli = path.join(root, 'packages/docs/plugins/experiment-records');
  await fs.mkdir(cli, {recursive: true});
  await fs.writeFile(path.join(cli, 'cli.mjs'), `
    import fs from 'node:fs';
    const args = process.argv.slice(2);
    fs.appendFileSync(process.env.ROOT + '/calls', JSON.stringify(args) + '\\n');
    if (args[0] === 'prepare') console.log('release ' + process.env.DECISION);
  `);
  const preload = path.join(root, 'service.mjs');
  await fs.writeFile(preload, `
    import assert from 'node:assert/strict';
    globalThis.fetch = async (target) => {
      assert.equal(String(target), ${JSON.stringify('https://api.github.com/repos/yohimik/dispat/releases/tags/' + encodeURIComponent(tag))});
      return Response.json(JSON.parse(process.env.METADATA), {status: Number(process.env.HTTP)});
    };
  `);
  const shell = (name, body) => fs.writeFile(path.join(root, name), '#!/bin/sh\nset -eu\n' + body + '\n', {mode: 0o700});
  await shell('git', 'echo "$ROOT"');
  await shell('dispat', '[ "$2" = build ]');
  await shell('docker', `
    case "$1" in
      pull) [ "$4" = yohimik/dispat-alpine:${alpine} ] ;;
      image)
        case "$4" in
          *Architecture*) echo "$PLATFORM" ;;
          *) if [ "$5" = dispat-experiments ]; then echo prepared-id; else echo alpine-id; fi ;;
        esac ;;
      run)
        case "$5" in
          alpine-id|yohimik/dispat-alpine:*) hash=$SHIPPED ;;
          prepared-id|dispat-experiments) hash=$PREPARED ;;
          *) exit 88 ;;
        esac
        echo "$hash  /usr/local/bin/dispat"
        exit "$HASH_STATUS" ;;
      *) exit 89 ;;
    esac
  `);
  const calls = path.join(root, 'calls');
  const output = path.join(root, 'output');
  return async (changes = {}, operation = 'prepare') => {
    await fs.writeFile(calls, '');
    await fs.writeFile(output, '');
    const {status, stderr} = spawnSync('sh', [driver, operation], {
      encoding: 'utf8', cwd: root,
      env: {
        PATH: root + path.delimiter + process.env.PATH, ROOT: root, NODE_OPTIONS: '--import=' + preload,
        GITHUB_SHA: 'c'.repeat(40), DISPAT_NEW_VERSION: '0.1.0-rc.4', DISPAT_OLD_VERSION: '0.1.0-rc.3',
        DISPAT_OUTPUT: output, DISPAT_WORKSPACE_DISPAT_RELEASING: 'false',
        DISPAT_WORKSPACE_DISPAT_VERSION: service, DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION: alpine,
        METADATA: JSON.stringify(metadata), HTTP: '200', DECISION: 'reuse', HASH_STATUS: '0',
        SHIPPED: expected, PREPARED: expected, PLATFORM: 'linux/amd64', ...changes,
      },
    });
    const trace = (await fs.readFile(calls, 'utf8')).trim();
    return {status, stderr, output: await fs.readFile(output, 'utf8'), calls: trace ? trace.split('\n').map(JSON.parse) : []};
  };
}

test('the intended CLI digest and Alpine package version travel independently through release stages', async (t) => {
  const invoke = await fixture(t);
  for (const decision of ['measure', 'reuse', 'sealed']) {
    const {status, stderr, output, calls} = await invoke({DECISION: decision});
    assert.equal(status, 0, stderr);
    assert.equal(calls.length, 1);
    assert.equal(calls[0][0], 'prepare');
    assert.equal(calls[0][5], alpine);
    assert.deepEqual(calls[0].slice(-2), [service, expected]);
    assert.ok(output.split('\n').includes('EXPERIMENTS_SERVICE_SHA256=' + expected));
    assert.equal(output.includes('EXPERIMENTS_COMMON_IMAGE_ID=prepared-id'), decision === 'measure');
  }
  for (const stage of ['release', 'builds', 'modes', 'seal']) {
    const {status, stderr, calls} = await invoke({DISPAT_OUTPUT_EXPERIMENTS_SERVICE_SHA256: expected}, stage);
    assert.equal(status, 0, stderr);
    assert.equal(calls.length, 1);
    assert.equal(calls[0][0], stage === 'seal' ? 'seal' : 'ready');
    assert.deepEqual(calls[0].slice(-2), [service, expected]);
  }
});

test('two matching old executables never reach prepare, even on a reuse or sealed return', async (t) => {
  const invoke = await fixture(t);
  for (const decision of ['measure', 'reuse', 'sealed']) {
    const result = await invoke({DECISION: decision, SHIPPED: obsolete, PREPARED: obsolete});
    assert.equal(result.status, 1, result.stderr);
    assert.match(result.stderr, /Alpine.*dispat-linux-amd64/);
    for (const field of [alpine, service, obsolete, expected]) assert.ok(result.stderr.includes(field), result.stderr);
    assert.deepEqual(result.calls, []);
    assert.equal(result.output, '');
  }
  const drift = await invoke({DECISION: 'measure', PREPARED: obsolete});
  assert.equal(drift.status, 1, drift.stderr);
  assert.match(drift.stderr, /experiments image/);
  for (const field of [alpine, service, obsolete, expected]) assert.ok(drift.stderr.includes(field), drift.stderr);
  assert.equal(drift.output, '');
});

test('missing or ambiguous release and image evidence refuses preparation', async (t) => {
  const invoke = await fixture(t);
  for (const invalid of [
    {HTTP: '404'}, {DISPAT_WORKSPACE_DISPAT_VERSION: ''}, {PLATFORM: 'linux/arm64'}, {HASH_STATUS: '7'},
    ...[
      {tag_name: 'services/dispat/v' + alpine}, {draft: true}, {assets: []}, {assets: [asset, asset]},
      {assets: [{...asset, digest: null}]}, {assets: [{...asset, digest: 'sha256:short'}]},
      {assets: [{...asset, state: 'new'}]},
    ].map((change) => ({METADATA: JSON.stringify({...metadata, ...change})})),
  ]) {
    const {status, calls, output} = await invoke(invalid);
    assert.ok(status > 0, JSON.stringify(invalid));
    assert.deepEqual(calls, []);
    assert.equal(output, '');
  }
});

// A fresh shell per stage. The checkout CLI reads real local campaign archives,
// but all release metadata and downloads come from this private fixture.
async function resumeFixture(t) {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'experiment-resume-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const version = '0.1.0-rc.4';
  const directory = path.join(root, 'coverage/experiment-releases', version);
  const assets = path.join(directory, 'assets');
  const plugins = fileURLToPath(new URL('../../../packages/docs/plugins/', import.meta.url));
  await fs.mkdir(assets, {recursive: true});
  await fs.mkdir(path.join(root, 'packages/docs'), {recursive: true});
  await fs.symlink(plugins, path.join(root, 'packages/docs/plugins'), 'dir');
  const imageId = 'sha256:' + 'c'.repeat(64);
  const facts = {alpineVersion: alpine, imageId, platform: 'linux/amd64', runner: 'fixture'};
  const plan = {version, facts, service: {serviceVersion: service, serviceSha256: expected},
    kde: await readKdeCheckout(fileURLToPath(new URL('../records/kde/', import.meta.url))), retained: {}, hashes: {}};
  for (const [campaign, name, experiment] of [
    ['release', 'orphan-dispat', 'orphan'], ['modes', 'modes-wide-dispat', 'modes'], ['builds', 'llvm-smoke-dispat', 'llvm'],
  ]) {
    const verdict = {experiment, tool: 'dispat', dispat: 'dispat ' + service + ' (linux_amd64)', passed: true};
    if (campaign === 'release') verdict.binarySha256 = expected;
    else verdict[experiment] = {binarySha256: expected};
    const bytes = packArchive(campaign, [{name, verdict, observation: null}]);
    plan.hashes[campaign] = digest(Buffer.from(campaign));
    plan.retained[campaign] = {...facts, archive: archiveName(campaign), bytes: bytes.length, sha256: digest(bytes),
      inputSha256: plan.hashes[campaign], experimentsImageId: imageId, harnessCommit: 'd'.repeat(40),
      tools: {lerna: '10.1.3'}, cells: [name], startedAt: '2026-12-27T00:00:00Z', endedAt: '2026-12-27T00:01:00Z',
      measuredIn: '0.1.0-rc.3'};
    await fs.writeFile(path.join(assets, archiveName(campaign)), bytes);
  }
  await fs.writeFile(path.join(directory, 'plan.json'), JSON.stringify(plan));
  const preload = path.join(root, 'offline.mjs');
  await fs.writeFile(preload, `
    import fs from 'node:fs';
    const names = JSON.parse(process.env.NAMES);
    const get = name => fs.readFileSync(process.env.ASSETS + '/' + name);
    globalThis.fetch = async target => {
      const url = decodeURIComponent(String(target));
      fs.appendFileSync('requests', url + '\\n');
      if (url.endsWith('/tags/${tag}')) return Response.json(JSON.parse(process.env.METADATA));
      const tag = 'tests/experiments/v${version}';
      if (url.endsWith('/tags/' + tag)) {
        if (process.env.PUBLISHED !== 'yes') return new Response(null, {status: 404});
        return Response.json({tag_name: tag, draft: false, assets: names.map((name, i) =>
          ({id: i + 1, name, size: get(name).length, state: 'uploaded'}))});
      }
      const id = Number(url.split('/assets/')[1]);
      if (names[id - 1]) return new Response(get(names[id - 1]));
      throw new Error('unexpected fixture request');
    };
  `);
  await fs.writeFile(path.join(root, 'git'), '#!/bin/sh\necho "$ROOT"\n', {mode: 0o700});
  for (const name of ['dispat', 'docker']) {
    await fs.writeFile(path.join(root, name), '#!/bin/sh\necho unexpected >> launches\nexit 88\n', {mode: 0o700});
  }
  const output = path.join(root, 'output');
  const invoke = async (operation, overrides = {}) => {
    await fs.writeFile(path.join(root, 'requests'), '');
    await fs.writeFile(output, '');
    const {status, stderr} = spawnSync('sh', [driver, operation], {cwd: root, encoding: 'utf8', env: {
      PATH: root + path.delimiter + process.env.PATH, ROOT: root, NODE_OPTIONS: '--import=' + preload,
      DISPAT_NEW_VERSION: version, DISPAT_STAGE: 'publish', DISPAT_OUTPUT: output, ASSETS: assets,
      DISPAT_WORKSPACE_DISPAT_VERSION: service, DISPAT_WORKSPACE_DISPAT_RELEASING: 'false',
      DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION: alpine, METADATA: JSON.stringify(metadata),
      NAMES: JSON.stringify([manifestName, ...campaigns.map(archiveName)]), ...overrides,
    }});
    await assert.rejects(fs.stat(path.join(root, 'launches')), {code: 'ENOENT'});
    return {status, stderr, output: await fs.readFile(output, 'utf8'),
      requests: await fs.readFile(path.join(root, 'requests'), 'utf8')};
  };
  return {invoke, assets, plan, version, directory};
}

test('retained campaigns and their seal resume without prepare output in an experiments-only release', async (t) => {
  const {invoke, assets} = await resumeFixture(t);
  for (const state of ['retained', 'sealed']) {
    for (const operation of [...campaigns, 'seal']) {
      const result = await invoke(operation);
      assert.equal(result.status, 0, state + ' ' + operation + ': ' + result.stderr);
      assert.ok(result.requests.includes('/tags/' + tag));
      if (operation === 'seal') assert.ok(result.output.includes(path.join(assets, manifestName)));
    }
  }
});

test('a sealed resume checks the published digest even when local records agree with each other', async (t) => {
  const {invoke, assets, plan, version} = await resumeFixture(t);
  await fs.writeFile(path.join(assets, manifestName), JSON.stringify(newManifest(version, plan.retained, plan.kde)));
  const stale = JSON.stringify({...metadata, assets: [{...asset, digest: 'sha256:' + obsolete}]});
  for (const operation of [...campaigns, 'seal']) {
    const result = await invoke(operation, {METADATA: stale});
    assert.equal(result.status, 1, result.stderr);
    assert.ok(result.requests.includes('/tags/' + tag));
    for (const field of [alpine, service, obsolete, expected]) assert.ok(result.stderr.includes(field), result.stderr);
    assert.equal(result.output, '');
  }
});

test('a resumed campaign cannot substitute a local plan for published evidence or a prepared image', async (t) => {
  const {invoke, directory, plan} = await resumeFixture(t);
  const invalid = await invoke('release', {METADATA: JSON.stringify({...metadata, assets: []})});
  assert.equal(invalid.status, 1, invalid.stderr);
  assert.match(invalid.stderr, /dispat-linux-amd64/);
  const malformed = await invoke('release', {DISPAT_OUTPUT_EXPERIMENTS_SERVICE_SHA256: 'invalid'});
  assert.equal(malformed.status, 1, malformed.stderr);
  assert.match(malformed.stderr, /invalid planned service digest/);
  assert.equal(malformed.requests, '');
  delete plan.retained.release;
  await fs.writeFile(path.join(directory, 'plan.json'), JSON.stringify(plan));
  const missingImage = await invoke('release');
  assert.ok(missingImage.status > 0);
  assert.match(missingImage.stderr, /the common experiment image was not prepared/);
  assert.equal(missingImage.output, '');
});

test('published verification and adopted publication compare the sealed assets without prepare output', async (t) => {
  const {invoke, assets, plan, version, directory} = await resumeFixture(t);
  await fs.writeFile(path.join(assets, manifestName), JSON.stringify(newManifest(version, plan.retained, plan.kde)));
  await fs.unlink(path.join(directory, 'plan.json'));
  for (const operation of ['verify', 'publish']) {
    const result = await invoke(operation, {PUBLISHED: 'yes', DISPAT_WORKSPACE_DISPAT_VERSION: ''});
    assert.equal(result.status, 0, result.stderr);
    assert.ok(result.requests.includes('/tags/tests/experiments/v' + version));
    assert.ok(!result.requests.includes('/tags/' + tag));
  }
});
