# Changelog

## tests/experiments/v0.1.0-rc.4 (2027-01-02)

### Fixes

- verify the planned CLI before reusing measurements ([e748815](https://github.com/yohimik/dispat/commit/e748815fe2018fdfa699b0d294499cb79680757b)) (by yohimik, GPT-6.2 Sol)
  Comparing two copies of the same executable could accept an older CLI.
  Resolve the planned service asset independently of the Alpine tag, check
  the image and bind all campaign inputs to its version and digest. Verify
  each arm when staging and accepting retained measurements. Resolve the
  published digest on resume if prepare output is absent.

### Dependencies

- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.23): 1.11.0-rc.22 -> 1.11.0-rc.23

### Authors

- yohimik
- GPT-6.2 Sol


## tests/experiments/v0.1.0-rc.3 (2027-01-01)

### Features

- measure KDE handoffs through a compilation fleet ([af51942](https://github.com/yohimik/dispat/commit/af51942e7d6179f45c8006752bdb6935fc877381)) (by yohimik, GPT-6.2 Sol)
  Use disposable Git peers and two pinned workers for the same provider
  and dependant jobs as the serial and parallel arms. Bind the source
  lock, measure the received Git packs and require installed input
  receipts, compile overlap and matching consumer witnesses.

- qualify pinned KDE workload inputs ([548f473](https://github.com/yohimik/dispat/commit/548f47394cac6b48bf4f50b81921cfb0e205b888)) (by yohimik, GPT-6)
  Acquire and lock KDE sources and archives, run the private mirror and stock CI builder, and verify the provider consumed by each downstream.

### Fixes

- publish the audited KDE small measurement ([a1e9f7a](https://github.com/yohimik/dispat/commit/a1e9f7a449d681f2ec06996694ede3712f3d2992)) (by yohimik, GPT-6)
  Add the approved small-only record and its verified input lock. Preserve
  the measured harness and all accepted observations while declaring the
  large row unmeasured.

- verify the reviewed kde small publication ([f15cd87](https://github.com/yohimik/dispat/commit/f15cd87f1804d45763fa23999391e21e68bd12f7)) (by yohimik, GPT-6.2 Sol)
  Accept the reviewed small-only record and preserve historical complete records.
  Require the approved projection at candidate and release checkout boundaries.
  Check the published and archived readers against a recomputed-digest change.

- promote the audited KDE small record ([ec7134d](https://github.com/yohimik/dispat/commit/ec7134d35234c3d80c38b8cfa4c738f08eee6978)) (by yohimik, GPT-6.2 Sol)
  Add an explicit offline promotion mode for the accepted small projection, frozen lock and independent audit receipt. Bind the input bytes and recomputed receipt digest to the reviewed measurement before writing the small-only public record.

  Cover the exact output shape and refusal of altered evidence and incompatible options.

- preserve scoped public build record fields ([7fb1e1a](https://github.com/yohimik/dispat/commit/7fb1e1a86804ebc24445071a6f5be832940169a2)) (by yohimik, GPT-6)
  Keep exactly the supported kernel backend keys and publish paths only for
  the workload profile's artifact outputs. Hash the chosen image definition
  and ignore file, and bump the input schema to invalidate prior archives.

- compare against adjusted serial kde wall time ([b07e0d1](https://github.com/yohimik/dispat/commit/b07e0d1af484763ca7aa3a0ca4d7bdab5766470f)) (by yohimik, Codex)
  Measure the serial gap from the recorded millisecond offsets and keep the raw wall beside the adjusted comparison.

- verify KDE timeout cleanup and mirror metadata ([354eff0](https://github.com/yohimik/dispat/commit/354eff0cb0a8c3c3c38da140a319caff0214bf6b)) (by yohimik, GPT-6)
  Prove that labelled containers are absent after timeout, preserve interrupted qualification control evidence, and bind mirror project metadata to the pinned archive lock.

- ingest KDE experiment record ([01d72e9](https://github.com/yohimik/dispat/commit/01d72e99f26b49c07a8bb2d31b18775cdf64897c)) (by yohimik, GPT-6.2 Sol)
  Check each measured schedule and both consumer witnesses against the
  frozen input locks. Validate the checked record in the candidate lane
  and seal it into the experiment manifest without fetching KDE inputs.

### Dependencies

- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.22): 1.11.0-rc.21 -> 1.11.0-rc.22

### Authors

- yohimik
- GPT-6


## tests/experiments/v0.1.0-rc.2 (2026-12-30)

### Fixes

- keep build artifact paths in published experiment records ([7954b19](https://github.com/yohimik/dispat/commit/7954b1995089caf2bc3ca797040ea56da0d81560)) (by yohimik, Claude Opus 5.5)
  The first experiments release published its LLVM records without the path
  of any returned artifact, and the docs report refused all six completed
  cells: the public projection allowed no `path` field, though the test
  report's build schema names each artifact by it and checks that every
  configuration returned each expected tool. The projection now keeps it.
  Execution measurement evidence still publishes only its id, digest and
  digest URI.

  A campaign's archive was carried forward whenever its measured inputs were
  unchanged, so a release with a corrected projection would have republished
  the same archives. Each campaign's input digest now also covers the record
  modules that write an archive's bytes (the projection, the record assembly
  and the packing), read from the modules that run, and the input schema
  moves to its second form. No archive of 0.1.0-rc.1 can be carried forward,
  and the next experiments release measures all three campaigns again.

### Authors

- yohimik
- Claude Opus 5.5


## tests/experiments/v0.1.0-rc.1 (2026-12-30)

### Features

- add explicit C3 cloud worker profile ([69aedd4](https://github.com/yohimik/dispat/commit/69aedd4b633186afda403a6431d8bb0f6ac1c974)) (by yohimik)

- add measured distributed Linux kernel builds ([dc9630a](https://github.com/yohimik/dispat/commit/dc9630a83b60ab47b7a9a328450a3e5b158b4fe5)) (by yohimik)

- retain real-node LLVM execution measurements ([7ce73ea](https://github.com/yohimik/dispat/commit/7ce73eaad42d12070a4b714fc0f8a2ef50b3f3eb)) (by yohimik)

- retain graph and monotonic evidence for timing trials ([ed2af11](https://github.com/yohimik/dispat/commit/ed2af11b5e00cfff1738899663ebd5ae5b9eb48d)) (by yohimik)

- measure distributed LLVM builds across execution modes ([2732beb](https://github.com/yohimik/dispat/commit/2732bebc91b8000d9750a0204811bc68238e7311)) (by yohimik)
  Run two cold pinned LLVM core builds on distinct executors for Dispat compilation, interpretation and hybrid, plus native Nx and Lerna distributed execution. Record blocked and unsupported competitors separately. Verify returned binaries and report common resource limits, client identities and timing boundaries.

- time every publication at the registry and check each edge ([7e0ed77](https://github.com/yohimik/dispat/commit/7e0ed77efa1560e0500a554263dd07cab1aebb80)) (by yohimik, Claude Opus 5.5)
  A timing cell's tasks are now the same two kinds under every tool: each
  build the fixture records and each upload the registry's proxy records.
  lerna's publications were timed as uploads and the others' as whole
  `npm publish` processes, so Wk, Lk and the ratio rested on two definitions
  of a task. The npm processes are still timed, with their own build cut
  out, and reported beside the tasks. No tool's version step is a task any
  more: lerna's and changesets' `run-version` counted in Wk and headed Lk
  while dispat's and nx's versioning fell outside every task.

  lib/timing.py checks every edge of the precedence against the records and
  lists the ones a release did not honour, reports the strongest relation the
  consumer builds showed, and adds the idle time, the builds inside the plan
  step, each kind's count, total, median, max and failures, and every task's
  start and duration. The protocols declare the relation each tool's
  configuration gives: nx's fixture declares no build order, so nx is measured
  under `none`, and changesets, which publishes in dependency chunks with the
  build inside each `npm publish`, under `publish`.

  A cell whose records miss a shipped package's build or accepted upload, name
  a package outside the graph, or straddle the release's span is refused as
  not a record, and the verdict keeps those fields for the report to check.
  plan.py records what each tool was told and holds dispat's reading to its
  own `releasing` count. The campaign runs the timing cells one at a time
  after every other cell.

- time each tool's plan and release ([162a7ce](https://github.com/yohimik/dispat/commit/162a7ce1a77d295215c9a37affb670746e3b6425)) (by yohimik, Claude Opus 5.5)
  A new experiment, `timing`, runs under every tool over two scenarios,
  `six` and `wide`, with no fault: the fixture and its pending minor, the
  baseline, the tool's own plan command as `query:plan`, and its
  documented release as `run` or `run-<part>` with the npm shim on PATH.
  `dispat status`, `lerna version` without commit, tag or push in a
  scratch clone, `nx release --dry-run` and `changeset status --verbose`
  are the plans. Every tool is measured under the build relation, since
  none of them waits for a provider's publication before it builds.

  Each cell writes timing.json and plan.json, carried into verdict.json
  as `timing` and `plan`, and holds the release to the same sentences for
  every tool: it exited 0, shipped what its plan named and nothing else,
  left every shipped package consistent, and was timed building and
  publishing each. Steps now record their wall-clock start and end. The
  eight cells join the campaign, and the new scripts and tests run in the
  shellcheck stage.

- measure a release against the dispat theorem's bound ([f01ace7](https://github.com/yohimik/dispat/commit/f01ace7440994c9cb194c0df333fd6c2087b9889)) (by yohimik, Claude Opus 5.5)
  `lib/timing.py` reads a cell's steps, its timing records and the
  clone's dependency graph, and computes the planning time, the makespan,
  the total work Wk, the longest precedence chain Lk under the declared
  build readiness relation, the observed parallelism s, the bound
  max(Lk, Wk / s) and the ratio of the makespan to it (CCME SPEC.md
  §13.11). A build inside its own package's publish is cut out of it, and
  a package with no `npm publish` is timed by its accepted upload.

  `lib/plan.py` reads each tool's plan command output into
  {package: next version}.

- time every publication through an npm shim and the proxy ([8bd3015](https://github.com/yohimik/dispat/commit/8bd301574192d11169cd4cb8eebd32e0b407158a)) (by yohimik, Claude Opus 5.5)
  `lib/npm-shim`, built like the git shim, forwards every npm call and
  appends {package, task: "publish", start, end, exit} around each `npm
  publish`, naming the package from the folder the publish names or the
  working directory. lerna publishes in-process through libnpmpublish,
  so the proxy also appends {package, task: "upload", start, end,
  status} for every upload it forwards, before the tool hears the answer.

- add a wide fixture and a build that records itself ([f0b6472](https://github.com/yohimik/dispat/commit/f0b6472c9f27b91517c3119272c2599734d83b8b)) (by yohimik, Claude Opus 5.5)
  The timing experiment needs a fixture whose longest chain and total work
  differ visibly, and a build timed by the fixture rather than by any
  tool's log. `fixture.py --wide` builds core, a chain of four packages
  each depending on the one before it, and 36 leaves on core, with the
  same baseline tags and publication as the six; `--packages wide` prints
  its names, and the fixture refuses an EXPERIMENT_PACKAGES that is not
  its shape. Its pending minor is `feat(core)^^` for dispat, the
  transitive set lerna and nx release on their own.

  In the timing experiment every build holds for half a second and
  appends {package, task: "build", start, end} to EXPERIMENT_TIMING, and
  each tool builds where the propagation fixtures already do.

- run every propagation scenario under every tool ([c962b9a](https://github.com/yohimik/dispat/commit/c962b9a26beafeefc902b611435e54fcac570740)) (by yohimik, Claude Opus 5.5)
  The build-distributed, deselected, held, deferred and deferred-build
  scenarios were dispat's alone, so their tables had no lerna, nx or
  changesets row. Each tool now runs each of them through its nearest
  documented mechanism, and where it has none, its ordinary release, with
  a transcript line saying so:

  - build-distributed repeats the build protocol, because none of the
    three has a self-hosted worker
  - deselected selects with `nx release --projects` and
    `changeset version --ignore`; `lerna version` takes no selection
  - held commits the tool's own hold and reverses it: cli private under
    `lerna version --no-private`, an excluding nx `release.projects`,
    and changesets' `ignore` list
  - deferred and deferred-build give cli its own fix, refuse the
    provider, and release it with `--projects` where the tool can

  The fixture writes these flavours, and dispat's fixtures are unchanged.
  The rows are held to dispat's tool-neutral sentences, plus the gate
  order of deferred-build. nx publishes what it tagged whenever a tagged
  version is missing from the registry, which is the same choice its
  build and publish cells made before.

  The baseline publish now uses the manifest a package's baseline tag
  recorded when a later fixture commit changed it, and fails the run when
  any baseline is missing from the registry. npm skips a private package
  and exits 0, so lerna's held cli had silently started with no baseline.

### Fixes

- name the missing Alpine version setting ([a41cafe](https://github.com/yohimik/dispat/commit/a41cafead8ed35028f386c5bb7ef9c54f861363b)) (by yohimik, GPT-6)
  Preserve the configuration diagnostic from the measured release stages
  when the experiments release has no selected Alpine image.

- retain campaign failure summaries and cell exports ([f4df4c0](https://github.com/yohimik/dispat/commit/f4df4c0d5bf9123e8912dd37391f42bd5ebaf963)) (by yohimik, GPT-6)
  Keep the campaign status, render the release summary from the current
  campaign, and export only the cells it recorded. Reject empty release
  settings and stage assets only after a successful sweep.

- scope runner settings to the release campaigns ([071fa84](https://github.com/yohimik/dispat/commit/071fa840ddac5e39a656e868facb21965c69d731)) (by yohimik, GPT-6)
  Pass the bounded release settings to the fingerprints and sweeps.
  Keep direct experiment commands on their existing defaults.

- publish versioned experiment records ([8261de4](https://github.com/yohimik/dispat/commit/8261de42e4d489ed4d535cbc97b76f911d75f900)) (by yohimik, GPT-6)
  Publish a sealed release with measurement identities and reuse unchanged
  campaign archives. Have docs verify the exact planned release before its
  test report and display where each campaign was measured.

- run the gate scope of the mode campaign in the candidate lanes ([2d0dc1c](https://github.com/yohimik/dispat/commit/2d0dc1c2d128895ec263250d9ca8e15664e6b429)) (by yohimik, Claude Opus 5.5)

- run every mode cell tool through the same command line and its cheapest start ([270f9ef](https://github.com/yohimik/dispat/commit/270f9ef41a84aa62b7a7bcd9f8e2a47315ef2462)) (by yohimik, Claude Opus 5.5)
  The mode cells ran dispat's holds through sh -c and every other tool's
  through npm run build, so the comparison counted npm's start against the
  others only. Each row now records the runner that started its tasks:
  dispat also runs npm run build in the shared cells, Turborepo also runs
  through bun, and Nx through nx:run-commands without npm. The report and
  the docs table say per row what each task runs as, and the plan digest
  check compares digests within one runner.

- measure Turborepo's split in the LLVM and kernel builds ([75a0ea8](https://github.com/yohimik/dispat/commit/75a0ea865c72637a24a9c3ca13d5549d2b5044c2)) (by yohimik, Claude Opus 5.5)
  Turborepo has no distributed executor, so its build cell is the
  harness's manual-split, as for Nx and Lerna: one backend per executor,
  turbo run build filtered to it, uncached, with --env-mode=loose, stream
  output and telemetry off, as in the mode cells. Its fixture adds a
  packageManager field and a turbo.json with one uncached build task; the
  Nx and Lerna fixtures are byte-identical to before.

  The release's LLVM campaign gains one turbo manual-split cell; the
  kernel harness takes the same tool by hand. Campaigns recorded before
  this change have no Turborepo row.

- run Turborepo's publishing flow in the release experiments ([8b7418d](https://github.com/yohimik/dispat/commit/8b7418df779cb530951649e5e77933c980192947)) (by yohimik, Claude Opus 5.5)
  Turborepo has no version or publish command. Its Publishing libraries
  guide builds through turbo and then versions and publishes with
  Changesets, from one script: turbo run build && changeset version &&
  changeset publish, with Changesets committing what it versions. The
  orphan, midrelease, propagation and timing experiments now run that
  flow as the turbo tool, beside dispat, Lerna, Nx and Changesets.

  The turbo fixture is the Changesets one plus the guide's turbo.json
  (build depends on ^build, outputs dist), the publish-packages script,
  commit: true, and no prepack. The protocols run the script's three
  commands as steps that stop where && would. Its plan is changeset
  status, and its timing relation is build.

  Rerunning the script after a partial publication stops at changeset
  version, which exits 1 with no changeset pending, so the catch-up then
  runs changeset publish alone and the record counts a second run.

  The release tables label these rows turbo + changesets. Campaigns
  recorded before this change have no Turborepo rows.

- run the release experiments on Nx 24.2.1 ([79c3072](https://github.com/yohimik/dispat/commit/79c3072e49bb2acb7e2beaedfdf00a0dabf8eb11)) (by yohimik, Claude Opus 5.5)
  The experiments now pin nx and @nx/js 24.2.1, the latest on npm. Lerna
  10.1.3, Turborepo 2.11.17 and @changesets/cli 3.2.0 are already the
  latest. Verdaccio stays at 6.2.0: 7.2.0 needs Node 24 and the image runs
  Node 22.

  Nx 24.2 keeps every flag and variable the harness passes, the release
  command's commit, tag and atomic push, and the dry run's "New version"
  line the plan parser reads: the orphan, midrelease and propagation
  cells record the same verdicts and git writes under both versions. One
  change can reach the mode cells: run-many now fails when a --projects
  pattern matches no project, and every split the harness writes names
  existing packages. The lockfile changes only what nx and @nx/devkit
  24.2.1 depend on.

- measure Turborepo in the distribution mode cells ([9d032c0](https://github.com/yohimik/dispat/commit/9d032c0373f03ac9b54eaeeba3512ef5143f08a6)) (by yohimik, Claude Opus 5.5)
  Run turbo 2.11.17 as a fourth tool in the mode cells, on the same
  static splits, fairness rules and held command as Nx and Lerna. A
  dependent shape's build waits on ^build; waves names no dependency.

  Turborepo needs a packageManager field in the root manifest, a
  turbo.json with the build task uncached, --env-mode=loose so the held
  task sees the harness's variables, and --cache=local:,remote: with
  telemetry off. It needs no lockfile and runs without a daemon. It has
  no release command, so release reports it unsupported as for Nx, and
  it joins neither the timing nor the propagation experiments.

  The Nx and Lerna fixtures are byte-identical to the previous ones.
  testreport and the docs plugin accept Turborepo records as the
  harness's splits. No figure is quoted for Turborepo until a campaign
  records one.

- run the release experiments on Nx 24, Lerna 10.1 and Changesets 3.2 ([4dc04fc](https://github.com/yohimik/dispat/commit/4dc04fcae30f1486ec11d387f9bfd25f47846abd)) (by yohimik, Claude Opus 5.5)
  The experiments now pin nx and @nx/js 24.1.1, lerna 10.1.3 and
  @changesets/cli 3.2.0, the latest on npm. Verdaccio stays at 6.2.0:
  7.2.0 needs Node 24 and the image runs Node 22.

  Nx 24 keeps every flag and variable the harness passes, and changes one
  thing it does in a release: it commits and tags, then pushes the branch
  and the tags in one atomic push. The timing and propagation protocols
  push by hand only when a release leaves a commit on the clone alone, so
  under Nx 24 that step no longer runs. The push-race protocol was written
  for Nx 23, which pushed before it committed; it dropped the staged bumps
  and released again, which now stops on the tags the first run made. It
  now takes the recovery Lerna's protocol takes: publish what the run
  versioned, rebase, push. The experiments' README, the experiments page
  and the plan parser's tests follow. Lerna 10.1 and Changesets 3.2 need
  no change.

- read the mode records by the report's rules in their campaign ([2b13cd1](https://github.com/yohimik/dispat/commit/2b13cd12eba7052cf18c264eba48da805a302ccf)) (by yohimik, Claude Opus 5.6)
  A mode cell could complete and still leave a record the test report
  refuses. The tests workflow and the release's modes lane passed on such
  a cell, and the documentation release failed on it three hours later,
  after everything else had been published.

  The mode-experiments script, which both workflows and the documentation
  release run, now ends by reading its records with testreport and fails
  when one is refused, whatever the cells did. No job that runs the
  script sets up Go, so the mode image carries testreport, built from
  the same checkout as the harness. The step measures nothing again. The
  new -prefix option keeps it to the mode cells, because the
  documentation release and a local run share the folder with others.

- name the experiments output the artifacts folder ([a16dcfe](https://github.com/yohimik/dispat/commit/a16dcfe50913352df05e8fedd1caa3302a5e41bf)) (by yohimik, Claude Opus 5.5)
  The release experiments write their records to an artifacts folder now:
  EXPERIMENTS_ARTIFACTS replaces EXPERIMENTS_RESULTS (no alias), the
  containers mount it at /artifacts instead of /results, and the shell
  and Go names that hold it follow (ARTIFACTS in the experiment scripts,
  the llvmexperiment --artifacts flag and its /artifacts default). The
  three workflow steps that set the variable, the experiments page, the
  harness README, testreport's help and messages and the tests move in
  the same commit, so no half-renamed pipeline exists. The default host
  folder stays coverage/experiments.

- add the chains mode cell to the mode experiments ([03d52b9](https://github.com/yohimik/dispat/commit/03d52b9f5f5cd441d97b70c5b44163d2ebe656f4)) (by yohimik, Claude Opus 5.5)
  Chains of 1, 2, 4 and 8 builds held 750 ms beside 4 independent builds
  held 250 ms, all chain heads ready at once: the run lasts as long as its
  longest chain unless an executor starts that chain first, which is what
  a node's share now does. The campaign lists the cell for every tool;
  Nx and Lerna keep each chain on one executor in their static splits
  (halves by package order, by turns, longest total first) and waves run
  one depth at a time.

  The report plugin accepts the cell as a dependent shape, the experiments
  page describes it, and the docs package's campaign note and verification
  test name it. Its figures come from the campaign records.

- add the skew, long and ladder mode cells and their static splits ([e22acb0](https://github.com/yohimik/dispat/commit/e22acb04c004a886db86b1c4fdfe5ad4c4dd7653)) (by yohimik, Claude Opus 5.5)
  Every mode cell had even, short tasks, so a balanced hand split won each
  one and none could show where a coordinator pays for itself. Three cells
  now ask that:

  - skew: 2 builds of 4 s among 14 of 100 ms. Nx and Lerna run the splits
    a user writes without a coordinator: halves by package order, by
    turns, and the best split knowing every duration (longest first).
  - long: 8 builds of 2 s, where the hand-off is a small share of a task.
  - ladder: 5 levels of 2 builds of 1 s, each waiting for the whole level
    before it. Nx and Lerna run it level by level with a stop after each
    (waves, the target naming no dependency the tool would rebuild), on
    one executor in order, and locally.

  A package states its own duration in its manifest, which the held task
  reads; hops and order checks follow every provider of a ladder package.
  The report and the site label the new splits as the harness's plans.

  On this VM (rc 5f26a254, 5 interleaved rounds, load median 4.3) dispat
  compilation took 8.40 s [7.97-10.03] in skew against Nx 10.45 by
  package order and 6.02 by turns; 9.61 s in long against Nx 9.41 and
  Lerna 9.72; 6.67 s in ladder against Nx waves 6.41, Lerna waves 8.49
  and Nx in order 11.55.

- measure each tool's local run beside the mode cells ([9e3cf1a](https://github.com/yohimik/dispat/commit/9e3cf1a48a81aaeb4da0d16656d982d467b21fa5)) (by yohimik, Claude Opus 5.5)
  The mode cells compared dispat's three distribution modes with a harness
  split for Nx and Lerna, but never with a run on one machine, so neither
  the case in which distribution loses to a local run nor the tools' own
  local schedulers on identical tasks had a record.

  Every tool that runs a mode cell now also runs it locally: the same
  fixture with each tool's own scheduler and the two executors' slots
  together. dispat runs without its execution object and placement at a
  root budget of 2, Nx runs `run-many --parallel=2` and Lerna
  `run --concurrency=2`. The local run is left out of the plan-digest and
  named-executor checks, which describe distribution, and the report and
  the site label it as no distribution.

  On this VM (4 shared vCPUs, one repetition) the wide cell took 2.03 s
  locally in dispat, 3.58 s in Nx and 3.44 s in Lerna, against 5.55 s in
  compilation; the release cell 1.29 s locally against 5.33 s.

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

- run the narrow mode cell and the mode campaign as one candidate script ([3f498c5](https://github.com/yohimik/dispat/commit/3f498c558fde983c923fd9012932b577a34e7c10)) (by yohimik, Claude Opus 5.5)
  The narrow cell, sixteen tasks under a root budget of three, is the shape in
  which a distributed run used to stall. The stall is fixed on this branch,
  so the mode campaign now lists the cell for dispat and a stall would show
  as a timed-out trial that fails the campaign. The owner's Docker run of the
  integration branch completed it 3 of 3 in every mode.

  candidate-record writes the identity record a candidate campaign keeps
  (source revision, run and attempt, binary identity and SHA-256), which the
  release lane wrote with inline jq. candidate-modes runs the mode campaign
  on a candidate and writes that record, the cell list and the image
  description beside the records whatever the campaign ends with, exiting
  with the campaign's status, so each workflow lane can run it as one step.

  A dry run with fake docker and the checkout's dispat wrote all three
  evidence files, ran 13 cells, and exited 1 when the narrow dispat cell
  failed. The cache test now also holds a narrow record beside the release
  cells; the catalogue test requires the narrow line.

- report the mode cells and the build cells' repetitions ([fdae3a6](https://github.com/yohimik/dispat/commit/fdae3a6f8ff303541c00d42e7ea2dbc1e6b7c6bd)) (by yohimik, Claude Opus 5.5)
  The report now reads the mode cells the build-experiment harness writes and
  holds them to what a measurement can produce. A completed repetition has a
  positive window, offsets inside it and every held task. A failed or
  timed-out one has a reason and no duration, so it is never a zero-duration
  success. Each summary's sample counts and window spread are recomputed from
  its repetitions. An unsupported cell runs no mode and does not pass. Each
  mode renders as one row: trials completed of planned, the window, the first
  build and executor readiness as median, range and n, the hop for chains,
  and the counted columns. The effect command bytes and the first node's
  interpreted segment read n/a in a sweep, which has no task only the first
  node runs, rather than a zero that reads like hybrid's.

  The build cells' new repetition and startup fields are validated, startup
  only inside a completed window. Both workloads get a summary per tool and
  mode that counts failed trials as trials with no duration. manual-split is
  labelled the harness's fixed assignment and a lower bound for this graph.

  The docs release runs the mode campaign as a `modes` stage between the
  release and the build experiments, with three repetitions and one for the
  LLVM cells as named settings. The candidate lane runs it after the release
  experiments, about five more minutes. The release's record cache leaves
  the `modes-` cells out like the build cells, and the cache validation now
  ignores the build and mode campaigns' folders, so neither voids the
  release experiments' reuse.

- show the timing chain the records ran beside the declared one ([f65ed9e](https://github.com/yohimik/dispat/commit/f65ed9e9106fa2ce0cd64935f1e5c7c1722805af)) (by yohimik, Claude Opus 5.5)
  dispat's timing cells declare the `build` relation, because the fixture
  leaves isBuildWaitingPublish at false, and the records show `publish`:
  every consumer releases against core's change, so its version frame waits
  for core's record (§19.2a) and its build follows its version. That is the
  README's definition working as written, not a harness error. But Lk was
  computed under the declared relation only, so the release span minus Lk
  read as engine overhead when part of it was core's publication on the
  chain the tool actually ran.

  timing.py now also records Lk and its chain under the observed relation
  whenever that differs from the declared one. The report validates the new
  figure, and both the job summary and the terminal put Lk and Lk as the
  records ran right after the release span. Older records say "not
  recorded" there rather than "same". The recorded six cell on the owner's
  Mac reads Lk 1.229 s against a release span of 1.902 s.

- record how the distribution modes differ on held tasks ([e7af64a](https://github.com/yohimik/dispat/commit/e7af64afe81629f2a84958cc28ec09fc6beaaa64)) (by yohimik, Claude Opus 5.5)
  The only cell that ran the three distribution modes side by side compiled
  LLVM for about four minutes per run, so the few hundred milliseconds in
  which the modes differ were buried under the compiler and one repetition's
  noise. The modes need a workload whose task time is fixed.

  The build-experiment harness gains a `modes` command and three cells of
  held tasks: `wide`, sixteen independent 250 ms builds on two executors;
  `chain`, twelve 100 ms builds in a chain; and `release`, a six-package
  chain release whose consumer builds wait for their provider's file-writing
  publish, with a first-only sign step. A dispat cell runs compilation,
  interpretation and hybrid in one container, three repetitions each,
  interleaved and rotated, every repetition from byte-identical commits. Nx
  and Lerna run the harness's split of the independent tasks or the chain in
  dependency order on one executor; Changesets, and Nx and Lerna in the
  release, record unsupported with the reason and no duration.

  Each repetition keeps its stamped logs, task records, origin refs, graph
  carrier and Git process counts, and its figures are read back from them:
  the window, the first build start, executor readiness, the hop from a
  provider's gate to its consumer's build, Git processes per task per role,
  refs created, plans computed per role, the effect command bytes the
  carrier gives the executors and the first node's interpreted segment. A
  dispat cell is gated on completion, one plan digest across modes, zero
  effect bytes under hybrid, the release order and first-only placement,
  never on time. A `narrow` cell with a budget below the task count is one
  commented line in the campaign until the stall in that shape is fixed.

  Every build cell now also records the window offset of the last executor's
  ready report and of the first task start, read from the coordinator's
  "worker ready" lines and the task manifests, and its repetition, which
  `build-experiments` now runs in rounds.

  Measured here on dispat main@5cd90742, one repetition each: wide 9.8 s
  compilation, 11.6 s interpretation, 9.8 s hybrid; release effect command
  bytes 306, 306 and 0; interpretation plans twice on the coordinator and
  once per executor.

- measure the LLVM build experiments in the docs release ([be707c7](https://github.com/yohimik/dispat/commit/be707c7223813d8e4c724ac28f6deaf84a4f037a)) (by yohimik, Claude Opus 5.5)
  The build experiments ran as a manually dispatched workflow on Compute
  Engine machines, and the release selected, downloaded and imported the
  newest matching run's artifacts. Those artifacts expire after 30 days, so a
  release with no recent campaign could not build its site, and the figures
  came from another run on another machine.

  The docs package now measures them itself, in a `measure` stage of its own
  flow, on the runner that runs the release. The site's inputs become four
  stages placed by what reads what: the binary sizes download beside
  everything; the release experiments run first; the build experiments follow
  them, because both time work on the same four vCPUs and a timed run beside
  another is part of what the other measures; the test report, which reads
  both campaigns' records, follows both; the site build follows all four.

  A full LLVM or kernel campaign took hours on two dedicated machines and does
  not fit in one release job, so the release runs the LLVM smoke profile, one
  cell at a time, with a 40-minute limit per cell, as named settings in the
  docs package's env. A failed dispat cell fails the docs leg; a failed Nx,
  Lerna or Changesets cell is a record of that tool. The workload's image is
  built under its own buildx cache scope by the context's docker driver, so a
  later release replays the toolchain and source layers, while every cell
  still builds in fresh directories with no compiler cache.

  The Nx and Lerna split that only ran on cloud machines becomes a local
  `manual-split` mode. The cloud workflow, the cloud driver, the campaign
  selector, collector and importer, the remote executor adapter and the GCE
  host probe are removed, with their tests and the release steps, variables
  and permission that fed them. The record cache leaves the build cells out,
  so they never void the release experiments' reuse.

- remove manual release parameters ([059fe41](https://github.com/yohimik/dispat/commit/059fe41111a3c0923691613413ffc372d80b7ef8)) (by yohimik)
  Select complete build campaign evidence automatically for the release checkout, pin exact run and artifact identities, and verify the shared binary digest before publication. Preserve the four-stage release graph and required evidence gates.

- retain identity-bound cloud cleanup evidence ([9c7d01e](https://github.com/yohimik/dispat/commit/9c7d01e01804500f94a01e82ba817f62ec8b9117)) (by yohimik)

- preserve hashed cleanup observation journals ([09e3ef5](https://github.com/yohimik/dispat/commit/09e3ef554754cd077ddb01d20cc0ca0a0818650d)) (by yohimik)

- accept bounded chunked Git artifact pushes ([1ed6f91](https://github.com/yohimik/dispat/commit/1ed6f91f87091c7437cb8e2b46c55077eb69e7ff)) (by yohimik)

- reconcile VM cleanup with retained absence evidence ([9c79da0](https://github.com/yohimik/dispat/commit/9c79da0919ab95f1c2633e53a24a94ecef583c71)) (by yohimik)

- retain validated Docker store evidence in campaign imports ([15e49d9](https://github.com/yohimik/dispat/commit/15e49d99d59d03c622599e774842e3ac362dc92d)) (by yohimik)

- preserve immutable Docker image identities across workers ([2ea70b7](https://github.com/yohimik/dispat/commit/2ea70b72b075adc92b65808378c44c32050d0e24)) (by yohimik)

- verify relocatable arm64 kernel ELF output ([39c5431](https://github.com/yohimik/dispat/commit/39c5431c89d5636376e5bda40b31e3bdf144c9ad)) (by yohimik)

- pin matching cloud hardware for the entire campaign ([8c96125](https://github.com/yohimik/dispat/commit/8c9612507b3de0db3b759fe29332146d2aaa6379)) (by yohimik)

- reject unequal cloud benchmark hardware ([4c9a5f4](https://github.com/yohimik/dispat/commit/4c9a5f44c6b52b6682fd6d31367fca7db36ea961)) (by yohimik)

- keep retained timing links portable ([bed95c2](https://github.com/yohimik/dispat/commit/bed95c2c5b4e5792c16b12793e3888e0e45bfdff)) (by yohimik)

- reuse pinned LLVM sources across candidate builds ([025fc92](https://github.com/yohimik/dispat/commit/025fc92c30c614cd3986e45526869d5070e61db0)) (by yohimik)

- reconcile accepted pickups during recovery and shutdown ([426cd38](https://github.com/yohimik/dispat/commit/426cd38e860106dd73c5e8482a4ff94438efad1f)) (by yohimik, Codex)
  Cold sweep recovery now decides the exact accepted Result or Ack receipt.
  A stopping worker checks already signed finality with a bounded live context
  before retaining its physical slot, while missing or mismatched evidence
  still keeps that capacity charged. Preserve cancellation causes when reading
  signed ledger objects instead of reporting them as corrupt records.

  Keep rollback and catch-up fixtures at definitive beforePublish gates and
  exercise uncertain publication separately, including source-owned locks and
  files. Make retry opt-ins explicit. Update the release experiments for the
  current worker configuration, version-pickup ordering and fenced retries;
  report unresolved publication without claiming convergence.

- recover published packages with durable receipts ([80ecde8](https://github.com/yohimik/dispat/commit/80ecde80937e618469fdd47b7e975a850fb9cf3e)) (by yohimik, Codex)
  Persist per-package publication evidence before dependent publication and
  optional recorders. Verify repeated artifact identity, preserve exported
  source targets, and reject conflicting or unverifiable records.

  Finalize release commits with atomic branch and immutable-tag pushes plus
  leased receipt deletion. Bind local retries to prepared targets, reconcile
  lost replies and remote advances, and keep optional aliases independent.

  Cover rejected writes, interrupted finalization, same-checkout retries,
  tag tampering, stale receipts and adoption mismatches with regressions.

- drop the announcement replay and experiments workflows ([65de790](https://github.com/yohimik/dispat/commit/65de7903ee58a925967636bbf2cd302c3bcdf6d9)) (by yohimik, Claude Opus 5.5)
  Both workflows were manual-only: the announcement replay never ran, and
  the experiments workflow ran twice, last in early September. A release
  already runs the whole experiment campaign itself, and that campaign is
  the only source of the records the site is built from.

  The announcement recovery now replays the one destination by hand with
  the pinned crier, and the experiments page, the comparison and the
  harness README point a by-hand measurement at `dispat exec experiments`
  instead of the removed workflow.

- count what finishing a partial release takes ([2d56791](https://github.com/yohimik/dispat/commit/2d56791949522dd5bda8c393f1df05b9244ff7fc)) (by yohimik, Claude Opus 5.5)
  The propagation experiment now measures the catch-up it exists for: once a
  consumer failed after its provider published, how many runs and commands
  each tool needs to finish the release, with no new commit and no new
  release intent.

  Every protocol step is typed as one of the tool's own release commands, a
  step done by hand, or a read-only question, and catch_up separates the
  first run from what finishing it took. lib/recovery.jq sums the catch-up
  into the verdict's `recovery`: runs, release and manual commands, and
  whether the release converged (every package consistent or at its
  baseline, the clone clean and level with its origin, and the tool's own
  next plan empty).

  The four tools meet the same fault the same way. The fault is armed before
  the first run, each tool runs its documented release and its documented
  recovery, nothing is published by hand, and each builds where it documents
  a build: dispat's build stage, nx's preVersionCommand in a new nx
  protocol, and the prepack script lerna and changesets publish through.
  Every tool is held to the same sentences, and a cell whose fault never
  fired fails rather than recording a verdict. dispat gains three cells of
  its own: the build fault with every build on a worker reached through the
  repository being released (build-distributed), a consumer that sat out its
  provider's release (deselected), and a held consumer the operator resumes
  (held). The deferred-build cell no longer races: the fault proxy holds the
  provider's refused upload until the consumer's build output exists.

  dispat's checks read structured log fields instead of message wording, the
  nx fixture ignores .nx as nx sets up a workspace, and the fixture, fault
  proxy and catch-up tests run beside shellcheck over every harness script
  in the shellcheck target.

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

### Authors

- yohimik
- GPT-6
- Claude Opus 5.5
