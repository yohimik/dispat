export const KDE_ARMS = ['kde-serial', 'kde-parallel', 'dispat-fleet'] as const;
export const KDE_PLACEMENT = 'one host, separate pinned cores per worker';

type Arm = typeof KDE_ARMS[number];
type Job = {
  project: string;
  role: 'provider' | 'dependant';
  cores: number[];
  memoryLimitBytes: number;
  buildJobs: number;
  buildStartedMs: number;
  buildEndedMs: number;
  cpuMs: number;
  peakRssBytes: number;
  testCounts: {passed: number; failed: number; skipped: number};
  testStatus: 'passed' | 'allowed-failure';
};
type Sample = {
  arm: Arm;
  cache: 'clean' | 'warm';
  repetition: number;
  wallMs: number;
  adjustedSerialWallMs?: number;
  envelopeMs: number;
  planningAndCoordinationMs: number;
  transferAndVerificationMs: number;
  logicalArtifactBytes: number;
  consumerTransferBytes: Record<string, number>;
  peakDiskBytes: number;
  jobs: Job[];
  witnesses: {consumer: string; runtimeMethod: 'test' | 'post-test-probe'}[];
};

interface KDERecordIdentity {
  campaign: 'kde-stable-linux';
  placement: typeof KDE_PLACEMENT;
  startedAt: string;
  endedAt: string;
  harnessCommit: string;
  dispatCommit: string;
  inputsSha256: string;
}

interface KDERecordRow {
  id: 'small' | 'large';
  provider: string;
  dependants: string[];
  samples: Sample[];
}

export type KDERecord = KDERecordIdentity & (
  | {schema: 'dispat-kde-experiment/v1'; rows: KDERecordRow[]}
  | {schema: 'dispat-kde-experiment/v2'; largeRow: 'not-measured'; rows: [KDERecordRow & {id: 'small'}]}
);

function median(values: number[]): number {
  const ordered = [...values].sort((a, b) => a - b);
  return ordered[Math.floor(ordered.length / 2)];
}

function comparisonWall(sample: Sample): number {
  if (sample.arm !== 'kde-serial') return sample.wallMs;
  if (sample.adjustedSerialWallMs === undefined) throw new Error('KDE experiment: missing adjusted serial wall time');
  return sample.adjustedSerialWallMs;
}

/** Summarize only accepted observations in the checked release record. */
export function kdeRows(record: KDERecord) {
  return record.rows.map((row) => ({
    id: row.id,
    provider: row.provider,
    dependants: row.dependants,
    breakEven: kdeBreakEven(row.samples),
    arms: KDE_ARMS.map((arm) => {
      const samples = row.samples.filter((sample) => sample.arm === arm);
      const clean = samples.filter((sample) => sample.cache === 'clean');
      const warm = samples.filter((sample) => sample.cache === 'warm');
      if (clean.length !== 5 || warm.length !== 1) {
        throw new Error(`KDE experiment: unexpected sample counts for ${row.id}/${arm}`);
      }

      const metrics = (measurement: (sample: Sample) => number) => ({
        clean: median(clean.map(measurement)),
        warm: measurement(warm[0]),
      });
      const range = (measurement: (sample: Sample) => number) => {
        const values = clean.map(measurement);
        return {min: Math.min(...values), max: Math.max(...values)};
      };
      return {
        arm,
        cleanCount: clean.length,
        wall: metrics(comparisonWall),
        rawWall: metrics((sample) => sample.wallMs),
        envelope: metrics((sample) => sample.envelopeMs),
        cleanRanges: {
          wall: range(comparisonWall),
          rawWall: range((sample) => sample.wallMs),
          envelope: range((sample) => sample.envelopeMs),
        },
        planning: metrics((sample) => sample.planningAndCoordinationMs),
        verification: metrics((sample) => sample.transferAndVerificationMs),
        logical: metrics((sample) => sample.logicalArtifactBytes),
        transport: metrics((sample) => row.dependants.reduce((sum, p) => sum + sample.consumerTransferBytes[p], 0)),
        disk: metrics((sample) => sample.peakDiskBytes),
        cpu: metrics((sample) => sample.jobs.reduce((sum, job) => sum + job.cpuMs, 0)),
        rss: metrics((sample) => Math.max(...sample.jobs.map((job) => job.peakRssBytes))),
        projects: [row.provider, ...row.dependants].map((project) => ({
          name: project,
          elapsed: metrics((sample) => {
            const job = sample.jobs.find((entry) => entry.project === project);
            if (!job) throw new Error(`KDE experiment: missing job ${project}`);
            return job.buildEndedMs - job.buildStartedMs;
          }),
        })),
        witnessCount: samples.reduce((sum, sample) => sum + sample.witnesses.length, 0),
        probeCount: samples.reduce((sum, sample) =>
          sum + sample.witnesses.filter((witness) => witness.runtimeMethod === 'post-test-probe').length, 0),
        allowedFailures: samples.reduce((sum, sample) =>
          sum + sample.jobs.filter((job) => job.testStatus === 'allowed-failure').length, 0),
      };
    }),
  }));
}


/** A positive difference means the fleet took longer than the named schedule. */
export function kdeFleetDifferences(arms: ReturnType<typeof kdeRows>[number]['arms']) {
  const compare = (arm: Arm) => {
    const baseline = arms.find((entry) => entry.arm === arm);
    const fleet = arms.find((entry) => entry.arm === 'dispat-fleet');
    if (!baseline || !fleet) throw new Error('KDE experiment: missing schedule for comparison');
    return {clean: fleet.wall.clean - baseline.wall.clean, warm: fleet.wall.warm - baseline.wall.warm};
  };
  return {serial: compare('kde-serial'), parallel: compare('kde-parallel')};
}


function kdeBreakEven(samples: Sample[]) {
  const pairs = samples.filter((sample) => sample.arm === 'dispat-fleet').map((fleet) => {
    const serial = samples.find((sample) => sample.arm === 'kde-serial'
      && sample.cache === fleet.cache && sample.repetition === fleet.repetition);
    if (!serial) throw new Error('KDE experiment: missing matching serial sample');
    const dependants = fleet.jobs.filter((job) => job.role === 'dependant');
    const overlap = Math.max(0, Math.min(...dependants.map((job) => job.buildEndedMs)) -
      Math.max(...dependants.map((job) => job.buildStartedMs)));
    const serialShorter = Math.min(...serial.jobs.filter((job) => job.role === 'dependant')
      .map((job) => job.buildEndedMs - job.buildStartedMs));
    const planningDelta = fleet.planningAndCoordinationMs - serial.planningAndCoordinationMs;
    const transferDelta = fleet.transferAndVerificationMs - serial.transferAndVerificationMs;
    return {
      cache: fleet.cache,
      repetition: fleet.repetition,
      serialShorter,
      overlap,
      planningDelta,
      transferDelta,
      extraCost: planningDelta + transferDelta,
      wallDelta: fleet.wallMs - comparisonWall(serial),
    };
  });
  return pairs.sort((left, right) => left.cache.localeCompare(right.cache) || left.repetition - right.repetition);
}
