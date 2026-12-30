import assert from 'node:assert/strict';
import test from 'node:test';
import {kdeFleetDifferences, kdeRows} from './kde.ts';
import {kdeRecordFixture} from './kde-record-fixture.mjs';

test('small-only rendering data separates the two serial clocks and the attempt envelope', () => {
  const {record} = kdeRecordFixture();
  const [small] = record.rows;
  const inputs = [
    {arm: 'kde-serial', raw: 160, adjusted: 140, envelope: 180},
    {arm: 'kde-parallel', raw: 110, envelope: 130},
    {arm: 'dispat-fleet', raw: 120, envelope: 145},
  ];
  for (const {arm, raw, adjusted, envelope} of inputs) {
    for (const sample of small.samples.filter((entry) => entry.arm === arm)) {
      const offset = sample.cache === 'warm' ? -20 : sample.repetition;
      sample.wallMs = raw + offset;
      sample.envelopeMs = envelope + offset;
      if (adjusted !== undefined) sample.adjustedSerialWallMs = adjusted + offset;
    }
  }

  const rows = kdeRows({...record, schema: 'dispat-kde-experiment/v2', largeRow: 'not-measured', rows: [small]});
  assert.deepEqual(rows.map(({id}) => id), ['small']);
  const [serial, parallel, fleet] = rows[0].arms;
  assert.deepEqual(serial.wall, {clean: 143, warm: 120});
  assert.deepEqual(serial.rawWall, {clean: 163, warm: 140});
  assert.deepEqual(serial.envelope, {clean: 183, warm: 160});
  assert.deepEqual(serial.cleanRanges, {
    wall: {min: 141, max: 145}, rawWall: {min: 161, max: 165}, envelope: {min: 181, max: 185},
  });
  assert.deepEqual(parallel.cleanRanges.envelope, {min: 131, max: 135});
  assert.deepEqual(fleet.cleanRanges.envelope, {min: 146, max: 150});
  assert.deepEqual(kdeFleetDifferences(rows[0].arms).parallel, {clean: 10, warm: 10});
});

test('historical complete records still project both rows', () => {
  const {record} = kdeRecordFixture();
  assert.equal(record.schema, 'dispat-kde-experiment/v1');
  const rows = kdeRows(record);
  assert.deepEqual(rows.map(({id}) => id), ['small', 'large']);
  assert.ok(rows.every(({arms}) => arms.every(({cleanCount}) => cleanCount === 5)));
});
