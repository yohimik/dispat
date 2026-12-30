import fs from 'node:fs/promises';
import path from 'node:path';
import {archiveName, campaigns, digest, manifestName, newManifest, packArchive,
  releaseTag, unpackArchive, validateManifest} from './records.mjs';
import {fetchRelease, MissingRelease} from './download.mjs';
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
  builds: {files: ['Dockerfile.llvm', 'Dockerfile.llvm.dockerignore'],
    additional: ['tools/llvmexperiment'], scripts: ['build-image', 'build-cells', 'build-cell', 'build-experiments'],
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
const inputSchema = 'dispat-experiment-campaign/2';
const zeroVersion = '0.0.0';
const planName = 'plan.json';
const measuredDirectory = 'measurements';
const assetsDirectory = 'assets';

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
  const projection = await projectionDigests();
  return Object.fromEntries(await Promise.all(campaigns.map(async (campaign) => {
    const {files, additional = [], scripts, settings} = campaignInputs[campaign];
    const sources = [...files.map((name) => path.join(harnessPath, name)), ...additional];
    const parts = await Promise.all(sources.map((name) => entries(root, name)));
    const settingsUsed = settings.map((name) => [name, environment[name] ?? '']);
    const input = JSON.stringify([inputSchema, facts, shared, projection, commonScript, parts,
      scripts.map((name) => script(config, name)), settingsUsed]);
    return [campaign, digest(input)];
  })));
}

const readJSON = async (file) => JSON.parse(await fs.readFile(file, 'utf8'));
const writeJSON = (file, value) => fs.writeFile(file, JSON.stringify(value, null, 2) + '\n');

async function loadPlan(directory, version) {
  const plan = await readJSON(path.join(directory, planName));
  if (plan.version !== version) throw new Error('local campaign plan belongs to a different experiment release');
  return plan;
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

function sameInputs(manifest, hashes) {
  for (const campaign of campaigns) {
    if (manifest.campaigns[campaign].inputSha256 !== hashes[campaign]) {
      throw new Error(`${campaign}: sealed campaign input differs`);
    }
  }
}

export async function prepare(client, {root, directory, version, previous, alpineVersion, imageId, platform, runner, harnessCommit}) {
  releaseTag(version);
  const facts = {alpineVersion, imageId, platform, runner};
  const hashes = await planInputs(root, facts);
  const assets = path.join(directory, assetsDirectory);
  await fs.mkdir(directory, {recursive: true});
  let priorPlan;
  try {
    priorPlan = await loadPlan(directory, version);
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }
  if (priorPlan && JSON.stringify(priorPlan.hashes) !== JSON.stringify(hashes)) {
    throw new Error(`experiment release ${version} already has local records for different inputs`);
  }
  const sealed = await readSealed(directory, version);
  if (sealed) {
    sameInputs(sealed, hashes);
    for (const campaign of campaigns) {
      const record = sealed.campaigns[campaign];
      unpackArchive(campaign, record, await fs.readFile(path.join(assets, record.archive)));
    }
    return Object.fromEntries(campaigns.map((campaign) => [campaign, 'sealed']));
  }

  try {
    const current = await fetchRelease(client, version, alpineVersion);
    sameInputs(current.manifest, hashes);
    await fs.mkdir(assets, {recursive: true});
    for (const campaign of campaigns) {
      await fs.writeFile(path.join(assets, archiveName(campaign)), current.archives.get(campaign).data);
    }
    await writeJSON(path.join(directory, planName), {version, facts, hashes, retained: current.manifest.campaigns});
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
    await fs.writeFile(path.join(assets, prior.archive), previousRelease.archives.get(campaign).data);
    retained[campaign] = prior;
  }
  const tools = (await readJSON(path.join(root, harnessPath, 'tools/package.json'))).dependencies;
  await writeJSON(path.join(directory, planName), {version, facts, hashes, retained, harnessCommit, tools});
  return Object.fromEntries(campaigns.map((campaign) => [campaign, retained[campaign] ? 'reuse' : 'measure']));
}

export async function ready(directory, version, campaign) {
  const plan = await loadPlan(directory, version);
  return Boolean(plan.retained[campaign] || await readSealed(directory, version));
}

export async function stageCampaign({directory, version, campaign, source, image, startedAt, endedAt, expectedCells}) {
  const plan = await loadPlan(directory, version);
  const cells = (await fs.readdir(source, {withFileTypes: true})).filter((entry) => entry.isDirectory() &&
    entry.name !== 'execution-measurements').map((entry) => entry.name).sort();
  const expected = [...expectedCells].sort();
  const measured = [];
  const records = [];
  for (const name of cells) {
    const original = await readJSON(path.join(source, name, 'verdict.json'));
    const verdict = publicVerdict(original);
    if (campaign === 'release') measured.push(name);
    if (campaign === 'modes') measured.push(`${original.modes?.cell?.name}:${original.tool}`);
    if (campaign === 'builds') {
      const build = original.llvm ?? original.linuxKernel;
      measured.push(`${original.tool}:${build?.mode}:${build?.repetition ?? 1}`);
    }
    if (verdict.tool === 'dispat' && verdict.passed !== true) throw new Error(`failed dispat cell ${name}`);
    let observation = null;
    try {
      observation = publicLastObservation(await fs.readFile(path.join(source, name, 'observations.jsonl'), 'utf8'));
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
    records.push({name, verdict, observation});
  }
  if (!expected.length || JSON.stringify(measured.sort()) !== JSON.stringify(expected)) {
    throw new Error(`${campaign}: measured cells differ from the campaign's cell list`);
  }
  const data = packArchive(campaign, records);
  const archive = archiveName(campaign);
  const record = {...plan.facts, archive, bytes: data.length, sha256: digest(data),
    inputSha256: plan.hashes[campaign], experimentsImageId: image, harnessCommit: plan.harnessCommit,
    tools: plan.tools, cells, startedAt, endedAt, measuredIn: version};
  unpackArchive(campaign, record, data);
  await fs.writeFile(path.join(directory, assetsDirectory, archive), data);
  await fs.mkdir(path.join(directory, measuredDirectory), {recursive: true});
  await writeJSON(path.join(directory, measuredDirectory, `${campaign}.json`), record);
}

export async function seal(directory, version) {
  const plan = await loadPlan(directory, version);
  const assets = path.join(directory, assetsDirectory);
  const sealed = await readSealed(directory, version);
  let manifest = sealed;
  if (!manifest) {
    const records = {};
    for (const campaign of campaigns) {
      records[campaign] = plan.retained[campaign] ??
        await readJSON(path.join(directory, measuredDirectory, `${campaign}.json`));
    }
    manifest = newManifest(version, records);
  }
  sameInputs(manifest, plan.hashes);
  for (const campaign of campaigns) {
    const record = manifest.campaigns[campaign];
    unpackArchive(campaign, record, await fs.readFile(path.join(assets, record.archive)));
  }
  if (!sealed) {
    const temporary = path.join(assets, `.${manifestName}.${process.pid}`);
    await writeJSON(temporary, manifest);
    await fs.rename(temporary, path.join(assets, manifestName));
  }
  return [manifestName, ...campaigns.map(archiveName)].map((name) => path.resolve(assets, name));
}
