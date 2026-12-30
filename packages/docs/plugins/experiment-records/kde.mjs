import fs from 'node:fs/promises';
import path from 'node:path';
import {createHash} from 'node:crypto';

const rows = {
  small: ['libkdegames', 'kmines', 'kfourinline'],
  large: ['ktexteditor', 'kate', 'kdevelop'],
};
const pins = {
  libkdegames: ['games/libkdegames', 'refs/tags/v26.08.3', '06d0001946685647ba47e85b620955ea4ea6f53c', 'release/26.08'],
  kmines: ['games/kmines', 'refs/tags/v26.08.3', 'd9a03b0edfb8f0a1ec0dec0690217593d65ca8ed', 'release/26.08'],
  kfourinline: ['games/kfourinline', 'refs/tags/v26.08.3', '49b55624c61a35dca2feaf1d30659520c783e593', 'release/26.08'],
  ktexteditor: ['frameworks/ktexteditor', 'refs/tags/v6.32.0', 'b729072096847ede21a6f62e4ad0159aa00dbd57', 'master'],
  kate: ['utilities/kate', 'refs/tags/v26.08.3', '6d59387789f1a3d57cb9b93e23138606381be36e', 'release/26.08'],
  kdevelop: ['kdevelop/kdevelop', 'refs/tags/v26.08.3', '6bc5d0dd843cf8e9108bbecc5c85a8dfd88a9b5e', 'release/26.08'],
};
const utilities = '0d79e12bec49cbafbc9b5695b8704e62d1980f39';
const metadata = '2adbc7bce252c652917522f951b1de494539d77b';
const dispatCommit = '72f5a05d5a4174d5e7635d4102552dceeba279aa';
const imageDigest = 'f6e8d50bcebbf8bc0a60ad7e7518aa0010beb873213ef1bf5d4e0c88556ed336';
const arms = ['kde-serial', 'kde-parallel', 'dispat-fleet'];
const memoryLimit = 16 * 1024 ** 3;
const fleetRoles = ['first-node', 'worker-a', 'worker-b'];
const maximumFileBytes = 1024 ** 2;
const sha = value => typeof value === 'string' && /^[0-9a-f]{64}$/.test(value);
const oid = value => typeof value === 'string' && /^[0-9a-f]{40}$/.test(value);
const count = value => Number.isSafeInteger(value) && value >= 0;
const token = value => typeof value === 'string' && /^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/.test(value);
const channel = value => token(value) || typeof value === 'string' && /^release\/[0-9]+\.[0-9]+$/.test(value);
const hash = bytes => createHash('sha256').update(bytes).digest('hex');
const match = (a, b) => Array.isArray(a) && a.length === b.length && a.every((value, i) => value === b[i]);

export const canonicalKdeJSON = value => Buffer.from(JSON.stringify(value) + '\n', 'utf8');

function check(valid, message) {
  if (!valid) throw new Error(`KDE record: ${message}`);
}

function fields(value, names, context) {
  const expected = names.split(' ');
  check(value && typeof value === 'object' && !Array.isArray(value) &&
    Object.keys(value).length === expected.length && expected.every(key => Object.hasOwn(value, key)),
  `${context} has unknown or missing fields`);
}

function descriptor(value, context) {
  fields(value, 'sha256 bytes', context);
  check(sha(value.sha256) && count(value.bytes) && value.bytes > 0, `${context} has invalid digest or size`);
}

function validateSource(value, id, pin) {
  fields(value, 'id url ref revision channel tree payload', id);
  const [repository, ref, revision, releaseChannel] = pin;
  check(value.id === id && value.url === `https://invent.kde.org/${repository}.git` &&
    value.ref === ref && value.revision === revision && value.channel === releaseChannel && oid(value.tree),
  `${id} does not match the pinned source identity`);
  descriptor(value.payload, id);
}

