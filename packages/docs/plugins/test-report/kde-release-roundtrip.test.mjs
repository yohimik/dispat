import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {fetchRelease, installRecords, MissingRelease} from '../experiment-records/download.mjs';
import {prepare, seal, stageCampaign} from '../experiment-records/producer.mjs';
import {archiveName, campaigns, digest, manifestName} from '../experiment-records/records.mjs';
import {experimentReleases} from './experiment-release.ts';
import {kdeRecordFixture} from './kde-record-fixture.mjs';

const legacy = '0.1.0-rc.1';
const kdeVersion = '0.1.0-rc.2';
const carried = '0.1.0-rc.3';
const harness = 'tests/experiments';

async function write(root, relative, bytes) {
  const name = path.join(root, relative);
  await fs.mkdir(path.dirname(name), {recursive: true});
  await fs.writeFile(name, bytes);
}

function publicFixture() {
  const releases = new Map();
  return {
    expose(version, files) {
      releases.set(version, files);
    },
    assets(version) {
      if (!releases.has(version)) throw new MissingRelease(`fixture release ${version} absent`);
      return releases.get(version);
    },
    download(bytes) {
      return bytes;
    },
  };
}

async function campaignInputs(root) {
  const scripts = ['build', 'cells', 'cell', 'experiments', 'mode-image', 'mode-cells', 'mode-cell',
    'mode-experiments', 'build-image', 'build-cells', 'build-cell', 'build-experiments'];
  await write(root, `${harness}/dispat.yaml`, scripts.map((name) => `  ${name}: |\n    echo ${name}\n`).join('\n'));
  await write(root, `${harness}/tools/package.json`, '{"dependencies":{"lerna":"10.1.3"}}');
  for (const file of ['Dockerfile', 'Dockerfile.modes', 'Dockerfile.modes.dockerignore',
    'Dockerfile.llvm', 'Dockerfile.llvm.dockerignore', 'tools/package-lock.json', 'lib/shared.sh',
    'run.sh', 'orphan/input', 'midrelease/input', 'propagation/input', 'timing/input']) {
    await write(root, `${harness}/${file}`, file);
  }
  for (const file of ['scripts/buildx-cache.sh', 'tools/go.mod', 'tools/go.sum',
    'tools/internal/executionmeasurement/input', 'tools/measurement/input',
    'tools/llvmexperiment/input', 'tools/testreport/input']) {
    await write(root, file, file);
  }
}

async function stageFixtures(directory, opts) {
  const specimens = {
    release: ['orphan-dispat', 'orphan-dispat', {experiment: 'orphan'}],
    modes: ['modes-wide-dispat-abc', 'wide:dispat', {experiment: 'modes', modes: {cell: {name: 'wide'}}}],
    builds: ['llvm-smoke-dispat-abc', 'dispat:hybrid:1', {experiment: 'llvm', llvm: {mode: 'hybrid', repetition: 1}}],
  };
  for (const campaign of campaigns) {
    const [cell, expected, verdict] = specimens[campaign];
    const source = path.join(directory, 'synthetic-source', campaign);
    await write(source, `${cell}/verdict.json`, JSON.stringify({...verdict, tool: 'dispat', passed: true, steps: [], checks: []}));
    await write(source, `${cell}/observations.jsonl`, '{"label":"complete"}\n');
    await stageCampaign({directory, version: opts.version, campaign, source, image: opts.imageId,
      startedAt: '2026-12-27T00:00:00Z', endedAt: '2026-12-27T00:01:00Z', expectedCells: [expected]});
  }
}

async function sealAssets(directory, version) {
  const files = await seal(directory, version);
  return new Map(await Promise.all(files.map(async (file) => [path.basename(file), await fs.readFile(file)])));
}

async function writeKDE(root, record, inputs) {
  const directory = path.join(root, harness, 'records', 'kde');
  const recordBytes = Buffer.from(JSON.stringify(record) + '\n');
  const inputsBytes = Buffer.from(JSON.stringify(inputs) + '\n');
  const sha256 = digest(recordBytes);
  await write(directory, 'record.json', recordBytes);
  await write(directory, 'inputs.json', inputsBytes);
  await write(directory, 'SHA256SUMS', `${sha256}  record.json\n${digest(inputsBytes)}  inputs.json\n`);
  return {directory, sha256};
}

