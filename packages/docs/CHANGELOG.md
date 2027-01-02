# Changelog

## packages/docs/v1.11.0-rc.19 (2027-01-02)

### Fixes

- verify the planned CLI before reusing measurements ([e748815](https://github.com/yohimik/dispat/commit/e748815fe2018fdfa699b0d294499cb79680757b)) (by yohimik, GPT-6.2 Sol)
  Comparing two copies of the same executable could accept an older CLI.
  Resolve the planned service asset independently of the Alpine tag, check
  the image and bind all campaign inputs to its version and digest. Verify
  each arm when staging and accepting retained measurements. Resolve the
  published digest on resume if prepare output is absent.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.24): 1.11.0-rc.23 -> 1.11.0-rc.24
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.23): 1.11.0-rc.22 -> 1.11.0-rc.23
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.23): 1.11.0-rc.22 -> 1.11.0-rc.23
- [experiments](https://github.com/yohimik/dispat/releases/tag/tests/experiments/v0.1.0-rc.4): 0.1.0-rc.3 -> 0.1.0-rc.4

### Authors

- yohimik
- GPT-6.2 Sol


## packages/docs/v1.11.0-rc.18 (2027-01-01)

### Features

- show the exact KDE fleet configuration files ([47a0d4c](https://github.com/yohimik/dispat/commit/47a0d4c15083278c2d494ce2b9f809b2b0522a51)) (by yohimik, GPT-6.2 Sol)
  Generate the six repository files through the fleet writer and check
  the displayed content against the original bytes in each workload.

### Fixes

- route stable benchmark links to stable docs ([e88bc4e](https://github.com/yohimik/dispat/commit/e88bc4e120efc6363661fa3cc76a428fcc58d979)) (by yohimik, GPT-6.2 Sol)
  Keep the planning section anchor on the stable installation sheet.
  Check that the candidate sheet continues to use the Next comparison
  and that the source page contains the benchmark heading.

- use the documented installer on release cards ([dd066b9](https://github.com/yohimik/dispat/commit/dd066b94f90cb91026ad169d65ac28b43a89d168)) (by yohimik, GPT-6.2 Sol)
  Pass the announced version through the same shell option as the
  getting started guide. Check both channels against the example and
  refresh their installation sheets.

- headline release planning and link installation guides ([aa7f272](https://github.com/yohimik/dispat/commit/aa7f272093d45a59f4e8e557481de0b3612ca070)) (by yohimik, GPT-6)
  Use the published planning comparison with Changesets and Lerna.
  The 88–99% figure measures December 2026 planning times for 41
  packages, one run each. Keep the release version alongside install
  instructions to distinguish it from the historical benchmark.

  Link the guides for each method and the comparison on the final card.
  Replace the RC caption's missing Next root with its getting started
  page and drop one hashtag to keep the caption within platform limits.

- put installation and update choices on release covers ([643cc17](https://github.com/yohimik/dispat/commit/643cc1728598715d267e3b7d58ea0ab7ffeac053)) (by yohimik, GPT-6)
  Show the exact GitHub release and distinguish an explicit standalone
  update from the default stable selector and the option to include
  release candidates. List Docker, npm and the GitHub Action separately
  because their defaults can resolve to other versions.

  Start both captions with the release link and update choices. Keep
  the release prose intact and fit the platform limits by referring to
  the guide links on the last page and shortening the stable tag list.

- keep the first home slide visible through hydration ([dae911f](https://github.com/yohimik/dispat/commit/dae911fa2eccfaee49d088058d51f5c8dc14fa22)) (by yohimik, GPT-6)
  Reveal the panel only after a slide change. Credit time since first
  paint and leave at least two seconds after hydration before rotating.
  Pause rotation in hidden tabs and check the reveal selectors against
  rendered slides before and after the first change.

- verify the reviewed kde small publication ([f15cd87](https://github.com/yohimik/dispat/commit/f15cd87f1804d45763fa23999391e21e68bd12f7)) (by yohimik, GPT-6.2 Sol)
  Accept the reviewed small-only record and preserve historical complete records.
  Require the approved projection at candidate and release checkout boundaries.
  Check the published and archived readers against a recomputed-digest change.

- pin the verified kde vm filesystem ([6e7ae5d](https://github.com/yohimik/dispat/commit/6e7ae5d99ad1415d08c73479eea8780611f4e649)) (by yohimik, Codex)
  Authenticate KDE records against the inspected VM disk, imported root filesystem and runtime inventory. Migrate only the shared fixture image.

- preserve scoped public build record fields ([7fb1e1a](https://github.com/yohimik/dispat/commit/7fb1e1a86804ebc24445071a6f5be832940169a2)) (by yohimik, GPT-6)
  Keep exactly the supported kernel backend keys and publish paths only for
  the workload profile's artifact outputs. Hash the chosen image definition
  and ignore file, and bump the input schema to invalidate prior archives.

- compare against adjusted serial kde wall time ([b07e0d1](https://github.com/yohimik/dispat/commit/b07e0d1af484763ca7aa3a0ca4d7bdab5766470f)) (by yohimik, Codex)
  Measure the serial gap from the recorded millisecond offsets and keep the raw wall beside the adjusted comparison.

- distinguish the KDE VM filesystem from the older container ([0f9f091](https://github.com/yohimik/dispat/commit/0f9f091974fcea1367d23caae6cf493850f5b6bc)) (by yohimik, GPT-6.2 Sol)
  Explain the Qt private ABI mismatch and the boundary of the imported
  user space without claiming a successful qualification.

- verify frozen KDE archive channels and explain the build checks ([2fd71f2](https://github.com/yohimik/dispat/commit/2fd71f23a1961ef09f330e19d8dad600d06699de)) (by yohimik, GPT-6.2 Sol)
  Require the small graph's locked master dependency separately from
  the KTextEditor source tag. Describe the compiler, linker and loader
  evidence and distinguish a separate post-test probe.

- show verified KDE experiment measurements ([e5534ef](https://github.com/yohimik/dispat/commit/e5534efad00659e5e9f22395bd4eb0d26fc6d72a)) (by yohimik, GPT-6.2 Sol)
  Read the measurement and input identities from the experiments release.
  Show the two graphs, measured schedules, placement and independent warm
  trials on Next while retaining attribution in archived documentation.

- report missing comparison verdicts in candidate checks ([f44f3f0](https://github.com/yohimik/dispat/commit/f44f3f08451521ad0d8767cfa0b5c39fad12fc8d)) (by yohimik, GPT-6.2 Sol)
  Record an attempted comparison cell without a verdict as a candidate failure when its identity and transcript are present. Keep the release archive and the campaign inventory checks strict.

- explain syncLock exports and prepared task compatibility ([e280495](https://github.com/yohimik/dispat/commit/e280495edcbdd34b73e9b4d3a2afb583dfb18421)) (by yohimik, GPT-6)
  Document when syncLock exports expire and why workers and the orchestrator
  need the same dispat version for prepared tasks with releasing providers.

- compare release workflow lines in the home hero ([a9c4ed8](https://github.com/yohimik/dispat/commit/a9c4ed836f85be0228162e13596a5e2b0351bf7e)) (by yohimik, Claude Opus 5.5)
  The hero carousel gains a slide before the token count: dispat's
  release workflow, retry included, is one line against 17 to 41 for the
  five alternative examples. The slide also gives the totals with project
  settings, 29 lines for dispat and 27 to 51 for the alternatives, where
  Lerna's example is two lines shorter, and says shared setup is outside
  the count.

  The experiments page publishes the per-row line table and its method.
  The review-tokens inputs now share their row table between the token
  counter and a dependency-free line counter.

- document checkout builds for flutter and maven examples ([19848b9](https://github.com/yohimik/dispat/commit/19848b91965d911ee0f37abf39fc9cf6b889f83b)) (by yohimik, Claude Opus 5.5)
  The Flutter and Maven examples described only builds that fetch the
  provider from its registry. Add the other option to each: path
  dependencies or a pub workspace for an unpublished Flutter app, and a
  multi-module Maven build from a parent, both of which build from the
  checkout without waiting for the provider's upload. The env example now
  sets a Go flag that also works in workspace mode.

- document go modules with and without a workspace ([186a4ca](https://github.com/yohimik/dispat/commit/186a4ca094dd5a9f734f9a562b6099e6722702c5)) (by yohimik, Claude Opus 5.5)
  The Go example only showed scripts that turn the workspace off, so a
  repository that tests through go.work had no documented setup. Describe
  both ways: what go test builds against in each, why go mod tidy needs
  the provider's tag either way, what happens to go.sum and go.work.sum,
  and how to combine a workspace test with a release-time test that has
  no workspace. The autoVersion page now uses plain go mod tidy, which
  ignores go.work.

  Point npm users at the npm workspace setup instead of only at pnpm, and
  show the .NET ProjectReference alternative to restoring from a feed.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.23): 1.11.0-rc.22 -> 1.11.0-rc.23
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.22): 1.11.0-rc.21 -> 1.11.0-rc.22
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.22): 1.11.0-rc.21 -> 1.11.0-rc.22
- [experiments](https://github.com/yohimik/dispat/releases/tag/tests/experiments/v0.1.0-rc.3): 0.1.0-rc.2 -> 0.1.0-rc.3

### Authors

- yohimik
- GPT-6.2 Sol
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.17 (2026-12-30)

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

- accept task ids as experiment record entry names ([e12b475](https://github.com/yohimik/dispat/commit/e12b4757c10823c74bf9516dd88c343ad909215d)) (by yohimik, Claude Opus 5.5)
  The first experiments release stopped after its release campaign, while
  turning the measured records into public attachments. Each execution
  measurement names its tasks `<package>:<stage>` (core:build, leaf01:publish),
  and those names are the keys of the analysis inputs. The public projection
  allowed no colon in an entry name, so it refused every such record.

  An entry name may now carry one colon followed by a stage word. The stage
  holds no slash, so a Windows drive path, a URL and anything else whose colon
  starts a path are still refused, as are the private values, `..` and a
  leading slash that were refused before.

- feature planning time savings in the hero ([c5964f0](https://github.com/yohimik/dispat/commit/c5964f0d8e842b6cff498b338779abb452c37338)) (by yohimik, GPT-6.2 Sol)
  Use the token slide’s percentage layout for measured planning savings.
  Keep the measured planning and release times with their conditions.

- lead the home hero with measured speed ([3711cda](https://github.com/yohimik/dispat/commit/3711cdac783b8c21b8988d2afd46c762bb9e3d32)) (by yohimik, GPT-6.2 Sol)
  Add planning and release timings with their fixture and command caveats.
  Put the speed slide first, ahead of tokens, recovery and the theorem.

- document the timing of the selected deployment in Next ([eb3894e](https://github.com/yohimik/dispat/commit/eb3894e47d16099f5bf13882f24044e788fba1c4)) (by yohimik, GPT-6.2 Sol)

- attribute experiment measurements to their release ([d05049a](https://github.com/yohimik/dispat/commit/d05049a2acac6bf1690ab7d27512710e8cd28dfa)) (by yohimik, GPT-6)
  Use the experiments manifest to identify the source of published
  figures. Keep the report stamp for local records without a manifest.

- reuse experiment records measured on older Alpine versions ([76267b8](https://github.com/yohimik/dispat/commit/76267b8c05ecea8e44f92b9db04fc9aabde13c05)) (by yohimik, GPT-6)
  Verify the experiments release selected by the plan and label the
  actual measurement version beside the figures. Add a note when the
  documented Alpine version is newer.

- publish versioned experiment records ([8261de4](https://github.com/yohimik/dispat/commit/8261de42e4d489ed4d535cbc97b76f911d75f900)) (by yohimik, GPT-6)
  Publish a sealed release with measurement identities and reuse unchanged
  campaign archives. Have docs verify the exact planned release before its
  test report and display where each campaign was measured.

- clarify which miner case step spends no gas ([07a36da](https://github.com/yohimik/dispat/commit/07a36daed07cb6f50a571a4a34a1b82dc501dbf5)) (by yohimik, GPT-6)

- document fee bumps and the complete signer journal ([3e9b796](https://github.com/yohimik/dispat/commit/3e9b796e1612bd3b0402d11ec0e9e08c6fe38f4d)) (by yohimik, GPT-6)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.22): 1.11.0-rc.21 -> 1.11.0-rc.22
- [experiments](https://github.com/yohimik/dispat/releases/tag/tests/experiments/v0.1.0-rc.2): 0.1.0-rc.1 -> 0.1.0-rc.2

### Authors

- yohimik
- Claude Opus 5.5
- GPT-6.2 Sol


## packages/docs/v1.11.0-rc.16 (2026-12-29)

### Fixes

- correct ecosystem release examples ([b18a080](https://github.com/yohimik/dispat/commit/b18a080776e3272f462a8907815250224b10087b)) (by yohimik, GPT-6.2 Sol)
  The examples left gaps in package versioning, dependency resolution,
  and release checks. Update the paired examples to show which commands
  belong in each stage and which inputs they use.

- document same-run go module publication ([2dc2f98](https://github.com/yohimik/dispat/commit/2dc2f98890fc1945f33eac1d7c3e0771601528b6)) (by yohimik, GPT-6.2 Sol)
  Go consumers need the provider's new tag during lockfile refresh and
  testing. Show when to push that tag, how to set the publication wait,
  and how to reconcile each module's dependencies after version updates.

- preserve the run hooks heading anchor ([783ca1c](https://github.com/yohimik/dispat/commit/783ca1c30305ff99d48ef65021d55d3e66e6fdf9)) (by yohimik, GPT-6)
  Give the renamed heading its existing fragment identifier so links
  from webhooks and release steps still reach the same section.

- explain signed dependency decision recovery ([69cc507](https://github.com/yohimik/dispat/commit/69cc507615bde48a7ca750d6b22c8b4efde188a8)) (by yohimik, GPT-6)
  Distinguish receipt-based resolution from a signed dependency that
  makes the exact waiting proposal stale. State the durable ordering
  requirement and identify the partial and final dependency logs.

- explain recovery from conflicting settlements ([088a68a](https://github.com/yohimik/dispat/commit/088a68a7500142bf09fcbcdd8e95ee0092306b63)) (by yohimik, GPT-6)
  Scope prerequisite advice to prerequisite failures. Preserve the
  signed evidence and investigate conflicting entries before retrying
  when settlement replay stops or a node quarantines the run.

- clarify decision wait and settlement diagnostics ([43b94f7](https://github.com/yohimik/dispat/commit/43b94f77fad2ee9e76f293d35d8fd1302a0d9605)) (by yohimik, GPT-6)
  Keep a later failure pending when a delayed receipt resolves only
  part of a wait. Document local E228, describe native diagnostic
  classification, and cover conflicting repeats beyond pickups.

- align failure and recovery references with dispat ([7ed98cb](https://github.com/yohimik/dispat/commit/7ed98cbfb187c05c8cdf63b8274c895461423864)) (by yohimik, GPT-6)
  Describe the admission and decision wait bounds, completed lock
  cleanup and receipt recovery. Document the retirement command and
  its exact lock proof, fleet hook order and the diagnostic categories.

- expand release hashtags outside Discord ([1f1a313](https://github.com/yohimik/dispat/commit/1f1a313e39b3b9019ff26c503eeed3df3854bfab)) (by yohimik, GPT-6)

- render version-seeded comic covers for RC and stable announcements ([75a502d](https://github.com/yohimik/dispat/commit/75a502dbdb1e030e97b6f0671fcd82184b1a4abf)) (by yohimik, GPT-6)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.21): 1.11.0-rc.20 -> 1.11.0-rc.21
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.20): 1.11.0-rc.19 -> 1.11.0-rc.20
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.20): 1.11.0-rc.19 -> 1.11.0-rc.20

### Authors

- yohimik
- GPT-6.2 Sol


## packages/docs/v1.11.0-rc.15 (2026-12-29)

### Fixes

- state when a fleet release can publish twice ([7e99521](https://github.com/yohimik/dispat/commit/7e99521d0089d026ab6727e713c0d823e3cd493b)) (by yohimik, GPT-6)
  Explain how visible receipts and release tags protect verified retries.
  Document the stale checkout and pre-receipt stop cases and the recovery
  checks operators can use before clearing a stranded lock.

- qualify the fleet lock refusal list ([8557fd7](https://github.com/yohimik/dispat/commit/8557fd7a1c200b59a10a36d97333ae6954481e8d)) (by yohimik, GPT-6)
  A refused lock acquisition lists repositories whose remote confirmed its
  lock. A remote that could not be read may still hold one. Ask readers to
  check unreachable remotes when they become available before retrying.

- make the control-repository example release from a CI checkout ([2365b22](https://github.com/yohimik/dispat/commit/2365b2243d2d491860494a4539813ef3c27d65ee)) (by yohimik, Claude Opus 5.5)
  The example control file on the control-repository page and in
  dispat.example.control.yaml gave the sources that inherit the control's
  commit policy no branch to push on, so a CI checkout, where every source
  is detached, was refused with E337. The control's commit policy now
  names branch: main.

  The fleet pages now say what a release does: record settings and the
  branch guard are checked for the whole fleet before the first package
  publishes, tag-only sources push their tags, commit hooks run per
  repository around the records they name, and a refused fleet lock lists
  every repository whose remote holds one.

- explain the admission warning after restart ([90f302f](https://github.com/yohimik/dispat/commit/90f302fd00183c5a41710593addc82b17050caf8)) (by yohimik, GPT-6)
  Describe the warning's first-node lifetime and the elapsed lower bound
  shown after a restart when the earlier activity time is unavailable.

- show the hero carousel controls from the first paint ([9fe11a8](https://github.com/yohimik/dispat/commit/9fe11a81568d2567731ed8cd7dcfec1f720931b6)) (by yohimik, GPT-6)
  Use the browser's motion and scripting preferences to show usable
  controls in the served page. Carry early button presses into hydration
  once and keep rotation suspended until the carousel takes over.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.20): 1.11.0-rc.19 -> 1.11.0-rc.20
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.19): 1.11.0-rc.18 -> 1.11.0-rc.19
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.19): 1.11.0-rc.18 -> 1.11.0-rc.19

### Authors

- yohimik
- GPT-6
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.14 (2026-12-27)

### Fixes

- cite the two-machine scheduling limit in the hero ([8383cf1](https://github.com/yohimik/dispat/commit/8383cf1d759b384f38e476946e27f23058e2396c)) (by yohimik, GPT-6, Claude Fable 5.2)
  Explain why even two identical machines can make the fastest
  nonpreemptive schedule hard to find. Link to the result for
  independent jobs from the scheduling slide.

- honor existing focus and hover when the carousel loads ([e8d8e28](https://github.com/yohimik/dispat/commit/e8d8e289b9d943ce0e517d7df1631ac4cf966480)) (by yohimik, GPT-6, Claude Fable 5.2)
  Capture focus, hover and the motion preference when the carousel
  hydrates. Wait for those conditions before starting automatic rotation.

- add the release review carousel to the home hero ([ec25d5f](https://github.com/yohimik/dispat/commit/ec25d5f67b5953ef19e25b8ffec07c8739226a01)) (by yohimik, GPT-6, Claude Fable 5.2)
  Show release recovery and reproducible input token counts alongside
  the scheduling objective. Keep the panel height steady across slides
  and support navigation by keyboard, touch and timed rotation.

- document cleanup of docker tasks after a crash ([c7629af](https://github.com/yohimik/dispat/commit/c7629af88c46bb5f317217d3feaa9c16cf542ee5)) (by yohimik, GPT-6, Claude Fable 5.2)
  Describe the owner labels and when a later dispat process can remove
  containers and temporary environment files left by a dead owner.

- say that a task nobody claimed holds no slot ([ac6ef94](https://github.com/yohimik/dispat/commit/ac6ef940b941c5f52e0fb2923136417dd2469960)) (by yohimik, GPT-6, Claude Fable 5.2)
  The page said an unclaimed compute task could be withdrawn and made
  ready again, and that proof an unclaimed offer could no longer be
  claimed frees a slot. Both described the explicit offer, which no
  release runs any more: a node reserves its slot when it claims a task,
  so an unclaimed task holds none, and a claimed task's slot is freed by
  its result or an acknowledged cancellation.

- describe stage placement as the signed task graph runs it ([1e53158](https://github.com/yohimik/dispat/commit/1e53158c6ca9259ab8dd48fb303a6bb3fdc51f4f)) (by yohimik, GPT-6, Claude Fable 5.2)
  The architecture page said the executor asks the coordinator whether to run a
  stage frame here or place it on another node, and that a sweep task asks the
  coordinator to place it. The distributed execution page said the node that
  built a package is asked first for its test, that a test frame kept on the
  orchestrator installs nothing, that an older worker leaves a task unclaimed
  until it is placed again, and that nodes on different releases always refuse
  each other. Every stage frame and sweep task is a task of the signed graph that
  a node of the run claims, the first node's own pickup installs outputs into the
  checkout it materializes, and only a node that reads another bootstrap protocol
  or compiles another task graph refuses the run before any task runs.

- use choreographer for execution roles in the guides ([2fb441e](https://github.com/yohimik/dispat/commit/2fb441e23f356db5cb125249a091a82bccf28360)) (by yohimik, GPT-6, Claude Fable 5.2)
  Use choreographer for nodes that serve delegated work and orchestrator
  for the node that starts the run. Use execution node when either role
  can act. Explain publication, placement, admission and return-channel
  requirements. Preserve existing links and executable examples.

- document how to use the marketplace for free ([0d62c0d](https://github.com/yohimik/dispat/commit/0d62c0d4d80e80e9cf0e5f258a3e228fa41ed5bd)) (by yohimik, Claude Opus 5.5)
  The marketplace overview now says how a project and pinned miners work for
  free: the configuration of each side, that no wallet, RPC endpoint or
  balance is needed, the shapes free work takes, what happens to a silent
  miner, what a miner that also serves paid projects still reads, which
  versions a free quorum needs, how a miner opts in or out, and what free
  work gives up compared with bonded jobs. The mining configuration page says
  that an unclaimed free quorum can fall back to local work.

- say how a clone of a linked fleet composes and correct the fleet pages ([691fe95](https://github.com/yohimik/dispat/commit/691fe95dfa6567618bc56eaf309c09f06b11ee7f)) (by yohimik, Claude Opus 5.5)
  The fleet pages now tell a fresh clone to run `dispat compute --init`, and the
  CI checkout section is built around that command instead of the action's
  `submodules` input, which leaves nested links empty and pins back-links before
  their link commits. Status and release say what a stale linked checkout does.

  Also corrected: a tag-only control fleet keeps its tags local, the next run
  reads only tags reachable from each pin, the recoveries for a refused source or
  control push, a command started inside an imported source, per-package release
  commits, `$GITHUB_REPOSITORY` for sources and peers, the per-peer lock bypass,
  W331 and E332 in the diagnostics, run hooks in a fleet, and twenty ecosystems.

- say when a sweep with remote workers opens its return listener ([b5744bf](https://github.com/yohimik/dispat/commit/b5744bf4ecc661b1f885b8be40130ec6d33143d7)) (by yohimik, Claude Opus 5.5)
  The run page said the listener opens while the plan is computed. That is
  usual, not certain: in one traced run it started 1.8 ms after the plan
  was fixed, and a plan that fails or an interrupt can now keep it from
  opening at all. The page now says what is guaranteed: once the run
  identity is durable and before anything signed is written.

- say how a node's cache repairs a loose object file it finds cut ([610bbd5](https://github.com/yohimik/dispat/commit/610bbd5b3dc67dd2d2b1f39d83fc42483318f601)) (by yohimik, Claude Opus 5.5)
  The choreographer page now says that a node writes a cut loose object of
  its cache again when it writes the fetch itself, and that a fetch git
  writes runs as for any repository. When git fails naming such a file,
  the node removes it and runs the fetch again with fetch.unpackLimit=1
  and --refetch, while each run names a file, at most 8 times. It says
  how later fetches refetch until what a failed one removed is back, and
  when they stop. A third open case is named: a damaged blob that a small
  fetch git writes brings again, which git does not read. The execution
  page says the same in short.

- say what the coverage figures leave out in the docs ([43757af](https://github.com/yohimik/dispat/commit/43757afb080518c773e822a84ffaee17059aca4a)) (by yohimik, Claude Opus 5.5)
  The coverage page, CONTRIBUTING and the integration suite's README now
  say that the figures leave out the generated contract bindings, the
  fake chain node and the tools module, and why. The test plan row for
  the fake node's instrumentation no longer says its packages stay in the
  integration denominator. The site reads the report's new excluded list
  and names each group with its statement count under the totals; a
  report from before the list renders as it did.

- describe reading C of the distributed build comparison ([3a6ec56](https://github.com/yohimik/dispat/commit/3a6ec56701075516f8c6c39a66d9b4bc07455e6f)) (by yohimik, Claude Opus 5.5)

- take each tool's figure from its fastest split or one-machine run ([e21c500](https://github.com/yohimik/dispat/commit/e21c500233a54df62aa4f1d8837f0ed7d827fbc4)) (by yohimik, Claude Opus 5.5)

- read evidence repetitions and empty deliveries in mode records ([485cadb](https://github.com/yohimik/dispat/commit/485cadb65ab7979c20db4b61aa9c14ad7ea3e6f1)) (by yohimik, Claude Opus 5.5)

- show how each mode row got its source and outputs ([e56cc57](https://github.com/yohimik/dispat/commit/e56cc5774bfb112e9032193fd76fbec1328562cf)) (by yohimik, Claude Opus 5.5)

- name Go 1.27 and macOS 13 as the minimums in the docs ([c761f55](https://github.com/yohimik/dispat/commit/c761f55d93a815ebc416c169ce9cf2003aa1689a)) (by yohimik, Claude Opus 5.5)
  Installing from Go source needs Go 1.27 or later now that the dispat
  module declares it, and the macOS binaries built with Go 1.27 need macOS 13
  Ventura or later. The getting-started page says both, and the config
  module's page names Go 1.27 as its minimum, as its README does.

- write the kit config page against kit v1.0.0-rc.2 ([27f6256](https://github.com/yohimik/dispat/commit/27f62562ca2e5fdd929799d7ac752d13be83a368)) (by yohimik, Claude Opus 5.5)
  The Go config page's examples are now written against kit
  v1.0.0-rc.2, the version dispat builds with. Its "Moving to kit" table
  gives PrepareEdits its rc.2 shape, adds the error types that are now
  built with New constructors and read through methods, and the list of
  behaviour changes says that a refused `$ref` arrives as a typed error
  a program can word itself.

- run the gate scope of the mode campaign in the candidate lanes ([2d0dc1c](https://github.com/yohimik/dispat/commit/2d0dc1c2d128895ec263250d9ca8e15664e6b429)) (by yohimik, Claude Opus 5.5)

- name the default compute topology chain in the docs ([48817cd](https://github.com/yohimik/dispat/commit/48817cdd84004ff1e768e623951636cb548fc8a9)) (by yohimik, Claude Opus 5.5)
  The compute reference, the choreographed fleet page and CONTRIBUTING now
  use `--topology chain`, and the compute reference says the old spelling
  fails with a pointer. CONTRIBUTING also stops describing the joining of
  groups at their centres, a rule the chain topology replaced.

- mark hybrid and interpretation as experimental in the docs ([f1c2c4c](https://github.com/yohimik/dispat/commit/f1c2c4ce3ff9a7fae814acdef3669744e1401ba6)) (by yohimik, Claude Opus 5.5)
  The 1.11 line puts its work into compilation. A shared admonition now
  says on every page where a reader chooses or configures a distribution
  mode that hybrid and interpretation are experimental, that compilation
  is the default and the supported mode, what experimental means there,
  and what to do. The mode list and the mode table label both modes, the
  table recommends compilation for every workload, and the choreographer
  page, the experiments page and the home page carousel say it in one
  sentence.

- compare distributed builds like for like in the docs ([a7a562c](https://github.com/yohimik/dispat/commit/a7a562c7fd0d891a45df0224934a4ec81d4c57e2)) (by yohimik, Claude Opus 5.5)
  The published comparison counted an npm start for every task of Nx,
  Lerna and Turborepo and none for dispat. The pages now say which rows
  ran which command line, give the 3ea54315 figures in both readings,
  npm run build for every tool and each tool's cheapest start, and state
  that dispat finished after Turborepo in every shared cell in both.

- run every mode cell tool through the same command line and its cheapest start ([270f9ef](https://github.com/yohimik/dispat/commit/270f9ef41a84aa62b7a7bcd9f8e2a47315ef2462)) (by yohimik, Claude Opus 5.5)
  The mode cells ran dispat's holds through sh -c and every other tool's
  through npm run build, so the comparison counted npm's start against the
  others only. Each row now records the runner that started its tasks:
  dispat also runs npm run build in the shared cells, Turborepo also runs
  through bun, and Nx through nx:run-commands without npm. The report and
  the docs table say per row what each task runs as, and the plan digest
  check compares digests within one runner.

- point the docs at kit's config library ([be8c7eb](https://github.com/yohimik/dispat/commit/be8c7eb95e5bb19f647d6ef7ad49b335eba29eec)) (by yohimik, Claude Opus 5.5)
  The Go package pages, the API overview, the configuration overview,
  the architecture's module map, the README and the contributing guide
  name github.com/yohimik/kit/pkg/config as the loader dispat reads its
  configuration with, and describe pkg/config as deprecated. The config
  page's examples use kit's shapes, and its "Moving to kit" section
  lists every changed shape, EnvBinding and watch.Options included, and
  the behaviour changes a program meets.

### Authors

- yohimik
- GPT-6
- Claude Fable 5.2


## packages/docs/v1.11.0-rc.13 (2026-12-25)

### Fixes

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

- say what a choreographer does with a ref lock git left behind ([eebcce0](https://github.com/yohimik/dispat/commit/eebcce0def047350607bd55cd45305fb132b4b20)) (by yohimik, Claude Opus 5.5)
  The choreographer page gains a "Ref locks" paragraph. A fetch the worker
  stops removes the locks it left, so a drain that fetches those branches
  again still lets a signalled worker exit 0. Locks another ended process
  left, packed-refs.lock and packed-refs.new among them, are removed once
  ten seconds old: on startup, by the fetch they block and before each
  idle compaction. It says what is logged at which level, and that a cache
  already in the reftable format keeps working but is not covered. The
  distributed execution page quotes the stop warning of a ref transaction
  session as it now reads.

- name Nx 24.2.1 among the tools the comparison covers ([2452f5e](https://github.com/yohimik/dispat/commit/2452f5ee7587c30adb46ae08ea64edb13738603a)) (by yohimik, Claude Opus 5.5)
  The comparison page lists the versions the experiments run. The rows
  measured at commit 084e7d5f keep naming Nx 24.1.1, which ran them.

- name the mailbox access field of the worker started line ([7f1b5e0](https://github.com/yohimik/dispat/commit/7f1b5e09174d75a117cc37e1130dc7c09bdc12d4)) (by yohimik, Claude Opus 5.5)
  The `worker started` line now says in `mailboxAccess` whether the
  worker reads its mailbox in place or through the git transport.

- list store settings and unpack limits among the warned reasons ([980b488](https://github.com/yohimik/dispat/commit/980b488f508f45609d1f72405c28bfb8fc792b93)) (by yohimik, Claude Opus 5.5)
  A store setting such as core.sharedRepository, GIT_CONFIG and an unpack
  limit that keeps every transfer as a pack are now warned about once.
  The page listed them among the debug reasons.

- name the warning of a failed maintenance of the checkout ([d6b41d8](https://github.com/yohimik/dispat/commit/d6b41d8e99805bc0dd7f509bfe2f2319c8cfd524)) (by yohimik, Claude Opus 5.5)
  A failed maintenance after a fetch in place now warns that it was the
  checkout's, with the checkout in `dir`.

- say when the mailbox watch warns about a reason again ([45259b2](https://github.com/yohimik/dispat/commit/45259b258a0cddad2c562719216180cbbecfe415)) (by yohimik, Claude Opus 5.5)
  The watch warns again about a reason that comes back after the mailbox
  was watched for ten minutes or more.

- name the reason field of a checkout made after the claim ([e62e759](https://github.com/yohimik/dispat/commit/e62e75904e45f2ea4192474de396c0f3533b61cf)) (by yohimik, Claude Opus 5.5)
  The line `task checkout is materialized once the claim is confirmed`
  gives its reason in `reason`, as the lines beside it do.

- name the bounded field of the settlement wait line ([561f623](https://github.com/yohimik/dispat/commit/561f62376b7d5bdc77e5f1005ea7e4b3268fb764)) (by yohimik, Claude Opus 5.5)
  The line of a Result's wait for earlier settlements now says in
  `bounded` whether the wait ended at its bound.

- say that the mailbox watch warns with its reason when it is off ([ae967f6](https://github.com/yohimik/dispat/commit/ae967f6f93a7ea99d208318435469038d1cacf04)) (by yohimik, Claude Opus 5.5)
  A worker whose path mailbox cannot be watched warns once with the
  reason, such as the entry bound. The page did not say the watch logs
  why it is off.

- say that a path mailbox that cannot be read in place warns ([2d246d8](https://github.com/yohimik/dispat/commit/2d246d8cc6474e8fb8e0197436845ea30eedc460)) (by yohimik, Claude Opus 5.5)
  A mailbox named by its path that cannot be read in place is now a
  warning with the reason, and a trace line when a later judgement finds
  the same one. The page listed what is found at open among the debug
  reasons and said the line repeats each minute.

- say that repeated hand-overs of a path mailbox log at trace ([54f94ab](https://github.com/yohimik/dispat/commit/54f94abc9ac623238855d9d92e806c0be33a92c0)) (by yohimik, Claude Opus 5.5)
  An operation handed to the git transport is logged at its level the
  first time for each operation and reason, and at trace after it. The
  page said each operation logged its line.

- say that a stopped write with a transaction open is a warning ([d333583](https://github.com/yohimik/dispat/commit/d333583f6dada079b769139b75ee4178bb427315)) (by yohimik, Claude Opus 5.5)
  dispat now warns when it stops its own git process while a ref
  transaction is open, with the refs and the lock files it still found,
  and says what to delete. The page quoted the old debug line.

- say that a mailbox named by a URL gets the transport line once ([e1cf595](https://github.com/yohimik/dispat/commit/e1cf5952f253d794aea29ca4ea16182722b7183b)) (by yohimik, Claude Opus 5.5)
  A process now says once, at debug, that a mailbox named by a URL is
  reached through the git transport, with the reason it is not an absolute
  path. The page said such a mailbox got none of these lines.

- say that a reference-transaction hook sends path mailbox writes to git ([7cdcfc1](https://github.com/yohimik/dispat/commit/7cdcfc1b3c72657be5b3f15b249e1d30173010f7)) (by yohimik, Claude Opus 5.5)
  The list of reasons an operation on a mailbox named by its path goes
  through git gains the mailbox's reference-transaction hook, for writes,
  and the checkout's, for fetches, with why: git hands that hook each
  verify line of a transaction in place as a delete.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.19): 1.11.0-rc.18 -> 1.11.0-rc.19
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.18): 1.11.0-rc.17 -> 1.11.0-rc.18
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.18): 1.11.0-rc.17 -> 1.11.0-rc.18

### Authors

- yohimik
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.12 (2026-12-24)

### Fixes

- say in place, not in process, for the path mailbox's Git work ([a6506c3](https://github.com/yohimik/dispat/commit/a6506c3322ad84a2bfe652685ece5bde1270e7db)) (by yohimik, Claude Opus 5.5)
  The architecture table said a path mailbox is read and written in
  process, but its refs move through a held-open git update-ref --stdin
  and its settings are read with git config: what it skips is the
  transport. It also said a larger output set goes through git, where a
  set with a link, a nested repository or a name git judges by its own
  rules does too. The rows now say in place and any other set.

- complete the path mailbox warning and checkout ahead details ([a2696c7](https://github.com/yohimik/dispat/commit/a2696c79793550f87a697444b8c7ae8ad0b7b257)) (by yohimik, Claude Opus 5.5)
  A core.hooksPath that only git can expand gets the same warning as a
  receive hook, but the endpoint section's warning list left it out. The
  task checkout paragraph named core.fsmonitor where only a value git
  reads as true moves the checkout after the claim. The quoted held event
  request line had been split over two source lines. The stale lock
  paragraph now also names packed-refs.lock, which a delete or a
  git pack-refs stopped mid-way can leave, since the page advises running
  git pack-refs --all in the mailbox.

- narrow what the benchmark pages say a mailbox read in place covers ([3d90f7e](https://github.com/yohimik/dispat/commit/3d90f7e2d7d1b1b3960da80148a3386e16be5998)) (by yohimik, Claude Opus 5.5)
  Four sentences said more than the code does. A remote mailbox slows only
  how an idle worker learns of a probe or a new run: inside a run, tasks
  come through the held event request whatever the mailbox. The LLVM
  fixture's coordination reads and writes happen in place, but an output
  set over the endpoint copy limits still goes through git push and git
  fetch. A hand-made split pays its tool's cost per task, only no
  coordination. And the mode table's dispat columns hold for a mailbox
  read in place only, which "depend on it" left ambiguous.

- wrap and split the path mailbox and settlement sentences ([6bd8162](https://github.com/yohimik/dispat/commit/6bd816255d68abfee033350e972b45d536e8c0b1)) (by yohimik, Claude Opus 5.5)
  The Writes item of the endpoint section ran past the file's 120
  columns, its For a write case joined six clauses with semicolons, and
  the settlement wait was one sentence of more than 45 words. The Writes
  item is wrapped again, the write case is a nested list with one reason
  per item, and the settlement sentence is three. Two paragraphs added
  earlier in this series keep each quoted log line on one line.

- say which Git work the architecture runs in process ([2efba0c](https://github.com/yohimik/dispat/commit/2efba0ca94448a668c0e5613b29ccf7fd4e2994b)) (by yohimik, Claude Opus 5.5)
  The package table still said gitx shells out to git for everything. A
  mailbox named by its path is read and written in process, each store a
  distributed run coordinates through keeps one git cat-file --batch for
  its small objects and ends it after two idle seconds, and a task's
  output set of at most 256 regular files and 8 MiB with plain names is
  captured without git. The gitx and execution rows now say so.

- say how to clear a ref lock a killed write left in a mailbox ([edab941](https://github.com/yohimik/dispat/commit/edab9413cd7a6f03c636d2a86e001e6b2bbe9e90)) (by yohimik, Claude Opus 5.5)
  A git process killed during a write, or a machine that lost power, can
  leave refs/heads/<branch>.lock in the mailbox, and every later write to
  that branch fails until someone removes it. No page said so. The cleanup
  section now describes git's error, the debug line dispat logs when it
  had to stop its own ref transaction on a path mailbox, and the remedy:
  check that nothing uses the mailbox, then delete the file.

- name the log lines that tell how a mailbox is reached ([244604a](https://github.com/yohimik/dispat/commit/244604a9d1ef4a2ab0e741a47224cd975fc86859)) (by yohimik, Claude Opus 5.5)
  No page quoted a line an operator could search for to learn whether a
  path mailbox was read in place or went through git, and none said how
  to rule the in-place path out. The endpoint section now quotes the debug
  lines of the judgement, of a write in place, of an operation handed to
  git and of the worker's watch, says that a URL mailbox gets only the
  last of them, and says to name the mailbox by its file:// URL to rule
  the in-place path out. What to watch for points there, and says that a
  pre-push hook in the orchestrator's checkout sends every path mailbox
  write to git push and runs for every coordination push.

- say that a fetch in place runs the checkout's maintenance ([6760935](https://github.com/yohimik/dispat/commit/67609354d02b942285f273b5aa5dcb4cdbac6a74)) (by yohimik, Claude Opus 5.5)
  A fetch from a path mailbox runs git maintenance run --auto in the
  checkout afterwards, as git fetch does, paced to once a minute per
  repository like the mailbox's own maintenance. The endpoint section
  covered only the maintenance after a write. It now names both and the
  pace, and the paragraph is wrapped at the file's width again.

- say where a path mailbox has to live and when it is judged ([38bc58b](https://github.com/yohimik/dispat/commit/38bc58b210467f610156dcbd19fcb14fe5a271e0)) (by yohimik, Claude Opus 5.5)
  The endpoint section did not say that a path mailbox belongs on a local
  file system, that every node must name it by the same path, or that a
  path git cannot open yet is judged again only after a minute. The reads
  in place rely on file times, sizes and identities a network file system
  client may cache, and the run refuses links that name the mailbox by
  different strings. The section now says to keep the mailbox on a local
  file system, to mount it at one path in every container, to use a URL
  for a mailbox on a network file system, and to create the mailbox before
  the nodes start.

- drop the Windows cases from the path mailbox exceptions ([9085e7c](https://github.com/yohimik/dispat/commit/9085e7c073e5ec2c9f79788e7ccd2ff7e6aa697a)) (by yohimik, Claude Opus 5.5)
  The endpoint section listed a node on Windows, and one on neither Linux
  nor macOS, among the cases that send a path mailbox operation to git.
  The same page says distributed execution is refused on Windows before
  any task effect, and distributed nodes run on Linux and macOS only, so
  no node reaches those cases.

- give the path mailbox watch's real pace and its bound's remedy ([752e6b2](https://github.com/yohimik/dispat/commit/752e6b2ef3011367151993ea9627f236ef5a46f3)) (by yohimik, Claude Opus 5.5)
  The worker section said a worker looks at a local mailbox's ref files
  ten times per poll period and sees a run within a few milliseconds. The
  look period is a tenth of the poll period, bounded to 5 and 250 ms, so
  an idle worker on its five-second rhythm looks every 250 ms and sees a
  probe within that. The section now says so and splits the backoff
  sentence in three.

  The watch stops at 1024 entries under refs/heads, which a reused mailbox
  reaches, because a run's task, ledger and slot branches stay after it.
  The page now says that git pack-refs --all between runs brings the watch
  back, and the What to watch for bullet no longer points at a retention
  cleanup no page describes: dispat does not remove those branches.

- name the path mailbox reasons that get a warning ([b17c23b](https://github.com/yohimik/dispat/commit/b17c23b7db7f38085ed9b0e56a4f5b68414e9469)) (by yohimik, Claude Opus 5.5)
  The endpoint section promised a warning once per reason for a hook, a
  setting, linked worktrees or a shallow repository. A store setting such
  as the core.sharedRepository that git init --shared writes, GIT_CONFIG,
  an unpack limit and what is found when the path is first opened get the
  debug line only, and the warning is once per mailbox handle, not per
  process. The section now lists which reasons warn the first time and
  which are logged at debug only.

- say what else a worker warns about with W244 ([1edefcb](https://github.com/yohimik/dispat/commit/1edefcbbf1a3e3693e4735c8771eb2f46416e879)) (by yohimik, Claude Opus 5.5)
  W244 also marks a task checkout, task folder, staging folder or
  temporary index a node could not remove, and an output an install could
  not move back. The diagnostic code rows named only retained refs and
  stray writes. Both rows now name the cleanup a node could not finish.

- say where a worker makes its task checkouts and when ([fbaeba3](https://github.com/yohimik/dispat/commit/fbaeba3a5e6a240538c578e1fb3058251e013441)) (by yohimik, Claude Opus 5.5)
  No page said that a worker makes a task's checkout while the claim is
  confirmed, when it declines to, or what the info line it then logs
  means, and the state folder list left out tasks/ and pickups/. A node
  with git-lfs installed prints that line on its first task.

  The choreographer page now lists both folders and has a paragraph on
  task checkouts: made while the claim is confirmed, removed after the
  result is sent, kept when the command could not be proved stopped,
  W244 when a removal fails, worktree records pruned at the first removal
  and after a failed one, two checkouts per slot during a hand-off, and
  the settings and hooks that move the checkout after the claim with
  the line task checkout is materialized once the claim is confirmed.

- date the Git process count per task of a growing run ([a72e7e7](https://github.com/yohimik/dispat/commit/a72e7e75e53198cdc1d23a3800e173a36e739949)) (by yohimik, Claude Opus 5.5)
  The page gave 143 to 180 Git processes per task with no date, beside the
  5.5 to 8.1 the mode cells count at commit 084e7d5f. The first figure was
  measured on 2026-12-16 over a file:// mailbox, before the shared object
  reader, the mailbox read in place and the in-process output capture. The
  bullet now says so and names the 084e7d5f figure beside it. The figures
  were not measured again.

- say the mode cells read their mailbox in place ([4e176d5](https://github.com/yohimik/dispat/commit/4e176d53bf9b64be76cc5cb45ee7cd36f7f39ffe)) (by yohimik, Claude Opus 5.5)
  Since commit 4a023d58, an ancestor of the measured 084e7d5f, every node of
  the mode cells and of the LLVM build names the mailbox by its absolute
  path, so dispat reads and writes it in place, without git push, git fetch
  or git ls-remote. The experiments page still said every origin is a
  file:// repository, and neither the distributed execution page nor the
  comparison table said where the mailbox was. A reader whose mailbox is
  hosted could take the table for theirs.

  The pages now say that the dispat columns, Git process counts, hand-off
  times and times to the first build of the 084e7d5f cells depend on the
  in-place path, that a mailbox over https, ssh or file:// starts a Git
  process for each coordination read and write and a hosted one adds a
  round trip to each, and that the 48dea18d figures and earlier campaigns,
  the LLVM build included, used the file:// URL.

- make the distribution prose agree with the mode table ([de27a5f](https://github.com/yohimik/dispat/commit/de27a5fafb09a461cd3503d25ef8ab6840f8f080)) (by yohimik, Claude Opus 5.5)
  The opening of the distributed execution page still said a distributed
  run was about a second slower than a fixed hand-made split, and the
  even-durations bullet said the static split finishes first. The table of
  commit 084e7d5f has dispat ahead of Nx's and Lerna's splits in every cell
  they ran and Turborepo ahead in every cell it ran. The opening now gives
  about 0.4 to 0.9 seconds ahead of Nx and Lerna and 0.02 to 0.35 seconds
  behind Turborepo in wide and chain, the bullet names Turborepo's 0.16 s
  and 0.17 s lead in wide and long, and the differences in chains follow
  the rounded table: 0.37 s and 0.31 s.

- give the distribution modes' cost as measured at commit 084e7d5f ([7c759d4](https://github.com/yohimik/dispat/commit/7c759d40dbe4c325fd0de60eed41271e000743e5)) (by yohimik, Claude Opus 5.5)
  The distributed execution page quoted the mode cells of commit 48dea18d
  and an interpretation sweep of a16684af. The engine commits since then
  changed those figures a lot, and the cells now run Nx 24.1.1, Lerna
  10.1.3 and Turborepo 2.11.17. The page now gives the campaign recorded
  at 084e7d5f on the same arm64 Mac under Docker: the median of three
  repetitions per mode and tool, one campaign. Turborepo has a column,
  which names its one-machine figures where those were its fastest. The
  LLVM figures, which were not measured again, are dated to 48dea18d in
  a sentence.

  The prose follows the data. Hybrid is within 0.06 s of compilation in
  every cell. Interpretation is 0.09 s to 0.33 s slower, starts its first
  task 0.01 s to 0.06 s later, and starts 1.2 to 1.5 times as many Git
  processes per task on the executors and fewer on the first node. All
  three modes finish before Nx's and Lerna's best run in every cell, and
  after Turborepo's best run in every cell, by 0.02 s in chain to 0.38 s
  in chains in compilation. The page also says what the harness's static
  splits do not do. The VM table of the changes between the two commits
  stays, as the history of how the figures moved. The experiments page
  and the comparison table no longer say that dispat loses the short-task
  cells to every split, and they quote the 084e7d5f figures.

- say which publish failures keep the release lock ([748e713](https://github.com/yohimik/dispat/commit/748e713411837f3aaecc11188565ff1e0a8c1d01)) (by yohimik, Claude Opus 5.5)
  The release lock page said a publish-script error from a live process
  does not by itself retain the lock. It does, in a distributed run as in
  a local one: a publish command that exits with an error leaves its
  destination outcome unsettled, so the run reports E228 and keeps the
  lock. TestExecutionOrchestratorPublishFailureKeepsLocalSemantics asserts
  this for a distributed run, and a local run reproduced against a
  registry shows the same. A failure before the publish command starts,
  such as a beforePublish hook, releases the lock. The page now says so.

  The E198 entry in the diagnostic codes now says that a refused adoption
  is reported inside E228 and keeps the release lock, and links to the
  recovery section that shows the output.

- fail only the player chunk in the embed retry check ([a5ad341](https://github.com/yohimik/dispat/commit/a5ad3417e3d71e78b8fe36da0e7248e05ce556f2)) (by yohimik, Claude Opus 5.5)
  The retry check blocked every script after the page had loaded. An
  embed near the top of its page starts loading the player while the
  page loads, so the block came too late and the check timed out waiting
  for a failure. It now fails the player chunk alone, from the first
  request, and lets it through for the retry.

- keep the runtime warning in the scene transcripts ([b5efa9b](https://github.com/yohimik/dispat/commit/b5efa9b88da1635f6f2f71a5f5fb504d452fdae4)) (by yohimik, Claude Opus 5.5)
  A run whose configuration names no runtime warns once, when its first
  script starts, that it uses the host OS for 1.11 compatibility. No
  scene's configuration names a runtime, and neither do the examples on
  their pages, yet the transcripts left the warning out. The scenes that
  show a run executing scripts now print it where a run of the current
  build does: release and heal (once per run), order, steps, how it
  works, terraform, run, single package, hooks, polyrepo, recorded
  progress and glue. Lock stops before a script starts, and for prints
  its commands' own output only, so both stay as they are.

  The heal run also leaves out no warning or error any more: its failed
  and skipped packages' summaries are shown before its done line.

- run the demo fixture check against plain log lines ([d10fddd](https://github.com/yohimik/dispat/commit/d10fddd3e9934ee29bd1b0a68f5296cc6f76ab41)) (by yohimik, Claude Opus 5.5)
  dispat colours its pretty log lines even when the output is not a
  terminal, so verify.py's substring checks failed on the escape codes
  before they reached the glue scene. The CLI has no colour switch, but
  its console writer honours NO_COLOR, so the script now sets it for
  every command it runs.

  The glue check then showed that the fixture's one-line build.gradle
  declares no dependency the scanner reads. The file now has the block
  form the scene shows, and the check asserts the line the scene prints.

  verify.py now passes. It checks the compute preview and write output,
  the for ordering, the run selection and its provider order, and the
  glue chain: if, replacer, link-local, tests, unlink-local, and the
  scanner's unlinked check.

- show what a run prints when it refuses to adopt a publication ([998a763](https://github.com/yohimik/dispat/commit/998a7638583efe89fdecfac5f316458381264f74)) (by yohimik, Claude Opus 5.5)
  The recovery page showed a refused adoption as one line, "publish
  refused: ... code=E198". A run of the current build against a registry
  holding another artefact prints E198 inside E228 instead, on two lines,
  and keeps its release lock until the destination is checked. The page
  now quotes those lines verbatim from that run and the W196 line with
  its evidence. It also says that the run stops, that later releases stop
  at the lock with E336, and how to clear the lock once the version is
  understood.

  A destination that does not hold the version, or that cannot be asked,
  does not leave an ordinary publish failure either: it is reported
  inside E228 and keeps the lock as well, also with adoptPublished: false.
  The recovery page and the publish section of the spaces page now say
  so.

  The recorded-progress scene's notes name the same outcome. Its second
  run now shows npm's forwarded refusal before W196, together with the
  runtime warning the run prints.

- keep the recorded-progress caption above the terminal on phones ([ebf07d2](https://github.com/yohimik/dispat/commit/ebf07d2362035fb490ddb1943f234b9477e3e7fa)) (by yohimik, Claude Opus 5.5)
  In the portrait layout the closing caption of the recorded-progress
  scene wrapped to four lines and ran into the terminal, which starts
  at y=960 of the 720x1280 canvas. The shorter wording keeps the same
  facts and fits in three lines.

- load the scene embed only on the pages that embed a scene ([7760a45](https://github.com/yohimik/dispat/commit/7760a454abfb32a4daf66c65bcae5c6aeaddac84)) (by yohimik, Claude Opus 5.5)
  DemoScene was registered with MDXComponents, which every page loads,
  so each documentation page paid for the component and the registry.
  Pages now import it where they embed a scene, and the embed's styles
  travel with it as a string React writes once per page, since
  Docusaurus puts every CSS module into the stylesheet all pages load.
  The component, the registry and the fixture text it quotes share one
  chunk, fetched once, instead of a copy in each embedding page.

  The Terminal, Single and Progress scenes join the release steps, the
  single-package example and the recovery page, so every scene is
  embedded once. The registry test checks that a page imports the
  component exactly when it embeds a scene, and the embed check now
  also asserts that a page without an embed loads no registry chunk.

- make the demo scenes print what the CLI prints ([aba2633](https://github.com/yohimik/dispat/commit/aba263360da0f0a8363edec24f1c0be00cafccc1)) (by yohimik, Claude Opus 5.5)
  The scene terminals now show lines a run of the current build prints,
  verbatim apart from timestamps and durations, with every field in its
  place. The Terminal scene runs api's changelog and commit --tag steps
  before its publish and utils' dispat github from announce, then shows
  the run skipping both records with W223 and W226, and a step command
  alone finding core outside the window. The Single scene shows the
  example's own configuration and the two records it leaves: the tag and
  src/CHANGELOG.md, with no GitHub release because nothing opts in.
  Progress ends on the next run adopting the published version with
  W196, and names E198 for another artefact. The release story shows
  web skipped with W194 and both catch-up releases named with W193.
  Glue prints the replacer and link output in full and closes the
  bracket with scanner --root-only. Compute quotes the fixture's
  evidence. The Math formula names reachable tags.

  The pages these scenes restate say the same now: the steps worked
  example opts into the GitHub release from announce, the
  single-package example is the YAML the scene shows, the comparison
  describes adoption instead of a manual check, and concepts says hooks
  can be set per package.

- show the demo animations on their documentation pages ([a2340a5](https://github.com/yohimik/dispat/commit/a2340a58b03a6469ab4815ca6e7a4e6506b5ed95)) (by yohimik, Claude Opus 5.5)
  Twenty-three of the twenty-six live scenes now play on the unreleased
  documentation page whose text they restate, each under its section
  with one sentence saying what it shows: <DemoScene name="..." />.
  Blast replaces the GIF on the commit-messages page; the released
  copies keep it. Terminal, Single and Progress are left out because
  they still contradict their pages.

  The scene registry moved out of the carousel into
  src/models/demo-scenes: component loaders, durations, stills,
  canvases, titles, descriptions and transcript commands, plus the
  --demo-* palette as a shared CSS module. The carousel reads it and
  renders the same markup. The embed reserves its canvas, downloads
  Remotion Player and the scene only near the viewport, plays only
  while visible in a foreground tab, starts on a still under reduced
  motion, keeps the text and a retry when a chunk fails, and narrows
  the portrait layout to fit one screen. An unknown scene name fails
  the build.

  autoversion and manifests now say go.mod is written through Go's
  formatter, and the release-lock example shows the holder.

  Checks: npm run typecheck, npm test (new playback and registry
  tests), docusaurus build with the same warnings as before, and the
  Playwright carousel checks plus the new playwright-embeds.mjs
  against the production build.

- correct demo scenes that disagree with the documentation ([2217c95](https://github.com/yohimik/dispat/commit/2217c9522b0b8218e4aa639f7a4457e17438d36b)) (by yohimik, Claude Opus 5.5)
  Five live scenes showed output the CLI does not produce or the pages
  contradict, found while placing them on their documentation pages:

  - Blast: under feat(core)^^ web's reason is "propagated from core",
    the owed source of the unit, not "propagated from api".
  - Control: the mid-train fix and breaking change no longer repeat
    %beta, which on a package already on beta warns W199; the train
    continues without a directive, as the commit-message page says.
  - Hooks: only api, whose flow sets announce, runs the announce
    stage, and its log line is "announce started".
  - Lock: the refused run logs code=E336 with the holder inside the
    error text, as release/lock.go formats it.
  - Aqua: the literal private tool is "preserved"; the dynamic entry
    is a different package.

  The carousel transcripts follow: Polyglot types "dispat", not
  "dispat writer", and the Hooks and Lock descriptions match.

- show distribution modes, miners and linked repositories on the home page ([1d3f2bb](https://github.com/yohimik/dispat/commit/1d3f2bbdf0f6ade2bce676b4c17166dce7e98577)) (by yohimik, Claude Fable 5.2)
  The landing carousel gains six scenes and reworks the control-repository
  one. Distribution compares compilation, hybrid and interpretation with
  one orchestrator and two choreographers. Pinned and Bonded follow a
  100 S Sonic job: a third pinned miner admitted after a disagreement, and
  a challenged bonded payout that a five-seat jury upholds. Standalone,
  LinkedRepos and Fleet show a peer released alone with --polyrepo=false,
  a star of two-sided links staged by dispat compute, and a release that
  starts in web and records each provider link before its consumer
  publishes.

  The commands, amounts and steps of each scene follow the current pages:
  the 35 % commission and the 55 % and 45 % rank shares, the stake lock of
  nine shares, the challenge bond of five juror fees, and accept and
  resolve as the contract names them. The standalone slide is named after
  the flag, because polyrepo: false in a linked peer's configuration does
  not release that peer alone.

  The theorem's formula keeps its parentheses at the height of their
  argument and sizes against its column. The Playwright checks count 25
  scenes, measure SVG labels and assert the nodes each new scene draws.

- say what a path mailbox skips and which stores go to git ([7f71a04](https://github.com/yohimik/dispat/commit/7f71a04ec2125933b37bf61d0fb62a126b7eacbc)) (by yohimik, Claude Opus 5.5)
  The page said a path is treated as git treats one; git still starts
  receive-pack and upload-pack for it. It also left out the stores whose
  settings, extensions or git version send a write to git, and which
  reasons are warned about.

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

### Dependencies

- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.16): 1.11.0-rc.15 -> 1.11.0-rc.16
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.16): 1.11.0-rc.15 -> 1.11.0-rc.16

### Authors

- yohimik
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.11 (2026-12-22)

### Features

- warn when a marketplace pays another treasury than the build's ([013682b](https://github.com/yohimik/dispat/commit/013682bff49dda69904ae81e57cc84d971aa0427)) (by yohimik, Claude Opus 5.5)
  A build that carries dispat's treasury wallet now reads the escrow's
  treasury when a Sonic client connects and, when the marketplace pays
  its commission elsewhere, logs one warning per process and marketplace
  that names both addresses, with the marketplace and chain id. The
  command goes on: an independent or private deployment is legitimate,
  and a rebuilt binary says whatever its builder set, so this is not a
  security check. Every command that connects is covered, since the
  release run, the marketplace commands, the miner and the juror all
  connect through sonic.NewClient.

  A build without a treasury reads nothing. The read is shared with the
  deployment check of the same client; a failed read is a debug line and
  is not tried again in the process. verify-deployment keeps its line for
  a matching treasury; the independent-deployment line is replaced by the
  warning. The fake chain counts reads so the tests can prove each case.

### Fixes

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

- count continuations as proposals in the mode experiments ([14b09e5](https://github.com/yohimik/dispat/commit/14b09e57a68f9eee677b0a4cc21fd23e4c16efe9)) (by yohimik, Claude Opus 5.6)
  The documentation release refused its own chain cell: compilation,
  repetition 1, had fewer than one proposal per accepted claim. The
  harness counted proposals from the first node's claim accepted and
  claim refused lines and divided them by the ledger's accepted claims. A
  node now sends the claim of its next task with its result, and the
  first node grants that continuation inside the settlement: the ledger
  records an accepted claim like any other, but the decision is logged as
  continuation admitted. A chain of twelve tasks had one ordinary
  proposal and eleven continuations, and reported 1/12.

  The harness now counts each decided continuation as the one proposal it
  is, also where its settlement was not written and the refusal follows
  the admission, and records how many of the proposals were
  continuations. An accepted claim that no proposal line explains still
  gives a figure below one, so the check keeps its meaning and is
  unchanged; its message now names the counts it compared.

  Recomputed from the logs of an earlier local campaign, compilation and
  hybrid report 1.00 to 1.26 in every cell, and interpretation, which
  sends no continuation, keeps its figures. The experiments' README still
  gave the formula from before the decision lines; it now says what is
  counted.

- say that a run can cancel packages without an interrupt ([4203355](https://github.com/yohimik/dispat/commit/4203355eec114835eb6a46c2a175edcb9c135d3b)) (by yohimik, Claude Opus 5.6)
  The hook environment and the webhook events described only an interrupt. The
  recovery page says that a run that stopped by itself runs its hooks, which
  runs leave receipts, and what a removed receipt may leave unwritten.

- say which stopped runs record their publications themselves ([095973b](https://github.com/yohimik/dispat/commit/095973bb064d0dfe039b6557f517411abf88445c)) (by yohimik, Claude Opus 5.6)
  Only a killed process leaves receipts for the next run. The pages also say
  when a receipt beside a tag is removed and that the task timeout bounds the
  wait for a local slot.

- show the objective over execution histories on the home page ([7ae4abe](https://github.com/yohimik/dispat/commit/7ae4abef7fae2982cae3df5f7fcf580b06b6a2a8)) (by yohimik, Claude Opus 5.5)
  The formula is now one integral of the completion time over complete
  execution histories, with matching MathML, TeX and accessible label, as in
  CCME section 13.11. It covers laws without a joint density, so the notes
  on the density and its units are gone. The notes say that each
  integral is a classical expectation, not a quantum path integral.

- expire set-aside Sonic transactions and reconcile them in place ([58c2d4f](https://github.com/yohimik/dispat/commit/58c2d4f1ea5568cdc6efffbc91248ee1a4c3fd9d)) (by yohimik, Claude Opus 5.5)
  Review of the set-aside journal records: a settled record answered any
  later operation with the same destination, value and calldata with its
  old hash, sending nothing, for good; the records were never collected,
  so the seventeenth incident blocked the signer again; a reverted
  transaction was kept; a retry made a settled record pending again and
  could broadcast its spent nonce; and every cause was reported as a
  different pending transaction.

  A settled record now answers for 24 hours from its signing and is then
  dropped. Past 16 the oldest is dropped with a warning. A reverted
  earlier transaction is dropped with a warning and the operation goes
  on. A matching record is reconciled where it lies: with its receipt the
  operation is answered by it, with a warning, and the record consumed;
  without one the record stays and the operation is unresolved. Journal
  errors name what failed. Unit tests cover each case under -race.

- let a signer go on past another operation's mined transaction ([77e0d61](https://github.com/yohimik/dispat/commit/77e0d617f272d0529a7bae37005e8b9f5d503cfe)) (by yohimik, Claude Opus 5.5)
  The race job failed the bonded juror restart test: the juror was
  killed after its commit was mined but before it read the receipt, so
  the commit stayed journaled as the signer's pending transaction, and
  the restarted juror's reveal was refused every tick
  with "a different pending Sonic transaction for this signer must be
  reconciled first". Only a retry of the commit itself could clear it, and
  a juror that sees its commit on chain never retries it: it is slashed as
  absent. Every operation of a signer shares that journal.

  A pending transaction of another operation that has a receipt is now
  set aside as a settled record, and the operation goes on; a retry of the
  earlier operation takes its record back and answers with its hash, so
  nothing is sent twice. One without a receipt, or past 16 records, blocks
  as before. The fake chain can withhold a method's receipts, and the
  test now kills the juror inside that window: it failed every run before
  and passes 10 of 10 plain and 10 of 10 race-built under load.

- keep a TinyGo build's sockets out of the commands it starts ([4e0d41a](https://github.com/yohimik/dispat/commit/4e0d41a7967839c12095f1d502663424ce3e0170)) (by yohimik, Claude Opus 5.5)
  Against the tiny binary, a first node restarted while a task command
  it had started still ran could not bind its retained return listener:
  "address already in use". TinyGo's net opens sockets without
  close-on-exec, so every child held the listener, and its TCPListener
  has no SyscallConn to reach the descriptor.

  fsx.MarkSocketsCloseOnExec marks every socket descriptor in
  /proc/self/fd close-on-exec in the TinyGo build, the standard library's
  rule for every socket, and does nothing in the standard build. The
  return listener runs it after it listens and after each accept, and the
  return transport after it dials; a missing /proc is logged at debug.
  TestTinyGoLinuxListenerStaysOutOfAChild fails without the marking and
  passes with it under TinyGo; the restart test passes 3 of 3 against a
  TinyGo arm64 build and against gc, and ten tests that start commands
  with output pipes pass against the tiny binary.

- keep the index time on a capture's copy in the TinyGo build too ([8323df5](https://github.com/yohimik/dispat/commit/8323df504416aaeb2d0bc6256c15fc079e351fa3)) (by yohimik, Claude Opus 5.5)
  The TinyGo acceptance gate failed 165 tests on both arches: every
  distributed release or sweep that the tiny binary started stopped at its
  first capture, "keeping the time of the index ... on its copy: operation
  not implemented". The capture keeps the index's time on its copy so Git
  re-hashes a racily clean file (3fe014bb), through os.Chtimes, which
  TinyGo's os does not implement.

  fsx.SetModificationTime sets the time with os.Chtimes in the standard
  build, unchanged, and with syscall.UtimesNano under TinyGo, the call
  self-update already uses there; a TinyGo probe sets and reads back the
  time to the nanosecond. Against a TinyGo arm64 build, the six named
  release, sweep and worker tests pass.

- keep the TinyGo build off os.Root in miner storage and artifacts ([6b3aeb4](https://github.com/yohimik/dispat/commit/6b3aeb485aaea49a0ccd0b5e4d0564b2731f355d)) (by yohimik, Claude Opus 5.5)
  The tiny-build stage of services/dispat/Dockerfile failed in CI: TinyGo's
  os has no Root or OpenRoot, and the miner's storage scan and the
  artifact installation used both. Both paths are reachable in a TinyGo
  binary, a Sonic-less miner and a private Git-only job, and a walk that
  checks a path before opening it cannot keep the same containment.

  The scan and the installation now build only with the standard
  toolchain, unchanged. The TinyGo build refuses them with an error that
  names the standard Go build, and the mining reference says so. The
  TinyGo 0.43.0-net.2 build of the CLI compiles, links and runs on
  linux/arm64 and linux/amd64.

- warn at start of the records an unbound Sonic journal holds ([2774eb8](https://github.com/yohimik/dispat/commit/2774eb8aefc2b2f6127b7084edfaae38ae751a59)) (by yohimik, Claude Opus 5.5)
  A journal written before the marketplace binding existed passed the
  start-up check in silence, although the first marketplace that writes to
  it adopts its per-job records, also those of jobs another marketplace on
  the chain opened.

  CheckJournal now also reports the job records of a journal that has no
  binding yet, still reading only and creating nothing, and the commands
  that check the journal at their start log one warning naming the folder,
  the count, the chain ID and the signer. The configuration page quotes it.

- refuse one signer on two marketplaces of one chain across sonic blocks ([dc5def2](https://github.com/yohimik/dispat/commit/dc5def2cd2852010389394f271b13625605bad2f)) (by yohimik, Claude Opus 5.5)
  The rule that one key signs for one marketplace per chain was checked
  inside one sonic.networks block only. A file whose
  execution.decentralized.sonic and miner.sonic resolve, for the
  invocation, to the same chainId and signer but different marketplaces
  loaded, and the project and the miner then refused each other's
  journal at run time. The loader now refuses it after network
  selection with "execution.decentralized.sonic and miner.sonic name the
  same chainId and signerEnv with different marketplaces; a key signs for
  one marketplace per chain". The miner's signer is miner.signerEnv where
  set; one marketplace in both blocks, or two keys, stays allowed.

- bind the Sonic journal on writes only and never write without its lock ([84cfedb](https://github.com/yohimik/dispat/commit/84cfedb4605d8fa4675a67c129b9ecddd1f170ad)) (by yohimik, Claude Opus 5.5)
  Every journal operation took the lock and bound the journal, a listing
  included, and went on without the lock whenever its file could not be
  opened. So a lock file another user left unreadable in a writable
  folder let a write through with no lock; two idle marketplaces polling
  rewrote the binding on every read; and the start-up check of a run
  whose tasks all stay local created the journal folder, the lock file
  and the binding, moving it away from another idle marketplace.

  Now only a write (a record, a duty state, an exposure ledger) takes the
  lock, binds or moves the binding and adopts an earlier build's unnamed
  journals, and a write that cannot open or take the lock fails with
  "the Sonic journal lock <path> was not taken: <cause>" and writes
  nothing. A listing, a state read and the start-up check (now
  sonic.CheckJournal and Session.CheckJournal) create nothing and leave
  the binding where it is: they read this marketplace's view, the earlier
  build's duty state and exposure ledger included where its first write
  would adopt them, or are refused while another marketplace holds the
  journal. A read takes the lock where its file exists and goes on
  without it only in a folder that refuses every write, judged by the
  error and by one probe file it removes again.

- document the limits of --network, the treasury read and adoption ([749e5ee](https://github.com/yohimik/dispat/commit/749e5eee2c490350628b5b9b5f7075607e0f3afe)) (by yohimik, Claude Opus 5.5)
  Four statements of the docs were wider than the code. --network is a
  flag of the command it is given to, so a dispat that a script of a run
  starts uses the configured network unless the script passes the flag
  (cli/run.md, marketplace/README.md). A treasury that one connection
  could not read is not read again for the warning in that process, but
  verify-deployment still reads and compares it (parameters.md). estimate
  connects to nothing and never warns (cli/marketplace.md). A journal
  written before this release is adopted, per-job records included, by
  the first marketplace that opens it, so a signer's open jobs should
  finish before it moves to another marketplace on the chain (mining.md).

- let verify-deployment finish when the treasury stamp is malformed ([c4ad8b6](https://github.com/yohimik/dispat/commit/c4ad8b681b6b5c205c6490a14a18396eda525a76)) (by yohimik, Claude Opus 5.5)
  verify-deployment returned the error of a malformed treasury stamp
  before its summary and exited 1 on a correct deployment: the one place
  the treasury code refused, though it is meant never to refuse. The
  stamp is already warned about once when the client connects, so
  IsBuildTreasuryPaid now answers false for it, and the command goes on
  to its normal summary and exit status.

  Two integration tests drive verify-deployment with stamped builds: the
  fake deployment's treasury prints "the deployment pays this build's
  treasury wallet" and no warning; a malformed stamp warns once and exits
  as its checks say.

- warn when --network names a network a run or release does not use ([a6dbeeb](https://github.com/yohimik/dispat/commit/a6dbeebd1f9b3dba0280326d57a7552010abb7b6)) (by yohimik, Claude Opus 5.5)
  `dispat run --network <name>` and `dispat release --network <name>` on
  a named sonic block whose marketplace is disabled, or does not take
  that command's work, were accepted and logged nothing, so the command
  ran locally while the user had asked for a network. Such a command now
  warns `--network "<name>" selects a Sonic network, but this command
  opens no marketplace job`, once, and ends with the exit status it has
  without the flag. A command that opens marketplace jobs still logs the
  "Sonic network" line and no warning.

  The CLI test also pins which command uses the marketplace: a run with
  tasks only, a release with releases only.

- allow network names only as words joined by single hyphens ([e26e58f](https://github.com/yohimik/dispat/commit/e26e58f80c8e1ecb6a964a13414f47d8f11795b8)) (by yohimik, Claude Opus 5.5)
  sonic.networks names were matched by ^[a-z0-9-]+$, so "-", "--x", "a-"
  and "a--b" were accepted as names, which the documentation does not
  describe and which read as flags or typos on a command line. A name is
  now one or more words of lowercase letters and digits joined by single
  hyphens (^[a-z0-9]+(-[a-z0-9]+)*$): "0" and "testnet-2" are accepted,
  the others are refused with `sonic.networks name "a-" must be lowercase
  letters and digits, in words joined by single hyphens`.

- refuse one signer on two marketplaces of one chain in sonic.networks ([2745bdd](https://github.com/yohimik/dispat/commit/2745bdd19a441006ffb0850b9ee7b0a42ba3c740)) (by yohimik, Claude Opus 5.5)
  Nothing refused two sonic.networks entries of one block that name the
  same chainId and the same signerEnv, so one key could be configured on
  two marketplaces of one chain: exactly the case the journal binding
  refuses later, at a command's start. The loader now refuses it as
  `sonic.networks "a" and "b" name the same chainId and signerEnv; a key
  signs for one marketplace per chain`. One key on two chain ids, such as
  a testnet and a mainnet, stays allowed.

  The miner.signerEnv refusal said a per-entry signerEnv was needed "so a
  key signs on one network only", which is not what the rules enforce; it
  now says each entry states the key that entry signs with.

- stop a command at its start when another marketplace holds its journal ([c8bb5bf](https://github.com/yohimik/dispat/commit/c8bb5bf3cffb06b37b0d27121143a273936737da)) (by yohimik, Claude Opus 5.5)
  The journal's refusal of another marketplace did not stop anything:
  dispat miner logged it as warnings ("journaled Sonic reveals not
  resumed", "bonded jobs and jury duty not served") and went on to accept
  work it then failed at each job's first record, a run logged "earlier
  Sonic jobs not recovered" and failed job by job, and marketplace duty
  warned on every pass. The configuration docs promised one line.

  dispat miner, dispat marketplace duty, and a run or release whose
  session opens marketplace jobs now bind the journal when they start,
  from the configuration alone (chain id, marketplace and signer, no RPC
  call), and return the refusal as the command's error: one error line,
  a non-zero exit status, and nothing signed.

- hold the Sonic journal binding between processes and clients ([fb62234](https://github.com/yohimik/dispat/commit/fb62234a9bd73a4b83392fd06dfbd0d1429bfabf)) (by yohimik, Claude Opus 5.5)
  The binding that keeps a signer's per-job records with one marketplace
  was checked once per client and taken without a lock. A long-lived
  client (a miner's duty loop, a run's session) kept writing after
  another marketplace took the idle journal, so the next start of that
  marketplace listed, and forgot, the first one's records. The check also
  cached any first error for the client's life, rewrote the binding on
  every start, lost the race to adopt an earlier build's unnamed duty
  state when a miner started two clients at once, and counted the
  temporary file of a killed write as a job record that held the journal
  for ever.

  Every journal write and listing now takes a lock file per chain and
  signer, <chain>-<signer>.lock, reads the binding again, and refuses when
  another marketplace still holds the journal; the lock is held for the
  file operations only, never across a transaction. The binding is
  written only when it is made or moved, so a bound journal is listed in
  a folder dispat cannot write, which is read without the lock. Only a
  successful adoption is remembered; an unnamed journal another process
  adopted first counts as adopted, and a named one is never replaced.
  Only regular files with the four record suffixes hold the journal, and
  the refusal names up to three of them. The lock is execution's node
  slot lock, lifted into fsx so linux, darwin and windows share it.

- document the treasury wallet a release build carries ([75b89be](https://github.com/yohimik/dispat/commit/75b89be89e2248c69b34002943d77e4152c65ff6)) (by yohimik, Claude Opus 5.5)
  The deployment pages and the verify-deployment references say what a
  build that carries dispat's treasury wallet adds to verify-deployment
  (one information line; exit status and refusals unchanged), that a
  local build or a fork prints no such line, and that
  `dispat --version --log-level debug` names the wallet a binary carries.
  CONTRIBUTING names DISPAT_TREASURY, its check and its test.

- let a redeployed marketplace take over a signer's Sonic journal ([7a6f417](https://github.com/yohimik/dispat/commit/7a6f4170dea0c276cfbcfc90fc5fcccf98d25915)) (by yohimik, Claude Opus 5.5)
  307c9b4c bound a signer's journal on a chain to one marketplace and
  counted its duty state and exposure ledger as jobs. Nothing removes
  those two files: a juror writes its block cursor on the first poll and
  a miner its exposure ledger with the first bonded job, so after either
  the signer could never use a redeployed marketplace on the same chain,
  which is how a testnet is tried.

  Only records that can end now hold the journal: per-job records and a
  duty state that still lists unfinished cases. The duty state and the
  exposure ledger are named after their marketplace, so a new marketplace
  starts from its own empty state and going back finds the old one's as
  it was. The unnamed files of an earlier build are adopted, once, by the
  marketplace the journal is bound to. The refusal names the journal
  folder and how many job records and cases hold it, and says they must
  finish or time out first.

- document named Sonic networks and the --network flag ([588bc8d](https://github.com/yohimik/dispat/commit/588bc8dc821b81517af6161864c78da4df10fa85)) (by yohimik, Claude Opus 5.5)
  The mining configuration page gains "Choose the Sonic network": both
  forms of a sonic block, the rules the loader holds them to and every
  refusal as the code prints it, the flag's refusals, the network log
  line and the journal's binding to one marketplace per chain and signer.
  The miner, marketplace, run and release command pages document
  --network, and the marketplace overview walks through running one job
  on Sonic's testnet with the mainnet configuration untouched. The chain
  ids and endpoints are examples from Sonic's documentation; dispat has
  none built in.

- show the 48dea18d campaign and a candidate run on the experiments page ([17cb696](https://github.com/yohimik/dispat/commit/17cb696b27dcdf736ee72d5cb72e2ef3a877d326)) (by yohimik, Claude Opus 5.5)
  The modes section quoted candidate 5077c62b as the current figures; it
  now quotes the 48dea18d campaign and keeps 5077c62b as history. The
  timing section adds that commit's release spans. Reproducing says how
  to run the release, mode and LLVM smoke campaigns on a candidate with
  the scripts of tests/experiments/dispat.yaml, which mode cells exist,
  and where the artifacts folder is mounted.

- give the distributed run's measured cost at commit 48dea18d ([0a49c07](https://github.com/yohimik/dispat/commit/0a49c079576b67b84a563593af5ea38cc943dc81)) (by yohimik, Claude Opus 5.5)
  The mode table showed candidate 5077c62b and a VM table of differences
  from an older candidate. It now shows the Mac run of 48dea18d for every
  cell and the LLVM build, with the Nx and Lerna splits beside them, and
  the VM pairs of the four timed changes made since, labelled as VM
  differences. The page says where the distributed run beat the splits
  and where it lost, and why; that the release spans are one-machine
  runs; that local is not the fastest row in chains; and that the
  preparation limit also counts the run budget and draining nodes.

- say a miner serves only offers for its own architecture ([20f6b27](https://github.com/yohimik/dispat/commit/20f6b27e6c689d99459c89d9940846e7a2f8f08f)) (by yohimik, Claude Opus 5.5)
  An offer carries its first node's platform and a miner skips any other
  with the reason the code prints (93f4bac0). The case status page says
  which round a seat line marks as deciding after a hung appeal (964995e1).

- describe the client duty's silenced refund and read warning ([b5b793c](https://github.com/yohimik/dispat/commit/b5b793cad0a685e2e23f5e53d1811c551cd181dd)) (by yohimik, Claude Opus 5.5)
  The client duty refunds a silenced job's deposit on its next pass since
  9be39dec, not after the window: both pages said the old timing. The pool
  check page drops the appeal warning the code removed in 919fecca and says
  why every admitted pool seats an appeal. The client page names the
  warning for an opened job the duty could not read.

- describe the miner's reserve refusal and duty read warnings ([14128e2](https://github.com/yohimik/dispat/commit/14128e2faf1ee812389a0a4d14d7d0e0ba0ba870)) (by yohimik, Claude Opus 5.5)
  The miner pages now quote the appeal reserve refusal and say that a held
  job the chain cannot be read for refuses the new job (6b7f0fa1), list the
  three duty warnings for dropped reads and what the operator does, and drop
  the pool warning that the code removed in 919fecca. A code fence in the
  challenges section was closed on the same line as the next sentence.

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

- call a miner's sealed outcome its sealed artifacts ([c517f3f](https://github.com/yohimik/dispat/commit/c517f3fd68b74d5c04245e9497d9fccf514aa723)) (by yohimik, Claude Opus 5.5)
  Name what a miner seals, delivers and holds for the client its sealed
  artifacts: openSealedArtifacts, the authentication, omitted-root, limit
  and evidence errors, five log lines, five unit tests, one integration
  test with its test-plan and requirement rows, and the miners, runtime
  and mining pages (the runtime heading and its anchor move to "Limits on
  a miner's sealed artifacts").

  No serialized or hashed name changes: the sealed outcome's JSON keys,
  both digests and the sealing carry no "result", so client, miner and
  juror builds on either side agree. The undelivered-artifacts text stays
  byte for byte, since its SHA-256 is dispute evidence; a new unit test
  pins the text and its digest. The contract's terms keep their word: the
  committed and revealed result, the paid digest, a quorum of matching
  results and the errors of unpaid, challenged or disagreeing results.

- document the artifacts repository keys of the marketplace ([aa72339](https://github.com/yohimik/dispat/commit/aa72339daed5737cbc7a3d1629c23a72d83f48d4)) (by yohimik, Claude Opus 5.5)
  The mining configuration, client and miner pages name the repository
  that receives miners' outputs the artifacts repository and show the keys
  artifactsRepository and artifactsVisibility, which replace the never
  released resultRepository and resultVisibility.

- say how a node ends a result its attempt was decided without ([03df225](https://github.com/yohimik/dispat/commit/03df2256e005e5d5c920df6b8a036f4bda107da5)) (by yohimik, Claude Opus 5.5)
  The distributed execution page now says that a node whose result the
  ledger never accepted, because the orchestrator decided the attempt by
  another of the node's receipts, stops submitting it, releases the task's
  slot with the warning it logs, and does so after a restart too; and that
  a ledger that accepted one receipt and decided by another keeps the slot,
  freed as after a killed run. EXE-90 states the rule and names its tests.

- prepare the one task a settlement readies at the preparation limit ([b76268d](https://github.com/yohimik/dispat/commit/b76268da543206dadbe960264c90081afa2cc901)) (by yohimik, Claude Opus 5.5)
  A package settlement transaction prepared the tasks it made ready only
  while fewer ready tasks were prepared and unclaimed than the preparation
  limit (the admitted nodes' slots, bounded by the run budget, plus one).
  In the chains cell (two chains of unequal length, two one-slot nodes)
  that limit was usually filled by the heads of the other chains, so the
  transaction carried no preparation of the finished task's successor, and
  the continuation naming it was refused not-ready: the node then proposed
  as usual. Two traced runs on the rc binary: 4 not-ready continuation
  refusals each, 3 of them this case (after p02, p08 and p04), 1 a share
  disagreement from a lagging feed.

  The settlement now prepares the one claimable task it makes ready, the
  task a continuation may name by that alone (SPEC 28.3), regardless of the
  limit; every other preparation stays bounded by it, and a settlement that
  readies several tasks prepares none beyond it. The limit is engine policy
  (SPEC 28.4 prepares "every task that settlement makes ready and that the
  first node prepares ahead"), so no specification change is needed.

- say in the docs how far a node's share keeps its place ([eb2a30e](https://github.com/yohimik/dispat/commit/eb2a30e6225a5d08c173d2b86d6529c770cea336)) (by yohimik, Claude Opus 5.5)
  The docs said the second executor runs two short tasks before the
  second long task, that executors finishing in turn keep their places,
  and counted from the claim before the choosing node's last. The engine
  runs two or three, the places hold for one-slot executors, a
  continuation counts from the claim before the finished task's, and a
  listed executor that never joined counts. The hand-off section also
  named only one refusal of a continuation and let a node settle its
  Result by the acceptance alone.

  The page now says each of these as the engine does, and three comments
  say "claims still charged" where they said "not yet final".

- say which executors a node's share is taken among ([7ad06c4](https://github.com/yohimik/dispat/commit/7ad06c42fcf85db7753cbc01cd96e1e0ff83289b)) (by yohimik, Claude Opus 5.5)
  The share of the ready tasks leaves out an executor held up by a longer
  task, and a draining one; the node choosing always counts. The section
  on which ready task a node proposes says when an executor is held up,
  what that changes for two long tasks sorted first, and the one case
  where two executors can still propose one task. The hand-off section
  says the orchestrator takes a continuation's share the same way.

- document the hand-off of a finished task and the modes measured on it ([48dea18](https://github.com/yohimik/dispat/commit/48dea18d84b2b9ee654c9ebfb686c78105eacfc5)) (by yohimik, Claude Opus 5.5)
  A finished task's result is now settled in two ledger transactions and a
  node can carry on with its next task by a continuation, also on a one-slot
  node by handing its slot over, but the distributed execution page did not
  mention continuations at all. Describe the hand-off as built: the two
  transactions, the continuation and the share the first node checks it
  against, the 150 ms answer hold, the hand-over, the debug lines and
  warnings an operator sees, settlement from the signed ledger, mixed
  versions, and that interpretation sends no continuation.

  Add the mode comparison measured on rc 0b393c12 in the VM with paired runs
  per cell, including two cells made for it (builds of 0 ms and of 4 s):
  hybrid stays within 0.1 s of compilation and interpretation is slower in
  every cell, so no measured cell makes another mode faster.

- say that a publication does not jump an earlier sign or version ([c316253](https://github.com/yohimik/dispat/commit/c316253daab77e7c9f5d177125efaa0ce069ed2b)) (by yohimik, Claude Opus 5.5)
  The orchestrator's stage slots follow readiness: a publication that
  becomes ready does not take a slot ahead of a sign or version stage that
  became ready before it. The page described the plan order of stages that
  become ready together, but not this.

- announce that the Sonic history ledger and its demo are removed ([d09395b](https://github.com/yohimik/dispat/commit/d09395b0d3038d4338a3fd563d09e6934e08a776)) (by yohimik, Claude Opus 5.5)
  The release candidate removed DispatLedger, its local demo script and its
  tests from the Solidity package, which nothing in dispat used. The
  announcement's line on what breaks for the Sonic contracts now says so in
  the caption and on the card, which crier posts by hand-written copies.
  The Discord caption stays at 1,936 characters and the others at 2,163.

- say that a restarted pinned miner still delivers a paid result ([dad1900](https://github.com/yohimik/dispat/commit/dad1900cfeb1d076d83828844bf8edfc14d616b8)) (by yohimik, Claude Opus 5.5)
  A pinned miner now journals its sealed outcome before it commits, and its
  duty loop delivers that outcome once the contract has paid its digest, so
  a miner killed between its commitment and the payout no longer loses the
  work it was paid for. The pinned section said only that the salt is
  journaled.

- document the bonded miner settings and the node's answer ([0a906d9](https://github.com/yohimik/dispat/commit/0a906d9c4c87073e178ab4c4cbd74ffd7ab072f7)) (by yohimik, Claude Opus 5.5)
  The mining configuration reference lacked the settings Block B added:
  miner.juryReexecutions (one run at a time beside the duty loop by
  default), miner.sourceMirror, and the economics caps maximumBondedReward,
  maximumStakeMultiple and clientExposureMultiple (32 by default, over 40
  days). It also said nothing of the rule that an explicit
  minimumProjectReputation replaces the client-score tiers and that a
  project named by URL and projectKey, or a bonded job, is exempt from the
  default tiers, and that a refused Sonic call now ends with the node's
  answer.

- tie the bonded docs test to the reservation and the claim floor ([32441b2](https://github.com/yohimik/dispat/commit/32441b257e1e94a4b90492bc4bdd86091dba25db)) (by yohimik, Claude Opus 5.5)
  The drift test failed on rc: it looked for a Go constant poolGateSeats
  that the reservation replaced, and for a deployment refusal that now
  counts "fails N of 26 checks (names)". It now reads the jury's admit and
  claim floor, the vault's release cap, the client's reservation constants
  and capacity refusal, the miner's exposure default and window, juror
  re-executions and source mirror constants, and the integration test's
  check count, and requires the pages to state each of them, so a change of
  POOL_SEATS, JUROR_LOCK_MULTIPLE, ABSENCE_MULTIPLE, the fee or a client
  default fails it until the pages follow.

- describe the 26 deployment checks and juror bond refusals ([88596ec](https://github.com/yohimik/dispat/commit/88596ec0e6253956e5364a1daa25149df01f8042)) (by yohimik, Claude Opus 5.5)
  The command references described a deployment check of links and the
  jury's hash only. verify-deployment now compares the runtime code of all
  six contracts with this build's (immutable and link ranges zeroed), holds
  immutables and wiring to the deployment's own addresses both ways, checks
  the treasury, the vault's pin, the commission and the no-inputs vote, and
  exits 1 with "fails N of 26 checks (names)". juror bond parses --reward
  before signing and warns about slack below the claim floor, juror release
  is refused in words while reservations hold the pool, the pool command
  measures the chain's capacity, and the client duty must run for a day
  after any challenge.

- list the reservation, claim floor and miner caps among parameters ([d325b25](https://github.com/yohimik/dispat/commit/d325b250deff9d4c88a5406edb43bd71c6582086)) (by yohimik, Claude Opus 5.5)
  The parameter reference still listed a juror pool gate at creation and
  the neutral escalation charge per revealed seat. It now has the juror bond
  reservation (16 seat locks, 176 fees, from full funding until the job
  ends), the claim floor of three fees, the appeal seats barred by ticket,
  the appeal bond's repayment, the release cap at the reservations, the
  client's capacity check, turnout without rounds still voting, the miner's
  reward, stake multiple and exposure caps, source mirrors and juror
  re-executions, the deployment from one plain account, and the 26
  deployment checks. The overview states the one-third ticket threshold and
  the capacity limit.

- describe the client's capacity check, sampling and duty warnings ([c333f2c](https://github.com/yohimik/dispat/commit/c333f2cad406a39d8067f635bdf3eebc7d8b18c1)) (by yohimik, Claude Opus 5.5)
  The client page named a pool gate at creation that the contract no longer
  has. The first node now measures what the contract measures at funding
  (bond before the creation block outside the client and bond held now,
  neither releasing, less open reservations) and names the ShallowPool
  refusal; turnout leaves out rounds still voting; a probability below
  2/(1+stakeMultiple) is accepted with a warning; the client duty must run
  for a day after any challenge, and a run that ends with jobs that still
  need it warns until when.

- tell bonded miners about exposure caps and source mirrors ([9f87eac](https://github.com/yohimik/dispat/commit/9f87eace890dcfe6364eedf74f583fac38d269cf)) (by yohimik, Claude Opus 5.5)
  The miner page did not cover what Block B added. A miner now bounds the
  bonded rewards it takes from one client within 40 days by the pool's
  dependable bond over economics.clientExposureMultiple (32 by default),
  caps one job's reward and stake multiple, runs the pool check at the job's
  own seat lock, and with miner.sourceMirror pushes each bonded job's source
  under refs/dispat/sources/<jobId> and announces it when the job is
  disputed and when it appeals, so a client that withholds its repository
  cannot leave the jury without inputs. verify-deployment compares every
  contract's code.

- tell jurors about partial seats, reservations and re-execution ([e97cdc9](https://github.com/yohimik/dispat/commit/e97cdc9c8ced44195cec438a35cf1b0adf35c77c)) (by yohimik, Claude Opus 5.5)
  The juror page described full seat locks only and a release limited by
  claimed seats. A claim now locks a seat lock or all unlocked bond down to
  three fees, and a seat loses at most what it locked; a release never takes
  the pool below the open jobs' reservations and is refused in words when
  they hold all of it; the bond should keep three fees above whole seat
  locks, which juror bond and juror status warn about. Re-executions run
  beside the duty loop (miner.juryReexecutions), a seat whose run cannot fit
  is not claimed, jurors try every announced source mirror, only tickets that
  sat in the first round are barred from the appeal, and jurors earn nothing
  for standing by.

- describe the reservation, partial seats and hung appeals per job ([9138bb7](https://github.com/yohimik/dispat/commit/9138bb700f0c41915164890e7a441ce2dd216981)) (by yohimik, Claude Opus 5.5)
  The bonded job page still described the pool gate at creation and the
  rules before the reservation. A job now reserves 16 seat locks (176 fees,
  8.8 times the reward) when it is fully funded, refused with ShallowPool
  against bond nobody is releasing, and releases it when it ends. A claim
  locks a seat lock or all free bond down to three fees; a neutral
  escalation charges one fee per seated seat; an appeal without a strict
  majority leaves the first ruling in force and pays its seats from its
  bond; only the tickets that sat in the first round are barred from the
  appeal; a silence needs every slot committed and only charged committers
  are refunded or may challenge; the pot pays the seats, then the appellant
  in full.

- state the final bonded risks, limits and assumptions ([5f5585c](https://github.com/yohimik/dispat/commit/5f5585ca8f08f619c1bf1c4643da76d867f08002)) (by yohimik, Claude Opus 5.5)
  The risks page still carried the figures of the review before the
  reservation, the partial seat locks and the three-fee claim floor, and an
  "honest majority" assumption that the final reviews replaced. It now states
  that hostile jurors must hold less than about one third of the tickets that
  claim, with the final break-even and expected-value tables, the decoy row
  for the three-fee floor, the capacity table (open bonded rewards at most the
  pool divided by 8.8), blocking, one wallet deciding both rounds, free
  parking, the hung appeal and source mirrors, the free claim hour, unpaid
  standing by, the exposure rule, the client duty after a challenge, what the
  contracts leave to the client and what the reviews did not verify.

- keep the posting paragraphs in order on the bonded job page ([d87bee9](https://github.com/yohimik/dispat/commit/d87bee9299cfb04f8cf05dad6b0935324ec6e6dc)) (by yohimik, Claude Opus 5.5)
  The pool gate paragraph had landed between the posting list and the
  sentence that refers to its commit and image, and the 15 d 6 h sentence
  called a cut juror bond a released one. The commit and image sentence
  follows the list again, and the cut bond is named as such.

- announce the bonded open market as experimental and enabled ([5606bdd](https://github.com/yohimik/dispat/commit/5606bddbf3279a569718f4d3b955d48119da3519)) (by yohimik, Claude Opus 5.5)
  The owner's ruling ships bonded mode enabled in this release candidate,
  and the announcement only called it experimental. The caption now says
  it is new, experimental and enabled, in notes.yaml and on the card. It
  stays within the platform limits: 1,861 characters for Discord and
  2,088 for the others, computed with a 12-character version.

- tie the R4 seeds, pool gate, seat table and charges to the source ([19445e6](https://github.com/yohimik/dispat/commit/19445e607765cbba3809b6914543ee509a9328e0)) (by yohimik, Claude Opus 5.5)
  The drift test still expected MAXIMUM_DRAWS and knew no R4 constant,
  command or message. It now reads SEED_SECONDS, POOL_SEATS, the trio
  stake multiple, JUROR_RELEASE_SECONDS and the longest bonded job from
  the contracts, recomputes the 10 S and 100 S silent charges from the
  settlement library, checks the seat table rows against DispatJury's,
  the deploy order against the script, juror release, verify-deployment
  and marketplace stake against the CLI, and that the mining reference no
  longer refuses openMarket. The docs image copies the two new sources.

- say that three bonded matches need a stake multiple of 5 ([011adfa](https://github.com/yohimik/dispat/commit/011adfa627e7304ba51259ea04dea60081ae6ad7)) (by yohimik, Claude Opus 5.5)
  Configuration loading now refuses requiredMatches 3 with a bonded stake
  multiple below 5, the contract's floor for a lock that covers a silent
  committer's charge, and marketplace estimate reports the bonded trust
  mode with each rank's lock and silent charge. The mining reference said
  neither.

- document juror release, verify-deployment and project stake ([51b0008](https://github.com/yohimik/dispat/commit/51b0008e02cb1f2f43dbf2ca8c0184a4fb96205c)) (by yohimik, Claude Opus 5.5)
  The command pages predated the R4 client: they lacked juror release,
  verify-deployment and marketplace stake withdraw|status, said a hand
  challenge is not appealed and that estimate prints only the pinned trust
  mode. They now list every action the CLI accepts, the seat lines of case
  status, the reschedule and lapse seed steps, the absolute appeal window,
  the bonded estimate's locks and silent charges, and a silenced refund.

- cite the independent R3 economics and the seed residual on risks ([7738bdf](https://github.com/yohimik/dispat/commit/7738bdfbe04a88a240b8181386c852d68890310c)) (by yohimik, Claude Opus 5.5)
  The risks page cited the author's model and an earlier revision of the
  independent check, three seed tries and a 40.75 S silent charge. It now
  uses the last independent re-check (break-even shares, one-third EVs,
  re-execution shares), says those figures predate R4's seat-table change
  and that a final re-check is pending, states the seed residual that R4
  leaves with EIP-2935 as its fix, the 16-seat gate that counts bond
  rather than wallets, and the commission in the silent charge. The
  overview's comparison table follows.

- describe R4 stake, release and seat rules for miners and jurors ([9aa46cb](https://github.com/yohimik/dispat/commit/9aa46cbe3e4589600800d4e50327d683e17b2e1d)) (by yohimik, Claude Opus 5.5)
  R4 changed what miners and jurors must know. A cut juror bond now
  releases after 15 d 6 h instead of leaving at once, a NO_INPUTS seat is
  never paid, seats settle by the deciding round's table, the silent
  committer pays the disclosers' shares grossed up by the commission, a
  slot needs free stake for the last rank's lock and three miners need a
  stake multiple of 5. The miner and juror pages now say so, with juror
  release, verify-deployment and the seat lines of case status.

- describe the bonded client's reserves, pool gate and duty as built ([9db9c2d](https://github.com/yohimik/dispat/commit/9db9c2d7292ea8d692773e5f5a91027bb16f06b5)) (by yohimik, Claude Opus 5.5)
  The client page told projects to size budgets for a 5-fee posting check
  that the client no longer applies, to withdraw returned bonds with a
  miner configuration, and that a hand challenge is not appealed. The
  client now posts only with the reward and 16 juror fees in the run
  budget and the wallet, has marketplace stake withdraw, journals hand
  challenges for the duty, and names the chain's 16-seat pool gate first.
  The page also says the duty records seeds and when a silenced job's
  deposit comes back.

- state the R4 bonded parameters and verify before staking ([d802355](https://github.com/yohimik/dispat/commit/d8023555929a0c8904c41e1e849c25e46f4acb3d)) (by yohimik, Claude Opus 5.5)
  The parameter page still listed three seed tries, a 13.3-day longest
  job and a jury deployed before its library. R4 replaced the tries with
  unlimited reschedules under a one-day seed deadline, added the 16-seat
  pool gate, the trio stake multiple of 5, the juror bond release and the
  jury code-hash pin, and the deploy script puts the library first. The
  page now lists them and tells operators to run verify-deployment, which
  dispat also runs before staking, posting and taking bonded jobs.

- follow the R4 jury and silence rules on the bonded job page ([3c20287](https://github.com/yohimik/dispat/commit/3c20287cdf4e8761a5c1d9feaf8956dc9b69a2d4)) (by yohimik, Claude Opus 5.5)
  The page was written against the R3 contracts. R4 reschedules a seed
  block without limit and lapses a round with no seed after a day, runs
  the appeal window from the first round's reveals, lets the first commit
  seat a jury, settles seats by the deciding round's table, grosses the
  silent committer's charge up by the commission and refuses a job on a
  pool under 16 seat locks. The page now states each of these as the
  contracts do, with the 15 d 6 h longest job against 21 d unbonding.

- describe the juror pool check frozen at the job's creation ([23dcf71](https://github.com/yohimik/dispat/commit/23dcf717ca5bd12410d879c7a34782d051edf6db)) (by yohimik, Claude Opus 5.5)
  21889713 moved the pool check to the pool a jury actually seats from:
  bond at the job's creation block, of which only bond that also stood
  three days earlier and still stands counts as dependable. The 4/5
  usable-bond rule is gone, other bond may be at most a quarter of the
  dependable tickets, allowShallowPool lowers only the 64, and the pool
  commands take an optional job ID.

  Rewrite the pool check, the override's meaning, the parameter rows and
  the pool commands to match, and say what the check still cannot see.
  The bonded docs test caught the removed constant; it now checks the
  quarter, the three-day age and the dependable-ticket rows.

- document the miner and marketplace commands and the client duty ([51e7e98](https://github.com/yohimik/dispat/commit/51e7e98fbcbd66c7b70657568dd2a944dc095205)) (by yohimik, Claude Opus 5.5)
  The CLI reference had no page for dispat miner or dispat marketplace, and
  the bonded guides could not name the commands that stake, bond jurors,
  measure the pool or step a job, because they did not exist before
  a0b26a0b.

  Add cli/miner.md and cli/marketplace.md from the code: every existing
  action, the stake, juror, pool and case groups, --reward, the client
  duty and the exit status. The guides now give the commands, the
  sixteen-fee reserve a client challenge needs, where returned bonds are
  credited, and that only dispat marketplace duty appeals for a client.

  The bonded docs test now also fails when a page misses an action the
  CLI accepts or a guide spells a command the CLI refuses; the typecheck
  stage copies the three CLI sources it reads.

- say which loops move a bonded case on ([3bcd717](https://github.com/yohimik/dispat/commit/3bcd717a353dd4a03a096be8d66529cef2c8fe43)) (by yohimik, Claude Opus 5.5)
  The duty loops of jurors advance the cases they sit on as well as the
  jobs miners hold stake in, so "jobs they hold stake in" was too narrow.

- announce the bonded open market and the breaking rewards refund ([ac1c563](https://github.com/yohimik/dispat/commit/ac1c563d03f8bab79e2840ab0048001f96d20b59)) (by yohimik, Claude Opus 5.5)
  The candidate's notes said nothing about bonded mode or about the two
  breaking DispatRewards changes in this train (efe8595c, a95e4d38): a
  sponsor can now reclaim an unresolved pool 30 days after its first
  funding, and getReward().amount reports what remains of the pool.

  Add one paragraph to the caption and the card: paid miners stay pinned
  by default, the bonded open market is experimental and only as safe as
  its juror pool, and the rewards refund change. The caption stays under
  the platform limits: 1,819 characters on Discord and 2,046 elsewhere.

- document the bonded open market beside pinned miners ([1d59707](https://github.com/yohimik/dispat/commit/1d597076c6770cb02449d7d8c76f6925d55e789d)) (by yohimik, Claude Opus 5.5)
  Pinned mode was the only paid mode the docs described, and they said the
  open market stays refused. rc now builds bonded mode: miners lock stake,
  payouts wait for a challenge window, and a staked jury decides.

  Add a "Pay miners on Sonic" section: pinned and bonded compared, how a
  bonded job runs with every deadline and who may call what, guides for
  clients, miners and jurors, the risks and assumptions with the numbers
  the project's economics models measured, and a parameter reference with
  the deployment order. Every page shows one status admonition from a
  partial, so enabling or refusing bonded mode in a release changes one
  file. The mining configuration reference lists openMarket, bonded.*,
  miner.juror and economics.allowShallowJuryPool.

  verification/bonded-market.test.mjs reads the Go and Solidity sources
  and fails when a page's key, default, bound or constant no longer
  matches, or when the status partial disagrees with isBondedModeReleased.
  The typecheck stage copies those sources into its context.

- say which ready task a node proposes and where that order loses ([28bf033](https://github.com/yohimik/dispat/commit/28bf033aee0e6080963e837037bccf97084f5652)) (by yohimik, Claude Opus 5.5)
  The distributed execution page now says how a node picks: the longest
  chain first, counted in tasks below, a task put back behind its equals,
  ties by task name, and the node's share among the task's eligible
  executors rather than among every node of the run. It says why every
  node does not simply take the head (each refusal costs a round trip),
  why durations are not used (no node can read a signed time for a task)
  and where the order loses: among equal counts a long task's place is
  set by its name, with the simulator's two worst cases, and a node picks
  only among the tasks the first node has prepared, in name order.

  The chains cell joins the when-to-distribute list and the comparison
  page.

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

- say when distribution pays and which mode to choose ([0d75740](https://github.com/yohimik/dispat/commit/0d75740dc7e95c8d1cf53a6dff382ed2c6e29759)) (by yohimik, Claude Opus 5.5)
  The guide said only that short tasks finish sooner on one machine. It
  now says what a distributed run pays (a fixed start and a hand-off per
  task, admitted one at a time), what follows for even, uneven and
  levelled graphs, which cell measures each, and that no cell finds hybrid
  or interpretation faster than compilation, because every mode runs the
  same work on the first node. The comparison page lists the three new
  cells and the experiments page describes them; neither quotes a figure
  the owner's campaign has not recorded. The docs release's mode stage
  check now covers the new cells' export.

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

- leave nested package folders out of a running command's folder ([469ff8d](https://github.com/yohimik/dispat/commit/469ff8df9083dce179f9eedcbdb1a42434846877)) (by yohimik, Claude Opus 5.5)
  A capture taken while a publication command runs kept the command's whole
  folder as its check read it, and a check attributed every path of that
  folder to the command, other packages' folders nested inside it included:
  for a root package, the entire repository. A nested package versioned
  while the outer command ran was then built from a snapshot without its own
  version edit (E227), or, with the outer command waiting for its
  publication, published and tagged before E234 reported it.

  The folder a package holds is now one definition, execution.HeldFolder:
  its folder less the nearest package folders nested in it, resolved once
  per repository from the plan. The deepest-holder rule of the input check,
  the keep of a running command's folder, the attribution of a path to a
  window and the comparison of what an ended command left all read it. A
  keep's Except folders are staged from the working tree after the kept
  paths are restored, and the kept paths inside them are restored again, so
  a nested command still running keeps its own folder whatever the order of
  the keeps; an excepted folder no tree or working tree holds is staged as
  removed, since git add refuses a pathspec that matches nothing.

  The integration test covers both overlap orders from pass 4, overlap off
  (where the host publishes first in the repository's chain), a root host and
  three levels with two commands running. All five cases fail with the keep's
  Except dropped, and the publication and three-level cases fail with the
  ended window's comparison not excluding the nested folders.

- answer a feed read once the task it made ready is prepared ([7b5f694](https://github.com/yohimik/dispat/commit/7b5f6942c6e0b458f52c9e500d3c7ec385c25d6c)) (by yohimik, Claude Opus 5.5)
  In compilation and hybrid the first node signs a preparation event for a
  task as soon as the task is ready, and a proposal bound to a position
  before that event is refused as stale (SPEC 28.3). In a chain, the event
  that made the next task ready woke both nodes at once; each proposed it
  before its preparation landed and was refused, then proposed again. The
  12-task chain cell paid two refused proposals per hand-off, serialized
  on the first node with the proposal that won.

  A feed read, held or not, whose cursor precedes the event that made a
  task ready is now answered once the preparer has signed that task's
  preparation, for at most 150 ms, and at once when no preparation is due.
  The feed, the events and the claim rules are unchanged; only the moment
  of the answer moves.

  Chain cell, compilation, this VM: refused proposals per run 22 -> 11
  (only the node that lost the race), claim requests per hand-off 4 -> 2;
  interleaved runs (6 pairs, load 2.8-3.4) hand-off median 182-222 ms ->
  174-206 ms.

- poll quickly while a node waits for a run it is about to join ([b28cd2b](https://github.com/yohimik/dispat/commit/b28cd2be3f8e0b78161802a3a875f875eabed27e)) (by yohimik, Claude Opus 5.5)
  A node started beside its run polled its mailbox every 250 ms, so it saw
  the first node's probe up to a quarter of a second after it was written,
  and once it had answered the probe it saw the run's notice up to another
  quarter of a second after the run started. In the 16-task wide mode cell
  the first build started 0.71-0.94 s into the run; both waits were idle
  time on the critical path of every distributed run.

  A node now polls every 50 ms while it holds no run in its first two
  seconds, and for two seconds after it answers a probe until it reads that
  run's notice. Both windows are bounded, so a long-lived choreographer pays
  about forty extra listings per probe and nothing while idle. Claims,
  probes and the signed feed are unchanged.

  BenchmarkWorkerRunNoticeWait (testreport bench, 200x, count 3, simulated
  clock; rc 0ff7f06d with the same file minus the new fields):
    notice-wait-ms/op  259.8 -> 54.5
    polls/op (first 2 s) 8.0 -> 13.1
  Wide cell, this VM: first build 0.71-0.94 s -> 0.50-0.53 s.

- say when a dev-cycle pickup is given up for the run ([fc286f9](https://github.com/yohimik/dispat/commit/fc286f906572a23abc9558dea5ce05bc2060e787)) (by yohimik, Claude Opus 5.5)
  The plan logs one info line per provider version a package gives up to
  avoid a dev-dependency cycle, and the version stage a debug line when it
  writes the pre-run version instead; until now the first word was W197 at
  the package's next release. The autoversion page says so.

- refuse loader and engine names on the Docker client and keep builders ([42671e9](https://github.com/yohimik/dispat/commit/42671e9801959b5a193a2d45e5f648ae22894f56)) (by yohimik, Claude Opus 5.5)
  A multi-line or long task value reaches the container through the docker
  client's own environment under its own name. The rule that kept such a
  value off names the client reads only covered what dispat hands it, so
  LD_PRELOAD, DYLD_INSERT_LIBRARIES, KUBECONFIG, REQUEST_METHOD or OTEL_*
  could reach the dynamic loader or the client's libraries. No shell-
  independent way exists to rename a value inside an image, so the rule is
  now an explicit deny-list, documented with its reasons: the loader, the
  Go runtime with its TLS and proxy settings, telemetry, engine, registry
  and cloud credential lookups, and user and locale settings.

  The client's minimal environment dropped the variables a docker-
  compatible client needs: CONTAINER_*, CONTAINERS_* (podman's engine
  selection), NIX_SSL_CERT_FILE, KRB5CCNAME and KRB5_CONFIG now pass.

  A shared Buildx builder that failed verification was removed although
  another task or process could be using it. Dispat now never removes one:
  it uses the first of the name and its -2, -3 and -4 alternatives that
  verifies, creating the first that does not exist, and trusts a builder by
  name when Buildx prints no driver options.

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

- give up pickups by dependent and take back what closes no cycle ([674895d](https://github.com/yohimik/dispat/commit/674895d2348d0b530aa141c78171fe7d9b67f3e3)) (by yohimik, Claude Opus 5.5)
  The pickups a dev cycle gives up are examined by dependent in plan
  order and, for one dependent, by provider in plan order, whatever order
  the manifests list them in. Once both passes are done every pickup given
  up is taken back where its waits close no cycle with what is kept, so a
  version given up only for a cycle through a later one is kept: two
  packages that dev-depend on each other give up one version, not two.

- keep a cancelled unit out of the sources after any release ([2d93c09](https://github.com/yohimik/dispat/commit/2d93c09419922cf2064353fc31f93855072b7890)) (by yohimik, Claude Opus 5.5)
  A unit cancelled for core became core's contribution again once core
  released stable with the cancel in its history, so the next plan at the
  same HEAD bumped app by it (vector 44b). A commit is now discharged only
  where some release tag of the package, read by ancestry, contains it
  without a cancel that discards it. A cancel whose barrier covers units a
  prerelease carried keeps them and warns W171, also where it discards
  pending ones, so a partial cancel is not silent. Tests also pin that a
  breaking unit mid-train moves a never-released package and a depth-1
  group at major zero to 1.0.0, as the text says without
  preserveMajorZero.

- score only paid Sonic work and gate the slot beyond a quorum ([5ac61aa](https://github.com/yohimik/dispat/commit/5ac61aaa6980da640bdb9a186247b247df7c9f57)) (by yohimik, Claude Opus 5.5)
  Reputation cost gas only: zero-reward jobs and client-chosen task pairs
  scored, so score 100 took 100 free jobs, and a client could fill the
  third slot of two of three with its own wallet and recover 16.25% of
  the gross. A settled job now earns one point per whole S of its reward,
  at most three per task and five per counterparty and day; work under
  1 S is not history. Reaching 100 by self-dealing now costs about 35 S
  of commission plus gas over four days with five wallets, against about
  5 S of gas before.

  The slot beyond the quorum opens only after the client calls
  recordDisagreement while the first committers hold every slot. If they
  reveal the same digest, only they are paid and the client loses two
  points, so a wallet of its own admitted on a false claim gets nothing.
  A sponsor of a job, like its client, cannot hold a slot. The first node
  records the disagreement before admitting a third miner and admits
  proposals by on-chain score instead of random map order.

  Wallets still do not prove distinct owners: one operator with several
  funded wallets can fill a quorum, or supply the deciding result in a
  genuine disagreement and recover a share. The README's trust model and
  mining.md say what the contract enforces and what it cannot.

- place output-less mined tasks only on pinned miners ([cac289e](https://github.com/yohimik/dispat/commit/cac289e28e885784879ae0e2c84ecd77c64e9b5f)) (by yohimik, Claude Opus 5.5)
  Without declared outputs a mined result's digest is sha256 of the public
  offer, the success flag and no artifacts, so a miner could commit it
  without running anything and be paid, and replicas only agreed on a
  constant: lazy strictly dominated honest at every compute cost in the E2
  games. Every sharded task is in this class because shards cannot declare
  outputs.

  The first node now refuses such a task unless it runs on miners pinned
  in minerKeys with private visibility, where the project chose whom to
  trust. A contract cannot tell an executed command from a computed
  digest, and a client-chosen challenge proves execution only for commands
  that consume it, which no generic command does; declared outputs are the
  evidence a lazy miner cannot produce. mining.md states the rule.

- truncate a miner's console log and name the output limits ([c6e7859](https://github.com/yohimik/dispat/commit/c6e7859cb9d1381d2789567d81f3c15ad50e9f74)) (by yohimik, Claude Opus 5.5)
  Console output over 128 KiB made the log writer fail, so the Docker
  client died, the container was removed and the task was reported as a
  command failure, on chain a failure report. The miner now keeps the
  first 128 KiB and replaces the rest with one marker. The log is not
  part of the result digest, so the cut cannot change which results
  match; a test checks the digest with and without the log.

  Declared outputs over 8 MiB or 1,024 files failed with "artifact must
  be a regular file under a declared output root", which named the wrong
  cause. collect now says the outputs hold more than the limit a miner
  result may carry. The limits stay fixed: the first node must accept
  exactly what a miner sends, and mining.md says so. Three mutants (no
  truncation, the old size message, the old count message) each fail the
  new tests. Git transfers keep failing past their own bound.

- pay a disclosed Sonic quorum without the client's consent ([a161315](https://github.com/yohimik/dispat/commit/a16131573df057484ba04797443a508bfd6ff4de)) (by yohimik, Claude Opus 5.5)
  The client read every miner's result before payment and paying stayed its
  decision: letting the job expire refunded it in full, commission
  included. Now anyone, a paid miner included, can accept a disclosed
  quorum, and expire pays a disclosed quorum exactly as accept would; only
  a job without one is refunded. The Go miner sends the client only a
  sealed claim with its digest, and only once a quorum of results is
  committed, so a wallet of the client's own cannot copy it; it settles
  the job itself when nobody else does and releases its encrypted
  artifacts after the contract has paid its digest. The first node
  installs the first delivery whose artifacts hash to the paid digest.

  The client's remedy for a paid result it rejects is dispute within
  seven days of settlement. A dispute moves no money: it costs the miner
  two points and counts in clientActivity.disputes, and a miner refuses a
  client whose disputes exceed 10% of its paid tasks.

  In the adapted E2 model the counterexample "a revealed quorum is paid
  even if the client withholds acceptance" is gone for every policy; with
  100 S a withholding client now pays 100 S (65 S to the miner, 35 S to
  the treasury) instead of nothing. A digest can still be disclosed
  without payment when no quorum forms, but the artifacts are not.

- keep task values from the Docker client's helpers and host variables ([70272f5](https://github.com/yohimik/dispat/commit/70272f5a1bda3ea0afe20d7e9ecd194802259329)) (by yohimik, Claude Opus 5.5)
  A multi-line or long task value reached the container through the docker
  client's environment, which was the whole host environment plus the
  value. Whether the client misread it depended on a list of names it might
  read, which missed SSL_CERT_FILE, AWS_* and GIT_*, and a credential
  helper or CLI plugin the client started inherited the value, a PEM secret
  being the typical one.

  Such a client now gets a minimal environment built by dispat: PATH, HOME,
  the user and locale, TMPDIR, the ssh agent, XDG runtime and config
  folders, TLS and proxy settings and every DOCKER_* variable, plus
  DOCKER_CLI_HOOKS=false and the task values. A task value may not reuse
  one of those names, a DOCKER_* name or a Go runtime setting. The image is
  checked and pulled first with the host's own environment and no task
  value, and the run uses --pull never, so no credential helper starts.

  Variable names now follow what Docker carries: any UTF-8 name without
  whitespace, '=' or a leading '#', so `my-var` works as on the host. On
  macOS, a command whose arguments and environment pass the 1 MiB ARG_MAX
  is refused naming its largest variable. Shared Buildx builders are now
  verified before reuse: the name includes the Docker endpoint, and a
  builder whose driver or BuildKit digest differs, or that does not start,
  is removed and created again. The runtime exports its image reference
  rule for the configuration.

- say that a cut GitHub release body keeps its assets ([0ff7f06](https://github.com/yohimik/dispat/commit/0ff7f06dc0899e586da341ca14ccdee56ca2a2f1)) (by yohimik, Claude Opus 5.5)
  The records page described how a body over GitHub's limit is cut but
  not what happens to the release's assets, which the installer reads.
  They are attached as for an uncut body.

- announce the measured release speed and the Sonic miners ([0cd247d](https://github.com/yohimik/dispat/commit/0cd247db43af8cd04bde3783fc10bb84f4135c11)) (by yohimik, Claude Opus 5.5)
  The release-candidate caption and card still described the previous
  candidate: the catch-up experiment, the sign stage and planning on long
  histories.

  They now state what this candidate's measurements support, with the
  numbers of candidate 5077c62b: the 41-package release beside Nx, Lerna
  and Changesets, one run each; that distribution loses to a fixed hand
  split on short tasks and that each cell now has a local run; how the
  three distribution modes differ; and, as one line linking to the mining
  configuration, pinned Docker runtimes and miners settled through Sonic
  smart contracts. The caption stays under Discord's 2000 characters.

- state which speed comparisons the experiments support ([14e8c59](https://github.com/yohimik/dispat/commit/14e8c59c8ae306d81768c612c0b07fdd4ecc9c89)) (by yohimik, Claude Opus 5.5)
  The comparison page described the timing cells but gave no elapsed time,
  and the experiments page still said dispat lost the short-task mode
  cells by about 3 seconds, a figure from the campaign before the
  interpretation change.

  The comparison page now lists every speed comparison with its cell, what
  each tool does in it, the result and how far it goes: dispat releases
  faster than Nx, Lerna and Changesets in both timing cells, the six-package
  cell without the same release set; it is slower than the harness's split
  on short distributed tasks; Nx's own distributed execution, the LLVM cell
  on this candidate and Turborepo, Rush, moon, Bazel, semantic-release and
  release-please are not measured. The distributed execution guide gains
  which mode suits which workload and when one machine is faster. Every
  figure is candidate 5077c62b's, recorded on 2026-12-16.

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

- refuse a Docker image runtime on a Windows host by name ([849d804](https://github.com/yohimik/dispat/commit/849d8041aca4039d937b51be8cb6ffa15c612142)) (by yohimik, Claude Opus 5.5)
  The image runtime mounts the checkout at its own host path inside a Linux
  container. A Windows path such as C:\repo is no valid container path, so
  the command failed inside Docker with an error that did not say why, and
  the runtime guide did not state which hosts it supports. Dispat now
  refuses the command before starting Docker and names WSL and runtime.type
  os as the ways out, and the guide states that image runtimes need a Linux
  or macOS host. A Buildx target sends the checkout as its build context
  and is not refused.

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

- run a marketplace estimate outside a dispat project ([a1d5690](https://github.com/yohimik/dispat/commit/a1d5690a82229aa3d317ad46167fc3fdac6ea1a2)) (by yohimik, Claude Opus 5.5)
  The agent guide calls `dispat marketplace estimate` an offline estimate,
  yet it stopped with "config file not found" outside a dispat project.
  The estimate now runs without a configuration file, with the same
  one-of-one default a project without a verification block uses; the
  other marketplace commands still need a project.

- reuse one Buildx builder per pinned BuildKit image ([4bc95db](https://github.com/yohimik/dispat/commit/4bc95db0d271e54f43ea3b9c8a815845853c85f0)) (by yohimik, Claude Opus 5.5)
  Every dispat:build task created a docker-container builder and removed it
  with its state, so no build on a developer machine or in one CI job ever
  found a layer in BuildKit's cache: this repository's eight test:unit
  targets each rebuilt the shared Dockerfile.gotest stages from nothing.

  Builds now share a builder named after the first 12 characters of the
  BuildKit image digest. Dispat creates it on first use, under a lock for
  the process and with a second inspect when another process created it
  first, and keeps it. A choreographer keeps a builder of its own per task,
  because removing it is how a cancelled build is proved to have stopped.

  BenchmarkBuildxBuilderLifecycle, 200 builds, count 3, linux/arm64 VM,
  through testreport bench with a fake docker:

    revision                 builder-creates/op  removals/op  docker-calls/op
    rc ef24beed              1.000               1.000        3.005
    this commit              0.005               0            2.010

  The time a warm build saves needs a Docker engine; the owner's check
  script gains a buildcache group that times one target cold and warm.

- document the result limits a miner applies to a task ([6cd6b01](https://github.com/yohimik/dispat/commit/6cd6b01df4b90398341e994839fb851da0ebe169)) (by yohimik, Claude Opus 5.5)
  A command that a miner runs fails when its console output passes 128 KiB,
  and its result is refused when the declared outputs hold more than 1024
  files or 8 MiB. Neither ceiling was documented, so a verbose test run or
  a Go binary failed with a command failure or an unsafe-output error that
  did not name the limit. The runtime guide now lists the three ceilings,
  what each does when a task exceeds it and how to stay inside them.

- carry multi-line task variables into Docker containers ([c10553b](https://github.com/yohimik/dispat/commit/c10553beba41c345ffdc59e57b355d7eaac1d897)) (by yohimik, Claude Opus 5.5)
  The container runtime wrote every task variable to a Docker env-file and
  refused any value with a line break. Dispat itself puts one headline per
  line into DISPAT_FEATURES, DISPAT_FIXES, DISPAT_BREAKING_CHANGES and
  DISPAT_DEPENDENCIES, so a package with two units of one kind could run
  nothing under a Docker runtime: this repository's own vet sweep, checks
  lane and the sol release stages stopped before any container started.

  Single-line values still travel in the env-file. A value with a line
  break or more than 32 KiB is passed as a name-only --env and read by the
  Docker client from its own environment, which carries it byte for byte.
  A variable the client reads itself (DOCKER_*, proxies, PATH, HOME and
  similar) is refused there by name, as are a NUL byte, text that is not
  UTF-8 and an entry over the 128 KiB Linux limit, which Docker cannot
  carry. Repeated names keep their last value in both channels.

- settle Sonic jobs when the contract allows and refund failed escrow ([7448db1](https://github.com/yohimik/dispat/commit/7448db1ea89811013261d0e073bbebcf1de96ec4)) (by yohimik, Claude Opus 5.5)
  The coordinator waited for a reveal ref from every admitted miner until
  the offer expired, so one silent or outvoted miner voided a matching
  quorum's payment. It now polls isAcceptable and accepts as soon as the
  quorum has revealed and every other miner has revealed or passed its
  disclosure window. A miner reveals once isDisclosable is true instead of
  waiting for the client's seal ref, which a silent client never wrote,
  and its salt and digest are journaled before the commit transaction, so
  a restart between commit and reveal no longer costs it two points.

  A proposal whose confirmation reverts is skipped instead of ending the
  admission: a free Git ref aborted the task before. A confirmed miner
  that publishes no outcome by its deadline is timed out and replaced
  while admission is still open. A reported failure is excused on chain
  only when its evidence is the digest of the decrypted signed outcome.

  A failed job is cancelled and refunded at once when no miner holds a
  slot; the first node journals every job it opens and a later run
  refunds the expired ones an earlier run left funded. dispat marketplace
  withdraw moves a project-only signer's credit. The first node reads the
  deployed commission for maximumCommission and refuses timeouts over one
  day or expiries over seven days before signing; the deadline buffer is
  five minutes and a miner stops its command 30 seconds before the commit
  deadline.

  Each job's working evidence refs are pruned after it ends, keeping only
  the verified decision, and the result-repository probe lists only the
  job's refs: a repository-wide listing failed at about 8,000 refs. The
  new test lists and prunes beside 10,000 refs. The estimate defaults to
  one match, as a run without a verification block does. Bindings were
  regenerated with the abigen v1.16.7 library for the new methods.

- keep a cancel a prerelease was cut with after its tag ([ef58063](https://github.com/yohimik/dispat/commit/ef58063a2d9cc4b88d06155035d50b13b6b4a911)) (by yohimik, Claude Opus 5.5)
  A unit cancelled before a prerelease was cut counted again once that
  tag existed: every commit the baseline tag contained was taken as
  released, and a cancel cannot reach released work. contracts/sonic
  planned 0.1.0-rc.0 -> 1.0.0-rc.0 for a breaking unit cancelled before
  rc.0. A commit is now released by the train only where some prerelease
  tag of the train contains it without containing a cancel that discards
  it for the package, for the package's own bump, its sources and a
  propagated contribution alike; a cancel after that prerelease still
  cannot retract it. On rc only sol's plan changes, to 0.1.0-rc.1.

- give execution limits units in the execution reference ([21e570a](https://github.com/yohimik/dispat/commit/21e570a41219481f70448c16076111d6f3df9dea)) (by yohimik, Claude Opus 5.5)
  The owner's runtime work made execution.timeouts and the transfer limits
  take units (60s, 10m, 2GiB) and warns "Unitless execution limits are
  deprecated" for a plain number, and added execution.decentralized for
  miner placement. The execution reference, which the distributed
  execution work rewrote, still said every timeout is in seconds and
  showed plain numbers in its example.

  The example now uses units, the timeouts and transfer sections say what
  a value may be and that a plain number still reads as seconds or bytes
  with a warning, and the key table names decentralized and that it cannot
  be combined with choreographers. Checked against a scratch repository:
  the example loads without a warning, and preflight: 60 warns.

- state once which commit.include files an input check compares ([0f0368c](https://github.com/yohimik/dispat/commit/0f0368c00d1ec294bae44cbcc0642a705793f0c2)) (by yohimik, Claude Opus 5.5)
  Two lines of work wrote the same rule into "Publishing on the
  orchestrator": the engine change that compares only the files a relevant
  package or no package holds put it into the section's first paragraph,
  and the specification round added a paragraph of its own two paragraphs
  later, with the pattern-include case the first one lacked. The merged
  page said it twice.

  The first paragraph now names the relevant inputs and points to the later
  paragraph, which keeps the whole rule: the deepest folder owns a file, a
  file no package holds is compared for everyone, an include naming a file
  deeper than its holder keeps it compared, and a pattern counts as the
  root.

- say which commit.include paths an input check compares ([f6630b8](https://github.com/yohimik/dispat/commit/f6630b8fbe0276641bffb6f8d048ef51ed46df72)) (by yohimik, Claude Opus 5.5)
  A changed file belongs to the package with the deepest folder holding it
  and is compared only where the check reads that package; a file no
  package holds, or one an include names more precisely than its holder's
  folder, is always compared. Ahead preparation leaves irrelevant packages'
  folders out of an include's read.

- give up a dev-cycle pickup only where its wait would close a cycle ([0fc5b80](https://github.com/yohimik/dispat/commit/0fc5b80ee1fb62fb55e7d359f8f890e6f2071d6d)) (by yohimik, Claude Opus 5.5)
  Round 9 left out every picked-up version from a provider on a cycle with
  its consumer that no edge of the orders put first. Checkers A and C showed
  that this also dropped versions whose waits close no cycle: in checker C's
  case (app depends on core, app and fixtures dev-depend on each other,
  feat(fixtures) and feat(core)^, core fails) app was blocked though nothing
  of fixtures waits for app, and a direct edge rather than a path of the
  orders decided which provider counted as first.

  The plan now models the run's order at the grain the waits need: each
  package's version stage, build and record, the publication, propagation
  and blocking order between records, and the builds' waits under the
  provider relation. A pickup makes the consumer's version stage wait for the
  provider's record and, without a cause of its own, its record too. Pickups
  are given up one at a time in the plan's order, first those of consumers
  with a cause of their own, only while one of their waits lies on a cycle
  that the fixed edges do not already imply; a pickup that closes no cycle
  keeps its version. A distributed run's chain of records per repository now
  follows the edges stated before it instead of the bare plan order, so it
  closes no cycle the waits avoided.

  TestReleaseDevCycleKeepsEveryPickupThatClosesNoCycle (checker C's and
  checker A's cases, here and distributed) and the new plan tests fail
  before this change.

- leave other packages' folders out of an include's read scope ([3c19685](https://github.com/yohimik/dispat/commit/3c19685d2b2a4092d8b20b4007598a3b68598be1)) (by yohimik, Claude Opus 5.5)
  The first node prepares a build ahead only while no unfinished step can
  write what its inputs are compared over. A commit.include pattern, or a
  folder holding the package folders, made every other package's version,
  publication and record step such a writer, although the check leaves
  their folders to them, so in the 41-package fixture with include
  packages one build of 41 was prepared ahead.

  A read folder now names the folders of the packages the task was not
  built from that lie inside it, and a writer of only those folders holds
  the task back no more; an include that is such a package's folder reads
  nothing, and one naming a file inside it still waits for that package's
  steps, as the check compares it.

  Measured on the 41 independent packages with include packages,
  interleaved, load 2.2 to 3.8: 38.9, 44.6, 40.3 and 37.7 s with 41 builds
  prepared ahead, against 47.1, 45.0, 43.0, 44.2 and 42.6 s with one;
  without the include 39.0 to 40.2 s.

- compare only the files a relevant package or no package holds ([4025625](https://github.com/yohimik/dispat/commit/40256251e8f42038f0171f2a99e4686227702761)) (by yohimik, Claude Opus 5.5)
  A commit.include path that holds the package folders, such as packages
  or the repository root, made the relevant-input check compare every
  folder it reaches: another package's record wrote its changelog there,
  and a consumer's version frame its manifest, after a package was built,
  so a distributed release withheld that package with E227 while a local
  release of the same plan published it. §28.6 compares the relevant
  packages' folders and the shared files outside every package folder.

  A changed path is now compared only where the package with the deepest
  folder holding it is in the checked package's relevantPackages set,
  where no package holds it, or where an include names it inside its
  holder's folder, such as the lock file of a repository whose root is a
  package, which stays compared as before. The rule applies in the check
  before a publication, the check after a frame and the recheck after an
  overlapped command, and so also to a package nested inside a relevant
  one. Starting from the coverage agent's proposal, which made a root
  package hold every shared file.

  The include test runs again: before, both include cases withhold b with
  E227 naming packages/a/CHANGELOG.md and packages/c/package.json; now all
  four cases pass in 3 runs of 3, and a shared file under the include
  written by something else after the build still withholds b, naming
  that file alone. The six-package fixture with include packages failed with E227
  before and releases now.

- state the kept folder of a running command and an uncaptured end ([973116e](https://github.com/yohimik/dispat/commit/973116ed5d3deb7c98a756e10a865d92fc7abc3e)) (by yohimik, Claude Opus 5.5)
  The engine now reads a running publication command's folder, in every
  capture of the checkout, as the command's revalidation captured it, starts
  a command only once a capture in progress has ended, and closes a
  command's window taking nothing where its end cannot be captured; it
  registers a native write as the repository stores it at its path.
  Sections 28.3 and 28.6 and the execution reference say so, and the design
  history records it.

  The folder block gained a command that creates and deletes a file twice
  (944 time lines) and one whose end is not captured (500), both exact, and
  a falsification that leaves that window open; each check stays under 80 s
  in Mathics.

- state the command window of a folder check as the engine keeps it ([679ab5f](https://github.com/yohimik/dispat/commit/679ab5fb892fdc43f612ce9a0fc9a099063a95df)) (by yohimik, Claude Opus 5.5)

- leave a dev-cycle provider's version to the dependent's next release ([38a4e35](https://github.com/yohimik/dispat/commit/38a4e35111772381af2f2c2c1ad3959b9f7705a3)) (by yohimik, Claude Opus 5.5)
  Section 19.3 makes a dependent with no cause of its own wait for the
  outcome of every provider whose version it would count, whatever the edge
  kind. Along a cycle through devDependencies (lib depends on core,
  testutils on lib, lib dev-depends on testutils, plan from feat(core)^^)
  that wait meets the publication order head on. The engine did not hang:
  it refused the ordinary release as E233 before dispatch, here and
  distributed, and under the default build relation it refused the
  workspace itself.

  The plan now lists, per consumer, the providers on a common cycle of the
  workspace graph with it that no edge over publish.orderKinds or
  propagation.kinds orders first. Such a provider is left out of the
  consumer's Updates, so it is neither waited for nor counted as a picked-up
  version, and the version stage writes the version it published before
  the run. The waits that remain run between cycles or along the order, so
  they close none.

  TestReleaseDevCycleLeavesTheBackPickupToALaterRelease (local and
  distributed, with and without core failing, under a one-minute limit)
  and TestDeferredPickupsBreakEveryCycleOutsideThePublicationOrder fail
  before this change. Requirement PUB-39 maps them; the spaces reference
  says what such a cycle does.

- drop the unused written mark of folder registrations ([7377128](https://github.com/yohimik/dispat/commit/7377128f7d4f29b4bbf9790797e2aec47174d2d3)) (by yohimik, Claude Opus 5.5)
  Nothing in production marked a registration's writes done before its
  end, so its Written reading always equalled Closed (pass 3b F3B-STYLE-1).
  The mark, its method and the reading are gone, and the check expects the
  registered content alone once a writer has ended after the build read
  the folder, which is what it did.

  Comparing a registered mode had no test (N14): a case now changes the
  mode of a registered file. The restoration paragraph of the distributed
  execution page said a restoration reads only the index; it lists the
  folder's changed and untracked files in the checkout as well (F3B-DOC-1).

- keep a running publication's folder out of every capture ([79a0789](https://github.com/yohimik/dispat/commit/79a0789f3be2cdd4b894dec18fc386930186cd43)) (by yohimik, Claude Opus 5.5)
  Round 7 stopped captures from keeping the folder of a running publication
  command, so a capture taken while a command creates and removes files in
  its own folder, as npm pack does with its tarball, cargo publish with
  target/package or Gradle and Maven with their build folders, walks that
  churn and can fail twice. A sibling's build dispatch, or its revalidation
  before its own command (pass 2's F-LANE-3), then stopped the run: in the
  new integration test the old engine fails every churn case, overlap on
  and off, with E228 after a gate timeout.

  Every capture taken while commands run, for a build, a revalidation, the
  check after a frame or the end of another command, now takes a running
  command's folder from the capture its own check accepted, which the
  window rule gives to the command anyway. A command starts only between
  captures, under a lock of its own rather than the snapshot guard, so its
  start waits for no frame. Where a kept path would be reported, the check
  reads that one file from the working tree: a path the command changed
  since its check is the command's, one it did not change is compared as
  before. A write into a folder whose command is not running is still
  reported.

  Measured against integration, interleaved, load 1.5 to 3.1: 41 packages
  in one version group 43.3 and 41.8 s against 41.3 and 41.6 s, git
  processes 15100 and 15077 against 15074 and 15042; 41 independent
  packages 38.3 s against 38.2 s; six packages 4.30 to 4.49 s against
  4.35 to 4.36 s, and 6.09 to 6.13 s against 6.13 to 6.25 s in a group.
  Each churn case now passes in 1.3 to 1.8 s.

- say which stale refusals the first node repeats after lock loss ([684c3f3](https://github.com/yohimik/dispat/commit/684c3f31fdcdef358e90c474392e2700438b18c4)) (by yohimik, Claude Opus 5.5)
  Checker A (round 9, N4): section 28.3 said that after lock loss "only a
  proposal it decided before gets a signed answer, its receipt or refusal". A
  stale refusal writes no event, so whether it is repeated after the loss was
  open. Both readings are safe, since the ledger alone determines it.

  The engine's answer, measured with a probe and now pinned: the lookup
  derives a stale refusal from the replayed ledger before any lock check, so a
  proposal bound to a ledger position that a dependency event follows is
  refused as stale after lock loss whether or not it was decided before; a
  proposal bound to a position the ledger does not hold reaches the decision,
  which needs the lock, and gets no answer, like every other new proposal.
  Section 28.3, vector 56 and the distributed-execution page now say that, and
  DESIGN-HISTORY records why.

  TestClaimBindingAdmitsNothingAfterLockLoss now also requires the stale
  refusal of a proposal decided stale before the loss and of one never decided,
  and no answer for a proposal bound to another ledger's position. Under a
  mutant that checks the lock in the lookup's stale branch it fails, and it is
  the only claim-binding test that does. verify.sh passes.

- describe claim refusals in the docs as protocol 5 decides them ([23e5396](https://github.com/yohimik/dispat/commit/23e53963ae1b9f6e42c184d0f400ddfa199081f1)) (by yohimik, Claude Opus 5.5)
  Verification pass 3 (F3-DOC-2): the distributed-execution page said that a
  proposal bound to a position from before the orchestrator last started is
  always refused as stale. Since 51e19cd0 removed the admission floor that is
  false: a restarted orchestrator rebuilds its dependency positions and its
  index of claims and refusals from the ledger it replays and judges such a
  proposal by its dependencies (TestClaimBindingRefusesUnknownPositionsAnd-
  KeepsRefusalsAcrossARestart refuses it for capacity, not as stale).

  The section now also states what rounds 2 to 5 added and the page never
  said: the lookup comes first, so a decided proposal gets the same receipt or
  refusal again, also after a restart; a proposal reusing the ID of another
  proposal of the same task with other contents gets no signed answer; a
  refusal of another proposal and a refused join are no dependency; a position
  the ledger does not hold is stale; the MUST admit binds an orchestrator that
  holds the lock; every refusal that is not stale is on the ledger before the
  node's answer, so a node that restarts finds it and frees its slot (now
  driven by TestExecutionClaimRefusalEventSettlesARestartedNodesSlot); after
  lock loss no new decision is made. A grep over packages/docs found no other
  statement of the claim rule (the "stale ledger epoch" of worker message
  validation and the pickup text of configuration/execution.md are other rules).

- give ahead preparation its own section and state its assumption ([4d90da2](https://github.com/yohimik/dispat/commit/4d90da211f75a3af215bf8cb4332868b80e83cf3)) (by yohimik, Claude Opus 5.5)
  The paragraph on how compilation and hybrid prepare a delegated task's
  inputs ahead sat under the heading on input identity in interpretation,
  and stated as a fact that a version, sign, publish or record step writes
  only its own package's folder, though the hooks and commands of those
  steps are the user's. It now has a section of its own, says that dispat
  assumes this, and says what follows when such a command writes a folder
  a prepared task reads: the task is built without that write, and the
  check before its package's publication withholds the package with E227.

- say when a first node frame waited and correct the overlap page ([d7d0544](https://github.com/yohimik/dispat/commit/d7d0544434d33844e74d89c574974a0e8941d4e6)) (by yohimik, Claude Opus 5.5)
  A first node frame that was ready before a slot of the first node's own
  budget was free started without a word, so a run whose sign and version
  frames queued there told nobody why. It now says so at debug level with
  how long it waited and the capacity.

  The page on overlapping publication commands still said that a version
  group member's frame writing a sibling's input during a command is
  reported as E234; the check takes the native step's registered writes and
  a restoration's for theirs, compares the record files, and reports a hook
  or script of that stage as E234. The page now says so.

  The new log fields name their keys with constants, and the wait for a
  local node slot refuses a nil authority of the concrete type, which the
  interface's nil check did not catch.

- take a folder writer's writes from its registration, not captures ([86ff028](https://github.com/yohimik/dispat/commit/86ff0286dff97819c147017e7c849bda3b796df1)) (by yohimik, Claude Opus 5.5)
  The run took a write in a package's folder for its own writer's from two
  captures of the checkout around the writer, so a foreign write that landed
  while a restoration or a group member's frame ran was taken for the
  writer's, and so was every file the frame's scripts wrote. §28.3 and §28.6
  now recognise trusted writes by what the writer states.

  A restoration registers, inside its guard and before it writes, each path
  it takes back with the index content it restores and each untracked file
  it removes as absent. The native step of a group member's sign or version
  frame runs each manifest writer on a copy beside the file, registers the
  bytes it will write and renames the copy over the file. Scripts register
  nothing. A publication command, a script, is known by its window: while it
  runs a path of its folder is the command's where it differs from what its
  revalidation read, every path where the reader read the folder after
  that, and once it ended the paths it took must hold what it left. Every
  check, the one after a native frame included, replays these per path in
  the order of one clock that also orders the captures. Captures no longer
  read a running writer's folder as it was; the revalidation after an
  overlapped command compares the other commands' folders and the record
  files.

  New gated tests fail on the integration head for a foreign write during a
  frame, a frame script's write and two writes the check after an overlapped
  command missed; mutations of each change fail them. On the 41-package
  version group the frames cost 91 to 99 ms per run instead of 266 to 290,
  and the run starts about 280 fewer git processes; release times overlap.

- leave a failed or skipped package out of the check after a frame ([e828aaf](https://github.com/yohimik/dispat/commit/e828aafc49ebabc7d16925e609f0e4ccbe97407f)) (by yohimik, Claude Opus 5.5)
  The check after a native frame compared the accepted build of every package
  of the repository whose publication had not started, failed ones included.
  A package whose build was accepted and whose beforePublish hook then wrote
  into its folder and failed was reported as a withheld publication with
  E227, and the version frame of an unrelated package that ran after it
  failed with it, so that package was not released either.

  §28.3 makes the check guard a later publication or record that uses the
  build, and a package whose outcome settled, published, failed, skipped or
  cancelled, has none left. A consumer that still publishes compares that
  package's folder as one of its own inputs. The check now also leaves out
  every package whose outcome settled.

  The new integration test fails on the integration head (2 of 2) and
  passes with the change (10 of 10). It fails again with the answer not
  passed to the check, with the skip disabled, or with only published
  packages counted as settled.

- count a picked-up version only once its provider has published ([f29b296](https://github.com/yohimik/dispat/commit/f29b29625860339f0f0aca77d3692780e1198da3)) (by yohimik, Claude Opus 5.5)
  Checker C asked what a version picked up over an edge outside
  publish.orderKinds means when SPEC 19.3 decides the dependent: nothing
  orders the provider first, so its version may not exist yet or may still
  fail. The engine already answers it: a package whose every cause comes
  from packages releasing in the run waits for each of their outcomes,
  whatever the edge kind, before it is decided. 19.3 now says so, run()'s
  order names those waits, and the configuration reference describes the
  wait. Nothing a user sees changes.

  DESIGN-HISTORY credits checker A alone with the depth case and gives
  both checkers' counts with their domains.

- leave a package whose command started out of the check after a frame ([f180dd7](https://github.com/yohimik/dispat/commit/f180dd7edd346915defca500e0fc56a386fd7cd6)) (by yohimik, Claude Opus 5.5)
  The check after a native frame left published packages out (49afc802),
  but still compared a package whose publication command was running. When
  another command wrote into that package's relevant inputs while it ran,
  the check after the next version frame reported "publication withheld"
  for a package whose command could no longer be withheld, signed an input
  invalidation and failed the frame that was writing, so a third package,
  the frame's own, was never released. §28.3 makes that check for the
  dependent publication or record that uses a Result; once the command has
  started nothing of it can be withheld, its record is not withheld for
  such a write, and the revalidation after an overlapped command is the
  one that reports a write during it (§28.6, vector 19e).

  The executor marks a package when its publication command starts, and
  the check after a native frame leaves out every package whose command
  started or that is published.

  TestExecutionGroupMemberFrameDuringAnOverlappedCommandIsItsOwn, its case
  in which d's command writes into a's folder while b's runs: the previous
  commit's binary fails a's version frame (a not released, E227 on b);
  with this one b alone is reported, with E234, and a, b and d are tagged.
  TestExecutionPublishedPackageInputsAreNotCheckedAgain still passes.

- read the run's own folder writes as theirs after an overlapped command ([78e1137](https://github.com/yohimik/dispat/commit/78e113721b127f0c45964bc583b2d63e18582675)) (by yohimik, Claude Opus 5.5)
  The revalidation that follows a publication command which overlapped
  another compared the package's relevant inputs with what its check
  before the command accepted, leaving out only the folders of the
  overlapping commands. It did not read the writes of the run's own
  writers of a package folder as theirs, as the check before a command
  and the check after a native frame already do: a version frame of a
  member of the package's version group that wrote its own folder while
  the command ran failed the run with E234 on a package that had done
  nothing wrong. Whether it did depended on scheduling.

  The revalidation now passes its changed paths through the same filter,
  with the capture before the command as the state the build was read
  against and the capture after it as the current one: a path counts as
  unchanged where the writer found it as that capture held it and it is
  now as the writer left it. A write by anything else into the folder
  during the command is still reported (§28.6, vectors 19e and 19g).

  TestExecutionGroupMemberFrameDuringAnOverlappedCommandIsItsOwn forces
  the order with gate files: b's command overlaps d's, a's version frame
  writes a's folder while b's command runs and a's own publication starts
  only once no command runs. With the filter call removed (the integration
  binary at the previous commit) both cases fail: b is reported with E234
  for a's package.json; with it the frame's write passes and a write by
  d's command into a's folder is still reported, naming that file alone.

- explain that a publication holds an orchestrator slot through its hooks ([a1b16df](https://github.com/yohimik/dispat/commit/a1b16dfbb7a33d0bdf787d3bd26197cbd94dabfc)) (by yohimik, Claude Opus 5.5)
  A package's version stage could wait behind another package's
  beforePublish hook in a distributed release without overlapping
  publications. The repository's native lane was suspected, but no lane
  does it: the publication frame never takes that lane, which only the
  orchestrator's own sign, version and lock-file frames and restorations
  take. Each first-node task, those frames and every publication with its
  hooks, takes one of the orchestrator's execution.concurrency slots while
  it runs, as §28.2's node capacity says, and the default is one slot, so
  the version frame that became ready while a hook ran waited for that
  hook. With two slots it runs beside the hook. Nothing is narrowed: a
  hook runs commands and holds its slot like any task.

  The execution reference now says so, and the restoration test gains the
  case the earlier one avoided: the blocking provider fails at its
  prepublication gate on a first node with two slots, and `ui`'s version
  frame and `docs`'s build run before the gate ends. With one slot that
  case fails: `docs` builds only after the gate ended. The comment that
  blamed the native lane is corrected.

- wake a node slot waiter when a task of the process gives one back ([2837a25](https://github.com/yohimik/dispat/commit/2837a25061de3b679142e92fed48dd33ddd57544)) (by yohimik, Claude Opus 5.5)
  A task of the first node that waits for one of the node's slots, a
  publication or record, a native frame after a refused claim, an outcome
  hook or a local sweep task, tried the durable slot authority again every
  100 ms. When a task of the same process gave a slot back, the waiter
  found it only at its next poll.

  The slot authority now signals every release it makes in this process,
  and a waiter takes that signal before each reservation it tries, so a
  release between a refused reservation and the wait is not missed. A slot
  another process gives back is still found by the poll; the poll is never
  taken as evidence that a task stopped.

  BenchmarkLocalSlotHandoff (testreport bench, linux/arm64, 10x, count 3;
  four tasks of one process want one slot, each holds it 2 ms; poll is the
  waiter with no release signal, the integration head's path):

    metric                      poll            wake
    wait-ms/task                154.3-155.7     18.7-19.2
    reservation-retries/task    1.500           1.500
    ns/op (one round of four)   310-313 M       40-41 M

  In the six-package release no task waited for a slot. In the 41-package
  release (one choreographer, compilation, a measurement build that logs
  each wait; wake and poll interleaved), tasks waited 1.49-1.53 s in all
  with the signal and 2.15-2.22 s without it; the release took 38.7-39.8 s
  and 39.1-39.5 s, within noise, and against the integration head 39.3 s
  and 38.9 s. Every run published 41.

  TestLocalSlotWaitTakesASlotReleasedHere gets a slot released between a
  refused reservation and the wait within half a poll interval; taking the
  signal after the reservation, or ignoring it, fails it.
  TestNodeSlotReleaseWakesThisProcess covers both kinds of release and a
  refused one; dropping the signal from a local release fails it.

- leave a published package out of the check after a native frame ([7d7169b](https://github.com/yohimik/dispat/commit/7d7169b00d9c0221314e99bfe15ea6e0d08ef534)) (by yohimik, Claude Opus 5.5)
  After every version, sign or lock-file frame the first node compares
  the accepted builds of that repository with the checkout, and a change
  signs an input invalidation that stops the run. It compared packages
  that were already published and recorded too. When a published package
  then wrote into its own folder, from its announce stage for example,
  the next native frame of another package found the change: it reported
  "publication withheld" for a package that was already out and failed
  the frame that was writing, so a package with a fix of its own whose
  version frame waited for its provider's record was never released.

  §28.3 makes the check for the dependent publication or record that uses
  a Result, and says a record that follows a command that already ran is
  not withheld for such a write. A published package's build feeds no
  effect of the run any more: its publication ran, its record is not
  withheld, and a consumer's own check compares the consumer's inputs. So
  the check now leaves published packages out. The executor hands it a
  predicate over the run's results with the frame's stage and package.

  TestExecutionPublishedPackageInputsAreNotCheckedAgain fails with the
  integration binary (b reported withheld, z failed at its version
  stage, exit 1) and passes 4/4. Mutations: checking published packages
  instead of the others fails it; skipping every package fails the unit
  test of the selection.

- report a script that failed on a node as the package's own failure ([a25178b](https://github.com/yohimik/dispat/commit/a25178b47a5a671e435deae4f7d7d68e99d383a2)) (by yohimik, Claude Opus 5.5)
  A hook or command that failed on a node was reported with E227 and the
  io-integrity category, "ui:1: could not be executed: the node reported
  the build frame as failed (exit 4)". The node had executed the frame;
  its script failed. The same failure in a frame run on the orchestrator,
  or in a release with no workers, carries no code: the package fails at
  its stage with the script's exit status, as §19.3 describes, and §28.9's
  io-integrity is for input or output data that cannot be used.

  A result whose before hook, commands or after hook failed now fails the
  package with no code: "the node build-a reported that a command of the
  build frame failed: exit status 4". The stage, the label of the failing
  part, the onFail hook and the exit status of the run are unchanged; the
  event lines about the package lose "code": "E227", and so does the
  package.failed webhook's code. A frame that failed at its inputs, its
  outputs or its deadline keeps E227, and so does a cancelled one. A sweep
  task gets the same treatment, wherever it ran.

  TestExecutionRemoteBuildFailureFailsThePackageLocally (before hook,
  script, after hook) and TestExecutionRunSweepFailuresAreThePackagesOwn
  (on a worker, on the orchestrator) fail with the integration binary and
  pass. TestNodeReportedScriptFailureIsThePackagesOwn covers the six
  parts; treating an input failure as a script's, or no failure as one,
  each fail it.

- version the first node's ready frames in plan order ([19a0def](https://github.com/yohimik/dispat/commit/19a0def46052a2023d677b46563a6d72297421be)) (by yohimik, Claude Opus 5.5)
  In a distributed release the first node's own sign and version frames
  each hold one of its slots. All the frames that became ready together
  were started at once and waited for a slot by polling it, so they ran
  in whatever order the polls landed, most often the reverse of the plan.
  In the six-package release (core, then api, cli and ui behind core's
  record, one choreographer, publications chained in plan order) ui was
  versioned first, its build took the only worker slot, and api's
  publication, the first of the chain, waited a whole build longer.

  The executor now starts those frames, the first node's build-budget
  frames of a compiled run, no faster than the node's capacity, in the
  order they became ready, which among frames ready together is the
  plan's; the lock-file frames keep the budget that serializes them, and
  the run's budgets still bound every frame on the signed broker. The
  next frame takes the slot the previous one gave back without polling.

  Release, run-release-dist.sh (one choreographer, publish = 0.2 s write),
  interleaved, integration head 0f20da8f vs this commit, same VM:

    shape, mode          runs  integration head     this commit
    six, compilation     6+6   4.433-4.467 s        4.181-4.217 s
    six, hybrid          2+2   4.184-4.479 s        4.195-4.217 s
    wide (41), compil.   2+2   37.27-37.33 s        36.54-37.33 s

  Every run published 4 (41); the versions ran ui, cli, api with the
  integration head and api, cli, ui with this commit.

  BenchmarkFirstNodeFrameStarts (testreport bench, linux/arm64, 20x,
  count 3; eight version frames ready together on a first node of capacity
  one; off is FirstNodeConcurrency zero, the integration head's path):

    metric                    off              on
    out-of-order-starts/op    6.000            0
    slot-polls/op             100.0-103.2      7.5-12.6

  TestFirstNodeFramesStartInReadyOrder fails when the frames start all at
  once.

- let a group member's own version frame withhold no sibling ([4400256](https://github.com/yohimik/dispat/commit/4400256a65cdfb939f56a65113b5295c4ff3c837)) (by yohimik, Claude Opus 5.5)
  The members of a version group read each other's folders in a
  distributed run, because they release as one version, but nothing orders
  one member's sign or version frame before another member's build. A
  member whose version frame waits for a provider's record, because it has
  a cause of its own, wrote its folder after its sibling was built from
  it. The check that follows every native frame then read that write as a
  change to the sibling's inputs: it reported "publication withheld" for a
  sibling that was already published and failed the writing member's
  version frame, so the group split, with the sibling at the new version
  and the member not released, where a run on one machine released both.

  Ordering every member's frame before its siblings' builds would hold
  each sibling's build behind that provider's record, on one machine too,
  and closes a cycle in a valid graph (a member picks up a provider that
  consumes a sibling). Instead the frame is a writer of its own folder,
  like the package's publication command and the restoration of its
  folder: while the frame holds its guard, whose shared side keeps every
  capture out and whose repository lane keeps every other native writer
  out, the coordinator captures the checkout as the frame finds it and as
  it leaves it, before the check that follows the frame. A sibling's check
  then reads exactly that write as the frame's own; every other write in
  the folder is still a changed input. Only a package that another
  releasing member of its group reads is captured, two captures per sign
  or version frame.

  TestExecutionGroupMemberVersionFrameAfterASiblingBuildWithholdsNothing
  fails with the integration binary (exit 1, a not released) and passes.
  Mutations: the observer not wired fails it; the frame told after the
  check and captures that take the guard's exclusive side fail unit tests.

- let a restored folder withhold no consumer that proceeds past it ([e00d3fe](https://github.com/yohimik/dispat/commit/e00d3fef9848436cd484e199555c3e12e8a84281)) (by yohimik, Claude Opus 5.5)
  Under §19.3 a consumer that depends on a failed or blocked package only
  over an optional edge keeps the contribution behind it and publishes
  (vector 79). In a distributed run such a consumer could still be
  withheld: when its build read the package's folder while it held the
  package's version edit, and the package then failed or was skipped and
  its folder was restored, the consumer's pre-publication check found the
  folder changed and withheld it with E227. A run on one machine published
  it, and the change was the run's own restoration of a version that never
  shipped.

  The restoration is now a trusted writer of the package's own folder, as
  the package's publication command already is (§28.6). The coordinator
  captures the checkout as the restoration finds it and, under the same
  exclusive guard, reads the folder that way in every capture until the
  restoration ends; then it captures what the restoration left. A check
  ignores a changed path in that folder only when the consumer read it as
  the first of the folder's writers found it and it is now as the last of
  them left it, with nothing written there between one writer and the
  next, so a publication command followed by the restoration of the same
  folder is followed through both. A write by anything else before,
  between or after them is still a changed input. The consumer's
  manifests still name only what the package published (§19.5): its
  version frame either reads nothing of the package or waits for its
  record over an optional edge.

  TestReleaseContributionSurvivesTheRestorationOfAFailedOptionalDependency
  (ui fails at its gate, or is skipped behind a blocking provider whose
  test failed, on one machine and with the builds on a choreographer):
  the integration binary withholds docs with E227 in both distributed
  cases, the fix publishes it in all four. A write into the restored
  folder after the restoration is still reported, naming only that file.
  Mutations: no observer wired, the observer told after the restore, the
  end or the link condition dropped, and no keep during the restoration
  each fail a test. Each restored folder costs two captures.

- leave a run that admitted the node's name as another member ([3308683](https://github.com/yohimik/dispat/commit/330868352010c1895cbbeea4c6fa598351946f37)) (by yohimik, Claude Opus 5.5)
  After the second recovery (a node's node-state folder removed), a run
  that admitted the node before can no longer give it a task, and the node
  sets that run's notice aside. When the node had been killed rather than
  stopped, it had not drained itself, so the run still counted the earlier
  member as an eligible node and waited for it with no end: its build
  could never claim, and the admission deadline never applied.

  The recovered node now leaves such a run as the member the run admitted,
  with the signed drain every leaving node sends (§28.4), naming that
  member's capacity authority from the signed roster. The run then no
  longer counts it, so a task no other node can take fails at the admission
  deadline with the signed no-claim failure, and the run ends. A drain
  releases nothing; claims accepted from the earlier member settle as
  before. A run whose signed ledger already shows it stopping or sealed is
  set aside at debug without a drain or warning, so a leftover notice of an
  ended run no longer warns on every start. An unreachable orchestrator is
  tried on at most three polls; the warning's verify field says whether the
  node left, could not, or was refused.

  TestExecutionRecoveredNodeLetsTheWaitingReleaseEnd fails with the
  integration binary (the release never ends within 60 s) and passes in
  about 12 s; the next release from the same checkout publishes. The
  interrupted-run test now expects no warning for that ended run. Mutations:
  no attempt bound and ignoring the ledger's stop each fail a test.

- prepare a ready build while only unrelated native writers remain ([6c9cab7](https://github.com/yohimik/dispat/commit/6c9cab7c827f010452f07ea09f8f1e05404314c2)) (by yohimik, Claude Opus 5.5)
  The first node prepared a ready task ahead only when the task preceded
  every unfinished native writer. In a release every package's version,
  publication and record is such a writer, so a build was prepared ahead
  only if it preceded the whole release, and almost every build was
  prepared on its first proposal instead, which the first node refuses.
  Each pass also compared every ready task with every writer.

  A task is now held back only by an unfinished writer it does not precede
  that can write a folder its inputs are compared over (§28.3: unrelated
  native writes do not invalidate a Result). The app answers the folders
  from the plan: a task reads its package's, its build providers' and its
  version group's folders and the commit.include paths; a version, sign,
  publication or record writes its package's folder; a lock-file step,
  beforeAll and any other first-node stage may write anywhere. Without an
  answer a task reads, and a writer writes, everything, as before.

  The blocking writers are counted per task once per run, from a folder
  index and the task's descendants, and released when a writer ends. The
  candidates are kept from the ledger: a pass reads only the events since
  its last one and evaluates the tasks they name, their children through
  virtual tasks and a settled package's tasks; when the feed cannot be
  read every task is evaluated again.

  BenchmarkReadyPreparationPasses (testreport bench, linux/arm64, 10x,
  count 3; release-shaped graph, a pass after every event; before =
  integration with counters only):

    tasks  task-evaluations/event  writer-checks/event  prepared-ahead/build
    64     64.79 -> 3.812          6.87-7.20 -> 0.635   0.0625 -> 1.000
    512    512.8 -> 3.977          54.9-55.8 -> 0.663   0.0078 -> 1.000

    whole run: 64 tasks 125-135 us -> 139-152 us, 512 tasks 5.02-5.34 ms
    -> 1.20-1.39 ms.

  Release cell with one choreographer (interleaved, integration binary
  against this change with the selection order fix): wide (41 packages)
  40.13-40.64 s -> 37.15-37.36 s over 4 pairs, builds prepared ahead 13-14
  -> 41, claim refusals 27-28 -> 1; six packages 4.37-4.76 s -> 4.36-4.92 s
  (8 pairs, compilation) and 4.51-4.72 s -> 4.49-4.61 s (5 pairs, hybrid),
  ranges overlap, no change claimed there.

  TestExecutionPreparedAheadPreparesIndependentReleaseBuilds fails with the
  integration binary (1 of 3 builds prepared ahead). Mutations (writer
  folders ignored, descendants ignored, a writer's end not applied, events
  not applied, every task evaluated each pass) each fail the unit tests.

- read a publication's own folder writes as its output, not an input change ([7d182aa](https://github.com/yohimik/dispat/commit/7d182aab96a0cf5557bb4b79da16dfc750ea1abb)) (by yohimik, Claude Opus 5.5)
  A publication command may write its own package's folder. A build
  dispatched while it ran captured whatever the command's files looked like
  at that instant, so a file the command removed again (or left behind)
  showed up later as a changed relevant input and the dependent was
  withheld with E227, with execution.overlapPublications off as well as on.

  While a publication command runs, every capture of the checkout (a build's
  dispatch, a preparation, a check, a native frame's check) now reads that
  package's folder as the package's own accepted check captured it. When the
  command ends, under the exclusive snapshot guard, the folder's post-command
  state is captured once. A check ignores a changed path in that folder only
  when its baseline equals the checked state there and its current state
  equals the post-command state, which is exactly the command's own writes.
  A stray write into another package's input, or into the folder after the
  command ended, still differs from the post-command state and is reported
  (vector 19a holds). A consumer built during the command is built without
  the command's files and is not withheld for them.

  The executor tells a PublicationCommandObserverx when a command starts and
  ends; the relevant-input check passes it to the coordinator, which keeps
  the running and ended commands. Runs without a signed graph capture
  nothing. Cost: one capture of the checkout per publication command
  (BenchmarkPublicationCommandCaptures: 1.000 captures/publication,
  3.02 git processes, about 1.2 ms on a small repository).

- let a contribution pass a failed optional dependency ([1adf4c0](https://github.com/yohimik/dispat/commit/1adf4c01a7c0a56d5c9f939d8fbb9ec10009913b)) (by yohimik, Claude Opus 5.5)
  The owner ruled on SPEC 19.3 (ruling A): a contribution is no cause of the
  consumer's own when its source failed or was blocked, or when it reaches
  the consumer only through failed or blocked packages the consumer depends
  on over publish.blockingKinds. The engine cut every contribution that
  passed a dead package, so in vector 79's shape (docs -> ui optional,
  ui -> core, plan from feat(core)^^) it speculated docs on ui and skipped
  it when ui failed.

  The plan now records the edges propagation.kinds selects. When no direct
  provider a package picks up is live, the 19.3 kernel walks those edges back
  from the package to a live source it is owed, passing dead packages except
  those in its full blocking closure, the closure taken through every package
  over publish.blockingKinds. The speculation index asks the same question
  with only the provider failed, so docs's version frame waits for ui's
  outcome and docs publishes naming ui's baseline; over a dependencies edge
  docs is still blocked. The signed package policy carries each package's
  propagation providers, so a peer decides alike and one that predates the
  field refuses the graph by its digest.

  Tests: the kernel against the rule on every workspace of up to four
  packages, speculation soundness there, the closure, the plan index, the
  peer evaluator, and vector 79 with its blocking-edge counterpart end to
  end. Docs say which changes survive a failed provider.

- bar new spans, not commands, while an overlapped revalidation waits ([6adad87](https://github.com/yohimik/dispat/commit/6adad87279a33d70543a9f04c9c15efcf6c09f50)) (by yohimik, Claude Opus 5.5)
  Round 3 measured overlap from the revalidation before a command but
  said "No command of the owner starts while such a revalidation waits".
  A publication that has revalidated and waits to start then blocks the
  revalidation that waits for it: stuck at any budget below the number of
  publications (checker A: tok0 acqS+reval0 start0 tok1 acqS+reval1 end0;
  checker C: all three revalidated at 0 has no schedule). The engine never
  had it: its lane grants no new shared hold while a writer waits and lets
  a holder that has revalidated start (fix-d's lane tests under a budget
  below the count). 28.6 now bars new spans, defines where a span begins
  (at or before the revalidation, once no publication write will precede
  the command), says that touching spans do not overlap, and warns that
  barring commands deadlocks. It also defines a package's relevant inputs
  (the owner's folders of relevantPackages without their own record files,
  and the shared files its build captured), as the engine's pathspecs do.

  13.11's lane is now the engine's order, each clause read from
  ownerlane.go and publication_lane.go: shared at once or exclusive with
  downgrade, shared grants only while no writer holds or waits, a command
  starts once no holder revalidates, leaving the shared hold and queueing
  exclusively in one step, writers in the order revalidations, records,
  preparations, yield before the record. The liveness argument now covers
  two slot disciplines: slot last (lanes first, slot held only for the
  command) and slot first (the engine: slot and budget before any lane,
  held to the command or the record); taking lanes first and holding the
  slot through the record deadlocks and is not permitted.

  Explicit-state model (up to three publications, preparing writes or not,
  budgets 1..n, both slot orders and releases): the new rule has no stuck
  state and never lets a publication write or a non-overlapping command
  into a revalidation's window, except lanes-first with the slot held to
  the record (deadlock, forbidden); the old sentence deadlocks in every
  combination. Durations: 1, 2, 1 at budget 2 end at 6 slot-first either
  way, 5 slot-last; four equal commands still attain O; vector 19c 5 and
  7. 13.11 and vector 19e now say so, 19e adds that a version frame's
  write during a sibling's command fails closed, and DESIGN-HISTORY
  replaces the unverified benchmark attribution with fix-d's measurement
  at budgets 1, 2 and 3 (overlap occurs at 2; 1.0 to 1.7 units above the
  model at each budget). The overlap docs say the same.

- let a recovered node serve the next release beside a run it left ([cd0c281](https://github.com/yohimik/dispat/commit/cd0c28136af52f23a43465ce3f5f3b8005e5cc17)) (by yohimik, Claude Opus 5.5)
  After the guide's second recovery for a node that kept capacity from a
  killed run (stop it, remove its node-state folder, start it again), the
  node never served a new release started from the same checkout and
  coordination repository. The interrupted release that had waited for
  the held slot left its notice there, and its roster admitted the node
  under the capacity authority of the removed folder. Opening that notice
  failed with "compiled participation notice differs from this node's
  pinned run", and the first failing notice ended the whole mailbox pass,
  so the new run's notice was never reached: every poll logged "the
  mailbox could not be served" and the release waited with no end.

  A run whose roster admitted this node's name with another capacity
  authority, capacity or platform can never take a task from this process.
  The node now warns once that the run admitted it as another member,
  names the run, and sets its notice aside as it does for a run whose plan
  it cannot reproduce. A notice that cannot be served also no longer stops
  the pass: the notices after it are served and the errors are reported
  together.

  The new integration test reproduces the case; before the change the
  release was killed after 60 s, after it the release is recorded (4 of 4
  runs). With the run refused on every poll again, the test fails; with
  the pass ending at the first failing notice, a unit test fails. The
  guide now says what the recovered node does with a run that admitted it
  before, and that such a release must be interrupted.

- describe the held-capacity warning, held request caps and mode figures ([4e0cf27](https://github.com/yohimik/dispat/commit/4e0cf27fbbbcb90862d974d8b30c5a13abe6352d)) (by yohimik, Claude Opus 5.5)
  The distributed execution page said that every pass that finds ready
  work a recovered node cannot take warns again. The warning is now rate
  limited: the first pass warns, the same cause is repeated at most once
  a minute with suppressedRepeats counting the passes left out, and a
  different cause is logged at once.

  The held event request had no word on its limits: the orchestrator
  holds at most two per worker and 64 in all for a run, answers a request
  beyond that at once like an ordinary read (with a debug line), and a
  worker whose request comes back empty in less than half the wait polls
  every 250 milliseconds.

  The page also put the cost of coordination at "about 3 seconds" from a
  campaign recorded before the hand-off and preparation changes, which
  shortened dispat's side; the fixed split was not measured again on the
  same machine since, so the page now says the gap is seconds and points
  to the figures the cells record for the revision run, and the
  experiments page says its 3 seconds belong to that earlier campaign.

- count the claim proposals the first node decided in the mode experiments ([d4ed7bb](https://github.com/yohimik/dispat/commit/d4ed7bb22fc8f8f85918da1e9a7818a583579c00)) (by yohimik, Claude Opus 5.5)
  Proposals per accepted claim was (accepted + recorded refusals +
  preparation events) / accepted, on the premise that every preparation
  event stands for a first proposal refused as not ready. Since the first
  node prepares ready tasks before any node proposes them, most
  preparation events answer no proposal at all, and a run that claimed
  every task at its first proposal (six accepted, six frame-ready, no
  refusal) reported 2.0 instead of 1.0.

  The ledger cannot give the exact count either: a refusal as not ready
  is never recorded. Every proposal of every mode reaches the first node,
  from a peer, a pickup or the first node's own local claim, and its
  broker logs each decision once at debug as claim accepted or claim
  refused. Those lines now name the proposal, so a proposal sent again
  after a lost reply counts once, and the harness runs the orchestrator
  at --log-level debug and counts distinct decided proposals over the
  ledger's accepted claims. The node's own claim proposed lines are not
  exact: parked retries and local claims do not log them. Preparation
  events stay a figure of their own, and evidence recorded without the
  decision lines now shows no figure instead of a wrong one. The count is
  of what happened, so it holds whatever rule decides refusals.

  The figure keeps its field name, so the site's table is unchanged. With
  a resent proposal counted twice, or a count shaped like the old one,
  the new unit test fails.

- explain when a claim is refused and what protocol 5 means for upgrades ([76ffecd](https://github.com/yohimik/dispat/commit/76ffecd44bc2c25b49caf183a15dbca68c090894)) (by yohimik, Claude Opus 5.5)
  The distributed execution guide gains "When a claim is refused": a
  proposal is refused with stale-epoch only when an event for its task, a
  membership change of its node or a run-level event followed the position
  the node read, capacity and budgets are still charged one claim at a time,
  and the first node's debug log names the position or the dependency that
  decided. The protocol paragraph, E225 and the execution reference now say
  that every run signs coordination protocol 5, which an earlier release
  refuses before any task runs, and "One release per run" says what an
  earlier release does with a sealed run of this one and how to retire it.

- state how a distributed run's cost grows with its task count ([2fb4656](https://github.com/yohimik/dispat/commit/2fb4656b986bcf113c79dcf41353c1bdefef5ba3)) (by yohimik, Claude Opus 5.5)
  Measured with zero-length tasks on two one-slot workers, a root budget
  of 3 and a file:// mailbox, at 3dd60cb8. Rate after the first 16 tasks:
  4.8 tasks/s at 64, 3.0 at 256, 2.3 at 512 and 2.2 at 1,024. The first
  node started 143-180 Git processes per task. Push and ls-remote slow as
  the mailbox gains branches. Peak RSS was 31, 152 and 403 MB at 64, 512
  and 1,024 packages, because each task's environment names every
  workspace package. Stopping took more than 35 s with about 250 of 512
  tasks left, because each task that never started gets a signed outcome.

- say when overlapping publications gain nothing and what E234 finds ([6fd8382](https://github.com/yohimik/dispat/commit/6fd8382c4e597d4d242086936c9153c2bce859bb)) (by yohimik, Claude Opus 5.5)
  The execution page said that packages with build outputs or a
  beforePublish hook "gain the most" when they have neither, which reads as
  a smaller gain for the others. Under the lane such a package starts only
  while no publish command runs, so two of them never publish at once and a
  repository where every package has outputs or a hook gains nothing.
  Measured in the distributed six fixture (consumer publication span,
  setting off and on): 0.757 and 0.563 s without buildOutputs, 0.805 and
  0.707 s with them, and with them no two commands overlapped in any run.

  The pages now also say that the check after an overlapped command runs
  once every overlapping command has ended, so a change made after the
  package's own command ended is found, and that a later publication built
  from the changed file is withheld while the reported package does not
  block its consumers. The planned-version section says that a consumer
  picking up a second provider's version waits, as 19.2a now states.

- document what a lost lock does to a publish command still running ([4a5aff9](https://github.com/yohimik/dispat/commit/4a5aff9945d37f6f9315e890601c89c529a7904d)) (by yohimik, Claude Opus 5.5)
  When a distributed run finds its release lock gone, it stops, and the
  stop also ends an orchestrator publish command that is still running,
  with or without overlapPublications. That command is reported with
  E228 and never recorded, but the lock that E228 normally keeps held is
  already gone, so nothing holds another run back from that version. The
  pages said only that completed publications are still recorded, and the
  E228 entry said the lock always stays held.

  The overlapPublications section and the lock checks of the distributed
  execution page now say what happens to a command that ended and to one
  still running, the E228 entry names the exception, and the recovery
  page gains the steps for this case: find who holds the lock, check the
  destination for every E228 version, then release again.

- free a busy node's slot when its task's terminal is signed ([c2cfb02](https://github.com/yohimik/dispat/commit/c2cfb0201c04f1c45cb6aae8b3c37595b44b735d)) (by yohimik, Claude Opus 5.5)
  A node whose only slot waits for its own task's signed terminal read the
  feed and then slept 250 ms, because a node without a free slot holds no
  event request; it noticed its terminal 140 to 180 ms after the first node
  signed it. The wait now holds the existing event request (at most 900 ms,
  below every contact-loss, cancel-reply, admission and task deadline) from
  the receipt cursor and reads the next page as soon as it is signed. It is
  the same signed page, checked by the same code, and the slot is still
  released only by the exact terminal, retry or settled event whose receipt
  matches. The request runs in the waiting goroutine under its context, so
  nothing outlives the wait. A first node that answers 404 is polled as
  before, for the rest of the run; a probe after a stop always polls; empty
  answers are paced at the old 250 ms interval, so a first node that answers
  at once is asked no more often than it was polled.

  With busy nodes freed in step, the first node's ahead preparation limit
  counted free slots, so it signed a preparation event exactly when a slot
  freed, the moment that slot's node proposed, refusing the proposal as
  stale. The limit now counts the admitted nodes' slots (still bounded by
  the run budget, plus one), so freeing a slot triggers no preparation. The
  two-node check of the prepared-ahead test now asserts that every task is
  prepared before its first proposal; proposals per claim with two nodes are
  dominated by stale-epoch refusals (see below).

  BenchmarkNodeSlotFinality (testreport bench, 10x, count 3; same file on
  integration@9f70ada0, where "held" polls): notice after the signed
  terminal 216-217 -> 12-15 ms, feed reads per task 2 -> 1.
  TestExecutionHandoffBusyNodeLearnsItsTerminalWithoutPolling: median gap
  197 ms on the integration binary (fails), 6-8 ms with this change.

  Two one-slot nodes, wide 16 x 250 ms, compilation, 5 interleaved traced
  runs, previous commit -> this one: release lag 140 (139..175) -> 11
  (9..13) ms, hop 355 (345..390) -> 321 (281..350) ms, wall 5.71 (5.51..5.79)
  -> 5.54 (5.01..5.87) s (overlap), proposals per claim 1.06 -> 2.38: the
  nodes now finish in step and every claim, result or preparation event
  between a node's feed read and its proposal fences it as stale; refusing
  only when something the claim depends on changed needs SPEC 28.3 text.

- prepare a ready task's inputs before a node first proposes it ([36fe195](https://github.com/yohimik/dispat/commit/36fe195fd128698534e4f71c4eea55fce717574b)) (by yohimik, Claude Opus 5.5)
  In compilation and hybrid the first node captured a task's inputs and
  signed its preparation event only when a node first proposed the task, and
  refused that proposal as not ready, so every task cost two proposals, one
  capture on the claim path and one more ledger write between them.

  The first node now prepares ready tasks while its picker runs
  (RunReadyPreparation, started and joined with the picker): after each
  durable event it takes the first ready, unclaimed, unprepared task, captures
  its inputs under the native input lane and outside the broker mutex as a
  claim does, then signs the same preparation event through the same
  PersistFrameReady, which re-verifies the first node's lock. It prepares at
  most as many tasks as the admitted nodes' free slots and the run budget let
  be claimed now, plus one. It prepares nothing before execution starts, while
  stopping, for a claimed, blocked, skipped or first-only task, for a task
  with an open predecessor, or while a first-node-only native writer that the
  task does not precede can still change the checkout. The input digest check
  against the resolved inputs is the one AcceptClaim uses, moved into a shared
  helper. A failed ahead preparation leaves the task to its first proposal,
  exactly as before. A node now proposes a prepared task first, at its share
  among the prepared ones.

  SPEC 28.3 fills a template's prepared-input holes "from signed terminal and
  first-node preparation events when ready", and "a peer reads an immutable
  prepared snapshot identified by the signed preparation event". Neither ties
  the event to a proposal: the event, its carrier and the claim checks are
  unchanged, only earlier, so no specification change is needed.
  Interpretation's pinned-input tasks need no prepared input and are never
  prepared.

  BenchmarkPreparedClaimProposals (testreport bench, 10x, count 3):
  proposals per accepted claim 2.000 -> 1.000.
  Two one-slot nodes, compilation, 5 interleaved traced runs, median (range),
  previous commit -> this one:
    wide 16 x 250 ms: proposals per claim 2.5 (2.12..2.62) -> 1.31 (1..2),
    proposal segment 87 (69..118) -> 35 (29..87) ms, hop 416 (400..491) ->
    360 (352..479) ms, first start 0.81 (0.78..0.88) -> 0.74 (0.72..0.78) s.
    chain 12 x 100 ms: 3.67 (3.42..3.92) -> 3.33 (3..3.67): a chain's
    successor becomes ready with its predecessor's terminal, and the nodes
    propose it before its preparation event lands.

- serve from a state folder whose filesystem has no flock ([a8f80b0](https://github.com/yohimik/dispat/commit/a8f80b08fdb0bfe973e8364ec7e3258bb80d18d3)) (by yohimik, Claude Opus 5.5)
  Since the node state lock was added, any flock failure other than "held"
  refused the node at start. NFS without a lock daemon answers ENOLCK, and
  some FUSE and overlay mounts answer EOPNOTSUPP, ENOTSUP or EINVAL; on main
  the pid file alone owned such folders and the node served.

  Treat those four answers as "no operating-system lock here": no lock file
  is held, the pid-file claim settles for one second as on a takeover, and
  the worker logs one warning naming the folder and the reason. Any other
  flock failure still refuses the node.

  The claim's lock and settle wait are now fields of a small claimer type
  instead of the package variable nodeStateSettle that tests swapped without
  synchronisation; tests build their own claimer. The new unit test injects
  each unsupported errno and an EIO and fails when the four are not
  recognised.

- say how to choose a distribution mode from what was measured ([62c190c](https://github.com/yohimik/dispat/commit/62c190c64eb0ad858e8de4667b57c854296d3835)) (by yohimik, Claude Opus 5.5)
  distributed-execution.md said there was no published performance
  comparison; the mode cells and the interpretation measurements are that
  comparison now. A short "Choosing a mode" section gives the measured facts
  only: compilation is the default and does the least work on each node;
  hybrid runs as compilation and kept the 306 bytes of first-only, publish
  and record command text away from peers in the release cell; interpretation
  makes every node derive and check the plan and every frame, with a later
  first task and 1.4 to 1.7 times the node Git processes, and at a16684af
  measured 0.96 against 1.03 s at 2 tasks and within noise at 16 and 64.

  The page and the experiments page now also state plainly that dispat lost
  the short-task cells to the harness's fixed split by about 3 seconds in
  the owner's Docker run (wide 6.35 against 3.35 s), and give that run's
  mode figures. Figures are linked to the experiments page, not copied.

- measure receipt cleanup pushes and state the timeout bound's refusal ([b229af1](https://github.com/yohimik/dispat/commit/b229af1ae7f12bcd416e591bc717309cf0aa4f28)) (by yohimik, Claude Opus 5.5)
  The receipt cleanup change claimed fewer pushes with an integration count
  only. BenchmarkReceiptCleanupPushes now reports pushes/op as the remote
  sees them (a post-receive hook in a local bare remote counts each push)
  for one release of 40 receipts, through `testreport bench`, linux/arm64,
  4 CPUs, -benchtime 10x -count 3, both rows at 358203b3:

    path                                    pushes/op   ns/op
    RemoveReceipts (one listing, one push)      1.000   7.5-7.8 ms
    DeleteReceipt per receipt (before)         40.00    79-92 ms

  The per-receipt row is the loop main@5cd90742 ran and the fallback now.

  The configuration page now gives the refusal text of a timeout above one
  year and says that earlier releases accepted such values, so a
  configuration that set one stops loading until it is lowered.

  A committed mode-cell verdict carried this machine's scratch path in a
  failure reason; it now names a neutral /tmp path.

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

- keep a consumer in a shared folder waiting for its provider's record ([7cc9289](https://github.com/yohimik/dispat/commit/7cc9289c945181945cf0911dc7e9d0f791f04d1c)) (by yohimik, Claude Opus 5.5)
  A consumer whose version frame read a provider's planned version is
  restored, when the provider fails, only where the run owns its folder. The
  repository root and a folder holding another package's folder are never
  restored, and a published package's release commit stages its whole folder.
  So in release-commit mode a blocked consumer nested in a published package
  had its manifest edit, naming a provider version that never shipped,
  committed and pushed; at the repository root the edit stayed in the working
  tree and the retry refused it. Before speculative frames this consumer's
  version frame waited for the record and wrote nothing.

  The frame now speculates only when the consumer's folder is not its
  repository's root and neither holds nor lies in another package's folder.
  The rule reads package folders alone, so every node derives the same graph.
  Restoring exactly the files a frame wrote was not taken: version, syncLock
  and build stages of other packages write the same shared folders at the
  same time, so no record of one frame's writes is exact there.

  An interrupted run cancels a speculative consumer without restoring it, as
  it does every cancelled package. After this change such a consumer's folder
  is one no release commit stages, which the new interruption test shows; the
  retry's refusal of the folder stays documented in recovery.md.

  SPEC 19.2a gains the bound that a speculative stage's writes never reach
  another package's record. The new integration test fails on the previous
  binary (pushed manifest carried "^0.1.0"; the root retry was refused).

- describe pinned input identity and protocol 4 in interpretation ([711cab0](https://github.com/yohimik/dispat/commit/711cab08b6b46ef1b716875478622e4da86a6b71)) (by yohimik, Claude Opus 5.5)
  The distributed execution guide gains "Input identity in interpretation":
  when a graph has no first-node-only task (every sweep), nodes take each
  task's source state from the snapshots pinned before planning, no
  preparation event is signed, each task is proposed once, and a claim whose
  derived inputs differ is refused (E227) before it is recorded; a release
  with a version, sign, lock-file or publish step keeps the preparation
  event; an edit made during an interpretation sweep does not reach its
  tasks; a node whose plan differs from the signed graph is quarantined for
  that run once; interpretation signs bootstrap protocol 4, an earlier
  choreographer is refused with E225, and resumption follows the retained
  bootstrap's protocol. The diagnostics table, configuration/execution.md,
  cli/choreographer.md, cli/run.md and reference/plan-errors.md say the same
  where they describe interpretation. Mode-choice guidance is left for the
  docs pass; versioned_docs is untouched. The agent guide states nothing
  this change makes untrue.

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

- say when a consumer's version stage reads a planned provider version ([d16846a](https://github.com/yohimik/dispat/commit/d16846aded2baf12e1f3abe522930066301c167c)) (by yohimik, Claude Opus 5.5)
  The provider relation page said that `build` decides what a consumer's
  version and build stages wait for, and described a version stage that
  writes a provider's planned version and is reconciled again if the
  provider dies. The engine now versions a consumer over the planned version
  only where the provider's failure skips it anyway, and makes every other
  consumer's version stage wait for the provider's record. The page states
  that condition, what a provider's failure then does (W194 with a reason
  naming the speculative work, nothing published, the folder restored where
  skipped folders are), how to see the decision in the debug log, and that a
  registry-resolving step under `build` needs `{build: publish}`. Concepts,
  the provider-failure recovery section and the architecture notes say the
  same; the recovery page adds that an interrupted run leaves a speculative
  consumer's edits in its folder like any cancelled package's, which a
  retry from the same checkout in release-commit mode refuses until they
  are restored. The 1.10 snapshot is unchanged: released 1.10 already
  started a consumer's version stage after the provider's build.

- trace every return-channel exchange and keep sub-second log times ([1a28974](https://github.com/yohimik/dispat/commit/1a28974585bad7eeef592b24b4a14b031fca7075)) (by yohimik, Claude Opus 5.5)
  The investigation of the coordination overhead could not count the HTTPS
  exchanges of a distributed run, because neither side logged them, and could
  not order its steps, because JSON log timestamps had whole seconds while
  the steps are milliseconds apart. A frame waiting for a predecessor or a
  claim said nothing about it.

  JSON log lines now carry RFC 3339 timestamps with the fraction of a second
  (RFC3339Nano). Nothing in the repository parses the field: the integration
  harness reads events as maps, and the experiments harness keeps its own
  clock. The return client writes one trace line per exchange (path, message
  kind, status, bytes each way, duration) and the first node's handler one
  per exchange it serves; neither logs a body, a header or a signature. A
  delegated task's frame writes a debug line each time what it waits for
  changes (a predecessor's finality, a claim, the signed result), and a node
  holding an event request says once which run and cursor it waits on.

- let a waiting node's event request be held until the next event ([fa8cb84](https://github.com/yohimik/dispat/commit/fa8cb8404294da75940f2be508c2767037485063)) (by yohimik, Claude Opus 5.5)
  A choreographer learned that a predecessor had settled only from its next
  poll of the signed feed. With the shortest interval that is up to 250 ms per
  hand-off plus three mailbox listings per poll; with the idle back-off of
  main it was seconds. The feed answered at once and never waited.

  The first node now also serves /dispat/choreography/v1/events/wait. A node
  that holds a run which can still offer it a task, and has a free slot, asks
  the first node to hold its event request until the feed head passes its
  cursor, for at most 900 ms. That is below one second, the shortest
  contact-loss, cancel-reply, admission or task deadline a configuration can
  state, so a held request never decides when such a deadline fires. The
  request is signed with its own message kind, the answer is the ordinary
  signed page and is verified exactly like a polled one, so the feed stays
  read-only and cursor-contiguous. The first node waits on the persistence's
  event wake without a lock, and answers at once when its listener begins to
  close, so a held request never holds the shutdown.

  On the node a goroutine per run holds the request and only wakes the poll
  goroutine, which reads and applies the feed as before; it holds no slot,
  lease or frontier state, and ends with the poll loop. While the first node
  answers, the poll rhythm backs off as an idle node's does. A first node
  from an earlier dispat answers 404: the node records that for the run and
  polls at the shortest interval instead. Both return transports carry the
  request; the TinyGo transport's tests pass with the tinygo build tag under
  the gc toolchain.

  TestExecutionHandoffClaimsAReadyTaskWithoutPollBackoff, worker to first
  node to worker, linux/arm64: main@5cd90742 hand-offs 0.32-0.35 s and
  2.02-2.10 s (3 runs, fails); this revision 0.17-0.21 s and 0.21-0.22 s.

- claim a node state folder without the one-second settle ([4e675e7](https://github.com/yohimik/dispat/commit/4e675e78334ccf0d55896127f611b997c9d69234)) (by yohimik, Claude Opus 5.5)
  A choreographer slept a full second on every start before it trusted its
  pid-file claim on the state folder. The harness starts nodes inside the
  measured window, so the wait sat on the critical path of every distributed
  run: node "worker started" at 1.004 s after the clock started.

  The node now holds an advisory operating-system lock on worker.lock.os for
  the life of the process on Unix, so processes of this version are ordered
  by the kernel and a fresh claim is trusted at once. The pid file stays,
  because it names the owner in the E225 refusal and because an older dispat
  reads only it. The settle remains where no operating-system lock exists
  (the Windows stub, where distributed execution is refused anyway) and on a
  takeover of a stale pid file, which an older dispat that takes no
  operating-system lock may be taking over at the same moment.

  BenchmarkOpenNodeState, 5x, linux/arm64: main@5cd90742 1.0015 s/op and
  1 settle per open (derived from elapsed time); this revision 22-25 us/op
  and 0 settle-sleeps/op.

- describe the mode cells and the honesty of the build figures ([6bb33ae](https://github.com/yohimik/dispat/commit/6bb33ae7ddd9d715fa8d54d500256b0a89e85002)) (by yohimik, Claude Opus 5.5)
  The experiments page and the harness README now describe the mode cells
  outcome first: what each mode does in this release, that no cell shows
  interpretation or hybrid faster than compilation, every recorded figure
  with its boundary and source record, and what gates a dispat cell. The
  first build start's two values are explained as a queueing defect in the
  engine, not a property of any mode. The narrow cell is one commented line
  until the stall in that shape is fixed.

  The build sections now state the repetition count the release runs, the
  startup split and its fields, and that manual-split is the harness's
  fixed assignment and a lower bound for the graph. The timing section
  explains why dispat's records show `publish` under a declared `build` and
  where Lk as the records ran sits.

- show the mode cells and the build cells' repetitions on the site ([cabb1d6](https://github.com/yohimik/dispat/commit/cabb1d6b5e03a0e227426036fa621b383c35e1ba)) (by yohimik, Claude Opus 5.5)
  The experiments page could not show the mode cells, the build cells'
  repetitions and startup split, or the chain the timing records ran, so the
  report tool and the page would disagree about one set of records.

  The site's report plugin now validates the mode cells as the report tool
  does: a failed or timed-out repetition carries a reason and no duration, a
  summary must be its repetitions', an unsupported cell runs no mode, and the
  count columns are non-negative with at least one proposal per accepted
  claim. It writes the same strings for spreads, each repetition's first
  build start and the manual-split label. ModesTable renders a row per cell,
  tool and mode, and ExperimentsModesTable reads the cells from the page's
  report. The build records' repetition and startup are validated inside
  their window, and BuildSummaryTable sets each tool and mode's completed
  trials and median, range and count above the LLVM and kernel tables, whose
  rows gain the repetition, executor readiness and first task start. The
  timing table puts Lk and Lk as the records ran right after the release
  span.

  Every archived report under static/test-reports still validates: the new
  fields are optional, and a record without them renders as not recorded.
  Type-checked with tsc after `pnpm install --frozen-lockfile
  --ignore-scripts`; the docs package's node tests pass, 128 of 128.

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

- warn while recovered node capacity keeps a claim from being proposed ([115bd5f](https://github.com/yohimik/dispat/commit/115bd5fd82f7085e1c1ae3f560c130257085a617)) (by yohimik, Claude Opus 5.5)
  A choreographer stopped while it held a task keeps that node slot charged
  after a restart, by design: SPEC 28.2 keeps a possibly active attempt
  charged until its terminal or acknowledged stop, and a missing process or
  an unreadable ledger is not that proof. The node said so once at start and
  then sat idle beside ready work with nothing in its log, which on a shared
  host looks like a dead fleet (reproduced: a node name whose lease pointed
  at a deleted mailbox ran zero tasks until killed).

  The charge stays. A selection pass that cannot reserve a slot because a
  lease of a run this process does not serve holds it now warns once per
  pass, naming the held run, task and mailbox and what the operator can
  verify. The distributed execution guide describes the two recoveries:
  rerun from the checkout that started the held run, which reconciles it
  and frees the slot (verified: the stale leases of a killed 64-task run
  were released and the rerun finished), or, when that mailbox is gone,
  remove the node's slot folder after confirming no task process is alive.

- correct what the docs say about the three distribution modes ([e4e9033](https://github.com/yohimik/dispat/commit/e4e90332fd7dc5b2a5b6fc8b1ecec7e4f9b1740e)) (by yohimik, Claude Opus 5.5)
  Several current documents still described an earlier build. The E225 row
  and the example orchestrator configuration said that only compilation
  exists, although interpretation and hybrid have been implemented since the
  mode work landed; the E225 row now also gives the wording a node uses when
  it does not implement a run's mode. The test-plan requirement EXE-79 still
  said hybrid was unavailable. The guide headed its total-attempt limit as an
  interpretation rule, while `execution.maxAttempts` applies in every mode.
  The choreographer page described two modes, named the output branch as a
  compilation-only ref although hybrid writes it too, and said only
  compilation binds command templates, although every mode's graph binds
  their digests. The run page said a hybrid sweep has a first-node effect
  policy; a sweep has no first-only segment, so it runs as in compilation.

  Each statement was checked against the code before it was changed. The
  1.10 documentation has no distributed-execution content and is unchanged.

- bound execution timeouts so their durations cannot overflow ([ca665d4](https://github.com/yohimik/dispat/commit/ca665d462cff484b2f36731052138c09f695d91a)) (by yohimik, Claude Opus 5.5)
  Only execution.timeouts.admission had a maximum. Every other timeout was
  checked for a negative value and then multiplied into a time.Duration at a
  dozen call sites. A task timeout of 10000000000 seconds overflowed to about
  minus 267 years: every task timed out at once and a negative deadline was
  signed into the templates.

  Preflight, task and cancel timeouts and execution.transfer.timeout are now
  refused at load above MaximumExecutionTimeoutSeconds, one year, with the
  same message shape the admission limit already used and the configuration
  refusal's E225. Zero and an omitted key still select the default. The
  conversion from seconds to a duration now lives in one function,
  config.ResolveExecutionDurations, used by every call site that converted on
  its own.

- remove interpretation checkouts a stopped node left behind ([4783c33](https://github.com/yohimik/dispat/commit/4783c333706aae77a7a8059a483dcedaf7d3f635)) (by yohimik, Claude Opus 5.5)
  An interpretation node plans each run again from a private checkout of the
  pinned inputs, which can be a full copy of every participating repository.
  The checkout lived in the system temporary folder and was removed only when
  the run retired, or when the node stopped with no lease of that run still
  held. A choreographer that stopped with held leases, or a first-node picker
  that hit its settlement bound, left the checkout behind for good, one per
  run and restart.

  A choreographer now keeps the checkout under its own state folder, named
  after a digest of the run. At start, once its held node slots were
  recovered and read, it removes every checkout whose run holds no slot; a
  failed recovery removes nothing. Retiring a run also removes what earlier
  processes left for it. The first node keeps no folder a later start would
  sweep, and only its stopped picker reads the checkout, so the picker now
  removes it on every exit path, including the settlement timeout and held
  leases.

- clarify miner isolation, output verification and placement limits ([5375e56](https://github.com/yohimik/dispat/commit/5375e56a947c23650241bc112dc2065fe16ecbed)) (by yohimik, OpenAI GPT-6)

- keep runtime and unit warnings out of captured exec output ([4b120b5](https://github.com/yohimik/dispat/commit/4b120b5e4de4dadf2aabe30f50e897261f3e0c15)) (by yohimik, OpenAI GPT-6)

- document runtime migration, miner setup and Sonic settlement ([5b95a30](https://github.com/yohimik/dispat/commit/5b95a30eadd3f612cc5aaee93d0537b2c9512a44)) (by yohimik, OpenAI GPT-6)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.15): 1.11.0-rc.14 -> 1.11.0-rc.15
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.15): 1.11.0-rc.14 -> 1.11.0-rc.15
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.15): 1.11.0-rc.14 -> 1.11.0-rc.15

### Authors

- yohimik
- Claude Opus 5.6
- OpenAI GPT-6


## packages/docs/v1.11.0-rc.10 (2026-12-16)

### Features

- import pinned distributed build campaigns ([c9fe4b5](https://github.com/yohimik/dispat/commit/c9fe4b565fe37befa4216fcab9b2e274da5a70ea)) (by yohimik)

- display pinned Linux kernel build experiments separately ([bd4c551](https://github.com/yohimik/dispat/commit/bd4c551ce356028efd903ff6e70b7e6c03238471)) (by yohimik)

- separate experiment inputs observations and formula results ([eacbcfe](https://github.com/yohimik/dispat/commit/eacbcfe1bb66cc11ecef1b7647b4b07c0436fd15)) (by yohimik)

- validate execution measurement formulas and evidence ([128f262](https://github.com/yohimik/dispat/commit/128f262384b736bed480173e55b6b1c0a7229fc4)) (by yohimik)

### Fixes

- describe the build experiments the release measures ([9ef1a86](https://github.com/yohimik/dispat/commit/9ef1a862f71a6446b01e654ab78185c7a671cadc)) (by yohimik, Claude Opus 5.5)
  The experiments page, the harness README and the docs package README still
  described two-machine cloud campaigns that a release selected from other
  workflow runs. They now say what the release does: it measures the LLVM
  smoke campaign itself, on its own GitHub-hosted runner, one cell at a time
  after the release experiments, and publishes those figures as one runner's
  measurement of a subset of LLVM core rather than a dedicated cluster's. The
  pages name the profile, the per-cell limit and why the full LLVM and kernel
  profiles stay by-hand campaigns, and the harness README documents the
  workload-neutral scripts, the manual split and their settings.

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

- run the release test lanes on GitHub-hosted runners ([414001b](https://github.com/yohimik/dispat/commit/414001bba5fd965321f46faa14a72539b2ec6f99)) (by yohimik, Claude Opus 5.5)
  The unit lane added a Compute Engine worker to itself whenever the worker
  App was configured: it authenticated to Google Cloud, created a machine,
  opened an ssh return tunnel and handed part of the sweep to it. Every test
  now runs on the runner that started it, so the lane needs no cloud
  identity, no write access to the repository and no machine to clean up.

  The worker script and its variables go with it. The CI reference keeps the
  pattern of a machine a job creates for itself as advice, without claiming
  that dispat's own release uses it. A workflow test holds the release to
  GitHub-hosted test lanes: no worker script, delegated sweep or compute API
  in any step, and Google Cloud authentication only in the release job, for
  the docs deploy and the infra package.

- announce a release only when the repository enables it ([80cd80d](https://github.com/yohimik/dispat/commit/80cd80d977dc33a63a0e3859f827d7213d6f90ac)) (by yohimik, Claude Fable 5.2)
  ANNOUNCE now also requires the repository variable ANNOUNCE_ENABLED to be
  true, so announcements and the crier credential ping can be switched off
  without removing the platform secrets. The variable is unset, which keeps
  both off for now. The encoder and tunnel installs follow the same switch.

- explain which build campaigns a documentation release may reuse ([a5be51c](https://github.com/yohimik/dispat/commit/a5be51c7f8fac296e902e0d38e9501ed1db82d32)) (by yohimik, Claude Opus 5.5)
  The experiments page said the release reads campaigns only at the original
  checkout revision. It now says that a campaign at an earlier commit with
  identical measured inputs counts and that a change to a measured input
  needs new campaigns.

- consolidate recovery and diagnostic guidance ([7bee840](https://github.com/yohimik/dispat/commit/7bee84063815ad0e0018cfb9fccb5214ab3b1612)) (by yohimik)
  Preserve receipt adoption instructions and refine the release announcement.

- keep release planning minimal and parallelize checks ([d5c5094](https://github.com/yohimik/dispat/commit/d5c509424907683243c516b4b19436b10d82b72f)) (by yohimik)
  Limit the first job to the release-existence check. Run unit, integration, race, checks and candidate experiments in one parallel matrix beside the announcement credential check. Classify coverage and validate selected build evidence in Run dispat before publication.

- remove manual release parameters ([059fe41](https://github.com/yohimik/dispat/commit/059fe41111a3c0923691613413ffc372d80b7ef8)) (by yohimik)
  Select complete build campaign evidence automatically for the release checkout, pin exact run and artifact identities, and verify the shared binary digest before publication. Preserve the four-stage release graph and required evidence gates.

- keep release jobs in four ordered stages ([ece57b9](https://github.com/yohimik/dispat/commit/ece57b9d56521ec3f7f0274b5011e4a7131844b8)) (by yohimik)
  Run the release plan before parallel test lanes, require their complete evidence before dispat, then verify installed releases. Move standalone build campaigns to their own manual workflow while retaining exact source and workflow checks.

- distinguish missing schedule evidence from failure ([d283903](https://github.com/yohimik/dispat/commit/d28390333eeaae75126bd94fa5dcd1cb044b1983)) (by yohimik)

- make formula input references expandable ([116404c](https://github.com/yohimik/dispat/commit/116404caea57fd6b3d15682374d6ea7393c33cce)) (by yohimik)

- show the measured build campaign binary identity ([8df401a](https://github.com/yohimik/dispat/commit/8df401af0c495ab9bd765805bf3a09a3508a9bb8)) (by yohimik)

- reject fractional artifact sizes and duplicate identities ([c4dfd73](https://github.com/yohimik/dispat/commit/c4dfd73151daf5b3cb5510229c202fbc7df9fa59)) (by yohimik)

- document hybrid execution and publish LLVM experiment results ([8121fe4](https://github.com/yohimik/dispat/commit/8121fe4e3d602ed297237c67cc8acd65bf1bd9f6)) (by yohimik)
  Explain choreographer migration, signed retry limits and captured native policy. Include LLVM in release measurements and distinguish elapsed speed from each tool own normalized scheduling ratio, following the math review.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.13): 1.11.0-rc.12 -> 1.11.0-rc.13
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.12): 1.11.0-rc.11 -> 1.11.0-rc.12
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.12): 1.11.0-rc.11 -> 1.11.0-rc.12

### Authors

- yohimik
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.9 (2026-10-28)

### Fixes

- state overlap assumptions in the landing formula ([8d252da](https://github.com/yohimik/dispat/commit/8d252da4f9882f8399a9b45a6455322944c673bf)) (by yohimik, Codex)
  Explain that each step represents sequential work and overlapping activities
  use separate steps with their actual dependencies, matching the proof in
  CCME section 13.11.

- show discovery and execution time in the landing formula ([9989f95](https://github.com/yohimik/dispat/commit/9989f955233efb96caf4e848ee65dd16cb0f52d5)) (by yohimik)
  Render t = max(D + E) in MathML with matching TeX and accessible text.
  Define D and E on each complete dependency path and retain the conditions
  under which the ideal finish-time identity holds.

- bound concurrent docs report measurements ([0ed37f0](https://github.com/yohimik/dispat/commit/0ed37f02a570954b353a32a2916cfd7e146bd7ca)) (by yohimik)

- require chains for minimal topology ([9863f25](https://github.com/yohimik/dispat/commit/9863f25bc9357f90f224611248f5962072a43c6d)) (by yohimik, Codex)
  Join existing path components at free endpoints and reject branches while preserving links. Recompose between joins, require owner roster declarations before creating links, and report incomplete repairs. Keep star as the explicit entry-hub shape and require selection for newly discovered interactive suggestions.

  Update the specification, CLI help, topology documentation and regression coverage.

- present the dispat theorem and keep navigation readable ([5552fc8](https://github.com/yohimik/dispat/commit/5552fc8bdd38265f74e797605976809bcb9cc41b)) (by yohimik)
  Show the ideal critical-path formula with its assumptions and one getting-started
  path. Keep sidebar arrows beside labels, remove formula scrolling, and link the
  footer licences directly to the repository license.

### Authors

- yohimik
- Codex


## packages/docs/v1.11.0-rc.8 (2026-10-27)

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

- parse and build semantic versions from the CLI ([b6facab](https://github.com/yohimik/dispat/commit/b6facab8c1a14b180ab6255353fb5e448369a87a)) (by yohimik, Codex)
  Add configuration-free semver parse and build commands with strict SemVer
  validation, full metadata round trips and decimal string core components.
  Expose lexical version parts without imposing the release engine integer
  bound or changing the existing bounded parser.

  Cover large components, invalid identifiers, JSON output and CLI errors,
  and compare the scanner with the specification regex on scoped fixtures.

- execute configured stages with explicit dependency ordering ([1bf38e3](https://github.com/yohimik/dispat/commit/1bf38e3ab10c7f3f8ba6204033fbde8f4749066b)) (by yohimik, Codex)
  Compile configured stage placement and selected provider outcomes before
  dispatch, rejecting task cycles before effects. Carry verified predecessor
  outputs between local and worker stages from pinned source inputs, including
  idempotent preparation and providers that do not release.

  Preserve durable publication receipts and suppress stages after a failed
  required record. Document configuration inheritance, concurrency premises
  and the boundary between declared dependencies and arbitrary script reads.

- show each task's time, the relation and the edges each release honoured ([85a78dc](https://github.com/yohimik/dispat/commit/85a78dc1c482a15619682f9693e7540fcb69737e)) (by yohimik, Claude Opus 5.5)
  The experiments page renders the relation each cell was measured under
  beside the one its records show, the edges not honoured, the idle time, a
  tasks table by kind with every task of each cell folded beneath it, and the
  input each tool was told beside its plan. The text now says that s is the
  observed concurrency and qualifies the bound as the comparison page does,
  links §13.11, reads the ratio with clause 2, says what a publication timed at
  the registry leaves out, why each tool has the relation it has, and that the
  reference plan is only as wide as dispat's input, and drops the counts it had
  typed in from the fixture.

- show each tool's planning and release time and plan ([718d6e5](https://github.com/yohimik/dispat/commit/718d6e55ebf052e8898b06d41ee1a11ab49a4105)) (by yohimik, Claude Opus 5.5)
  The experiments page gains Timing and Plans tables read from the
  report, and a section on how the cells are timed, what the bound
  max(Lk, Wk / s) is, how to read the ratio, and why the absolute seconds
  of one container are not the figures to compare. The comparison page
  says what the timing cells measure and links to them. The report's
  validator holds the new fields to their shapes.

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

- link execution settings to the coordination repository ([2f327f1](https://github.com/yohimik/dispat/commit/2f327f171cdca1c256355ee17a4567ddbf6c3558)) (by yohimik, Codex)

- select release experiments by the container version ([997746c](https://github.com/yohimik/dispat/commit/997746ce4420474dd354ba06a528f3203f582a93)) (by yohimik, Codex)
  Use the Alpine package version when selecting the published experiment image. Label the report with the embedded CLI version without treating it as an image tag.

- align pickup authority and failover conformance rules ([c6c9f57](https://github.com/yohimik/dispat/commit/c6c9f57cc4636b522c5bb477d6abacf9176eacd5)) (by yohimik, Codex)
  Reserve canonical task, ledger and native release refs for the first node,
  while workers create only their own immutable pending and outcome refs.
  Require confirmation of the exact remote pending object before commands or
  hooks start. Distinguish default retry refusal from explicitly repeat-safe
  failover with spare capacity and the old attempt still charged.

  Update the conformance vectors and worker documentation to agree with the
  implemented pickup protocol. Preserve the reviewed mathematical statements.

- admit completed native records across repository owners ([ace697e](https://github.com/yohimik/dispat/commit/ace697ea9f2c249264501bbf1b08e321b5d72d27)) (by yohimik, Codex)
  Preserve parallel publication when a relevant peer completes a nested native
  commit or link settlement. Validate its exact completed effects before
  advancing the snapshot, and wait for unfinished transitions without locks.

- keep publication on the orchestrator ([280d782](https://github.com/yohimik/dispat/commit/280d7823200c69be7a96a9b7c1b3ae02801f58ec)) (by yohimik, Codex)
  Run publication and release recording on the orchestrator while workers
  execute build, test and configured computation stages. Refuse worker
  publication placement and signed publication permits, and remove the
  worker publication executor and authorization handshake.

  Keep local input and ownership validation, document the single entry
  point and mailbox credentials, and replace obsolete worker-publication
  tests with local publication and refusal coverage. Repair remaining
  recovery and stage fixture assumptions without weakening their checks.

- preserve recovery guarantees across release retries ([5bb70d5](https://github.com/yohimik/dispat/commit/5bb70d5b8260f893dc10d09a1f208c36be2560e8)) (by yohimik, Codex)
  Complete receipt-backed releases when an immutable remote tag already names the prepared commit, and retry branch races from authoritative state. Report pinned-source capture errors and exercise recovery faults after the new dependency and output-preparation boundaries.

- name the optional release stage test ([6a648af](https://github.com/yohimik/dispat/commit/6a648af70e9b8035d4dbc78d8e1991b76b536ecd)) (by yohimik, Codex)
  Use the verb test in flow configuration, hooks, task identities and stage constraints. Refuse the former prerelease spellings with migration guidance while preserving scripts named tests. Align custom-stage docs, the agent guide and CCME, and keep skipped-consumer fixtures ordered before provider settlement.

- validate the full versioned documentation build ([2ab8f74](https://github.com/yohimik/dispat/commit/2ab8f74c065940061667285721b2c1caf44dd546)) (by yohimik, Codex)
  Give the documentation build a configurable Node heap for its archived
  versions. Correct requirement references and goal assignments to match
  the configured-stage tests and implemented dependency contracts.

- recover published packages with durable receipts ([80ecde8](https://github.com/yohimik/dispat/commit/80ecde80937e618469fdd47b7e975a850fb9cf3e)) (by yohimik, Codex)
  Persist per-package publication evidence before dependent publication and
  optional recorders. Verify repeated artifact identity, preserve exported
  source targets, and reject conflicting or unverifiable records.

  Finalize release commits with atomic branch and immutable-tag pushes plus
  leased receipt deletion. Bind local retries to prepared targets, reconcile
  lost replies and remote advances, and keep optional aliases independent.

  Cover rejected writes, interrupted finalization, same-checkout retries,
  tag tampering, stale receipts and adoption mismatches with regressions.

- apply the GitHub body limit to release previews ([e86a2b4](https://github.com/yohimik/dispat/commit/e86a2b4c86751d0258765a8a04d8bee6f579be43)) (by yohimik, Codex)
  Render pending and historical GitHub previews through the publication body
  renderer, preserving continuation links, release metadata and footers.
  Report W245 for truncated previews and keep changelog previews complete.

- render a past release's date and its run's providers in preview --version ([59701e4](https://github.com/yohimik/dispat/commit/59701e420e594b16920043197f4498a1a6bba03a)) (by yohimik, Claude Opus 5.5)
  preview --version headed a past release with the pending form, the channel
  in place of a date, and dropped the Dependencies section of a consumer whose
  providers each made a release commit of their own in the same run: their
  tags sit on the commits below the consumer's, so the replan read them as
  older releases and planned nothing for them.

  The header now carries the release tag's date (tagger date of an annotated
  tag, commit date of a lightweight one, in UTC) through the changelog's own
  entry header. The run's release commits are found by walking first parents
  from the tag's commit while the message is commit.messageFormat rendered
  with the release tags the commit carries; every other package's tag on them
  is masked, so the providers plan again at the tag's commit as the run
  planned them. A tag on an ordinary commit keeps the same-commit masking.

  On this repository, services/dispat/v1.11.0-rc.8's previewed --changelog
  entry now equals the entry the release wrote byte for byte; before, the
  header and the four Dependencies lines differed.

- cap a GitHub release body at the API limit instead of failing the release ([7ce87d5](https://github.com/yohimik/dispat/commit/7ce87d5fc82d6f902923d24282d0da0240cd69c3)) (by yohimik, Claude Opus 5.5)
  Release run 40177824466 tagged services/dispat/v1.11.0-rc.8 and made its
  release commit (908cbb9e), then failed at `dispat github`: GitHub refused
  the body with a 422, "body is too long (maximum is 125000 characters)".
  The package was marked failed after its tag was out, every consumer was
  skipped, and the rc.8 release page does not exist.

  `dispat preview -p dispat --github` at ef7c79c5, with GITHUB_REPOSITORY
  set as in CI so commit references render as links, gives a body of
  125,407 characters: 60 perf and fix entries with benchmark tables. The
  ### Release block makes it 125,476. The changelog entry the run wrote is
  125,269 bytes over 2,028 lines.

  The recorder now keeps a body within 120,000 characters, counted as
  runes. A longer one loses whole entries from the end of its sections,
  and the sections close with a line linking the package's changelog file
  at the tag. The header, authors, ### Release, note and footer are kept.
  The cut is reported once as W245. A body within the limit is sent as
  rendered, and any other refusal still fails the package.

- repair an answered-work record changed outside or cut by a crash ([f771956](https://github.com/yohimik/dispat/commit/f77195625efb0460b14da0ab582ffac811950abc)) (by yohimik, Claude Opus 5.5)
  Review blocker on dda1be5f. Appending over the closing brace trusted that
  seen.json was still the file this process last wrote, and a process killed
  mid-append left an object without its closing brace. Either way the next
  `dispat worker` refused to start until someone deleted the record, which
  gives up replay protection; the old whole-file rewrite healed both.

  An append now checks the opened file first: the same file (identity),
  the same size and modification time this process last left it at, and a
  closing brace where the append starts. Anything else is a change from
  outside and the claim rewrites the file whole through a temporary file
  and a rename, as every claim did before the append. LoadSeenSet reads a
  file that ends inside its object, with nothing before the end that a
  reader would refuse, as the members before the cut: the member being
  written belonged to a Record that never returned, so its attempt never
  ran, and dropping it is safe. A file broken anywhere else, or one that
  ends at its opening brace (no append can leave that), is still refused.
  The next claim rewrites the file whole. A release older than the append
  cannot read a cut file; the docs say so.

  Record's comment no longer claims a record is never half there, and the
  no-op for an already-known triple says why it is correct.

  Failure behaviour that differs from the base on purpose: a claim succeeds
  where only the temporary file or the folder is unwritable and seen.json
  itself is writable, because an append needs neither (dda1be5f).

  Tests: TestSeenSetRecordRepairsAFileChangedOutside (emptied in place,
  replaced by a file of its size, edited in place to its size, cut short)
  fails on dda1be5f..80227e39 in three of its four cases.
  TestSeenSetLoadReadsARecordCutByACrash cuts an append at every byte and
  fails there too. TestExecutionWorkerReadsAnAnsweredWorkRecordACrashCut
  (integration, EXE-52) fails with the binaries of 1bfc3967 and c7b14d32.

  testreport bench, ./internal/execution, -bench '^BenchmarkSeenSetRecord'
  -benchmem -benchtime=10000x, darwin/arm64 Apple M5, shared machine:
  allocs/op and B/op are stable, ns/op indicative. The after column is this
  commit (tree a77c7ff9); the cost is the two fstat calls and the one-byte
  read that make the append safe.

  | benchmark     | revision  | allocs/op | B/op    | ns/op   |
  |---------------|-----------|-----------|---------|---------|
  | Record        | 80227e39  | 19        | 2370    | 17500   |
  | Record        | this      | 21        | 2787    | 27659   |
  | RecordPruning | c7b14d32  | 5022      | 1279911 | 1236039 |
  | RecordPruning | 80227e39  | 30        | 3707    | 17878   |
  | RecordPruning | this      | 32        | 4123    | 27917   |

- name the agent guide the AI agent skill (agent work guide) ([07ed726](https://github.com/yohimik/dispat/commit/07ed726f4c2bd757c01f24477a859d8a7f5fc253)) (by yohimik, Claude Opus 5.5)
  The guide is the skill an AI agent follows to inspect, test, release and
  recover a dispat repository. Its title, the READMEs, CONTRIBUTING, the
  CLI reference page, the requirement matrix and `dispat --help` now give
  it that full name at their first mention, and the agent skill after it.

### Authors

- yohimik
- Codex
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.6 (2026-10-24)

### Fixes

- drop the announcement replay and experiments workflows ([65de790](https://github.com/yohimik/dispat/commit/65de7903ee58a925967636bbf2cd302c3bcdf6d9)) (by yohimik, Claude Opus 5.5)
  Both workflows were manual-only: the announcement replay never ran, and
  the experiments workflow ran twice, last in early September. A release
  already runs the whole experiment campaign itself, and that campaign is
  the only source of the records the site is built from.

  The announcement recovery now replays the one destination by hand with
  the pinned crier, and the experiments page, the comparison and the
  harness README point a by-hand measurement at `dispat exec experiments`
  instead of the removed workflow.

- describe how every tool runs the further propagation cells ([0d80fbc](https://github.com/yohimik/dispat/commit/0d80fbc71a120bb96e563c1af91ed6cfda08e91f)) (by yohimik, Claude Opus 5.5)
  The experiments page and the comparison said five propagation cells were
  dispat's alone. They now say that lerna, nx and changesets run them too,
  and through which mechanism: no self-hosted worker, the selection each
  tool offers, the hold each tool commits, and the provider-only run of
  the deferred cells. The outcomes stay on the page's tables, which are
  built from the release campaign's records.

- drop the neurodivergence search keywords ([9f30829](https://github.com/yohimik/dispat/commit/9f308298866778526fba1e641d57efabb7afe1fb)) (by yohimik, Claude Opus 5.5)
  The tagline no longer speaks of ADHD or autism, so the site's search
  keywords and the npm package keywords stop advertising them: the docs
  site loses "ADHD developers", "autistic developers", "autism" and
  "neurodivergent developers", and the CLI package loses "adhd",
  "autism" and "neurodivergent".

- state the project as a next generation CI/CD framework ([efe4cdf](https://github.com/yohimik/dispat/commit/efe4cdfc4858c3ebaf90a70e7cd699aa0a278aec)) (by yohimik, Claude Opus 5.5)
  The tagline now opens with "Next generation CI/CD framework" in the
  READMEs, the npm description, the landing page hero, the page title, the
  structured data and social cards, and the announcement notes and
  templates. The rest of the tagline, mathematical planning and saga
  recovery, is unchanged.

- reserve the navbar logo's box before the mark loads ([ee69936](https://github.com/yohimik/dispat/commit/ee699365160d3686a8ed7c0096c9dec1f443d7c9)) (by yohimik, Claude Opus 5.5)
  Infima sizes the navbar logo by height alone, so until the SVG arrives
  the image box takes the width of its alt text and the title beside it
  moves when the mark loads. The logo box is now a fixed 32 by 32 square
  that the image fills.

- scroll the experiment tables inside the doc column ([2a966ea](https://github.com/yohimik/dispat/commit/2a966ea2d207bbd8f6f9cfef8774e303144bed7d)) (by yohimik, Claude Opus 5.5)
  Each entry of an experiment table is kept whole, which makes the table
  wider than the doc column, and above the mobile breakpoint a markdown
  table is laid out as a table and cannot scroll. The table therefore ran
  under the table of contents. Every experiment table now sits in its own
  horizontal scroll container.

### Authors

- yohimik
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.5 (2026-09-25)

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

- refuse a pushing release from a detached HEAD before it starts ([4659f22](https://github.com/yohimik/dispat/commit/4659f221c4a00d9741a3fc0fd53bcb26c56e5e10)) (by yohimik, Claude Opus 5.5)
  A single repository pushes its release commit as the branch it has
  checked out. With commit.push on and a detached HEAD there is no such
  branch, and the run went on to take the lock, build and publish every
  package, and only then failed its push with E224, leaving a published
  release whose commit and tags never reached the remote. The release now
  refuses a detached HEAD with E337 at its entry, before the lock, any hook
  or any package work, and the error says to check out a branch (for
  example actions/checkout with a ref). commit.branch does not change this
  in a single repository; it names a fleet source's branch.

  The recovery merge after a rejected push no longer carries its own
  detached-HEAD refusal, and the behind-remote check no longer skips a
  detached HEAD: neither can meet one now. The unit test that expected the
  behind check to pass a detached HEAD is replaced by one for the refusal,
  and the recovery test that fails the run's branch reads counts the entry
  check's read before the one it fails.

- announce how much faster planning is on long histories ([787f1b6](https://github.com/yohimik/dispat/commit/787f1b682f025110bb2589a1cb225409b211b478)) (by yohimik, Claude Opus 5.5)
  The candidate's announcement, and the stable draft beside it, say what the
  planning work bought in one measured sentence: on the 50,000-commit
  benchmark, planning takes 0.4 seconds instead of 2.9. The cards carry the
  same words, and their previews are rendered again with the seed each
  release's announcement uses, so they show the post as it goes out.

- report a release tag the remote declined as a failed push, not E221 ([10eb970](https://github.com/yohimik/dispat/commit/10eb9707fd56be5b5b401ec19f93b9f5b38e4bc2)) (by yohimik, Claude Opus 5.5)
  A release tag is pushed create-only, and a refusal is read back from the
  remote to tell a record at another commit (E221) from this run's own write
  arriving twice. A remote that declined the tag for a reason of its own, a
  hook, a tag rule or a missing permission, holds no tag by that name, and
  that answer was read as a record at another commit: the run reported E221
  naming an empty commit, which sends the operator looking for a release
  nobody made, and then logged that it had pushed the release commit and
  tags. Such a refusal is now the push failing: E224 names the tag and the
  reason the remote gave, the other refs of the same push are still reported,
  and the package stays published. Once the remote accepts the tag, push it
  from the checkout that holds it.

- refuse conflicting boundaries two peers of a linked fleet state ([0cf0af8](https://github.com/yohimik/dispat/commit/0cf0af8b89192387bf784dd523da746cb427b801)) (by yohimik, Claude Opus 5.5)
  A linked fleet merges the repositoryBaselines of every peer, and the merge
  kept the first tuple for a consumer, release tag and repository and dropped
  any later one without reading it. Two peers stating one boundary at different
  commits therefore planned from whichever tuple the entry repository's own file
  held: a run from one peer released a catch-up that a run from the other peer
  did not, and no E333 was reported from either.

  Every peer's tuple is resolved. Tuples that resolve to one commit are
  one boundary and are kept once; tuples that resolve to different commits are
  E333 naming both peers and both revisions, from whichever peer the run starts
  in. A duplicate within one file keeps its own refusal.

- refuse an install asset pattern that can never expand before any request ([4537f25](https://github.com/yohimik/dispat/commit/4537f252b118eb3b75d8880441095c198e208493)) (by yohimik, Claude Opus 5.5)
  `dispat install --asset 'tool-{arch64}'` asked the release API for the
  release, then failed with exit 1 naming the placeholder, while the install
  page promises that a mistake in the command line exits 2 before any request
  is made. Whether a pattern names only the placeholders dispat knows, and
  closes every brace, does not depend on the release, so such a pattern is now
  refused as a usage mistake: exit 2, the placeholder named, nothing asked.

- name the pipe-bound test by the name it carries in the run goal ([50a7eed](https://github.com/yohimik/dispat/commit/50a7eedb1dcd3be172372eefe4d16a1897289cb8)) (by yohimik, Claude Opus 5.5)
  The TinyGo notes point readers at the integration test that bounds a script
  whose child keeps the output pipes open. That test now lives in the run goal
  as TestRunScriptThatLeavesAChildHoldingTheOutputPipes, and the page names it
  so.

- announce the sign stage and what this candidate hardens ([c281459](https://github.com/yohimik/dispat/commit/c28145989a7def6f7bbdd53557747e661b2e8842)) (by yohimik, Claude Opus 5.5)
  The candidate's caption and card now say what it ships besides the pick-up
  work: an optional sign stage that writes each package's own version, the
  version stage's second name propagate beside autoPropagate, records that
  still land when an interrupt reaches the release commit, skipped packages
  that leave no edits or lockfile entries behind, a prerelease app that went
  ahead of a failed library catching up, and worker nodes that find their
  mailbox in their own checkout. The links name the sign stage's page, the
  previews show this candidate, and the stable draft mentions the new stage.
  Both captions stay inside Discord's and Instagram's limits.

- push the first snapshots of different nodes at once ([226f22c](https://github.com/yohimik/dispat/commit/226f22c7074a60018b123c90f994554c9cee8972)) (by yohimik, Claude Opus 5.5)
  The orchestrator held one lock across the push of every input state, so the
  first state a run sent to one node waited for the push of the same state to
  every other node. With two mailboxes that take 200 ms to accept a push, a
  run's first dispatch to two nodes waited about 565 ms instead of about 300 ms.
  The pushes to different nodes now travel at once. Two dispatches that need one
  state on one node still share a single push, and a dispatch that waited for a
  push that failed pushes the state itself.

- bound each poll of a worker's mailbox ([cbe3e83](https://github.com/yohimik/dispat/commit/cbe3e83745b7411510622c9357813401ab8395d5)) (by yohimik, Claude Opus 5.5)
  A worker polled its mailbox on the goroutine that claims work with no
  deadline of its own, so a listing or a fetch that hung on a dead connection
  stopped the node until the process was restarted. Each poll is now bounded by
  execution.transfer.timeout, the window the operator allowed for moving a
  task's inputs, which is what a poll fetches. A poll that runs out of time is
  reported as a warning and the next poll asks again, without reopening the
  cache.

- keep git maintenance out of a worker's polls ([5b1f5cc](https://github.com/yohimik/dispat/commit/5b1f5cccc3757d9c9a279a722daf3f84f7f0542b)) (by yohimik, Claude Opus 5.5)
  Every fetch a worker's poll made started git's automatic maintenance in the
  foreground, so a busy worker could stall on a repack in the middle of a poll,
  and the objects of closed coordination branches stayed in its cache: each
  task left its messages and fetched inputs behind, 18 objects and 136 KiB per
  probe with a 64 KiB input state in the measured case, growing without bound.
  A worker now turns git's automatic maintenance off in its cache, and compacts
  the cache itself after a minute with nothing claimed and nothing in flight,
  once per idle stretch and never while a task runs. The cache now stays at the
  size of what the open branches reach.

- start a worker with an empty coordination cache ([5698442](https://github.com/yohimik/dispat/commit/5698442f70e444a4183ddee1da604fbcbf188acd)) (by yohimik, Claude Opus 5.5)
  A worker removes the coordination refs it fetched when their branches close,
  but it only knows the refs its own process fetched. A worker that was killed
  or restarted left the refs of its earlier process in its cache for ever, and
  each one kept a task's inputs or an output set on disk. A worker now removes
  every coordination ref in its cache the first time it opens the cache, before
  its first poll. It does this only in its own bare cache, never in a checkout
  where another dispat process may be using its refs.

- refuse a space file stating both versioning and versionGroup ([951d3f4](https://github.com/yohimik/dispat/commit/951d3f4fa55b8bf74ace51027d3fb0581c28befc)) (by yohimik, Claude Opus 5.5)
  A space folder's own configuration file that stated both `versioning` and
  `versionGroup` loaded without a word: the merge folds the two into one axis
  and kept the group, so the versioning the file wrote was silently dropped.
  Every other layer already refuses the pair as a contradiction. The file is
  now checked before it is merged, and the error names the file.

- recover self-update backups a crash left parked and refuse a blocked slot before downloading ([144c870](https://github.com/yohimik/dispat/commit/144c870e0d762cbc330f6cc4f17a3f5f831592e9)) (by yohimik, Claude Opus 5.5)
  An update parks the previous rollback copy in a staging directory until the
  new binary is in place. A process killed in between left that copy there for
  good, so `self-update --rollback` reported that there was no backup, and a
  download staged beside the binary kept its 15 MiB. The next update, rollback
  or restore now puts a parked copy older than an hour back in the backup's
  place, drops it when a newer backup already holds that place, and removes a
  staged download of the same age; younger leftovers belong to an update that
  may still be running.

  A folder, link or other special file where the backup is kept is now named
  with its remedy (move or remove it, then re-run) before anything is
  downloaded, and `self-update --check` reports the same obstruction. A first
  install, which writes nothing there, no longer refuses because of it. A
  rollback, including `dispat install --rollback`, refuses to move anything but
  a file, or a link to one, into the tool's place, and `--rollback --check`
  says so rather than offering a restore.

- keep versions that did not publish out of the release commit's shared files ([dd240aa](https://github.com/yohimik/dispat/commit/dd240aa9f15e68e83c97efab2b97f3868ee9d34d)) (by yohimik, Claude Opus 5.5)
  When a package whose version or syncLock stage ran does not publish while
  another package does, a single history re-synchronizes the commit.include
  paths before the release commit. The unpublished packages' tracked files and
  the include paths return to HEAD, leaving every published folder and
  changelog alone, and the published packages' syncLock scripts run again with
  the unpublished packages listed at their previous versions and left out of
  DISPAT_UPDATED_*. A whole-workspace regenerator such as pnpm install
  otherwise left a failed or skipped package's planned version in a root lock
  file, and the release commit recorded a version that never published.

  If a script run for the re-synchronization fails, or the run is interrupted
  during it, the include paths return to HEAD and stay out of the release
  commit, E223 names the paths and the remedy, and the published packages are
  still committed and tagged. A run in which every prepared package published
  is unchanged. A fleet commits include paths into each source commit while
  the run is going, so the re-synchronization covers a single history, and the
  recovery guide describes the fleet case.

- restore a skipped consumer's folder in commit mode ([eeeac8d](https://github.com/yohimik/dispat/commit/eeeac8d0aaf73366fbd4ec59de9748072baf77f9)) (by yohimik, Claude Opus 5.5)
  In commit mode a package skipped after its version stage ran has its folder
  restored whether or not revertOnFail is set. The run proves every releasing
  folder clean before it starts and the release commit never stages a skipped
  folder, so its edits named a version that did not publish and made the next
  release refuse to start over pre-existing local changes.

  The repository root and a folder holding another package's folder keep their
  edits, because a restore there would reach another package's files. A failed
  package keeps the revertOnFail rule, and a run without release commits is
  unchanged. In a fleet the policy of the repository that owns the folder
  decides. Reverts in one checkout take the repository's mutation lock in turn,
  so skipped siblings no longer race on Git's index lock, and in a run that
  delegates work a restore holds the snapshot guard, so no node is handed a
  folder half restored.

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

- bound and contain coordination cleanup and task panics ([20fdf8f](https://github.com/yohimik/dispat/commit/20fdf8f6e15ad1648ca973bd5407c30d5ea8fe65)) (by yohimik, Claude Opus 5.5)
  A distributed run's cleanup now ends within a bound whatever its mailbox
  does. Revoking an attempt that passed its deadline waited on a detached
  context with no deadline, and closing the run's coordination branches did
  the same, so a mailbox that hung after preflight kept the release, and every
  lock it gives back afterwards, waiting for ever. The revocation now waits at
  most `timeouts.cancel`, and the close at most `timeouts.cancel` and never
  less than 30 seconds; the branches a hung mailbox kept are reported with
  W244, and the refs the run fetched are removed on a bound of their own.

  A failure inside dispat's handling of what a mailbox carries no longer ends
  the process. A panic reading one branch quarantines that branch and the poll
  goes on; one during a probe fails that node's preflight; one in a node's task
  reports a failure when its command never started and nothing when it did;
  and one in a delegated publication after the run authorized it is settled as
  an unanswered publication, never as a failure.

- stop holding the mailbox across network transfers and fetch only this run's branches ([d07b0b2](https://github.com/yohimik/dispat/commit/d07b0b2f0625cc23e1ac7a3cf2b3bc31ab97d9c3)) (by yohimik, Claude Opus 5.5)
  A distributed run no longer serializes its mailbox behind one git call. The
  mailbox held one lock across every push, fetch and listing, so a node pushing
  a large result blocked its own polls, withdrawals and the read of another
  task's publication authorization, which expires two minutes after it is
  written, and a waiter could not leave when its context ended. The lock now
  guards the mailbox's memo alone; the writes to its own transport refs are
  ordered by a wait that ends with the caller's context, and pushes, listings,
  object writes and reads run at once.

  An orchestrator polling a mailbox other runs share fetches only the branches
  of its own attempts, instead of every moved branch addressed to the node, and
  does not remember the others, so another run's output trees never reach the
  repository being released. The refs a process fetched are removed when their
  branch disappears from the remote and, on close, all of them, on a bounded
  context of their own.

- keep what a publisher reported when its authorization is withdrawn ([acd4678](https://github.com/yohimik/dispat/commit/acd46786c0fc95b7aa82bcbfa672fb34a7d003cb)) (by yohimik, Claude Opus 5.5)
  A run that withdraws a delegated publication, because its authorization was
  refused, lost, left unanswered or overtaken by an interrupt or a lost lock,
  now reads what the node already wrote in the withdrawal's place. The node's
  own success result is a publication and is recorded as usual, which is also
  how a publication authorized before a lost lock is still recorded; its own
  failure is an ordinary publish failure. Before, any terminal message found
  there was read as "stopped after the command started", so a publisher that
  had succeeded, or failed cleanly, was reported as E228 and kept its lock.

  An acknowledgement found there is read for its phase and command flag rather
  than assumed. A publisher withdrawn because its authorization was refused
  whose acknowledgement says the command had started, with no result, is now
  reported as E228 instead of as a publication withheld.

- tell a refused coordination push from a lost one ([d9606e9](https://github.com/yohimik/dispat/commit/d9606e9bdd7b2f3a8cab788de1b5a8bfced09362)) (by yohimik, Claude Opus 5.5)
  A distributed run now tells the three answers a coordination push can get
  apart. A lease the remote refused and an update a server rule or hook
  declined never landed; a `[remote failure]`, an unnamed refusal or a push
  that reported nothing may have. Before, every refusal read as a lost lease
  and every missing answer as a failure, so a claim, a ready or an assignment
  whose push applied but whose response was lost stranded the task until
  `timeouts.task`, raised a false E228 or left a branch nobody closed.

  A push that did not report success is settled by reading the branch and
  never by pushing again: the message on the tip, or on the tip's first-parent
  chain, landed; a refused message the branch does not carry did not; anything
  else is unknown after three reads. Every branch the orchestrator creates is
  recorded for cleanup before it is pushed. An assignment whose create stays
  unknown is revoked under a lease on itself and offered again when the branch
  is gone. A node adopts its own claim when it surfaces, and reports a result
  a server rule refused once more without its outputs, as a failure naming
  `transfer-refused`, so the run hears an answer long before its deadline. A
  lease over a branch that is already gone closes it.

  TestExecutionLostAuthorizationResponseRetainsExclusion changes by design:
  an authorization found on the branch, or under the result the node wrote on
  top of it, landed, so the "visible" row now publishes, records the package
  and gives the lock back. A deleted or rewound branch still proves nothing and
  stays E228. A cancel test wrote an "earlier" withdrawal identical to the one
  the run writes in the same second; it now issues it a minute earlier, since
  an identical object on the chain is one that landed.

- contain a panicking task so its run records and unlocks ([176cd31](https://github.com/yohimik/dispat/commit/176cd318c8e61cb919a97e34d31b835f442e01ed)) (by yohimik, Claude Opus 5.5)
  A panic inside one package's task ended the whole process: whatever else was
  in flight, the records of what had already published and the release lock
  all went with it, and the next run met a lock nobody would give back.

  A task that panics is now contained where it starts. A package whose publish
  had not returned success fails at its stage with the internal error as its
  reason; a package that had published stays published, with the panic as a
  critical of its record and its consumers blocked. The rest of the graph stops
  as it does on an interrupt, while the run itself goes on to postAll, its
  records and its unlock, and exits 1. No onFail or onSkip script runs for it,
  and every lock a task can hold is now given back through defer, so the
  containment cannot wait on a lock the panic left behind.

- let only the control configuration unlock an orchestrated source ([043b51b](https://github.com/yohimik/dispat/commit/043b51b06fd1687d2c754d32df707e3c033d6a74)) (by yohimik, Claude Opus 5.5)
  A source of an orchestrated fleet whose own imported configuration set
  unsafeDisableLock released without its remote lock, although an orchestrated
  fleet runs under the control configuration's policy. One source could take
  the fleet's exclusion apart for itself, and a distributed run was refused for
  a bypass its control configuration never asked for.

  Only the control configuration or DISPAT_UNSAFE_DISABLE_LOCK now releases an
  orchestrated source without its lock. A source whose own configuration sets
  the key is locked like any other, and one warning line names the ignored
  setting and the repositories; it is not W331, which names repositories that
  release without a lock. A peer of a choreographed fleet keeps its own setting.

- settle a release lock push or delete whose answer was lost ([9532a0b](https://github.com/yohimik/dispat/commit/9532a0be315b754469123be0f34bd141a75ce145)) (by yohimik, Claude Opus 5.5)
  A lock push that reported a failure was settled by one read of the lock
  tag's message. When that read failed as well, a push that had in fact
  landed left a lock nobody owned, and every later release was refused until
  somebody deleted it by hand. On the way out, any failed delete was E336 with
  the advice to delete the tag, even when the delete had landed and only its
  answer was lost, or when the lock on the remote belonged to another run by
  then, which that advice would hand to a third run.

  A failed push is now read back from the remote object by object: this
  attempt's object is a lock this run owns, another object is a refusal naming
  its holder, no lock is a push that did not land, and a remote that answers no
  read gets the push removed under a lease on this attempt's own object and an
  E336 refusal naming the attempt and the object, so a lock the delete could
  not reach is recognisable. A failed delete is read back once: no lock is a
  clean release; another run's lock is left alone and fails the run with E336
  and a remedy that says not to delete it, because the run cannot show it held
  the exclusion to its end; this run's own object or a read that failed is E336
  with the remedy that clears it. A publication refused because the lock is
  another run's now carries the same do-not-delete remedy, and every refusal to
  take the lock now carries E336. Giving the lock back still fits a fleet's 30
  seconds per repository.

  TestReleaseLockCleanupPreservesAReplacedLock keeps its E336 and now asserts
  the do-not-delete remedy instead of the advice to delete the tag.

- close coordination branches within a bound before the locks go back ([e33a7a2](https://github.com/yohimik/dispat/commit/e33a7a2565c2eefd75e450529c9d1e2e1c9555fe)) (by yohimik, Claude Opus 5.5)
  A distributed run closes the coordination branches it created on its way
  out, and that close pushed to every mailbox with no deadline. On an early
  return it ran before the release locks were given back, so a mailbox push
  that never answered held every lock of the run for as long as it hung; on
  normal completion it ran after the locks were already given back, although
  nothing of a distributed run should outlive the exclusion it ran under.

  The close now has two minutes, detached from the run's cancellation, and the
  closing phase closes the coordinator explicitly just before it gives the
  locks back. The deferred close that covers every earlier return does nothing
  once that has happened. A close that runs out of time is the W244 warning a
  branch that could not be closed has always been, and never costs the locks.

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

- name a fixed group by its authored name in every diagnostic ([e8b3d64](https://github.com/yohimik/dispat/commit/e8b3d64e9201774847f5ec2a516827bef5ecb4c4)) (by yohimik, Claude Opus 5.5)
  A diagnostic raised against a whole versioning group local to one repository
  of a polyrepository workspace carried the planner's internal identity as its
  package, the repository and the group joined by a NUL, so the log line read
  package=group:web followed by an invisible byte and the group name. The
  package field now names the group as its author wrote it and the repository
  it belongs to, as in group:platform of repository web; a group of a single
  history still reads group:<name>. The same change drops an unreachable
  fallback from the planner.

- refuse a standalone tag that would release a provider on a consumer's release commit ([adf3346](https://github.com/yohimik/dispat/commit/adf3346fe0d1594de198d4929cca78ffe6704dd5)) (by yohimik, Claude Opus 5.5)
  A hand-built pipeline that ran `dispat commit --tag --package core` on the
  release commit of a consumer core still owed tagged core there with no
  refusal, although `dispat release` refuses the same selection with E201: both
  tags then sit on one commit, the consumer reads as served, and it keeps the
  provider's old version with nothing left to find the debt. Outside a release
  stage script, `dispat commit --tag` now refuses such a provider before it
  commits or tags anything, unless the same invocation tags the consumer after
  it, and names the consumer, the provider and both remedies. A nested
  invocation inside a release stage is unchanged, since the run that started
  it has already checked its whole selection.

- keep each entry of the experiment tables whole ([e68f073](https://github.com/yohimik/dispat/commit/e68f07307e647db3dd49bf46ce2a835397d4216b)) (by yohimik, Claude Opus 5.5)
  A release experiments table now breaks a line only between two entries of
  its code cells, a tool, a step or a package's final state, and never
  inside one. With the Catch-up column beside them, the page's inline code
  otherwise broke anywhere, splitting `consistent` and `changesets` across
  lines; on a narrow screen the table scrolls within its own box instead.

- describe the propagation experiment as the campaign runs it ([4eae7a9](https://github.com/yohimik/dispat/commit/4eae7a99896b78731c23c95cbeb928dc14956e9d)) (by yohimik, Claude Opus 5.5)
  The release experiments page and the comparison with other release tools
  describe the propagation experiment as it runs: every tool builds where it
  documents a build and meets the fault with its own documented release and
  recovery, with nothing published by hand, and the comparison states what
  each tool's catch-up took as the records show it. The page explains how to
  read the Catch-up column, names the five dispat-only cells, and says that a
  cell whose fault never fired is not published. Neither page describes a
  provider published by hand any longer, nor the counts that came from it.

- show what each release experiment's catch-up took ([36a4251](https://github.com/yohimik/dispat/commit/36a4251131f08de1cd34c749e5cc0164e8c5e4e3)) (by yohimik, Claude Opus 5.5)
  The release experiments page gains a Catch-up column whenever the campaign
  measured one: how many runs and commands finishing a release took once its
  fault was removed, how many of them were done by hand, and whether the
  release converged, in the words the job summary uses. The summary above the
  tables counts the experiments and release tools from the recorded cells
  instead of stating them, and says how many of dispat's measured catch-ups
  finish in one run of one command with no manual step. Records written
  before the harness measured a catch-up, and the archives that hold them,
  render as they did.

- announce the candidate that closes the pick-up gap ([f5bae0e](https://github.com/yohimik/dispat/commit/f5bae0ec5a1d2ee0a08a6e8c3b9a550e1e8cf362)) (by yohimik, Claude Opus 5.5)
  The release candidate caption and card now say what this candidate ships: an
  app that sat out the run where its library shipped still picks the library up,
  a library released alone on the app's own release commit is refused, a new
  experiment counts what each release tool needs to catch up, and worker nodes
  use the repository itself as their mailbox. The stable draft says the same
  about pick-up and the mailbox, and the announcement page names dispat in
  lower case.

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

- describe the release's worker on the repository mailbox ([5a5eb03](https://github.com/yohimik/dispat/commit/5a5eb036be08056bef1ed0383c3a89679b65423e)) (by yohimik, Claude Opus 5.5)
  The CI page described dispat's own release worker as a machine serving a
  mailbox of its own, seeded from the repository and reached over ssh. It now
  describes what the release does: the job names the machine alone, so the
  coordination branches go to the repository itself, and the machine reaches
  the repository with a GitHub App token minted for the run, confined by the
  host's branch and tag rules, never with the job's GITHUB_TOKEN. It also
  states the two risks that remain: a task on the machine can read the token
  from the worker's environment, and `contents: write` also covers GitHub
  Releases.

- check fleet remotes before planning ([4f74333](https://github.com/yohimik/dispat/commit/4f74333a725c3254ecb1a35a5ca15a9d43fac6d1)) (by yohimik, Claude Opus 5.5)
  A release in a composed workspace planned first and only then checked that
  the repositories it selected could reach their remotes and were not behind
  them, so a stale participant produced a plan computed from outdated tags,
  and hooks, builds and planning time were spent before the refusal. A single
  history has always made this check before its plan. Every participating
  repository that pushes with commit.verify on is now checked before anything
  is planned: its remote must answer and the branch it has checked out must
  not be behind it. A detached checkout has no branch to compare and is not
  refused for it. After the plan, each selected repository settles the branch
  its release commit is pushed to, refuses an invalid name with E337, and
  reads that branch from the remote only when it is not the one already
  compared, so no branch is read twice. The standalone commit step still makes
  both checks together. One unit test asserted that a stale checkout had
  already settled its push branch; it now asserts the branch that was compared
  and that no push branch was settled. The release lock and choreographed
  repositories pages describe when each check runs.

- give back a lock when the authorization push was refused ([d7aa56a](https://github.com/yohimik/dispat/commit/d7aa56a94de75ccabaea72ebcf68d1daa1093eb7)) (by yohimik, Claude Opus 5.5)
  An authorization push that the remote refused was reported as a publication
  whose outcome is unknown: the package failed with E228 and the repository's
  release lock was left on the remote for an operator. A refused push, a
  porcelain rejection of its lease, proves that the branch never took the
  authorization, so no node can have read it. The run now withdraws the waiting
  publisher, as it does when it refuses an authorization itself, fails the
  package at the pre-publish check and gives the lock back. The attempt stays
  marked authorized, so no second authorization follows, and a push that got no
  answer at all is still E228 with the lock retained.

- check the lock before every publication, local or distributed ([56103b1](https://github.com/yohimik/dispat/commit/56103b1b952ecbfa74832175020bff9fd85e0585)) (by yohimik, Claude Opus 5.5)
  Only a release that delegated work to worker nodes asked, before a
  publication, whether it still held its release lock. A release that ran
  everything on one machine took the lock before planning and never read it
  again, so a run whose lock another run had taken over published anyway.
  Every release that holds a lock now opens one ownership gate right after the
  locks are taken, and every publication, local or delegated, passes it: a
  remote that carries another lock object or none refuses the publication with
  E336 and the native-recording-or-lock category before its command starts,
  and a distributed run's assignments borrow the same gate, so one loss is one
  decision. A repository with `commit.verify: false` skips the read with one
  warning, as its records comparison does, and a release with worker links
  refuses that setting with E225, because it reads its lock back before every
  assignment. The release lock, records and execution pages say so.

- name the run in the release lock ([1ffb9af](https://github.com/yohimik/dispat/commit/1ffb9af8d07f1c6ba7d2cf0d8ffb650776f09ef3)) (by yohimik, Claude Opus 5.5)
  A distributed release writes its run id into the release lock tag, on a
  `run` line after the attempt, and a later run refused by that lock names the
  run beside the host and the process that hold it. CCME §28.6 requires an
  abandoned run to be findable from its lock: the run id is what every
  coordination branch of that run carries, so an operator reading a lock that
  was left behind can tell which branches to settle before removing it. A
  release that delegates nothing has no run id and writes the message it
  always wrote. The release lock page names the line as the documented place.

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

- name crier 1.1.1 and what each announcement post carries ([ed68eac](https://github.com/yohimik/dispat/commit/ed68eacabb877154eba25f134c9541084f48f636)) (by yohimik, Claude Opus 5.5)
  The CI reference names the crier release the repository installs, 1.1.1.
  The announcement's audio notes say that the recordings score the cover clip
  that opens the Instagram feed post and stories, and that every post carries
  only the channel's card and its hand-written notes, never changelog text.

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

- keep a debt visible to a consumer that sat out its provider's release ([fbf38bc](https://github.com/yohimik/dispat/commit/fbf38bc16d77dc3afa4adfa9e7dbf054358caa0c)) (by yohimik, Claude Opus 5.5)
  A consumer that released a change of its own while its provider's publish
  failed or was held is still owed the provider's version. Planning now finds
  that debt even when the provider shipped later in a run the consumer sat out:
  for every provider and every consumer it reaches, the plan also reads the
  history after the newest provider release the consumer's own release reached,
  so the next full run catches the consumer up (W193) at the version it was
  owed, with no new commit and no provider republish. The extra history is read
  only where a consumer actually got ahead of its provider. It works for any
  release tag, lightweight or annotated, and for a consumer that was held while
  its provider shipped.

  Release tags no longer carry the provider receipt of 1.11.0-rc.5: a tag's
  message is `release <tag>` again, the tag inventory reads three fields, and
  publish steps no longer receive DISPAT_PROVIDER_RECEIPT, so a publish step
  sees the same environment on the orchestrator and on a worker. Tags rc.5
  wrote with a `dispat-seen-v1:` payload remain ordinary release tags whose
  message is not read, and a malformed payload no longer stops planning. A
  release no longer refuses a wide dependency fan-in for the size of a receipt.

- say how to write a symlinked config and that --config takes absolute paths ([992379a](https://github.com/yohimik/dispat/commit/992379a9607e516c13c01e14e62907816a0be80d)) (by yohimik, Claude Opus 5.5)
  The compute page told a reader whose configuration is a symlink to point
  --config at the real file, which cannot help when the link is a $ref
  fragment, because --config names the root file alone. The page says that
  --write refuses a symlinked root file or fragment alike, and that
  replacing the link with the file it points to, or editing that file by
  hand, applies the suggestions. The CLI reference says --config takes an
  absolute path as well as one relative to --root. The comparison and
  experiment pages spell the name dispat in lower case, and lines over the
  page width in the edited pages are rewrapped.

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

- reset TinyGo rollback retention and expose acceptance failures ([ad62412](https://github.com/yohimik/dispat/commit/ad62412ff79631548fd5a617a0c31d8854ab0790)) (by yohimik)

- bind every receipt and acknowledge cancellation that wins the result lease ([612a58b](https://github.com/yohimik/dispat/commit/612a58b5295015a13203cae8f4648f551a460913)) (by yohimik)

- authenticate queued transitions and settle concurrent withdrawal safely ([f694114](https://github.com/yohimik/dispat/commit/f6941140a99209e851ecf889c54b9aa8cfd023e4)) (by yohimik)

- retain authenticated coordination ownership through cancellation races ([7dceee9](https://github.com/yohimik/dispat/commit/7dceee974ac2937c6d5d64e3cec5c76df0822ed7)) (by yohimik)

- preserve complete writes and reconcile release identities and late claims ([7fb8a84](https://github.com/yohimik/dispat/commit/7fb8a84693d4472e31a73d1cdc10f5db64578b88)) (by yohimik)

- settle worker cleanup races and report failed output merges ([96c435e](https://github.com/yohimik/dispat/commit/96c435e24f2de9a181bbf13b4c2bf49036d29cc0)) (by yohimik)

- isolate distributed outputs and preserve recovery state ([fe7c42f](https://github.com/yohimik/dispat/commit/fe7c42fa606781166be077e9322ff5e173295658)) (by yohimik)

- admit durable receipts and retain fleet command ownership ([f2f1d96](https://github.com/yohimik/dispat/commit/f2f1d965679a22cfe00adb8170e37ee9bd60bdb7)) (by yohimik)

- keep Git maintenance attached and stream tag receipts ([dd79291](https://github.com/yohimik/dispat/commit/dd7929143c99a16f3d920fe99e220d79be8331a0)) (by yohimik)

- preserve uncertain publication and bound worker state ([e92ca16](https://github.com/yohimik/dispat/commit/e92ca16f0cbbee47a18a45b41f085f217e3e45da)) (by yohimik)

- bound transports and fence worker state ownership ([792522e](https://github.com/yohimik/dispat/commit/792522e7a8ad723724dd53fbb967d492d2ceaad9)) (by yohimik)

- harden fleet release recovery and shared version policies ([dbf10c7](https://github.com/yohimik/dispat/commit/dbf10c73478d0bb9f298d4b1ec19cd6c8b177005)) (by yohimik)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.6): 1.11.0-rc.5 -> 1.11.0-rc.6
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.6): 1.11.0-rc.5 -> 1.11.0-rc.6
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.5): 1.11.0-rc.4 -> 1.11.0-rc.5

### Authors

- yohimik
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.4 (2026-09-23)

### Features

- document distributed execution across worker nodes ([8f9cf6a](https://github.com/yohimik/dispat/commit/8f9cf6a05276834a34229931cec25eb4cf0ef03d)) (by yohimik, Claude Opus 5)
  The orchestrator and worker roles, the Git mailbox transport, build outputs
  as inputs, publishing under an authorization, the locks a run may retain, and
  what the arrangement exposes and how to contain it.

- say that a none relation carries no build outputs to another machine ([bf82653](https://github.com/yohimik/dispat/commit/bf82653a3b064f80a64f2988a004edb94696edb0)) (by yohimik, Claude Opus 5)

- document the three provider relations ([4bb7d2c](https://github.com/yohimik/dispat/commit/4bb7d2c29d456ccf619a614da096a38fc2813603)) (by yohimik, Claude Opus 5)

- describe worker nodes on kubernetes and why cpu autoscaling does not fit ([4d1d438](https://github.com/yohimik/dispat/commit/4d1d438f301256c22f08c5b42e740f14e4c19d29)) (by yohimik, Claude Fable 5.1)
  A worker polls Git, exits when idle and finishes its claimed tasks on
  SIGTERM, so it runs as an Indexed Job for the length of one release, and the
  cluster adds machines for its pending pods. The page says why an autoscaler
  on worker CPU adds nothing: the pool is fixed at the preflight, CPU does not
  show waiting work, the reaction is slower than a release, and scaling down
  kills tasks. It gives the manifest, how large a pool is worth having, the
  isolation a pool that runs assigned commands needs, and what dispat does not
  do yet.

### Fixes

- say the integration passes run in six shards ([15904c9](https://github.com/yohimik/dispat/commit/15904c97b960e272fe33bbe7d8cf2df5af8fc52a)) (by yohimik, Claude Opus 5.5)
  The test results page describes how CI runs the integration suite, and it
  now says that each pass is six processes over an exact split of the
  suite's tests, kept as one log and one row, and that the time the row
  shows for each package is the longest shard's rather than the sum of six.

- describe the machine the release's full-suite job creates for itself ([dcfe0f1](https://github.com/yohimik/dispat/commit/dcfe0f1c631ea4e3d291046686b0bbdadcedbe98)) (by yohimik, Claude Fable 5.1)

- document script sweeps on worker nodes and the --worker flag ([7d23ac1](https://github.com/yohimik/dispat/commit/7d23ac1619bf6d1ea68429006dbc623d650477f6)) (by yohimik, Claude Opus 5.5)
  Distributed execution gains a section on running scripts on workers: what
  a sweep task carries and what it leaves behind, that placement follows
  `runOnly`, that a sweep takes no release lock and so neither waits for nor
  excludes a release, and how `runOutputs` folders come back merged, with a
  disagreeing path leaving neither file. `--worker` is documented beside
  `execution.workers` and on the release, run and status pages; `runOutputs`
  joins the root options and the where-a-setting-lives matrix; the error
  codes, the environment table, the architecture's out-of-scope table, the
  CI pipeline and the Kubernetes example say what changed.

- say how a consumer that proceeded past its provider is caught up ([475f3d4](https://github.com/yohimik/dispat/commit/475f3d443070e11ffba380422c2968bca83ae87b)) (by yohimik)
  Admission by delivery in concepts.md, the recovery walkthrough for a
  failed provider, and the provider relation's manifest rule, which the
  table also had backwards for `none` after the default flipped.

- say which provider publication is a release reason ([23d269a](https://github.com/yohimik/dispat/commit/23d269ac6eb952a75d2823705bd68c46ec39c004)) (by yohimik, Claude Opus 5)

- say that publish order and blocking hold through packages that are not releasing ([320160d](https://github.com/yohimik/dispat/commit/320160d9e620303db94fcf63cf813645ba0741f5)) (by yohimik, Claude Opus 5)

- say where a non-blocking relation can publish a version nobody published ([7d89713](https://github.com/yohimik/dispat/commit/7d89713431b6ed80a8a0edc2242443297e982a38)) (by yohimik, Claude Opus 5)

- say how the minimal topology chooses its links ([36ed709](https://github.com/yohimik/dispat/commit/36ed709344efaf60d779397ee36dae2a3dd5756f)) (by yohimik, Claude Opus 5)
  Among the proposals of fewest links the computation joins the groups at their
  centres, so the longest route between two repositories stays as short as the
  existing links allow. Evidence and settlement work grow with that route.

- say that commit.verify leaves the records uncompared ([274f8a2](https://github.com/yohimik/dispat/commit/274f8a2f7e2160e0bfa3357282346a3b5000c236)) (by yohimik, Claude Opus 5)

- document the release record comparison and the create-only tag push ([228c57d](https://github.com/yohimik/dispat/commit/228c57d6b3dd429ad2c7f260964ab22a79d4db30)) (by yohimik, Claude Opus 5)
  The lock page gains the step it was missing: the remote's release tags are
  read under the lock and compared with the checkout's, so a clone that is
  level with the branch and missing a record is refused rather than planning
  that version again. E196 and E191 gain that second condition with the fetch
  that resolves it, the CI pages say a checkout made without tags is refused
  and how to bring them, and the recovery page stops explaining the old force
  push. What commit.force means is restated where it is described: permission
  not to fail on a ref that is already there, never permission to replace a
  published record, with the remote's answer stated in full beside it.

- keep the single-package example sections whole ([e7bc2bd](https://github.com/yohimik/dispat/commit/e7bc2bda61cb6b917ff3a9a166ebed17f148b144)) (by yohimik, Claude Opus 5)
  The repository-as-the-package section landed inside the subfolder layout it
  follows, splitting that section from its own example.

- say what a repository rooted package is in a fleet ([b969420](https://github.com/yohimik/dispat/commit/b9694203178d141e2bab7315b13e04fbb25a81ef)) (by yohimik, Claude Opus 5)

- document the repository root as a space and a package folder ([5f2b7ec](https://github.com/yohimik/dispat/commit/5f2b7ece12ed2137a5511eca129c45f2fe00b224)) (by yohimik, Claude Opus 5)
  A space may be rooted at the repository, and a standalone entry may name it
  too, so the pages that said a package path cannot be "." now describe what
  such a package owns and the two settings its folder cannot honour.

- say that no axis excuses falling behind the shared part ([b2b5b14](https://github.com/yohimik/dispat/commit/b2b5b14fceb8f553c6099106c0d294da8a30e3d7)) (by yohimik, Claude Opus 5)

- document a versioning group's counter and channel axes ([e1b83ab](https://github.com/yohimik/dispat/commit/e1b83ab6e4235ae18e5992c2fb20f05345385c84)) (by yohimik)
  Shared versions explained the depth and said nothing about the other two
  parts of a group's rule, so the page's statements about a train ("later work
  takes all of them to beta.1", "a graduation on any one member ends the train
  for all") read as the only behaviour there is rather than as what a shared
  counter and a shared channel do. A new section works through each setting
  with the retry and the graduation it changes, and the two safety rules a ride
  always obeys.

  Space options gains the object form, the axis table and the combination that
  is refused. The architecture note rewrites the engagement rule around "a
  shared part moves" and adds the member target floor, the resting-channel rule
  and alignment under an independent counter. The `none` bullet names
  autoreplacer beside auto-versioning and `autowriter --set-local`, which now
  leave a never-released provider's declaration alone as well.

- admit settlement heads and tighten fleet cost bounds ([a7b35ab](https://github.com/yohimik/dispat/commit/a7b35abcbbabca01fef68fbc22418f9099460f64)) (by yohimik, Claude Fable 5.1)
  A settlement moves heads before the revalidation point of §27.2, the
  consumer's own included, and §27.2 admitted only a native record step, so a
  literal reading refused every settled consumer with E330. The exact
  revision a settlement wrote is now an admitted transition, which is what the
  engine already does; vector 28 of §27.12 and the docs page say so.

  The cost model is corrected where it was loose or silent. The publication
  input closure is one condensation and one bitset union per edge, not one
  traversal per repository. A fresh window is the meet of two single-boundary
  windows, so reachability classes count distinct boundary commits and never
  (stable, fresh) pairs, and a window is keyed by the repository it ranges over
  and not by the owner of the package reading it (vector 29). The linked peer
  topology gains the rows it never had: link evidence and settlement, with a
  star bounding every settlement at two commits.

  No release plan changes.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.4): 1.11.0-rc.3 -> 1.11.0-rc.4

### Authors

- yohimik
- Claude Opus 5.5


## packages/docs/v1.11.0-rc.3 (2026-09-20)

### Fixes

- say that a versioning none provider is never picked up ([d282cfc](https://github.com/yohimik/dispat/commit/d282cfc4553dcbcf1d65c6d6a4d06e54406053f8)) (by yohimik, Claude Fable 5.1)

- remove delayed label ([4811866](https://github.com/yohimik/dispat/commit/481186681cf2f055d902d21c33766253b43641f8)) (by yohimik)

- describe the single announce command and the postPublish outputs ([8a956d7](https://github.com/yohimik/dispat/commit/8a956d7196bae8b4e4cef5a78c26ece156c93601)) (by yohimik, Claude Fable 5.1)

- explain what a space is and where the name comes from ([c45f7eb](https://github.com/yohimik/dispat/commit/c45f7ebd1832bfc4e69f3ade551ae799b1ed5ab6)) (by yohimik, Claude Fable 5.1)

- describe the script-free announcement flow ([9b4cf64](https://github.com/yohimik/dispat/commit/9b4cf6485e1effb1cd7d99b0cf29de4273b37b04)) (by yohimik, Claude Fable 5.1)
  Document the dispat if chain, the hand-written release candidate, the
  generated stable notes, caption limits, ANNOUNCE and replays.

- document channel configurations, notes and links ([13cf8af](https://github.com/yohimik/dispat/commit/13cf8afb6becf678fc4ef7de06d84115c0ffe3ef)) (by yohimik, Claude Fable 5.1)
  Describe the per-channel crier configurations, the shared cross-posting, and
  how RC notes and links are duplicated in the description and the picture.

- explain topology selection and linked release ownership ([35664e1](https://github.com/yohimik/dispat/commit/35664e1685e703c347233421f9faefdba8b1622a)) (by yohimik)
  Update configuration and command references, examples and RC announcements.

- explain polyrepo design choices and announcement channels ([de8b1f9](https://github.com/yohimik/dispat/commit/de8b1f98785fb5f9cdb030b5cf3ce271d8b6bcf4)) (by yohimik)
  Explain submodule links, choreography execution and cancellation, and the
  single CLI approach for scanner and writer. Document channel-specific
  announcements and preserve historical preview links.

- document parser imports and Go naming conventions ([2f591b0](https://github.com/yohimik/dispat/commit/2f591b0139339d13f20c4718056d14be6e0dea98)) (by yohimik)
  Clarify Is and Are predicates, New and new constructors, and conversion
  methods named after their target type.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.3): 1.11.0-rc.0 -> 1.11.0-rc.3
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.3): 1.11.0-rc.0 -> 1.11.0-rc.3
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.3): 1.11.0-rc.0 -> 1.11.0-rc.3

### Authors

- yohimik
- Claude Fable 5.1


## packages/docs/v1.11.0-rc.0 (2026-09-15)

### Fixes

- clarify polyrepository configuration and release behavior ([88cf2ca](https://github.com/yohimik/dispat/commit/88cf2cae8b0355be0f5e185fc450f0c1949e4502)) (by yohimik, Codex (gpt-5.6-sol))
  Document owner-local folder inputs and parser diagnostics, direct channel
  precedence, and cancellation of hooks during durable release recording.

- document composed repository releases ([7e38ae1](https://github.com/yohimik/dispat/commit/7e38ae131734159acb7011a835219f765c46a983)) (by yohimik, Codex (gpt-5.6-sol))
  Describe central and imported configuration, external edges, source ownership,
  locks, exact pin handoff, diagnostics and partial publication recovery.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.11.0-rc.0): 1.10.0 -> 1.11.0-rc.0
- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.11.0-rc.0): 1.10.3 -> 1.11.0-rc.0
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.11.0-rc.0): 1.10.0 -> 1.11.0-rc.0

### Authors

- yohimik
- Codex (gpt-5.6-sol)


## packages/docs/v1.10.14 (2026-09-13)

### Fixes

- explain root changelog paths and release commit inclusion ([cc66610](https://github.com/yohimik/dispat/commit/cc666103070be3d51425a1a49825163a9ff4556a)) (by yohimik, Codex (gpt-6-astra))
  Keep the CLI example and current/1.10 solo and record references aligned.
  Distinguish package-relative changelog paths from repository-relative
  commit includes.

- explain single-root npm release configuration ([3f7174d](https://github.com/yohimik/dispat/commit/3f7174dc71fcb32bd5146ccc4d79bf729c0c3fd9)) (by yohimik, Codex (gpt-6-astra))
  Add the existing-runtime recipe and synchronize current and 1.10 docs.
  Explain version-stage scheduling, versioning from 0.0.0, explicit initial
  release versions, root-file scopes and recovery for parent manifest changes.

### Dependencies

- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.10.3): 1.10.2 -> 1.10.3

### Authors

- yohimik
- Codex (gpt-6-astra)


## packages/docs/v1.10.13 (2026-09-13)

### Fixes

- document same-name npm patch recovery ([4d597ec](https://github.com/yohimik/dispat/commit/4d597ec4d0a638f0ef0a39beef619144bfaf7a03)) (by yohimik)
  Publish and verify the next patch before removing only the previous version.
  Update current and 1.10 recovery guidance with policy and consumer constraints.

### Authors

- yohimik


## packages/docs/v1.10.12 (2026-09-12)

### Fixes

- streamline docs and build checks ([87d7085](https://github.com/yohimik/dispat/commit/87d70851a2fc1ebbd8742960fb2d1a4d2b90f151)) (by yohimik)

- drop verification ([9e7b320](https://github.com/yohimik/dispat/commit/9e7b32009bb048e5a53f75e0dcf454a719bcd1cd)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.10.11 (2026-09-11)

### Fixes

- clarify npm installation and recovery ([8dc9f82](https://github.com/yohimik/dispat/commit/8dc9f82d7a11d3aa8078d809792c3ddfd30693fb)) (by yohimik, Codex (gpt-5.6-sol))
  Keep README and current and 1.10 documentation aligned with script approvals
  and global repair. Explain saga recovery and link the agent work guide.

### Dependencies

- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.10.2): 1.10.1 -> 1.10.2

### Authors

- yohimik
- Codex (gpt-5.6-sol)


## packages/docs/v1.10.10 (2026-09-11)

### Fixes

- document @dispat/bin installation and recovery ([40c8500](https://github.com/yohimik/dispat/commit/40c850094c95c5447827bd10213cb373a1f78d1c)) (by yohimik, Codex (gpt-6-astra))
  Update npm installation and repair examples in current and 1.10 documentation.
  Distinguish metadata propagation from the package removal waiting period.

- document npm installation and recovery ([f56f86e](https://github.com/yohimik/dispat/commit/f56f86e056e6cb5895b33618d3a1e37d29700cba)) (by yohimik)
  Explain installation and recovery after an unrecorded npm publication in
  current and 1.10 documentation.

- document npm installation ([a2895ab](https://github.com/yohimik/dispat/commit/a2895ab364abbe93bb52fd7c0cbe57ef917b36bd)) (by yohimik)
  Explain npm installation, verified native downloads, script approval,
  repair, and npm-managed updates in current and 1.10 documentation.

### Dependencies

- [cli](https://github.com/yohimik/dispat/releases/tag/packages/cli/v1.10.0): 0.0.0 -> 1.10.0

### Authors

- yohimik
- Codex (gpt-6-astra)


## packages/docs/v1.10.9 (2026-09-11)

### Fixes

- distribute the CLI through npm ([597e106](https://github.com/yohimik/dispat/commit/597e1064a2651f93132e678f4f4ed33c1d5bfc13)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.10.8 (2026-09-11)

### Fixes

- add landing page download counter ([04f1bb4](https://github.com/yohimik/dispat/commit/04f1bb4648b7a9bbab304e5952374b7bb051c572)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.10.7 (2026-09-10)

### Fixes

- verify public ecosystem examples and generalize package growth ([4b9aefd](https://github.com/yohimik/dispat/commit/4b9aefd95155865c630c44752586eda1579034d8)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.10.6 (2026-09-10)

### Fixes

- share Android native library checks across game engines ([9a48f92](https://github.com/yohimik/dispat/commit/9a48f929deb4ad0cf1601443822d7241c302dad9)) (by yohimik)
  Link engine integrations to the shared packaged-library alignment check.
  Keep the verified FMOD wrapper finding separate from claims about other
  engines, and update the current and 1.10 documentation together.

### Authors

- yohimik


## packages/docs/v1.10.5 (2026-09-10)

### Fixes

- clarify verified release recovery and metadata checks ([65566d9](https://github.com/yohimik/dispat/commit/65566d927ba0e048c07baa5c65275cfab5add17f)) (by yohimik)
  Explain pending destination recovery, independent tag verification, and
  Changesets publication gating with linked reproductions and CI evidence.
  Distinguish reused successful jobs from repeated execution, and record
  the corrected Apple framework metadata case in the 1.10 documentation.

### Authors

- yohimik


## packages/docs/v1.10.4 (2026-09-10)

### Fixes

- strengthen release integration checks ([fb422ca](https://github.com/yohimik/dispat/commit/fb422ca45b15247e03f32dec71dad27e33921ca6)) (by yohimik)
  Document native wrapper validation, minimum engine compatibility, host and
  plugin checks, immutable download inputs, and downstream patch evidence.
  Add a short integration checklist with references to the agent guide.

### Authors

- yohimik


## packages/docs/v1.10.3 (2026-09-10)

### Fixes

- add consumer checks from verified release failures ([d9b34b6](https://github.com/yohimik/dispat/commit/d9b34b64989fd992479b81ecb5c3a2598a98c905)) (by yohimik)
  Document release-plan completeness, publisher trust across maintained lines,
  published POM/AAR dependencies, crate contents, vendored fixes and bounded
  queue regressions. Link reproducible upstream evidence and distinguish
  consumer failures from planned publication ordering.

  Update the current examples and the served 1.10 snapshot together. Preserve
  native publisher constraints and distinguish implemented release recovery
  from CCME 3 explicit rollback requirements.

### Authors

- yohimik


## packages/docs/v1.10.2 (2026-09-10)

### Fixes

- document release integration across all 21 ecosystems ([a67d844](https://github.com/yohimik/dispat/commit/a67d8441757d027db67ec2bd082e5d1e2cc069e8)) (by yohimik)
  Add verified release and registry findings with practical integration checks
  for native packages, mobile and game engines, Docker chains and Aqua pins.
  Explain single-package recovery, Changesets authoring and pending-record
  corrections without rebasing shared history. Cover complete skill trees,
  versioned specifications and TeX documentation as release artifacts.

  Update the current examples and the served 1.10 snapshot together, preserving
  native publishers, deliberate version policies and documented recovery limits.

### Authors

- yohimik


## packages/docs/v1.10.1 (2026-09-09)

### Fixes

- lowercase dispat branding ([bb4fe1f](https://github.com/yohimik/dispat/commit/bb4fe1fe36b6f813a25f2a87fd48cc2326148b20)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.10.0 (2026-09-09)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.10.0): 1.9.0 -> 1.10.0
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.10.0): 1.9.0 -> 1.10.0


## packages/docs/v1.9.0 (2026-09-09)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.9.0): 1.8.2 -> 1.9.0
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.9.0): 1.8.2 -> 1.9.0


## packages/docs/v1.8.7 (2026-09-07)

### Fixes

- credit CLI and database influences ([8db82c6](https://github.com/yohimik/dispat/commit/8db82c612c59fd7849ecc6895c941aabd2658456)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.8.6 (2026-09-06)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.8.2): 1.8.1 -> 1.8.2
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.8.2): 1.8.1 -> 1.8.2


## packages/docs/v1.8.5 (2026-09-06)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.8.1): 1.8.0 -> 1.8.1
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.8.1): 1.8.0 -> 1.8.1


## packages/docs/v1.8.4 (2026-09-05)

### Fixes

- restore mobile navigation ([ab05286](https://github.com/yohimik/dispat/commit/ab05286210c277207f6f6671a8ec511f483bdd60)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.8.3 (2026-09-05)

### Fixes

- quiet scene loading ([2ee1d10](https://github.com/yohimik/dispat/commit/2ee1d10680769997510ab451b96b685e7a8ef0e7)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.8.2 (2026-09-05)

### Fixes

- stabilize captions and page flow ([d3235f0](https://github.com/yohimik/dispat/commit/d3235f000ee83df92a29df9a6e6325fb916ec6cc)) (by yohimik)

- refine demos and navigation ([33f88c1](https://github.com/yohimik/dispat/commit/33f88c12de7c5cdd2de67d1440ddc438c038cd84)) (by yohimik)

- remove hero logo row ([0a34d3b](https://github.com/yohimik/dispat/commit/0a34d3baf94b797023d1b2d0c0b52530ee19bee3)) (by yohimik)

- align demos and mobile menus ([2c71b52](https://github.com/yohimik/dispat/commit/2c71b520b46552e8df1bb7ccaf8ab52b7593c483)) (by yohimik)

- keep progress heading clear ([45a1fd6](https://github.com/yohimik/dispat/commit/45a1fd680de782869f52ed4441ba163ab2296076)) (by yohimik)

- fit silent mobile demos ([f770220](https://github.com/yohimik/dispat/commit/f770220f5746ce3322c93f9de37bee1ed1f12568)) (by yohimik)

- keep terminal rows intact ([7d3e018](https://github.com/yohimik/dispat/commit/7d3e018df77fe88c1685953267877f6cfbdc0578)) (by yohimik)

- clarify live demo stories ([984e461](https://github.com/yohimik/dispat/commit/984e461d5b5b2ec344ff018e6b22a65eadd79b49)) (by yohimik)

- unify sidebar categories ([0e5482f](https://github.com/yohimik/dispat/commit/0e5482f3ff87afd9d76a8d06a5f9c898246fa556)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.8.1 (2026-09-05)

### Fixes

- preserve versioned evidence ([c89a2b0](https://github.com/yohimik/dispat/commit/c89a2b0b484cbb38fcf29c583b613681a98cb6ba)) (by yohimik)

- stabilize landing demos ([d45d331](https://github.com/yohimik/dispat/commit/d45d331257cf85931765901a99d483a7cffa1d26)) (by yohimik)

### Authors

- yohimik


## packages/docs/v1.8.0 (2026-09-05)

### Features

- refresh guides and live demos ([3419488](https://github.com/yohimik/dispat/commit/3419488c1ef374518858386ee94e8060bd354b83)) (by yohimik)

### Fixes

- include live demo build inputs ([1efa6a4](https://github.com/yohimik/dispat/commit/1efa6a404dab623178cfab0668d2a4a48a67ef4b)) (by yohimik)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.8.0): 1.7.2 -> 1.8.0
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.8.0): 1.7.2 -> 1.8.0

### Authors

- yohimik


## packages/docs/v1.7.3 (2026-09-04)

### Fixes

- the description names the saga polyglot release tool ([d9d906b](https://github.com/yohimik/dispat/commit/d9d906be9b1d3941f1d3555014ca9bf01a7cfb86)) (by yohimik)
  The one-line description is the repository's everywhere it is said: the
  README, the site's tagline, title and metadata, the web manifest, the
  announcement card and its captions, and the CLI's README. The landing
  page names the saga pattern as the run's core and the distributed-systems
  patterns beside it (forward recovery, the tag store as ledger, idempotent
  reruns with exactly-once delivery, compare-and-swap mutual exclusion,
  topological ordering), says which repository shapes it releases, and
  carries the keywords and structured data for monorepo and polyrepo
  searches. The comparison page's experiments section describes the
  harness as it runs now.

  Beside it: the tools module is covered to 98.8% (the verbs, the runners
  and the error arms, behind small writer seams), the twelve experiment
  cells are enumerated once by a `cells` script that both the release
  sweep and the workflow matrix read, and the docs build guard also
  requires every frozen version's sidebar to list the measured pages.

### Authors

- yohimik


## packages/docs/v1.7.2 (2026-09-03)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.7.2): 1.7.1 -> 1.7.2
- [dispat-alpine](https://github.com/yohimik/dispat/releases/tag/docker/dispat-alpine/v1.7.2): 1.7.1 -> 1.7.2


## packages/docs/v1.7.1 (2026-09-02)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.7.1): 1.7.0 -> 1.7.1


## packages/docs/v1.7.0 (2026-09-02)

### Features

- install the conventional asset ([18460f9](https://github.com/yohimik/dispat/commit/18460f9e575d2d5ef61bbee34621fb29fde02470)) (by yohimik, Claude Fable 5)
  A release carrying more than one file was refused unless --asset named
  one, which made the flag mandatory for almost every real repository,
  dispat's own included: its releases carry six binaries and a checksum
  file.

  Without --asset dispat now looks for the name most projects publish
  under, the repository's own name and the platform, with the extension
  selfupdate.AssetName appends on Windows. The name is matched exactly and
  never as a glob, so a bare invocation installs what the release decided
  rather than whichever near-miss sorted first, and a release that follows
  no convention is refused as before, with the name that was tried added
  to the listing so the reader knows what to answer.

  The single-asset shortcut and every explicit --asset path are unchanged.

### Fixes

- finish a conflicted release ([5b8da48](https://github.com/yohimik/dispat/commit/5b8da4826aa2eb6c4a24d89e4bd328b9b24751f3)) (by yohimik, Claude Fable 5)
  A recovery whose merge conflicted aborted and failed the run, which
  leaves a release that has already published with its commit and tags
  nowhere but the local clone. It completes instead.

  This release's side wins every conflicting file, because that is the
  tree the tag names and taking the other side would publish content the
  release never saw; everything the arriving commits changed that did not
  conflict is in the merge as it is on the clean path. Their side is
  pushed to a branch of its own, release-conflicts/ followed by what the
  leg released and a UTC timestamp, plain and never forced, so the work is
  kept rather than dropped. Both records name the conflicting files and
  that branch: the GitHub body through a note block, the changelog through
  the merge commit, since the release commit is tagged and must not be
  amended. W243 says the same thing in the log, and the run exits 0.

  The tag invariant is untouched, and the republish guard and the bounded
  retry cover this path's pushes too. E224 is now only for the recovery
  machinery failing: the quarantine branch refused, the settled merge
  uncommittable, or a merge that stopped for something other than content.

  The e2e walk gains the two cycles this is about, and the key-features
  walk keeps the private install; both are what the release build runs
  against the bytes it exports.

- keep a released tag from moving ([96cdb2b](https://github.com/yohimik/dispat/commit/96cdb2b720309d6ca8173252e0fa5501e1b87707)) (by yohimik, Claude Fable 5)
  Four ways the mid-release recovery was wrong.

  It re-pushed with commit.force, which defaults on, so a checkout stale
  enough to have re-planned an already published version would force-move
  that published tag: the push it recovers from never reached a tag ref,
  so nothing stood between the two. The remote's tags are now read first
  and the run stops, naming the tag. Aliases stay movable, because moving
  them is what every release does.

  It fired on "[rejected]" alone, and the simultaneous-push race prints
  "[remote rejected]", so the phrase it was meant to recognise was
  unreachable. The gate now matches both, and every git invocation asks
  for the C locale so a translated checkout cannot defeat the match. The
  sentinel also stopped leading the message: git's own words are what a
  reader of a failed release needs first.

  The merge was refused outright by a repository configured merge.ff=only,
  and the abort that followed failed too. It is now made with --no-ff,
  which also pins the first-parent shape the recovery documents.

  It gave up if a commit landed between its own pull and its own push,
  which is the very surprise it exists to absorb. It now goes round up to
  three times, capturing the release commit once so the tag it names never
  moves whichever round lands.

- record the release commit ([d3299f9](https://github.com/yohimik/dispat/commit/d3299f9673ba568a68fcf7f857507a43a46a70b1)) (by yohimik, Claude Fable 5)
  The GitHub release is created after the push, and after a mid-release
  recovery HEAD is the merge by then, so the "commit" line in its body and
  its target_commitish named the merge rather than the release the record
  is about.

  The recovery already reads the release commit before merging, since the
  merge message names it. It now hands that back, and the finalize phase
  prefers it over HEAD when stamping the releasers. A run with no recovery
  sets nothing and reads HEAD exactly as before.

- read past a package's own alias ([4edbab5](https://github.com/yohimik/dispat/commit/4edbab5dca43d159b45fe05d297c1c7cb55c0804)) (by yohimik, Claude Fable 5)
  A single-package repository releasing as "v1.4.2" could not declare the
  "v1" a GitHub composite is consumed through: the load-time check refused
  any alias whose name matched a package's tagFormat, and "v1" matches
  "v{version}" on the prefix alone. The refusal existed because the
  baseline reader would take the alias for the newest release tag and read
  no version out of it, leaving the package looking unreleased.

  Both halves now ask what a name can be read back as rather than what it
  looks like. The check refuses an alias only when it parses as a release
  tag, so "v1.4.2" beside "v{version}" stays refused and "v1" becomes
  legal. The tag listing drops a name that carries no version when one of
  the package's own alias formats could have written it, which is precise
  enough to leave a mistyped release tag like "v1.0.0.0" in place, where
  the initials fallback still measures the window from it.

  Recognising an alias is a matcher rather than a prefix test, so {major},
  {minor} and {patch} capture one number and stop at a separator. Both
  readers of a baseline go through the same filter: the planner and the
  compute command's manifest baselines.

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.7.0): 1.6.0 -> 1.7.0

### Authors

- yohimik
- Claude Fable 5


## packages/docs/v1.6.0 (2026-08-31)

### Dependencies

- [dispat](https://github.com/yohimik/dispat/releases/tag/services/dispat/v1.6.0): 1.5.0 -> 1.6.0


## packages/docs/v1.5.0 (2026-08-31)

No changes.


## packages/docs/v1.4.0 (2026-08-30)

### Features

- the download command has a page
The command page covers naming a repository, choosing the file and the
destination, the pipe for an asset that is not a binary, the idempotence
gate, the tag prefix, and the rollback. The CI guide gains the section
it belongs in, since a runner that already has dispat needs no second
downloader, and the self-update guide points at the other half of the
same engine. Mirrored into version-1.3, which is what the site serves.

The roadmap entry that described this as future work now describes what
is left of it: the declarative half, where a configuration lists the
tools a stage needs.

### Fixes

- the download variables reach the canonical listings
DISPAT_BIN_DIR joins the switches dotenv.md names as the variables
dispat reads for itself, and the environment reference points at the
two variables the pipe hands its command, so the page that promises
every DISPAT_* variable keeps that promise.

### Dependencies

- dispat: 1.3.1 -> 1.4.0

## packages/docs/v1.3.2 (2026-08-28)

### Dependencies

- dispat: 1.3.0 -> 1.3.1

## packages/docs/v1.3.1 (2026-08-28)

### Fixes

- the footer columns wrap through a grid
The flex row either held every column or crushed them, and wrapping under
space-between flung a partial row to the edges. The auto-fit grid degrades
from three columns through two to a single stack, every column keeping the
same measure as its neighbours at every step; infima's row margins and col
padding are neutralised since the grid gap owns the spacing now.
- the projects grid is sized by its content
The section reused the two-column features grid, so the single project the
README lists today rendered beside an empty half. auto-fit lets one card
take the row and packs future additions into columns on their own.

## packages/docs/v1.3.0 (2026-08-28)

### Dependencies

- dispat: 1.2.0 -> 1.3.0

## packages/docs/v1.2.0 (2026-08-27)

### Dependencies

- dispat: 1.1.1 -> 1.2.0

## packages/docs/v1.1.10 (2026-08-26)

### Dependencies

- dispat: 1.1.0 -> 1.1.1

## packages/docs/v1.1.9 (2026-08-26)

### Fixes

- logo transparency


## packages/docs/v1.1.8 (2026-08-26)

### Fixes

- color scheme


## packages/docs/v1.1.7 (2026-08-26)

### Fixes

- logo colors


## packages/docs/v1.1.6 (2026-08-26)

### Fixes

- match logo


## packages/docs/v1.1.5 (2026-08-25)

### Dependencies

- infra: 0.0.0 -> 0.0.1

## packages/docs/v1.1.4 (2026-08-25)

### Fixes

- minified styles


## packages/docs/v1.1.3 (2026-08-25)

### Fixes

- slides added on landing page


## packages/docs/v1.1.2 (2026-08-24)

### Fixes

- embed the demo animations


## packages/docs/v1.1.1 (2026-08-24)

### Fixes

- improve readability


## packages/docs/v1.1.0 (2026-08-20)

### Dependencies

- dispat: 1.0.2 -> 1.1.0

## packages/docs/v1.0.12 (2026-08-20)

### Fixes

- a control repository for many repositories
The pattern that gets the graph back without merging anyone's code: one
small repository holding every configuration, linking the product
repositories in as git submodules. A pointer bump is a commit touching one
path, so dispat reads it as a change to that package and the fleet plans,
orders and propagates as a single monorepo, while nobody in the linked
repositories touches a dispat file.

Both layouts get a section: a wrapper folder, where the changelog lands
somewhere the release commit can stage it, and the submodule mounted as the
package, where it does not. Both build models too, building in the control
repository and triggering each repository's own pipeline. Plus the sync
script that turns upstream subjects into --- separated units, the parser
settings that implies, the cross-repository edges compute derives on its
own, and what to watch for.

Every transcript is a real run against throwaway fleets built for it.

monorepo.md and the FAQ point at it, since the first says outright that
dispat cannot span repositories.

## packages/docs/v1.0.11 (2026-08-19)

### Fixes

- wire game engines


### Dependencies

- dispat: 1.0.1 -> 1.0.2

## packages/docs/v1.0.10 (2026-08-19)

### Dependencies

- dispat: 1.0.0 -> 1.0.1

## packages/docs/v1.0.9 (2026-08-18)

### Fixes

- one repository or many, and a tidier examples index
A page for the decision itself: what a monorepo and a repository each
actually cost, which of those costs dispat removes (ordering, per-package
cadence, CI that scales with the diff), where it does not help (there is no
graph across repositories), and how to move either direction without losing
published versions.

The examples index loses its duplicated "start here" table for a two-line
reading path, and the five repository-shaping pages become a group of their
own in both sidebars instead of sitting loose after the ecosystems.

## packages/docs/v1.0.8 (2026-08-18)

### Fixes

- what dispat buys a game project as it grows
The game example now opens with the case for adopting it: one version
number across the engine file, the tag, the Steam build and the itch
upload; changelogs and announcements written from the commits; a patch
that takes the same path as a release. Ends on the reason a single game
binary is worth setting up this way, which is that it does not stay a
single binary once a landing page, an SDK and a server arrive.

The examples index carries the same point in its lead.

## packages/docs/v1.0.7 (2026-08-18)

### Fixes

- examples per ecosystem, game stores and other CI providers
Seventeen worked examples: one per manifest ecosystem, so all 23 formats
the scanner and writer cover are demonstrated somewhere; a game repository
that starts as one package and grows; Steam and itch.io publishing; and the
release job on GitLab CI, CircleCI, Jenkins, Buildkite and Azure Pipelines.

Corrects three pages that still said manifest rewriting only covered
package.json, go.mod and requirements*.txt, and three writer transcripts
that printed "replace" and "patch" where the CLI prints "link".

## packages/docs/v1.0.6 (2026-08-17)

### Fixes

- why one more monorepo tool update


## packages/docs/v1.0.5 (2026-08-17)

### Fixes

- title updated


## packages/docs/v1.0.4 (2026-08-16)

### Fixes

- the faq reaches the 1.0 line


## packages/docs/v1.0.3 (2026-08-16)

### Fixes

- the questions the first users actually ask


## packages/docs/v1.0.2 (2026-08-16)

### Fixes

- projects using dispat carry the first stable run's numbers


## packages/docs/v1.0.1 (2026-08-16)

### Fixes

- announce the stable release


## packages/docs/v1.0.0 (2026-08-16)

### Breaking Changes

- commit to the 1.0 interfaces

- restore the 1.0 rc train


### Features

- the documentation covers the stable surface

- finalize the workspace for 1.0.0

- anchor the palette on dark pine

- the documentation site, versioned and deployed by dispat

- read projects using dispat onto the landing page

- exit 3 when --require-release finds nothing to release

- split the docs and api sidebars

- muted pine palette

- build the landing page from both READMEs

- read the README and the test report into the site

- array of scripts, require release

- forward arguments after -- to run and exec scripts

- trace and debug logging for git, config and the plan

- show the tests and coverage badges on the landing page

- list ccme beside the manifest libraries instead of in the footer

- document the standalone manifest scanner and writer on the landing page


### Fixes

- exercise a caret that reaches nobody

- exercise a partial-mode member release mid-train

- exercise the release pipeline across every package

- nested dependencies update againx2

- nested dependencies update again

- nested dependencies update

- dependencies update

- the diagnostic registry names the step alignment codes

- the tile color joins the pine palette

- wrap long inline code instead of overflowing a phone

- span the last feature card only on an odd count

- let the footer columns wrap on mobile

- pin the pwa reload popup theme alias

- keep the install blocks inside a phone's viewport

- keep the landing page inside a phone's viewport

- sync manifests and changelogs for every updated provider

- 1.0.0 release blockers

- centre the landing page text

- give the commit parser its own row in the libraries grid

- close the prerelease-train code fence in concepts

- serve a landing page at the site root instead of a 404


### Dependencies

- dispat: 1.0.0-rc.19 -> 1.0.0

## packages/docs/v1.0.0-rc.19 (2026-08-16)

### Features

- the documentation covers the stable surface


### Dependencies

- dispat: 1.0.0-rc.18 -> 1.0.0-rc.19

## packages/docs/v1.0.0-rc.18 (2026-08-16)

### Fixes

- exercise a caret that reaches nobody


### Dependencies

- dispat: 1.0.0-rc.17 -> 1.0.0-rc.18

## packages/docs/v1.0.0-rc.17 (2026-08-16)

### Dependencies

- dispat: 1.0.0-rc.16 -> 1.0.0-rc.17

## packages/docs/v1.0.0-rc.16 (2026-08-16)

### Dependencies

- dispat: 1.0.0-rc.15 -> 1.0.0-rc.16

## packages/docs/v1.0.0-rc.15 (2026-08-16)

### Dependencies

- dispat: 1.0.0-rc.14 -> 1.0.0-rc.15

## packages/docs/v1.0.0-rc.14 (2026-08-16)

### Fixes

- exercise a partial-mode member release mid-train


### Dependencies

- dispat: 1.0.0-rc.13 -> 1.0.0-rc.14

## packages/docs/v1.0.0-rc.13 (2026-08-16)

### Dependencies

- dispat: 1.0.0-rc.12 -> 1.0.0-rc.13

## packages/docs/v1.0.0-rc.12 (2026-08-16)

### Fixes

- exercise the release pipeline across every package


### Dependencies

- dispat: 1.0.0-rc.11 -> 1.0.0-rc.12

## packages/docs/v1.0.0-rc.11 (2026-08-16)

### Dependencies

- dispat: 1.0.0-rc.10 -> 1.0.0-rc.11

## packages/docs/v1.0.0-rc.10 (2026-08-16)

### Dependencies

- dispat: 1.0.0-rc.9 -> 1.0.0-rc.10

## packages/docs/v1.0.0-rc.9 (2026-08-16)

### Fixes

- nested dependencies update againx2


### Dependencies

- dispat: 1.0.0-rc.8 -> 1.0.0-rc.9

## packages/docs/v1.0.0-rc.8 (2026-08-16)

### Dependencies

- dispat: 1.0.0-rc.7 -> 1.0.0-rc.8

## packages/docs/v1.0.0-rc.7 (2026-08-16)

### Dependencies

- ccme: 1.0.0-rc.4 -> 1.0.0-rc.5
- dispat: 1.0.0-rc.6 -> 1.0.0-rc.7

## packages/docs/v1.0.0-rc.6 (2026-08-16)

### Fixes

- nested dependencies update again

- nested dependencies update


### Dependencies

- dispat: 1.0.0-rc.5 -> 1.0.0-rc.6

## packages/docs/v1.0.0-rc.5 (2026-08-16)

### Fixes

- dependencies update


### Dependencies

- dispat: 1.0.0-rc.4 -> 1.0.0-rc.5

## packages/docs/v1.0.0-rc.4 (2026-08-16)

### Breaking Changes

- commit to the 1.0 interfaces


### Features

- anchor the palette on dark pine

- the documentation site, versioned and deployed by dispat


### Fixes

- the diagnostic registry names the step alignment codes

- the tile color joins the pine palette


### Dependencies

- dispat: 1.0.0-rc.3 -> 1.0.0-rc.4
