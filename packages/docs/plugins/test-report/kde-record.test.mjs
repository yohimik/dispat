import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import {test} from 'node:test';
import {canonicalKdeJSON, readKdeRecord, validateKdeRecord, validateKdeSmallRecord} from '../experiment-records/kde.mjs';

import {kdeRecordFixture} from './kde-record-fixture.mjs';

const hash = bytes => createHash('sha256').update(bytes).digest('hex');
const hashedJSON = value => hash(canonicalKdeJSON(value));
const oid = 'b'.repeat(40);

test('validates KDE measurements and keeps the small-only record private', () => {
  const {record, inputs} = kdeRecordFixture();
  validateKdeRecord(record, inputs);
  record.rows.pop();
  inputs.archiveResolutionSha256 = record.rows[0].archiveResolutionSha256;
  inputs.archives[0].projects.splice(3);
  record.inputsSha256 = hashedJSON(inputs);
  validateKdeSmallRecord(record, inputs);
  assert.throws(() => validateKdeRecord(record, inputs), /omits a project/);
});

test('rejects invalid KDE measurements and private data', () => {
  const first = record => record.rows[0].samples[0];
  for (const [edit, expected] of [
    [record => { record.campaign = 'other'; }, /campaign metadata/],
    [record => { record.rows.reverse(); }, /wrong projects/],
    [record => { record.rows[0].inputsSha256 = record.inputsSha256; }, /original input lock/],
    [record => { record.rows[1].archiveResolutionSha256 = 'e'.repeat(64); }, /original input lock/],
    [record => { first(record).jobs[0].compileStartedMs = 0; }, /timings or resources/],
    [record => { first(record).wallMs = first(record).envelopeMs; }, /wall time does not end/],
    [record => { first(record).envelopeMs = first(record).wallMs; }, /timings or resources/],
    [record => { first(record).jobs[0].cacheHits = 1; }, /cache evidence/],
    [record => { record.rows[0].samples.pop(); }, /18 accepted samples/],
    [record => { record.rows[0].samples[1].repetition = 1; }, /duplicate sample/],
    [record => { first(record).witnesses.pop(); }, /missing consumer witnesses/],
    [record => { first(record).witnesses[0].providerManifestSha256 = 'c'.repeat(64); }, /different provider/],
    [record => { first(record).witnesses[0].runtimeLibrary = 'unverified'; }, /witness/],
    [record => { first(record).egressDenied = false; }, /isolation evidence/],
    [record => { first(record).jobs[0].peakRssBytes = null; }, /timings or resources/],
    [record => { first(record).jobs[0].privatePath = '/tmp/fixture'; }, /unknown or missing fields/],
    [record => { record.rows[0].qualification.consumerWitnessControls.shadowed = 'passed'; }, /qualification failed/],
    [record => { record.rows[0].samples[12].jobs[1].cores = record.rows[0].samples[12].jobs[2].cores; }, /shares effective CPU IDs/],
    [record => { first(record).consumerTransferBytes.kmines = 1; }, /transfer bytes/],
    [record => { record.rows[0].samples[6].consumerTransferBytes.kmines = 0; }, /transfer bytes/],
    [record => { record.rows[0].samples[12].jobs[1].cores[0] = 31; }, /changed the campaign CPU allocation/],
    [record => { record.rows[0].samples[5].jobs[0].cacheHits = 0; }, /cache evidence/],
    [record => { const j = record.rows[0].samples[6].jobs; j[1].compileEndedMs = 23; j[2].compileStartedMs = 24; }, /build schedule/],
  ]) {
    const {record, inputs} = kdeRecordFixture();
    edit(record);
    assert.throws(() => validateKdeRecord(record, inputs), expected);
  }
  const {record, inputs} = kdeRecordFixture();
  inputs.sources[0].revision = oid;
  record.inputsSha256 = hashedJSON(inputs);
  assert.throws(() => validateKdeRecord(record, inputs), /pinned source identity/);
});

test('reads only checked canonical record and lock bytes in checksum order', async t => {
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), 'kde-record-fixture-'));
  t.after(() => fs.rm(directory, {recursive: true, force: true}));
  const {record, inputs} = kdeRecordFixture();
  const recordBytes = canonicalKdeJSON(record);
  const inputsBytes = canonicalKdeJSON(inputs);
  const recordLine = `${hash(recordBytes)}  record.json\n`;
  const inputsLine = `${hash(inputsBytes)}  inputs.json\n`;
  const write = (name, bytes) => fs.writeFile(path.join(directory, name), bytes);
  await write('record.json', recordBytes);
  await write('inputs.json', inputsBytes);
  await write('SHA256SUMS', recordLine + inputsLine);
  assert.deepEqual(await readKdeRecord(directory), {sha256: hash(recordBytes), record, inputs});
  await write('SHA256SUMS', inputsLine + recordLine);
  await assert.rejects(readKdeRecord(directory), /canonical order/);
  await write('SHA256SUMS', recordLine + inputsLine);
  const noncanonical = Buffer.from(JSON.stringify(record));
  await write('record.json', noncanonical);
  await assert.rejects(readKdeRecord(directory), /SHA256SUMS/);
  await write('SHA256SUMS', `${hash(noncanonical)}  record.json\n` + inputsLine);
  await assert.rejects(readKdeRecord(directory), /not canonical/);
});
