// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import {readFileSync} from 'node:fs';

const INPUT_DIRECTORY = new URL('./inputs/', import.meta.url);
const INPUT_EXTENSION = '.txt';

export const DISPAT_WORKFLOW_NAME = 'dispat';

export const WORKFLOWS = [
  {name: 'Changesets with Bash', steps: 'changesets.yml', settings: ['changesets.json'], retry: ['missing.sh']},
  {name: 'Manual CI/CD', steps: 'manual.yml', settings: [], retry: []},
  {name: 'Turborepo + Changesets', steps: 'turbo.yml', settings: ['turbo.json', 'changesets.json'], retry: ['missing.sh']},
  {name: 'Nx', steps: 'nx.yml', settings: ['nx.json'], retry: ['nx-retry.yml']},
  {name: 'Lerna', steps: 'lerna.yml', settings: ['lerna.json', 'lerna/nx.json'], retry: ['lerna-retry.yml']},
  {name: DISPAT_WORKFLOW_NAME, steps: 'dispat.yml', settings: ['dispat.yaml'], retry: []},
];

export function readInput(options) {
  const {filename} = options;
  return readFileSync(new URL(`${filename}${INPUT_EXTENSION}`, INPUT_DIRECTORY), 'utf8');
}
