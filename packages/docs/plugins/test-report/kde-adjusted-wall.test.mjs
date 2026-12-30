import assert from 'node:assert/strict';
import {test} from 'node:test';
import {validateKdeRecord} from '../experiment-records/kde.mjs';
import {kdeFleetDifferences, kdeRows} from './kde.ts';
import {kdeRecordFixture} from './kde-record-fixture.mjs';

test('KDE comparisons use the adjusted serial median and paired clocks', () => {
  const {record, inputs} = kdeRecordFixture();
  for (const row of record.rows) {
    for (const sample of row.samples.filter(entry => entry.arm === 'kde-serial')) {
      const [, first, second] = sample.jobs;
      const gap = second.buildStartedMs - first.buildEndedMs;
      const adjusted = sample.wallMs - gap;
      assert.equal(sample.wallMs, 58);
      assert.equal(gap, 3);
      assert.equal(adjusted, 55);
      assert.equal(sample.adjustedSerialWallMs, adjusted);
    }
  }
  validateKdeRecord(record, inputs);

  const [row] = kdeRows(record);
  const serial = row.arms.find(arm => arm.arm === 'kde-serial');
  assert.deepEqual(serial.rawWall, {clean: 58, warm: 58});
  assert.deepEqual(serial.wall, {clean: 55, warm: 55});
  assert.deepEqual(kdeFleetDifferences(row.arms), {
    serial: {clean: -17, warm: -17},
    parallel: {clean: 0, warm: 0},
  });
  assert.deepEqual(row.breakEven.map(pair => pair.wallDelta), [-17, -17, -17, -17, -17, -17]);
});

test('KDE rejects missing, invented or nonserial adjusted clocks', () => {
  for (const [edit, expected] of [
    [samples => { delete samples[0].adjustedSerialWallMs; }, /unknown or missing fields/],
    [samples => { samples[0].adjustedSerialWallMs = 54; }, /inconsistent adjusted serial wall time/],
    [samples => { samples[0].adjustedSerialWallMs = 56; }, /inconsistent adjusted serial wall time/],
    [samples => { samples[0].adjustedSerialWallMs = 59; }, /inconsistent adjusted serial wall time/],
    [samples => { samples.find(sample => sample.arm === 'kde-parallel').adjustedSerialWallMs = 38; }, /unknown or missing fields/],
  ]) {
    const {record, inputs} = kdeRecordFixture();
    edit(record.rows[0].samples);
    assert.throws(() => validateKdeRecord(record, inputs), expected);
  }
  const {record} = kdeRecordFixture();
  delete record.rows[0].samples[0].adjustedSerialWallMs;
  assert.throws(() => kdeRows(record), /missing adjusted serial wall time/);
});
