import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

const config = await fs.readFile(new URL('../dispat.yaml', import.meta.url), 'utf8');

function extractScript(options) {
  const {name, following} = options;
  const header = `  ${name}: |\n`;
  const start = config.indexOf(header);
  assert.notEqual(start, -1, `the docs ${name} script exists`);
  const end = config.indexOf(following, start);
  assert.notEqual(end, -1, `the docs ${name} script has a following section`);
  return config.slice(start + header.length, end).replace(/^    /gm, '');
}

const script = extractScript({name: 'experiment-records', following: '\n\n  # The release announcement'});

const git = `#!/bin/sh
set -eu
[ "$1" = rev-parse ] && [ "$2" = --show-toplevel ] || exit 2
printf '%s\n' "$MOCK_ROOT"
`;
const dispat = `#!/bin/sh
set -eu
[ "$1" = exec ] || exit 2
printf '%s %s\\n' "$2" "$EXPERIMENTS_DISPAT_VERSION" >> "$MOCK_ROOT/delegated-commands"
case "$2" in
  experiments) exit "\${MOCK_STANDARD_EXIT:-0}" ;;
  mode-experiments) exit "\${MOCK_MODES_EXIT:-0}" ;;
  build-experiments)
    printf '%s %s %s\\n' "$EXPERIMENTS_BUILD_WORKLOAD" "$EXPERIMENTS_BUILD_PROFILE" "$EXPERIMENTS_BUILD_TIMEOUT" >> "$MOCK_ROOT/build-settings"
    exit "\${MOCK_BUILD_EXIT:-0}" ;;
  summary) exit "\${MOCK_SUMMARY_EXIT:-0}" ;;
  *) exit 2 ;;
esac
`;

async function prepareFixture(t) {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'docs-release-experiments-'));
  t.after(() => fs.rm(dir, {recursive: true, force: true}));
  await fs.mkdir(path.join(dir, 'bin'));
  await fs.mkdir(path.join(dir, 'coverage/experiments/cell'), {recursive: true});
  await fs.writeFile(path.join(dir, 'coverage/experiments/cell/verdict.json'), '{}\n');
  await fs.writeFile(path.join(dir, 'bin/git'), git, {mode: 0o755});
  await fs.writeFile(path.join(dir, 'bin/dispat'), dispat, {mode: 0o755});
  const output = path.join(dir, 'outputs');
  const env = {
    PATH: `${dir}/bin:${process.env.PATH}`,
    MOCK_ROOT: dir,
    DISPAT_OUTPUT: output,
    DISPAT_WORKSPACE_DISPAT_VERSION: '1.11.0-rc.9',
    DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION: '1.11.0-rc.7',
  };
  return {dir, output, env};
}

const expectedDelegations = [
  'experiments 1.11.0-rc.7',
  'summary 1.11.0-rc.7',
].join('\n') + '\n';

