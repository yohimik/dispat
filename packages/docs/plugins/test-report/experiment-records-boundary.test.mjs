import assert from 'node:assert/strict';
import {execFile} from 'node:child_process';
import fs from 'node:fs/promises';
import {createServer} from 'node:http';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {promisify} from 'node:util';
import {fetchRelease, installRecords, releaseClient} from '../experiment-records/download.mjs';
import {prepare, seal, stageCampaign} from '../experiment-records/producer.mjs';
import {publicVerdict} from '../experiment-records/public-record.mjs';
import {campaigns, releaseTag} from '../experiment-records/records.mjs';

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
    'Dockerfile.llvm', 'Dockerfile.llvm.dockerignore', 'Dockerfile.kernel', 'Dockerfile.kernel.dockerignore', 'tools/package-lock.json', 'lib/shared.sh',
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

const kernelBackends = ['x86_64', 'arm64'];
const sha256 = 'c'.repeat(64);
const privatePath = 'operator-workspace/job.json';

function kernel(profile, repetition) {
  const full = profile === 'full';
  const outputs = ['vmlinux.stripped', 'boot-image', '.config'];
  const buildTargets = ['vmlinux', 'architecture-boot-image'];
  if (full) {
    outputs.push('Module.symvers', 'modules.order', 'modules-manifest.json', 'sample-module.ko.stripped');
    buildTargets.splice(1, 0, 'modules');
  }
  return {
    status: 'completed', mode: 'hybrid', profile, repetition, sourceRevision: '1253a6aa5d104312bf0992afacc15220ae35bdf9',
    topology: 'two executor processes, isolated checkouts, one host', cache: 'cold', executorCount: 2, jobsPerExecutor: 2,
    buildTargets, backends: kernelBackends, seconds: 123.456, nodes: ['node-1', 'node-2'],
    kernelVersion: '6.18.59', configuration: full ? 'allmodconfig' : 'defconfig',
    omissions: full ? [] : ['partial smoke profile excludes all kernel modules'],
    configDigests: Object.fromEntries(kernelBackends.map((backend) => [backend, sha256])),
    moduleCounts: Object.fromEntries(kernelBackends.map((backend) => [backend, full ? 3000 : 0])),
    artifacts: kernelBackends.flatMap((backend) =>
      outputs.map((output) => ({package: 'kernel-' + backend, path: output, sha256, bytes: 123}))),
  };
}

async function sealedKernel(t, api) {
  const local = await scratch(t);
  const directory = path.join(local, initial);
  const root = path.join(local, 'inputs');
  await inputFiles(root);
  await prepare(api.client, {root, directory, version: initial, previous: '0.0.0', ...facts});
  for (const campaign of ['release', 'modes']) await produceCampaign(directory, initial, campaign);
  const source = path.join(local, 'raw');
  for (const [profile, repetition] of [['smoke', 1], ['full', 2]]) {
    const folder = path.join(source, 'linux-kernel-' + profile + '-dispat');
    await fs.mkdir(folder, {recursive: true});
    await fs.writeFile(path.join(folder, 'verdict.json'), JSON.stringify({
      experiment: 'linux-kernel', tool: 'dispat', passed: true, checks: [], steps: [],
      linuxKernel: kernel(profile, repetition),
    }));
  }
  await stageCampaign({directory, version: initial, campaign: 'builds', source, image: facts.imageId,
    startedAt: '2026-12-27T00:00:00Z', endedAt: '2026-12-27T00:01:00Z',
    expectedCells: ['dispat:hybrid:1', 'dispat:hybrid:2']});
  const files = new Map(await Promise.all((await seal(directory, initial)).map(async (file) =>
    [path.basename(file), await fs.readFile(file)])));
  api.expose(initial, files);
  const destination = path.join(local, 'installed');
  await installRecords(await fetchRelease(api.client, initial), destination);
  return destination;
}

test('sealed Linux kernel records retain the exact maps and artifact outputs of both profiles', async (t) => {
  const destination = await sealedKernel(t, await fixture(t));
  for (const [profile, repetition] of [['smoke', 1], ['full', 2]]) {
    const verdict = JSON.parse(await fs.readFile(path.join(destination, 'linux-kernel-' + profile + '-dispat', 'verdict.json')));
    assert.deepEqual(verdict.linuxKernel, kernel(profile, repetition));
  }
  const sample = kernel('smoke', 1);
  const clean = publicVerdict({linuxKernel: {...sample,
    configDigests: {...sample.configDigests, accidental: sha256},
    moduleCounts: {...sample.moduleCounts, accidental: 9}}}).linuxKernel;
  assert.deepEqual(clean.configDigests, sample.configDigests);
  assert.deepEqual(clean.moduleCounts, sample.moduleCounts);
});

