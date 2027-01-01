import fs from 'node:fs/promises';
import path from 'node:path';
import {archiveName, campaigns, digest, manifestName, newManifest, packArchive,
  releaseTag, serviceIdentity, unpackArchive, validateKdeAttachment, validateManifest} from './records.mjs';
import {fetchRelease, MissingRelease} from './download.mjs';
import {readKdeCheckout, readKdeRecord} from './kde.mjs';
import {publicLastObservation, publicVerdict} from './public-record.mjs';

const harnessPath = 'tests/experiments';
const commonFiles = [
  'Dockerfile', 'tools/package.json', 'tools/package-lock.json', 'lib', 'run.sh',
].map((name) => path.join(harnessPath, name)).concat([
  'scripts/buildx-cache.sh', 'tools/go.mod', 'tools/go.sum',
  'tools/internal/executionmeasurement', 'tools/measurement',
]);
const campaignInputs = {
  release: {files: ['orphan', 'midrelease', 'propagation', 'timing'], scripts: ['cells', 'cell', 'experiments'],
    settings: ['EXPERIMENTS_JOBS']},
  modes: {files: ['Dockerfile.modes', 'Dockerfile.modes.dockerignore'],
    additional: ['tools/llvmexperiment', 'tools/testreport'], scripts: ['mode-image', 'mode-cells', 'mode-cell', 'mode-experiments'],
    settings: ['EXPERIMENTS_MODES_SCOPE', 'EXPERIMENTS_MODES_CPUS', 'EXPERIMENTS_MODES_REPETITIONS']},
  builds: {additional: ['tools/llvmexperiment'], scripts: ['build-image', 'build-cells', 'build-cell', 'build-experiments'],
    settings: ['EXPERIMENTS_BUILD_WORKLOAD', 'EXPERIMENTS_BUILD_PROFILE', 'EXPERIMENTS_BUILD_TIMEOUT',
      'EXPERIMENTS_BUILD_CPUS', 'EXPERIMENTS_BUILD_JOBS', 'EXPERIMENTS_BUILD_REPETITIONS']},
};
// The modules that turn a campaign's raw records into its archive's bytes:
// the public projection, the record assembly in stageCampaign and the
// archive packing. An archive is carried forward only to a release whose
// modules would write the same bytes, so each campaign's input names the
// modules this process runs, read beside this file rather than under the
// measured root. download.mjs and cli.mjs only fetch, verify, install and
// dispatch, and never shape an archive.
const projectionModules = ['public-record.mjs', 'producer.mjs', 'records.mjs'];
const inputSchema = 'dispat-experiment-campaign/3';
const buildImages = new Map([['llvm', 'Dockerfile.llvm'], ['linux-kernel', 'Dockerfile.kernel']]);
const zeroVersion = '0.0.0';
const planName = 'plan.json';
const measuredDirectory = 'measurements';
const assetsDirectory = 'assets';
const candidateModeCell = /^modes-(wide|chain|release|skew|long|ladder|chains)-(nx|lerna|turbo)-[a-f0-9]{32}$/;
const candidateBuildCell = /^(llvm|linux-kernel)-(full|smoke)-(manual-split|distributed)-(nx|lerna|turbo)-[a-f0-9]{32}-r([1-9][0-9]*)$/;
const missingComparisonVerdictReason = 'comparison attempt produced no verdict.json';

function script(config, name) {
  const lines = config.split('\n');
  const start = lines.indexOf(`  ${name}: |`);
  if (start < 0) throw new Error(`expected literal experiment script ${name}`);
  let end = start + 1;
  while (end < lines.length && (lines[end] === '' || lines[end].startsWith('    '))) end += 1;
  return lines.slice(start + 1, end).join('\n').trimEnd();
}

async function projectionDigests() {
  return Promise.all(projectionModules.map(async (name) =>
    [name, digest(await fs.readFile(new URL(name, import.meta.url)))]));
}

async function entries(root, relative) {
  const location = path.join(root, relative);
  const info = await fs.lstat(location);
  if (info.isFile()) return [[relative, digest(await fs.readFile(location))]];
  if (!info.isDirectory()) throw new Error(`experiment input is not a regular file or directory: ${relative}`);
  const children = (await fs.readdir(location)).sort().filter(
    (name) => !/(?:_test\.go|-test\.[a-z]+|\.test\.[a-z]+)$/.test(name) && name !== 'testdata' && name !== '__pycache__',
  );
  return (await Promise.all(children.map((child) => entries(root, path.join(relative, child))))).flat();
}

