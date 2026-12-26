import type {ExperimentCell} from './types';

/** The mode cells: one held-task fixture, one tool, every mode it ran. */
export interface ExperimentModes {
  cell: ExperimentModesCell;
  status: 'completed' | 'failed' | 'unsupported';
  reason?: string;
  repetitionsPlanned: number;
  runTimeoutSeconds: number;
  window: string;
  clock: string;
  modes: ExperimentModeRecord[];
  binaryId?: string;
}

export interface ExperimentModesCell {
  name: string;
  shape: string;
  tasks: number;
  buildHoldMilliseconds: number;
  publishHoldMilliseconds: number;
  signHoldMilliseconds: number;
  release: boolean;
  publishGated: boolean;
  firstOnly: boolean;
  budget: number;
  executors: number;
  slotsPerExecutor: number;
}

export interface ExperimentModeRecord {
  mode: string;
  /** What started each held task; a record without it used the tool's default. */
  runner?: string;
  /** How the source and outputs were delivered; a record without it delivered them as its tool and mode always did. */
  delivery?: string;
  runs: ExperimentModeRun[];
  /** Untimed repetitions at debug level with Git tracing, after the timed ones: the counted columns come from them, no time figure does. */
  evidence?: ExperimentModeRun[];
  summary: ExperimentModeSummary;
}

export interface ExperimentModeRun {
  repetition: number;
  status: 'completed' | 'failed' | 'timeout';
  reason?: string;
  exit: number;
  evidence: string;
  wallSeconds?: number;
  firstTaskStartSeconds?: number;
  executorsReadySeconds?: number;
  hopSeconds: number[];
  orderViolations: string[];
  planDigest?: string;
  counts?: ExperimentModeCounts;
  tasks: ExperimentModeTask[];
}

export interface ExperimentModeCounts {
  gitProcesses: Record<string, number>;
  refsCreated: Record<string, number>;
  plansComputed: Record<string, number>;
  preparationEvents?: number;
  claimsAccepted?: number;
  claimsRefusedRecorded?: number;
  proposalsPerAcceptedClaim?: number;
  effectCommandBytes?: number;
  interpretedSegmentTasks?: number;
}

export interface ExperimentModeTask {
  package: string;
  kind: string;
  node: string;
  startSeconds: number;
  endSeconds: number;
}

export interface ExperimentSpread {
  median: number;
  min: number;
  max: number;
  samples: number;
}

export interface ExperimentModeSummary {
  samples: number;
  excluded: number;
  wallSeconds?: ExperimentSpread;
  firstTaskStartSeconds?: ExperimentSpread;
  executorsReadySeconds?: ExperimentSpread;
  hopSeconds?: ExperimentSpread;
  coordinatorGitPerTask?: ExperimentSpread;
  executorGitPerTask?: ExperimentSpread;
  refsCreated?: ExperimentSpread;
  coordinatorPlans?: ExperimentSpread;
  executorPlans?: ExperimentSpread;
  effectCommandBytes?: ExperimentSpread;
  interpretedSegmentTasks?: ExperimentSpread;
  preparationEvents?: ExperimentSpread;
  proposalsPerAcceptedClaim?: ExperimentSpread;
}

export interface ModeRow {
  id: string;
  cell: string;
  tool: string;
  mode: string;
  runner: string;
  delivery: string;
  trials: string;
  window: string;
  firstBuild: string;
  executorsReady: string;
  hop: string;
  gitPerTask: string;
  refs: string;
  plans: string;
  preparations: string;
  proposals: string;
  effectBytes: string;
  interpreted: string;
  outcome: string;
}

