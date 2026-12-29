import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {test} from 'node:test';
import {canonicalKdeJSON, validateKdeRecord} from '../experiment-records/kde.mjs';
import {kdeRecordFixture} from './kde-record-fixture.mjs';

function refreshLockHashes(record, inputs) {
  const hash = value => createHash('sha256').update(canonicalKdeJSON(value)).digest('hex');
  const [small, large] = record.rows;
  const smallProjects = [small.provider, ...small.dependants];
  record.inputsSha256 = large.inputsSha256 = hash(inputs);
  small.inputsSha256 = hash({
    ...inputs,
    archiveResolutionSha256: small.archiveResolutionSha256,
    archives: inputs.archives
      .map(archive => ({...archive, projects: archive.projects.filter(project => smallProjects.includes(project))}))
      .filter(archive => archive.projects.length > 0),
  });
}

test('KDE permits mixed dependencies and keeps the pinned source tag', () => {
  const {record, inputs} = kdeRecordFixture();
  const master = inputs.archives[0];
  inputs.archives.push({...master, identifier: 'gear-fixture', channel: 'release/26.08', version: 'release-26.08-fixture'});
  master.projects = ['kmines'];
  refreshLockHashes(record, inputs);

  const source = inputs.sources.find(entry => entry.id === 'ktexteditor');
  assert.equal(source.ref, 'refs/tags/v6.32.0');
  assert.equal(source.revision, 'b729072096847ede21a6f62e4ad0159aa00dbd57');
  validateKdeRecord(record, inputs);
});

test('KDE permits an all-master archive fixture', () => {
  const {record, inputs} = kdeRecordFixture();
  assert.ok(inputs.archives.every(entry => entry.channel === 'master'));
  validateKdeRecord(record, inputs);
});

test('neither a master archive exclusive to the large row nor the source channel satisfies the small lock', () => {
  const {record, inputs} = kdeRecordFixture();
  const master = inputs.archives[0];
  inputs.archives.push({...master, identifier: 'gear-fixture', channel: 'release/26.08', version: 'release-26.08-fixture'});
  master.projects = ['ktexteditor', 'kate', 'kdevelop'];
  refreshLockHashes(record, inputs);

  assert.equal(inputs.sources.find(entry => entry.id === 'ktexteditor').channel, 'master');
  assert.throws(() => validateKdeRecord(record, inputs), /small dependency closure has no frozen master archive/);
});
