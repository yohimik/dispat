import {canonicalKdeJSON, validateKdeRecord} from './kde.mjs';
import {createHash} from 'node:crypto';
import {gzipSync, gunzipSync} from 'node:zlib';

export const campaigns = Object.freeze(['release', 'modes', 'builds']);
export const manifestName = 'experiments-manifest.json';
export const archiveName = (campaign) => `experiments-${campaign}.json.gz`;
export const maximumManifestBytes = 1024 * 1024;
export const maximumArchiveBytes = 64 * 1024 * 1024;
const maximumExpandedBytes = 128 * 1024 * 1024;
const schemaVersion = 1;
const kdeManifestSchemaVersion = 2;
const shaPattern = /^[0-9a-f]{64}$/;
const commitPattern = /^[0-9a-f]{40}$/;
const imagePattern = /^sha256:[0-9a-f]{64}$/;
const cellPattern = /^[a-z0-9][a-z0-9_-]*$/;
const versionPattern = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$/;
const timePattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{3})?Z$/;
const toolNamePattern = /^(?:@[a-z0-9-]+\/)?[a-z0-9-]+$/;
const platformPattern = /^linux\/(?:amd64|arm64)$/;

const check = (condition, message) => {
  if (!condition) throw new Error(message);
};

export function releaseTag(version) {
  check(typeof version === 'string' && versionPattern.test(version), 'invalid experiments release version');
  return `tests/experiments/v${version}`;
}

export function serviceTag(serviceVersion) {
  check(matching(serviceVersion, versionPattern), 'invalid planned service version');
  return `services/dispat/v${serviceVersion}`;
}

export function serviceIdentity(serviceVersion, serviceSha256) {
  serviceTag(serviceVersion);
  check(matching(serviceSha256, shaPattern), 'invalid planned service digest');
  return {serviceVersion, serviceSha256};
}

export function digest(data) {
  return createHash('sha256').update(data).digest('hex');
}

function object(value) {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

function exactKeys(value, keys) {
  return object(value) && Object.keys(value).length === keys.length &&
    keys.every((key) => Object.hasOwn(value, key));
}

function matching(value, pattern) {
  return typeof value === 'string' && pattern.test(value);
}

function time(value) {
  return matching(value, timePattern) && Number.isFinite(Date.parse(value));
}

function cellNames(cells) {
  return Array.isArray(cells) && cells.length > 0 && cells.every((cell) => matching(cell, cellPattern)) &&
    new Set(cells).size === cells.length;
}

function category(cell) {
  if (cell.startsWith('modes-')) return 'modes';
  if (cell.startsWith('llvm-') || cell.startsWith('linux-kernel-')) return 'builds';
  return 'release';
}

export function validateManifest(manifest, version, alpineVersion) {
  releaseTag(version);
  const hasKde = manifest?.schemaVersion === kdeManifestSchemaVersion;
  const fields = ['schemaVersion', 'version', 'campaigns', ...(hasKde ? ['kde'] : [])];
  check(exactKeys(manifest, fields) && (hasKde || manifest.schemaVersion === schemaVersion),
    'unknown experiment manifest schema');
  if (hasKde) validateKdeAttachment(manifest.kde);
  check(manifest.version === version, 'experiment manifest names a different release');
  check(exactKeys(manifest.campaigns, campaigns), 'experiment manifest must name all three campaigns');
  let common;
  for (const campaign of campaigns) {
    const record = manifest.campaigns[campaign];
    const fields = ['archive', 'sha256', 'bytes', 'inputSha256', 'alpineVersion', 'imageId', 'platform',
      'experimentsImageId', 'harnessCommit', 'tools', 'runner', 'cells', 'startedAt', 'endedAt', 'measuredIn'];
    check(exactKeys(record, fields), `${campaign}: incomplete measurement identity`);
    check(record.archive === archiveName(campaign) && matching(record.sha256, shaPattern) &&
      matching(record.inputSha256, shaPattern) && Number.isSafeInteger(record.bytes) &&
      record.bytes > 0 && record.bytes <= maximumArchiveBytes, `${campaign}: invalid archive identity`);
    check(matching(record.alpineVersion, versionPattern) &&
      matching(record.imageId, imagePattern) && matching(record.experimentsImageId, imagePattern) &&
      matching(record.platform, platformPattern) && matching(record.harnessCommit, commitPattern),
    `${campaign}: invalid measured image or harness identity`);
    if (alpineVersion !== undefined) {
      check(record.alpineVersion === alpineVersion,
        `${campaign}: measured on Alpine ${record.alpineVersion}, expected Alpine ${alpineVersion}`);
    }
    const identity = [record.alpineVersion, record.imageId, record.platform].join(' ');
    common ??= identity;
    check(common === identity, `${campaign}: campaigns disagree on the measured Alpine image`);
    check(matching(record.runner, cellPattern) && matching(record.measuredIn, versionPattern) &&
      exactKeys(record.tools, Object.keys(record.tools ?? {})) && Object.keys(record.tools).length > 0 &&
      Object.entries(record.tools).every(([name, value]) => matching(name, toolNamePattern) && matching(value, versionPattern)),
    `${campaign}: invalid public runner, tools or measuring release`);
    check(time(record.startedAt) && time(record.endedAt) && Date.parse(record.startedAt) <= Date.parse(record.endedAt),
      `${campaign}: invalid measurement times`);
    check(cellNames(record.cells) && record.cells.every((cell) => category(cell) === campaign),
      `${campaign}: invalid or repeated cell name`);
  }
  return manifest;
}

export function validateKdeAttachment(attachment) {
  check(exactKeys(attachment, ['sha256', 'record', 'inputs']) && matching(attachment.sha256, shaPattern),
    'invalid KDE experiment attachment');
  validateKdeRecord(attachment.record, attachment.inputs);
  check(digest(canonicalKdeJSON(attachment.record)) === attachment.sha256,
    'KDE experiment digest differs from the attached record');
}

export function newManifest(version, records, kde) {
  const manifest = {schemaVersion: kde ? kdeManifestSchemaVersion : schemaVersion, version, campaigns: records};
  if (kde) manifest.kde = kde;
  validateManifest(manifest, version);
  check(Buffer.byteLength(JSON.stringify(manifest, null, 2) + '\n') <= maximumManifestBytes,
    'experiment manifest exceeds the attachment size limit');
  return manifest;
}

export function packArchive(campaign, records) {
  return gzipSync(JSON.stringify({schemaVersion, campaign, records}));
}

export function unpackArchive(campaign, record, data) {
  check(data.byteLength === record.bytes && digest(data) === record.sha256,
    `${record.archive}: SHA-256 or size does not match the manifest`);
  const archive = JSON.parse(gunzipSync(data, {maxOutputLength: maximumExpandedBytes}));
  check(exactKeys(archive, ['schemaVersion', 'campaign', 'records']) &&
    archive.schemaVersion === schemaVersion && archive.campaign === campaign && Array.isArray(archive.records),
  `${record.archive}: unknown experiment archive schema`);
  const actual = archive.records.map((cell) => cell?.name);
  check(cellNames(actual) && JSON.stringify(actual) === JSON.stringify(record.cells),
    `${record.archive}: archive members disagree with the manifest`);
  for (const cell of archive.records) {
    check(exactKeys(cell, ['name', 'verdict', 'observation']) && object(cell.verdict) &&
      typeof cell.verdict.experiment === 'string' && typeof cell.verdict.tool === 'string' &&
      typeof cell.verdict.passed === 'boolean' && (cell.observation === null || object(cell.observation)),
    `${record.archive}: invalid public record for ${cell.name}`);
  }
  return archive.records;
}
