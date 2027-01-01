import assert from 'node:assert/strict';
import {execFile} from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {fileURLToPath} from 'node:url';
import {promisify} from 'node:util';
import {MissingRelease} from '../experiment-records/download.mjs';
import {prepare, ready, seal, stageCampaign} from '../experiment-records/producer.mjs';
import {campaigns, digest, manifestName, packArchive, unpackArchive} from '../experiment-records/records.mjs';

const alpineVersion = '1.11.0-rc.22';
const serviceVersion = '1.11.0-rc.23';
const serviceSha256 = 'a'.repeat(64);
const oldSha256 = 'b'.repeat(64);
const selfReport = `dispat ${serviceVersion} (linux_amd64)`;
const version = '0.1.0-rc.3';
const image = 'sha256:' + 'c'.repeat(64);
const cli = fileURLToPath(new URL('../experiment-records/cli.mjs', import.meta.url));

async function setup(t) {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'experiment-service-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const directory = path.join(root, 'staged');
  const scripts = ['build', 'cells', 'cell', 'experiments', 'mode-image', 'mode-cells', 'mode-cell',
    'mode-experiments', 'build-image', 'build-cells', 'build-cell', 'build-experiments'];
  const files = {
    'tests/experiments/dispat.yaml': scripts.map((name) => `  ${name}: |\n    echo ${name}\n`).join('\n'),
    'tests/experiments/tools/package.json': '{"dependencies":{"lerna":"10.1.3"}}',
  };
  for (const file of ['Dockerfile', 'Dockerfile.modes', 'Dockerfile.modes.dockerignore',
    'Dockerfile.llvm', 'Dockerfile.llvm.dockerignore', 'tools/package-lock.json', 'lib/shared.sh',
    'run.sh', 'orphan/input', 'midrelease/input', 'propagation/input', 'timing/input']) {
    files[`tests/experiments/${file}`] = file;
  }
  for (const file of ['scripts/buildx-cache.sh', 'tools/go.mod', 'tools/go.sum',
    'tools/internal/executionmeasurement/input', 'tools/measurement/input',
    'tools/llvmexperiment/input', 'tools/testreport/input']) files[file] = file;
  for (const [file, text] of Object.entries(files)) {
    await fs.mkdir(path.dirname(path.join(root, file)), {recursive: true});
    await fs.writeFile(path.join(root, file), text);
  }
  const published = new Map();
  const client = {
    assets(tag) {
      if (!published.has(tag)) throw new MissingRelease(tag);
      return published.get(tag);
    },
    download: (bytes) => bytes,
  };
  const options = {root, directory, version, previous: '0.0.0', alpineVersion, serviceVersion, serviceSha256,
    platform: 'linux/amd64', runner: 'fixture', imageId: image, harnessCommit: '1'.repeat(40)};
  await prepare(client, options);
  return {directory, options, client, published};
}

async function stage(directory, campaign, {dispat = selfReport, binarySha256 = serviceSha256,
  tool = 'dispat', nested = dispat, workload = 'llvm', viaCli = false, extra = {}} = {}) {
  const fields = {binaryId: `shipped:${alpineVersion}`, binarySha256};
  const toolVersions = {dispat: nested};
  const cell = {
    release: [`orphan-${tool}`, `orphan-${tool}`, {experiment: 'orphan', ...fields}],
    modes: [`modes-wide-${tool}-abc`, `wide:${tool}`, {experiment: 'modes',
      modes: {...fields, cell: {name: 'wide'}, toolVersions}}],
    builds: [`${workload}-smoke-${tool}-abc`, `${tool}:distributed:1`, {experiment: workload,
      [workload === 'llvm' ? 'llvm' : 'linuxKernel']: {...fields, toolVersions, mode: 'distributed', repetition: 1}}],
  }[campaign];
  const [name, expected, verdict] = cell;
  const source = path.join(directory, 'source', name);
  await fs.mkdir(path.join(source, name), {recursive: true});
  await fs.writeFile(path.join(source, name, 'verdict.json'), JSON.stringify({...verdict, dispat, tool, passed: true, ...extra}));
  if (viaCli) {
    return promisify(execFile)(process.execPath, [cli, 'stage', version, directory, campaign, source, image,
      '2026-12-27T00:00:00Z', '2026-12-27T00:01:00Z', expected, serviceVersion, serviceSha256]);
  }
  await stageCampaign({directory, version, campaign, source, image, expectedCells: [expected],
    startedAt: '2026-12-27T00:00:00Z', endedAt: '2026-12-27T00:01:00Z'});
}

async function stagedRelease(t) {
  const fixture = await setup(t);
  const {directory, options, published} = fixture;
  for (const campaign of campaigns) await stage(directory, campaign);
  const files = new Map();
  for (const file of await seal(directory, version)) files.set(path.basename(file), await fs.readFile(file));
  published.set(version, files);
  const next = {...options, version: '0.1.0-rc.4', previous: version, directory: directory + '-next'};
  return {...fixture, files, next};
}

