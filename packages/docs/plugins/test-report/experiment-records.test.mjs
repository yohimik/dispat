import assert from 'node:assert/strict';
import {execFile} from 'node:child_process';
import fs from 'node:fs/promises';
import {createServer} from 'node:http';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {fileURLToPath} from 'node:url';
import {promisify} from 'node:util';
import {gunzipSync} from 'node:zlib';
import {compareRelease, fetchRelease, releaseClient} from '../experiment-records/download.mjs';
import {prepare, ready, seal, stageCampaign} from '../experiment-records/producer.mjs';
import {publicVerdict} from '../experiment-records/public-record.mjs';
import {archiveName, campaigns, manifestName, releaseTag} from '../experiment-records/records.mjs';

const cli = fileURLToPath(new URL('../experiment-records/cli.mjs', import.meta.url));
const execute = promisify(execFile);
const facts = {
  alpineVersion: '1.11.0-rc.18',
  imageId: 'sha256:' + 'a'.repeat(64),
  platform: 'linux/amd64',
  runner: 'fixture',
  harnessCommit: 'b'.repeat(40),
};
const initial = '0.1.0-rc.1';
const next = '0.1.0-rc.2';
const specimens = {
  release: ['orphan-dispat', 'orphan-dispat', {experiment: 'orphan'}],
  modes: ['modes-wide-dispat-abc', 'wide:dispat', {experiment: 'modes', modes: {cell: {name: 'wide'}, toolVersions: {'c++': 'recorded compiler'}}}],
  builds: ['llvm-smoke-dispat-abc', 'dispat:hybrid:1', {experiment: 'llvm', llvm: {mode: 'hybrid', repetition: 1}}],
};

async function scratch(t) {
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), 'experiment-records-'));
  t.after(() => fs.rm(directory, {force: true, recursive: true}));
  return directory;
}

async function fixture(t) {
  const releases = new Map();
  const assets = new Map();
  const requests = [];
  let assetID = 0;
  const server = createServer((request, response) => {
    requests.push(request);
    const url = decodeURIComponent(request.url);
    const tag = url.match(/^\/releases\/tags\/(.+)$/)?.[1];
    const asset = url.match(/^\/releases\/assets\/(\d+)$/)?.[1];
    const body = tag ? releases.get(tag) : assets.get(Number(asset));
    if (request.method !== 'GET' || request.headers.authorization) return response.writeHead(400).end();
    if (!body) return response.writeHead(404).end();
    response.writeHead(200).end(Buffer.isBuffer(body) ? body : JSON.stringify(body));
  });
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  t.after(() => new Promise((resolve) => server.close(resolve)));
  const base = `http://127.0.0.1:${server.address().port}`;
  function expose(version, files) {
    const tag = releaseTag(version);
    const uploaded = [...files].map(([name, value]) => {
      const id = ++assetID;
      assets.set(id, value);
      return {id, name, size: value.byteLength, state: 'uploaded'};
    });
    releases.set(tag, {tag_name: tag, draft: false, assets: uploaded});
  }
  return {base, client: releaseClient(base), expose, requests};
}

async function produceCampaign(directory, version, campaign) {
  const [name, expected, verdict] = specimens[campaign];
  const source = path.join(directory, 'source', campaign);
  const cell = path.join(source, name);
  await fs.mkdir(cell, {recursive: true});
  await fs.writeFile(path.join(cell, 'verdict.json'), JSON.stringify({
    ...verdict, tool: 'dispat', passed: true, steps: [], checks: [],
    reason: 'process ran in /home/build/private-test',
    rawLog: 'github_pat_EXAMPLE /home/build/private-test user-host.example',
  }));
  const final = {
    label: 'complete',
    packages: {core: {registry: '1.1.0', state: 'consistent', env: 'Bearer private-value'}},
    path: '/private/fixture/secret',
  };
  await fs.writeFile(path.join(cell, 'observations.jsonl'),
    JSON.stringify({label: 'before', raw: '} in an escaped quote " still belongs to the object'}) +
    '\n' + JSON.stringify(final, null, campaign === 'release' ? 0 : 2) + '\n');
  await stageCampaign({directory, version, campaign, source, image: facts.imageId,
    startedAt: '2026-12-27T00:00:00Z', endedAt: '2026-12-27T00:01:00Z', expectedCells: [expected]});
}