function validateInputs(inputs, requiredProjects) {
  fields(inputs, 'schema image sources harness archiveResolutionSha256 archives', 'input lock');
  check(inputs.schema === 'dispat-kde-input-lock/v1' && sha(inputs.archiveResolutionSha256), 'invalid input lock version or archive resolution digest');
  const {image, harness, sources, archives} = inputs;
  fields(image, 'reference platform manifest config layers packageInventorySha256', 'image');
  check(image.reference === 'invent-registry.kde.org/sysadmin/ci-images/suse-qt612' && image.platform === 'linux/amd64' &&
    sha(image.packageInventorySha256), 'image identity or platform does not match');
  descriptor(image.manifest, 'image manifest');
  check(image.manifest.sha256 === imageDigest && image.manifest.bytes === 1163, 'image manifest does not match the pinned descriptor');
  descriptor(image.config, 'image config');
  check(Array.isArray(image.layers) && image.layers.length === 4, 'wrong image layer inventory');
  check(image.config.sha256 === '4185d24a9626aea2144642b42a0d3282adb649bfe3895012d2f440772ccc870e' &&
    image.config.bytes === 4102, 'image configuration does not match the pinned descriptor');
  const layers = [
    ['1a4811a8e7b8e252fcb7342777c15847cd172d593d731d090227e93b339705cc', 44166285],
    ['a7f9fd057035d4301c434d987ad8fdeeb1c9220e3a7d21fc68c3f978fe264679', 1594],
    ['a0f0c210d642a77bdf0d402f410700c1da1047c65729a2c04d2041548a4406af', 6752],
    ['79ccf791551f08d5efe22398e5252b6e3ebc3c8bebfa016cec71d9d3303d7260', 4858240475],
  ];
  for (const [index, layer] of image.layers.entries()) {
    descriptor(layer, 'image layer');
    check(layer.sha256 === layers[index][0] && layer.bytes === layers[index][1], 'image layer does not match the pinned descriptor');
  }
  check(Array.isArray(sources) && sources.length === Object.keys(pins).length, 'wrong source inventory');
  for (const [id, pin] of Object.entries(pins)) validateSource(sources.find(source => source?.id === id), id, pin);
  fields(harness, 'commit dispat ciUtilities repoMetadata', 'harness');
  check(oid(harness.commit), 'invalid harness commit');
  fields(harness.dispat, 'version commit platform sha256', 'dispat binary');
  check(harness.dispat.version === '1.11.0-rc.22' && harness.dispat.commit === dispatCommit &&
    harness.dispat.platform === 'linux/amd64' && sha(harness.dispat.sha256), 'dispat binary does not match the pin');
  validateSource(harness.ciUtilities, 'ci-utilities', ['sysadmin/ci-utilities', utilities, utilities, '-']);
  validateSource(harness.repoMetadata, 'repo-metadata', ['sysadmin/repo-metadata', metadata, metadata, '-']);
  check(Array.isArray(archives) && archives.length > 0, 'archive closure is empty');
  const seen = new Set();
  const covered = new Set();
  const masterProjects = new Set();
  for (const entry of archives) {
    fields(entry, 'identifier channel version revision projects metadata archive', 'archive');
    check(token(entry.identifier) && channel(entry.channel) && token(entry.version) && oid(entry.revision) &&
      Array.isArray(entry.projects) && entry.projects.length > 0 && new Set(entry.projects).size === entry.projects.length,
    'invalid archive identity or project membership');
    const key = [entry.identifier, entry.channel, entry.version].join(':');
    check(!seen.has(key), 'duplicate archive identity');
    seen.add(key);
    for (const project of entry.projects) {
      check(typeof project === 'string' && Object.hasOwn(pins, project), 'archive names an unknown project');
      covered.add(project);
      if (entry.channel === 'master') masterProjects.add(project);
    }
    descriptor(entry.metadata, 'archive metadata');
    descriptor(entry.archive, 'archive payload');
  }
  check(requiredProjects.every(project => covered.has(project)), 'archive closure omits a project');
  check(rows.small.some(project => masterProjects.has(project)), 'small dependency closure has no frozen master archive');
}

