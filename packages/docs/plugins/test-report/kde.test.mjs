import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

import {experimentReleases} from './experiment-release.ts';
import {kdeRecordFixture} from './kde-record-fixture.mjs';
import {KDE_ARMS, KDE_PLACEMENT, kdeFleetDifferences, kdeRows} from './kde.ts';

const digest = (value) => createHash('sha256').update(JSON.stringify(value) + '\n').digest('hex');

function recordFixture(inputs) {
  const graphs = [
    {id: 'small', provider: 'small-library', dependants: ['small-a', 'small-b']},
    {id: 'large', provider: 'large-library', dependants: ['large-a', 'large-b']},
  ];
  return {
    schema: 'dispat-kde-experiment/v1',
    placement: KDE_PLACEMENT,
    inputsSha256: digest(inputs),
    rows: graphs.map((graph) => ({
      ...graph,
      samples: KDE_ARMS.flatMap((arm, armIndex) => [90, 40, 20, 70, 50, 10].map((wallMs, index) => ({
        arm,
        cache: index === 5 ? 'warm' : 'clean',
        repetition: index === 5 ? 1 : index + 1,
        envelopeMs: wallMs + 10,
        wallMs: index === 5 ? wallMs - armIndex : wallMs + armIndex,
        ...(arm === 'kde-serial' ? {adjustedSerialWallMs: wallMs} : {}),
        planningAndCoordinationMs: index,
        transferAndVerificationMs: 1,
        logicalArtifactBytes: 23,
        consumerTransferBytes: Object.fromEntries(graph.dependants.map((name) => [name, 11])),
        peakDiskBytes: 29,
        jobs: [graph.provider, ...graph.dependants].map((project, jobIndex) => ({
          project, role: jobIndex === 0 ? 'provider' : 'dependant', buildStartedMs: 1, buildEndedMs: 4, cpuMs: 2, peakRssBytes: 3, testStatus: 'passed',
        })),
        witnesses: graph.dependants.map((consumer) => ({consumer, runtimeMethod: 'test'})),
      }))),
    })),
  };
}

test('summarizes clean observations per schedule and displays warm independently', () => {
  const record = recordFixture({});
  for (const {arms, breakEven} of kdeRows(record)) {
    assert.deepEqual(arms.map((arm) => arm.arm), KDE_ARMS);
    assert.deepEqual(arms.map((arm) => arm.wall), [{clean: 50, warm: 10}, {clean: 51, warm: 9}, {clean: 52, warm: 8}]);
    assert.deepEqual(kdeFleetDifferences(arms), {serial: {clean: 2, warm: -2}, parallel: {clean: 1, warm: -1}});
    assert.equal(breakEven.length, 6);
    assert.deepEqual(breakEven[0], {cache: 'clean', repetition: 1, serialShorter: 3, overlap: 3, planningDelta: 0, transferDelta: 0, extraCost: 0, wallDelta: 2});
    assert.equal(breakEven.at(-1).wallDelta, -2);
    for (const arm of arms) {
      assert.equal(arm.cleanCount, 5);
      assert.deepEqual(arm.transport, {clean: 22, warm: 22});
      assert.deepEqual(arm.projects[1].elapsed, {clean: 3, warm: 3});
      assert.equal(arm.witnessCount, 12);
    }
  }
  record.rows[0].samples.pop();
  assert.throws(() => kdeRows(record), /unexpected sample counts/);
});

test('reads the sealed record for its own docs version and leaves old archives empty', async (t) => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'kde-docs-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const archive = path.join(root, 'static', 'test-reports', 'experiment-releases');
  const data = path.join(root, 'data');
  await fs.mkdir(archive, {recursive: true});
  await fs.mkdir(data);
  const manifestPath = path.join(data, 'experiments-release.json');
  const campaigns = Object.fromEntries(['release', 'modes', 'builds'].map((name) =>
    [name, {alpineVersion: '1.11.0', imageId: 'fixture', measuredIn: '0.1.0'}]));
  await fs.writeFile(path.join(archive, '1.10.json'), JSON.stringify({version: '0.1.0', campaigns}));
  const {record, inputs} = kdeRecordFixture();
  const kde = {inputs, record, sha256: digest(record)};
  const source = {schemaVersion: 2, version: '0.1.1', campaigns, kde};
  await fs.writeFile(manifestPath, JSON.stringify(source));
  const first = await experimentReleases(root, '1.11');
  assert.equal(first.current.version, '0.1.1');
  assert.deepEqual(first.current.kde, {record, sha256: kde.sha256});
  assert.equal(first['1.10'].kde, undefined);
  const changeDigest = (sha) => (sha[0] === '0' ? '1' : '0') + sha.slice(1);
  await fs.writeFile(manifestPath, JSON.stringify({...source, kde: {...kde, sha256: changeDigest(kde.sha256)}}));
  await assert.rejects(experimentReleases(root, ''), /KDE experiment digest differs from the attached record/);
  const wrongInputIdentity = {...record, inputsSha256: changeDigest(record.inputsSha256)};
  await fs.writeFile(manifestPath, JSON.stringify({...source, kde: {
    ...kde, record: wrongInputIdentity, sha256: digest(wrongInputIdentity),
  }}));
  await assert.rejects(experimentReleases(root, ''), /campaign does not match the verified input lock/);
  const badWitness = structuredClone(record);
  badWitness.rows[0].samples[0].witnesses[0].runtimeLibrary = 'failed';
  await fs.writeFile(manifestPath, JSON.stringify({...source, kde: {...kde, record: badWitness, sha256: digest(badWitness)}}));
  await assert.rejects(experimentReleases(root, ''), /witness.*failed/);
  await fs.rm(manifestPath);
  const archived = await experimentReleases(root, '');
  assert.equal(archived.current, undefined);
  assert.deepEqual(archived['1.11'].kde, first.current.kde);
  assert.equal(archived['1.10'].kde, undefined);
});
