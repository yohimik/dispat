import assert from 'node:assert/strict';
import {execFile} from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {fileURLToPath} from 'node:url';
import {promisify} from 'node:util';
import {checkCandidateCampaign, stageCampaign} from '../experiment-records/producer.mjs';
import {digest, packArchive} from '../experiment-records/records.mjs';

const cli = fileURLToPath(new URL('../experiment-records/cli.mjs', import.meta.url));
const execute = promisify(execFile);
const trial = '9d8c7b6a51ff3210277d7e83cd28c438';
const anotherTrial = '814de5970129332f3070c3e330ee933b';
const modeName = `modes-wide-nx-${trial}`;
const failureReason = 'comparison attempt produced no verdict.json';

async function fixture(t) {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'candidate-comparison-verdict-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  return root;
}

async function createAttempt(root, name, transcript = 'private transcript content') {
  const directory = path.join(root, name);
  await fs.mkdir(directory);
  await fs.writeFile(path.join(directory, 'transcript.txt'), transcript);
  return directory;
}

function checkMode(source, cellList = 'wide nx') {
  return checkCandidateCampaign({campaign: 'modes', source, cellList});
}

function verdictError(name = modeName) {
  return {message: `modes/${name} verdict: could not read the record`};
}

test('attempted comparison cells without a verdict have a visible failed candidate projection', async (t) => {
  const source = await fixture(t);
  const names = [`modes-wide-lerna-${trial}`, modeName, `modes-wide-turbo-${trial}`];
  for (const name of names) await createAttempt(source, name);
  const cellList = 'wide nx\nwide lerna\nwide turbo';
  const result = await checkMode(source, cellList);
  assert.deepEqual(result.cells, names);
  assert.deepEqual(result.failures, names.map((name) => ({name, passed: false, reason: failureReason})));

  const records = ['lerna', 'nx', 'turbo'].map((tool, index) => ({
    name: names[index],
    verdict: {
      experiment: 'modes', scenario: 'wide', tool, passed: false,
      checks: [{check: failureReason, ok: false}],
    },
    observation: null,
  }));
  assert.equal(result.sha256, digest(packArchive('modes', records)));

  const listFile = path.join(source, 'cells.txt');
  await fs.writeFile(listFile, cellList);
  const {stdout} = await execute(process.execPath, [cli, 'check-candidate', 'modes', source, listFile]);
  assert.equal(stdout, names.map((name) => `Failed candidate modes cell ${name}: ${failureReason}.\n`).join('') +
    `Projected 3 candidate modes cells (SHA-256 ${result.sha256}).\n`);
});

for (const workload of ['llvm', 'linux-kernel']) {
  test(`missing ${workload} verdict is limited to the exact build repetition`, async (t) => {
    const source = await fixture(t);
    const first = `${workload}-smoke-manual-split-turbo-${trial}-r1`;
    const second = `${workload}-smoke-manual-split-turbo-${anotherTrial}-r2`;
    const complete = await createAttempt(source, first);
    await createAttempt(source, second);
    const section = workload === 'llvm' ? 'llvm' : 'linuxKernel';
    await fs.writeFile(path.join(complete, 'verdict.json'), JSON.stringify({
      experiment: workload, tool: 'turbo', passed: false,
      [section]: {mode: 'manual-split', repetition: 1},
    }));
    const options = {campaign: 'builds', source, cellList: 'turbo manual-split'};
    await assert.rejects(checkCandidateCampaign(options), /verdict: could not read the record/);
    const result = await checkCandidateCampaign({...options, repetitions: 2});
    assert.deepEqual(result.cells, [second, first].sort());
    assert.deepEqual(result.failures, [{name: second, passed: false, reason: failureReason}]);
    await assert.rejects(checkCandidateCampaign({...options, repetitions: 3}), /measured cells differ/);
  });
}