const MODE_STATUSES = ['completed', 'failed', 'unsupported'];
const RUN_STATUSES = ['completed', 'failed', 'timeout'];
const MODES_BY_TOOL: Record<string, string[]> = {
  dispat: ['compilation', 'interpretation', 'hybrid', 'local'],
  nx: ['manual-split', 'round-robin', 'best-split', 'waves', 'serial', 'local'],
  lerna: ['manual-split', 'round-robin', 'best-split', 'waves', 'serial', 'local'],
  turbo: ['manual-split', 'round-robin', 'best-split', 'waves', 'serial', 'local'],
};
/** Every runner a tool starts a held task with, its default first. */
const RUNNERS_BY_TOOL: Record<string, string[]> = {
  dispat: ['direct', 'npm'],
  nx: ['npm', 'direct'],
  lerna: ['npm', 'direct'],
  turbo: ['npm', 'bun', 'pnpm'],
};
const NPM_RUNNER_LABEL = 'npm run build (A: the same command line for every tool)';
const BUN_RUNNER_LABEL = "bun run build (B: Turborepo's cheapest start)";
const PNPM_RUNNER_LABEL = 'pnpm run build';
const DISPAT_DIRECT_RUNNER_LABEL = "the hold command, through sh -c (B: dispat's cheapest start)";
const NX_DIRECT_RUNNER_LABEL = "the hold command, through Nx's nx:run-commands (B: the tool's cheapest start)";
const DISPAT_PLAIN_DIRECT_LABEL = 'the hold command, through sh -c';
const NX_PLAIN_DIRECT_LABEL = "the hold command, through Nx's nx:run-commands";
const PACKAGE_MANAGER_RUNNERS = ['npm', 'bun', 'pnpm'];
const HARNESS_DELIVERY = 'harness';
const REMOTE_CACHE_DELIVERY = 'remote-cache';
const MAILBOX_DELIVERY = 'mailbox';
const NO_DELIVERY = 'none';
const HARNESS_DELIVERY_LABEL = 'the harness: executors cloned before the window, outputs copied to the first checkout after it';
const MAILBOX_DELIVERY_LABEL = "dispat's mailbox inside the window; every output returned to the first node and verified (C)";
const RELEASE_MAILBOX_DELIVERY_LABEL = "dispat's mailbox inside the window";
const NO_DELIVERY_LABEL = 'one checkout: nothing to deliver';
const MODE_CELLS = ['wide', 'chain', 'release', 'narrow', 'skew', 'long', 'ladder', 'chains'];
const MODE_EXECUTOR_COUNT = 2;
const FIRST_REPETITION = 1;
const SPREAD_TOLERANCE = 1e-6;
const MEDIAN_HALVES = 2;
const SECONDS_DECIMAL_PLACES = 3;
const RATIO_DECIMAL_PLACES = 1;
const COUNT_DECIMAL_PLACES = 0;
const SINGLE_SAMPLE_COUNT = 1;
const PROPOSAL_DECIMAL_PLACES = 2;
const NOT_MEASURED_TEXT = 'not measured';
const NOT_APPLICABLE_TEXT = 'n/a';
const NO_MODE_TEXT = 'none';
const DEPENDENT_SHAPES = ['chain', 'ladder', 'chains'];
const SWEEP_KINDS_COUNT = 1;
const RELEASE_KINDS_COUNT = 2;
const FIRST_ONLY_RELEASE_KINDS_COUNT = 3;
const MANUAL_SPLIT_LABEL = "manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph)";
const SERIAL_LABEL = 'serial (one executor in dependency order: no scheduling, transport or verification)';
const ROUND_ROBIN_LABEL = 'round-robin (the harness deals packages to the executors in turn: no scheduling, transport or verification)';
const BEST_SPLIT_LABEL = 'best-split (the harness splits by the known durations, longest first: the best static split, no scheduling, transport or verification)';
const WAVES_LABEL = 'waves (the harness runs one level at a time, one package per executor, and waits for every executor between levels)';
const LOCAL_LABEL = "local (one machine, the tool's own scheduler, the executors' two slots together: no distribution)";

class ModesError extends Error {
  constructor(at: string, reason: string) {
    super(`${at}: ${reason}`);
    this.name = 'ModesError';
  }
}

interface RequireOptions { condition: unknown; at: string; reason: string }
function requireModes(options: RequireOptions): void {
  const {condition, at, reason} = options;
  if (!condition) {
    throw new ModesError(at, reason);
  }
}

