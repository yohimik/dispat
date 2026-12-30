// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import {DISPAT_WORKFLOW_NAME, readInput, WORKFLOWS} from './workflows.mjs';

const LINE_TERMINATOR = '\n';

function countLines(options) {
  const {filename} = options;
  const text = readInput({filename});
  if (!text.endsWith(LINE_TERMINATOR)) throw new Error(`input ${filename} does not end with a newline`);
  return text.split(LINE_TERMINATOR).length - 1;
}

function countCategory(options) {
  const {files} = options;
  return files.reduce((total, filename) => total + countLines({filename}), 0);
}

const rows = WORKFLOWS.map((workflow) => {
  const {name, steps, settings, retry} = workflow;
  const stepCount = countLines({filename: steps});
  const settingCount = countCategory({files: settings});
  const retryCount = countCategory({files: retry});
  const workflowAndRetry = stepCount + retryCount;
  return {name, steps: stepCount, settings: settingCount, retry: retryCount, workflowAndRetry, total: workflowAndRetry + settingCount};
});
const alternatives = rows.filter((row) => row.name !== DISPAT_WORKFLOW_NAME);

function formatRange(options) {
  const {values} = options;
  return `${Math.min(...values)} to ${Math.max(...values)}`;
}

console.table(rows);
console.log(`Workflow and retry lines for the alternatives: ${formatRange({values: alternatives.map((row) => row.workflowAndRetry)})}`);
console.log(`Total lines for the alternatives: ${formatRange({values: alternatives.map((row) => row.total)})}`);
