import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import {pathToFileURL} from 'node:url';
import {test} from 'node:test';
import {canonicalKdeJSON, validateKdeRecord} from '../experiment-records/kde.mjs';
import {kdeRecordFixture} from './kde-record-fixture.mjs';

const syntheticImage = {
  reference: 'https://s3.kde.org/ci-vm-images/suse-qt612.qcow2',
  platform: 'linux/amd64',
  qcow2: {sha256: '1'.repeat(64), bytes: 14308540416},
  rootfs: {sha256: '2'.repeat(64), bytes: 99},
  dockerImageId: 'sha256:' + '3'.repeat(64),
  packageInventorySha256: '4'.repeat(64),
  qtVersion: '6.12.1',
};

function fixtureWithImage(image) {
  const {record, inputs} = kdeRecordFixture();
  inputs.image = structuredClone(image);
  const sha = value => createHash('sha256').update(canonicalKdeJSON(value)).digest('hex');
  const [small, large] = record.rows;
  const projects = [small.provider, ...small.dependants];
  record.inputsSha256 = large.inputsSha256 = sha(inputs);
  small.inputsSha256 = sha({
    ...inputs,
    archiveResolutionSha256: small.archiveResolutionSha256,
    archives: inputs.archives
      .map(entry => ({...entry, projects: entry.projects.filter(project => projects.includes(project))}))
      .filter(entry => entry.projects.length > 0),
  });
  return {record, inputs};
}

async function isolatedValidator(t, pin) {
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), 'kde-image-pin-test-'));
  t.after(() => fs.rm(directory, {recursive: true, force: true}));
  const source = new URL('../experiment-records/kde.mjs', import.meta.url);
  const copied = path.join(directory, 'kde.mjs');
  await fs.copyFile(source, copied);
  await fs.writeFile(path.join(directory, 'kde-image-pin.mjs'), `export const reviewedKdeImage = ${JSON.stringify(pin)};\n`);
  return (await import(pathToFileURL(copied))).validateKdeRecord;
}

test('a production record cannot nominate its own VM image pin', async t => {
  const {record, inputs} = fixtureWithImage(syntheticImage);
  assert.throws(() => validateKdeRecord(record, inputs), /awaiting review|do not match the reviewed pin/);
  const validatePending = await isolatedValidator(t, null);
  assert.throws(() => validatePending(record, inputs), /awaiting review/);
});

test('VM image validation requires every reviewed identity', async t => {
  const validate = await isolatedValidator(t, syntheticImage);
  const good = fixtureWithImage(syntheticImage);
  validate(good.record, good.inputs);

  for (const [edit, message] of [
    [image => { image.reference = 'https://example.invalid/image.qcow2'; }, /identity, platform or Qt/],
    [image => { image.qtVersion = '6.12.0'; }, /identity, platform or Qt/],
    [image => { image.qcow2.bytes--; }, /QCOW2 image size/],
    [image => { image.qcow2.sha256 = '5'.repeat(64); }, /reviewed pin/],
    [image => { image.rootfs.sha256 = '5'.repeat(64); }, /reviewed pin/],
    [image => { image.rootfs.bytes++; }, /reviewed pin/],
    [image => { image.packageInventorySha256 = '5'.repeat(64); }, /reviewed pin/],
    [image => { image.dockerImageId = 'sha256:' + '5'.repeat(64); }, /reviewed pin/],
  ]) {
    const image = structuredClone(syntheticImage);
    edit(image);
    const {record, inputs} = fixtureWithImage(image);
    assert.throws(() => validate(record, inputs), message);
  }

  const old = fixtureWithImage({reference: 'invent-registry.kde.org/sysadmin/ci-images/suse-qt612',
    platform: 'linux/amd64', manifest: syntheticImage.qcow2, config: syntheticImage.rootfs, layers: [],
    packageInventorySha256: syntheticImage.packageInventorySha256});
  assert.throws(() => validate(old.record, old.inputs), /unknown or missing fields/);
});

test('the verified production VM receipt passes without a fixture pin override', () => {
  const {record, inputs} = kdeRecordFixture();
  validateKdeRecord(record, inputs);

  const changed = structuredClone(inputs.image);
  changed.rootfs.sha256 = '6'.repeat(64);
  const rejected = fixtureWithImage(changed);
  assert.throws(() => validateKdeRecord(rejected.record, rejected.inputs), /do not match the reviewed pin/);

  const old = fixtureWithImage({
    reference: 'invent-registry.kde.org/sysadmin/ci-images/suse-qt612',
    platform: 'linux/amd64',
    manifest: {sha256: 'f6e8d50bcebbf8bc0a60ad7e7518aa0010beb873213ef1bf5d4e0c88556ed336', bytes: 1163},
    config: {sha256: '4185d24a9626aea2144642b42a0d3282adb649bfe3895012d2f440772ccc870e', bytes: 4102},
    layers: [],
    packageInventorySha256: inputs.image.packageInventorySha256,
  });
  assert.throws(() => validateKdeRecord(old.record, old.inputs), /unknown or missing fields/);
});
