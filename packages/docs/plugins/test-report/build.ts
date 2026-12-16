import type {ExperimentBuild} from './types';
import {spreadOf, spreadSecondsText} from './modes.ts';

const COMPLETED_STATUS = 'completed';
const NOT_MEASURED_TEXT = 'not measured';
const DURATION_DECIMAL_PLACES = 3;
const UNKNOWN_BINARY_TEXT = 'not recorded';

export interface BuildResultOptions { result: ExperimentBuild }

export function buildStatus(options: BuildResultOptions): string {
  const {result} = options;
  return result.reason ? `${result.status}: ${result.reason}` : result.status;
}

export function buildElapsed(options: BuildResultOptions): string {
  const {result} = options;
  if (result.status !== COMPLETED_STATUS || result.seconds === undefined) return NOT_MEASURED_TEXT;
  return `${result.seconds.toFixed(DURATION_DECIMAL_PLACES)}s`;
}

export function buildBinary(options: BuildResultOptions): string {
  const {result} = options;
  return result.binaryId ?? UNKNOWN_BINARY_TEXT;
}

const FIRST_REPETITION = 1;
const STARTUP_DECIMAL_PLACES = 3;
const NOT_RECORDED_TEXT = 'not recorded';
const MANUAL_SPLIT_MODE = 'manual-split';
const MANUAL_SPLIT_LABEL = "manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph)";

/** A build record's repetition; a record written before repetitions were numbered was its only one. */
export function buildRepetition(options: BuildResultOptions): number {
  const {result} = options;
  return result.repetition ?? FIRST_REPETITION;
}

interface OffsetOptions { seconds?: number }
function offsetText(options: OffsetOptions): string {
  const {seconds} = options;
  return seconds === undefined ? NOT_RECORDED_TEXT : `${seconds.toFixed(STARTUP_DECIMAL_PLACES)}s`;
}

/** When the executors were ready, after the window opened, or why that is absent. */
export function buildExecutorsReady(options: BuildResultOptions): string {
  const {result} = options;
  if (result.startup === undefined) return NOT_RECORDED_TEXT;
  if (result.startup.executorsReadySeconds === undefined) return result.startup.reason ?? NOT_RECORDED_TEXT;
  return offsetText({seconds: result.startup.executorsReadySeconds});
}

/** When the first task started, after the window opened. */
export function buildFirstTaskStart(options: BuildResultOptions): string {
  const {result} = options;
  return offsetText({seconds: result.startup?.firstTaskStartSeconds});
}

export interface BuildModeOptions { mode: string }
/** Names the harness's own assignment for what it is, so it is not read as a competing scheduler. */
export function buildModeLabel(options: BuildModeOptions): string {
  const {mode} = options;
  return mode === MANUAL_SPLIT_MODE ? MANUAL_SPLIT_LABEL : mode;
}

export interface BuildSummaryRow {
  id: string;
  tool: string;
  mode: string;
  profile: string;
  trials: string;
  elapsed: string;
  executorsReady: string;
  firstTaskStart: string;
}

export interface BuildSummaryEntry { tool: string; result: ExperimentBuild }
export interface BuildSummaryOptions { entries: BuildSummaryEntry[] }

/**
 * One row per tool, mode and profile over its repetitions. Only completed
 * trials have durations; a failed, blocked or unsupported one counts as a
 * trial and nothing else.
 */
export function buildSummaryRows(options: BuildSummaryOptions): BuildSummaryRow[] {
  const {entries} = options;
  const keys = [...new Set(entries.map(({tool, result}) => JSON.stringify([tool, result.mode, result.profile])))];
  return keys.map((key) => {
    const [tool, mode, profile] = JSON.parse(key) as [string, string, string];
    const group = entries.filter((entry) => JSON.stringify([entry.tool, entry.result.mode, entry.result.profile]) === key);
    const completed = group.filter(({result}) => result.status === COMPLETED_STATUS && result.seconds !== undefined);
    const seconds = completed.map(({result}) => result.seconds ?? 0);
    const ready = completed.flatMap(({result}) => result.startup?.executorsReadySeconds === undefined ? [] : [result.startup.executorsReadySeconds]);
    const first = completed.flatMap(({result}) => result.startup?.firstTaskStartSeconds === undefined ? [] : [result.startup.firstTaskStartSeconds]);
    return {
      id: key, tool, mode: buildModeLabel({mode}), profile, trials: `${completed.length} / ${group.length}`,
      elapsed: spreadSecondsText({spread: spreadOf({values: seconds})}),
      executorsReady: spreadSecondsText({spread: spreadOf({values: ready})}),
      firstTaskStart: spreadSecondsText({spread: spreadOf({values: first})}),
    };
  });
}
