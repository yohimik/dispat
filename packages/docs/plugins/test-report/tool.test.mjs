import assert from 'node:assert/strict';
import test from 'node:test';

import {releaseToolLabel} from './tool.ts';

test('a release row names Turborepo with the Changesets flow it runs', () => {
  assert.equal(releaseToolLabel({tool: 'turbo'}), 'turbo + changesets');
});

test('every other release row keeps its record\'s tool name', () => {
  for (const tool of ['dispat', 'lerna', 'nx', 'changesets']) {
    assert.equal(releaseToolLabel({tool}), tool);
  }
});