interface SpreadOptions { values: number[] }
/** The median and range of the samples, or nothing without samples. */
export function spreadOf(options: SpreadOptions): ExperimentSpread | undefined {
  const {values} = options;
  if (values.length === 0) {
    return undefined;
  }
  const sorted = [...values].sort((left, right) => left - right);
  const middle = Math.floor(sorted.length / MEDIAN_HALVES);
  const median = sorted.length % MEDIAN_HALVES === 0 ? (sorted[middle - 1] + sorted[middle]) / MEDIAN_HALVES : sorted[middle];
  return {median, min: sorted[0], max: sorted[sorted.length - 1], samples: sorted.length};
}

interface KindsOptions { cell: ExperimentModesCell }
function taskKindsOf(options: KindsOptions): number {
  const {cell} = options;
  if (!cell.release) {
    return SWEEP_KINDS_COUNT;
  }
  return cell.firstOnly ? FIRST_ONLY_RELEASE_KINDS_COUNT : RELEASE_KINDS_COUNT;
}

interface RunOptions { run: ExperimentModeRun; cell: ExperimentModesCell; at: string }
function validateRun(options: RunOptions): void {
  const {run, cell, at} = options;
  requireModes({condition: RUN_STATUSES.includes(run.status) && Number.isInteger(run.repetition), at, reason: 'repetition status or number is invalid'});
  if (run.status !== 'completed') {
    requireModes({condition: Boolean(run.reason) && run.wallSeconds === undefined && run.firstTaskStartSeconds === undefined &&
      run.executorsReadySeconds === undefined, at, reason: 'a failed repetition must explain itself and carry no duration'});
    return;
  }
  const wall = run.wallSeconds;
  requireModes({condition: typeof wall === 'number' && Number.isFinite(wall) && wall > 0, at, reason: 'a completed repetition has no positive window'});
  requireModes({condition: [run.firstTaskStartSeconds, run.executorsReadySeconds].every((offset) =>
    offset === undefined || (offset >= 0 && offset <= (wall ?? 0))), at, reason: 'an offset lies outside the window'});
  requireModes({condition: Array.isArray(run.tasks) && run.tasks.length === cell.tasks * taskKindsOf({cell}), at, reason: 'a completed repetition lost tasks'});
  const counts = run.counts;
  requireModes({condition: counts === undefined || [counts.effectCommandBytes, counts.interpretedSegmentTasks, counts.preparationEvents,
    counts.claimsAccepted, counts.claimsRefusedRecorded].every((value) => value === undefined || (Number.isInteger(value) && value >= 0)),
  at, reason: 'a count is negative'});
  requireModes({condition: counts?.proposalsPerAcceptedClaim === undefined || counts.proposalsPerAcceptedClaim >= 1, at,
    reason: 'fewer than one proposal per accepted claim'});
}

interface SummaryOptions { record: ExperimentModeRecord; at: string }
function validateSummary(options: SummaryOptions): void {
  const {record, at} = options;
  const completed = record.runs.filter((run) => run.status === 'completed');
  const expected = spreadOf({values: completed.map((run) => run.wallSeconds ?? 0)});
  const actual = record.summary.wallSeconds;
  const isSameSpread = expected === undefined || actual === undefined
    ? expected === actual
    : expected.samples === actual.samples && [[expected.median, actual.median], [expected.min, actual.min], [expected.max, actual.max]]
      .every(([left, right]) => Math.abs(left - right) < SPREAD_TOLERANCE);
  requireModes({condition: record.summary.samples === completed.length && record.summary.excluded === record.runs.length - completed.length &&
    isSameSpread, at, reason: 'the summary is not its repetitions\''});
}