test('the docs stage installs the exact verified experiment release', async (t) => {
  const {createServer} = await import('node:http');
  const {execFile} = await import('node:child_process');
  const {promisify} = await import('node:util');
  const {archiveName, digest, manifestName, newManifest, packArchive, releaseTag} =
    await import('../plugins/experiment-records/records.mjs');
  const execute = promisify(execFile);
  const version = '0.1.0-rc.2';
  const alpine = '1.11.0-rc.7';
  const inventories = {
    release: ['orphan-dispat', 'propagation-nx'],
    modes: ['modes-chains-dispat-d', 'modes-ladder-nx-b', 'modes-long-lerna-c', 'modes-skew-dispat-a'],
    builds: ['llvm-smoke-compilation-dispat-trial-r1', 'llvm-smoke-manual-split-nx-trial-r1'],
  };
  const assets = new Map();
  const records = {};
  const measuredAt = '2026-12-27T00:00:00Z';
  const fixtureImage = 'sha256:' + 'a'.repeat(64);
  for (const [campaign, cells] of Object.entries(inventories)) {
    const archive = archiveName(campaign);
    const packed = packArchive(campaign, cells.map((name) => ({
      name, verdict: {experiment: campaign, tool: 'dispat', passed: true},
      observation: {label: 'completed', packages: {}},
    })));
    assets.set(archive, packed);
    records[campaign] = {
      archive, bytes: packed.length, sha256: digest(packed), inputSha256: digest(campaign),
      alpineVersion: alpine, imageId: fixtureImage, platform: 'linux/amd64', experimentsImageId: fixtureImage,
      runner: 'fixture', harnessCommit: 'c'.repeat(40), tools: {lerna: '10.1.3'}, cells,
      startedAt: measuredAt, endedAt: measuredAt, measuredIn: '0.1.0-rc.1',
    };
  }
  const manifest = JSON.stringify(newManifest(version, records));
  assets.set(manifestName, Buffer.from(manifest));
  const tagPath = `/releases/tags/${encodeURIComponent(releaseTag(version))}`;
  let currentAssets;
  const requests = [];
  const server = createServer((request, response) => {
    requests.push(request.url);
    if (request.method !== 'GET' || request.headers.authorization) return response.writeHead(400).end();
    if (request.url === tagPath && currentAssets) {
      return response.end(JSON.stringify({tag_name: releaseTag(version), draft: false,
        assets: currentAssets.map(([name, data], index) => ({id: index + 1, name, size: data.length, state: 'uploaded'}))}));
    }
    const asset = currentAssets?.[Number(request.url.match(/^\/releases\/assets\/(\d+)$/)?.[1]) - 1];
    if (asset) return response.end(asset[1]);
    return response.writeHead(404).end();
  });
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  t.after(() => new Promise((resolve) => server.close(resolve)));

  async function readerFixture(caseTest) {
    const fixture = await prepareFixture(caseTest);
    const cli = new URL('../plugins/experiment-records/', import.meta.url);
    await fs.cp(cli, path.join(fixture.dir, 'plugins/experiment-records'), {recursive: true});
    return {...fixture, env: {...fixture.env,
      DISPAT_WORKSPACE_EXPERIMENTS_VERSION: version,
      EXPERIMENTS_RELEASE_API: `http://127.0.0.1:${server.address().port}`,
    }};
  }

  await t.test('installs only published cells and exports all three campaign identities', async (subtest) => {
    const {dir, output, env} = await readerFixture(subtest);
    currentAssets = [...assets];
    requests.length = 0;
    const result = await execute('sh', ['-c', script], {cwd: dir, env, timeout: 5000});
    assert.match(result.stdout, /Read experiment release 0\.1\.0-rc\.2 measured on Alpine 1\.11\.0-rc\.7/);
    assert.deepEqual(requests, [tagPath, '/releases/assets/4', '/releases/assets/1', '/releases/assets/2', '/releases/assets/3']);
    assert.deepEqual(JSON.parse(await fs.readFile(path.join(dir, 'data/experiments-release.json'), 'utf8')), {
      ...JSON.parse(manifest), documentedAlpineVersion: alpine,
    });
    assert.deepEqual((await fs.readdir(path.join(dir, 'coverage/experiments'))).sort(), Object.values(inventories).flat().sort());
    assert.equal(await fs.readFile(output, 'utf8'), [
      `REPORT_EXPERIMENTS=${inventories.release.join(' ')}`,
      `REPORT_MODE_EXPERIMENTS=${inventories.modes.join(' ')}`,
      `REPORT_BUILD_EXPERIMENTS=${inventories.builds.join(' ')}`,
      `REPORT_EXPERIMENTS_VERSION=${alpine}`,
      '',
    ].join('\n'));
    await assert.rejects(fs.access(path.join(dir, 'delegated-commands')));
  });

  await t.test('installs older measurements without triggering a campaign', async (subtest) => {
    const {dir, output, env} = await readerFixture(subtest);
    const documentedAlpineVersion = '1.11.0-rc.20';
    currentAssets = [...assets];
    requests.length = 0;
    const result = await execute('sh', ['-c', script], {
      cwd: dir, env: {...env, DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION: documentedAlpineVersion}, timeout: 5000,
    });
    assert.match(result.stdout, /Read experiment release 0\.1\.0-rc\.2 measured on Alpine 1\.11\.0-rc\.7/);
    assert.deepEqual(JSON.parse(await fs.readFile(path.join(dir, 'data/experiments-release.json'), 'utf8')), {
      ...JSON.parse(manifest), documentedAlpineVersion,
    });
    assert.match(await fs.readFile(output, 'utf8'), /^REPORT_EXPERIMENTS_VERSION=1\.11\.0-rc\.7$/m);
    assert.equal(requests[0], tagPath);
    await assert.rejects(fs.access(path.join(dir, 'delegated-commands')));
  });

  await t.test('requires the planned experiments release before reading any asset', async (subtest) => {
    const {dir, output, env} = await readerFixture(subtest);
    requests.length = 0;
    const result = spawnSync('sh', ['-c', script], {
      cwd: dir, env: {...env, DISPAT_WORKSPACE_EXPERIMENTS_VERSION: ''}, encoding: 'utf8', timeout: 5000,
    });
    assert.ifError(result.error);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /the planned experiments version is required/);
    assert.deepEqual(requests, []);
    await assert.rejects(fs.access(output));
    await assert.rejects(fs.access(path.join(dir, 'delegated-commands')));
  });

  const corrupt = Buffer.from(assets.get(archiveName('release')));
  corrupt[0] ^= 0xff;
  for (const [name, published, error] of [
    ['missing release', null, /missing published GitHub release tests\/experiments\/v0\.1\.0-rc\.2/],
    ['missing mode archive', new Map([...assets].filter(([key]) => key !== archiveName('modes'))), /missing release asset experiments-modes\.json\.gz/],
    ['missing build archive', new Map([...assets].filter(([key]) => key !== archiveName('builds'))), /missing release asset experiments-builds\.json\.gz/],
    ['corrupt release archive', new Map(assets).set(archiveName('release'), corrupt), /SHA-256 or size does not match/],
    ['wrong experiments release version', new Map(assets).set(manifestName,
      Buffer.from(JSON.stringify(newManifest('0.1.0-rc.3', records)))), /experiment manifest names a different release/],
  ]) {
    await t.test(name, async (subtest) => {
      const {dir, output, env} = await readerFixture(subtest);
      currentAssets = published && [...published];
      requests.length = 0;
      await assert.rejects(execute('sh', ['-c', script], {cwd: dir, env, timeout: 5000}), (result) => {
        assert.equal(result.code, 1);
        assert.match(result.stderr, error);
        assert.match(result.stderr, /Check the exact release and repair its experiment assets before retrying/);
        return true;
      });
      assert.equal(requests[0], tagPath);
      assert.deepEqual(await fs.readdir(path.join(dir, 'coverage/experiments')), ['cell']);
      await assert.rejects(fs.access(output));
      await assert.rejects(fs.access(path.join(dir, 'data/experiments-release.json')));
      await assert.rejects(fs.access(path.join(dir, 'delegated-commands')));
    });
  }
});
