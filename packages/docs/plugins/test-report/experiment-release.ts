import fs from 'node:fs/promises';
import path from 'node:path';

import {validateKdeAttachment} from '../experiment-records/records.mjs';
import type {KDERecord} from './kde.ts';

type Campaign = 'release' | 'modes' | 'builds';

export interface ExperimentRelease {
  version: string;
  alpineVersion: string;
  imageId: string;
  newerDocumentedAlpineVersion?: string;
  measuredIn: Record<Campaign, string>;
  kde?: KDEPublication;
}

interface KDEPublication {
  sha256: string;
  record: KDERecord;
}

function readKDE(value: unknown): KDEPublication | undefined {
  if (value === undefined) return undefined;
  validateKdeAttachment(value);
  const {record, sha256} = value as KDEPublication;
  return {record, sha256};
}

const versionParts = /^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$/;
const digits = /^\d+$/;

function isOlder(measured: string, documented: string): boolean {
  const prior = versionParts.exec(measured);
  const current = versionParts.exec(documented);
  if (!prior || !current) return false;
  for (const index of [1, 2, 3]) {
    const left = BigInt(prior[index]);
    const right = BigInt(current[index]);
    if (left !== right) return left < right;
  }
  if (!prior[4]) return false;
  if (!current[4]) return true;
  const left = prior[4].split('.');
  const right = current[4].split('.');
  for (const [index, identifier] of left.entries()) {
    const other = right[index];
    if (other === undefined) return false;
    if (identifier === other) continue;
    const leftNumeric = digits.test(identifier);
    const rightNumeric = digits.test(other);
    if (leftNumeric && rightNumeric) {
      const first = BigInt(identifier);
      const second = BigInt(other);
      if (first === second) continue;
      return first < second;
    }
    if (leftNumeric !== rightNumeric) return leftNumeric;
    return identifier < other;
  }
  return left.length < right.length;
}

function readIdentity(value: unknown): ExperimentRelease {
  const {version, documentedAlpineVersion, campaigns: records, kde, schemaVersion} = value as {
    version: string;
    documentedAlpineVersion?: string;
    kde?: unknown;
    schemaVersion?: number;
    campaigns: Record<Campaign, {alpineVersion: string; imageId: string; measuredIn: string}>;
  };
  if ((schemaVersion === 2) !== (kde !== undefined)) {
    throw new Error('KDE experiment: unexpected release manifest schema');
  }
  const publication = readKDE(kde);
  return {
    ...(publication ? {kde: publication} : {}),
    version,
    alpineVersion: records.release.alpineVersion,
    imageId: records.release.imageId,
    newerDocumentedAlpineVersion: documentedAlpineVersion && isOlder(records.release.alpineVersion, documentedAlpineVersion)
      ? documentedAlpineVersion : undefined,
    measuredIn: {
      release: records.release.measuredIn,
      modes: records.modes.measuredIn,
      builds: records.builds.measuredIn,
    },
  };
}

export async function experimentReleases(siteDir: string, archiveVersion: string): Promise<Record<string, ExperimentRelease>> {
  const byVersion: Record<string, ExperimentRelease> = {};
  const archived = path.join(siteDir, 'static', 'test-reports', 'experiment-releases');
  try {
    for (const file of (await fs.readdir(archived)).filter((file) => file.endsWith('.json')).sort()) {
      byVersion[file.slice(0, -5)] = readIdentity(JSON.parse(await fs.readFile(path.join(archived, file), 'utf8')));
    }
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw error;
  }

  let source: string;
  try {
    source = await fs.readFile(path.join(siteDir, 'data', 'experiments-release.json'), 'utf8');
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw error;
    return byVersion;
  }
  const identity = readIdentity(JSON.parse(source));
  byVersion.current = identity;
  if (archiveVersion) {
    // The existing test-report export preserves this directory with the rest of the snapshot.
    await fs.mkdir(archived, {recursive: true});
    await fs.writeFile(path.join(archived, `${archiveVersion}.json`), source);
    byVersion[archiveVersion] = identity;
  }
  return byVersion;
}