async function inputFiles(root) {
  const scriptNames = ['build', 'cells', 'cell', 'experiments', 'mode-image', 'mode-cells', 'mode-cell',
    'mode-experiments', 'build-image', 'build-cells', 'build-cell', 'build-experiments'];
  const files = {
    'tests/experiments/dispat.yaml': scriptNames.map((name) => `  ${name}: |\n    echo ${name}\n`).join('\n'),
    'tests/experiments/tools/package.json': JSON.stringify({dependencies: {lerna: '10.1.3'}}),
  };
  for (const name of ['Dockerfile', 'Dockerfile.modes', 'Dockerfile.modes.dockerignore',
    'Dockerfile.llvm', 'Dockerfile.llvm.dockerignore', 'tools/package-lock.json', 'lib/shared.sh',
    'run.sh', 'orphan/fixture', 'midrelease/fixture', 'propagation/fixture', 'timing/fixture']) {
    files[`tests/experiments/${name}`] = name;
  }
  for (const name of ['scripts/buildx-cache.sh', 'tools/go.mod', 'tools/go.sum',
    'tools/internal/executionmeasurement/fixture.go', 'tools/measurement/fixture.go',
    'tools/llvmexperiment/fixture.go', 'tools/testreport/fixture.go']) files[name] = name;
  for (const [name, content] of Object.entries(files)) {
    const file = path.join(root, name);
    await fs.mkdir(path.dirname(file), {recursive: true});
    await fs.writeFile(file, content);
  }
}

async function sealed(t, api) {
  const local = await scratch(t);
  const directory = path.join(local, initial);
  const root = path.join(local, 'inputs');
  await inputFiles(root);
  const opts = {root, directory, version: initial, previous: '0.0.0', ...facts};
  assert.deepEqual(await prepare(api.client, opts), {release: 'measure', modes: 'measure', builds: 'measure'});
  for (const campaign of campaigns) await produceCampaign(directory, initial, campaign);
  const paths = await seal(directory, initial);
  const files = new Map(await Promise.all(paths.map(async (file) => [path.basename(file), await fs.readFile(file)])));
  return {local, directory, opts, files};
}

test('reads exact complete assets and installs only public verdicts and final observations', async (t) => {
  const api = await fixture(t);
  const {local, files} = await sealed(t, api);
  api.expose(initial, files);
  const destination = path.join(local, 'experiments');
  const manifest = path.join(local, 'data', 'experiments-release.json');
  const output = path.join(local, 'outputs');
  await fs.mkdir(destination);
  await fs.writeFile(path.join(destination, 'superseded'), 'old file');
  const {stdout} = await execute(process.execPath, [cli, 'docs', initial, '1.11.0-rc.20', destination, manifest, output],
    {env: {...process.env, GITHUB_TOKEN: 'intentionally-unused', EXPERIMENTS_RELEASE_API: api.base}});
  assert.match(stdout, /Read experiment release 0\.1\.0-rc\.1 measured on Alpine 1\.11\.0-rc\.18/);
  assert.deepEqual(JSON.parse(await fs.readFile(manifest)), {
    ...JSON.parse(files.get(manifestName)), documentedAlpineVersion: '1.11.0-rc.20',
  });
  const names = Object.values(specimens).map(([name]) => name).sort();
  assert.deepEqual((await fs.readdir(destination)).sort(), names);
  for (const campaign of campaigns) {
    const payload = gunzipSync(files.get(archiveName(campaign))).toString();
    assert.doesNotMatch(payload, /github_pat_|\/home\/|\/private\/|user-host|Bearer/);
    const observations = JSON.parse(await fs.readFile(path.join(destination, specimens[campaign][0], 'observations.jsonl')));
    assert.deepEqual(observations, {label: 'complete', packages: {core: {registry: '1.1.0', state: 'consistent'}}});
  }
  const lines = await fs.readFile(output, 'utf8');
  assert.match(lines, /REPORT_EXPERIMENTS=orphan-dispat\n/);
  assert.match(lines, /REPORT_MODE_EXPERIMENTS=modes-wide-dispat-abc\n/);
  assert.match(lines, /REPORT_BUILD_EXPERIMENTS=llvm-smoke-dispat-abc\n/);
  assert.match(lines, /REPORT_EXPERIMENTS_VERSION=1\.11\.0-rc\.18\n/);
});

