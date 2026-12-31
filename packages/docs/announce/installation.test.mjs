// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import test from 'node:test';

const guide = await readFile(new URL('../docs/getting-started.md', import.meta.url), 'utf8');
const pinned = guide.match(/^curl .*\| sh -s -- --version (\S+)$/m);
assert.ok(pinned, 'Getting started must show a pinned curl installation');

for (const [channel, version] of [['rc', '1.11.0-rc.22'], ['stable', '1.11.0']]) {
  test(`${channel} installation sheet follows the documented pin command`, async () => {
    const source = await readFile(new URL(`./${channel}/template.html`, import.meta.url), 'utf8');
    const text = source.replaceAll(/{{\s*\.new_version\s*}}/g, version);
    const commands = Array.from(text.matchAll(/<span>\$<\/span>\s*(curl [^<]+)/g), match => match[1].trim());
    assert.deepEqual(commands, [pinned[0].replace(pinned[1], version)]);
  });
}