test('Alpine rc.22 can ship CLI rc.23 and reuse the verified records', async (t) => {
  const {files, client, next} = await stagedRelease(t);
  const manifest = JSON.parse(files.get(manifestName));
  for (const campaign of campaigns) assert.equal(manifest.campaigns[campaign].alpineVersion, alpineVersion);
  assert.deepEqual(await prepare(client, next), {release: 'reuse', modes: 'reuse', builds: 'reuse'});
  assert.equal(await ready(next.directory, next.version, 'release'), true);
  await seal(next.directory, next.version);
});

test('each arm must report the planned CLI version and digest, even when both image copies agree', async (t) => {
  const {directory} = await setup(t);
  for (const campaign of campaigns) {
    await assert.rejects(stage(directory, campaign, {dispat: `dispat ${alpineVersion} (linux_amd64)`,
      binarySha256: oldSha256}), /service version/);
    await assert.rejects(stage(directory, campaign, {binarySha256: oldSha256}), (error) => {
      assert.match(error.message, /service digest/);
      for (const field of [alpineVersion, serviceVersion, oldSha256, serviceSha256]) {
        assert.ok(error.message.includes(field), error.message);
      }
      return true;
    });
    await assert.rejects(stage(directory, campaign, {tool: 'nx', binarySha256: ''}), /service digest/);
  }
  await assert.rejects(stage(directory, 'modes', {nested: 'dispat 1.0.0 (linux_amd64)'}), /service version/);
  await assert.rejects(stage(directory, 'builds', {workload: 'linux-kernel', binarySha256: oldSha256}), /service digest/);
});

test('the release CLI verifies both build workloads and refuses ambiguous identity evidence', async (t) => {
  const {directory} = await setup(t);
  for (const [campaign, workload] of [['release'], ['modes'], ['builds', 'llvm'], ['builds', 'linux-kernel']]) {
    const options = {viaCli: true, workload};
    await stage(directory, campaign, options);
    await assert.rejects(stage(directory, campaign, {...options, binarySha256: oldSha256}), /service digest/);
    if (campaign === 'release') continue;
    await assert.rejects(stage(directory, campaign, {...options, nested: 'dispat 1.0.0 (linux_amd64)'}), /service version/);
    if (campaign !== 'builds') continue;
    const other = workload === 'llvm' ? 'linuxKernel' : 'llvm';
    const extra = {[other]: {binarySha256: oldSha256, mode: 'distributed', repetition: 1}};
    await assert.rejects(stage(directory, campaign, {...options, extra}), /ambiguous build/);
  }
});

test('a change to either planned service input invalidates all three campaign fingerprints', async (t) => {
  const {client, next} = await stagedRelease(t);
  for (const change of [{serviceSha256: oldSha256}, {serviceVersion: '1.11.0-rc.24'}]) {
    const opts = {...next, ...change, directory: next.directory + Object.keys(change)[0]};
    assert.deepEqual(await prepare(client, opts), {release: 'measure', modes: 'measure', builds: 'measure'});
    for (const campaign of campaigns) assert.equal(await ready(opts.directory, opts.version, campaign), false);
  }
});

test('repacked stale records fail on reuse, published resume, local resume, ready and seal', async (t) => {
  const {directory, files, client, next, options} = await stagedRelease(t);
  const manifest = JSON.parse(files.get(manifestName));
  const record = manifest.campaigns.builds;
  const records = unpackArchive('builds', record, files.get(record.archive));
  records[0].verdict.llvm.binarySha256 = oldSha256;
  const bytes = packArchive('builds', records);
  Object.assign(record, {bytes: bytes.length, sha256: digest(bytes)});
  files.set(record.archive, bytes);
  files.set(manifestName, Buffer.from(JSON.stringify(manifest)));
  await assert.rejects(prepare(client, next), /service digest/);
  await assert.rejects(prepare(client, {...options, directory: directory + '-resume'}), /service digest/);
  for (const [name, data] of files) await fs.writeFile(path.join(directory, 'assets', name), data);
  await assert.rejects(prepare(client, options), /service digest/);
  await assert.rejects(ready(directory, version, 'builds'), /service digest/);
  await assert.rejects(seal(directory, version), /service digest/);
});

test('the release CLI refuses a missing or changed executable identity before returning ready', async (t) => {
  const {directory} = await stagedRelease(t);
  const args = [cli, 'ready', version, directory, 'release'];
  const invoke = (...identity) => promisify(execFile)(process.execPath, [...args, ...identity]);
  await invoke(serviceVersion, serviceSha256);
  for (const identity of [[], [serviceVersion, ''], [serviceVersion, oldSha256], [alpineVersion, serviceSha256]]) {
    await assert.rejects(invoke(...identity), (error) => error.code === 1 && /service/.test(error.stderr));
  }
});
