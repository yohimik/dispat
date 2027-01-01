# Changelog

## specs/agent-guide/v1.11.0-rc.14 (2027-01-01)

### Fixes

- say that go mod tidy ignores go.work in the agent guide ([996f7ca](https://github.com/yohimik/dispat/commit/996f7ca373f57c3dd022fa8ca94f832bb3d4a86e)) (by yohimik, Claude Opus 5.5)
  The guide told agents to run go mod tidy with GOWORK=off, which has no
  effect because tidy ignores go.work. Say so, and state both test
  options: a workspace builds against the checkout, GOWORK=off against
  the published versions a module requires.

### Authors

- yohimik
- Claude Opus 5.5


## specs/agent-guide/v1.11.0-rc.13 (2026-12-29)

### Fixes

- clarify release ordering in the agent guide ([06387c2](https://github.com/yohimik/dispat/commit/06387c2b85ee09059bd74184c95f153d56e1fa04)) (by yohimik, GPT-6.2 Sol)
  The guide treated two build wait settings alike and omitted the Go
  tag publication path. Explain the distinct build timing and the
  publication requirements for consumers that fetch during a release.

- tell agents to commit configuration changes as chore ([6137349](https://github.com/yohimik/dispat/commit/6137349450355d5289673714cca59526e6398fb3)) (by yohimik, Claude Fable 5.2)
  An agent working from the guide split a large dispat configuration by
  ownership and committed it as fix(*). The wildcard scope addresses every
  package, so a commit that only moved configuration asked for a release
  of the whole workspace.

  The guide now has a working rule and a section for it: a change to
  dispat configuration, such as splitting a file by ownership or moving
  settings between files, is committed as chore and must leave every
  package's version where it was. The section says why fix(*) and an
  unscoped fix or feat are wrong for it, and asks for the plan to be
  compared before and after the commit.

### Authors

- yohimik
- GPT-6.2 Sol
- Claude Fable 5.2


## specs/agent-guide/v1.11.0-rc.12 (2026-12-28)

### Fixes

- tell agents to use dispat run, for, if and exec instead of helpers ([a45918a](https://github.com/yohimik/dispat/commit/a45918a76c5b28170096d1cd523e55c207218f3d)) (by yohimik, Claude Fable 5.2)
  Agents working from the guide kept writing TypeScript and JavaScript
  helpers for work dispat does itself: discovering the packages, finding
  the changed ones, looping over them, and checking an environment
  variable or a file. Such a helper has to rediscover the packages, the
  release window and the configuration ladder, and drifts from them.

  The guide now has a working rule against adding a separate tool, helper
  or CI action for that plumbing, and a section with a table from each
  need to the command that covers it: dispat for with a package, space,
  group, changed or unchanged source, dispat run and dispat exec for
  declared scripts, dispat if for environment, file and change
  conditions, dispat status --require-release and for --require-items
  for an empty result. The advice to move a long script into the
  project's own language now says that it covers the project's own work
  only, not that plumbing.

- use choreographer for execution roles in the guides ([2fb441e](https://github.com/yohimik/dispat/commit/2fb441e23f356db5cb125249a091a82bccf28360)) (by yohimik, GPT-6, Claude Fable 5.2)
  Use choreographer for nodes that serve delegated work and orchestrator
  for the node that starts the run. Use execution node when either role
  can act. Explain publication, placement, admission and return-channel
  requirements. Preserve existing links and executable examples.

- name W334 among the fleet warnings in the agent guide ([e278800](https://github.com/yohimik/dispat/commit/e278800e06c131a31ecf17f62a7b65b4cde9af09)) (by yohimik, Claude Opus 5.5)
  The agent guide listed W332 and W333 as the fleet warnings that do not
  stop a run and that dispat compute repairs. W334, a roster member no
  link from the entry reaches, belongs to the same group, so the guide
  now names it too.

- tell agents how a clone of a linked fleet composes ([62715f6](https://github.com/yohimik/dispat/commit/62715f651114341af7a094c98f6212c614d385f6)) (by yohimik, Claude Opus 5.5)
  The agent guide now says that `dispat compute --init` initializes every link
  of a fresh clone at the branch tip a release compares, that the E330 remedy
  names it too, and that a stale linked checkout makes `status` print no plan
  and exit 1 after reading the remotes of the peers that push.

- name the default compute topology chain in the agent guide ([0c64f19](https://github.com/yohimik/dispat/commit/0c64f1992ca1c91c868f9d559927257d222f14b3)) (by yohimik, Claude Opus 5.5)
  The guide now says `dispat compute --topology chain` is the default, how
  it joins the fleet, and that the release-candidate spelling `minimal` is
  refused with a pointer to `chain`.

### Authors

- yohimik
- Claude Fable 5.2
- GPT-6


## specs/agent-guide/v1.11.0-rc.11 (2026-12-21)

### Fixes

- say that openMarket pays unpinned miners as bonded jobs ([39450c0](https://github.com/yohimik/dispat/commit/39450c0e15cf7e5f7c43ee0b16ebe5b164833dca)) (by yohimik, Claude Opus 5.5)
  The agent guide still said that openMarket stays refused until the
  bonded marketplace mode exists. This release candidate ships that mode
  enabled (isBondedModeReleased is true): pinned miners stay the default,
  and openMarket: true runs paid work for unpinned miners as bonded jobs
  with stake, a challenge window and a jury. The guide now says so, with
  the visibility, quorum and run-budget conditions configuration loading
  enforces.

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

- mine release stages only on pinned miners or under a quorum ([dfdcfd6](https://github.com/yohimik/dispat/commit/dfdcfd6594160d5276c407a1187b5f5db157dda7)) (by yohimik, Claude Opus 5.5)
  With decentralized.releases on, visibility public, no minerKeys and
  single verification, any wallet with a proposal signature and the
  minimum score could take a release stage, and the first node installed
  that one anonymous miner's declared outputs and then published them.
  The output-less restriction did not cover it because a release stage
  declares its outputs.

  Configuration loading now refuses release mining unless the project
  pins its miners (private visibility with minerKeys) or asks for a
  verification quorum of at least two matching results, and the first
  node refuses a mined release stage on a public pool with fewer than two
  matches. mining.md, the agent guide and the contract README say so.

- bring the experiments page and guides in line with this release ([bc49994](https://github.com/yohimik/dispat/commit/bc49994ed8b1f07ea5863aa636b27b5ea01cbc4d)) (by yohimik, Claude Opus 5.5)
  The experiments page and the harness README said the timing consumers wait
  for core's record and that their records show `publish`; with speculative
  version frames those consumers version and build after core's build and
  the records show `build`, so the "Lk as the records ran" column reads
  `same` and only older records show the longer chain. The owner's runs
  put the release span at 1.90 to 1.60 s (six) and 7.18 to 5.78 s (wide).
  Both described the two-valued first build start as a defect being fixed;
  it is fixed on this branch, so they now say what older campaigns show and
  why every repetition is still kept. The page's deferred-build paragraph
  described a gate and a W194 the dispat protocol never has: there the
  refused upload is E228, the lock stays and cli neither versions nor
  builds, as the README and the protocol's assertions say.

  distributed-execution.md now states the 3 s start-up window at the 250 ms
  poll; the --log-format and logFormat references state the sub-second
  RFC 3339 `time` field. The agent guide's hybrid sentence now says a hybrid
  sweep runs as compilation (cli/run.md, bindHybridTaskPolicy over a sweep
  with no first-only task), and the guide gains what an agent needs about
  version frames over a planned provider version, the {build: publish}
  remedy, and execution.overlapPublications.

- document that one release compiles, joins and retires a run ([23bc94e](https://github.com/yohimik/dispat/commit/23bc94ed79c7ee58d6316c65b44769cec19a9691)) (by yohimik, Claude Opus 5.5)
  Speculative version frames change the signed graph digest of every plan
  with a speculative pair. A choreographer on the previous release refuses
  such a run ("peer task graph differs from the signed run"), and a newer
  binary refuses to retire a sealed run the previous one left ("retained
  release cannot be independently replanned"), because retirement recomputes
  the plan and the graph and compares digests. The same boundary holds for
  the signed overlapPublications input and for a new bootstrap protocol.

  The distributed-execution page gains "One release per run": every node on
  the same release, upgrade between runs, and retire a sealed run with the
  release that started it (before upgrading, or after reinstalling it with
  self-update --release). The recovery page and the agent guide's distributed
  section point to it.

  A unit test shows the digest moves only for a plan with a speculative pair:
  the previous release's waiting graph, reproduced by nesting a package in
  the consumer's folder, digests differently, and an own-cause consumer's
  graph does not. The refusal at the reconcile boundary is the existing
  recomputePeerReleasePlan test; no retained sealed run was staged.

- document overlapping publication commands and the E234 diagnostic ([6b91984](https://github.com/yohimik/dispat/commit/6b919843ee54c12742bdd28cd6986e7e706fa4a7)) (by yohimik, Claude Opus 5.5)
  The configuration reference describes execution.overlapPublications: what
  may overlap, what stays one at a time (output installation, the login,
  beforePublish and postPublish, every record), what bounds the overlap (the
  publish budget and the orchestrator's concurrency, so nothing overlaps at
  the default capacity of 1), what a publish command must not do while it is
  on, what the revalidation after an overlapped command can and cannot
  detect, and why it is off by default. Distributed execution, the
  Kubernetes example, the architecture page and the agent guide's fleet
  paragraph state the order with the setting, and the diagnostics table
  gains E234. The releasing and recovery reference states no distributed
  publication order and is unchanged.

- clarify miner isolation, output verification and placement limits ([5375e56](https://github.com/yohimik/dispat/commit/5375e56a947c23650241bc112dc2065fe16ecbed)) (by yohimik, OpenAI GPT-6)

- document runtime migration, miner setup and Sonic settlement ([5b95a30](https://github.com/yohimik/dispat/commit/5b95a30eadd3f612cc5aaee93d0537b2c9512a44)) (by yohimik, OpenAI GPT-6)

### Authors

- yohimik
- Claude Opus 5.5
- OpenAI GPT-6


## specs/agent-guide/v1.11.0-rc.10 (2026-12-15)

### Fixes

- require direct instructions for CI setup changes ([7bee840](https://github.com/yohimik/dispat/commit/7bee84063815ad0e0018cfb9fccb5214ab3b1612)) (by yohimik)

- require captured distributed configuration ([0bcb6ca](https://github.com/yohimik/dispat/commit/0bcb6ca67c5cdce064f7f0f2bf5ce719acf0d6c4)) (by yohimik)
  Document the complete package, space and transitive reference closure needed by distributed planning, and preserve exact configuration selection in the signed policy identity.

  Give the guide its own release contribution for the current choreographer, hybrid ownership and attempt-limit guidance introduced by b766cab6, without rewriting the integrated specification commits.

### Authors

- yohimik


## specs/agent-guide/v1.11.0-rc.9 (2026-10-28)

### Fixes

- explain independent task planning and safe retry limits ([5552fc8](https://github.com/yohimik/dispat/commit/5552fc8bdd38265f74e797605976809bcb9cc41b)) (by yohimik)

### Authors

- yohimik


## specs/agent-guide/v1.11.0-rc.8 (2026-10-27)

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

- initialize worker task branches before execution ([def8e7d](https://github.com/yohimik/dispat/commit/def8e7d41914e266d474b04c43de31e07be5d0a4)) (by yohimik, Codex)
  Reserve every eligible task attempt and bounded worker notice slots before
  starting package frames. Activate ready work with atomic leased updates,
  carry exact input commits with assignments, and keep publication on the
  orchestrator. Workers verify and execute assignments without replanning.

  Cover cancellation, uncertain pushes, carrier integrity and large fan-in.
  Document the node-player execution game and prove its scoped equilibrium
  and span optimum without claiming a unique algorithm or equilibrium.

- execute configured stages with explicit dependency ordering ([1bf38e3](https://github.com/yohimik/dispat/commit/1bf38e3ab10c7f3f8ba6204033fbde8f4749066b)) (by yohimik, Codex)
  Compile configured stage placement and selected provider outcomes before
  dispatch, rejecting task cycles before effects. Carry verified predecessor
  outputs between local and worker stages from pinned source inputs, including
  idempotent preparation and providers that do not release.

  Preserve durable publication receipts and suppress stages after a failed
  required record. Document configuration inheritance, concurrency premises
  and the boundary between declared dependencies and arbitrary script reads.

- let a record command exit 0 when its record fails ([0e1ce95](https://github.com/yohimik/dispat/commit/0e1ce95aed15a6d79b2376902eae869063a56f2b)) (by yohimik, Claude Opus 5.5)
  `dispat changelog` and `dispat github` take --ignore-errors, on by default.
  A changelog entry or GitHub release that cannot be written is still logged
  at error level under E222, and the sweep now closes with a warning naming
  every package left failed or skipped, but the command exits 0. A publish
  stage that runs `dispat github` after `dispat commit --tag --push` therefore
  no longer reports a published package as failed and skips its consumers, as
  release run 40177824466 did. --ignore-errors=false restores exit 1.

  Only package failures are forgiven: a refused flag, selection or plan and an
  interrupted sweep still fail. `dispat commit` is unchanged and refuses the
  flag, because a tag it cannot create or push must keep failing the leg.

  The github and changelog pages, the recovery guide and the agent skill
  describe the new exit, and the failure-path tests that pin exit 1 now pass
  --ignore-errors=false.

- preview a past release's notes with --version ([7742b0c](https://github.com/yohimik/dispat/commit/7742b0c42e0bcb0ea522566f889a9ed56a7cd291)) (by yohimik, Claude Opus 5.5)
  dispat preview --version renders the changelog entry and GitHub release
  body a released version wrote, planned again at its tag's commit with the
  release, every later release of the package and the other release tags on
  that commit left out of the inventory. The value is a version of the
  selected package, its full tag or alias, or latest, which the bare flag
  means. Elsewhere --version still prints the dispat version.

### Fixes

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
- Claude Opus 5.5


## specs/agent-guide/v1.11.0-rc.7 (2026-10-24)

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

### Fixes

- tie the solo-package scope rule to the configured src ([f62620e](https://github.com/yohimik/dispat/commit/f62620eccfb7e68467c59b8b1f3eba5e3445af5f)) (by yohimik, Claude Opus 5.5)
  The rule now says which commits it covers: in a repository with one
  configured package, a commit whose release intent is the package's
  `src` (the whole folder when unset, minus `ignore`) carries no scope,
  because those files already select the package. A change outside `src`
  stays inert as intended and is not scoped to force a release; the
  package is named only when it must release with nothing changed in
  `src`, as an empty Release-As commit does.

- treat the publish stage as irreversible and check it after publish ([a60fa08](https://github.com/yohimik/dispat/commit/a60fa085ec0c11459d720e339b4d49a3ff1ee13c)) (by yohimik, Claude Opus 5.5)
  The agent skill now states as a working rule that a publication is never
  taken back and an immutable version cannot be replaced by a retry. It
  also explains that a registry can accept an upload before the version
  can be read back, as npm does, so a lookup made right after the upload
  can fail for a version that shipped. Every check of the published result
  belongs in flow.postPublish with a bounded retry; a postPublish failure
  only warns and is never answered by republishing.

- keep scripts short and inside the dispat configuration ([a07d32b](https://github.com/yohimik/dispat/commit/a07d32b9f6040dbf16b69578a2f55ef838de427b)) (by yohimik, Claude Opus 5.5)
  The agent skill now asks for a repository's scripts to live in the
  configuration's `scripts` map, short and readable, and to be triggered
  with `dispat run` or `dispat exec`. A shell file is kept for work that
  runs before dispat is installed, and longer logic moves into the
  project's own language.

  A new section lists the ways to install dispat, pinned in CI, and has
  dispat install Aqua so that Aqua installs a pipeline's pinned,
  checksummed tools from a configuration script. The reference map links
  the install pages.

- never scope a commit in a repository with one package ([1189d7b](https://github.com/yohimik/dispat/commit/1189d7b5dce933f5be8410fcf5ede79558e2f448)) (by yohimik, Claude Opus 5.5)
  The agent skill now states the rule beside the shared-record guidance:
  where exactly one package is configured, a commit changing its files
  carries no scope, because file ownership already selects the package.
  The breaking marker and the inline directives work unscoped. A commit
  owning no files, an empty one included, derives no package and stays
  inert unscoped (W131), so it still names the package, as a Release-As
  pin does. The intent table gains the solo-repository row.

- name the agent guide the AI agent skill (agent work guide) ([07ed726](https://github.com/yohimik/dispat/commit/07ed726f4c2bd757c01f24477a859d8a7f5fc253)) (by yohimik, Claude Opus 5.5)
  The guide is the skill an AI agent follows to inspect, test, release and
  recover a dispat repository. Its title, the READMEs, CONTRIBUTING, the
  CLI reference page, the requirement matrix and `dispat --help` now give
  it that full name at their first mention, and the agent skill after it.

### Authors

- yohimik
- Claude Opus 5.5


## specs/agent-guide/v1.11.0-rc.6 (2026-09-25)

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

- let a worker find its mailbox from the repository it runs in ([fdb7133](https://github.com/yohimik/dispat/commit/fdb7133b9cf0b54749484e1177ce6e55e0bec6c5)) (by yohimik, Claude Opus 5.5)
  `dispat worker` no longer requires `execution.endpoint`. A worker started in
  a checkout of the repository being released, with none stated, reads its
  work from that checkout's release remote, `commit.remote` or `origin`, at the
  push URL Git resolves for it, which is where an orchestrator's link with no
  endpoint sends the work. A pool that coordinates through the repository
  itself then names its mailbox nowhere.

  The resolution is strict. A folder that is not a Git repository, a remote
  that is not configured or pushes to more than one URL, and a push URL that
  carries a credential or cannot be a mailbox are refused with E225 before the
  worker opens its state folder, naming both remedies: state
  `execution.endpoint`, or start the worker in a checkout of that repository.
  The push URL is held to the rules of an endpoint by the same check an
  orchestrator's link is held to.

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

### Fixes

- let a restarted worker reclaim a state folder its own process id names ([46fdded](https://github.com/yohimik/dispat/commit/46fdded74b62bbf7f9cb313f897c47979246ee10)) (by yohimik, Claude Opus 5.5)
  A worker restarted in a container is process 1 every time, so the
  `worker.lock` its crashed predecessor left names the restarted process
  itself. The lock read that id as a live owner, since the process asking is
  running, and every restart was refused with E225 until somebody deleted the
  file, although the documentation promises that a crashed worker restarts
  without that. A process has not written its claim when it reads the lock, so
  its own id there can only be an earlier process's, and the folder is now
  taken over as from any process that is gone.

  The state tests that stood in for a second live process with the test's own
  id now use the process that started the test, which is alive and is another
  process.

- record completed releases when an interrupt reaches the closing phase ([b19c0a7](https://github.com/yohimik/dispat/commit/b19c0a70fb4feb7490cfc847cf0db9c66e153b5d)) (by yohimik, Claude Opus 5.5)
  An interrupt that arrived after the packages published, during postAll or
  the finalize phase, reached the release commit, the tags and the push: the
  run decided once, at the start of its closing phase, whether it had been
  interrupted, and ran the records on its own live context when it had not.
  A Ctrl-C during postAll, a commit hook or the release push therefore left
  published packages with no release commit, no tag and no push, which the
  next run releases again.

  The records now run on a context of their own that the run's cancellation
  never reaches and that gets five minutes from the moment the run is
  interrupted; an uninterrupted run is not bounded by it. The operator's hooks
  stay on the live run, in finalize exactly as in a fleet's source records: a
  hook running when the interrupt arrives is stopped and no later hook starts,
  while the commit, the tags and the push go on. Whether the run was
  interrupted is read once the records and the lock cleanup are done, so the
  closing webhook says interrupted whenever the interrupt came. The record
  written after each publish is bounded by the same five minutes, so a remote
  that stops answering cannot hold the run and its lock for good.

- correct when execution refusals happen and who sends stage events ([81af8bd](https://github.com/yohimik/dispat/commit/81af8bdd7e4d67cb5b7380b2ad0aa752c28c04ca)) (by yohimik, Claude Opus 5.5)
  The distributed execution page still described an ownership answer cached for
  five seconds and a single failed lock read counted as a loss; it now says the
  lock is read before the first probe, every assignment and every publication,
  local or delegated, and that a failed read is bounded and retried before the
  run stops. Several pages and the E225 comment said every E225 refusal happens
  before any lock, plan or command, which is wrong for a node that fails
  preflight, an unsatisfiable buildPlatforms and a stage pinned to a worker with
  no worker links: those are refused once the plan is fixed, before any hook or
  stage, and a release gives its locks back. The page said a delegated stage
  raises its events from the worker; the orchestrator raises them and names the
  node in `worker`, and only a `dispat trigger` inside a delegated script is
  sent from the worker. The webhook page now lists the `role`, `node` and
  `worker` format tokens and says what the three fields carry.

- own a worker state folder by its process id file again ([ae3c294](https://github.com/yohimik/dispat/commit/ae3c2942ef5224fa105c3aeee332125ab0a6a7ee)) (by yohimik, Claude Opus 5.5)
  dispat worker takes no operating-system lock on worker.lock any more. The
  file holds the serving process's id, as it did before rc.5: a worker that
  finds a live id refuses with E225, a worker that finds the id of a process
  that is gone renames the lock aside, checks what it renamed and claims the
  folder, and a normal stop removes the lock. Two changes close the window in
  which workers started together could each finish a takeover they read as a
  win. Every claim settles for one second and is trusted only if worker.lock
  still names its process; any other claimant is refused with the E225 it
  would have met a moment later. A serving worker also reads worker.lock again
  before it claims each assignment, and when another process's id is written
  there it leaves the assignment for that process, stops through its ordinary
  exit path (reason disowned) and exits non-zero with E225. Release removes the
  lock only while it names the releasing process. The answered-work retention
  of 48 hours, pruning on write and complete writes stay as they are, and
  oversized lock content is still refused.

  Output staging no longer probes device identity. An admitted set is staged in
  the checkout's private Git directory; when the final rename into the checkout
  fails, as it does for a linked worktree whose Git directory is on another
  filesystem, the set is staged again in the hidden folder beside the outermost
  checkout and renamed from there, and a second failure is reported as before.
  No build-tagged files remain in the execution package for either.

  Tests: the PID-file takeover tests are restored, with new tests for the
  settle, the per-claim check and the owner-only release; the kernel-lock inode
  test is removed. The concurrent stale-claim integration test keeps "exactly
  one serves" without its inode assertion, and a new integration test proves a
  serving worker stops once another process's id is in its lock. Staging is
  tested with a scripted rename failure and, where a second filesystem exists,
  across a real mount boundary.

- serialise Git transactions without operating-system locks ([25d0223](https://github.com/yohimik/dispat/commit/25d0223717e73ff6f09ff34e5e5a567e9525203b)) (by yohimik, Claude Opus 5.5)
  dispat takes no file lock in the Git common directory any more, so no
  dispat-mutation.lock file is created and nothing depends on how Windows or
  macOS implement byte-range locks. Native Git transactions (release commits,
  tags, pushes, control checkpoints, fleet-link settlements, snapshot checks
  and fleet lock bookkeeping) are serialised per repository within one process
  by an in-process lock keyed by the canonical Git common directory: several
  repositories are taken in sorted order, linked worktrees of one repository
  once, a waiter stops when its context ends, and a release is given back once
  in reverse order. Other processes are not excluded: Git's own index and ref
  lock files refuse a conflicting writer, every transaction re-proves the
  revision it records before it writes, and releases are serialised by the
  remote release lock.

  A nested dispat command that validates an inherited live pin no longer
  queues behind the outer release. It reads the pin, the source HEAD and the
  pin again, and accepts only a HEAD that two agreeing reads admit, reading
  again up to ten times a quarter of a second apart before the existing E330
  refusal. An interrupt ends that wait.

  The cross-process gitx test is replaced by in-process tests: one repository
  serialises, linked worktrees share one lock, opposite orders never deadlock,
  a cancelled waiter takes nothing, and release is idempotent. Tests that
  damaged the lock file are re-aimed at the Git-level checks that now carry
  their claims: a failing common-directory lookup before planning, a source
  commit after publication, a control commit before the checkpoint, a source
  commit between the release commit and its tag, and a source remote that
  refuses to give back its release lock. The composition interrupt test now
  interrupts the stable pin read. TestComposeWorkspaceRejectsUnpinnedSource
  expects two pin reads, which the documented stable read requires.

- refuse a provider release that would hide its consumer's debt ([bed0508](https://github.com/yohimik/dispat/commit/bed0508bda6d397c81638b4bfb25509f49a811b0)) (by yohimik, Claude Opus 5.5)
  Two releases on one commit cannot be ordered afterwards. When a consumer
  released a change of its own on the commit where its provider failed,
  releasing the provider alone on that same commit would tag both there: the
  consumer would read as served, and no later plan could find what it is still
  owed. Such a release is now refused with E201 before any hook, build or
  publish. The error names the consumer, the provider and the commit, and both
  remedies: release the consumer in the same run (--package <provider>,<consumer>),
  or commit first and release the provider alone, after which the next run
  catches the consumer up. `dispat status` shows the same error and exits 0. In
  commit mode the refusal is conservative, because a run cannot know before it
  publishes whether its release commit will be empty.

  When a run releases the provider and then the consumer on that commit and the
  consumer fails, the run now ends with a critical E201 naming the one remedy
  left: an empty commit `release(<consumer>)` with the footer
  `Release-As: <version>`, the version the run planned for the consumer.

  A run whose stages run on worker nodes refuses and picks a consumer up exactly
  as a local run does. The deferred release experiment commits before releasing
  its provider alone, as the refusal asks.

- keep each linked peer's version groups in its own repository ([bb0d049](https://github.com/yohimik/dispat/commit/bb0d0491fe4810f7835c066e5547eed1761088f1)) (by yohimik, Claude Opus 5.5)
  Linked peers of an identity-linked fleet shared one case-insensitive
  version-group namespace. Two peers with a fixed space called libs, one at
  3.4.0 and the other at 1.2.0, became one group, so the second peer's
  packages jumped to 3.4.x with "No changes: a version bump to keep the
  versioning group on one version", and two peers stating different
  policies for one group name refused every fleet command. Each peer is an
  ordinary repository-local root (CCME §27.3, §27.11): the groups it
  declares and the implicit groups of its shared spaces belong to it, a
  same-named group in another peer releases on its own version, and an
  unqualified --group still selects the matching group of every peer.

  A versionGroup is checked against the peer's own configuration when it
  loads, so a peer that referenced another peer's group needs its own
  declaration again. The linked-fleet page, the versioning reference and
  the agent guide describe repository-local groups, and the fleet tests
  that asserted the shared namespace are replaced by one that holds each
  peer's groups to its own repository.

### Authors

- yohimik
- Claude Opus 5.5


## specs/agent-guide/v1.11.0-rc.5 (2026-09-23)

### Fixes

- retain authenticated coordination ownership through cancellation races ([7dceee9](https://github.com/yohimik/dispat/commit/7dceee974ac2937c6d5d64e3cec5c76df0822ed7)) (by yohimik)

- preserve uncertain publication and bound worker state ([e92ca16](https://github.com/yohimik/dispat/commit/e92ca16f0cbbee47a18a45b41f085f217e3e45da)) (by yohimik)

- bound transports and fence worker state ownership ([792522e](https://github.com/yohimik/dispat/commit/792522e7a8ad723724dd53fbb967d492d2ceaad9)) (by yohimik)

- harden fleet release recovery and shared version policies ([dbf10c7](https://github.com/yohimik/dispat/commit/dbf10c73478d0bb9f298d4b1ec19cd6c8b177005)) (by yohimik)

### Authors

- yohimik


## specs/agent-guide/v1.11.0-rc.4 (2026-09-23)

### Fixes

- keep the guide's tests on the machine with release authority ([768f2ed](https://github.com/yohimik/dispat/commit/768f2ed0ca62c05c4c867a7050fca3de59df89ef)) (by yohimik, Claude Fable 5.1)
  The guide's test suite performs releases on throwaway repositories, and a
  worker refuses release initiation by design, so a sweep that placed the
  suite on a worker failed it with E226. Every stage of the package now runs
  on the orchestrator.

- say that a sweep uses the pool and takes no lock ([4f65527](https://github.com/yohimik/dispat/commit/4f65527990454eaafa27841fda0ea120eecf1462)) (by yohimik, Claude Opus 5.5)
  An agent reading a distributed repository is told that `--worker` adds
  links for one invocation, and that `dispat run` places its tasks on the
  same pool, carries the declared `runOutputs` back, and takes no release
  lock, so it neither waits for a release nor stops one.

- describe a distributed release ([bede09b](https://github.com/yohimik/dispat/commit/bede09bd29412bdb946b214bc3ce411bfbc2be9d)) (by yohimik, Claude Opus 5)
  What to check before a run that delegates work, how to read the per-task
  summary, what an unknown publication outcome means, and why a retained lock
  is an operator's decision.

- say how a group's sharing rule limits a directive's reach ([e1b83ab](https://github.com/yohimik/dispat/commit/e1b83ab6e4235ae18e5992c2fb20f05345385c84)) (by yohimik)
  With independent channels only the packages a directive names enter or leave
  a train, so an agent reviewing version-group effects has to name every
  package it intends to move and confirm the result before releasing.

### Authors

- yohimik
- Claude Fable 5.1


## specs/agent-guide/v1.11.0-rc.3 (2026-09-20)

No changes: a version bump to keep the versioning group on one major and minor version.


## specs/agent-guide/v1.11.0-rc.2 (2026-09-20)

No changes: a version bump to keep the versioning group on one major and minor version.


## specs/agent-guide/v1.11.0-rc.1 (2026-09-20)

### Fixes

- document safe topology computation and graph repair ([35664e1](https://github.com/yohimik/dispat/commit/35664e1685e703c347233421f9faefdba8b1622a)) (by yohimik)

- clarify release intent and safe fleet recovery ([2f591b0](https://github.com/yohimik/dispat/commit/2f591b0139339d13f20c4718056d14be6e0dea98)) (by yohimik)

### Authors

- yohimik


## specs/agent-guide/v1.11.0-rc.0 (2026-09-15)

### Fixes

- clarify polyrepository configuration and release behavior ([88cf2ca](https://github.com/yohimik/dispat/commit/88cf2cae8b0355be0f5e185fc450f0c1949e4502)) (by yohimik, Codex (gpt-5.6-sol))
  Document owner-local folder inputs and parser diagnostics, direct channel
  precedence, and cancellation of hooks during durable release recording.

- document composed repository releases ([7e38ae1](https://github.com/yohimik/dispat/commit/7e38ae131734159acb7011a835219f765c46a983)) (by yohimik, Codex (gpt-5.6-sol))
  Describe central and imported configuration, external edges, source ownership,
  locks, exact pin handoff, diagnostics and partial publication recovery.

### Authors

- yohimik
- Codex (gpt-5.6-sol)


## specs/agent-guide/v1.10.3 (2026-09-11)

### Fixes

- define release intent and publication boundaries ([f56f86e](https://github.com/yohimik/dispat/commit/f56f86e056e6cb5895b33618d3a1e37d29700cba)) (by yohimik)
  Confirm the operator-approved package scope and inspect dispat status before
  releasing. Finish validation before publication and proceed directly to records.

### Authors

- yohimik


## specs/agent-guide/v1.10.2 (2026-09-10)

### Fixes

- clarify independent documentation patch versions ([9a48f92](https://github.com/yohimik/dispat/commit/9a48f929deb4ad0cf1601443822d7241c302dad9)) (by yohimik)
  Use the latest compatible documentation and guide patches without matching
  the CLI patch. Keep explanations of existing behavior on the current
  major/minor line and verify document package intent before releasing.

### Authors

- yohimik


## specs/agent-guide/v1.10.1 (2026-09-10)

### Fixes

- correct agent release interruption and integration guidance ([9411b5c](https://github.com/yohimik/dispat/commit/9411b5c4d6526c5d7423e0a658813925da7d679b)) (by yohimik)
  Interrupt invalid releases immediately when requirements change, inspect
  partial publication, and validate corrections before restarting.

  Summarize the important cross-project integration findings in six rows
  with references to the detailed ecosystem guidance.

- strengthen release integration checks ([fb422ca](https://github.com/yohimik/dispat/commit/fb422ca45b15247e03f32dec71dad27e33921ca6)) (by yohimik)
  Document native wrapper validation, minimum engine compatibility, host and
  plugin checks, immutable download inputs, and downstream patch evidence.
  Add a short integration checklist with references to the agent guide.

- guide dependent release propagation choices ([85294cc](https://github.com/yohimik/dispat/commit/85294cc4eb18232878b4018ba78fdb23545c6e76)) (by yohimik)

- clarify agent commit and release workflow guidance ([45fd18f](https://github.com/yohimik/dispat/commit/45fd18fea5d0dbdae5c922a4cb5117d720973c65)) (by yohimik)

### Authors

- yohimik


## specs/agent-guide/v1.10.0 (2026-09-09)

### Features

- diagnose messages ([1bb3b39](https://github.com/yohimik/dispat/commit/1bb3b397e4749461c1102869a56b1ceb600636ae)) (by yohimik)

### Authors

- yohimik


## specs/agent-guide/v1.9.0 (2026-09-09)

No changes: a version bump to keep the versioning group on one major and minor version.


## specs/agent-guide/v1.8.1 (2026-09-07)

### Fixes

- explain platform shell configs ([a767e93](https://github.com/yohimik/dispat/commit/a767e93205c45689b2f9fe6e6447f48ab6d7ba47)) (by yohimik)

### Authors

- yohimik


## specs/agent-guide/v1.8.0 (2026-09-06)

No changes: a version bump to keep the versioning group on one major and minor version.


## specs/agent-guide/v1.0.0 (2026-09-06)

No changes: a version set by Release-As.
