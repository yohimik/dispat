import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {prepare} from '../experiment-records/producer.mjs';

test('a required KDE release fails before campaign planning when the checkout has no record', async (t) => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'dispat-kde-ingestion-'));
  t.after(() => fs.rm(root, {recursive: true, force: true}));
  const directory = path.join(root, 'local-plan');
  const client = {
    assets() {
      assert.fail('a missing KDE record must not look up a remote release');
    },
  };
  const opts = {root, directory, version: '0.1.0-rc.1', requireKde: true};
  await assert.rejects(prepare(client, opts), /checked-in KDE experiment record is required/);
  await assert.rejects(fs.stat(directory), {code: 'ENOENT'});
  // A partial checkout is a failure even on the optional development path.
  await fs.mkdir(path.join(root, 'tests/experiments/records/kde'), {recursive: true});
  await assert.rejects(prepare(client, {...opts, requireKde: false}), {code: 'ENOENT'});
  await assert.rejects(fs.stat(directory), {code: 'ENOENT'});
});