test('only an older measured Alpine version carries a note into the site records', async (t) => {
  const {experimentReleases} = await import('./experiment-release.ts');
  const site = await scratch(t);
  const data = path.join(site, 'data');
  await fs.mkdir(data);
  const campaigns = Object.fromEntries(['release', 'modes', 'builds'].map((name) => [name, {
    alpineVersion: facts.alpineVersion, imageId: facts.imageId, measuredIn: initial,
  }]));
  for (const [documentedAlpineVersion, expected] of [
    ['1.11.0-rc.20', '1.11.0-rc.20'],
    ['1.11.0-rc.18', undefined],
    ['1.11.0-rc.9', undefined],
    ['1.11.0', '1.11.0'],
    ['', undefined],
  ]) {
    await fs.writeFile(path.join(data, 'experiments-release.json'), JSON.stringify({
      version: initial, campaigns, documentedAlpineVersion,
    }));
    const records = await experimentReleases(site, '');
    assert.equal(records.current.alpineVersion, facts.alpineVersion);
    assert.equal(records.current.newerDocumentedAlpineVersion, expected);
  }
});

test('rejects a missing release, missing asset, wrong hash and unknown schema', async (t) => {
  const api = await fixture(t);
  const {files} = await sealed(t, api);
  const load = () => fetchRelease(api.client, initial);
  await assert.rejects(load(), /missing published GitHub release tests\/experiments\/v0\.1\.0-rc\.1/);

  const missing = new Map(files);
  missing.delete(archiveName('modes'));
  api.expose(initial, missing);
  await assert.rejects(load(), /missing release asset experiments-modes\.json\.gz/);

  const wrongHash = new Map(files);
  const wrongBytes = Buffer.from(files.get(archiveName('modes')));
  wrongBytes[10] ^= 0xff;
  wrongHash.set(archiveName('modes'), wrongBytes);
  api.expose(initial, wrongHash);
  await assert.rejects(load(), /experiments-modes\.json\.gz: SHA-256 or size does not match/);

  const wrongSchema = new Map(files);
  const manifest = JSON.parse(files.get(manifestName));
  wrongSchema.set(manifestName, Buffer.from(JSON.stringify({...manifest, schemaVersion: 999})));
  api.expose(initial, wrongSchema);
  await assert.rejects(load(), /unknown experiment manifest schema/);

  api.expose(initial, files);
  assert.equal((await load()).manifest.campaigns.release.alpineVersion, facts.alpineVersion);
});

test('carries forward exact bytes and measures just the changed campaign', async (t) => {
  const api = await fixture(t);
  const {local, files} = await sealed(t, api);
  api.expose(initial, files);

  // The host-side mutation is only a staged copy of the input, without any real measurement.
  const source = path.join(local, 'source');
  await inputFiles(source);
  await fs.appendFile(path.join(source, 'tests', 'experiments', 'Dockerfile.modes'), '\n# changed mode input\n');
  const directory = path.join(local, next);
  assert.deepEqual(await prepare(api.client, {root: source, directory, version: next, previous: initial, ...facts}),
    {release: 'reuse', modes: 'measure', builds: 'reuse'});
  assert.equal(await ready(directory, next, 'release'), true);
  assert.equal(await ready(directory, next, 'modes'), false);
  await produceCampaign(directory, next, 'modes');
  await seal(directory, next);
  const manifest = JSON.parse(await fs.readFile(path.join(directory, 'assets', manifestName)));
  assert.equal(manifest.campaigns.modes.measuredIn, next);
  for (const campaign of ['release', 'builds']) {
    assert.equal(manifest.campaigns[campaign].measuredIn, initial);
    assert.deepEqual(await fs.readFile(path.join(directory, 'assets', archiveName(campaign))), files.get(archiveName(campaign)));
  }
});