export async function planInputs(root, facts, environment = process.env) {
  const config = await fs.readFile(path.join(root, harnessPath, 'dispat.yaml'), 'utf8');
  const shared = await Promise.all(commonFiles.map((name) => entries(root, name)));
  const commonScript = script(config, 'build');
  const workload = environment.EXPERIMENTS_BUILD_WORKLOAD ?? 'llvm';
  const image = buildImages.get(workload);
  if (!image) throw new Error('experiment build workload must be llvm or linux-kernel');
  const projection = await projectionDigests();
  return Object.fromEntries(await Promise.all(campaigns.map(async (campaign) => {
    const {files = [], additional = [], scripts, settings} = campaignInputs[campaign];
    const selectedFiles = campaign === 'builds' ? [image, image + '.dockerignore'] : files;
    const sources = [...selectedFiles.map((name) => path.join(harnessPath, name)), ...additional];
    const parts = await Promise.all(sources.map((name) => entries(root, name)));
    const settingsUsed = settings.map((name) => [name,
      name === 'EXPERIMENTS_BUILD_WORKLOAD' ? workload : environment[name] ?? '',
    ]);
    const input = JSON.stringify([inputSchema, facts, shared, projection, commonScript, parts,
      scripts.map((name) => script(config, name)), settingsUsed]);
    return [campaign, digest(input)];
  })));
}

const readJSON = async (file) => JSON.parse(await fs.readFile(file, 'utf8'));
const writeJSON = (file, value) => fs.writeFile(file, JSON.stringify(value, null, 2) + '\n');

function executableComparison(alpineVersion, actual, expected) {
  return `Alpine ${alpineVersion ?? '(missing)'} executable SHA-256 ${actual ?? '(missing)'}, ` +
    `planned service digest for dispat ${expected.serviceVersion} is ${expected.serviceSha256}`;
}

async function loadPlan(directory, version, expected) {
  const plan = await readJSON(path.join(directory, planName));
  if (plan.version !== version) throw new Error('local campaign plan belongs to a different experiment release');
  if (expected && (plan.service?.serviceVersion !== expected.serviceVersion ||
      plan.service?.serviceSha256 !== expected.serviceSha256)) {
    const alpine = plan.facts?.alpineVersion ?? plan.retained?.release?.alpineVersion;
    const observed = executableComparison(alpine, plan.service?.serviceSha256, expected);
    throw new Error(`local campaign plan belongs to a different service executable (dispat ${plan.service?.serviceVersion ?? '(missing)'}). ${observed}`);
  }
  return plan;
}

function checkService(campaign, records, service, alpineVersion) {
  if (!service) return;
  const reported = `dispat ${service.serviceVersion} (linux_amd64)`;
  for (const {name, verdict} of records) {
    let details = verdict;
    if (campaign === 'modes') details = verdict.modes;
    if (campaign === 'builds') {
      if (verdict.llvm != null && verdict.linuxKernel != null) {
        throw new Error(`${campaign}/${name}: ambiguous build executable identity`);
      }
      details = name.startsWith('linux-kernel-') ? verdict.linuxKernel : verdict.llvm;
    }
    const nested = details?.toolVersions?.dispat;
    if (verdict.dispat !== reported || nested !== undefined && nested !== reported) {
      const observed = executableComparison(alpineVersion, details?.binarySha256, service);
      throw new Error(`${campaign}/${name}: expected service version ${reported}. ${observed}`);
    }
    if (details?.binarySha256 !== service.serviceSha256) {
      throw new Error(`${campaign}/${name}: ${executableComparison(alpineVersion, details?.binarySha256, service)}`);
    }
  }
}

async function checkLocalArchive(assets, campaign, record, service) {
  const data = await fs.readFile(path.join(assets, archiveName(campaign)));
  checkService(campaign, unpackArchive(campaign, record, data), service, record.alpineVersion);
}

async function readSealed(directory, version) {
  try {
    const manifest = await readJSON(path.join(directory, assetsDirectory, manifestName));
    return validateManifest(manifest, version);
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
    return null;
  }
}

