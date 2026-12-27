// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import {readFileSync} from 'node:fs';
import {createRequire} from 'node:module';
import {resolve} from 'node:path';
import {argv} from 'node:process';

const TOKENIZER_ARGUMENT_INDEX = 2;
const TOKENIZER_VERSION = '1.0.21';
const TOKEN_ENCODING = 'o200k_base';
const PERCENT_MULTIPLIER = 100;
const DISPAT_WORKFLOW_NAME = 'dispat';
const INPUT_DIRECTORY = new URL('./inputs/', import.meta.url);

const tokenizerArgument = argv[TOKENIZER_ARGUMENT_INDEX];
if (!tokenizerArgument) throw new Error('Pass the installed js-tiktoken directory as the first argument.');
const tokenizerPath = resolve(tokenizerArgument);
const metadata = JSON.parse(readFileSync(resolve(tokenizerPath, 'package.json'), 'utf8'));
if (metadata.name !== 'js-tiktoken' || metadata.version !== TOKENIZER_VERSION) {
  throw new Error(`The count requires js-tiktoken ${TOKENIZER_VERSION}.`);
}
const require = createRequire(import.meta.url);
const {getEncoding} = require(tokenizerPath);
const encoder = getEncoding(TOKEN_ENCODING);

const workflows = [
  {name: 'Changesets with Bash', steps: 'changesets.yml', settings: ['changesets.json'], retry: ['missing.sh']},
  {name: 'Manual CI/CD', steps: 'manual.yml', settings: [], retry: []},
  {name: 'Turborepo + Changesets', steps: 'turbo.yml', settings: ['turbo.json', 'changesets.json'], retry: ['missing.sh']},
  {name: 'Nx', steps: 'nx.yml', settings: ['nx.json'], retry: ['nx-retry.yml']},
  {name: 'Lerna', steps: 'lerna.yml', settings: ['lerna.json', 'lerna/nx.json'], retry: ['lerna-retry.yml']},
  {name: DISPAT_WORKFLOW_NAME, steps: 'dispat.yml', settings: ['dispat.yaml'], retry: []},
];

function countTokens(options) {
  const {filename} = options;
  const text = readFileSync(new URL(`${filename}.txt`, INPUT_DIRECTORY), 'utf8');
  return encoder.encode(text).length;
}

function countCategory(options) {
  const {files} = options;
  return files.reduce((total, filename) => total + countTokens({filename}), 0);
}

const rows = workflows.map((workflow) => {
  const {name, steps, settings, retry} = workflow;
  const stepCount = countTokens({filename: steps});
  const settingCount = countCategory({files: settings});
  const retryCount = countCategory({files: retry});
  return {name, steps: stepCount, settings: settingCount, retry: retryCount, total: stepCount + settingCount + retryCount};
});
const dispat = rows.find((row) => row.name === DISPAT_WORKFLOW_NAME);

console.table(rows.map((row) => ({
  ...row,
  fewerWithDispat: row === dispat ? '—' : `${Math.round(PERCENT_MULTIPLIER * (row.total - dispat.total) / row.total)}%`,
})));
