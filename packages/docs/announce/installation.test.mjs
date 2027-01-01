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

const stage = await readFile(new URL('../dispat.yaml', import.meta.url), 'utf8');

for (const channel of ['rc', 'stable']) {
  test(`${channel} cover pins every install line to this release and shows no self-update`, async () => {
    const source = await readFile(new URL(`./${channel}/template.html`, import.meta.url), 'utf8');
    const start = source.indexOf('<div class="guide">');
    const end = source.indexOf('<div class="notes">');
    assert.ok(start > 0 && end > start, 'the cover guide precedes the notes');
    const cover = source.slice(start, end);
    assert.doesNotMatch(cover, /self-update/);
    assert.match(cover, /releases\/tag\/<br>services\/dispat\/v{{ \.new_version }}/);
    assert.match(cover, /{{ if \.npm_version }}.*@dispat\/bin@{{ \.npm_version }} .*{{ end }}/);
    assert.match(cover, /{{ if \.image_version }}.*yohimik\/dispat-alpine:{{ \.image_version }} .*{{ end }}/);
    assert.match(cover, /uses: yohimik\/dispat@v{{ \.new_version }}<br>.*version: {{ \.new_version }} /);
    assert.doesNotMatch(cover, /@dispat\/bin |dispat-alpine:1 |dispat@v1</);
  });
}

test('the announce stage passes the npm and image versions the cover prints', () => {
  assert.match(stage, /ANNOUNCE_NPM_VERSION=\$\{DISPAT_UPDATED_CLI_NEW_VERSION:-\}/);
  assert.match(stage, /ANNOUNCE_IMAGE_VERSION=\$\{DISPAT_UPDATED_DISPAT_ALPINE_NEW_VERSION:-\}/);
  assert.match(stage, /export ANNOUNCE_NEW_VERSION ANNOUNCE_NOCOVER ANNOUNCE_NPM_VERSION ANNOUNCE_IMAGE_VERSION/);
});
