import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import test from 'node:test';

import {fleetConfigs} from '../../src/components/KDEFleetConfigs/generated.ts';

test('the six displayed KDE configs match the raw harness snapshots', async () => {
  assert.deepEqual(fleetConfigs.map(({id, files}) => [id, files.length]), [['small', 3], ['large', 3]]);
  for (const {id, files} of fleetConfigs) {
    for (const {name, project, text} of files) {
      const source = new URL(`../../src/components/KDEFleetConfigs/snapshots/${name}`, import.meta.url);
      assert.deepEqual(Buffer.from(text), await readFile(source), name);
      assert.equal(name, `${id}-${project}.dispat.json`);
      assert.equal(JSON.parse(text).repository, project);
    }
  }
});