export async function readKde(root, required, reviewed = false) {
  const directory = path.join(root, harnessPath, 'records', 'kde');
  try {
    await fs.stat(directory);
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
    if (required) throw new Error('the checked-in KDE experiment record is required');
    return undefined;
  }
  const kde = await (reviewed ? readKdeCheckout : readKdeRecord)(directory);
  validateKdeAttachment(kde);
  return kde;
}

function sameKde(actual, expected) {
  if (actual?.sha256 !== expected?.sha256) throw new Error('sealed KDE experiment record differs from the checked-in record');
}

function sameInputs(manifest, hashes) {
  for (const campaign of campaigns) {
    if (manifest.campaigns[campaign].inputSha256 !== hashes[campaign]) {
      throw new Error(`${campaign}: sealed campaign input differs`);
    }
  }
}

export async function prepare(client, {root, directory, version, previous, alpineVersion, imageId, platform, runner,
  harnessCommit, serviceVersion, serviceSha256, requireKde = false, requireReviewedKde = false}) {
  releaseTag(version);
  const facts = {alpineVersion, imageId, platform, runner};
  const kde = await readKde(root, requireKde || requireReviewedKde, requireReviewedKde);
  const service = requireReviewedKde || serviceVersion !== undefined || serviceSha256 !== undefined
    ? serviceIdentity(serviceVersion, serviceSha256) : undefined;
  const hashes = await planInputs(root, {...facts, ...service});
  const assets = path.join(directory, assetsDirectory);
  await fs.mkdir(directory, {recursive: true});
  let priorPlan;
  try {
    priorPlan = await loadPlan(directory, version, service);
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }
  if (priorPlan && JSON.stringify(priorPlan.hashes) !== JSON.stringify(hashes)) {
    throw new Error(`experiment release ${version} already has local records for different inputs`);
  }
  if (priorPlan?.kde !== undefined) validateKdeAttachment(priorPlan.kde);
  if (priorPlan) sameKde(priorPlan.kde, kde);
  const sealed = await readSealed(directory, version);
  if (sealed) {
    sameInputs(sealed, hashes);
    sameKde(sealed.kde, kde);
    for (const campaign of campaigns) {
      await checkLocalArchive(assets, campaign, sealed.campaigns[campaign], service);
    }
    return Object.fromEntries(campaigns.map((campaign) => [campaign, 'sealed']));
  }

  try {
    const current = await fetchRelease(client, version, alpineVersion);
    sameInputs(current.manifest, hashes);
    sameKde(current.manifest.kde, kde);
    await fs.mkdir(assets, {recursive: true});
    for (const campaign of campaigns) {
      const {data, records} = current.archives.get(campaign);
      checkService(campaign, records, service, current.manifest.campaigns[campaign].alpineVersion);
      await fs.writeFile(path.join(assets, archiveName(campaign)), data);
    }
    await writeJSON(path.join(directory, planName), {version, facts, service, hashes, kde, retained: current.manifest.campaigns});
    await fs.writeFile(path.join(assets, manifestName), current.manifestBytes);
    return Object.fromEntries(campaigns.map((campaign) => [campaign, 'sealed']));
  } catch (error) {
    if (!(error instanceof MissingRelease)) throw error;
  }

  const previousRelease = previous !== zeroVersion ? await fetchRelease(client, previous) : null;
  const retained = {};
  await fs.mkdir(assets, {recursive: true});
  for (const campaign of campaigns) {
    const prior = previousRelease?.manifest.campaigns[campaign];
    if (prior?.inputSha256 !== hashes[campaign]) continue;
    const {data, records} = previousRelease.archives.get(campaign);
    checkService(campaign, records, service, prior.alpineVersion);
    await fs.writeFile(path.join(assets, prior.archive), data);
    retained[campaign] = prior;
  }
  const tools = (await readJSON(path.join(root, harnessPath, 'tools/package.json'))).dependencies;
  await writeJSON(path.join(directory, planName), {version, facts, service, hashes, kde, retained, harnessCommit, tools});
  return Object.fromEntries(campaigns.map((campaign) => [campaign, retained[campaign] ? 'reuse' : 'measure']));
}