interface ValidateModesOptions { value: unknown; at: string; tool: string }
/** Validates a mode cell's result, refusing what no measurement produces. */
export function validateModes(options: ValidateModesOptions): ExperimentModes {
  const {value, at, tool} = options;
  requireModes({condition: value !== null && typeof value === 'object' && !Array.isArray(value), at, reason: 'must be an object'});
  const result = value as ExperimentModes;
  const {cell} = result;
  requireModes({condition: cell && MODE_CELLS.includes(cell.name) && Number.isInteger(cell.tasks) && cell.tasks > 0 &&
    cell.executors === MODE_EXECUTOR_COUNT && Number.isInteger(result.repetitionsPlanned) && result.repetitionsPlanned >= FIRST_REPETITION &&
    MODE_STATUSES.includes(result.status) && Array.isArray(result.modes), at, reason: 'the fixture, status or repetitions are invalid'});
  if (result.status === 'unsupported') {
    requireModes({condition: Boolean(result.reason) && result.modes.length === 0, at, reason: 'an unsupported cell must explain itself and run no mode'});
    return result;
  }
  requireModes({condition: result.modes.length > 0 && (result.status === 'completed' || Boolean(result.reason)), at, reason: 'a measured cell needs a mode, and a failed one its reason'});
  const rows = new Set<string>();
  for (const [index, record] of result.modes.entries()) {
    const recordAt = `${at}.modes[${index}]`;
    requireModes({condition: (MODES_BY_TOOL[tool] ?? []).includes(record.mode) && Array.isArray(record.runs) && record.summary,
      at: recordAt, reason: `${tool} has no mode ${JSON.stringify(record.mode)}`});
    const runner = runnerOf({tool, record});
    const delivery = deliveryOf({tool, record});
    requireModes({condition: isDeliveryOf({tool, mode: record.mode, delivery}), at: recordAt,
      reason: `${tool} does not deliver mode ${record.mode} through ${JSON.stringify(record.delivery)}`});
    requireModes({condition: (RUNNERS_BY_TOOL[tool] ?? []).includes(runner) && !rows.has(`${record.mode} ${runner} ${delivery}`), at: recordAt,
      reason: `${tool} has no runner ${JSON.stringify(record.runner)}, or records mode ${record.mode} with it and delivery ${delivery} twice`});
    rows.add(`${record.mode} ${runner} ${delivery}`);
    const repetitions = new Set(record.runs.map((run) => run.repetition));
    requireModes({condition: repetitions.size === record.runs.length && record.runs.every((run) =>
      run.repetition >= FIRST_REPETITION && run.repetition <= result.repetitionsPlanned), at: recordAt, reason: 'repetitions are repeated or outside the plan'});
    for (const [runIndex, run] of record.runs.entries()) {
      validateRun({run: {...run, hopSeconds: run.hopSeconds ?? [], orderViolations: run.orderViolations ?? []}, cell, at: `${recordAt}.runs[${runIndex}]`});
    }
    const evidence = record.evidence ?? [];
    requireModes({condition: Array.isArray(evidence) && new Set(evidence.map((run) => run.repetition)).size === evidence.length &&
      evidence.every((run) => run.repetition >= FIRST_REPETITION), at: recordAt, reason: 'evidence repetitions are repeated or below the first'});
    for (const [runIndex, run] of evidence.entries()) {
      validateRun({run: {...run, hopSeconds: run.hopSeconds ?? [], orderViolations: run.orderViolations ?? []}, cell, at: `${recordAt}.evidence[${runIndex}]`});
    }
    validateSummary({record, at: recordAt});
  }
  return result;
}

interface SpreadTextOptions { spread?: ExperimentSpread }
/** `9.773s (n=1)` or `8.500s [7.000–10.000] (n=4)`, as the report tool writes it. */
export function spreadSecondsText(options: SpreadTextOptions): string {
  const {spread} = options;
  if (spread === undefined) {
    return NOT_MEASURED_TEXT;
  }
  const median = `${spread.median.toFixed(SECONDS_DECIMAL_PLACES)}s`;
  if (spread.samples === SINGLE_SAMPLE_COUNT) {
    return `${median} (n=1)`;
  }
  return `${median} [${spread.min.toFixed(SECONDS_DECIMAL_PLACES)}–${spread.max.toFixed(SECONDS_DECIMAL_PLACES)}] (n=${spread.samples})`;
}

