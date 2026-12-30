// These are the fields read by the test-report verdict, mode, build and
// execution-measurement schemas. Raw transcripts and observations stay local.
const publicFields = new Set(`
admittedTaskSlots after afterBuild afterPublish aggregation agrees allocsPerOp analysis architecture
archive artifacts assembly assumptions attemptId authorityKind backend backends before benchmarks
binaryId binarySha256 bound boundary budget build buildHoldMilliseconds buildHoldsMilliseconds buildTargets bytes bytesPerOp
cache capacityUpperBound carrierReason cell cells chainLengths check checks claimProposals claimsAccepted
claimsRefusedRecorded clock clockCompatibility clockDomain clockErrorBound clockKind clockMethod
clockReason commit condition configDigests configuration configurationSha256 configuredCapacity
configuredTaskSlots consumerBuilds containmentEvidence containsTasks continuationProposals converged
coordinatorGitPerTask coordinatorPlans count counts coverage covered cpu cpuQuota criticalChain
criticalPath delivery description differences dispat distinctRepositories domains durationInputs
durationRule durationSeconds edges effectCommandBytes elapsed eligibleTasks enclosingWindowId
endSeconds evidence evidenceId excluded executionMeasurement executorCount executorGitPerTask
executorOwnedTasks executorPlans executors executorsReadyReason executorsReadySeconds exit experiment
experiments failed final firstOnly firstTaskStartSeconds fixture fixtureId formula from fuzz
fuzzTargets generatedAt gitProcesses gitProcessesPerTask goarch goos graph graphType group groups
hopSeconds hostId id idleSeconds includedSteps incomplete inputs integration integrationMissing
integrationModules integrationWithEverything interpretedSegmentTasks isVirtual jobsPerExecutor
kernelVersion kind label linkPool linkPoolReason linuxKernel llvm llvmVersion makeJobs makespanSeconds
manualCommands max mbPerSec median memoryBytes method min mode model modes moduleCounts modules name
nested ninjaJobs node nodeId nodes npmPublish nsPerOp observedCriticalChain observedCriticalPath
observedPeakOverlap observedRelation ok omissions omittedWork operation orderViolations package
packages parallelism passed percent phase plan planBuilds planDigest planningSeconds plansComputed
platform pointer poolIds pools precedenceReason precedenceValid prefix premises preparationEvents procs profile
proposalsPerAcceptedClaim protocolRevision provenance publish publishGated publishHoldMilliseconds
race ratio reason reasons recordKinds recovery reference referenceDomain refsCreated registry relation
relativeRateErrorBound release releaseCommands repetition repetitionsPlanned resourceId resources
results role runTimeoutSeconds runner runs samples scenario schema scope seconds seeds sequence serial
sha256 shape signHoldMilliseconds skipped slotsPerExecutor source sourceRevision start startSeconds
startup state statements status step steps straddling subtests suite summary task taskId taskIntervals
taskSlotLimit taskTimes tasks tests timeWindows timedVertices timeoutSeconds timing timingSource to
told tool toolVersions toolchain topology total totalWithEverything totals trial uncertainty unit
unknown untimed usableOnePoolSlots value variant version vertices violations virtualVertices
wallSeconds weights window work workload
`.trim().split(/\s+/));

const namedMaps = new Set(['toolchain', 'toolVersions', 'packages', 'inputs',
  'gitProcesses', 'gitProcessesPerTask', 'refsCreated', 'plansComputed']);
