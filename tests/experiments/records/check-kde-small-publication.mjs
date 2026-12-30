import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import {canonicalKdeJSON, readKdeCheckout, readKdeRecord, validateKdeSmallRecord} from '../../../packages/docs/plugins/experiment-records/kde.mjs';
import {archiveName, campaigns, digest, newManifest, validateManifest} from '../../../packages/docs/plugins/experiment-records/records.mjs';
import {experimentReleases} from '../../../packages/docs/plugins/test-report/experiment-release.ts';

const [directory] = process.argv.slice(2);
if (!directory || process.argv.length !== 3) {
  throw new Error('usage: node check-kde-small-publication.mjs <reviewed-record-directory>');
}

const kde = await readKdeCheckout(directory);
assert.deepEqual(await readKdeRecord(directory), kde);
assert.equal(kde.record.schema, 'dispat-kde-experiment/v2');
assert.equal(kde.record.largeRow, 'not-measured');
assert.deepEqual(kde.record.rows.map(row => row.id), ['small']);
const campaign = Object.fromEntries(Object.entries(kde.record).slice(2));
validateKdeSmallRecord({schema: 'dispat-kde-experiment/v1', ...campaign}, kde.inputs);

const version = '0.1.0-rc.1';
const cells = {release: 'orphan-dispat', modes: 'modes-small-dispat', builds: 'llvm-small-dispat'};
const fixtures = Object.fromEntries(campaigns.map(name => [name, {
  archive: archiveName(name), sha256: '1'.repeat(64), bytes: 42, inputSha256: '2'.repeat(64),
  alpineVersion: '1.11.0-rc.22', imageId: 'sha256:' + '3'.repeat(64), platform: 'linux/amd64',
  experimentsImageId: 'sha256:' + '4'.repeat(64), harnessCommit: '5'.repeat(40),
  tools: {dispat: '1.11.0-rc.22'}, runner: 'fixture', cells: [cells[name]],
  startedAt: '2026-12-30T00:00:00Z', endedAt: '2026-12-30T00:01:00Z', measuredIn: version,
}]));
const manifest = newManifest(version, fixtures, kde);
assert.deepEqual(validateManifest(JSON.parse(JSON.stringify(manifest)), version), manifest);

const scratch = await fs.mkdtemp(path.join(os.tmpdir(), 'kde-reviewed-small-'));
try {
  const data = path.join(scratch, 'data');
  const current = path.join(data, 'experiments-release.json');
  await fs.mkdir(data);
  await fs.writeFile(current, JSON.stringify(manifest));
  const read = await experimentReleases(scratch, 'reviewed');
  assert.deepEqual(read.current.kde, {sha256: kde.sha256, record: kde.record});
  assert.deepEqual(read.reviewed.kde, read.current.kde);
  await fs.rm(current);
  const archived = await experimentReleases(scratch, '');
  assert.deepEqual(archived.reviewed.kde, read.current.kde);

  const changed = structuredClone(manifest);
  changed.kde.record.rows[0].qualification.elapsedMs++;
  const recordBytes = canonicalKdeJSON(changed.kde.record);
  const inputsBytes = canonicalKdeJSON(changed.kde.inputs);
  changed.kde.sha256 = digest(recordBytes);
  assert.throws(() => validateManifest(changed, version), /does not match the reviewed projection/);
  await fs.writeFile(path.join(scratch, 'record.json'), recordBytes);
  await fs.writeFile(path.join(scratch, 'inputs.json'), inputsBytes);
  await fs.writeFile(path.join(scratch, 'SHA256SUMS'), `${digest(recordBytes)}  record.json\n${digest(inputsBytes)}  inputs.json\n`);
  await assert.rejects(readKdeRecord(scratch), /does not match the reviewed projection/);
  await fs.writeFile(current, JSON.stringify(changed));
  await assert.rejects(experimentReleases(scratch, ''), /does not match the reviewed projection/);
  await fs.rm(current);
  await fs.writeFile(path.join(scratch, 'static', 'test-reports', 'experiment-releases', 'reviewed.json'), JSON.stringify(changed));
  await assert.rejects(experimentReleases(scratch, ''), /does not match the reviewed projection/);
} finally {
  await fs.rm(scratch, {recursive: true, force: true});
}
console.log('Reviewed small-only KDE record passed checkout, manifest and docs validation.');
