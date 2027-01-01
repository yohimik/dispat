import fs from 'node:fs/promises';
import path from 'node:path';
import {fileURLToPath} from 'node:url';
import {compareRelease, fetchRelease, installRecords, MissingRelease, publishedServiceDigest, releaseClient} from './download.mjs';
import {checkCandidateCampaign, prepare, ready, seal, stageCampaign} from './producer.mjs';
import {readKdeCheckout} from './kde.mjs';
import {serviceIdentity} from './records.mjs';

async function readDocs(client, [version, documentedAlpineVersion, destination, manifest, output]) {
  const bundle = await fetchRelease(client, version);
  await installRecords(bundle, destination);
  await fs.mkdir(path.dirname(manifest), {recursive: true});
  await fs.writeFile(manifest, JSON.stringify({...bundle.manifest, documentedAlpineVersion}) + '\n');
  const records = bundle.manifest.campaigns;
  const alpineVersion = records.release.alpineVersion;
  await fs.appendFile(output, [
    `REPORT_EXPERIMENTS=${records.release.cells.join(' ')}`,
    `REPORT_MODE_EXPERIMENTS=${records.modes.cells.join(' ')}`,
    `REPORT_BUILD_EXPERIMENTS=${records.builds.cells.join(' ')}`,
    `REPORT_EXPERIMENTS_VERSION=${alpineVersion}`,
    '',
  ].join('\n'));
  console.log(`Read experiment release ${version} measured on Alpine ${alpineVersion}.`);
}

function requiredKde() {
  return readKdeCheckout(fileURLToPath(new URL('../../../../tests/experiments/records/kde/', import.meta.url)));
}

// A resumed stage may have the saved campaign but no output from prepare.
// Re-establish its expected digest independently of the local plan and archives.
async function campaignService(client, version, digest, option) {
  if (digest === '' && option === '--resolve-published') {
    digest = await publishedServiceDigest(client, version);
  }
  return serviceIdentity(version, digest);
}

async function main(mode, args) {
  if (mode === 'check-candidate') {
    const [campaign, source, cellListFile, repetitions] = args;
    if (args.length < 3 || args.length > 4 || (repetitions !== undefined && campaign !== 'builds')) {
      throw new Error('usage: check-candidate <campaign> <record-directory> <cell-list-file> [build-repetitions]');
    }
    const cellList = await fs.readFile(cellListFile, 'utf8');
    const record = await checkCandidateCampaign({campaign, source, cellList,
      repetitions: repetitions === undefined ? undefined : Number(repetitions)});
    for (const {name, reason} of record.failures ?? []) console.log(`Failed candidate ${campaign} cell ${name}: ${reason}.`);
    console.log(`Projected ${record.cells.length} candidate ${campaign} cells (SHA-256 ${record.sha256}).`);
    return;
  }
  const client = releaseClient(process.env.EXPERIMENTS_RELEASE_API);
  switch (mode) {
    case 'docs':
      await readDocs(client, args);
      return;
    case 'prepare': {
      const [version, root, directory, previous, alpineVersion, imageId, platform, runner, harnessCommit,
        serviceVersion, serviceSha256] = args;
      const decisions = await prepare(client, {root, directory, version, previous, alpineVersion, imageId, platform, runner, harnessCommit,
        ...serviceIdentity(serviceVersion, serviceSha256), requireReviewedKde: true});
      for (const [campaign, decision] of Object.entries(decisions)) console.log(`${campaign} ${decision}`);
      return;
    }
    case 'ready': {
      const [version, directory, campaign, serviceVersion, serviceSha256, option] = args;
      const service = await campaignService(client, serviceVersion, serviceSha256, option);
      if (!await ready(directory, version, campaign, service)) process.exitCode = 3;
      return;
    }
    case 'stage': {
      const [version, directory, campaign, source, image, startedAt, endedAt, expected, serviceVersion, serviceSha256, option] = args;
      const service = await campaignService(client, serviceVersion, serviceSha256, option);
      await stageCampaign({directory, version, campaign, source, image, startedAt, endedAt,
        service, expectedCells: expected.trim().split(/\s+/)});
      return;
    }
    case 'seal': {
      const [version, directory, serviceVersion, serviceSha256, option] = args;
      const service = await campaignService(client, serviceVersion, serviceSha256, option);
      const assets = await seal(directory, version, await requiredKde(), service);
      console.log(assets.join(' '));
      return;
    }
    case 'compare': {
      const [version, directory] = args;
      try {
        if (!await compareRelease(client, version, directory, await requiredKde())) process.exitCode = 4;
      } catch (error) {
        if (!(error instanceof MissingRelease)) throw error;
        process.exitCode = 3;
      }
      return;
    }
    default:
      throw new Error('unknown experiment records operation');
  }
}

const [, , mode, ...args] = process.argv;
main(mode, args).catch((error) => {
  if (mode === 'check-candidate') console.error(`Candidate experiments: ${error.message}`);
  else console.error(`Experiments release ${args[0] ?? '(unspecified)'}: ${error.message}. Check the exact release and repair its experiment assets before retrying.`);
  process.exitCode = 1;
});