test('resumes sealed measurements and complete publications without invoking publish', async (t) => {
  const api = await fixture(t);
  const {local, directory, opts, files} = await sealed(t, api);
  const allSealed = {release: 'sealed', modes: 'sealed', builds: 'sealed'};
  const noRequests = api.requests.length;
  assert.deepEqual(await prepare(api.client, opts), allSealed);
  assert.equal(api.requests.length, noRequests);
  for (const campaign of campaigns) assert.equal(await ready(directory, initial, campaign), true);
  const assets = path.join(directory, 'assets');
  const partial = new Map([[manifestName, files.get(manifestName)]]);
  api.expose(initial, partial);
  assert.equal(await compareRelease(api.client, initial, assets), false);
  await assert.rejects(prepare(api.client, {...opts, directory: path.join(local, 'partial')}), /missing release asset/);
  const mismatched = new Map([[manifestName, Buffer.from('{}')]]);
  api.expose(initial, mismatched);
  await assert.rejects(compareRelease(api.client, initial, assets), /published bytes differ from the sealed bundle/);

  api.expose(initial, files);
  const fresh = path.join(local, 'fresh-runner');
  assert.deepEqual(await prepare(api.client, {...opts, directory: fresh}), allSealed);
  await seal(fresh, initial);
  assert.equal(await compareRelease(api.client, initial, path.join(fresh, 'assets')), true);
  assert.equal(api.requests.every((request) => request.method === 'GET'), true);
});

// Two analysis entries of the timing-six-dispat cell from the candidate
// release experiments of run 52604562881, with the nominal-work inputs cut
// down to two packages.
const measuredAnalysis = [
  {
    id: 'nominal-work', formula: 'W_nom = sum_i d_i',
    inputs: {
      'core:build': {source: 'measurement', pointer: '/graph/vertices/4/durationInputs'},
      'core:publish': {source: 'measurement', pointer: '/graph/vertices/5/durationInputs'},
      'ui:build': {source: 'measurement', pointer: '/graph/vertices/10/durationInputs'},
      'ui:publish': {source: 'measurement', pointer: '/graph/vertices/11/durationInputs'},
    },
    value: 2.5597592849999997, unit: 'nominal-seconds', status: 'computed', reasons: [],
    model: 'descriptive', clockMethod: 'nominal-seconds',
  },
  {
    id: 'nominal-critical-path', formula: 'F_i = d_i + max_{j -> i} F_j; L_nom = max_i F_i',
    inputs: {E: {source: 'measurement', pointer: '/graph/edges'}, d: {source: 'measurement', pointer: '/graph/vertices'}},
    value: 1.1722559819999998, unit: 'nominal-seconds', status: 'computed', reasons: [],
    model: 'descriptive', clockMethod: 'nominal-seconds', criticalPath: ['core:build', 'ui:build', 'ui:publish'],
  },
];

function measuredVerdict(inputs) {
  const analysis = inputs === undefined ? measuredAnalysis : [{...measuredAnalysis[0], inputs}];
  return {experiment: 'timing', tool: 'dispat', scenario: 'six', passed: true, executionMeasurement: {analysis}};
}

test('keeps task ids of the form package:stage as entry names', () => {
  const inputs = {
    'core:build': {source: 'measurement', pointer: '/graph/vertices/0/durationInputs'},
    'leaf01:publish': {source: 'measurement', pointer: '/graph/vertices/1/durationInputs'},
    '@scope/chain3:publish': {source: 'measurement', pointer: '/graph/vertices/2/durationInputs'},
    'app:readExperiments': {source: 'measurement', pointer: '/graph/vertices/3/durationInputs'},
  };
  assert.deepEqual(publicVerdict(measuredVerdict(inputs)).executionMeasurement.analysis[0].inputs, inputs);
});

test('projects a measured release record whose analysis names tasks', () => {
  const clean = publicVerdict({...measuredVerdict(), rawLog: 'stays local'});
  assert.deepEqual(clean, measuredVerdict());
});

test('still refuses entry names that look like paths, URLs or credentials', () => {
  for (const name of [
    'C:/Users/build/output', 'C:\\Users\\build', 'c:/tmp', 'https://host.example/build', 'http://host.example',
    'https://user:secret@host.example/x', 'file:///etc/passwd', 'urn:sha256:abc', 'core:build/x', 'core:build:extra',
    'core:', ':build', 'core:1build', '/tmp/core:build', 'packages/../core:build', 'ghp_example:build',
    'github_pat_example:build', 'user@host.example:/srv/repo', 'core build',
  ]) {
    assert.throws(() => publicVerdict(measuredVerdict({[name]: {source: 'measurement', pointer: '/graph/vertices'}})),
      /an experiment public record contains an invalid entry name/, name);
  }
});
