import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {canonicalKdeJSON, readKdeCheckout, readKdeRecord, validateKdeRecord, validateKdeSmallRecord} from '../experiment-records/kde.mjs';
import {archiveName, campaigns, digest, newManifest, validateManifest} from '../experiment-records/records.mjs';
import {prepare} from '../experiment-records/producer.mjs';
import {experimentReleases} from './experiment-release.ts';
import {kdeRecordFixture} from './kde-record-fixture.mjs';

const version = '0.1.0-rc.1';
const attachment = (record, inputs) => ({sha256: digest(canonicalKdeJSON(record)), record, inputs});

function fullManifest(kde) {
  const cells = {release: 'orphan-dispat', modes: 'modes-small-dispat', builds: 'llvm-small-dispat'};
  return newManifest(version, Object.fromEntries(campaigns.map(campaign => [campaign, {
    archive: archiveName(campaign), sha256: '1'.repeat(64), bytes: 42, inputSha256: '2'.repeat(64),
    alpineVersion: '1.11.0-rc.22', imageId: 'sha256:' + '3'.repeat(64), platform: 'linux/amd64',
    experimentsImageId: 'sha256:' + '4'.repeat(64), harnessCommit: '5'.repeat(40),
    tools: {dispat: '1.11.0-rc.22'}, runner: 'fixture', cells: [cells[campaign]],
    startedAt: '2026-12-30T00:00:00Z', endedAt: '2026-12-30T00:01:00Z', measuredIn: version,
  }])), kde);
}

async function writeTriplet(directory, record, inputs) {
  await fs.mkdir(directory, {recursive: true});
  const recordBytes = canonicalKdeJSON(record);
  const inputBytes = canonicalKdeJSON(inputs);
  await fs.writeFile(path.join(directory, 'record.json'), recordBytes);
  await fs.writeFile(path.join(directory, 'inputs.json'), inputBytes);
  await fs.writeFile(path.join(directory, 'SHA256SUMS'), `${digest(recordBytes)}  record.json\n${digest(inputBytes)}  inputs.json\n`);
}

function smallFixture() {
  const {record, inputs} = kdeRecordFixture();
  record.rows.pop();
  inputs.archiveResolutionSha256 = record.rows[0].archiveResolutionSha256;
  inputs.archives[0].projects.splice(3);
  record.inputsSha256 = digest(canonicalKdeJSON(inputs));
  const campaign = Object.fromEntries(Object.entries(record).slice(1));
  return {record: {schema: 'dispat-kde-experiment/v2', largeRow: 'not-measured', ...campaign}, inputs, legacy: record};
}

test('small KDE publication rejects fabricated and mixed evidence with matching hashes', () => {
  const goodShape = smallFixture();
  validateKdeSmallRecord(goodShape.legacy, goodShape.inputs);
  for (const [edit, reason] of [
    [() => {}, /small input lock does not match the reviewed pin/],
    [record => { delete record.largeRow; }, /unknown or missing fields/],
    [record => { record.largeRow = 'measured'; }, /large row was not measured/],
    [record => { record.largeRow = null; }, /large row was not measured/],
    [record => { record.rows.push(structuredClone(record.rows[0])); }, /wrong row count/],
    [record => { record.rows.length = 0; }, /wrong row count/],
    [record => { record.rows[0].id = 'large'; }, /wrong projects/],
    [record => { record.placeholder = true; }, /unknown or missing fields/],
    [record => { delete record.largeRow; record.largeRow = 'not-measured'; }, /canonical order/],
    [record => { record.schema = 'dispat-kde-experiment/v1'; }, /unknown or missing fields/],
    [(_record, inputs) => { inputs.archives[0].projects.push('kate'); }, /archive for an unmeasured project/],
  ]) {
    const {record, inputs} = smallFixture();
    edit(record, inputs);
    const kde = attachment(record, inputs);
    assert.throws(() => validateKdeRecord(record, inputs), reason);
    assert.throws(() => validateManifest({...fullManifest(), schemaVersion: 2, kde}, version), reason);
  }
  assert.throws(() => validateKdeRecord(goodShape.legacy, goodShape.inputs), /omits a project/);
  assert.throws(() => validateKdeRecord({releaseReady: false, record: goodShape.legacy}, goodShape.inputs), /unknown or missing fields/);
});

test('historical complete KDE v1 stays readable and cannot replace the required checkout', async t => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'kde-small-checkout-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const directory = path.join(root, 'tests', 'experiments', 'records', 'kde');
  const output = path.join(root, 'prepared');
  const client = {assets() { assert.fail('checkout refusal must precede client access'); }};
  const options = {root, directory: output, version, requireReviewedKde: true};
  await assert.rejects(prepare(client, options), /checked-in KDE experiment record is required/);

  const {record, inputs} = kdeRecordFixture();
  const kde = attachment(record, inputs);
  await writeTriplet(directory, record, inputs);
  assert.deepEqual(await readKdeRecord(directory), kde);
  assert.equal(validateManifest(fullManifest(kde), version).kde, kde);
  await assert.rejects(readKdeCheckout(directory), /checkout requires the reviewed small-only publication/);
  await assert.rejects(prepare(client, options), /checkout requires the reviewed small-only publication/);
  await assert.rejects(fs.stat(output), {code: 'ENOENT'});
});

test('the docs plugin revalidates KDE publications for current and archived releases', async t => {
  const site = await fs.mkdtemp(path.join(os.tmpdir(), 'kde-small-docs-'));
  t.after(() => fs.rm(site, {recursive: true, force: true}));
  const archived = path.join(site, 'static', 'test-reports', 'experiment-releases');
  const current = path.join(site, 'data', 'experiments-release.json');
  await fs.mkdir(archived, {recursive: true});
  await fs.mkdir(path.dirname(current), {recursive: true});

  const {record, inputs} = kdeRecordFixture();
  const legacy = fullManifest();
  const complete = fullManifest(attachment(record, inputs));
  await fs.writeFile(path.join(archived, 'legacy.json'), JSON.stringify(legacy));
  await fs.writeFile(path.join(archived, 'complete.json'), JSON.stringify(complete));
  await fs.writeFile(current, JSON.stringify(complete));
  const publications = await experimentReleases(site, '');
  assert.equal(publications.legacy.kde, undefined);
  assert.deepEqual(publications.complete.kde.record, record);
  assert.deepEqual(publications.current.kde.record, record);

  const fabricated = smallFixture();
  const invalid = {...legacy, schemaVersion: 2, kde: attachment(fabricated.record, fabricated.inputs)};
  await fs.writeFile(current, JSON.stringify(invalid));
  await assert.rejects(experimentReleases(site, ''), /small input lock does not match the reviewed pin/);
  await fs.rm(current);
  await fs.writeFile(path.join(archived, 'fabricated.json'), JSON.stringify(invalid));
  await assert.rejects(experimentReleases(site, ''), /small input lock does not match the reviewed pin/);
});
