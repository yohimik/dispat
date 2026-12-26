import assert from 'node:assert/strict';
import {readFileSync, readdirSync} from 'node:fs';
import test from 'node:test';
import {deliveryLabel, deliveryOf, fastestRun, firstStartsText, modeLabel, modeRows, runnerLabel, runnerOf, spreadOf, spreadSecondsText} from './modes.ts';
import {buildSummaryRows, buildExecutorsReady, buildFirstTaskStart, buildModeLabel} from './build.ts';
import {llvmRows} from './llvm.ts';
import {validateReport} from './validate.ts';

// The mode cells the report tool's tests read, recorded by the harness on
// dispat main@5cd90742 and carried into report.json as the report tool
// writes them.
const FIXTURES = new URL('../../../../tools/testreport/testdata/modes-experiments/', import.meta.url);

function recordedCells() {
  return readdirSync(FIXTURES).sort().map((id) => {
    const verdict = JSON.parse(readFileSync(new URL(`${id}/verdict.json`, FIXTURES), 'utf8'));
    return {id, experiment: verdict.experiment, scenario: verdict.scenario, tool: verdict.tool, dispat: 'dev',
      platform: 'linux_arm64', steps: verdict.steps, checks: verdict.checks, passed: verdict.passed,
      final: {label: verdict.modes.status, packages: []}, modes: verdict.modes};
  });
}

function report(cells) {
  return {
    generatedAt: '2026-12-16T00:00:00Z', commit: 'abc',
    coverage: {total: {statements: 1, covered: 1, percent: 100}, unit: {statements: 1, covered: 1, percent: 100},
      integration: {statements: 1, covered: 1, percent: 100}, modules: []},
    suite: {totals: {packages: 0, tests: 0, fuzz: 0, benchmarks: 0, subtests: 0, passed: 0, failed: 0, skipped: 0, elapsed: 0}, groups: []},
    benchmarks: {groups: []},
    experiments: {version: 'dev', cells},
  };
}

test('recorded mode cells validate and render as the report tool renders them', () => {
  const cells = validateReport(report(recordedCells())).experiments.cells;
  const rows = modeRows({cells});
  const hybrid = rows.find((row) => row.cell === 'release' && row.mode === 'hybrid');
  assert.deepEqual([hybrid.trials, hybrid.window, hybrid.firstBuild, hybrid.preparations, hybrid.proposals, hybrid.effectBytes, hybrid.interpreted],
    ['1 / 1', '6.067s (n=1)', 'r1 2.703s', '6', '1.26', '0', '17']);
  const compilation = rows.find((row) => row.cell === 'release' && row.mode === 'compilation');
  assert.equal(compilation.effectBytes, '306');
  const nx = rows.find((row) => row.tool === 'nx');
  assert.match(nx.mode, /lower bound for this graph/);
  assert.deepEqual([nx.effectBytes, nx.hop], ['n/a', 'n/a']);
  const unsupported = rows.find((row) => row.tool === 'lerna');
  assert.deepEqual([unsupported.mode, unsupported.window], ['none', 'not measured']);
  assert.match(unsupported.outcome, /^unsupported: /);
  const timedOut = rows.find((row) => row.cell === 'wide' && row.tool === 'dispat');
  assert.deepEqual([timedOut.trials, timedOut.window, timedOut.firstBuild], ['0 / 1', 'not measured', 'r1 not measured']);
});

