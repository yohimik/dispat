import assert from 'node:assert/strict';
import test from 'node:test';

import {validateReport} from './validate.ts';

const full = {statements: 10, covered: 9, percent: 90};

function report(coverageExtra) {
  return {
    generatedAt: '2026-12-26T00:00:00Z', commit: 'abc',
    coverage: {total: full, unit: full, integration: full, modules: [], ...coverageExtra},
    suite: {
      totals: {packages: 0, tests: 0, fuzz: 0, benchmarks: 0, subtests: 0, passed: 0, failed: 0, skipped: 0, elapsed: 0},
      groups: [],
    },
    benchmarks: {groups: []},
    experiments: {version: '1.11.0', cells: []},
  };
}

test('the coverage exclusions survive validation as written', () => {
  const excluded = [{
    prefix: 'tools', reason: 'repository tooling that no release ships',
    total: {statements: 5660, covered: 4598, percent: 81.2}, integration: {statements: 0, covered: 0, percent: 0},
  }];
  assert.deepEqual(validateReport(report({excluded})).coverage.excluded, excluded);
});

test('a report from before the exclusions validates with none', () => {
  assert.deepEqual(validateReport(report({})).coverage.excluded, []);
  assert.deepEqual(validateReport(report({excluded: null})).coverage.excluded, []);
});

test('a malformed exclusion stops the build naming the field', () => {
  const at = 'report.coverage.excluded[0]';
  for (const [excluded, field] of [
    [[{reason: 'r', total: full, integration: full}], `${at}.prefix`],
    [[{prefix: 'tools', total: full, integration: full}], `${at}.reason`],
    [[{prefix: 'tools', reason: 'r', total: {statements: 1}, integration: full}], `${at}.total.covered`],
    [[{prefix: 'tools', reason: 'r', total: full}], `${at}.integration`],
    ['tools', 'report.coverage.excluded'],
  ]) {
    assert.throws(() => validateReport(report({excluded})), (error) => error.message.startsWith(`${field}:`),
      JSON.stringify(excluded));
  }
});