function validateJob(job, project, index, sample) {
  const context = `${sample.id} job ${project}`;
  fields(job, 'project role nodeRole cores buildJobs memoryLimitBytes startedMs endedMs buildStartedMs buildEndedMs compileStartedMs compileEndedMs cpuMs peakRssBytes peakCgroupMemoryBytes testCounts testStatus cacheHits', context);
  const role = index === 0 ? 'provider' : 'dependant';
  const coreIndex = sample.arm === 'dispat-fleet' ? fleetRoles.indexOf(job.nodeRole) : index;
  const hasCorrectRole = sample.arm !== 'dispat-fleet' ? job.nodeRole === 'local' :
    index === 0 ? coreIndex === 0 : coreIndex > 0;
  check(job.project === project && job.role === role && hasCorrectRole &&
    Array.isArray(job.cores) && job.cores.length === 8 && job.cores.every(count) && new Set(job.cores).size === 8 &&
    job.buildJobs === 8 && job.memoryLimitBytes === memoryLimit, `${context} has the wrong allocation`);
  check([job.startedMs, job.endedMs, job.buildStartedMs, job.buildEndedMs, job.compileStartedMs, job.compileEndedMs, job.cpuMs, job.peakRssBytes, job.peakCgroupMemoryBytes, job.cacheHits].every(count) &&
    job.peakRssBytes > 0 && job.peakCgroupMemoryBytes > 0 && job.peakCgroupMemoryBytes <= memoryLimit &&
    job.startedMs <= job.buildStartedMs && job.buildStartedMs <= job.compileStartedMs && job.compileStartedMs < job.compileEndedMs &&
    job.compileEndedMs <= job.buildEndedMs &&
    job.buildEndedMs <= job.endedMs && job.endedMs <= sample.envelopeMs, `${context} has invalid timings or resources`);
  fields(job.testCounts, 'passed failed skipped', `${context} tests`);
  check(Object.values(job.testCounts).every(count) &&
    (job.testStatus === 'passed' && job.testCounts.failed === 0 ||
     project === 'kdevelop' && job.testStatus === 'allowed-failure' && job.testCounts.failed > 0),
  `${context} has an unexpected test failure`);
  check(sample.cache === 'warm' ? job.cacheHits > 0 : job.cacheHits === 0, `${context} has inconsistent cache evidence`);
}

function validateWitness(witness, consumer, sample) {
  const context = `${sample.id} witness ${consumer}`;
  fields(witness, 'consumer providerManifestSha256 servedArchiveSha256 installedManifestSha256 configure compileHeader linkLibrary runtimeLibrary runtimeMethod', context);
  check(witness.consumer === consumer && witness.providerManifestSha256 === sample.providerManifestSha256 &&
    witness.installedManifestSha256 === sample.providerManifestSha256 && sha(witness.servedArchiveSha256) &&
    ['configure', 'compileHeader', 'linkLibrary', 'runtimeLibrary'].every(key => witness[key] === 'passed') &&
    ['test', 'post-test-probe'].includes(witness.runtimeMethod), `${context} failed or identifies a different provider`);
}