const reader = process.env.DISPAT_DOCS_TESTREPORT;
test('the Go reader accepts installed profiles and refuses a missing backend', {skip: !reader}, async (t) => {
  const destination = await sealedKernel(t, await fixture(t));
  for (const profile of ['smoke', 'full']) {
    const prefix = 'linux-kernel-' + profile;
    const {stdout} = await execute(reader, ['experiments', '-markdown', '-prefix', prefix, destination]);
    assert.match(stdout, new RegExp(profile));
  }
  const file = path.join(destination, 'linux-kernel-smoke-dispat', 'verdict.json');
  const verdict = JSON.parse(await fs.readFile(file));
  for (const map of ['configDigests', 'moduleCounts']) {
    const missing = structuredClone(verdict);
    delete missing.linuxKernel[map].arm64;
    await fs.writeFile(file, JSON.stringify(missing));
    await assert.rejects(execute(reader, ['experiments', '-markdown', '-prefix', 'linux-kernel-smoke', destination]),
      (error) => error.code === 1 && /completed Linux kernel build lacks both configurations, module counts or verified artifacts/.test(error.stderr), map);
  }
});

test('only expected artifact paths survive public projection', () => {
  const sample = kernel('smoke', 1);
  const verdict = publicVerdict({
    path: privatePath, steps: [{name: 'step', path: privatePath}], results: [{path: '/srv/fixture/log'}],
    llvm: {profile: 'smoke', artifacts: [
      {package: 'llvm-x86', path: 'llvm-size'}, {package: 'llvm-x86', path: privatePath}
    ]},
    linuxKernel: {profile: 'smoke', artifacts: [
      ...sample.artifacts, {package: 'kernel-arm64', path: 'vmlinux'}, {package: 'kernel-arm64', path: 'modules.order'}
    ]},
    executionMeasurement: {trial: {evidence: [{id: 'config', path: privatePath, sha256}]}},
  });
  assert.equal(verdict.llvm.artifacts[0].path, 'llvm-size');
  assert.deepEqual(verdict.linuxKernel.artifacts.slice(0, sample.artifacts.length), sample.artifacts);
  for (const unrelated of [verdict, ...verdict.steps, ...verdict.results, verdict.llvm.artifacts[1],
    ...verdict.linuxKernel.artifacts.slice(sample.artifacts.length), ...verdict.executionMeasurement.trial.evidence]) {
    assert.equal(Object.hasOwn(unrelated, 'path'), false);
  }
  assert.deepEqual(verdict.executionMeasurement.trial.evidence, [{id: 'config', sha256, uri: 'urn:sha256:' + sha256}]);
  const wrongShapes = publicVerdict({
    llvm: {profile: 'smoke', artifacts: [[{path: 'llvm-size'}], {path: {path: 'llvm-size'}}]},
    linuxKernel: {profile: 'smoke', artifacts: {path: 'boot-image'}},
    steps: [{llvm: {profile: 'smoke', artifacts: [{path: 'llvm-size'}]}}],
  });
  assert.deepEqual(wrongShapes, {
    llvm: {profile: 'smoke', artifacts: [[{}], {}]},
    linuxKernel: {profile: 'smoke', artifacts: {}},
    steps: [{llvm: {profile: 'smoke', artifacts: [{}]}}],
  });
});

test('reuse follows the chosen build Dockerfile and ignore file', async (t) => {
  const prior = process.env.EXPERIMENTS_BUILD_WORKLOAD;
  t.after(() => {
    if (prior === undefined) delete process.env.EXPERIMENTS_BUILD_WORKLOAD;
    else process.env.EXPERIMENTS_BUILD_WORKLOAD = prior;
  });
  for (const [workload, selected, other] of [['llvm', 'llvm', 'kernel'], ['linux-kernel', 'kernel', 'llvm']]) {
    process.env.EXPERIMENTS_BUILD_WORKLOAD = workload;
    const api = await fixture(t);
    const {local, files} = await sealed(t, api);
    api.expose(initial, files);
    const root = path.join(local, 'inputs');
    const cases = [[null, 'reuse'], ['Dockerfile.' + selected, 'measure'],
      ['Dockerfile.' + selected + '.dockerignore', 'measure'], ['Dockerfile.' + other, 'reuse'],
      ['Dockerfile.' + other + '.dockerignore', 'reuse']];
    for (const [name, decision] of cases) {
      const file = name && path.join(root, 'tests/experiments', name);
      const original = file && await fs.readFile(file);
      if (file) await fs.appendFile(file, '\nfixture-change\n');
      try {
        const actual = await prepare(api.client, {root, directory: path.join(local, name ?? 'baseline'),
          version: next, previous: initial, ...facts});
        assert.deepEqual(actual, {release: 'reuse', modes: 'reuse', builds: decision}, workload + ' ' + name);
      } finally {
        if (file) await fs.writeFile(file, original);
      }
    }
  }
});