test('a local run validates for every tool and is labelled as no distribution', () => {
  const cells = recordedCells();
  const release = cells.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat');
  release.modes.modes[2].mode = 'local';
  const rows = modeRows({cells: validateReport(report(cells)).experiments.cells});
  const local = rows.find((row) => row.cell === 'release' && row.tool === 'dispat' && row.mode.startsWith('local'));
  assert.match(local.mode, /one machine, the tool's own scheduler/);
  assert.equal(local.trials, '1 / 1');
});

test('a failed trial is never a zero-duration success and summaries are their repetitions', () => {
  const mutations = [
    (modes) => { modes.modes[0].runs[0].status = 'failed'; modes.modes[0].runs[0].reason = 'stopped'; },
    (modes) => { delete modes.modes[0].runs[0].wallSeconds; },
    (modes) => { modes.modes[0].summary.wallSeconds.median = 1; },
    (modes) => { modes.modes[0].mode = 'manual-split'; },
    (modes) => { modes.modes[0].runs[0].counts.proposalsPerAcceptedClaim = 0.5; },
    (modes) => { modes.modes[0].runs[0].tasks = []; },
    (modes) => { modes.status = 'unsupported'; modes.reason = 'x'; },
  ];
  for (const mutate of mutations) {
    const cells = recordedCells();
    const release = structuredClone(cells.find((cell) => cell.id.startsWith('modes-release-dispat')));
    mutate(release.modes);
    assert.throws(() => validateReport(report([release])));
  }
  const timedOut = structuredClone(recordedCells().find((cell) => cell.id.startsWith('modes-wide-dispat')));
  timedOut.modes.modes[0].runs[0].wallSeconds = 0;
  assert.throws(() => validateReport(report([timedOut])));
});

test('records without a mode section still validate and have no mode rows', () => {
  const legacy = {id: 'orphan-dispat', experiment: 'orphan', scenario: '', tool: 'dispat', dispat: '1.7.2', platform: 'linux_arm64',
    steps: [], checks: [], passed: true, final: {label: 'done', packages: []}};
  const cells = validateReport(report([legacy])).experiments.cells;
  assert.equal(cells[0].modes, undefined);
  assert.deepEqual(modeRows({cells}), []);
  assert.throws(() => validateReport(report([{...legacy, experiment: 'modes'}])));
});

test('spreads and per-repetition starts read as the report tool writes them', () => {
  assert.equal(spreadOf({values: []}), undefined);
  assert.equal(spreadSecondsText({spread: spreadOf({values: [9, 7, 8, 10]})}), '8.500s [7.000–10.000] (n=4)');
  const record = {mode: 'compilation', summary: {samples: 2, excluded: 1}, runs: [
    {repetition: 3, firstTaskStartSeconds: 4.695}, {repetition: 1, firstTaskStartSeconds: 1.586}, {repetition: 2}]};
  assert.equal(firstStartsText({record}), 'r1 1.586s, r2 not measured, r3 4.695s');
});

// The LLVM smoke cells recorded on the owner's Mac at main@5cd90742, one
// repetition each and without startup, beside a later repetition with it.
test('build summaries count trials, keep failures unmeasured and say what manual-split is', () => {
  const base = {status: 'completed', profile: 'smoke', sourceRevision: 'a'.repeat(40), topology: 't', executorCount: 2, jobsPerExecutor: 2,
    buildTargets: ['llvm-cxxfilt'], backends: ['X86', 'AArch64'], cache: 'c', nodes: ['a', 'b'], artifacts: []};
  const entries = [
    {tool: 'nx', result: {...base, mode: 'manual-split', seconds: 233.517199316}},
    {tool: 'dispat', result: {...base, mode: 'hybrid', seconds: 238.105044525}},
    {tool: 'dispat', result: {...base, mode: 'hybrid', seconds: 236, repetition: 2,
      startup: {executorsReadySeconds: 1.1, firstTaskStartSeconds: 1.8, boundary: 'b'}}},
    {tool: 'dispat', result: {...base, mode: 'hybrid', status: 'failed', reason: 'stopped', repetition: 3}},
  ];
  const rows = buildSummaryRows({entries});
  assert.deepEqual(rows.map((row) => [row.tool, row.trials, row.elapsed, row.executorsReady]), [
    ['nx', '1 / 1', '233.517s (n=1)', 'not measured'],
    ['dispat', '2 / 3', '237.053s [236.000–238.105] (n=2)', '1.100s (n=1)'],
  ]);
  assert.match(buildModeLabel({mode: 'manual-split'}), /no scheduling, transport or verification/);
  assert.equal(buildExecutorsReady({result: entries[0].result}), 'not recorded');
  assert.equal(buildFirstTaskStart({result: entries[2].result}), '1.800s');
  assert.equal(buildExecutorsReady({result: {...base, startup: {boundary: 'b', reason: 'manual split', firstTaskStartSeconds: 0.4}}}), 'manual split');
});

test('a build startup outside its window or unexplained is refused', () => {
  const llvm = {status: 'completed', mode: 'compilation', profile: 'smoke', llvmVersion: '20.1.8', sourceRevision: 'a'.repeat(40),
    topology: 't', executorCount: 2, jobsPerExecutor: 2, buildTargets: ['llvm-cxxfilt', 'llvm-size'], backends: ['X86', 'AArch64'],
    cache: 'c', seconds: 233, nodes: ['a', 'b'], artifacts: ['x', 'y'].flatMap((name) => ['llvm-cxxfilt', 'llvm-size'].map((tool) =>
      ({package: name, path: tool, sha256: 'b'.repeat(64), bytes: 1}))), repetition: 1,
    startup: {executorsReadySeconds: 1.1, firstTaskStartSeconds: 1.8, boundary: 'b'}};
  const cell = (result) => ({id: 'llvm-smoke-compilation-dispat-x-r1', experiment: 'llvm', scenario: 'smoke-compilation', tool: 'dispat',
    dispat: 'dev', platform: 'linux_arm64', steps: [], checks: [], passed: true, final: {label: 'completed', packages: []}, llvm: result});
  const cells = validateReport(report([cell(llvm)])).experiments.cells;
  assert.deepEqual([llvmRows({cells})[0].repetition, llvmRows({cells})[0].executorsReady, llvmRows({cells})[0].firstTaskStart], [1, '1.100s', '1.800s']);
  for (const startup of [{...llvm.startup, firstTaskStartSeconds: 300}, {boundary: 'b', firstTaskStartSeconds: 1}]) {
    assert.throws(() => validateReport(report([cell({...llvm, startup})])), /startup/);
  }
  assert.throws(() => validateReport(report([cell({...llvm, repetition: 0})])), /repetition/);
});

test('the static splits of the new cells validate for Nx and are labelled as the harness\'s plans', () => {
  for (const [mode, pattern] of [['round-robin', /deals packages to the executors in turn/], ['best-split', /best static split/], ['waves', /one level at a time/]]) {
    const cells = recordedCells();
    const nx = cells.find((cell) => cell.tool === 'nx');
    nx.modes.modes[0].mode = mode;
    nx.modes.cell.name = mode === 'waves' ? 'ladder' : 'skew';
    const rows = modeRows({cells: validateReport(report(cells)).experiments.cells});
    assert.match(rows.find((row) => row.tool === 'nx').mode, pattern);
    assert.match(modeLabel({mode}), pattern);
  }
});

test('a Turborepo record validates as the harness\'s split and refuses a dispat mode', () => {
  const cells = recordedCells();
  const turbo = cells.find((cell) => cell.tool === 'nx');
  turbo.tool = 'turbo';
  const rows = modeRows({cells: validateReport(report(cells)).experiments.cells});
  assert.match(rows.find((row) => row.tool === 'turbo').mode, /lower bound for this graph/);
  turbo.modes.modes[0].mode = 'compilation';
  assert.throws(() => validateReport(report(cells)), /turbo has no mode "compilation"/);
});

test('the chains cell validates as a dependent shape and an unknown cell is refused', () => {
  const cells = recordedCells();
  const release = cells.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat');
  release.modes.cell.name = 'chains';
  release.modes.cell.shape = 'chains';
  const rows = modeRows({cells: validateReport(report(cells)).experiments.cells});
  const chains = rows.find((row) => row.cell === 'chains' && row.mode === 'compilation');
  assert.notEqual(chains.hop, 'n/a', 'a chain of the cell has hand-offs to measure');
  release.modes.cell.name = 'chainz';
  assert.throws(() => validateReport(report(cells)), /fixture, status or repetitions are invalid/);
});

test('every row says how its source and outputs were delivered, and a delivery a tool lacks is refused', () => {
  const cells = recordedCells();
  const turbo = cells.find((cell) => cell.tool === 'nx');
  turbo.tool = 'turbo';
  turbo.modes.modes[0].runner = 'bun';
  turbo.modes.modes.push({...structuredClone(turbo.modes.modes[0]), delivery: 'remote-cache'});
  const rows = modeRows({cells: validateReport(report(cells)).experiments.cells});
  const [harness, delivered] = rows.filter((row) => row.tool === 'turbo');
  assert.deepEqual([harness.runner, harness.delivery], ["bun run build (B: Turborepo's cheapest start)",
    'the harness: executors cloned before the window, outputs copied to the first checkout after it']);
  assert.deepEqual([delivered.runner, delivered.delivery], ['bun run build',
    "each executor clones inside the window; outputs through Turborepo's remote cache, restored by a run on the first checkout (C)"]);
  assert.notEqual(harness.id, delivered.id);
  assert.equal(rows.find((row) => row.cell === 'release' && row.mode === 'hybrid').delivery, "dispat's mailbox inside the window");
  assert.equal(rows.find((row) => row.cell === 'wide' && row.tool === 'dispat').delivery,
    "dispat's mailbox inside the window; every output returned to the first node and verified (C)");
  assert.equal(rows.find((row) => row.tool === 'lerna').delivery, 'not measured');
  assert.equal(deliveryOf({tool: 'nx', record: {mode: 'local'}}), 'none');
  assert.equal(deliveryLabel({tool: 'nx', delivery: 'none', release: false}), 'one checkout: nothing to deliver');
  assert.match(deliveryLabel({tool: 'lerna', delivery: 'remote-cache', release: false}), /Nx's remote cache/);
  assert.equal(runnerLabel({tool: 'nx', runner: 'direct', delivery: 'remote-cache'}), "the hold command, through Nx's nx:run-commands");
  assert.equal(runnerLabel({tool: 'dispat', runner: 'direct', delivery: 'remote-cache'}), 'the hold command, through sh -c');
  assert.equal(runnerLabel({tool: 'nx', runner: 'other', delivery: 'remote-cache'}), 'other');
  assert.equal(deliveryLabel({tool: 'nx', delivery: 'other', release: false}), 'other');
  for (const [mode, delivery] of [['compilation', 'remote-cache'], ['local', 'remote-cache'], ['compilation', 'harness']]) {
    const mutated = recordedCells();
    const dispat = mutated.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat');
    Object.assign(dispat.modes.modes[0], {mode, delivery});
    assert.throws(() => validateReport(report(mutated)), /does not deliver/);
  }
  const twice = recordedCells();
  const dispat = twice.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat');
  Object.assign(dispat.modes.modes[1], {mode: dispat.modes.modes[0].mode, delivery: 'mailbox'});
  assert.throws(() => validateReport(report(twice)), /twice/);
});

test('every row says what started its tasks, and a runner a tool lacks is refused', () => {
  const cells = recordedCells();
  const release = cells.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat');
  release.modes.modes[1].mode = 'compilation';
  release.modes.modes[1].runner = 'npm';
  const turbo = cells.find((cell) => cell.tool === 'nx');
  turbo.tool = 'turbo';
  turbo.modes.modes[0].runner = 'bun';
  const rows = modeRows({cells: validateReport(report(cells)).experiments.cells});
  const compilation = rows.filter((row) => row.cell === 'release' && row.mode === 'compilation');
  assert.deepEqual(compilation.map((row) => row.runner), [
    "the hold command, through sh -c (B: dispat's cheapest start)", 'npm run build (A: the same command line for every tool)']);
  assert.equal(new Set(rows.map((row) => row.id)).size, rows.length, 'every row has its own key');
  assert.equal(rows.find((row) => row.tool === 'turbo').runner, "bun run build (B: Turborepo's cheapest start)");
  assert.equal(rows.find((row) => row.tool === 'lerna').runner, 'not measured');
  assert.match(runnerLabel({tool: 'nx', runner: 'direct'}), /nx:run-commands/);
  for (const runner of ['bun', 'direct']) {
    const mutated = recordedCells();
    const dispat = mutated.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat');
    dispat.modes.modes[1].mode = 'compilation';
    dispat.modes.modes[1].runner = runner;
    assert.throws(() => validateReport(report(mutated)), /has no runner/);
  }
});

test('an empty runner or delivery reads as absent, as the report tool reads it', () => {
  assert.equal(deliveryOf({tool: 'nx', record: {mode: 'manual-split', delivery: ''}}), 'harness');
  assert.equal(deliveryOf({tool: 'dispat', record: {mode: 'compilation', delivery: ''}}), 'mailbox');
  assert.equal(runnerOf({tool: 'turbo', record: {runner: ''}}), 'npm');
  const cells = recordedCells();
  cells.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat').modes.modes[0].delivery = '';
  assert.doesNotThrow(() => validateReport(report(cells)));
});

test('evidence repetitions are read and checked like timed ones, and never enter the window', () => {
  const cells = recordedCells();
  const dispat = cells.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat');
  const record = dispat.modes.modes[0];
  const window = record.summary.wallSeconds;
  record.evidence = [{...structuredClone(record.runs[0]), repetition: 1, wallSeconds: 99}];
  const rows = modeRows({cells: validateReport(report(cells)).experiments.cells});
  assert.equal(rows.find((row) => row.cell === 'release' && row.mode === record.mode).window, spreadSecondsText({spread: window}));
  const repeated = structuredClone(cells);
  const again = repeated.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat').modes.modes[0];
  again.evidence.push(structuredClone(again.evidence[0]));
  assert.throws(() => validateReport(report(repeated)), /evidence repetitions/);
  const broken = structuredClone(cells);
  const failed = broken.find((cell) => cell.scenario === 'release' && cell.tool === 'dispat').modes.modes[0].evidence[0];
  Object.assign(failed, {status: 'failed', reason: ''});
  assert.throws(() => validateReport(report(broken)), /failed repetition/);
});

test('a tool\'s figure in a reading is its fastest split or its run on one machine', () => {
  const spread = (median) => ({median, min: median, max: median, samples: 3});
  const row = (mode, runner, delivery, median) => ({mode, runner, delivery, runs: [], summary: {samples: 3, excluded: 0, wallSeconds: spread(median)}});
  const nx = [row('waves', 'direct', 'harness', 6.38), row('waves', 'direct', 'remote-cache', 6.47), row('local', 'direct', 'none', 5.37),
    row('waves', 'npm', 'harness', 7.3), row('local', 'npm', 'none', 7.1)];
  assert.deepEqual([fastestRun({tool: 'nx', reading: 'C', records: nx}).record.mode, fastestRun({tool: 'nx', reading: 'C', records: nx}).median], ['local', 5.37]);
  assert.equal(fastestRun({tool: 'nx', reading: 'B', records: nx}).median, 5.37);
  assert.equal(fastestRun({tool: 'nx', reading: 'A', records: nx}).median, 7.1);
  const turbo = [row('manual-split', 'bun', 'harness', 2.09), row('manual-split', 'bun', 'remote-cache', 2.15), row('local', 'bun', 'none', 2.4)];
  assert.equal(fastestRun({tool: 'turbo', reading: 'C', records: turbo}).record.delivery, 'remote-cache');
  assert.equal(fastestRun({tool: 'turbo', reading: 'B', records: turbo}).median, 2.09);
  const dispat = [row('compilation', 'direct', 'mailbox', 2.71), row('local', 'direct', 'none', 2.0), row('compilation', 'npm', 'mailbox', 3.07)];
  assert.equal(fastestRun({tool: 'dispat', reading: 'C', records: dispat}).median, 2.71);
  assert.equal(fastestRun({tool: 'dispat', reading: 'A', records: dispat}).median, 3.07);
  assert.equal(fastestRun({tool: 'lerna', reading: 'C', records: []}), undefined);
});
