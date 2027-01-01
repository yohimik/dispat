# Changelog

## pkg/models/v1.11.0-rc.14 (2027-01-01)

### Fixes

- represent named and inline script groups ([083db19](https://github.com/yohimik/dispat/commit/083db19806213fdeb8c9a6b4754a7ed2949f37e2)) (by yohimik, GPT-6.2 Sol)
  Keep ordinary script options and represent each group with its declared
  members and settlement rule. Read and write group-capable built-in flow
  slots with the same shape checks, including explicit null handling.

### Authors

- yohimik
- GPT-6.2 Sol


## pkg/models/v1.11.0-rc.13 (2027-01-01)

### Features

- add canonical artifact configuration keys ([dd211ec](https://github.com/yohimik/dispat/commit/dd211eccc83b3e00ed5bc6e462069ee6019a9239)) (by yohimik, GPT-6.2 Sol)
  Expose buildArtifacts and runArtifacts alongside their existing names.
  Keep explicitly empty lists and maps distinct from omitted values when
  serializing configuration.

### Fixes

- preserve named stage groups in flow configuration ([87d8684](https://github.com/yohimik/dispat/commit/87d86841fb9cdd79966bb1af023c1d90ddcc60ea)) (by yohimik, GPT-6)
  A set of stage names could only be placed one stage at a time. Keep
  group membership and placement in their own typed map and validate
  the declaration before it can displace an ordinary stage or hook.
  Write the shorthand back without any generated stage constraints.

- resolve artifact names in typed configuration ([5f0677d](https://github.com/yohimik/dispat/commit/5f0677d261d0d0ce904c3f7bd573d9098abafab3)) (by yohimik, GPT-6)
  Go callers could set buildArtifacts or runArtifacts and lose the value
  during discovery. Check both spellings when reading and writing JSON,
  keep the supplied keys and empty collections, and resolve each level
  before applying nearer overrides. Use the same roots for sweep lookup
  and for package and workspace checks.

### Authors

- yohimik
- GPT-6


## pkg/models/v1.11.0-rc.12 (2026-12-29)

### Fixes

- accept the first node's run-on setting ([780134b](https://github.com/yohimik/dispat/commit/780134bdb41db569e3fe3b226c7259f275ba83b3)) (by yohimik, GPT-6 (Codex))
  Keep omission distinct from false and show the configured preference
  in status. Validate the boolean at the entry and reject it on a linked
  peer or package policy.

### Authors

- yohimik
- GPT-6 (Codex)


## pkg/models/v1.11.0-rc.11 (2026-12-28)

### Features

- add execution.timeouts.decision ([7d6c34e](https://github.com/yohimik/dispat/commit/7d6c34ec3c50610006f219d5655e7790d569d38a)) (by yohimik, Claude Opus 5.5)
  ExecutionTimeoutsConfig gains Decision: how long the first node may go on
  failing to store a decision on a task's claim, continuation claim or
  result, counted from the first failure and ended by a decision stored for
  the task. It defaults to 600 seconds, and zero or an absent value keeps
  the default, as for the other execution timeouts.

### Fixes

- require Go 1.27 ([27398e4](https://github.com/yohimik/dispat/commit/27398e42fc85ab6ae8f84c2e79b05d85e519d7f5)) (by yohimik, Claude Opus 5.5)
  The module moves with the rest of the repository to the current Go
  release. Its go directive goes from 1.22 to 1.27, so a program that imports
  it now needs Go 1.27 or later, and the README says so.

### Authors

- yohimik
- Claude Opus 5.5


## pkg/models/v1.11.0-rc.10 (2026-12-21)

### Features

- select a named Sonic network from the config or with --network ([07d7399](https://github.com/yohimik/dispat/commit/07d7399bb987cb7b095808e623687489a6d029af)) (by yohimik, Claude Opus 5.5)
  A sonic block, at execution.decentralized.sonic and at miner.sonic, may
  now name several networks under networks and pick the default with
  network; the flat form keeps its meaning. --network on miner,
  marketplace, release and run selects another entry for one invocation,
  for example to test on a testnet with nothing on mainnet touched.

  The loader validates every entry as a flat block, refuses a block that
  writes both forms, a name outside [a-z0-9-], a default that names no
  entry, two names for one chainId and marketplace, and miner.signerEnv
  beside networks (a key would sign on every network). It then replaces
  the block with the selected entry, so everything downstream reads one
  flat block and the name enters nothing that is signed or hashed: a named
  block resolving to the values of a flat one loads byte for byte alike.

  --network beside a flat or absent block is refused with "no named
  networks are configured", an unknown name lists the configured ones,
  and a foreign command refuses the flag as before. Each command logs the
  network once at info and warns when the flag overrides the configured
  one; the RPC endpoint and the signer stay out of the log. The private
  planner of a distributed run reloads its configuration with the same
  selection; peers plan without it.

- let bonded miners mirror a job's source for its jury ([194a179](https://github.com/yohimik/dispat/commit/194a179f030b0441d5ac33b96a4147435199e582)) (by yohimik, Claude Opus 5.5)
  The R5 economics review (e5, N4) found that a client which challenges an
  honest result and then withholds its repository makes every honest
  appeal seat vote NO_INPUTS: the appeal hangs and the false first-round
  conviction stands. Jurors fetched the source only from the project.

  DispatMarketplace lets a miner of a challengeable, silenced or disputed
  job announce inputs. miner.sourceMirror names an HTTPS Git repository:
  after committing to a bonded job the miner pushes the source commit it
  ran, with its history, to refs/dispat/sources/<job>, and when the job is
  disputed, and again when it appeals a conviction, its duty announces the
  mirror beside the offer. A juror tries the project first, then every
  announced HTTPS mirror, newest first and at most eight, each fetch
  bounded by the Git deadline and the juror's storage limit, and accepts a
  mirror only when the ref holds exactly the commit the offer (hashed into
  the job's recipe) names. A miner that cannot push warns and still serves
  the job.

- cap a bonded miner's reward, stake multiple and exposure per client ([f98c9ae](https://github.com/yohimik/dispat/commit/f98c9ae6536181795dcd2b064a4cd4d79b73dfb2)) (by yohimik, Claude Opus 5.5)
  The economics review (e4 M3, m6) found that the pool check scales with one
  job's reward: one operator's 3,520 S in 11 aged wallets passes it for
  every 100 S job and can be the whole jury of several jobs of one client at
  once. A miner had no setting to bound what one job or one client could
  cost it.

  miner.economics gains maximumBondedReward and maximumStakeMultiple, and
  clientExposureMultiple (default 32): a miner refuses a bonded job whose
  client would hold more rewards against it within 40 days, the job
  included, than the juror pool's dependable bond (whole seat locks at this
  job's seat lock, as the pool check measures it) divided by the multiple.
  The refusal names both numbers. Committed jobs are journaled per signer
  with their commit block, so the bound survives a restart and ages on the
  chain's clock; entries older than 40 days whose job is no longer held are
  pruned, and jobs admitted but not committed count in memory until their
  pickup ends, so parallel slots cannot pass the bound together.

  The busy-juror end-to-end test now bonds a pool that holds both of its
  runs' jobs at 32 times; every other bonded end-to-end test passes on the
  defaults.

- withdraw a project's bonds and reserve its appeal at posting ([9510d6e](https://github.com/yohimik/dispat/commit/9510d6ee917556a04ab0fc9978af8aba3adbf4a9)) (by yohimik, Claude Opus 5.5)
  A project's returned challenge bonds and bounties land in the stake
  vault, and only a miner command could withdraw them: `dispat
  marketplace stake withdraw|status` now does it with the project
  signer.

  A hand challenge (`case challenge <jobId> [digest]`) is journaled like
  a run's, so `dispat marketplace duty` appeals a ruling that upholds the
  paid digest against it.

  Fixes:
  - a bonded job is posted only when the run budget and the wallet hold
    its reward plus 16 juror fees (a challenge and an appeal bond), and
    the run's budget check counts the same 16 fees per job; it counted 5,
    so a run could post a job it then could not challenge and appeal
  - `marketplace estimate` reports the bonded trust mode with openMarket
  - BondedConfig comments now state the 1h window, the default sampling
    rate and the 1.2/(1+k) floor the code enforces, and that
    allowShallowPool lowers only the 64-ticket floor

- run bonded jobs end to end in the first node and the miner ([17c6ed1](https://github.com/yohimik/dispat/commit/17c6ed133304dfaf47e46a3fd0989d58f54c93fc)) (by yohimik, Claude Opus 5.5)
  - The first node samples a bonded payout at q once it is challengeable,
    re-executes it in the pinned runtime and challenges a different
    digest after announcing the offer; it then finalizes the job and only
    then reads the deliveries. A disagreement goes to the jury.
  - A miner double-runs a bonded task under another time zone, locale,
    path and CPU share and reports a failure instead of committing when
    the digests differ. It holds its sealed result in the journal and
    delivers it only once its digest is paid.
  - A duty loop finalizes, expires, escalates and resolves journaled
    bonded jobs, announces their offer to a jury, and for a juror claims
    winning tickets, re-executes, commits and reveals, voting NO_INPUTS
    when no offer verifies.
  - Bonded offers fix SOURCE_DATE_EPOCH to the source commit time, carry
    a 15 minute disclosure window and a 1 hour challenge window, refuse a
    sample at or below 1.2/(1+k) and need 2 S. Client and miner refuse a
    juror pool under 64 seat-equivalents or with a wallet above a tenth,
    unless allowShallowPool takes the risk. CheckBondedMode is the one
    switch that refuses the open market.

- open the paid market to unpinned miners as bonded jobs ([7bf5eec](https://github.com/yohimik/dispat/commit/7bf5eec605d9ebe021a209a830e3773ab522d9b9)) (by yohimik, Claude Opus 5.5)
  openMarket now turns paid public work into bonded jobs instead of being
  refused: miners lock stakeMultiple times their share, each payout waits
  for a challenge window and a staked jury rules on disputes. The new
  bonded settings take stakeMultiple (3 to 19, default 9), challengeWindow
  (1h to 72h, default 6h) and challengeProbability, which defaults to
  max(0.2, 2/(1+k)) and is refused at or below 1/(1+k), where cheating
  pays. openMarket needs public visibility, since jurors re-execute the
  job, and a quorum of 2 or 3 with maximumMiners equal to it. A miner
  refuses a bonded job before claiming it when its free stake cannot cover
  the lock of the best rank. Miners opt into jury duty with juror.

- let a repository's publication commands overlap in a distributed release ([26718e5](https://github.com/yohimik/dispat/commit/26718e5eb11d3131aefd324cd24201d0c002bb7f)) (by yohimik, Claude Opus 5.5)
  A distributed single-history release chained every publish task of the
  repository into the signed graph, so one package's hooks, command and
  records all ran before the next package's started. execution.
  overlapPublications (default false) replaces that chain with a
  reader-writer lane per repository: the installation of admitted outputs, the
  beforePublish hook, the space login, the records and postPublish take the
  lane exclusively; the lock and relevance revalidation and the publication
  command take it shared, entered directly when nothing before the check
  writes the checkout and by an atomic downgrade otherwise, so no writer comes
  between a check and its command. Waiting writers are preferred, so a record
  never waits for commands that started after it asked. After a command that
  overlapped others, the package is revalidated with the lane exclusive
  again, outside its own folder and the overlapping packages' folders; a
  change is E234 (io-integrity) on a recorded publication and the run fails.

  With the setting off the compiled graph and its digest are byte for byte
  what they were (golden test taken before the change). With it on, the
  first node, the executor and every peer compile the same graph: the
  setting travels in the release's pinned invocation, which a binary that
  does not know it refuses to decode before any effect. Fleets keep their
  whole-task serialization, and a run without choreographers has no lane.
  Overlap needs execution.concurrency >= 2 on the orchestrator; concurrent
  commands are bounded by the publish budget and that capacity.

  Tests: lane semantics (exclusion, downgrade, writer preference, cancelled
  waits, -race), the executor with a probing runner (hooks and records never
  beside a command, budget 2 of 3, one fresh check per publication, lock
  loss, E234 critical) and six integration scenarios, each run 5 times, 5/5.

- exchange signed Git assignments and verify Sonic miner results ([e7fff71](https://github.com/yohimik/dispat/commit/e7fff71e40a26960665cf6c1b43819abeb0197d8)) (by yohimik, OpenAI GPT-6)

- describe runtime, mining and Sonic execution policies ([44339cb](https://github.com/yohimik/dispat/commit/44339cb3ac8c95c11185d73b0c84eab880a986ae)) (by yohimik, OpenAI GPT-6)

### Fixes

- name the mining repository for outputs the artifacts repository ([dfc2a1f](https://github.com/yohimik/dispat/commit/dfc2a1fc93fb074859a8a978c86cb77c809f6dbf)) (by yohimik, Claude Opus 5.5)
  The marketplace keys resultRepository and resultVisibility become
  artifactsRepository and artifactsVisibility at all three paths:
  execution.decentralized, its repositories.<name> entries and the miner's
  repositories.include entries. The Go fields, error and log texts, test
  names and test-plan rows follow. The keys were never released, so there
  is no alias; a configuration that still uses an old key fails with an
  unknown-key error that names the new key.

  mining.Work is hashed as JSON into the job recipe and announced as the
  offer location, so its field name is part of those bytes: the recipe
  and the job id of identical work change, and a client and a miner or
  juror must run the same build. The miner's journaled delivery field
  becomes ArtifactsRepository.

- re-execute a juror's cases beside its duty loop ([9c1dfdb](https://github.com/yohimik/dispat/commit/9c1dfdb81f71675a08cffa1fd8fb127188370410)) (by yohimik, Claude Opus 5.5)
  The juror's duty loop re-executed a case synchronously, for up to the
  job's timeout of as much as a day. Meanwhile the node recorded no seed,
  claimed no seat, revealed no vote and sent no appeal, so one slow case
  could cost its other seats their absence penalties.

  Re-executions now run beside the loop, at most miner.juryReexecutions at
  a time (1 by default). The loop commits a finished run's digest on its
  next pass, starts a failed run again while time remains, and at the
  commit margin votes NO_INPUTS as before. It claims no seat whose run,
  queued after the runs already waiting, could not finish before the
  commit deadline, and says so at info. Stopping the loop cancels the runs
  and waits for them; the journaled cases make a restart run them again.
  Unit tests cover the bound, the deadline, the restart of a failed run,
  the claim refusal, a second case served while a run is slow, and that
  no goroutine outlives the stop.

- pay only pinned miners until the open market has bonds ([8d04ff9](https://github.com/yohimik/dispat/commit/8d04ff924a4a9bbede86dfd34aeb97cdaf92025a)) (by yohimik, Claude Opus 5.5)
  A disclosed quorum is paid for whatever digest it reveals and a dispute
  returns no money, so two colluding wallets take 65% of the gross for
  garbage in two of three, and a sole miner pays itself in one of one.
  Until a bonded mode exists the safe default is the only mode: paid work
  runs only on miners pinned in minerKeys with private visibility.

  Configuration loading refuses a public project with a positive
  rewards.perTask, and the new openMarket setting with a message that the
  open market needs the bonded marketplace mode, so no configuration can
  switch an unbonded open market on. The first node refuses a paid task on
  a public pool, and marketplace estimate prints the trust mode. mining.md,
  the agent guide and the contract README state the limits of the
  unbonded mechanism plainly.

- read quantity units strictly and treat 0s like 0 ([c3cc5a7](https://github.com/yohimik/dispat/commit/c3cc5a7e7e42420c814905d2fa730709efa71490)) (by yohimik, Claude Opus 5.5)
  Durations went through Go's own grammar, so a stated limit could carry a
  sign, a fraction or a sub-second unit: 0.5m, +10m and 2000ms loaded.
  CPU and byte quantities went through strconv, which also took +200% and
  +4GiB. A duration now holds whole hours, minutes and seconds only and a
  quantity an unsigned whole number. An execution timeout of 0s keeps the
  default as 0 already did instead of being refused.

  Neither parser sets a ceiling of its own. Each setting bounds its value
  where it is read, and Docker refuses more CPUs than the machine has. The
  execution and mining guides state the grammar. A quoted legacy number
  such as "600" was already read as seconds; a test now covers it.

### Authors

- yohimik
- Claude Opus 5.5
- OpenAI GPT-6


## pkg/models/v1.11.0-rc.9 (2026-12-15)

### Fixes

- require choreographer placement and bound all attempts ([b16b824](https://github.com/yohimik/dispat/commit/b16b824a06f9a78645d9408bdff5a6387ad92a8f)) (by yohimik)

### Authors

- yohimik


## pkg/models/v1.11.0-rc.8 (2026-10-28)

### Features

- configure total accepted task pickup attempts ([5552fc8](https://github.com/yohimik/dispat/commit/5552fc8bdd38265f74e797605976809bcb9cc41b)) (by yohimik)
  Default interpretation to one attempt and validate explicit limits from 1 to 64.

### Authors

- yohimik


## pkg/models/v1.11.0-rc.7 (2026-10-27)

### Features

- preserve worker pickups through failure and recovery ([4a2d83a](https://github.com/yohimik/dispat/commit/4a2d83a9e2df5bb5d9d1a1308ffb3c23792075f8)) (by yohimik, Codex)
  Give every physical pickup a durable unique identity and immutable pending,
  output or failed branch. Admit a replacement after failure or signed contact
  loss only under the signed retry-safety policy. Keep unknown physical work
  charged until its exact acknowledgement settles, and preserve the first
  verified eligible success across replay and late returns.

  Retain unresolved child processes and publication requests without inventing
  completion. Record known earlier publications while their successor remains
  uncertain. Correct worker restart cleanup and pinned HTTPS transport for the
  release TinyGo compiler, with integration and recovery regressions.

  Integrate the reviewed CCME theorem, stopping, capacity and asynchronous
  cancellation corrections with their executable specification fixtures. Keep
  the existing release holds until the complete RC.9 gates pass.

- run compiled tasks through durable saga branches ([12b94ba](https://github.com/yohimik/dispat/commit/12b94ba4d1abb29517bfac1aa34006c6b2774a9e)) (by yohimik, Codex)
  Compile the complete task graph before execution, admit authenticated
  workers, and let eligible nodes claim ready work through the first node's
  signed ledger. Keep Git writes, publication and release records on the
  first node, with durable cross-run capacity and cold recovery checks.

  Retain verified outputs directly on each completed task branch. Tasks
  without files keep signed completion records, and task capacity settles
  before package hooks without exposing unfinished package results.

  Preserve the worker command surface and compilation-only RC.9 mode.
  Include protocol, recovery, integration and documentation updates. This
  checkpoints the current implementation while full release validation
  continues; the existing release holds remain in effect.

- execute configured stages with explicit dependency ordering ([1bf38e3](https://github.com/yohimik/dispat/commit/1bf38e3ab10c7f3f8ba6204033fbde8f4749066b)) (by yohimik, Codex)
  Compile configured stage placement and selected provider outcomes before
  dispatch, rejecting task cycles before effects. Carry verified predecessor
  outputs between local and worker stages from pinned source inputs, including
  idempotent preparation and providers that do not release.

  Preserve durable publication receipts and suppress stages after a failed
  required record. Document configuration inheritance, concurrency premises
  and the boundary between declared dependencies and arbitrary script reads.

### Fixes

- declare the models test dependency ([c4e6a90](https://github.com/yohimik/dispat/commit/c4e6a902685ab875ad7b3d24832adf23564230ca)) (by yohimik, Codex)
  Declare testify in the models module so isolated release tests resolve its assertions without the workspace.

- keep publication on the orchestrator ([280d782](https://github.com/yohimik/dispat/commit/280d7823200c69be7a96a9b7c1b3ae02801f58ec)) (by yohimik, Codex)
  Run publication and release recording on the orchestrator while workers
  execute build, test and configured computation stages. Refuse worker
  publication placement and signed publication permits, and remove the
  worker publication executor and authorization handshake.

  Keep local input and ownership validation, document the single entry
  point and mailbox credentials, and replace obsolete worker-publication
  tests with local publication and refusal coverage. Repair remaining
  recovery and stage fixture assumptions without weakening their checks.

- name the optional release stage test ([6a648af](https://github.com/yohimik/dispat/commit/6a648af70e9b8035d4dbc78d8e1991b76b536ecd)) (by yohimik, Codex)
  Use the verb test in flow configuration, hooks, task identities and stage constraints. Refuse the former prerelease spellings with migration guidance while preserving scripts named tests. Align custom-stage docs, the agent guide and CCME, and keep skipped-consumer fixtures ordered before provider settlement.

- recover published packages with durable receipts ([80ecde8](https://github.com/yohimik/dispat/commit/80ecde80937e618469fdd47b7e975a850fb9cf3e)) (by yohimik, Codex)
  Persist per-package publication evidence before dependent publication and
  optional recorders. Verify repeated artifact identity, preserve exported
  source targets, and reject conflicting or unverifiable records.

  Finalize release commits with atomic branch and immutable-tag pushes plus
  leased receipt deletion. Bind local retries to prepared targets, reconcile
  lost replies and remote advances, and keep optional aliases independent.

  Cover rejected writes, interrupted finalization, same-checkout retries,
  tag tampering, stale receipts and adoption mismatches with regressions.

### Authors

- yohimik
- Codex


## pkg/models/v1.11.0-rc.6 (2026-10-24)

### Features

- add an optional tests stage and name the version stage by its key ([45c5768](https://github.com/yohimik/dispat/commit/45c57689121e31c15e86746dba32edab5d299ca4)) (by yohimik, Claude Opus 5.5)
  A release can run a tests stage between the build and the publish:
  `flow.tests`, `flow.beforeTests` and `flow.postTests` name its scripts and
  hooks on every level a flow is stated. Its job is checking what the build
  produced, so a package whose artefact fails is never published: the
  failure is the `tests` stage, revertOnFail and onFail apply, and its
  consumers are blocked as after a failed build. The build's exports reach
  it and its own reach the publish. It shares the build budget, and with
  worker nodes it is placed under the build's runOnly value, preferring
  the node that built the package, and given the package's admitted
  outputs. A package that configures none of the three has no tests
  stage, and its release runs exactly as before.

  The stages are data: one ordered table of descriptors (sign, version,
  syncLock, build, tests, publish) states each stage's name and hook
  spelling, its budget, where its frame may run, what a node installs
  first, whether its outputs are admitted and whether its commands wait
  for authorization. The task graph chains the stages a package has in
  that order, and the executor reaches a coordinator through one Stage
  call carrying the descriptor in place of one method per stage. Build
  and publish assignments keep their kinds and formats; any other stage
  travels under the generic kind `stage`, whose assignment names it.

  The version stage now runs under the name of the key that configured
  it. Under flow.propagate or autoPropagate it is `propagate` in
  DISPAT_STAGE, DISPAT_FAILED_STAGE, the failed stage, the events, the
  webhooks, the log and its hooks' names (beforePropagate,
  postPropagate); under the version keys it stays `version`. The stage's
  entry decides first, then the native block, then the hooks.

  The plan digest carries the tests commands and the stage's name, so its
  schema is dispat-plan-digest/3.

### Authors

- yohimik
- Claude Opus 5.5


## pkg/models/v1.11.0-rc.5 (2026-09-25)

### Features

- add an optional sign stage that writes each package's own version ([13b321c](https://github.com/yohimik/dispat/commit/13b321ccd6f60ccc7fc2f0b9721e9b311119a429)) (by yohimik, Claude Opus 5.5)
  A release can run a sign stage before the propagate (version) stage and the
  build. `autoSign` enables its native step, which writes the version the plan
  computed for each package into the package's own manifests (`manifests: root`
  by default, or `all` to reach a format such as Unity's
  ProjectSettings/ProjectSettings.asset), and `flow.sign`, `flow.beforeSign` and
  `flow.postSign` name its scripts and hooks. The stage is the package's first
  task: beforeAll runs before it, it waits for the providers the way the version
  stage does when it comes first, it shares the build budget, and it stays on the
  orchestrator when worker nodes are configured. A failure there is reported as
  the `sign` stage, logged as "auto-signing failed" for the native step, and
  reverted under revertOnFail.

  The sign stage owns the own version. Beside an enabled autoSign, autoVersion
  (or autoPropagate) writes dependency ranges and replace rules alone:
  writeVersion defaults to false, an explicit `writeVersion: true` is refused at
  load, and `dispat autoversion` writes the ranges only unless --write-version
  asks otherwise. W192 is reported by the stage that writes the version, and
  syncLock still runs after a change only the sign stage made.

  A package whose configuration names neither autoSign nor a sign entry has no
  sign stage: no task, no hooks, no events, and its release runs exactly as
  before. The plan digest carries the sign commands and the autoSign policy, so
  its schema is dispat-plan-digest/2.

- accept propagate as the version stage's name and autoPropagate as autoVersion's ([d0a281f](https://github.com/yohimik/dispat/commit/d0a281fb8a8356ee4a4357180b7befb595feb628)) (by yohimik, Claude Opus 5.5)
  The version stage is also the propagate stage: it propagates the versions a
  package takes from its providers into its files. The configuration accepts
  that name beside the existing one. `autoPropagate` is `autoVersion` with the
  same options, and `flow.propagate`, `flow.beforePropagate` and
  `flow.postPropagate` are `flow.version`, `flow.beforeVersion` and
  `flow.postVersion`.

  Each pair is one setting. A level stating either spelling replaces what a
  level above stated under the other, and one object stating both spellings of
  a pair is refused when the configuration loads, at the root, in a space entry,
  in a space folder's file and in every package layer. Messages about the block
  name the key the file wrote. The stage keeps its runtime name whichever key
  configured it: DISPAT_STAGE, DISPAT_FAILED_STAGE, the webhook fields and the
  log say `version`. A configuration that uses neither new key loads and runs
  exactly as before.

- reach workers through the repository being released by default ([b1674f1](https://github.com/yohimik/dispat/commit/b1674f109f588ae16997b711c3abc7341ee1ccac)) (by yohimik, Claude Opus 5.5)
  A worker link now needs only the node's name. A link with no endpoint, in
  execution.workers or as `--worker name` on release, run and status, reaches
  the remote the release takes its lock on, at the push URL Git resolves for
  it, which in a composed workspace is the entry repository's, and the worker
  names that repository as its own endpoint. A pool needs no mailbox
  repository of its own, and a snapshot sends only what the remote does not
  already hold. An endpoint a link states still names another mailbox. The
  push URL is held to the endpoint rules when a run that dispatches starts,
  before any lock: one that carries a credential is refused with E225, naming
  the link and the remote and never the credential, and a release checks it
  again at the destination its lock was taken on. `status --worker` resolves
  nothing. A `--worker` value that is neither a node name alone nor
  name=endpoint with both halves stated is a usage error and is never echoed.
  The configuration tests that refused a link with no endpoint now accept it.
  The docs describe the repository as the mailbox and what follows from it:
  whatever travels is readable by whoever can read the repository, and the
  host's branch and tag rules keep worker credentials away from release
  branches, release tags and the lock tag.

### Authors

- yohimik
- Claude Opus 5.5


## pkg/models/v1.11.0-rc.4 (2026-09-23)

### Features

- declare run outputs at the root ([0b71280](https://github.com/yohimik/dispat/commit/0b71280ff30e1ad35ffd36aa42d73bc7c0b2fa2b)) (by yohimik, Claude Opus 5.5)
  A sweep that runs one script across many packages on worker nodes leaves
  its results on those machines unless the script says where it writes.
  `runOutputs` maps a script name to the folders its tasks write, relative
  to the root of each package's repository, so a distributed sweep can carry
  them back to the machine it was started on. It is a root-only key, like
  `execution`, and script names match case-insensitively.

- declare where a package's build and publish may run ([1051b28](https://github.com/yohimik/dispat/commit/1051b2818876f43c4cb92c561f573c25cb2a52de)) (by yohimik, Claude Opus 5)
  Some work must never leave the machine that holds the trust: a build that
  signs its artefact, a publish that logs in. runOnly says so per package,
  as one value for both stages or as a [build, publish] pair.

- let isBuildWaitingPublish describe the relation as an object ([0287f99](https://github.com/yohimik/dispat/commit/0287f9981f1b311ce5fae8ef4f1f3fbefa0d9443)) (by yohimik, Claude Opus 5)
  The key answered one question with a boolean. A provider a consumer never
  reads during its build, and only deploys after, needs a second answer, so
  the key additionally accepts an object naming what the build waits for and
  whether a failed provider outranks a consumer reason of its own.

- let a webhook format name the sending node and the worker ([5c30f13](https://github.com/yohimik/dispat/commit/5c30f137c5792a0e41a24c86cfb626e0f3e86f83)) (by yohimik, Claude Opus 5)
  A release that runs on several machines is read from one endpoint, so a
  template may name the process that sent the event and the node it is about.

- declare a package's build outputs and platforms ([4ecda14](https://github.com/yohimik/dispat/commit/4ecda14d8e29a77196281223b62a5685a0c0d3eb)) (by yohimik, Claude Opus 5)
  A build product is normally ignored by Git, so a checkout says nothing about
  it and a machine that did not run the build cannot learn what to ask for.
  `buildOutputs` is how a package says what its build leaves behind: literal
  paths, relative to the package folder, slash-separated, with the ignored
  files included on purpose. `buildPlatforms` says which machines may run that
  build, in the os/arch spelling a node reports about itself.

  Both keys sit on every level that carries a space-shaped key and replace
  whole, like the alias and webhook lists beside them, so the nearest statement
  is the whole statement and an explicit empty list is how a level opts out.

- declare execution roles, capacity and worker links ([25d8f9b](https://github.com/yohimik/dispat/commit/25d8f9b1064556f43f91986095fbed1504ae628f)) (by yohimik, Claude Opus 5)
  The `execution` object is the node-startup half of CCME section 28: which role
  a node plays, how much work it accepts, where its own mailbox is, and which
  worker nodes an orchestrator may delegate to. It is a pointer on File so that
  an absent key stays absent, and every accessor is nil-safe, which is what
  keeps a configuration that never heard of worker nodes on exactly the path it
  was already on.

- accept a versioning group's sharing axes ([3d65177](https://github.com/yohimik/dispat/commit/3d65177421bbbb31b329df714afb87935b9e1020)) (by yohimik)
  A versionGroups entry's `versioning` key now reads an object naming the
  three axes of a group's rule, `semver`, `counter` and `channels`, beside the
  mode it has always taken. Both shapes reach the same three values through
  one normaliser, and a group that states a mode is written back as one.

### Fixes

- say that an unstated isBlocking is false under a none relation ([5cca67c](https://github.com/yohimik/dispat/commit/5cca67c365b4340900339ed712d2b2a2a2ed8df1)) (by yohimik, Claude Opus 5)
  The doc comment still described the default the key carried before a
  `none` provider stopped skipping a consumer with work of its own, which
  is the opposite of what IsProviderBlocking answers.

- say what commit.force does to a release tag ([cc394c5](https://github.com/yohimik/dispat/commit/cc394c545a1b999cb6ded7d6c06cae407e358293)) (by yohimik, Claude Opus 5)
  The comment promised that a release tag sitting at another commit is left
  alone, which was true of this repository's tags and not of the remote's. It
  now says what the setting is: permission not to fail on a ref that is already
  there, on either side, and never permission to replace a published record.

- report a versioning object's key collisions in a fixed order ([a1bb8d2](https://github.com/yohimik/dispat/commit/a1bb8d23fc008ff63a9ebe916949f97b8e65839d)) (by yohimik, Claude Opus 5)
  The object form read its keys straight off the map, so an entry with more
  than one thing wrong with it could report a different one first on each run,
  and a pair of spellings of one axis could be named in either order. The
  generic decoder sorts its keys for exactly this reason; this one now does
  too.

- write the versioning-group comments in the repository's prose ([e1b83ab](https://github.com/yohimik/dispat/commit/e1b83ab6e4235ae18e5992c2fb20f05345385c84)) (by yohimik, Claude Opus 5)

### Authors

- yohimik
- Claude Opus 5.5


## pkg/models/v1.11.0-rc.3 (2026-09-20)

No changes: a version bump to keep the versioning group on one major and minor version.


## pkg/models/v1.11.0-rc.2 (2026-09-20)

### Fixes

- derive linked releases from repository topology ([35664e1](https://github.com/yohimik/dispat/commit/35664e1685e703c347233421f9faefdba8b1622a)) (by yohimik)
  Remove saga selectors and infer linked ownership from repository identity.
  Let compute choose minimal or star links while preserving existing edges.
  Reject cycles, invalid identities and incompatible topology, exclude disabled
  peers, and resolve link paths relative to the owning repository.

  Include integration regressions for topology, repair failures and exclusions.

### Authors

- yohimik


## pkg/models/v1.11.0-rc.0 (2026-09-15)

### Features

- describe polyrepo configuration and external dependencies ([d5c2ea1](https://github.com/yohimik/dispat/commit/d5c2ea1f85f463adfdd5626902e27381f8018220)) (by yohimik)
  Add opt-in composition, repository commit overrides and explicit history
  baseline tuples. Preserve optional external dependency annotations in
  configuration serialization.

### Authors

- yohimik


## pkg/models/v1.10.0 (2026-09-09)

No changes: a version bump to keep the versioning group on one major and minor version.


## pkg/models/v1.9.0 (2026-09-09)

No changes: a version bump to keep the versioning group on one major and minor version.


## pkg/models/v1.8.0 (2026-09-05)

### Fixes

- preserve configuration types (corrects 3e8b58492eea#1) ([f17f6ef](https://github.com/yohimik/dispat/commit/f17f6ef0d490abb150bf456ebb57a266ddcaece9)) (by yohimik)

### Dependencies

- [ccme](https://github.com/yohimik/dispat/releases/tag/pkg/ccme/v2.0.0): 1.0.0 -> 2.0.0

### Authors

- yohimik


## pkg/models/v1.7.0 (2026-09-02)

No changes: a version bump to keep the versioning group on one major and minor version.


## pkg/models/v1.6.0 (2026-08-31)

No changes: a version bump to keep the versioning group on one major and minor version.


## pkg/models/v1.5.0 (2026-08-31)

### Features

- sections, commit refs and record link fields ([267f1e3](https://github.com/yohimik/dispat/commit/267f1e3c5b9a9b7d5c735327b4b0c10cb73edb6f)) (by yohimik, Claude Fable 5)
  The record models gain the four options an entry needs to say more than it
  could: `sections`, which states the whole render order of an entry and the
  custom sections in it; `commitRefs`, which names the commit behind an entry
  line; `dependencyLink`, which points a dependency line at the release it moved
  to; and `noChangesText`, for the sentence an entry with nothing to group
  carries. The changelog file gains `entrySpacing`, the blank-line count between
  one entry and the next, with EntrySpacingOrDefault and the Int helper beside
  it for the tri-state pointer the other options already use.

  Every default is the behaviour that was already there, so a configuration
  saying none of this records exactly what it recorded before. SectionConfig
  carries both shapes a list element comes in, a built-in named by key and a
  custom section claiming commit types, told apart by whether types are stated.

### Fixes

- record rendering hardened after review ([24cf9b8](https://github.com/yohimik/dispat/commit/24cf9b83f7c7146227c013c705877fe737d118e4)) (by yohimik, Claude Fable 5)
  A review pass over the new record features closed what it found. An entry
  whose file title renders empty for the release keeps the file's own head
  instead of writing above it, and a preamble containing a fenced example is
  split after the fence rather than inside it. An auto link declines when the
  step environment aligned the updates without their tags, when the resolved
  API URL points outside github.com, and when the repository pair is only half
  configured; the half pair is no longer completed from the environment, and
  the completion itself moved from the renderer to the recorders, so rendering
  no longer reads the process environment at all. A record link inherited from
  a broader layer can be declined with the value off. A no-changes text that
  expands to nothing falls back to the built-in line and says so as W241, and
  one carrying a thematic break on any line is refused at load. The auto base
  is derived once per entry rather than once per line.

### Authors

- yohimik
- Claude Fable 5


## pkg/models/v1.4.0 (2026-08-30)

### Features

- github draft config option
github.draft creates every GitHub release as a draft, so a human reads
the rendered notes before the release goes out. It is a tri-state
boolean defaulting to false and overridable through the whole layering
(root, space, space file, package) exactly like github.allPackages: a
repository can hold every release back while one package publishes
straight away, or the other way round.

A draft carries no tag ref until it is published, so nothing that looks
a release up by its tag sees it meanwhile.

The resolved GitHubSpec carries the flag and its Key() encodes it:
packages sharing a key share one releaser, so a draft setting left out
of the key would leak one package's policy onto a sibling.

## pkg/models/v1.3.0 (2026-08-28)

### Features

- authors in release records
New entry-format `authors` object, shared by `changelog` and `github` and
riding the full configuration ladder, attributes a release record to the
people who wrote it. The identity is git's own, the commit author plus its
Co-authored-by trailers, so no forge is asked and the attribution costs no
API call. Placement is off by default and can be an inline "(by ...)" suffix
per entry line, a section of its own, or both; authors render as full names
or as usernames; the section counts either the commits behind the entry's
own lines or every commit in the window, which is what reaches work that
carried no release record; and include/exclude globs filter the list. All six
keys have flags on `dispat changelog` and `dispat github`, and all six join
the GitHub releaser key so that two packages configured differently cannot
share one releaser and one another's bodies. The DISPAT_* script variables
stay description-only by contract.

`dispat release` now takes the release lock unconditionally, then verifies
the remote, then plans. The `--require-release` pre-plan exception is gone:
whether there is work to do is not known until after planning, and planning
is the thing the lock exists to serialise, so an empty run round-trips the
lock and still exits 3. `dispat status --require-release` remains the
lock-free probe a CI gate should call. The behind-remote check moves ahead of
the plan for the same reason it exists, since a plan built on a stale
checkout recomputes versions somebody else has already published.

## pkg/models/v1.2.0 (2026-08-27)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.1.0 (2026-08-20)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0 (2026-08-16)

### Breaking Changes

- commit to the 1.0 interfaces

- drop the dependency edge array form

- restore the 1.0 rc train


### Features

- the public configuration model is stable

- finalize the workspace for 1.0.0

- the dispat configuration schema as a Go module

- accept a list of space paths

- add versioning none mode

- choose the channels lines and records reach

- resolve $ref in config files

- array of scripts, require release

- an updateCheck option

- a package src path that narrows change detection

- prerelease opt-out for changelog and github records

- fixedMajor and fixedMajorMinor versioning modes

- space file model and .dispatignore over config names

- declare manifest names per package

- changelog, commit and autoversion commands

- run consumers

- package add

- per-package overrides, version groups, dispatignore

- shared manifest module, package readmes

- compute auto version

- export

- versioning modes, run command, script outputs, parser config, public models


### Fixes

- exercise the release pipeline across every package

- nested dependencies update againx2

- nested dependencies update again

- nested dependencies update

- dependencies update

- carry the license in every module

- autoversion and compute correctness

- ccme and models API freeze

- graceful shutdown, ancestry cache, scheduler guard

- 1.0.0 blockers


### Dependencies

- ccme: 1.0.0-rc.10 -> 1.0.0

## pkg/models/v1.0.0-rc.19 (2026-08-16)

### Features

- the public configuration model is stable


### Dependencies

- ccme: 1.0.0-rc.9 -> 1.0.0-rc.10

## pkg/models/v1.0.0-rc.18 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.17 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.16 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.15 (2026-08-16)

### Dependencies

- ccme: 1.0.0-rc.8 -> 1.0.0-rc.9

## pkg/models/v1.0.0-rc.14 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.13 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.12 (2026-08-16)

### Fixes

- exercise the release pipeline across every package


### Dependencies

- ccme: 1.0.0-rc.6 -> 1.0.0-rc.7

## pkg/models/v1.0.0-rc.11 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.10 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.9 (2026-08-16)

### Fixes

- nested dependencies update againx2


### Dependencies

- ccme: 1.0.0-rc.5 -> 1.0.0-rc.6

## pkg/models/v1.0.0-rc.8 (2026-08-16)

No changes: a version bump to keep the versioning group on one major and minor version.

## pkg/models/v1.0.0-rc.7 (2026-08-16)

### Dependencies

- ccme: 1.0.0-rc.4 -> 1.0.0-rc.5

## pkg/models/v1.0.0-rc.6 (2026-08-16)

### Fixes

- nested dependencies update again

- nested dependencies update


### Dependencies

- ccme: 1.0.0-rc.3 -> 1.0.0-rc.4

## pkg/models/v1.0.0-rc.5 (2026-08-16)

### Fixes

- dependencies update


### Dependencies

- ccme: 1.0.0-rc.2 -> 1.0.0-rc.3

## pkg/models/v1.0.0-rc.4 (2026-08-16)

### Breaking Changes

- commit to the 1.0 interfaces


### Features

- the dispat configuration schema as a Go module


### Fixes

- carry the license in every module


### Dependencies

- ccme: 1.0.0-rc.1 -> 1.0.0-rc.2

## pkg/models/v1.0.0-rc.1 (2026-08-09)

### Features

- changelog, commit and autoversion commands


## pkg/models/v1.0.0-rc.0 (2026-08-09)

### Breaking Changes

- initial release