function validateSample(sample, projects, campaignCPU) {
  const isSerial = sample?.arm === 'kde-serial';
  const sampleFields = 'id arm cache repetition wallMs envelopeMs planningAndCoordinationMs transferAndVerificationMs logicalArtifactBytes consumerTransferBytes peakDiskBytes egressDenied privateInputCopies jobs providerManifestSha256 witnesses';
  fields(sample, isSerial ? sampleFields + ' adjustedSerialWallMs' : sampleFields, 'sample');
  check(token(sample.id) && arms.includes(sample.arm) &&
    (sample.cache === 'clean' && [1, 2, 3, 4, 5].includes(sample.repetition) || sample.cache === 'warm' && sample.repetition === 1),
  'invalid sample identity or repetition');
  const [provider, ...dependants] = projects;
  fields(sample.consumerTransferBytes, dependants.join(' '), `${sample.id} transfer`);
  check([sample.wallMs, sample.envelopeMs, sample.planningAndCoordinationMs, sample.transferAndVerificationMs, sample.logicalArtifactBytes,
    sample.peakDiskBytes, ...Object.values(sample.consumerTransferBytes)].every(count) && sample.wallMs > 0 && sample.wallMs <= sample.envelopeMs &&
    sample.logicalArtifactBytes > 0 && sample.planningAndCoordinationMs <= sample.envelopeMs &&
    sample.transferAndVerificationMs <= sample.envelopeMs && sample.egressDenied === true && sample.privateInputCopies === true &&
    sha(sample.providerManifestSha256), `${sample.id} has invalid resource data or isolation evidence`);
  check(Object.values(sample.consumerTransferBytes).every(bytes => sample.arm === 'kde-serial' ? bytes === 0 : bytes > 0),
    `${sample.id} has invalid per-consumer transfer bytes`);
  check(Array.isArray(sample.jobs) && sample.jobs.length === 3, `${sample.id} is missing jobs`);
  for (const [index, project] of projects.entries()) validateJob(sample.jobs.find(job => job?.project === project), project, index, sample);
  const producer = sample.jobs.find(job => job.project === provider);
  const [first, second] = dependants.map(project => sample.jobs.find(job => job.project === project));
  check(sample.wallMs === Math.max(first.buildEndedMs, second.buildEndedMs),
    `${sample.id} wall time does not end with the measured dependant jobs`);
  if (isSerial) {
    const expected = sample.wallMs - (second.buildStartedMs - first.buildEndedMs);
    check(count(sample.adjustedSerialWallMs) && sample.adjustedSerialWallMs > 0 &&
      sample.adjustedSerialWallMs <= sample.wallMs && sample.adjustedSerialWallMs === expected,
    `${sample.id} has inconsistent adjusted serial wall time`);
  }
  check(sample.arm !== 'dispat-fleet' || first.nodeRole !== second.nodeRole,
    `${sample.id} does not use two distinct fleet workers`);
  const jobCPUs = [producer, first, second].map((job, index) => ({
    slot: sample.arm === 'dispat-fleet' ? fleetRoles.indexOf(job.nodeRole) : index,
    sorted: [...job.cores].sort((a, b) => a - b),
  }));
  check(new Set(jobCPUs.flatMap(job => job.sorted)).size === 24, `${sample.id} shares effective CPU IDs across jobs`);
  for (const {slot, sorted} of jobCPUs) {
    if (!campaignCPU.has(slot)) campaignCPU.set(slot, sorted);
    check(match(sorted, campaignCPU.get(slot)), `${sample.id} changed the campaign CPU allocation`);
  }
  const overlap = Math.min(first.compileEndedMs, second.compileEndedMs) > Math.max(first.compileStartedMs, second.compileStartedMs);
  check(producer.endedMs <= Math.min(first.startedMs, second.startedMs) &&
    (sample.arm === 'kde-serial' ? !overlap && first.endedMs <= second.startedMs : overlap),
  `${sample.id} does not prove its configured build schedule`);
  check(Array.isArray(sample.witnesses) && sample.witnesses.length === 2, `${sample.id} is missing consumer witnesses`);
  for (const consumer of dependants) validateWitness(sample.witnesses.find(witness => witness?.consumer === consumer), consumer, sample);
}