interface SpreadCountOptions { spread?: ExperimentSpread; places: number }
function spreadCountText(options: SpreadCountOptions): string {
  const {spread, places} = options;
  if (spread === undefined) {
    return NOT_MEASURED_TEXT;
  }
  const median = spread.median.toFixed(places);
  if (spread.min === spread.max) {
    return median;
  }
  return `${median} [${spread.min.toFixed(places)}–${spread.max.toFixed(places)}]`;
}

interface ModeLabelOptions { mode: string }
/** Names a comparison mode for what it is, so it is not read as a competing scheduler. */
export function modeLabel(options: ModeLabelOptions): string {
  const {mode} = options;
  if (mode === 'manual-split') {
    return MANUAL_SPLIT_LABEL;
  }
  if (mode === 'serial') {
    return SERIAL_LABEL;
  }
  if (mode === 'local') {
    return LOCAL_LABEL;
  }
  if (mode === 'round-robin') {
    return ROUND_ROBIN_LABEL;
  }
  if (mode === 'best-split') {
    return BEST_SPLIT_LABEL;
  }
  if (mode === 'waves') {
    return WAVES_LABEL;
  }
  return mode;
}

interface RunnerOfOptions { tool: string; record: ExperimentModeRecord }
/** The runner a record names, or the tool's default for a record written before runners were recorded. */
export function runnerOf(options: RunnerOfOptions): string {
  const {tool, record} = options;
  return record.runner || (RUNNERS_BY_TOOL[tool]?.[0] ?? '');
}

interface DeliveryOfOptions { tool: string; record: Pick<ExperimentModeRecord, 'mode' | 'delivery'> }
/**
 * How a record's source and outputs were delivered: the delivery it names, or
 * for a record written before deliveries were recorded the one its tool and
 * mode had: none locally, dispat's mailbox, the harness's copy otherwise.
 */
export function deliveryOf(options: DeliveryOfOptions): string {
  const {tool, record} = options;
  if (record.delivery) {
    return record.delivery;
  }
  if (record.mode === 'local') {
    return NO_DELIVERY;
  }
  return tool === 'dispat' ? MAILBOX_DELIVERY : HARNESS_DELIVERY;
}

interface IsDeliveryOfOptions { tool: string; mode: string; delivery: string }
/** Whether a tool can have delivered a mode so: as it always did, or a comparison split through its remote cache. */
function isDeliveryOf(options: IsDeliveryOfOptions): boolean {
  const {tool, mode, delivery} = options;
  if (delivery === deliveryOf({tool, record: {mode}})) {
    return true;
  }
  return delivery === REMOTE_CACHE_DELIVERY && tool !== 'dispat' && mode !== 'local';
}

interface DeliveryLabelOptions { tool: string; delivery: string; release: boolean }
/**
 * How a row's source reached its executors and their outputs the first
 * checkout, naming reading C, in which every tool delivers both inside the
 * window by its own documented means. The release compares no tool, so its
 * mailbox rows name no reading. The report tool's deliveryLabel writes the
 * same strings.
 */
export function deliveryLabel(options: DeliveryLabelOptions): string {
  const {tool, delivery, release} = options;
  if (delivery === MAILBOX_DELIVERY) {
    return release ? RELEASE_MAILBOX_DELIVERY_LABEL : MAILBOX_DELIVERY_LABEL;
  }
  if (delivery === REMOTE_CACHE_DELIVERY) {
    const cache = tool === 'turbo' ? "Turborepo's" : "Nx's";
    return `each executor clones inside the window; outputs through ${cache} remote cache, restored by a run on the first checkout (C)`;
  }
  if (delivery === HARNESS_DELIVERY) {
    return HARNESS_DELIVERY_LABEL;
  }
  return delivery === NO_DELIVERY ? NO_DELIVERY_LABEL : delivery;
}

