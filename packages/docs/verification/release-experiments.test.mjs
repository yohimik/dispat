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

const script = extractScript({name: 'experiments', following: '\n\n  # The build experiments:'});
const buildScript = extractScript({name: 'build-experiments', following: '\n\n  # The mode experiments:'});
const modeScript = extractScript({name: 'mode-experiments', following: '\n\n  # The release announcement'});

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

test('standard experiments select the published image and import nothing from another run', async (t) => {
  const {dir, output, env} = await prepareFixture(t);
  const result = spawnSync('sh', ['-c', script], {cwd: dir, env, encoding: 'utf8', timeout: 5000});
  assert.ifError(result.error);
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /yohimik\/dispat-alpine:1\.11\.0-rc\.7/);
  assert.equal(await fs.readFile(path.join(dir, 'delegated-commands'), 'utf8'), expectedDelegations);
  assert.match(await fs.readFile(output, 'utf8'), /^REPORT_EXPERIMENTS_VERSION=1\.11\.0-rc\.7$/m);

  await fs.rm(path.join(dir, 'delegated-commands'));
  const missing = spawnSync('sh', ['-c', script], {
    cwd: dir,
    env: {...env, DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION: ''},
    encoding: 'utf8',
    timeout: 5000,
  });
  assert.ifError(missing.error);
  assert.notEqual(missing.status, 0);
  assert.match(missing.stderr, /DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION is required/);
  await assert.rejects(fs.access(path.join(dir, 'delegated-commands')));
});

test('release experiment failures keep the campaign error and still summarize the records', async (t) => {
  const scenarios = [
    {name: 'standard fails', standard: '17', summary: '0', expected: 17},
    {name: 'summary fails after a successful campaign', standard: '0', summary: '29', expected: 0},
  ];
  for (const scenario of scenarios) {
    await t.test(scenario.name, async (t) => {
      const {dir, output, env} = await prepareFixture(t);
      const result = spawnSync('sh', ['-c', script], {
        cwd: dir,
        env: {...env, MOCK_STANDARD_EXIT: scenario.standard, MOCK_SUMMARY_EXIT: scenario.summary},
        encoding: 'utf8',
        timeout: 5000,
      });
      assert.ifError(result.error);
      assert.equal(result.status, scenario.expected, result.stderr);
      assert.equal(await fs.readFile(path.join(dir, 'delegated-commands'), 'utf8'), expectedDelegations);
      const outputs = await fs.readFile(output, 'utf8');
      assert.match(outputs, /^REPORT_EXPERIMENTS=cell $/m);
      assert.match(outputs, /^REPORT_EXPERIMENTS_VERSION=1\.11\.0-rc\.7$/m);
    });
  }
});

async function prepareBuildFixture(t) {
  const fixture = await prepareFixture(t);
  for (const cell of ['llvm-smoke-compilation-dispat-trial-r1', 'llvm-smoke-manual-split-nx-trial-r1']) {
    await fs.mkdir(path.join(fixture.dir, 'coverage/experiments', cell), {recursive: true});
    await fs.writeFile(path.join(fixture.dir, 'coverage/experiments', cell, 'verdict.json'), '{}\n');
  }
  await fs.writeFile(path.join(fixture.dir, 'coverage/experiments/llvm-smoke-compilation-dispat.log'), 'log\n');
  return {...fixture, env: {...fixture.env, EXPERIMENTS_BUILD_WORKLOAD: 'llvm', EXPERIMENTS_BUILD_PROFILE: 'smoke', EXPERIMENTS_BUILD_TIMEOUT: '40m'}};
}

test('build experiments run the configured workload on the published image and export only their own cells', async (t) => {
  const {dir, output, env} = await prepareBuildFixture(t);
  const result = spawnSync('sh', ['-c', buildScript], {cwd: dir, env, encoding: 'utf8', timeout: 5000});
  assert.ifError(result.error);
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /llvm smoke build experiments against yohimik\/dispat-alpine:1\.11\.0-rc\.7/);
  assert.equal(await fs.readFile(path.join(dir, 'delegated-commands'), 'utf8'), 'build-experiments 1.11.0-rc.7\n');
  assert.equal(await fs.readFile(path.join(dir, 'build-settings'), 'utf8'), 'llvm smoke 40m\n');
  const outputs = await fs.readFile(output, 'utf8');
  assert.match(outputs, /^REPORT_BUILD_EXPERIMENTS=llvm-smoke-compilation-dispat-trial-r1 llvm-smoke-manual-split-nx-trial-r1 $/m);
  assert.doesNotMatch(outputs, /^REPORT_EXPERIMENTS=/m);
});

test('a failed build campaign fails the stage and still exports the cells it recorded', async (t) => {
  const {dir, output, env} = await prepareBuildFixture(t);
  const result = spawnSync('sh', ['-c', buildScript], {cwd: dir, env: {...env, MOCK_BUILD_EXIT: '19'}, encoding: 'utf8', timeout: 5000});
  assert.ifError(result.error);
  assert.equal(result.status, 19, result.stderr);
  assert.match(await fs.readFile(output, 'utf8'), /^REPORT_BUILD_EXPERIMENTS=llvm-smoke-compilation-dispat-trial-r1 /m);
});

test('build experiments refuse to start without their settings or the published image', async (t) => {
  for (const missing of ['EXPERIMENTS_BUILD_WORKLOAD', 'EXPERIMENTS_BUILD_PROFILE', 'DISPAT_WORKSPACE_DISPAT_ALPINE_VERSION']) {
    await t.test(missing, async (t) => {
      const {dir, env} = await prepareBuildFixture(t);
      const result = spawnSync('sh', ['-c', buildScript], {cwd: dir, env: {...env, [missing]: ''}, encoding: 'utf8', timeout: 5000});
      assert.ifError(result.error);
      assert.notEqual(result.status, 0);
      assert.match(result.stderr, new RegExp(`${missing} is required`));
      await assert.rejects(fs.access(path.join(dir, 'delegated-commands')));
    });
  }
});

// The mode campaign runs every cell the experiments package lists, the new
// shapes included, against the image this release published, and exports
// exactly the mode cells it recorded, so the site's table names no cell a
// run left out.
test('mode experiments run the published image and export every recorded mode cell', async (t) => {
  const {dir, output, env} = await prepareFixture(t);
  for (const cell of ['modes-skew-dispat-a', 'modes-ladder-nx-b', 'modes-long-lerna-c', 'modes-chains-dispat-d']) {
    await fs.mkdir(path.join(dir, 'coverage/experiments', cell), {recursive: true});
    await fs.writeFile(path.join(dir, 'coverage/experiments', cell, 'verdict.json'), '{}\n');
  }
  const result = spawnSync('sh', ['-c', modeScript], {cwd: dir, env: {...env, MOCK_MODES_EXIT: '5'}, encoding: 'utf8', timeout: 5000});
  assert.ifError(result.error);
  assert.equal(result.status, 5, 'a failed dispat mode cell fails the stage');
  assert.equal(await fs.readFile(path.join(dir, 'delegated-commands'), 'utf8'), 'mode-experiments 1.11.0-rc.7\n');
  assert.match(await fs.readFile(output, 'utf8'), /^REPORT_MODE_EXPERIMENTS=modes-chains-dispat-d modes-ladder-nx-b modes-long-lerna-c modes-skew-dispat-a $/m);
});