function validateRow(row, context) {
  const {id, inputs, sampleIds, campaignCPU} = context;
  fields(row, 'id provider dependants inputsSha256 archiveResolutionSha256 qualification samples', id);
  const projects = rows[id];
  check(row.id === id && row.provider === projects[0] && match(row.dependants, projects.slice(1)), `${id} has wrong projects`);
  check(sha(row.archiveResolutionSha256), `${id} has an invalid archive resolution digest`);
  const rowInputs = id === 'large' ? inputs : {
    ...inputs,
    archiveResolutionSha256: row.archiveResolutionSha256,
    archives: inputs.archives.map(archive => ({
      ...archive,
      projects: archive.projects.filter(project => projects.includes(project)),
    })).filter(archive => archive.projects.length > 0),
  };
  check(row.inputsSha256 === hash(canonicalKdeJSON(rowInputs)) &&
    row.archiveResolutionSha256 === rowInputs.archiveResolutionSha256,
  `${id} does not match its original input lock`);
  fields(row.qualification, 'archiveIntegrity cacheIsolation consumerWitnessControls elapsedMs', `${id} qualification`);
  const {archiveIntegrity, cacheIsolation, consumerWitnessControls, elapsedMs} = row.qualification;
  fields(consumerWitnessControls, 'missing tampered shadowed', `${id} witness controls`);
  check(archiveIntegrity === 'passed' && cacheIsolation === 'passed' && count(elapsedMs) && elapsedMs > 0 &&
    Object.values(consumerWitnessControls).every(result => result === 'rejected'), `${id} qualification failed`);
  check(Array.isArray(row.samples) && row.samples.length === 18, `${id} requires 18 accepted samples`);
  const cells = new Set();
  for (const sample of row.samples) {
    validateSample(sample, projects, campaignCPU);
    const cell = [sample.arm, sample.cache, sample.repetition].join(':');
    check(!cells.has(cell) && !sampleIds.has(sample.id), `${id} has a duplicate sample`);
    cells.add(cell);
    sampleIds.add(sample.id);
  }
}

function utc(value) {
  return typeof value === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{3})?Z$/.test(value) &&
    Number.isFinite(Date.parse(value)) && new Date(value).toISOString() === (value.includes('.') ? value : value.replace(/Z$/, '.000Z'));
}

function validateCampaign(record, inputs, rowIDs) {
  fields(record, 'schema campaign placement startedAt endedAt harnessCommit dispatCommit inputsSha256 rows', 'campaign');
  check(record.schema === 'dispat-kde-experiment/v1' && record.campaign === 'kde-stable-linux' &&
    record.placement === 'one host, separate pinned cores per worker' && utc(record.startedAt) && utc(record.endedAt) &&
    Date.parse(record.startedAt) < Date.parse(record.endedAt) && record.dispatCommit === dispatCommit, 'invalid campaign metadata');
  validateInputs(inputs, rowIDs.flatMap(id => rows[id]));
  check(record.harnessCommit === inputs.harness.commit && record.inputsSha256 === hash(canonicalKdeJSON(inputs)),
    'campaign does not match the verified input lock');
  check(Array.isArray(record.rows) && record.rows.length === rowIDs.length, 'campaign has the wrong row count');
  const sampleIds = new Set();
  const campaignCPU = new Map();
  for (const [index, id] of rowIDs.entries()) {
    validateRow(record.rows[index], {id, inputs, sampleIds, campaignCPU});
  }
}

export function validateKdeRecord(record, inputs) {
  validateCampaign(record, inputs, ['small', 'large']);
}

export function validateKdeSmallRecord(record, inputs) {
  validateCampaign(record, inputs, ['small']);
}

async function boundedRead(directory, name, limit = maximumFileBytes) {
  const file = path.join(directory, name);
  const stat = await fs.lstat(file);
  check(stat.isFile() && stat.size > 0 && stat.size <= limit, `${name} is not a bounded regular file`);
  const bytes = await fs.readFile(file);
  check(bytes.length === stat.size, `${name} changed while reading`);
  return bytes;
}

export async function readKdeRecord(directory) {
  const [recordBytes, inputsBytes, sums] = await Promise.all([
    boundedRead(directory, 'record.json'),
    boundedRead(directory, 'inputs.json'),
    boundedRead(directory, 'SHA256SUMS', 256),
  ]);
  const sha256 = hash(recordBytes);
  check(sums.equals(Buffer.from(`${sha256}  record.json\n${hash(inputsBytes)}  inputs.json\n`)), 'SHA256SUMS does not match the files in canonical order');
  const record = JSON.parse(recordBytes);
  const inputs = JSON.parse(inputsBytes);
  check(recordBytes.equals(canonicalKdeJSON(record)) && inputsBytes.equals(canonicalKdeJSON(inputs)), 'JSON bytes are not canonical');
  validateKdeRecord(record, inputs);
  return {sha256, record, inputs};
}
