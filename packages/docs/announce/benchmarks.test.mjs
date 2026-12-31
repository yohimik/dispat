// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import test from 'node:test';

const comparison = await readFile(new URL('../docs/comparison.md', import.meta.url), 'utf8');
const heading = 'Planning and release time';
const anchor = heading.toLowerCase().replaceAll(' ', '-');
assert.ok(comparison.split('\n').includes(`### ${heading}`), 'Missing benchmark section in the source for Next and the next stable snapshot');

for (const [channel, path] of [['rc', '/next/comparison/'], ['stable', '/comparison/']]) {
  test(`${channel} benchmark link matches its documentation channel`, async () => {
    const source = await readFile(new URL(`./${channel}/template.html`, import.meta.url), 'utf8');
    const links = Array.from(source.matchAll(/<span>Benchmarks<\/span>\s*([^<]+)/g), match => match[1].trim());
    assert.deepEqual(links, [`https://dispat.dev${path}#${anchor}`]);
  });
}