test('sealed experiment releases roundtrip KDE, reuse campaigns and reject record drift', async (t) => {
  const scratch = await fs.mkdtemp(path.join(os.tmpdir(), 'kde-release-roundtrip-'));
  t.after(() => fs.rm(scratch, {recursive: true, force: true}));
  const root = path.join(scratch, 'checkout');
  const client = publicFixture();
  const options = (version, previous, requireKde = true) => ({
    root, directory: path.join(scratch, version), version, previous, requireKde,
    alpineVersion: '1.11.0-rc.18', imageId: 'sha256:' + 'a'.repeat(64),
    platform: 'linux/amd64', runner: 'fixture', harnessCommit: 'b'.repeat(40),
  });
  const prior = options(legacy, '0.0.0', false);
  const current = options(kdeVersion, legacy);
  await campaignInputs(root);
  assert.deepEqual(await prepare(client, prior), {release: 'measure', modes: 'measure', builds: 'measure'});
  await stageFixtures(prior.directory, prior);
  const oldFiles = await sealAssets(prior.directory, legacy);
  client.expose(legacy, oldFiles);
  const old = await fetchRelease(client, legacy);
  assert.equal(old.manifest.schemaVersion, 1);
  assert.equal(old.manifest.kde, undefined);
  await assert.rejects(prepare(client, current), /checked-in KDE experiment record is required/);
  await assert.rejects(fs.stat(current.directory), {code: 'ENOENT'});

  const {record, inputs} = kdeRecordFixture();
  const {directory, sha256} = await writeKDE(root, record, inputs);
  assert.deepEqual(await prepare(client, current), {release: 'reuse', modes: 'reuse', builds: 'reuse'});
  const currentFiles = await sealAssets(current.directory, kdeVersion);
  client.expose(kdeVersion, currentFiles);
  const published = await fetchRelease(client, kdeVersion);
  assert.equal(published.manifest.schemaVersion, 2);
  assert.deepEqual(published.manifest.kde, {record, inputs, sha256});
  for (const campaign of campaigns) {
    assert.equal(published.manifest.campaigns[campaign].measuredIn, legacy);
    assert.deepEqual(currentFiles.get(archiveName(campaign)), oldFiles.get(archiveName(campaign)));
  }

  const site = path.join(scratch, 'site');
  await installRecords(published, path.join(scratch, 'installed'));
  await write(site, 'data/experiments-release.json', JSON.stringify(published.manifest));
  const page = await experimentReleases(site, '');
  assert.equal(page.current.version, kdeVersion);
  assert.deepEqual(page.current.kde, {record, sha256});

  const next = options(carried, kdeVersion);
  assert.deepEqual(await prepare(client, next), {release: 'reuse', modes: 'reuse', builds: 'reuse'});
  const carriedFiles = await sealAssets(next.directory, carried);
  client.expose(carried, carriedFiles);
  assert.deepEqual((await fetchRelease(client, carried)).manifest.kde, published.manifest.kde);

  const badManifest = structuredClone(published.manifest);
  const earlierStart = new Date(Date.parse(record.startedAt) - 1000).toISOString();
  badManifest.kde.sha256 = (sha256[0] === '0' ? '1' : '0') + sha256.slice(1);
  client.expose(kdeVersion, new Map(currentFiles).set(manifestName, Buffer.from(JSON.stringify(badManifest))));
  await assert.rejects(fetchRelease(client, kdeVersion), /KDE experiment digest differs from the attached record/);
  client.expose(kdeVersion, currentFiles);

  const recordPath = path.join(directory, 'record.json');
  await fs.appendFile(recordPath, '\n');
  await assert.rejects(prepare(client, current), /SHA256SUMS does not match/);
  await writeKDE(root, {...record, startedAt: earlierStart}, inputs);
  await assert.rejects(prepare(client, current), /sealed KDE experiment record differs from the checked-in record/);
});