interface RunnerLabelOptions { tool: string; runner: string; delivery?: string }
/**
 * What started each held task, and the reading the row belongs to: (A) every
 * tool runs the same command line, (B) each tool runs the same hold the
 * cheapest way it supports. A remote-cache row belongs to reading C, which
 * its delivery names, so its runner carries no reading. The report tool's
 * runnerLabel writes the same strings.
 */
export function runnerLabel(options: RunnerLabelOptions): string {
  const {tool, runner, delivery} = options;
  if (delivery === REMOTE_CACHE_DELIVERY) {
    if (PACKAGE_MANAGER_RUNNERS.includes(runner)) {
      return `${runner} run build`;
    }
    if (runner === 'direct') {
      return tool === 'dispat' ? DISPAT_PLAIN_DIRECT_LABEL : NX_PLAIN_DIRECT_LABEL;
    }
    return runner;
  }
  if (runner === 'npm') {
    return NPM_RUNNER_LABEL;
  }
  if (runner === 'bun') {
    return BUN_RUNNER_LABEL;
  }
  if (runner === 'pnpm') {
    return PNPM_RUNNER_LABEL;
  }
  if (runner === 'direct') {
    return tool === 'dispat' ? DISPAT_DIRECT_RUNNER_LABEL : NX_DIRECT_RUNNER_LABEL;
  }
  return runner;
}

interface OutcomeOptions { result: ExperimentModes }
function outcomeText(options: OutcomeOptions): string {
  const {result} = options;
  return result.reason ? `${result.status}: ${result.reason}` : result.status;
}

interface FirstStartsOptions { record: ExperimentModeRecord }
/**
 * Every repetition's first build start, `r1 1.586s, r2 4.695s`: the start
 * can land at either of two distant values because of queueing in the
 * engine, and a median of three would hide which one each run drew. The
 * report tool's firstStartsOf writes the same strings.
 */
export function firstStartsText(options: FirstStartsOptions): string {
  const {record} = options;
  if (record.runs.length === 0) {
    return NOT_MEASURED_TEXT;
  }
  return [...record.runs].sort((left, right) => left.repetition - right.repetition).map((run) =>
    run.firstTaskStartSeconds === undefined
      ? `r${run.repetition} ${NOT_MEASURED_TEXT}`
      : `r${run.repetition} ${run.firstTaskStartSeconds.toFixed(SECONDS_DECIMAL_PLACES)}s`).join(', ');
}