// A task id is `<package>:<stage>`, so one colon may separate a name from a
// stage word. The stage cannot hold a slash, which keeps out `C:/path`,
// `scheme://host` and anything else whose colon starts a path or a URL.
const mapName = /^[A-Za-z0-9_@.+\/-]+(?::[A-Za-z][A-Za-z0-9_-]*)?$/;
const privateValue = /(?:\b(?:ghp_|github_pat_|gho_|npm_|xox[bp]-)[A-Za-z0-9_-]+|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b|\bBearer\s+\S+|(?:https?:\/\/)[^\s/]+@|file:\/\/|(?:^|[\s"'(=])(?:\/(?:tmp|private|home|root|Users|var|etc|mnt|opt|workspace|workspaces|artifacts|builds|runner|__w)\/|[A-Za-z]:\\))/i;

// These filenames are outputs of the corresponding profile, as checked by
// validateLLVM and validateLinuxKernel in tools/testreport.
const buildOutputs = {
  llvm: {smoke: ['llvm-cxxfilt', 'llvm-size'], full: ['llc', 'opt', 'llvm-config']},
  linuxKernel: {smoke: ['vmlinux.stripped', 'boot-image', '.config'],
    full: ['Module.symvers', 'modules.order', 'modules-manifest.json', 'sample-module.ko.stripped']},
};
const backendKeys = new Set(['x86_64', 'arm64']);
const arrayItem = Symbol('array item');

function expectedOutputs(section, profile) {
  if (profile === 'smoke') return buildOutputs[section].smoke;
  if (profile === 'full') return [...buildOutputs[section].smoke, ...buildOutputs[section].full];
  return [];
}

function project(value, identity, position = [], outputs = {}) {
  const last = position.at(-1);
  const key = position.findLast((part) => part !== arrayItem);
  if (key === 'hostId' && typeof value === 'string') {
    if (!identity.has(value)) identity.set(value, `host-${identity.size + 1}`);
    return identity.get(value);
  }
  if (typeof value === 'string') {
    return privateValue.test(value) ? '[redacted private value]' : value;
  }
  if (Array.isArray(value)) return value.map((item) => project(item, identity, [...position, arrayItem], outputs));
  if (value === null || typeof value !== 'object') return value;
  const section = position[0];
  const isArtifact = (section === 'llvm' || section === 'linuxKernel') &&
    position.length === 3 && position[1] === 'artifacts' && last === arrayItem;
  const isKernelBackendMap = position.length === 2 && section === 'linuxKernel' &&
    (key === 'configDigests' || key === 'moduleCounts');
  return Object.fromEntries(Object.entries(value).flatMap(([name, item]) => {
    if (name === 'path') {
      return isArtifact && outputs[section].includes(item) ? [[name, item]] : [];
    }
    if (isKernelBackendMap) {
      if (!backendKeys.has(name)) return [];
    } else if (namedMaps.has(key)) {
      if (!mapName.test(name) || privateValue.test(name) || name.includes('..') || name.startsWith('/')) {
        throw new Error('an experiment public record contains an invalid entry name');
      }
    } else if (!publicFields.has(name)) {
      return [];
    }
    return [[name, project(item, identity, [...position, name], outputs)]];
  }));
}

export function publicVerdict(verdict) {
  const outputs = {
    llvm: expectedOutputs('llvm', verdict?.llvm?.profile),
    linuxKernel: expectedOutputs('linuxKernel', verdict?.linuxKernel?.profile),
  };
  const clean = project(verdict, new Map(), [], outputs);
  if (clean.executionMeasurement?.trial?.evidence) {
    clean.executionMeasurement.trial.evidence = clean.executionMeasurement.trial.evidence.map(
      ({id, sha256}) => ({id, sha256, uri: `urn:sha256:${sha256}`}),
    );
  }
  return clean;
}

function publicObservation(value) {
  if (!value) return null;
  const packages = Object.fromEntries(Object.entries(value.packages ?? {}).map(
    ([name, {registry, state}]) => [name, {registry, state}],
  ));
  return project({label: value.label, packages}, new Map());
}

// Release observations are one object per line. Mode and build observations
// can be indented JSON, so find object boundaries before decoding.
export function publicLastObservation(text) {
  let depth = 0;
  let start = 0;
  let quoted = false;
  let escaped = false;
  let last = null;
  for (let index = 0; index < text.length; index += 1) {
    const character = text[index];
    if (depth === 0) {
      if (/\s/.test(character)) continue;
      if (character !== '{') throw new Error('an observation must be a JSON object');
      start = index;
      depth = 1;
    } else if (quoted) {
      if (escaped) escaped = false;
      else if (character === '\\') escaped = true;
      else if (character === '"') quoted = false;
    } else if (character === '"') {
      quoted = true;
    } else if (character === '{') {
      depth += 1;
    } else if (character === '}') {
      depth -= 1;
      if (depth === 0) last = JSON.parse(text.slice(start, index + 1));
    }
  }
  if (depth !== 0) throw new Error('incomplete experiment observation');
  return publicObservation(last);
}