test('candidate rejects missing attempts and refuses substitutions without an exact identity', async (t) => {
  const source = await fixture(t);
  await fs.writeFile(path.join(source, 'modes-wide-nx.log'), 'tool output');
  await assert.rejects(checkMode(source), /measured cells differ/);

  const directory = path.join(source, modeName);
  await fs.mkdir(directory);
  await assert.rejects(checkMode(source), verdictError());
  await fs.symlink(path.join(source, 'modes-wide-nx.log'), path.join(directory, 'transcript.txt'));
  await assert.rejects(checkMode(source), verdictError());
  await fs.unlink(path.join(directory, 'transcript.txt'));
  await fs.writeFile(path.join(directory, 'transcript.txt'), '');
  await assert.rejects(checkMode(source, 'wide lerna'), verdictError());

  await createAttempt(source, `modes-wide-nx-${anotherTrial}`);
  await assert.rejects(checkMode(source), /duplicate measured cell identity/);
  await assert.rejects(checkMode(source, 'wide nx\nwide nx'), /duplicate expected cell identity/);
});

test('tolerance never substitutes for an existing malformed, dangling or contradictory verdict', async (t) => {
  const source = await fixture(t);
  const directory = await createAttempt(source, modeName);
  const verdictPath = path.join(directory, 'verdict.json');
  await fs.symlink('missing-record.json', verdictPath);
  await assert.rejects(checkMode(source), verdictError());
  await fs.unlink(verdictPath);
  await fs.writeFile(verdictPath, 'private malformed JSON');
  await assert.rejects(checkMode(source), {message: `modes/${modeName} verdict: invalid JSON`});
  await fs.unlink(verdictPath);
  const observationPath = path.join(directory, 'observations.jsonl');
  await fs.writeFile(observationPath, '{"label":');
  await assert.rejects(checkMode(source), {message: `modes/${modeName} observation: incomplete experiment observation`});
  await fs.writeFile(observationPath, '{"label":"completed","packages":{}}\n');
  await assert.rejects(checkMode(source), {message: `modes/${modeName} verdict: observation exists without its verdict`});
});

test('Dispat, Changesets and release campaign cells still require their verdicts', async (t) => {
  for (const tool of ['dispat', 'changesets']) {
    const source = await fixture(t);
    const name = `modes-wide-${tool}-${trial}`;
    const directory = await createAttempt(source, name);
    await assert.rejects(checkMode(source, `wide ${tool}`), verdictError(name));
    if (tool === 'dispat') {
      await fs.writeFile(path.join(directory, 'verdict.json'), JSON.stringify({
        experiment: 'modes', tool, passed: false, modes: {cell: {name: 'wide'}},
      }));
      await assert.rejects(checkMode(source, 'wide dispat'), /failed dispat cell/);
    }
  }
  const source = await fixture(t);
  await createAttempt(source, 'orphan-nx');
  await assert.rejects(checkCandidateCampaign({campaign: 'release', source, cellList: 'orphan nx'}),
    {message: 'release/orphan-nx verdict: could not read the record'});
});

test('archival staging refuses the candidate-only missing verdict projection', async (t) => {
  const work = await fixture(t);
  const source = path.join(work, 'raw');
  const directory = path.join(work, 'staging');
  await fs.mkdir(source);
  await fs.mkdir(directory);
  await createAttempt(source, modeName);
  const version = '0.1.0';
  await fs.writeFile(path.join(directory, 'plan.json'), JSON.stringify({
    version, facts: {}, hashes: {modes: 'input-hash'}, harnessCommit: 'commit', tools: {},
  }));
  assert.equal((await checkMode(source)).failures.length, 1);
  await assert.rejects(stageCampaign({directory, version, campaign: 'modes', source,
    image: 'test-image', startedAt: '2026-12-29T23:00:00Z', endedAt: '2026-12-29T23:01:00Z',
    expectedCells: ['wide:nx']}), verdictError());
});