export async function ready(directory, version, campaign, service) {
  if (!campaigns.includes(campaign)) throw new Error('unknown experiment campaign');
  const plan = await loadPlan(directory, version, service);
  const sealed = await readSealed(directory, version);
  const record = sealed?.campaigns[campaign] ?? plan.retained[campaign];
  if (!record) return false;
  if (record.inputSha256 !== plan.hashes[campaign]) throw new Error(`${campaign}: retained campaign input differs`);
  await checkLocalArchive(path.join(directory, assetsDirectory), campaign, record, plan.service);
  return true;
}

function candidateCellIdentities(campaign, cellList, repetitions) {
  if (!campaigns.includes(campaign)) throw new Error('unknown experiment campaign');
  if (campaign === 'builds' && (!Number.isSafeInteger(repetitions) || repetitions < 1)) {
    throw new Error('invalid build campaign repetition count');
  }
  return cellList.split(/\r?\n/).flatMap((line, index) => {
    if (!line.trim()) return [];
    const parts = line.trim().split(/\s+/);
    if (parts.length !== 2 && !(campaign === 'release' && parts.length === 3)) {
      throw new Error(`${campaign}: invalid cell list line ${index + 1}`);
    }
    const [first, second, scenario] = parts;
    if (campaign === 'release') return [(scenario ? [first, scenario, second] : [first, second]).join('-')];
    const identity = `${first}:${second}`;
    if (campaign === 'modes') return [identity];
    return Array.from({length: repetitions}, (_, index) => `${identity}:${index + 1}`);
  });
}

function campaignRecordError(error, campaign, cell, field) {
  let detail = error.message;
  if (error instanceof SyntaxError) detail = 'invalid JSON';
  else if (error.code) detail = 'could not read the record';
  return new Error(`${campaign}/${cell} ${field}: ${detail}`);
}

function missingComparisonIdentity(campaign, name) {
  if (campaign === 'modes') {
    const match = candidateModeCell.exec(name);
    if (!match) return null;
    const [, scenario, tool] = match;
    return {identity: `${scenario}:${tool}`, experiment: 'modes', scenario, tool};
  }
  if (campaign !== 'builds') return null;
  const match = candidateBuildCell.exec(name);
  if (!match) return null;
  const [, experiment, profile, mode, tool, repetition] = match;
  if (tool === 'turbo' && mode !== 'manual-split') return null;
  return {identity: `${tool}:${mode}:${repetition}`, experiment, scenario: `${profile}-${mode}`, tool};
}

async function statIfPresent(file) {
  try {
    return await fs.lstat(file);
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
    return null;
  }
}

async function missingCandidateVerdict({campaign, directory, name, expected}) {
  const attempt = missingComparisonIdentity(campaign, name);
  if (!attempt || !expected.has(attempt.identity)) return null;
  // An ENOENT from readFile can also mean the target of an existing symlink is absent.
  if (await statIfPresent(path.join(directory, 'verdict.json'))) return null;
  if (!(await statIfPresent(path.join(directory, 'transcript.txt')))?.isFile()) return null;
  const {identity, ...description} = attempt;
  return {
    identity,
    verdict: {...description, passed: false, checks: [{check: missingComparisonVerdictReason, ok: false}]},
  };
}

