import assert from 'node:assert/strict';
import {execFile} from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {fileURLToPath} from 'node:url';
import {promisify} from 'node:util';
import {checkCandidateCampaign, stageCampaign} from '../experiment-records/producer.mjs';
import {unpackArchive} from '../experiment-records/records.mjs';

const cli = fileURLToPath(new URL('../experiment-records/cli.mjs', import.meta.url));
const execute = promisify(execFile);

async function fixture(t) {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'candidate-experiment-records-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  return root;
}

async function writeCell(root, name, verdict = {}, observation) {
  const directory = path.join(root, name);
  await fs.mkdir(directory, {recursive: true});
  await fs.writeFile(path.join(directory, 'verdict.json'),
    JSON.stringify({experiment: 'timing', tool: 'dispat', passed: true, ...verdict}));
  if (observation !== undefined) await fs.writeFile(path.join(directory, 'observations.jsonl'), observation);
}

test('candidate release and staging produce the same projected archive', async (t) => {
  const root = await fixture(t);
  const source = path.join(root, 'raw');
  const directory = path.join(root, 'staging');
  const cellListFile = path.join(root, 'cells.txt');
  const cellList = 'timing dispat six\norphan nx\n';
  await fs.mkdir(path.join(directory, 'assets'), {recursive: true});
  await fs.mkdir(path.join(source, 'execution-measurements'), {recursive: true});
  await fs.writeFile(cellListFile, cellList);
  await writeCell(source, 'timing-six-dispat', {
    executionMeasurement: {analysis: [{inputs: {nominal: {source: 'measurement', pointer: '/graph/vertices'}}}]},
    rawLog: 'private transcript',
  }, '{"label":"start"}\n{\n  "label": "finished",\n  "packages": {"core": {"state": "present"}}\n}\n');
  await writeCell(source, 'orphan-nx', {experiment: 'orphan', tool: 'nx', passed: false});
  const version = '0.1.0';
  await fs.writeFile(path.join(directory, 'plan.json'), JSON.stringify({
    version, facts: {}, hashes: {release: 'input-hash'}, harnessCommit: 'commit', tools: {},
  }));
  await stageCampaign({directory, version, campaign: 'release', source, image: 'test-image',
    expectedCells: ['timing-six-dispat', 'orphan-nx'],
    startedAt: '2026-12-29T23:00:00Z', endedAt: '2026-12-29T23:01:00Z'});
  const projected = await checkCandidateCampaign({campaign: 'release', source, cellList});
  const data = await fs.readFile(path.join(directory, 'assets', projected.archive));
  const records = unpackArchive('release', projected, data);
  assert.deepEqual(projected.cells, ['orphan-nx', 'timing-six-dispat']);
  assert.equal(records[0].verdict.passed, false);
  assert.equal(records[0].observation, null);
  assert.equal(records[1].observation.label, 'finished');
  assert.ok(!Object.hasOwn(records[1].verdict, 'rawLog'));

  // A configured, invalid remote API would throw if the offline path initialized it.
  const {stdout} = await execute(process.execPath, [cli, 'check-candidate', 'release', source, cellListFile],
    {env: {...process.env, EXPERIMENTS_RELEASE_API: 'not a URL'}});
  assert.equal(stdout, `Projected 2 candidate release cells (SHA-256 ${projected.sha256}).\n`);
});

test('candidate checks accept the saved mode subset and build trial identities', async (t) => {
  const root = await fixture(t);
  const modes = path.join(root, 'modes');
  await writeCell(modes, 'modes-narrow-dispat', {modes: {cell: {name: 'narrow'}}});
  const modeRecord = await checkCandidateCampaign({campaign: 'modes', source: modes, cellList: 'narrow dispat\n'});
  assert.deepEqual(modeRecord.cells, ['modes-narrow-dispat']);
  for (const [key, prefix] of [['llvm', 'llvm'], ['linuxKernel', 'linux-kernel']]) {
    const source = path.join(root, prefix);
    for (const repetition of [1, 2]) {
      await writeCell(source, `${prefix}-dispat-compilation-r${repetition}`, {
        [key]: {mode: 'compilation', repetition},
      });
    }
    const result = await checkCandidateCampaign({campaign: 'builds', source, cellList: 'dispat compilation\n',
      repetitions: 2});
    assert.deepEqual(result.cells, [`${prefix}-dispat-compilation-r1`, `${prefix}-dispat-compilation-r2`]);
    await assert.rejects(checkCandidateCampaign({campaign: 'builds', source, cellList: 'dispat compilation\n'}),
      /measured cells differ/);
  }
});

test('candidate checks reject missing, unexpected and duplicate logical cells', async (t) => {
  const source = await fixture(t);
  const campaign = 'modes';
  const verdict = {modes: {cell: {name: 'narrow'}}};
  const check = (cellList) => checkCandidateCampaign({campaign, source, cellList});
  await assert.rejects(check(''), /campaign cell list is empty/);
  await assert.rejects(check('narrow dispat more'), /invalid cell list line 1/);
  await assert.rejects(check('narrow dispat'), /measured cells differ/);
  await writeCell(source, 'modes-narrow-dispat', verdict);
  await assert.rejects(check('narrow dispat\nwide dispat\n'), /measured cells differ/);
  await assert.rejects(check('wide dispat\n'), /measured cells differ/);
  await assert.rejects(check('narrow dispat\nnarrow dispat\n'), /duplicate expected cell identity/);
  await writeCell(source, 'modes-other-dispat', verdict);
  await assert.rejects(check('narrow dispat'), /duplicate measured cell identity/);
});

test('candidate refusals identify the cell and omit raw record values', async (t) => {
  const source = await fixture(t);
  const name = 'timing-six-dispat';
  const check = () => checkCandidateCampaign({campaign: 'release', source, cellList: 'timing dispat six'});
  await writeCell(source, name, {passed: false});
  await assert.rejects(check(), /failed dispat cell timing-six-dispat/);
  await writeCell(source, name, {executionMeasurement: {analysis: [{inputs: {'https://user:private@example.test': {}}}]}});
  await assert.rejects(check(), {
    message: 'release/timing-six-dispat verdict: an experiment public record contains an invalid entry name',
  });
  await writeCell(source, name, {}, '{"label":"unclosed');
  await assert.rejects(check(), {message: 'release/timing-six-dispat observation: incomplete experiment observation'});
  await fs.writeFile(path.join(source, name, 'verdict.json'), 'private malformed record');
  await assert.rejects(check(), {message: 'release/timing-six-dispat verdict: invalid JSON'});
});
