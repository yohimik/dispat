import {createHash} from 'node:crypto';
import {canonicalKdeJSON} from '../experiment-records/kde.mjs';

const sha = 'a'.repeat(64);
const oid = 'b'.repeat(40);
const binary = '72f5a05d5a4174d5e7635d4102552dceeba279aa';
const projects = [
  ['libkdegames', 'games', '06d0001946685647ba47e85b620955ea4ea6f53c'],
  ['kmines', 'games', 'd9a03b0edfb8f0a1ec0dec0690217593d65ca8ed'],
  ['kfourinline', 'games', '49b55624c61a35dca2feaf1d30659520c783e593'],
  ['ktexteditor', 'frameworks', 'b729072096847ede21a6f62e4ad0159aa00dbd57', 'refs/tags/v6.32.0', 'master'],
  ['kate', 'utilities', '6d59387789f1a3d57cb9b93e23138606381be36e'],
  ['kdevelop', 'kdevelop', '6bc5d0dd843cf8e9108bbecc5c85a8dfd88a9b5e'],
];
const hash = bytes => createHash('sha256').update(bytes).digest('hex');
const hashedJSON = value => hash(canonicalKdeJSON(value));
const descriptor = (sha256 = sha, bytes = 1) => ({sha256, bytes});

function source(id, namespace, revision, ref = 'refs/tags/v26.08.3', channel = 'release/26.08') {
  return {id, url: `https://invent.kde.org/${namespace}/${id}.git`, ref, revision, channel, tree: oid, payload: descriptor()};
}

function inputsFixture() {
  const utility = '0d79e12bec49cbafbc9b5695b8704e62d1980f39';
  const metadata = '2adbc7bce252c652917522f951b1de494539d77b';
  return {
    schema: 'dispat-kde-input-lock/v1',
    image: {
      reference: 'https://s3.kde.org/ci-vm-images/suse-qt612.qcow2',
      platform: 'linux/amd64',
      qcow2: {sha256: '372f966449cf6b73ccd7cf4af1d43d1a67122f002592d8197a7db1e924fc9468', bytes: 14308540416},
      rootfs: {sha256: '8352bde2d32a6934911ffd00b72f88ccafb1408a4dfd0c42af79cfad4cc08de7', bytes: 13956792320},
      dockerImageId: 'sha256:b50365b68f8cadbdf9a40abe4ef3f67bf86815b7a6b8d3fcc107d36410421bf1',
      packageInventorySha256: '1a0d6f2303966844fae2ffbdb5544723e3d6a2752122c3b9c88e0d50b344942a',
      qtVersion: '6.12.1',
    },
    sources: projects.map(fields => source(...fields)),
    harness: {
      commit: oid,
      dispat: {version: '1.11.0-rc.22', commit: binary, platform: 'linux/amd64', sha256: sha},
      ciUtilities: source('ci-utilities', 'sysadmin', utility, utility, '-'),
      repoMetadata: source('repo-metadata', 'sysadmin', metadata, metadata, '-'),
    },
    archiveResolutionSha256: sha,
    archives: [{identifier: 'example-fixture', channel: 'master', version: 'master-example', revision: oid,
      projects: projects.map(([id]) => id), metadata: descriptor(), archive: descriptor()}],
  };
}

// Synthetic validator fixture only. These values are not KDE results.
function makeSample(config, projectNames, row) {
  const {arm, cache, repetition} = config;
  const dependants = projectNames.slice(1);
  const jobs = projectNames.map((project, index) => {
    // Swap the two workers to prove roles are tied to the actual allocation,
    // rather than to the alphabetic position of a consumer.
    const coreIndex = arm === 'dispat-fleet' && index !== 0 ? 3 - index : index;
    const startedMs = index === 0 ? 0 : arm === 'kde-serial' ? index * 20 : 20;
    return {
      project, role: index === 0 ? 'provider' : 'dependant',
      nodeRole: arm === 'dispat-fleet' ? ['first-node', 'worker-a', 'worker-b'][coreIndex] : 'local',
      cores: Array.from({length: 8}, (_, cpu) => coreIndex + cpu * 4),
      buildJobs: 8, memoryLimitBytes: 17179869184, startedMs, endedMs: startedMs + 19,
      buildStartedMs: startedMs + 1, buildEndedMs: startedMs + 18,
      compileStartedMs: startedMs + 2, compileEndedMs: startedMs + 17,
      cpuMs: 9, peakRssBytes: 100, peakCgroupMemoryBytes: 200,
      testCounts: {passed: 1, failed: 0, skipped: 0}, testStatus: 'passed', cacheHits: cache === 'warm' ? 1 : 0,
    };
  });
  return {
    id: `${row}-${arm}-${cache}-${repetition}`, arm, cache, repetition, wallMs: Math.max(...jobs.slice(1).map(job => job.buildEndedMs)), envelopeMs: 60,
    planningAndCoordinationMs: 1, transferAndVerificationMs: 2, logicalArtifactBytes: 10,
    consumerTransferBytes: Object.fromEntries(dependants.map(name => [name, arm === 'kde-serial' ? 0 : 10])),
    peakDiskBytes: 100, egressDenied: true, privateInputCopies: true, jobs, providerManifestSha256: sha,
    ...(arm === 'kde-serial' ? {
      adjustedSerialWallMs: jobs[2].buildEndedMs - (jobs[2].buildStartedMs - jobs[1].buildEndedMs),
    } : {}),
    witnesses: dependants.map(consumer => ({
      consumer, providerManifestSha256: sha, servedArchiveSha256: sha, installedManifestSha256: sha,
      configure: 'passed', compileHeader: 'passed', linkLibrary: 'passed', runtimeLibrary: 'passed', runtimeMethod: 'test',
    })),
  };
}

export function kdeRecordFixture() {
  const inputs = inputsFixture();
  const rows = ['small', 'large'].map((id, offset) => {
    const names = projects.slice(offset * 3, offset * 3 + 3).map(([name]) => name);
    const samples = ['kde-serial', 'kde-parallel', 'dispat-fleet'].flatMap(arm =>
      [1, 2, 3, 4, 5, 6].map(n => makeSample({arm, cache: n === 6 ? 'warm' : 'clean', repetition: n === 6 ? 1 : n}, names, id)));
    const rowInputs = id === 'large' ? inputs : {
      ...inputs,
      archiveResolutionSha256: 'c'.repeat(64),
      archives: inputs.archives.map(archive => ({...archive, projects: archive.projects.slice(0, 3)})),
    };
    return {id, provider: names[0], dependants: names.slice(1), inputsSha256: hashedJSON(rowInputs),
      archiveResolutionSha256: rowInputs.archiveResolutionSha256, qualification: {
      archiveIntegrity: 'passed', cacheIsolation: 'passed', elapsedMs: 99,
      consumerWitnessControls: {missing: 'rejected', tampered: 'rejected', shadowed: 'rejected'},
    }, samples};
  });
  const record = {
    schema: 'dispat-kde-experiment/v1', campaign: 'kde-stable-linux', placement: 'one host, separate pinned cores per worker',
    startedAt: '2026-12-29T00:00:00Z', endedAt: '2026-12-29T00:01:00.000Z',
    harnessCommit: oid, dispatCommit: binary, inputsSha256: hashedJSON(inputs), rows,
  };
  return {record, inputs};
}