async function projectCampaign({campaign, source, expectedCells, service, alpineVersion, isCandidate = false}) {
  const cells = (await fs.readdir(source, {withFileTypes: true})).filter((entry) => entry.isDirectory() &&
    entry.name !== 'execution-measurements').map((entry) => entry.name).sort();
  const expected = [...expectedCells].sort();
  const expectedIdentities = new Set(expected);
  if (!expected.length) throw new Error(`${campaign}: campaign cell list is empty`);
  if (expectedIdentities.size !== expected.length) throw new Error(`${campaign}: duplicate expected cell identity`);
  const measured = [];
  const records = [];
  const failures = [];
  for (const name of cells) {
    const directory = path.join(source, name);
    let original;
    let verdict;
    let failedAttempt;
    try {
      original = await readJSON(path.join(directory, 'verdict.json'));
    } catch (error) {
      if (isCandidate && error.code === 'ENOENT') {
        try {
          failedAttempt = await missingCandidateVerdict({campaign, directory, name, expected: expectedIdentities});
        } catch (evidenceError) {
          throw campaignRecordError(evidenceError, campaign, name, 'failure evidence');
        }
      }
      if (!failedAttempt) throw campaignRecordError(error, campaign, name, 'verdict');
    }
    try {
      verdict = failedAttempt?.verdict ?? publicVerdict(original);
    } catch (error) {
      throw campaignRecordError(error, campaign, name, 'verdict');
    }
    if (failedAttempt) {
      measured.push(failedAttempt.identity);
      failures.push({name, passed: false, reason: missingComparisonVerdictReason});
    } else if (campaign === 'release') {
      measured.push(name);
    } else if (campaign === 'modes') {
      measured.push(`${original.modes?.cell?.name}:${original.tool}`);
    } else if (campaign === 'builds') {
      const build = original.llvm ?? original.linuxKernel;
      measured.push(`${original.tool}:${build?.mode}:${build?.repetition ?? 1}`);
    }
    if (verdict?.tool === 'dispat' && verdict.passed !== true) throw new Error(`failed dispat cell ${name}`);
    let observation = null;
    try {
      observation = publicLastObservation(await fs.readFile(path.join(directory, 'observations.jsonl'), 'utf8'));
    } catch (error) {
      if (error.code !== 'ENOENT') throw campaignRecordError(error, campaign, name, 'observation');
    }
    if (failedAttempt && observation !== null) {
      // The harness writes observations only after it has written a verdict.
      throw new Error(`${campaign}/${name} verdict: observation exists without its verdict`);
    }
    records.push({name, verdict, observation});
  }
  if (new Set(measured).size !== measured.length) throw new Error(`${campaign}: duplicate measured cell identity`);
  if (JSON.stringify(measured.sort()) !== JSON.stringify(expected)) {
    throw new Error(`${campaign}: measured cells differ from the campaign's cell list`);
  }
  const data = packArchive(campaign, records);
  const record = {archive: archiveName(campaign), bytes: data.length, sha256: digest(data), cells};
  checkService(campaign, unpackArchive(campaign, record, data), service, alpineVersion);
  return {data, record, failures};
}

export async function checkCandidateCampaign({campaign, source, cellList, repetitions = 1}) {
  const expectedCells = candidateCellIdentities(campaign, cellList, repetitions);
  const {record, failures} = await projectCampaign({campaign, source, expectedCells, isCandidate: true});
  return failures.length ? {...record, failures} : record;
}

export async function stageCampaign({directory, version, campaign, source, image, startedAt, endedAt, expectedCells, service}) {
  const plan = await loadPlan(directory, version, service);
  const {data, record: {archive, bytes, sha256, cells}} = await projectCampaign({
    campaign, source, expectedCells, service: plan.service, alpineVersion: plan.facts.alpineVersion,
  });
  const record = {...plan.facts, archive, bytes, sha256,
    inputSha256: plan.hashes[campaign], experimentsImageId: image, harnessCommit: plan.harnessCommit,
    tools: plan.tools, cells, startedAt, endedAt, measuredIn: version};
  await fs.writeFile(path.join(directory, assetsDirectory, archive), data);
  await fs.mkdir(path.join(directory, measuredDirectory), {recursive: true});
  await writeJSON(path.join(directory, measuredDirectory, `${campaign}.json`), record);
}

export async function seal(directory, version, requiredKde, service) {
  const plan = await loadPlan(directory, version, service);
  const assets = path.join(directory, assetsDirectory);
  const sealed = await readSealed(directory, version);
  let manifest = sealed;
  if (!manifest) {
    const records = {};
    for (const campaign of campaigns) {
      records[campaign] = plan.retained[campaign] ??
        await readJSON(path.join(directory, measuredDirectory, `${campaign}.json`));
    }
    manifest = newManifest(version, records, plan.kde);
  }
  if (plan.kde !== undefined) validateKdeAttachment(plan.kde);
  sameKde(manifest.kde, plan.kde);
  if (requiredKde !== undefined) sameKde(manifest.kde, requiredKde);
  sameInputs(manifest, plan.hashes);
  for (const campaign of campaigns) {
    await checkLocalArchive(assets, campaign, manifest.campaigns[campaign], plan.service);
  }
  if (!sealed) {
    const temporary = path.join(assets, `.${manifestName}.${process.pid}`);
    await writeJSON(temporary, manifest);
    await fs.rename(temporary, path.join(assets, manifestName));
  }
  return [manifestName, ...campaigns.map(archiveName)].map((name) => path.resolve(assets, name));
}