interface ModeCellsOptions { cells: ExperimentCell[] }
/** One row per mode cell, tool, mode, runner and delivery, and one for a cell that ran no mode. */
export function modeRows(options: ModeCellsOptions): ModeRow[] {
  const {cells} = options;
  return cells.flatMap((cell) => {
    const result = cell.modes;
    if (result === undefined) {
      return [];
    }
    const outcome = outcomeText({result});
    if (result.modes.length === 0) {
      return [{id: cell.id, cell: result.cell.name, tool: cell.tool, mode: NO_MODE_TEXT, runner: NOT_MEASURED_TEXT, delivery: NOT_MEASURED_TEXT, trials: '0 / 0', window: NOT_MEASURED_TEXT,
        firstBuild: NOT_MEASURED_TEXT, executorsReady: NOT_MEASURED_TEXT, hop: NOT_MEASURED_TEXT, gitPerTask: NOT_MEASURED_TEXT,
        refs: NOT_MEASURED_TEXT, plans: NOT_MEASURED_TEXT, preparations: NOT_MEASURED_TEXT, proposals: NOT_MEASURED_TEXT, effectBytes: NOT_MEASURED_TEXT, interpreted: NOT_MEASURED_TEXT, outcome}];
    }
    return result.modes.map((record) => {
      const {summary} = record;
      const runner = runnerOf({tool: cell.tool, record});
      const delivery = deliveryOf({tool: cell.tool, record});
      const runnerSuffix = runner === RUNNERS_BY_TOOL[cell.tool]?.[0] ? '' : `-${runner}`;
      const deliverySuffix = delivery === REMOTE_CACHE_DELIVERY ? `-${delivery}` : '';
      return {
        id: `${cell.id}-${record.mode}${runnerSuffix}${deliverySuffix}`, cell: result.cell.name, tool: cell.tool, mode: modeLabel({mode: record.mode}),
        runner: runnerLabel({tool: cell.tool, runner, delivery}),
        delivery: deliveryLabel({tool: cell.tool, delivery, release: result.cell.release}),
        trials: `${summary.samples} / ${result.repetitionsPlanned}`,
        window: spreadSecondsText({spread: summary.wallSeconds}),
        firstBuild: firstStartsText({record}),
        executorsReady: spreadSecondsText({spread: summary.executorsReadySeconds}),
        hop: DEPENDENT_SHAPES.includes(result.cell.shape) ? spreadSecondsText({spread: summary.hopSeconds}) : NOT_APPLICABLE_TEXT,
        gitPerTask: `${spreadCountText({spread: summary.coordinatorGitPerTask, places: RATIO_DECIMAL_PLACES})} / ${spreadCountText({spread: summary.executorGitPerTask, places: RATIO_DECIMAL_PLACES})}`,
        refs: spreadCountText({spread: summary.refsCreated, places: COUNT_DECIMAL_PLACES}),
        plans: `${spreadCountText({spread: summary.coordinatorPlans, places: COUNT_DECIMAL_PLACES})} / ${spreadCountText({spread: summary.executorPlans, places: COUNT_DECIMAL_PLACES})}`,
        preparations: spreadCountText({spread: summary.preparationEvents, places: COUNT_DECIMAL_PLACES}),
        proposals: spreadCountText({spread: summary.proposalsPerAcceptedClaim, places: PROPOSAL_DECIMAL_PLACES}),
        effectBytes: result.cell.release ? spreadCountText({spread: summary.effectCommandBytes, places: COUNT_DECIMAL_PLACES}) : NOT_APPLICABLE_TEXT,
        interpreted: result.cell.release ? spreadCountText({spread: summary.interpretedSegmentTasks, places: COUNT_DECIMAL_PLACES}) : NOT_APPLICABLE_TEXT,
        outcome,
      };
    });
  });
}

/** The readings a comparison table shows: A, every tool through `npm run build`; B, each tool's cheapest start; C, B with the source and outputs delivered inside the window. */
export type ComparisonReading = 'A' | 'B' | 'C';

const CHEAPEST_RUNNERS: Record<string, string> = {dispat: 'direct', nx: 'direct', lerna: 'direct', turbo: 'bun'};
const DISPAT_COMPARED_MODE = 'compilation';

interface FastestRunOptions { tool: string; reading: ComparisonReading; records: ExperimentModeRecord[] }
/**
 * A tool's figure for one cell and reading: its fastest completed row of that
 * reading by window median, a split or its run on one machine. A run on one
 * machine has nothing to deliver, so it stands in reading C beside the
 * remote-cache rows, and a table of reading C never shows a tool slower than
 * its own one-machine run. dispat's figure is its compilation mode. Undefined
 * where the reading has no measured row.
 */
export function fastestRun(options: FastestRunOptions): {record: ExperimentModeRecord; median: number} | undefined {
  const {tool, reading, records} = options;
  const runner = reading === 'A' ? 'npm' : CHEAPEST_RUNNERS[tool];
  const candidates = records.filter((record) => {
    const delivery = deliveryOf({tool, record});
    if (runnerOf({tool, record}) !== runner || record.summary.wallSeconds === undefined) {
      return false;
    }
    if (tool === 'dispat') {
      return record.mode === DISPAT_COMPARED_MODE;
    }
    if (record.mode === 'local') {
      return true;
    }
    return reading === 'C' ? delivery === REMOTE_CACHE_DELIVERY : delivery !== REMOTE_CACHE_DELIVERY;
  });
  let fastest: {record: ExperimentModeRecord; median: number} | undefined;
  for (const record of candidates) {
    const median = record.summary.wallSeconds?.median ?? Number.POSITIVE_INFINITY;
    if (fastest === undefined || median < fastest.median) {
      fastest = {record, median};
    }
  }
  return fastest;
}
