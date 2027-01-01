# Changelog

## services/dispat/v1.11.0-rc.23 (2027-01-01)

### Features

- support artifact names alongside output names ([2668f6f](https://github.com/yohimik/dispat/commit/2668f6fa10fe63a1d70c8ba5cf3f6f4966618680)) (by yohimik, GPT-6.2 Sol)
  Resolve configuration aliases together at each level and reject unequal
  declarations. Give script capture and downstream variables both names,
  keeping the same values, provenance, and inherited configuration.

### Fixes

- keep the juror's last claim poll after a late duty tick ([bb1cd50](https://github.com/yohimik/dispat/commit/bb1cd502b610dfc3fc7e6bac9bfac01b9f3ff5dd)) (by yohimik, Claude Opus 5.5)
  Duty ticks are an interval plus the sweep's work apart, so a tick
  skipped by the claim back-off just before the final interval could be
  followed by one after claim close. Always poll within two intervals of
  claim close, so a ticket that became claimable late is still claimed.

- load an empty space whose group names a package stage ([6249f79](https://github.com/yohimik/dispat/commit/6249f795d73f3da41b740e7942790e29897a632a)) (by yohimik, Claude Opus 5.5)
  A space with no package folders refused a group member that only a
  package layer would supply, while the plain flow form loads there.
  Drop that refusal. The space's own settings are still checked up
  front, and a package with no override still fails on the member.

- let run ignore package order for independent scripts ([1283cac](https://github.com/yohimik/dispat/commit/1283caca5b2d77f35a1b8dad34f6de63dab8a4fa)) (by yohimik, GPT-6)
  A script that needed no provider still had to wait for its providers and
  could be skipped on their failure. With --ignore-order, keep the full
  selection and source closure but give the sweep independent tasks. Pin
  the choice so interpretation and recovery derive the same graph.

- report a group placement at its declared key ([965c0d0](https://github.com/yohimik/dispat/commit/965c0d0220e65400d2f9a6a5ad4e519c82aeac5b)) (by yohimik, GPT-6)
  Trace rejected stage pairs back to their group entries. Show each
  declaration once per package while retaining the ordered pairs and
  any independent constraints written on the member stages.

- validate spaces that declare named stage groups ([fd78cf7](https://github.com/yohimik/dispat/commit/fd78cf71fdbeda6fb55ed9eba6c203447023a45f)) (by yohimik, GPT-6)
  Build the space before applying package overrides so an invalid publish
  policy surfaces even when every package overrides it. Only a missing
  group member waits for the package that can supply it. Report that
  member on the space itself when the space contains no packages.

- resolve stage group names in before and after ([cf1835c](https://github.com/yohimik/dispat/commit/cf1835cb60c2b5a547d0c0bb8ea3c13a17b0839d)) (by yohimik, GPT-6)
  A stage or group targeting another group used to fail with E230.
  Index surviving members before expanding either side of a placement.
  Keep the original declarations for other packages and config writes.
  The stage graph still checks self references, cycles and parallel pairs.

- expand named groups on each resolved package flow ([b984a8f](https://github.com/yohimik/dispat/commit/b984a8f50a300d00620088753dad4b7f5a943562)) (by yohimik, GPT-6)
  Group members can come from a package override. Resolve their presence
  after merging the flow, then add placements and unordered pairs to
  private stage specifications. Keep the ordinary graph diagnostics
  and check that both forms compile to the same commands and inputs.

- poll Git mining proposals within the admission window ([8fb6fd0](https://github.com/yohimik/dispat/commit/8fb6fd0bf5922434e7ea249bf6e4a46c4435bb86)) (by yohimik, GPT-6)
  Shorten Git-only polling waits near the deadline so the coordinator has another chance to fetch and weigh a timely proposal. Keep the original deadline and chain-backed cadence.

- call interrupted sweep products artifacts ([dc2c649](https://github.com/yohimik/dispat/commit/dc2c649dfe4a6ae2a3eefc8a4c4ac92c06ad118b)) (by yohimik, GPT-6.2 Sol)
  Use the canonical artifact term in the interrupted sweep admission
  diagnostic and its matching assertion.

- resolve artifact names in typed configuration ([5f0677d](https://github.com/yohimik/dispat/commit/5f0677d261d0d0ce904c3f7bd573d9098abafab3)) (by yohimik, GPT-6)
  Go callers could set buildArtifacts or runArtifacts and lose the value
  during discovery. Check both spellings when reading and writing JSON,
  keep the supplied keys and empty collections, and resolve each level
  before applying nearer overrides. Use the same roots for sweep lookup
  and for package and workspace checks.

- carry planned listings to free and pinned miners ([b2861e8](https://github.com/yohimik/dispat/commit/b2861e832c002ca867b6abd35c365b059f8726db)) (by yohimik, GPT-6.2 Sol)
  Capture package, workspace, notes and planned provider data once.
  Sign those entries in a separate offer family and use the same values
  for replicas, replay and local fallback. Keep bonded jobs on their
  current contract until the compatible jury path is enabled.

- refuse colliding fleet release tags before publication ([4178434](https://github.com/yohimik/dispat/commit/4178434bef9207b90adf6f9c95f778b5d5eb189c)) (by yohimik, GPT-6)
  Reject two selected packages that render the same release tag in one
  pushing repository. Each publication must have its own receipt before
  its record and dependents can proceed.

- balance local lifecycle capacity on cancellation ([ca7e325](https://github.com/yohimik/dispat/commit/ca7e325ecef911779e49085cb775b69dc9eb0b0c)) (by yohimik, GPT-6.2 Sol)
  Guard both physical capacity decrements on signed pre-effect
  cancellation with the condition used for the increment.

- reject invalid bonded seat locks ([17a4c82](https://github.com/yohimik/dispat/commit/17a4c82a29377486289eaf8497c770c060ba4a45)) (by yohimik, GPT-6.2 Sol)
  Return an explicit error when the seat lock is nil or non-positive
  before using it to claim a ticket.

- abort conflicting prepared release merges ([994e871](https://github.com/yohimik/dispat/commit/994e871a1d380b26728147cc3ac4f3cfaeee6b2a)) (by yohimik, GPT-6.2 Sol)
  Abort a conflicting merge on a detached cleanup context and return
  the original error. Keep the prepared release evidence available
  for another attempt from the same checkout.

- identify the cause of task finality errors ([b64850e](https://github.com/yohimik/dispat/commit/b64850ec220f9e54d52023acb9ee6167c0c5bb47)) (by yohimik, GPT-6.2 Sol)
  Log proof, recorder and causal sibling failures at their respective branches. Keep the persistence message for a failed write and preserve the original error and task identity.

- return choreography lifecycle failures ([1295368](https://github.com/yohimik/dispat/commit/129536869a4b8db412df26802ceac25e290d2201)) (by yohimik, GPT-6.2 Sol)
  Return the task lifecycle error from the compiled release executor
  so the app takes the unsettled closing path, skips postAll and
  exits nonzero.

- back off unresolved juror ticket polls ([5032911](https://github.com/yohimik/dispat/commit/50329117ea4442505070db3a533903a6ffa44bef)) (by yohimik, GPT-6.2 Sol)
  Preserve the first retry and poll repeatedly unresolved claim windows at a bounded interval. Keep the final claim interval available and continue serving existing seats and case progression.

- retry unresolved juror seat claims ([e004bfd](https://github.com/yohimik/dispat/commit/e004bfd279c3b54996d99e5ec1b93aadd95d19a4)) (by yohimik, GPT-6.2 Sol)
  Keep the round eligible for another tick when no ticket was seated
  and a claim outcome remains unresolved. Classify definite contract
  reverts separately from transport and preparation failures.

- warn on malformed exports discarded by syncLock ([c8d7a92](https://github.com/yohimik/dispat/commit/c8d7a928e3550c19e80a49d3dcab015e9ece7837)) (by yohimik, GPT-6.2 Sol)
  Standalone and closing syncLock discard the captured exports. Warn when
  an export line is malformed and continue to the next package. Keep script
  failures and output file errors fatal, and keep regular export validation.

- give standalone and closing syncLock output files ([df161a6](https://github.com/yohimik/dispat/commit/df161a6061dba2d18befceabf1b6627a3f3008f1)) (by yohimik, GPT-6)

- list releasing providers in prepared frames ([d8096bf](https://github.com/yohimik/dispat/commit/d8096bfd3f938c87204f1bcaa02270c231935509)) (by yohimik, GPT-6)

- preserve boot logger values in generic fields ([151b4a0](https://github.com/yohimik/dispat/commit/151b4a0c0119b0e7d954a5474db410e06476d81f)) (by yohimik, GPT-6.2 Sol)
  Keep the released zerolog interface encoding for generic config
  fields. Distinguish those fields at the bridge so ordinary kit fields
  retain their typed encoding. Check the exact JSON for bytes, a
  duration, a stringer and an error.

- move to the kit release candidates of 2026-12-29 ([8e2a040](https://github.com/yohimik/dispat/commit/8e2a040cfe711a80a1f9d8f40cd856648bdd87b3)) (by yohimik, GPT-6.2 Sol)
  Use the logger candidate with lower disabled-call allocation and
  the config candidate that formats key, file and reference errors
  without a cause. Keep the Go workspace and other module versions.

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.13): 1.11.0-rc.12 -> 1.11.0-rc.13
- [agent-guide](https://github.com/yohimik/dispat/releases/tag/specs/agent-guide/v1.11.0-rc.14): 1.11.0-rc.13 -> 1.11.0-rc.14

### Authors

- yohimik
- Claude Opus 5.5
- GPT-6


## services/dispat/v1.11.0-rc.22 (2026-12-29)

### Fixes

- keep the writer identity in claim-ahead logs ([0b9ffbd](https://github.com/yohimik/dispat/commit/0b9ffbd64c611fd065ccf9017454ecc4a3d0622c)) (by yohimik, GPT-6.2 Sol)
  Use the shared worker field for the remote node named by an
  admission, release or charge transfer. Keep the writer's node field
  unambiguous when JSON readers decode those events.

- pass provider updates to observing release stages ([0c823a5](https://github.com/yohimik/dispat/commit/0c823a5e0b3a8cc848c730298c199dd14dd583a3)) (by yohimik, GPT-6.2 Sol)
  Resolve live provider updates at admission before an observing stage
  runs. Its scripts and hooks receive the provider and dependency
  listings alongside their existing release environment.

- wait for running commands before claiming ahead ([69e4d65](https://github.com/yohimik/dispat/commit/69e4d65935712651799696b149d76ee2cbaa19c5)) (by yohimik, GPT-6.2 Sol)

- accept a chain block with a named backend for the marketplace ([8d7940a](https://github.com/yohimik/dispat/commit/8d7940a153fab4ec899709f069eede03fb3bb3f6)) (by yohimik, GPT-6.2 Sol)
  Reach the marketplace from mining through a chain-neutral port, with
  Sonic as its one backend, chosen where the application is composed.
  The project and miner configuration take `chain` with `backend: sonic`
  as another spelling of `sonic`; one role uses one spelling. Signed
  offers, journals and existing configurations keep their values.

- reject malformed run-on configuration before settings expansion ([22e0e5e](https://github.com/yohimik/dispat/commit/22e0e5e992d394560198b9c2c26bbe5437d1a90d)) (by yohimik, GPT-6 (Codex))
  Validate every authored runOn value before the settings decoder can merge
  spellings and remove empty objects. Route linked peer policy errors through
  the ordinary repair findings while retaining strict composition errors.

- accept the first node's run-on setting ([780134b](https://github.com/yohimik/dispat/commit/780134bdb41db569e3fe3b226c7259f275ba83b3)) (by yohimik, GPT-6 (Codex))
  Keep omission distinct from false and show the configured preference
  in status. Validate the boolean at the entry and reject it on a linked
  peer or package policy.

- clarify miner case refusal and recovery in help ([007da5e](https://github.com/yohimik/dispat/commit/007da5ea5f8cca1e648bed9c90dc27d3173cd576)) (by yohimik, GPT-6)

- preserve Sonic spending scope across fee bumps ([6eb3006](https://github.com/yohimik/dispat/commit/6eb30065843a3d05aed173860514c0d6ecda06dd)) (by yohimik, GPT-6.2-Sol)
  Keep each pending candidate's original budget and caps across restarts.
  Charge fee replacements to that budget and recover legacy reservations
  by transaction hash.

- retire unused reveal histories only on closed jobs ([1428b83](https://github.com/yohimik/dispat/commit/1428b83290265d5a99f72c4c55dca7a9d20bf4bd)) (by yohimik, GPT-6)
  A job can close without a winning commitment. Retain the alternatives
  while the assignment is unknown, the signer has signed work pending
  or a silenced job could still need a challenge. Check the terminal
  case before removing an unused history.

- distinguish missing settlement evidence from a lost nonce ([0ee0ffb](https://github.com/yohimik/dispat/commit/0ee0ffb00c910eb2e2d3a2b0fbe803f4cb6c5673)) (by yohimik, GPT-6)
  Retire stale entries from the in-memory settled list as well as the
  journal. Explain when an endpoint cannot identify the transaction
  that used the nonce. A failed estimate without a signed acceptance
  must not be logged as a send.

  Document receipt, reorganization and repeat-deposit limits. Exercise
  an endpoint switch between two local views after a receipt clears.

- retain the opening for a late winning commitment ([a3ac128](https://github.com/yohimik/dispat/commit/a3ac1286096ede1760b22d6a396320aefb7f294c)) (by yohimik, GPT-6)
  A retry could overwrite the only opening for signed bytes still held
  by a peer. Preserve the alternatives before sending, then match the
  record to the actual assignment on restart. Keep a pending opening
  while the assignment is still executing.

- reprice pending transactions when only the tip falls short ([90d36bf](https://github.com/yohimik/dispat/commit/90d36bf48f13399eac880000b41bbdd6529abdd3)) (by yohimik, GPT-6)
  A dynamic fee cap may cover the suggested total while its tip is too
  low for inclusion. Check both prices before waiting. Exercise actual
  replacement, the spending ceiling and refusal in the local test node.

- preserve Sonic spending limits across replacements ([94a0a93](https://github.com/yohimik/dispat/commit/94a0a93e2f7492acb1663cd0124090f74382785d)) (by yohimik, GPT-6)
  Keep the highest gas ceiling and payment value reserved for each pending
  nonce in its scope. An older candidate can still mine after a cheaper
  replacement. Anchor the reservation to the pending journal so it holds
  across interrupted writes without crediting unrelated charges.

- distinguish Sonic transport failures from refusals ([2881ed0](https://github.com/yohimik/dispat/commit/2881ed0db2de8781572ca1fe419d2613e29867e1)) (by yohimik, GPT-6)
  Treat a missing endpoint answer during transaction preparation as an
  availability failure. Preserve actual refusal causes and keep transport
  details out of deployment errors and pending transaction logs.

- retire settled Sonic records after later job operations ([e4726a4](https://github.com/yohimik/dispat/commit/e4726a474babdb1d66311ec7267aebfb5a2aded1)) (by yohimik, GPT-6)
  A settled record could answer a new intent after another operation had
  already moved that job forward. Retire earlier settled transactions
  when a later transaction on the same job succeeds.

- recover stuck Sonic transactions ([fa76533](https://github.com/yohimik/dispat/commit/fa76533439ea5c38c0366e6f0848c882c44039a0)) (by yohimik, GPT-6)
  A pending transaction could block its signer indefinitely when the node
  stopped tracking it or its fee fell below the market price. Reconcile
  receipts and nonce use before signing and recover eligible transactions
  at the same nonce within the gas and spending limits.

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.12): 1.11.0-rc.11 -> 1.11.0-rc.12

### Authors

- yohimik
- GPT-6.2 Sol


## services/dispat/v1.11.0-rc.21 (2026-12-29)

### Fixes

- log recovery and decision wait failures ([fe21468](https://github.com/yohimik/dispat/commit/fe2146879302bdfe98fa8406fe54ec4d2be79574)) (by yohimik, GPT-6)
  Log refused retirements before exit and warn on the first failure opening
  a decision wait. Keep repeat failures at debug.

- restore the signed pickup deadline in claim receipts ([6986db3](https://github.com/yohimik/dispat/commit/6986db334b4a6621da2a1049db02a2059a70d04a)) (by yohimik, GPT-6)
  Copy the pickup deadline from the accepted ledger event during
  receipt lookup. A warm lookup and a restarted store now return the
  same claim receipt as the original acceptance.

- preserve local refs during release ancestry checks ([18ccd94](https://github.com/yohimik/dispat/commit/18ccd9430fd3663be2ac6303f0734329afa7125f)) (by yohimik, GPT-6)
  Use an empty fetch refmap when importing the exact remote release
  branch for proof. An explicit source ref alone can advance the
  configured remote's tracking refs even when ancestry is refused.

- classify unsettled publication errors ([c44c15d](https://github.com/yohimik/dispat/commit/c44c15d385d1ff6d36f77c99014033e045d75a91)) (by yohimik, GPT-6)
  Expose publication-unknown on the E228 error returned after an
  unsettled destination request. Preserve the existing code and cause
  when the release joins and wraps the error.

- retain uncertain receives after a refused retry ([dc0cb7e](https://github.com/yohimik/dispat/commit/dc0cb7e46931f20acc555d35a83704881cc5cb45)) (by yohimik, GPT-6)
  A definitive refusal ends the retry, while an earlier receive may still
  win its exact ledger lease. Preserve that ordering evidence for waits
  recorded before the signed head advances.

  Keep bounded evidence at the outstanding frontier and retain each
  wait's own snapshot through confirmation. A later old-head observation
  can still order durability for waits already open.

- prove dependency order across unresolved pushes ([e4615ab](https://github.com/yohimik/dispat/commit/e4615abee463ef15a3f7e8ab55d1d073391d561e)) (by yohimik, GPT-6)
  Record the exact uncertain ledger transaction with each new decision
  wait. A later readback alone cannot place its durability after that wait.

  An authoritative old ledger position observed during a wait supplies the
  missing order. Keep any later wait and other exact records independent.

- settle decision waits from signed stale dependencies ([2b994e8](https://github.com/yohimik/dispat/commit/2b994e8d4b95ef965464574f8ee591c8c2cd5f03)) (by yohimik, GPT-6)
  Retain the exact bound Claim or continuation alongside each failed
  decision. Use the confirmed ledger to retire only waits whose first
  overtaking task dependency became durable after the recorded failure.

  Rearm the remaining waits at their existing deadlines and keep ordinary
  receipt lookup and anonymous cancellations on their existing paths.

- report exact settlement and fleet lock cleanup results ([f6c8361](https://github.com/yohimik/dispat/commit/f6c8361544ba35efa3f3f477609aecf2cb61ad4d)) (by yohimik, GPT-6)
  Report the decision wait's resolution once, after all pending failures of
  its kind settle. Name confirmed settlement repairs, the cutoff behind
  unclaimed-task expiry and transfers of held-ahead claim charges.

  Count fleet lock cleanups that succeeded and retain cleanup errors beside
  the original E336 acquisition refusal.

- disarm decision waits when input invalidation lands ([eec0372](https://github.com/yohimik/dispat/commit/eec0372e61e374b6514d2faf5f757a1cb13e190e)) (by yohimik, GPT-6)
  Signed input invalidation fences admission even if the follow-up stop write
  fails. Retire the decision timer at that fence. If the broker cannot write
  a stop and continues serving, keep its wait and log both store errors.

### Authors

- yohimik
- GPT-6


## services/dispat/v1.11.0-rc.20 (2026-12-28)

### Fixes

- answer fetched probes after a later mailbox read fails ([bf1ade4](https://github.com/yohimik/dispat/commit/bf1ade4f9886ae0ae03c1604d67d05d45cc2bc6b)) (by yohimik, GPT-6 (Codex))
  Keep serving verified probes when a slot or active-task fetch reports an
  error after probe objects arrived. Defer task work to a complete poll
  and retain the read error. An inert slot written during preflight must
  not suppress the reply required to create the signed ledger.

- retire a stopped checkout after verified reconciliation ([37debd9](https://github.com/yohimik/dispat/commit/37debd91acf0ecb8cca2e8cedd4c629bfaa02c76)) (by yohimik, GPT-6)
  A failed seal can leave a settled release holding the checkout and its
  locks. Let the operator authenticate the signed stop, verify every
  pickup and publication, and settle retained capacity under its original
  authority.

  Persist the proof before returning any exact lock. Record each return
  atomically so a retry can distinguish a lost reply from a missing lock.
  Retire the locator last and preserve the original feed and records.

- refuse unfetchable fleet records before effects ([1715064](https://github.com/yohimik/dispat/commit/1715064e81dbd547280bb7938d08efd220ed9b8e)) (by yohimik, GPT-6)
  Report E340 when a pushed checkpoint or fleet link would name a record
  that cannot be fetched. Verify the fleet plan under its locks before
  hooks, task commands or receipt recovery can write release records.

- settle receipts for tag-only fleet records ([42d79e1](https://github.com/yohimik/dispat/commit/42d79e17c65868d8d11d8afe8399d9b705df6828)) (by yohimik, GPT-6)
  Keep a publication receipt when a fleet source publishes with branch
  commits disabled. Settle the prepared tag and the exact receipt in one
  branchless push, and recover the same version from a fresh clone.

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

- run a fleet's commit hooks around the records they name ([3dff801](https://github.com/yohimik/dispat/commit/3dff801d273e3e1d9ba6cfc2adad64364cb06d6c)) (by yohimik, Claude Opus 5.5)
  In a fleet, postCommit ran before the source's release tag existed, and
  a control repository ran its commit hooks for a checkpoint it never
  attempted because no source release moved a gitlink. postCommit now
  runs once the repository's tag is written, as in a single repository,
  and a checkpoint that is not needed runs no hooks. When beforeCommit
  runs, the checkpoint is read again after it, since a hook may move a
  source.

- name every stranded fleet lock in one refusal ([8d24425](https://github.com/yohimik/dispat/commit/8d2442539701ecc9f9af7a1848d17105565f6aac)) (by yohimik, Claude Opus 5.5)
  A fleet run refused by a lock named only the first repository in lock
  order, without the tag, the remote or the remedy a single repository's
  refusal carries, and wrote two error lines. A fleet stranded by a
  killed run took one failed run per repository to clear.

  After a refused acquisition the run gives back what it took, reads the
  lock of every repository it did not reach without taking any, and
  refuses in one E336 line listing every repository whose remote holds
  the lock, with the remotes, the tag and the remedy.

- push the release tags of a fleet's tag-only repositories ([6fcee0c](https://github.com/yohimik/dispat/commit/6fcee0cf86d0aba613c30f5b57eb81f20d4700d8)) (by yohimik, Claude Opus 5.5)
  A fleet repository with release commits disabled and push on wrote its
  release tag and left it local, exiting 0, so another checkout never saw
  the release. It now pushes the tag to its own remote, as a single
  repository with the same settings does, and a failed push is E335. The
  push hooks still bracket only the push of a release commit.

- refuse a fleet whose record settings cannot carry out its plan ([031330b](https://github.com/yohimik/dispat/commit/031330b8e9e6e2b76b1b263142b180f8b6ddaf58)) (by yohimik, Claude Opus 5.5)
  A fleet release found a record setting it could not carry out at the
  package that first needed it, after the packages before it had
  published: a detached source that pushes without commit.branch (E337),
  a route repository with commits disabled (E333), a pushed checkpoint or
  fleet link naming a revision its remote would never hold.

  Once the plan is known, and before any hook, build or publication, one
  preflight now checks every repository's settings against everything the
  plan will record and refuses in one error line naming each repository
  and the setting to change. The release locks are given back. The checks
  made while recording stay behind it. The branch guard joins it: a
  detached fleet checkout is judged by the commit.branch it releases to.

- publish each fleet version once ([b2f3fe8](https://github.com/yohimik/dispat/commit/b2f3fe8bb274466a34f5c8332a4c272fe37cfc39)) (by yohimik, Claude Opus 5.5)
  A fleet tagged its packages only when the release record landed, and wrote
  no publication receipt. A refused branch push left the version published
  with no record, and the next run, in that checkout or a fresh clone,
  published it again.

  Each repository that commits and pushes now gets the single-repository
  receipt as soon as its package publishes. The release push lands branch and
  tags and deletes the receipt in one atomic update. A run that finds a
  receipt settles it the way a single repository does: it pushes the record
  it prepared, or records the receipt's commit and logs W246, and publishes
  nothing. A refused receipt is E335 and blocks consumers. A checkout behind a
  version its repository already records, by a tag or a receipt, is refused
  with E335 before anything publishes.

- hold one ready claim ahead of a running task ([69f8982](https://github.com/yohimik/dispat/commit/69f8982ec342787fc719e123030c10977064f8fe)) (by yohimik, GPT-6)
  Count the extra claim against the run budget and preserve its exact
  local charge until the running task releases its weight. Preserve the
  ordinary claim refusal, signed settlement and admission wake paths.

- push the inert task refs while the probe replies are awaited ([291f182](https://github.com/yohimik/dispat/commit/291f1824ece5452df11ff22819faae0d786eac75)) (by yohimik, Claude Opus 5.5)
  The first node starts writing the local reservation roots after every
  probe offer completes or fails. It can push the inert task refs and the
  authorized nodes' empty slot roots while replies are pending. Once
  preflight passes, graph initialization checks the pushed refs against
  the fixed graph and join policy before publishing the signed roster,
  ledger and graph roots, initialization-complete event and notices
  (CCME 28.2, vector 64).

  Splitting the inert refs from the ledger and graph roots adds up to one
  push, depending on how the refs fill the batches. When the early push
  never starts, graph initialization batches all refs together as before.

  The first node records owned refs before sending each batch. A stop
  prevents later batches from starting and lets the in-flight batch finish
  within its own bound. Cleanup after a refused preflight deletes the
  owned refs at their exact OIDs and reports those it cannot settle or
  that may still land with W244. After a refused ledger create, it deletes
  the inert refs only if an exact read finds both the ledger and the graph
  root absent. An ambiguous create or an inconclusive read retains the
  refs for recovery.

- remove the probe of a first node killed in the probe round ([4381fe3](https://github.com/yohimik/dispat/commit/4381fe3d2709e338fb6622009f802ea64903fb5d)) (by yohimik, Claude Opus 5.5)
  A first node killed while its probe reply was awaited left the probe
  branch in the mailbox. The worker answers its probes in the order of
  their names, so the next run could wait out its preflight and be refused
  with E225 and a message about protocol 5.

  The next run now deletes those probes when it can prove the earlier run
  is over: its journal holds that run as inert, the OS gate it holds
  proves that process is gone, and each probe is deleted only after its
  signed assignment authenticates as that run's probe for that bootstrap,
  at its exact OID. Age decides nothing. It reads every probe of the run's
  nodes in batches, fetches no other node's probe, leaves no fetched ref
  behind when a fetch fails, and does this before it gives back the dead
  run's release lock, so a run that takes the lock next never meets them.

  Where the engine cannot prove this, the refusal keeps its usual
  explanation and adds the unanswered probes of another run for that node,
  matched by their exact name and leaving out this run's own branches,
  and says to delete them where no first node of that run still runs.

- answer the next probe after one whose reply was not taken ([53a8d4b](https://github.com/yohimik/dispat/commit/53a8d4b5402e60977a4588f443872edf8c601c84)) (by yohimik, Claude Opus 5.5)
  A node went through its mailbox in name order and stopped at the first
  probe whose return failed or whose receipt refused the reply, so one probe
  it could not answer, as one left by a run that is over, kept every later
  branch from it on every poll, the probes of live runs included. A notice it
  could not serve already let it go on. Such a probe now does the same: the
  node answers the branches after it in the same poll and still reports the
  failure.

  A close that holds owned refs under a node the run has no mailbox for
  reported nothing and dereferenced nil. It now reports those refs with W244.

- preserve settlement repair and eligibility wakeups ([85f5ed7](https://github.com/yohimik/dispat/commit/85f5ed7e5c27c22c614b7810fe726ddf78a7d9fe)) (by yohimik, GPT-6)
  Release local outcome capacity once through the shared budget path,
  then apply the signed package outcome and check graph discharge.
  Wake eligibility observers on an ordinary no-claim settlement as well
  as on repair of a signed settlement.

- apply repeated choreography settlements once ([820b545](https://github.com/yohimik/dispat/commit/820b54572f8b0813e53e9d838317a6808bd1c15e)) (by yohimik, GPT-6)
  Preserve the signed ledger sequence while excluding exact historical
  repeats from task effects, including capacity and package application.
  Refuse differing settlements before replay advances or a worker acts.
  Keep speculative binding captures outside the signed settlement history.

  Fence writes after incomplete broker application. Recover a pending
  package settlement from its exact signed record and preserve a separate
  cold replay boundary when partial graph effects prevent live repair.
  After a lost push reply, require the complete signed transaction and
  confirm all its refs before retiring the pending write.

- reject null pinned choreography inputs ([47cf231](https://github.com/yohimik/dispat/commit/47cf23152a595cf94f715a62ee758a5d6d797efa)) (by yohimik, GPT-6)
  Require selection and options when preparing and reading a bootstrap.
  Reject explicit JSON null in both paths, including a signed document
  that reached the reader without going through the writer.

- preserve fatal choreography binding causes ([8f61fc3](https://github.com/yohimik/dispat/commit/8f61fc3686f2de454c71389632b564b078567af1)) (by yohimik, GPT-6)
  Wrap the resolver error together with the fatal binding sentinel so the
  returned error and the callback both retain the underlying cause. Keep
  the signed stopping refusal and any joined stop-write error.

- withhold leases from a failed node slot audit ([d1450b1](https://github.com/yohimik/dispat/commit/d1450b1c01f3cf3111052459977b40512bd5c5cf)) (by yohimik, GPT-6)
  Return the held leases only after the locked hand-over and summary
  audit succeeds. Exercise invalid hand-over and mismatched summary
  records while a real lease remains on disk.

- preserve the canonical mailbox on collision ([718d1b7](https://github.com/yohimik/dispat/commit/718d1b7c4375d04641e1f7dc4f1576e8da5340d6)) (by yohimik, GPT-6)
  Validate the mailbox entry before setting the canonical endpoint and
  mailbox. A rejected collision leaves an unbound coordinator unbound and
  preserves an existing binding.

- bound silent waits after signed retry readiness ([c3bdb90](https://github.com/yohimik/dispat/commit/c3bdb909849e9629a0fce5b70ec68539249c7780)) (by yohimik, GPT-6)
  Use the exact signed retry-ready tip and next attempt as the inert expiry
  base. Keep unresolved pickups and offered attempts fenced, and wake
  observers when no-claim package settlement discharges a predecessor.

- bound unclaimed task waits on silent nodes ([dea5a61](https://github.com/yohimik/dispat/commit/dea5a612623b1c9105cda8ff5651cd92422f9c4b)) (by yohimik, GPT-6)
  Track the signed run's admission window against first admission, first-node
  start, readiness, budget release and fresh accepted activity. Retain the
  protection of unresolved accepted attempts and rearm the local timer after
  eligibility changes without reopening the task event read.

- warn once when eligible nodes hold task expiry ([5695392](https://github.com/yohimik/dispat/commit/569539259323b675d87c650b1c48e69200525ec3)) (by yohimik, GPT-6)
  Report the task and every eligible node with its last known activity age
  when the signed admission deadline cannot expire an unclaimed task.
  Remember the warning and accepted activity in the first node's memory.

- admit a first join while the run is active ([eee6b1a](https://github.com/yohimik/dispat/commit/eee6b1a99c96e38bd08a24d583a48ab434da47af)) (by yohimik, GPT-6)
  The signed admission deadline controls unclaimed task expiry. An
  authorized identity can still join the active run after that deadline.
  The signed stop and seal continue to refuse first joins.

- use the injected scheduler for refused claims ([f84871e](https://github.com/yohimik/dispat/commit/f84871eea2c1eeeed53ffedb9a682afa8a380621)) (by yohimik, GPT-6)
  Keep the composition root's scheduler in the refusal tracker. Read the
  system time only when a caller omitted the scheduler and the store
  refuses a write. Exercise that fallback with a first refusal.

- retain later failures when a wait partially settles ([7ebceaf](https://github.com/yohimik/dispat/commit/7ebceaf3893d18e1bf0c1edbb659566678681e54)) (by yohimik, GPT-6)
  A delayed reply could retire an earlier failed store and a failure
  that followed the recorded decision. Keep failures at their observed
  ledger positions and remove only those the matching receipt resolves.

  Keep the earliest surviving failure as the timer anchor, including
  after unrelated ledger advances or more failures at the same position.

- order decision waits by the indexed ledger position ([a422c4d](https://github.com/yohimik/dispat/commit/a422c4d37c5389583306b9cf5da8ea4317108331)) (by yohimik, GPT-6)
  Record the indexed ledger position when a decision wait opens. A stored
  receipt can then clear the wait only when its exact decision is newer
  or the failed operation's own receipt miss proves freshness.

  Check the recorded decision instead of ordering completions by when
  a storage call started or when it returned its reply.

- preserve receipt freshness across delayed lookups ([05c2057](https://github.com/yohimik/dispat/commit/05c20575e8b88a18b87587980b2c469724fa9e05)) (by yohimik, GPT-6)
  A continuation could start its receipt lookup before an unrelated wait
  and register after it, crediting a stale miss to the later deadline.
  Keep the generation observed before lookup through registration.

  If a fresh Claim or refusal lands while a matching wait is open, keep
  its exact write evidence even when the call returns an error. Read back
  the exact receipt before closing the original wait.

- close a decision wait only on a fresh matching store ([31e97ac](https://github.com/yohimik/dispat/commit/31e97ac1fbaaef7d25275954f319520e80c98dcc)) (by yohimik, GPT-6)
  Old receipts and unrelated decision kinds could erase the deadline of a
  later failed store. Track failures by task and kind and leave each
  first-failure deadline in place until a matching store becomes durable.

  Allow a matching receipt to settle an operation that started with a
  known miss and returned an error. When a Claim refusal reuses an older
  ledger fence, keep its wait open unless the refusal was recorded.
  Account for a Claim store before its reply log so a later failure can
  start its own deadline while that reply is still in flight.

- end the run when a decision stays unstored past its bound ([b4592bb](https://github.com/yohimik/dispat/commit/b4592bbdf1216e90b936014c3705b13d1d925ec8)) (by yohimik, Claude Opus 5.5)
  A first node whose store or coordination repository kept failing while
  it decided a node's claim, continuation claim or Result answered every
  attempt as unsettled. Unless the store refused one claim's write twice,
  the run neither finished nor failed, and a node that gave up after its
  report window left nothing to end it.

  The first node now keeps a wait per task from the first failure of a
  read or write that is part of deciding the proposal. An answer the
  protocol defines, a request its sender cancelled and a deadline that
  passed outside a git process open nothing. Any decision stored for the
  task ends the wait, by whatever path. One timer on the injected clock
  runs for the oldest wait; at execution.timeouts.decision it sets the
  run's fault, as the definitive stop does, so the run exits 1 with one
  error line naming the task, the node, the store and the time waited.
  The stop fence disarms the waits, and a run with a fault keeps it. A
  healthy run pays one atomic load per stored decision.

  The broker takes the bound and the clock from execution.timeouts.decision
  and the composition root. The docs describe the wait, both stops' lock
  outcomes and the recovery after a sealed stop, which needs the nodes
  restarted.

- end the run when the store refuses a claim's decision for 30 s ([feadf77](https://github.com/yohimik/dispat/commit/feadf778d0f6c655d27b50fd8607c05ed61012b0)) (by yohimik, Claude Opus 5.5)
  When the first node's store refused the decision write for a worker's
  claim, the run never ended: the first node answered the claim as
  unsettled poll after poll and kept the release lock, and said why at
  debug only.

  gitx now marks a message write that this process's own object store
  refused, ObjectStoreRefusalError, with the store and the message's
  commit: a loose object file or folder that could not be written or
  synced, or a git unpack-objects that exited by itself with its fatal
  code saying that it could not write an object. A git ended by a signal,
  a write that ran out of the process's own file descriptors or memory, a
  git that could not read its configuration and a write whose context
  ended are not refusals.

  The first node judges only that failure, and only when it lasts. The
  write is content-addressed and safe to repeat, so a refusal decides
  nothing at first: it is warned of once per claim with the store, the
  message's commit and the span, the claim is answered as unsettled and
  its node submits it again, at most five seconds later. Repeats are
  debug lines. A store that takes the write within 30 seconds, as a disk
  full for a few seconds does, lets the run go on as before. When the
  node submits the same proposal 30 seconds or more after the first
  refusal, the store still refuses it and the receipt lookup finds no
  decision, the run stops with the first node's own claim's "no durable
  receipt" error, naming the store, the commit and how long the store
  refused; the stop is one error line. The time comes from the run's
  clock. Each claim's span starts at its own first refusal, and a receipt
  found for the claim, by the lookup or by a decision the store took,
  starts it over. The first node remembers one refused claim per node, for
  up to 1024 nodes; a full memory makes room only of a claim its node has
  not submitted for a span, so a claim still submitted is never lost. A
  node that stops submitting before the span is left to the bound on a
  decision the first node cannot store.

  Every refusal of a claim counts, as do the ready frame of a prepared
  input and the stop a failed input binding writes. Every other failure
  stays unsettled as before and keeps its own error, among them a failed
  listing of a task branch, the unknown push of a refusal, another
  proposal's pending transaction, a request that ended and a lookup that
  fails. The first node's own claim is judged at once, as before. A
  proposal answered after the stop is warned of as not decided because
  the run has ended. A build may shorten the span through the linker, for
  the integration tests.

  The docs say what a stop leaves: the lock and run identity when the
  store still refuses at the end, shown by the two retention errors, or
  nothing to recover when it takes writes again. They give the recovery,
  including pushing the tags a run that does not push left in its
  checkout, and point a package published without a tag to the recovery
  page.

- quiet each cause of a node's failed polls on its own ([462a029](https://github.com/yohimik/dispat/commit/462a0294826e2f34fb3ff6d100e1807e270d2c47)) (by yohimik, Claude Opus 5.5)
  A node logged every failed poll at error, so a cause that lasted, such as
  a claim the first node leaves unsettled, wrote an error line on each
  poll, up to four times a second, until the node was stopped.

  The node now logs the first failure of a cause at error and its repeats
  at debug, and logs the error again once a minute while the cause lasts,
  with the repeats left out since the last one in suppressedRepeats. It
  keeps the last eight causes apart, so causes that take turns are each
  quieted. A poll or a feed wake that succeeds and the node's stop end every
  cause, and a ninth cause ends the one that failed least recently; one
  warning then counts the repeats not yet counted. Two failures share a
  cause when their errors differ in object ids only, so another task, HTTP
  status, address or number is another cause.

- explain retained distributed publication claims ([0c952a4](https://github.com/yohimik/dispat/commit/0c952a48f24947fffd7bddc25e6fe0653a4edd2c)) (by yohimik, GPT-6, Claude Fable 5.2)
  When a distributed run has no seal, its next invocation names the
  unsettled publication claims and explains how to preserve release
  exclusion until their outcomes are settled. Each accepted pickup is
  tracked until exact finality, so settling one cannot hide another.
  An aborted seal is described according to the finality it proves.

  Document the recovery steps and verify that the refusal leaves the exact
  ledger, lock and run locator in place without repeating any work.
  Check that a qualifying legacy seal still requires its native record
  and that a failed task with finality leaves only its own work owed.

- retire a completed run an older dispat sealed as aborted ([0f83ffc](https://github.com/yohimik/dispat/commit/0f83ffcaeffd5278a2935ade095d38312eabd108)) (by yohimik, Claude Opus 5.5)
  An earlier dispat sealed a completed distributed run as aborted when its
  first node ran a first-only package task itself, such as a consumer's
  version step. The seal fix stops new runs from being sealed that way, but
  a checkout whose first node died before retiring such a run kept
  refusing every release with "prior release has no normal signed run
  seal".

  The retirement now reads an aborted seal again with the rule a normal
  seal follows. When the events the seal closed allow a normal seal (every
  task reached its terminal, no claim is active and no terminal owes its
  package settlement), the run is retired as if it were sealed normally,
  with an info line, and every signed effect is still verified as before.
  An aborted seal over a run that stopped before its tasks finished is
  refused as before, and nothing is written to the ledger. The seal and
  the retirement share one check of those events.

  The distributed execution guide gains the recovery paragraph.

- read the macOS boot session without a subprocess ([93b7d94](https://github.com/yohimik/dispat/commit/93b7d940cecda54c7173b539e18fec62f8ef1156)) (by yohimik, GPT-6, Claude Fable 5.2)
  Read the Darwin boot session with syscall.Sysctl and preserve the host
  namespace and unknown-identity fallback. Keep Unix process liveness
  and the Linux boot and PID namespace reads in their platform paths.

- name the producer of a prepared provider ([9754ca8](https://github.com/yohimik/dispat/commit/9754ca8a9e3665dcd3580ceb783b7dd0fdb19bd6)) (by yohimik, GPT-6, Claude Fable 5.2)
  The preparation adapter discarded the producer reported by the compiled
  stage and used the orchestrator's name. Pass the stage's producer through
  so the prepared summary names the node that took the signed claim. A
  preparation the orchestrator runs leaves the worker field empty.

- leave worker out of admission lines about the first node ([4b6a885](https://github.com/yohimik/dispat/commit/4b6a885bfbf9604418761e550bc540a5fa08eca4)) (by yohimik, GPT-6, Claude Fable 5.2)
  The outputs admitted and outputs verified lines named the producing node
  in worker even when the first node's own pickup produced the set, so the
  line named its own writer as another machine, against the rule the run
  summary and the refusal line state: node is the writer, worker is another
  node or absent. Admission, refusal and interruption lines now name a
  worker only when it is a node other than this one.

- preserve the outcome of free miner assignments ([bef718a](https://github.com/yohimik/dispat/commit/bef718a4cdd1f20f8b7260bb49327c0b1f47eb18)) (by yohimik, GPT-6, Claude Fable 5.2)
  Observe active assignments alongside proposals so a timely result is
  available even when another miner has yet to claim a seat. Keep the
  exact ref and commit attached to each observation and use it to report
  how many results arrived.

  Stop a free result push when its assignment expires and preserve
  cancellation when the run itself stops. Keep the original error
  classification for incomplete admission. Preserve a confirmed failure
  when the retry is unclaimed so the task cannot fall back to local work.

- publish no free result after its assignment's deadline ([182d736](https://github.com/yohimik/dispat/commit/182d736747077777f711092a9c049781b854417e)) (by yohimik, Claude Opus 5.5)
  A miner whose free task ran past its assignment's deadline still published
  its sealed result. The first node had stopped reading at that deadline and
  pruned the job, so the outcome ref, up to 24 MiB of ciphertext nobody can
  open, stayed in the artifacts repository for good. The miner now checks
  the deadline its command ran under and publishes nothing once it passed.

- say when proposing miners fall below the reputation floor ([a46e917](https://github.com/yohimik/dispat/commit/a46e91782b5cff8e31214dd8ef371d05966b1bf3)) (by yohimik, Claude Opus 5.5)
  Over Git alone the first node skipped a proposal from a miner below
  minReputation or the pool's minimumCompletedJobs without a word, and the
  run ended "no miner claimed the task before the admission deadline"
  although a miner had proposed. Each skip is now logged at debug with the
  miner's score and the floor, a warning follows when every proposal was
  skipped, and the error says that miners proposed below the floor. The
  task still counts as unclaimed, so a configured local fallback runs.

- name the miner and deadline a free round missed ([4bd51c6](https://github.com/yohimik/dispat/commit/4bd51c6d5f8207770df64bc2a4c8b0abe9db19e4)) (by yohimik, Claude Opus 5.5)
  A free round over Git alone that lost a miner ended with a bare
  "context deadline exceeded". The error now names the miner by the start of
  its key, the assignment and the task, says that the assignment's deadline
  passed or what was wrong with the result, and counts the results that
  arrived against the quorum. Admission that fills only part of a quorum
  says how many of the required miners claimed the task, and results that
  disagree over Git no longer speak of a disputed settlement.

- run free work for a quorum of pinned miners without a chain ([1bfc769](https://github.com/yohimik/dispat/commit/1bfc7696036ad0f3d9fe104b0235d21848554748)) (by yohimik, Claude Opus 5.5)
  A project without a sonic block could hand a free task to one pinned miner
  over Git alone, but a quorum of two or three was refused with "paid, public
  or replicated tasks require Sonic", and the miner refused such an offer too.
  Using one meant a Sonic job whose every step is a transaction paid in gas.

  The first node already opens every replica's sealed artifacts and compares
  the digests it computes itself, and a free job has no payment a commitment
  would have to protect, so a free quorum of pinned miners now runs over Git.
  Paid work and work for miners nobody pinned still need Sonic.

  When an admitted miner of such a quorum misses its assignment's deadline,
  reports a failure or returns a result the first node cannot use, its seat
  goes to the next pinned miner that proposed, while the offer has a seat
  left; the miner that left earns nothing. An unclaimed free quorum may fall
  back to local work, as one miner's task already could.

  The private history of such a round now credits the miners whose results
  matched, not the first one admitted, which could be the outvoted miner.

  Both sides log a task they take with "free" at info, and say at debug that
  a Git-only task sends no transaction.

- take the worktree retry lock without a clock ([25a8927](https://github.com/yohimik/dispat/commit/25a8927929b0b37306e5728732f68074c53d8dfb)) (by yohimik, GPT-6, Claude Fable 5.2)
  A passable worktree removal made a system clock to request one lock
  attempt. Share the admission lock's nonblocking operation across the
  waiting and try-once paths so a busy lock leaves the removal free to yield.

- include gc in the worktree wait and lock messages ([05807a8](https://github.com/yohimik/dispat/commit/05807a88d8f205151d421521a5b2f3d01a149b61)) (by yohimik, GPT-6, Claude Fable 5.2)
  Idle compaction now takes an exclusive turn. Name it when reporting
  a wait or the loss of cross-process ordering.

- reuse the worktree lock handle between removal tries ([ba7a145](https://github.com/yohimik/dispat/commit/ba7a14562966a1a68e8e99eb8baf3af6ab25cf20)) (by yohimik, GPT-6, Claude Fable 5.2)
  A busy repository can keep a cleanup polling for nearly a minute.
  Keep the unlocked file open across tries and transfer ownership only
  on success. Close it before entering the final blocking wait.

- date the retired removal lock to its first release ([d32db28](https://github.com/yohimik/dispat/commit/d32db28e68458038d1ddfc83eeda74a3c35b0e77)) (by yohimik, GPT-6, Claude Fable 5.2)
  The lock first appeared in 1.11.0-rc.17. Correct the compatibility
  note so operators can identify the versions that created it.

- keep waited worktree removals in arrival order ([bde8c3b](https://github.com/yohimik/dispat/commit/bde8c3b0af72cefd11b9684226717a7f25fdb58d)) (by yohimik, GPT-6, Claude Fable 5.2)
  A replacement attempt, an isolated frame and a preview all wait for
  cleanup. Letting overlapping fetches pass them can hold each caller
  until the close window. Only cleanup after a slot return can give way.

- wake the poll when a rejected continuation frees its slot ([3b74c3f](https://github.com/yohimik/dispat/commit/3b74c3f10c74655debe9263bc905ddb95211adff)) (by yohimik, GPT-6, Claude Fable 5.2)
  A mismatched assignment returns a failure without starting a task.
  Its slot was released silently, leaving ready work until the next
  poll timer. Use the same slot release and wake as a finished task.

- run a node's idle garbage collection in the worktree order ([19e3cfe](https://github.com/yohimik/dispat/commit/19e3cfe97c12886682bd40d61a4d4db386f0ee3b)) (by yohimik, Claude Opus 5.5)
  An idle node compacts its cache with `git gc --prune=now`, outside the
  order that keeps worktree adds, prunes and removals apart from fetches
  and from each other. The poll that starts tasks runs it while no task
  is in flight, but the removal of a discarded checkout made ahead is not
  counted as one, and the collection walks every worktree's HEAD as a
  fetch does, so a removal beside it could fail it the way it failed a
  fetch. The collection now takes the turn a worktree add takes, in the
  process and on the lock file, so it waits for a removal or fetch that
  runs and they wait for it. No git process is added.

- remove the retired worktree removal lock file from a node's cache ([b19e866](https://github.com/yohimik/dispat/commit/b19e86619a940c1bee1432d734cd4f580a916d16)) (by yohimik, Claude Opus 5.5)
  Dispat 1.11.0-rc.17 to rc.19 took a lock file of its own,
  `dispat-worktree-removal.lock`, in a repository's git folder for every
  worktree removal. A removal takes the admission lock file alone now,
  and nothing removed the old file from the repositories those versions
  used. A node now removes it from its cache when it claims the cache at
  its start, beside the ref locks an ended process left there: no other
  process uses the cache (worker.lock), so none can hold a lock on it.
  Other repositories keep the empty file, since a process of an earlier
  version may still lock it there, and removing a lock file in use would
  let the next process lock a new one beside it.

- let fetches pass a worktree removal that only waits ([b31d187](https://github.com/yohimik/dispat/commit/b31d1870e0458e97f2c61633ddb6566f4e2a2376)) (by yohimik, Claude Opus 5.5)
  A worktree removal that waited for a fetch into its repository kept
  every fetch and add of the process that arrived after it waiting too,
  first come first served, until it had run or its one-minute bound
  refused it. Behind a fetch that ran long or hung, a removal therefore
  stalled the run for up to a minute, and the next task's checkout with
  it; while it waited for another process's fetch it held the process's
  turn and polled the lock file, with the same effect.

  A removal has nothing urgent to do, so it now gives way. Until the last
  five seconds of its bound every other invocation that arrives passes
  it, it enters only at a moment nothing else runs or waits in the
  repository, and while another process holds the lock file it gives its
  turn back and tries again rather than hold it. In the last five seconds
  what arrives waits behind it as before, so the removal enters once what
  ran or waited when that window opened has ended, however busy the
  fetches keep the repository. Each closing removal can delay a fetch
  by one close window. Behind a fetch that outlasts the bound, a stream
  of closing removals can block fetches and adds until it ends, as on
  main from the first removal.
  A removal still never runs beside a fetch, an add, a prune or another
  removal, within the process or, through the exclusive lock file,
  across processes.

  Between versions: a removal by 1.11.0-rc.19 or earlier takes the
  admission lock file shared, as a fetch does, or no lock file at all, so
  it is not ordered against a fetch of this version; that cannot be fixed
  from this side.
  Every other pair with this version in it is ordered by the admission
  lock file. The order holds once every dispat process that uses a
  repository is this version.

- give a finished task's slot back before removing its checkout ([f35a191](https://github.com/yohimik/dispat/commit/f35a1915b08cee24ea737e88a556dfded47ef1bb)) (by yohimik, Claude Opus 5.5)
  A task that had no continuation gave its slot back only after its
  checkout was removed, and that removal now waits for every fetch into
  the same repository. On a first node that also builds, the picker
  proposed its next claim only once the removal of the finished task's
  checkout had waited for the picker's own reread of that task's branch
  and run; a worker whose next task was not ready when it sent its Result
  waited the same way. The wait sat between one build's end and the next
  build's start: up to 13 ms per task with a `file://` mailbox, the rest
  of a fetch in flight over a network, and up to a minute behind a fetch
  that hangs.

  The task's goroutine now forgets its claim, gives its slot back and
  wakes the poll first, and removes the checkout after that, as the
  continuation path already did. Nothing the next task needs comes from
  the removal: an attempt's folder carries its attempt and an attempt is
  taken on once per node, the idle compaction still waits for the
  removal because the task counts as in flight until it is done, and the
  node reports itself stopped only after every task's removal ended. The
  poll is woken once per task, at the slot's release, rather than at the
  task's end; the idle clock does not depend on that wake. A task that
  panicked while its command ran keeps its folder for the next start, as
  before. The next task's fetch can still wait for a removal that has
  already started, for as long as that removal runs (about 2 ms with a
  `file://` mailbox), since the two never run together.

- guard Docker cleanup debug logs ([a129687](https://github.com/yohimik/dispat/commit/a129687e0172c6a8f26f9a1f3725e00628865d88)) (by yohimik, GPT-6, Claude Fable 5.2)
  Check the debug level before computing the listing duration and building
  the per-container owner fields.

- leave shutdown time in the Docker startup sweep budget ([29da901](https://github.com/yohimik/dispat/commit/29da9012c35609dd5252efdb53e50d13170842e0)) (by yohimik, GPT-6, Claude Fable 5.2)
  A Docker client that ignores termination consumes its full wait delay.
  End the sweep context after 24 seconds to reserve five seconds for
  closing the client pipes and one second for process shutdown overhead.

- preserve the signal cause after Docker task cleanup ([eb3eb13](https://github.com/yohimik/dispat/commit/eb3eb13025989aa4b97feff7684ac7a10c898b46)) (by yohimik, GPT-6, Claude Fable 5.2)
  A cancellation cause can match context.Canceled while carrying the
  signal description. Return that cause alongside the context status
  and the cleanup result.

- list abandoned Docker tasks once per process ([bfdbdca](https://github.com/yohimik/dispat/commit/bfdbdcae5d8aaa7b950487efd64c69f9d335e534)) (by yohimik, GPT-6, Claude Fable 5.2)
  A task can create a Docker runtime for each of three phases, and a
  miner creates one for every job. Claim the startup sweep once and let
  other runtimes proceed while it runs. Record the listing duration
  and leave time in the cleanup budget for closing the client pipes.

- remove the task container a killed dispat left behind ([a68f50e](https://github.com/yohimik/dispat/commit/a68f50e9a247c290335c23a897d4e0c380e618bd)) (by yohimik, GPT-6, Claude Fable 5.2)
  A client in its own process group can survive dispat, and --rm only
  acts when the task ends. Label each image task with its owner and
  reclaim it by ID on the next validation only if that process is gone
  in this boot and PID namespace. Keep live or uncertain owners. Recover
  the same owner's private environment files even after auto-removal.

- say when an inert unit only moved fleet links and how to word it ([64546e9](https://github.com/yohimik/dispat/commit/64546e9bd7428a21a131f3452bcc6016ed510e8b)) (by yohimik, GPT-6, Claude Fable 5.2)
  An unscoped link update raised W131 without explaining how to avoid
  the warning. Keep it and show the non-package scope and commit form
  for a pointer-only change. Leave mixed and scoped changes alone.

- write kit's stringer and error-list fields as kit does ([7c81844](https://github.com/yohimik/dispat/commit/7c81844a39da0e8619574e6d90ac0339c8c42d7a)) (by yohimik, GPT-6, Claude Fable 5.2)
  The bridge sent stringers and error lists through Interface, including
  those supplied as Any. The same field could produce different JSON in
  kit and in the bridge. Use the same typed encoders and compare every
  field constructor with kit's own output.

- say what a node that cannot read its run does, in the docs ([db90e73](https://github.com/yohimik/dispat/commit/db90e734d236699b71e7fc917162a901e568a791)) (by yohimik, Claude Opus 5.5)
  The distributed execution page now says what a node admitted to a run
  does when it cannot read the run's signed graph or ledger: a warning per
  failed read, a signed drain and an error line after three in a row, and
  what the run then does without it. It also says which nodes cannot
  leave: one that cannot read its notice or reach the orchestrator.

- drain a compilation node that can never read the run ledger ([3b51370](https://github.com/yohimik/dispat/commit/3b513700efb5eabe64408ba8ae0ebef1066ae8c9)) (by yohimik, Claude Opus 5.5)
  A node admitted to a compilation run reads the signed task graph and the
  signed ledger in one listing and one fetch before it can claim. When
  that read failed, the node counted the failure and, at the third, went
  to drain; but the drain first read the ledger root again to check the
  roster. A node whose failing read was the ledger's own could therefore
  never drain: it logged "the mailbox could not be served" every five
  seconds, the first node kept counting it as eligible, the admission
  expiry was refused for that member, and the release waited with no end.
  A failure of the roster read that follows the graph read was not counted
  at all.

  The drain no longer reads the ledger: it proposes this node's own name
  and capacity authority, and the first node accepts it only for the
  member it admitted under them at that epoch, as before. A failed roster
  read is counted like a failed graph read, and the count ends only once
  both reads succeed. Each failed read below the limit is a warning naming
  the branches and the attempt, and the next poll reads again from a
  rebuilt store, as after any failed poll; the drain is one error line. A
  good read adds one map lookup.

  A node that can never fetch or list the ledger now drains within three
  polls: with no other node every task fails unclaimed at the admission
  deadline and the release ends in seconds; with another node the release
  completes. One failed read, or two in a row, drains no node.

- seal a completed run whose first-only tasks settle themselves ([b290df9](https://github.com/yohimik/dispat/commit/b290df96c1424a51b6ac9af07694fd5a8748dac6)) (by yohimik, Claude Opus 5.5)
  A distributed release whose first node runs a first-only task of a package
  itself, such as a consumer's version task or a sign task, signed its run
  seal as aborted although every package was built and published, in every
  distribution mode. The normal seal counted that executor-owned terminal as
  a package outcome still to settle, which the broker, the replays and the
  frontier never wait for, and the close fell back to an aborted seal
  without a word. When the first node died before retiring its run locator,
  every later release from that checkout refused with "prior release has no
  normal signed run seal" until an operator stepped in.

  The seal now exempts executor-owned terminals as every other reader of the
  ledger does. A release that stopped on a failed build or sign step is
  sealed normally too, since every task reached its terminal: the next
  release from the checkout retires that run, attempts the failed package
  again and publishes nothing twice.

  The seal checks for an unfinished task first, so an unsettled package is
  reported only for a run whose every task finished; either refusal names
  the lowest task name, so one ledger always gives one reason. A refusal
  for an unfinished task has its own sentinel and is logged at debug level
  with the aborted seal. Any other refusal leaves a warning that names the
  reason and what follows from it, since it is only reachable once every
  task finished. When the aborted seal fails as well, the error keeps both
  reasons.

- tag the unreached roster peer warning with W334 ([f705e7c](https://github.com/yohimik/dispat/commit/f705e7c53bf3fb3f9f03e58d3e978ca8acd2e87f)) (by yohimik, Claude Opus 5.5)
  The warning for a roster member no fleet link from the entry reaches
  now carries code W334, the way the one-sided link and roster gap
  warnings carry W332 and W333, so tooling can match it by code.

  The plan error reference lists W334 with its recovery, the fleet guide
  names it in its diagnostics table, and the unit and integration tests
  assert the code.

- put a fleet link on the branch the stale check compares ([09c209a](https://github.com/yohimik/dispat/commit/09c209a8c30706323c5855f7ef4d774a98aac95b)) (by yohimik, Claude Opus 5.5)
  `dispat compute --init` followed the branch `git submodule update --remote`
  picks, the roster's branch or the remote's default, while the stale check
  compares a detached link with the peer's own `commit.branch` first. A peer
  releasing from another branch was moved to the default tip and then called
  stale, with `--init` named as a remedy that could not help. Each link now
  ends at the tip of the branch the check reads, and a `commit.branch` its
  remote lacks is refused with both settings named.

  A release refused before its plan now names every stale checkout and every
  remote it could not ask, instead of the first unreadable remote alone.

- say how a clone composes the fleet after compute --write ([5f5e67a](https://github.com/yohimik/dispat/commit/5f5e67a0cbcebd53dd579d70c5c7e10d53ce79c1)) (by yohimik, Claude Opus 5.5)
  After the documented linking steps a clone of any peer but the linker
  composed a smaller fleet with W332, or failed with an unknown provider:
  each back-link is pinned at the linker's pushed tip, before its link
  commit, because a pin must be a revision its remote can serve. Pins are
  advisory in a linked fleet, so no follow-up commit is needed; what the
  clone needs is its links at their branch tips. `compute --write` now
  ends by saying that, after every repository is pushed, a clone of any
  of them composes the whole fleet once `dispat compute --init` has run.

  New integration tests build each case from fresh clones of bare
  remotes: a star leaf, the peers after the linking steps, the hub before
  and after a first release, and both ends of a chain of four, with the
  first release from one end and the second from the other.

- refuse a stale linked fleet checkout before any plan ([9b68a20](https://github.com/yohimik/dispat/commit/9b68a20c84341423a48acc30004cb75d85f51bb3)) (by yohimik, Claude Opus 5.5)
  After a first fleet release the hub's pin of a consumer predates that
  consumer's release commit. A CI checkout at the pins then had `status
  --require-release` exit 0 with a plan for a version already published,
  and `release` printed the same plan and failed after it with "behind
  remote branch", naming no command.

  A detached link checkout is now compared with the branch the fleet
  states for it, its commit.branch or else its roster branch, before the
  plan, by release and by status alike, for every participant that pushes
  with commit.verify on. Status prints no plan for a stale checkout: one
  error names every stale repository and the remedy, and it exits 1, also
  under --require-release. A remote status cannot read is a warning and
  the plan is printed, as before. The "behind remote branch" error of a
  link checkout now says to run `dispat compute --init` in the entry
  root; the entry's own checkout and a control repository's sources keep
  their wording.

- initialize a linked fleet from any clone with compute --init ([c120fef](https://github.com/yohimik/dispat/commit/c120fef2783a7f38f2e71100e36e2e1b42337633)) (by yohimik, Claude Opus 5.5)
  A plain clone of a linked fleet repository, and the documented CI
  checkout with submodules one level deep, did not compose: a star leaf or
  a chain end was refused with E330 for a link inside a link, and the
  remedy worked one link at a time. Pins in a linked fleet are advisory,
  so even a complete checkout at the pins could compose a smaller fleet.

  `dispat compute --init` now initializes every fleet link the entry
  reaches, nested ones included, and checks each out at its branch tip,
  through the same `git submodule update --init --remote` step that
  `compute --write` uses for `+ init`. It walks a layer at a time and
  composes the fleet again after each move, so a link's own links are the
  ones its tip declares. It never enters a back-link, writes no
  configuration and commits nothing, and running it again changes
  nothing. It refuses to move a link checkout holding uncommitted changes
  or commits its remote does not have, fails with the repository named
  when a remote cannot be fetched, and is refused beside any other
  compute flag. Outside a linked fleet it says that a control repository
  uses `git submodule update --init`.

  The E330 refusal for a link that is not initialized keeps the Git
  command for that link and adds `dispat compute --init` in the entry
  root. The help of --root and --polyrepo now describes both fleet kinds.

- refuse an offer whose job ID is not written as the chain does ([14dfac0](https://github.com/yohimik/dispat/commit/14dfac01e206f8018473a5327bc66ac2b2c77d58)) (by yohimik, Claude Opus 5.5)
  A miner digested the offer it read, job ID included, while the chain
  client reads a job ID in any case and without its 0x prefix, and a
  juror digests the announced offer under the chain's ID. A client that
  signed an offer with the ID in upper case made two honest bonded miners
  commit a digest no honest juror could reach, so a challenge from the
  client's second wallet convicted both and took their whole locks.

  A miner now refuses such an offer before it connects to the chain, and
  Inspect refuses it before any read, both naming the value; matchesJob
  compares the job ID. The refusal is logged at warn by the miner loop.
  Independently, a result digest and a failure report name the job as the
  chain does, so a spelling that got past the check could not split the
  miners from the jury. The source mirror ref and the gas budget scope of
  claim, commit, reveal and a failure report use the chain's ID too, so
  one job is one mirror ref and one budget. The chain client still reads
  any spelling, for IDs typed on the command line.

  A test on the fake chain drives the attack: two miners serve the
  hostile offer, the client accepts, its second wallet challenges, a
  miner announces the offer and a lone juror re-executes it. Before this
  change the jury convicted the miners; now it upholds them and pays
  them. A second test shows the offer refused before any claim.

- compute a juror's vote commitment without the endpoint ([6c183ec](https://github.com/yohimik/dispat/commit/6c183ec4e2a046eaac41bbabc74e094828ad7884)) (by yohimik, Claude Opus 5.5)
  CommitVote asked the RPC endpoint for the vote commitment with an
  eth_call carrying the vote's digest and its journaled salt, then signed
  whatever came back. The provider learned a sealed vote during the
  commit window, and a wrong answer made the vote unrevealable, which the
  jury charges as absence.

  The client now computes DispatJury.voteCommitment itself,
  keccak256(abi.encode(chainid, jury, jobId, round, juror, digest, salt)),
  as it already does for a miner's result commitment. The salt leaves the
  process only with the reveal.

- keep the scan cursors 64 blocks behind the chain's head ([c7f2109](https://github.com/yohimik/dispat/commit/c7f2109d8e964532637c5964efe61e74b9eecbd6)) (by yohimik, Claude Opus 5.5)
  The juror pool and turnout cursors moved to the head after every scan.
  An endpoint whose log backend lags its head answers an empty page for
  the latest blocks, and a reorganisation can replace them; either way
  the events of those blocks were never read again.

  The scans still read up to the head, but the journal keeps only what
  lies 64 blocks or more behind it. Events of the latest blocks are kept
  aside, added to the answer, and read again on the next scan. This is
  correct under both a lagging provider and a reorganisation up to 64
  blocks deep, which a check of the last block's hash is not: a lagging
  log backend serves an empty page for a block whose hash still matches.
  A steady-state scan still costs one page.

- start the juror pool and turnout scans at the marketplace ([ea2e255](https://github.com/yohimik/dispat/commit/ea2e2551b9a611009daad67af16b780bb516b5c5)) (by yohimik, Claude Opus 5.5)
  The first juror pool and turnout scans read 256-block pages from block 0
  and saved their cursor only after the whole range, so on a real chain a
  deadline, a rate limit or a restart threw every page away and the next
  scan started at block 0 again.

  Both scans now start at the marketplace's creation block, found by a
  bisection of its code at past blocks (its stake vault is created and its
  jury attached in the same transaction), and save their cursor after
  every page. An endpoint that refuses past state leaves the start
  unknown: the scan reads from block 0, keeps its pages, and moves up to
  the creation block once an endpoint answers. A transport failure during
  the bisection fails the scan instead of guessing.

- open a sweep's return listener while its plan is computed ([59d53f3](https://github.com/yohimik/dispat/commit/59d53f3947b188db69da5d38b47af69461236e50)) (by yohimik, Claude Opus 5.5)
  A distributed sweep opened its return listener, and its git described the
  mailbox stores, only after the plan was fixed: 21 to 26 ms from "plan fixed"
  to the first probe, with 17 git processes on that path. The first node now
  starts one goroutine when the run identity is made ahead: it reads what the
  first mailbox writes describe (PrepareRemoteWrites, which writes nothing and
  judges no URL remote) and opens the listener once the identity is durable.
  The sweep takes the listener where it opened it before; nothing signed is
  written earlier, and the listener is still open before signed preflight. A
  plan that fails, or an interrupt, closes it on the sweep's return. A local
  run opens none.

  The goroutine logs that the listener started only after a bind that
  succeeded. A bind that fails is a debug line with the error, the endpoint
  and the listen address; the sweep reports it once, at error level, when it
  takes the listener.

  The goroutine's work stops when the sweep stops. It runs on a context that
  the sweep's close and an interrupt both end: the describing git processes
  end, and a goroutine that has not bound yet does not bind, also when the
  stop lands while it waits for the identity. The close still waits for the
  goroutine and closes what it bound.

  A panic on the goroutine ends in the sweep's error. It is recovered and
  logged at error level, with its stack at debug level, and the sweep returns
  through its defers, which close a listener bound before the panic and
  retire the identity.

  A mailbox path is warned about only when a write reaches it. A path that
  is no repository when it is described ahead is a debug line and is judged
  again by the first write, which warns as before; a run whose plan fails
  says nothing about a mailbox it never used.

  Counters (long compilation, trace): git processes between "plan fixed" and the first mailbox write go from 17 to 4, and that span from 21.1 to 26.0 ms to 13.8 to 15.9 ms. The processes are moved, not removed: from process start to the first mailbox write there are 34 on main and 32 with this change; the rest now run while the plan is computed.

  First build start, paired against the base revision (3 passes x 5
  repetitions): long compilation 182.3 ms to 173.5 ms, per-pass deltas -8.8,
  -11.9 and -10.5 ms; wide compilation 208.4 ms to 200.1 ms, deltas -0.3,
  -8.3 and -13.0 ms. Windows: long 8419.6 to 8410.1 ms, wide 2688.6 to
  2674.6 ms. No checked cell was worse than its pass-to-pass spread.

- finish a cache repair a fetch left half done ([aa38014](https://github.com/yohimik/dispat/commit/aa380146773875fe0ae31081d3935c515df39af6)) (by yohimik, Claude Opus 5.5)
  A node's cache that git writes fetches into ran a failed fetch once more
  after it removed the loose files git named, and removed the files that
  second run named for the next fetch. That next fetch was a plain one: it
  told the mailbox it held the commits above the removed objects, so the
  mailbox left them out, and the fetch answered success and set its ref
  onto a tip git could not read. Two cut trees below a held commit were
  enough.

  The objects a fetch removed and did not see come back are now kept on
  the handle, and later fetches of the cache are refetches until they are
  readable again, from git 2.36 on. A refetch sends everything the fetched
  refs reach, so its success holds them whole. An object the fetch removed
  itself must be back for it to succeed, as before. Without --refetch an
  object an earlier fetch removed fails each fetch, naming the cache, the
  object and its file, until it is back.

  A refetch that succeeds without such an object shows that its refs do
  not need it. One walk of every object the cache's refs reach then tells
  whether any held ref does. If none does, the object is forgotten with
  one warning naming it and the refs of the fetch that removed it, and
  later fetches are plain again: before, an object that never came back
  made every later fetch a refetch of everything, for the life of the
  handle, with a debug line only. A later fetch whose tip needs it brings
  it or fails. While a held ref reaches it, a plain fetch could leave it
  out under that ref and answer success, so the refetches go on, with one
  warning. The walk runs only after a refetch, never on a fetch with
  nothing to repair.

  git names one damaged file per run, so a fetch over several cut files
  failed once per file. It is now run again while each run names a file it
  removes, at most 8 times, and one FetchRefs repairs them all: 4 cut
  files of every kind cost at most 5 git fetches and no failed call. git's
  words for a loose file whose content does not hash to its name, "hash
  mismatch", are read too. The id-less "invalid object type" is not: it
  names no file, and no crash leaves a valid stream of an unknown type.
  A fetch with nothing to repair still starts the same git fetch as any
  repository's, and an ended fetch of the cache removes its ref locks as
  any other's.

- refuse a loose object file with bytes after its stream ([0049347](https://github.com/yohimik/dispat/commit/0049347b99e86a8bf8245fd3e45413183d5546a3)) (by yohimik, Claude Opus 5.5)
  A loose object file that inflates to its whole object and goes on after
  the zlib stream counted as holding the object, because the checks read
  the inflated stream and never the rest of the file. git streams a blob
  without looking past the stream, but where it reads an object whole, a
  tree or a commit, and in fsck and index-pack, it refuses such a file as
  garbage at the end of the loose object. So a write into a repository or
  a fetch into a checkout could answer nil and set a ref onto an object
  git cannot read. The checks now also require the file to end where the
  stream ended, the stricter of git's two rules: such a file is handled
  as any other that does not hold its object, so the write goes to git
  and fails as git's does, and a node's cache writes the object again.
  The whole-commit check of a copy's boundary now reads the file with
  the same parser as the cache's check, without asking for its size, as
  before. A read that fails after the stream counts as a read error, not
  as the end of the file.

- write a cut loose object in a node's cache again ([46e4bbc](https://github.com/yohimik/dispat/commit/46e4bbc11a7e3180f2713aa732637da92ca58656)) (by yohimik, Claude Opus 5.5)
  A loose object file in a node's own cache that is not the whole object
  of its name, such as the empty or cut file a power loss after an
  unsynced copy leaves, made every later fetch of that object fail: the
  writer left the write to git, and git keeps such a file and fails too.
  The cache is dispensable and is validated against the whole identity of
  what it holds, so a regular file there that fails that check is now
  replaced, in one rename, by the object the fetch read and verified. The
  warning, with the object's id and what was wrong with the file, is
  logged once the rename is done. When the rest of the write still goes
  to git, for an object held in a pack or any other reason, the unheld
  files are replaced first, and flushed for a synced write, so git then
  finds them whole. Any other store ends its look at the first file that
  leaves the write to git.

  A fetch git writes into the cache, for a mailbox named by a URL, a
  store whose settings or platform leave its objects to git, or a fetch
  handed to git fetch, runs as it does for any repository. When git fails
  naming loose files of the cache's own store that do not hold their
  objects, in any of its phrasings, the files are removed and warned
  about, and the fetch is run exactly once more, with --refetch from git
  2.36 on, so objects below the commits the cache holds come again, and
  with fetch.unpackLimit=1, so git keeps the pack and reads every object
  it receives that the cache holds, a blob too. An object it removed that
  is still not readable then fails the fetch with the cache, the object
  and the file named; files the second run names are removed for the next
  fetch. At most 8 named objects are repaired per failed fetch, ids of the
  other hash length are ignored, and the work stops when the context
  ends. A file is judged through one open handle and removed only while
  its name still names that file; a whole file, a folder, a link, a file
  in a linked fan-out folder and a file that could not be read are kept,
  and the fetch fails as git's does. The mark covers only a store inside
  the cache's folder, compared as absolute paths, so a relative
  --state-dir works; a GIT_DIR or GIT_OBJECT_DIRECTORY that names another
  store is logged at debug and left alone. The worker makes --state-dir
  absolute once.

  A fetch with nothing to repair starts the same git fetch with the same
  settings as before, and git unpacks a small one and keeps no pack. So
  git names a damaged loose file only where it reads it: a commit or tree
  the fetch brings, or any object of a fetch git keeps as a pack, 100
  objects or more by default. A damaged blob that a small fetch brings
  again is not read by git, and the fetch succeeds as before.

  The first node's repository and the mailbox are not node caches and
  keep failing as git does. Three cases stay open and the docs name them:
  that blob, a damaged object below a commit the cache already holds that
  no fetch reads, and an object the node writes itself through git in a
  store left to git.

- declare a back link at the path the peer roster asks ([9b6bf86](https://github.com/yohimik/dispat/commit/9b6bf8659e672fd9e18133fd62bf95c28675a631)) (by yohimik, Claude Opus 5.5)
  `dispat compute --write` declared the other half of a new link at
  `.links/<linker>` inside the peer, whatever path the peer's own roster
  stated for the linking repository, while the forward half already used
  its owner's roster path. The back link now uses the peer's roster path:
  from the composed workspace when the peer is in it, and from the peer's
  checkout when compute has only just created it. A checkout whose
  configuration cannot be read keeps the fleet default, as before.

- author a commit in a peer without its fleet links ([be3e1aa](https://github.com/yohimik/dispat/commit/be3e1aac7c8fb1cc6ae245912411555f81cfe55d)) (by yohimik, Claude Opus 5.5)
  `dispat commit -m` in a plain clone of a linked peer was refused with
  E330, because every configured command composed the fleet first and the
  clone's links were never initialized. Authoring a commit checks the
  message against this repository's own parser settings and runs git
  commit here, so it now skips composition, the way `diagnostics` does.
  It also no longer prints the "releasing this repository alone" line
  under `--polyrepo=false`. The per-package `commit` step and every
  planning command still compose the fleet and still refuse a link nobody
  materialized.

- warn about a roster peer no fleet link reaches ([c631537](https://github.com/yohimik/dispat/commit/c631537db1492a010efe76b10f18df8398e797cc)) (by yohimik, Claude Opus 5.5)
  A run composes only what the fleet links reach from where it started,
  and a roster peer outside that was left out without a word: `status`
  and `release` said nothing, and a release started on the unlinked side
  of a one-sided link released with `^` without reaching its consumer.
  Every command that composes a linked fleet now warns once per roster
  peer it left out, naming the peer, the repositories whose roster states
  it and the entry, and pointing at `dispat compute`. The run still goes
  ahead. A peer excluded through repositoryOverrides, or one a link
  finding already names, is not reported twice.

  The warning carries no diagnostic code: SPEC.md lists the fleet
  findings (W332, W333) in its registry, and a new code would change it.

- accept an ssh account in a fleet link url ([a8b972c](https://github.com/yohimik/dispat/commit/a8b972c79a04ac0f0ceca8a5283cda1212d0d6ab)) (by yohimik, Claude Opus 5.5)
  A roster URL spelled `ssh://git@host/path`, the form hosted remotes
  use, was refused because it carries a user part, while the scp form
  `git@host:path` passed. A bare ssh account names who logs in, not a
  secret, so both spellings are now accepted, by the rule an execution
  endpoint already follows. Refused, with the URL redacted: a password, any
  user part of an `https` URL (where a token is pasted), and a URL with a
  scheme that cannot be parsed, which used to pass unchecked. The compute
  and linked-repositories pages said "username and password"; they now
  state the rule.

- select a space with the default root in a composed workspace ([3234aa8](https://github.com/yohimik/dispat/commit/3234aa88fb2a426cc1b8cbc2215fe7b23d18c229)) (by yohimik, Claude Opus 5.5)
  `--space` selected nothing in a linked fleet or a control repository
  unless `--root` was absolute: `dispat status -s <space>` at the entry
  root exited 1 with "matches no configured space", even for the entry's
  own space, and so did `release`, `preview`, `run`, `for`, `if` and
  `compute`. The space folders of a composed workspace are absolute while
  the default root is `.`, and relating the two failed with the error
  dropped. Both sides are now made absolute first, and a folder that still
  cannot be named from the root is reported instead of skipped silently.
  compute's file names use the same rule, so they no longer fall back to
  absolute paths under the default root.

  The integration harness passes an absolute `--root` to every call, which
  hid this. It gains `CommandHere`, which runs from the repository root
  with no `--root`, and each command family is now covered that way in a
  fleet and in a single repository.

- keep a dependency on a peer that is not linked yet ([a57935a](https://github.com/yohimik/dispat/commit/a57935a1aa4f55eb847c0bf8828feb42df24f912)) (by yohimik, Claude Opus 5.5)
  On a fresh fleet, `dispat compute` proposed removing a cross-repository
  dependency next to the link that would bring its provider, and
  `--write` deleted it. The provider lives in a roster peer this checkout
  cannot read yet, so its absence proves nothing. compute now keeps a
  declared dependency whose provider is missing while any roster peer is
  not composed, and says so at info level naming the peers. The preview,
  `--check` and `--write` agree: only the link is proposed. Once every
  roster peer is composed, a provider nobody holds is proposed for removal
  as before.

- queue longest-path-first nodes in a heap, not a sorted slice ([ff1275a](https://github.com/yohimik/dispat/commit/ff1275a8394c29f9528340845937232bd57e7385)) (by yohimik, Claude Opus 5.5)
  A `dispat run` sweep that starts the longest chain first kept each
  class's ready nodes in a slice in launch order and placed a node by a
  binary search, then moved the queue's tail to insert it. A node that
  became ready ahead of many waiting ones moved all of them: on a frontier
  of 32 000 roots ahead of one chain, every other node a single slot hands
  out is a chain node that goes to the front. Under the race detector the
  drain took 127 ms for 8 000 roots, 1.54 s for 32 000 and 6.16 s for
  64 000.

  The nodes behind the last waiting node that needs more than one slot now
  wait in a binary heap keyed by path length and by the order they entered
  it, so equals keep the order they became ready in. When a heavy node is
  queued, it and every node the heap would hand out before it move, in
  that order, to the fixed part ahead of the heap, so nothing that becomes
  ready later overtakes them, as before. Inserting and taking a node cost
  a logarithm of the heap; neither allocates once the slices have grown.
  The unordered queue still appends and takes from the front.

  The order nodes are handed out in is the old one: the old queue is kept
  as a test reference, and 1 000 random graphs with heavy nodes, two
  classes, budgets up to four and a seeded order of completions hand out
  the same sequence from both; Drain on one slot matches the reference on
  1 000 more. A replay of what one-slot Drain asks of the queue on 2 000
  roots eight times against 16 000 once must take less than three times
  as long: the heap measures 1.2 to 1.4, the old queue 6.4 to 14.0 and
  fails it in 100 of 100 runs.

  Under the race detector the drain now takes 78 ms, 397 ms and 827 ms for
  8 000, 32 000 and 64 000 roots, and
  BenchmarkDrainLongestPathFirstWideFrontier ordered goes from 1.81 s to
  438 ms (median of 5). Without it the benchmark is unchanged, interleaved
  nine runs each: ordered 65 to 64 ms, plain 41.5 to 38.6 ms.

- build with Go 1.27 ([a479b20](https://github.com/yohimik/dispat/commit/a479b20df78b4af492a39be076cd03e6a0c07b75)) (by yohimik, Claude Opus 5.5)
  The module's go directive and the release Dockerfile's GO_VERSION move from
  1.26 to 1.27, so the six gc binaries, the smoke and bootstrap stages and the
  toolchain stage the TinyGo fork runs on all use the newest 1.27 patch. The
  fork at 0.43.0-net.2 accepts Go 1.27: it builds both tiny binaries and
  passes its Linux signal regression on it.

  The darwin binaries now need macOS 13 Ventura or later, which is the
  oldest macOS Go 1.27 supports.

- word a refused $ref from kit's typed refusal ([f1526ec](https://github.com/yohimik/dispat/commit/f1526ecebc7e06726113e76b3053767906eead7f)) (by yohimik, Claude Opus 5.5)
  kit config rc.2 reports a refused `$ref` value as a RefTargetError with
  a reason and an index, under the KeyError and RefError frames of every
  file that led to it. dispat's own wording is now built from that data:
  the chain is rebuilt frame by frame with the refusal at its end in
  dispat's sentence, as kit's conditional_test.go recipe shows, instead
  of finding kit's sentence in the rendered message and replacing its
  last occurrence. The refusal stays underneath, so errors.Is still finds
  config.ErrRefTarget and errors.As the key that held the value.

  A new table test pins all twelve sentences in full on Load, including a
  refusal inside a referenced file; it passes on main and on this commit.
  The test of the old text matcher goes with the matcher. The masking of
  object-shaped targets stays, so an object under `$ref` is still refused
  before kit reads it as a condition.

- move to the kit release candidates of 2026-12-26 ([e1de05f](https://github.com/yohimik/dispat/commit/e1de05f601ee6cfc618552f1ba268680dce2d5d1)) (by yohimik, Claude Opus 5.5)
  dispat now requires clock, config, graceful and logger at rc.2 and flags
  at rc.1; pubsub stays at rc.1. These versions build every error and
  options value through New... constructors and read it through methods,
  so the three production call sites and the mock clocks in the tests
  follow: PrepareEdits takes its path and edits in OverrideSettings, an
  UnknownKeyError names its key through Key(), the `$ref` rewording reads
  the refusal through KeyError.Unwrap(), and every clock.NewMock takes its
  start in MockSettings.

  Nothing changes for a user: every test that pins a sentence or a log
  line passes unchanged.

- remove a worktree only while no fetch runs in its repository ([6f1a15d](https://github.com/yohimik/dispat/commit/6f1a15d07dc6be6c965264f4acd453280ab76383)) (by yohimik, Claude Opus 5.5)
  A worktree removal took its turn in the repository beside fetches, on
  the belief that it never disturbed them. It does: `git worktree remove`
  deletes the worktree's record and then the empty worktrees folder, and a
  fetch's connectivity check lists every worktree, reads each record's
  commondir and resolves the path through it. When the record or the
  folder went away in between, the fetch died with "Invalid path
  '.git/worktrees'" (or ".../worktrees/<name>", or "failed to read
  .../commondir"). The first node runs its own tasks in worktrees of its
  repository and fetches the mailbox's replies into that same repository,
  so a reply fetched while the checkout of the task that had just finished
  was removed was lost and the sweep interrupted, as a race run of
  TestChoreographyCompiledSweepRunsFirstLocalThroughSignedBroker did on
  main. A worker's cache, which holds its task checkouts and receives its
  fetches, was exposed the same way, in every distribution mode.

  A removal now takes the turn alone, as an add or a prune does: it waits
  for the fetches running in the repository, and a fetch waits for it,
  within the process and, through the exclusive lock of the admission
  file, across processes. Its wait keeps its bound. The removal's own lock
  file is gone, since the exclusive admission lock already orders removals
  among themselves; a removal takes one lock file rather than two. No git
  process is added. The wait lines name the git command that waited.

- name the default compute topology chain ([12ade04](https://github.com/yohimik/dispat/commit/12ade04536ebd48015c7f02e1edb0deeaccaec42)) (by yohimik, Claude Opus 5.5)
  `dispat compute --topology` takes `chain` or `star`, and `chain` is the
  default. The value was renamed from `minimal`, which only the 1.11 release
  candidates shipped and nothing stores: the topology is read from the flag
  alone. `--topology minimal` is now refused like any unknown value, with
  exit 2 and an error that names the new spelling. The topology is checked
  before the Docker image pins rule, so `compute docker --topology minimal`
  gets the same pointer. Help text, the chain errors, the peer example and
  the tests use the new name.

- say in the help that hybrid and interpretation are experimental ([e4a8894](https://github.com/yohimik/dispat/commit/e4a8894873611c91b966e64df704db6342284d95)) (by yohimik, Claude Opus 5.5)
  The --distribution-mode help listed the three modes side by side. In
  the 1.11 line compilation is the supported mode and the other two are
  experimental, as the documentation now says, so the help says it too.

- forget copied closures once the packs of their store change ([ce02914](https://github.com/yohimik/dispat/commit/ce0291431d7b193114e3613b59b15f0c6dd71037)) (by yohimik, Claude Opus 5.5)
  A copy along a path push or fetch remembered for an hour the commits it
  had written whole, and a later copy stopped at one while the store could
  still read it. But `git repack -ad` drops unreachable packed objects at
  once, whatever their age. Once a run's branches were deleted, a loose
  child stayed readable while the history below it was gone, and the next
  copy set a ref on a grandchild whose history the store no longer held.
  The handle's long-lived object reader made it worse: it still answered
  for a remembered commit from a pack a collection had deleted, after `git
  gc --prune=now` from another process, or after a pack that a fetch
  through the same handle had read was dropped. git gc, the automatic
  maintenance, git prune and a repack that keeps or loosens unreachable
  objects left the history whole.

  A remembered commit now counts only while its loose file is there; the
  reader is not asked. The memo keeps the packs the store held at the last
  copy, a pack being an index with its data file as git reads it, and the
  pack folder's modification time, read from the handle that lists it. It
  is emptied, with a debug line, once the set changes in any way or the
  time differs. A copy that began before cannot remember into the emptied
  memo. A store that borrows objects, through objects/info/alternates or
  through GIT_ALTERNATE_OBJECT_DIRECTORIES in the environment its own git
  processes receive, gets no memo. Two cases stay outside, as the code and
  the docs say: a collection that drops objects while a copy is running,
  and a pack that two collections make and drop between two copies while
  the store's packs are the same before and after (none, or a pack a ref
  kept that comes back under the same name) and the folder's time, as this
  process reads it, has not moved.

  Loose writes, fetches and pushes that unpack their objects, and an
  automatic maintenance with nothing to do leave the folder's time alone,
  so a write on a remembered commit still starts one git process and
  writes three objects, and empties the memo on no copy. Checking the
  packs costs 2.9 µs with no pack, 8.7 µs with 8 and 48 µs with 64
  (BenchmarkLocalClosureMemoCheckPacks, median of 6).

- read configuration through kit's config library ([d7a2c34](https://github.com/yohimik/dispat/commit/d7a2c34dbbc97958fac35f5a5c5111183637a8cf)) (by yohimik, Claude Opus 5.5)
  dispat now reads, resolves and edits its configuration files with
  github.com/yohimik/kit/pkg/config v1.0.0-rc.0 instead of its own
  pkg/config module, and binds its overriding flags with kit's
  pflagbind. The dispat package no longer depends on config; the
  integration suite, whose public-API tests still import it, now names
  config itself, and the binaries the suite builds no longer list
  pkg/config in their coverage scope, so their builds stop warning that
  the pattern matches no package. The test process still covers
  pkg/config and still prints that warning for the black-box package,
  as before.

  A $ref that names no file keeps dispat's wording. kit also reads an
  object under $ref as a script condition, which dispat does not offer,
  so such an object is refused as a target that names no file, at the
  index it sits at, as before. An env key whose upper-cased name starts
  with DISPAT_ is still refused, dotless i included.

  What a user can meet that reads or behaves differently:

  - A number outside the platform int range is refused as "<key>: wants an integer in the platform int range", in JSON, YAML (9.3e18, .inf) and TOML (1e19), before the key's own ceiling.
  - An edit whose value is an untyped nil writes null; a typed nil slice still writes [] and a nil map writes {}.
  - An edit is refused when the file's bytes or mode changed after it was prepared, instead of overwriting the change.
  - An edit refuses a multi-document YAML file and a document with duplicate or case-colliding keys; loading still accepts both.
  - A NUL byte in an env name or value is refused when the file loads, at the root and in a space.
  - Edit resolution refuses a $ref cycle, where it returned a file, and names the whole chain when references nest too deep.
  - compute --write on a document that is itself a $ref writes a key its referenced file holds into that file, as the refs page documents; it wrote beside the $ref before.
  - compute --write on a document whose $ref is a list of one file writes a key that file holds into it, as for a single $ref; it wrote beside the $ref before.
  - compute --write refuses a key merged from several files of a document's own $ref list, as the refs page documents; a key no file or one file holds is still written beside the $ref.
  - A backup that cannot be written fails with "saving backup: <path> could not be replaced: <cause>".

- let the client settle a Sonic job before its miners do ([c2e5d55](https://github.com/yohimik/dispat/commit/c2e5d5571c6f2aacc35779a8793b7ede8b218ce6)) (by yohimik, Claude Opus 5.5)
  A miner sent accept as soon as its quorum was acceptable, at the same
  moment as the job's client, so each job paid once and also carried a
  reverted acceptance that cost gas.

  The client still settles at once. A miner now waits 30 seconds after it
  first finds the quorum acceptable, plus 15 seconds for each matching
  miner that committed before it, and settles only if the job is still
  open. A miner that cannot read its place waits as the last one, 60
  seconds, and keeps reading; within 20 seconds of the expiry every miner
  settles whatever its rank. A miner never settles a quorum its own reveal
  is not part of: it reads its place again at every poll, and says so once
  at info when that lasts past the last rank's time. Settling reads no
  event logs. One failed read of the job no longer ends the wait; the
  miner reads again until the delivery's deadline.

  A restarted miner's duty loop settles its journaled pinned job by the
  same rule, counting from its first check after the restart; a job its
  running delivery settles is left to that delivery. The loop checks every
  30 seconds, so a restarted miner's later ranks can fall due at the same
  check. A restarted miner's bonded job gets no fallback accept: its expiry
  holds the result. The fallback is logged at info, and once it is due the
  first five distinct failures are warned about once each.

  A test build can shorten the wait with the linker variable
  mining.settlementFallbackOverride, as it does the duty pauses.

- count a Sonic job the other party settled as paid ([e122b90](https://github.com/yohimik/dispat/commit/e122b9039a50cdfd1474c1b0c65bb618cb1fe3d7)) (by yohimik, Claude Opus 5.5)
  The client and its miners may all settle a revealed quorum, so two accept
  transactions could meet in one block: the second reverted, cost gas and
  was reported as an unconfirmed settlement.

  An acceptance now reads the job first and sends nothing when the job is
  already accepted with its digest, or held for a bonded job's challenge
  window. When its transaction fails or reverts it reads the job again, and
  a job settled with its digest is success, logged at debug as settled by
  the other party. A job paid with another digest, a job in any other state
  and a refusal on a job that is still open stay failures as before.

  The client also drops its opened record of a pinned job as soon as it
  sees the job paid, whoever paid it, instead of keeping it until the next
  run recovers it.

- give six log fields keys of their own ([d200374](https://github.com/yohimik/dispat/commit/d2003741daf159feea8965b4b37a934388a8932e)) (by yohimik, Claude Opus 5.5)
  Four debug and trace lines in execution logged the kind of a coordination
  message under "message", and two plan propagation traces logged the
  distance from the source package under "level". Each line then carried
  two keys of one name: a JSON reader that keeps the last one read the kind
  as the line's text or the distance as its severity, and one that keeps
  the first lost the field.

  The kind is now "messageKind", on "the attempt moved on", "the attempt
  ended before it could be withdrawn", "coordination branch advanced" and
  "assignment inspected". The distance is now "depth", the key the
  fixed-group traces in the same package already use, on "plan: propagation
  edge" and "plan: bump propagated".

  A test per line parses it with a duplicate-key check, and a test over
  the service's source refuses any log field keyed level, time or message.

### Authors

- yohimik
- GPT-6 (Codex)
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.19 (2026-12-25)

### Fixes

- make object folders once the first task starts, not at start ([9daeb16](https://github.com/yohimik/dispat/commit/9daeb16e285979f87e5b339e22eff68e0dfe5797)) (by yohimik, Claude Opus 5.5)
  A node made its loose object folders at its first poll, and the first
  node when its broker was attached. Both ran across the start of the run:
  the nodes' making took about 130 ms from 26 ms in, the first node's about
  30 ms just before the first claim, and the first build started 27 to 30 ms
  later than without it (n=12 each, long and chain). Most folders are first
  needed by the first settlement; the writes before it, a claim and a
  node's pickup, are a few objects that make their own folders.

  A node now starts the making when its first task command starts, and the
  first node when its broker accepts its first claim. An idle compaction
  still makes them again, and waits for a making still running before it
  prunes. A write that comes before they are all made creates each folder
  it lacks, as any write does. The line that says what a making came to
  names what started it.

- end a derivation's context before its result is taken ([b0104af](https://github.com/yohimik/dispat/commit/b0104af34743d6594433ecca8a956b5c684c71cd)) (by yohimik, Claude Fable 5.2)
  A derivation started ahead closed its done channel and only then ended its
  own context, so a join that had waited for it could see the context still
  live for a moment. The context now ends first. Push CI's race job caught
  the order in TestATakenDerivationReleasesItsContext.

- watch the slots a node's start-up recovery left held ([96c2466](https://github.com/yohimik/dispat/commit/96c2466caf70fd53d8566706c4a02d79159b0297)) (by yohimik, Claude Opus 5.5)
  Start-up recovery reads each held lease's run once, before the node takes
  work. A lease it could not settle then, such as a continuation intent
  whose proposal may have been sent, or one whose run it could not read,
  stayed held for the whole process even when the fence or the finality
  that settles it was signed a moment later: on a one-slot node the slot
  came back only at the next restart.

  Serve now hands the peer leases still held after that recovery, also when
  the recovery failed but the journal is readable, to the watch that already
  settles the leases of tasks whose Result could not be reported. It does so
  on the poll goroutine once the store is prepared and the cache claimed, so
  nothing reads or fetches before clearLeftoverRefs. The watch settles them
  with the start-up recovery's own evidence (exact finality, or a refusal or
  fence of a proposal never claimed), with its per-pass bound and its
  15-second cadence; their ledgers were just read, so the first pass waits
  for the cadence or an outcome event. A lease already watched keeps its
  entry. A node that holds none runs no watch, and the watch does not keep a
  node with an idle timeout from stopping, nor change its exit code: these
  are not this process's failures. Their own log lines say so.

  The docs say what a restart now recovers and what it still does not: the
  lease of a task whose result the earlier process never returned, whose
  cancellation only that node's acknowledgement settles.

- log a continuation's checkout and release once, by attempt ([7d1f934](https://github.com/yohimik/dispat/commit/7d1f934cf16d743f02712f4f190caaa82d314966)) (by yohimik, Claude Opus 5.5)
  Small corrections to the logs of "start a continuation's checkout at its
  reservation" and "settle an unanswered continuation by the signed
  ledger".

  - A continuation's checkout, started at its reservation before any claim
    exists, is traced before its materialization as "task checkout started
    at the continuation's reservation" rather than as being materialized
    while a claim is confirmed.
  - A checkout made again because the claim binds other repositories says
    so in reason, with the claimed and made repositories as name@snapshot
    fields instead of two printed structs.
  - A continuation released because the first node holds no receipt logs
    that once, at info, instead of also saying the first node did not
    answer; the ledger's own line stays for a lookup that failed. One the
    ledger grants by its claim after that answer logs "continuation
    granted by its claim in the signed ledger; the first node holds no
    receipt": the caller chooses the line for both outcomes.
  - The attempt's task folder and logger are computed in one place each,
    the logger with the run, task and attempt field constants.
  - The test of an unsigned not found on an unreadable ledger checks the
    error of its second settlement instead of dropping it.

- remove a stopped node's continuation checkout and remake one ([0876271](https://github.com/yohimik/dispat/commit/0876271c667e99c1c7eb1592890168d6b18641cd)) (by yohimik, Claude Opus 5.5)
  A continuation's checkout, started at its reservation, could outlive the
  node and fail the same attempt later. Serve did not look at the pending
  continuations once its poll loop returned. A node killed in that window
  leaves the folder, and its restart keeps every task folder while a lease
  is held, here the continuation's own intent. That attempt has no
  accepted claim, so it can be claimed again: the checkout made ahead then
  fails because the folder exists, and making it again failed too, because
  the worktree record of the folder the discard removed was still
  registered.

  Serve now discards the checkout of every continuation still pending
  before it waits for its tasks; that removal is itself waited for, and it
  waits for the checkout still being made. A start whose checkout made
  ahead failed expires the cache's worktree records after removing it, so
  the new add prunes first and succeeds.

  Tests: a node whose Serve stops removes an undecided continuation's
  checkout, which fails without the call in Serve; a restart with the
  killed node's slot journal keeps it; and an attempt whose folder an
  earlier process left runs, failing without the expiry.

- let a node whose result went unreported still stop when idle ([1f08ab5](https://github.com/yohimik/dispat/commit/1f08ab5d161a6d2ed0480a3b7b6af0ab3bfb95a6)) (by yohimik, Claude Opus 5.5)
  Since "release a failed return's lease once its finality is signed" a
  task whose Result could not be reported waited on its own goroutine for
  its lease's signed finality. The task stayed in flight, so a node
  started with --idle-timeout never went idle and ran until it was
  signalled, as when a release job is cancelled while a worker builds.
  Meanwhile it kept the task's checkout on disk, said nothing at info, and
  replayed the run's whole ledger every 15 s for each such task.

  The task now ends at once: its checkout is removed as before that
  commit, and it hands its lease to one watch the node keeps for all such
  leases. The watch warns once when it takes a lease, reads the runs'
  signed ledgers on a feed finality event naming a watched pickup and at
  least every 15 s, and replays them only when a ledger's tip moved since
  its last read. It releases a lease once its exact signed finality is
  there (SPEC 28.4), as a restarted node does, and logs each end and why:
  settled, or the node stopped serving with the lease left for its next
  start. Each pass is bounded by the poll timeout, as the start-up
  recovery is, so a read that hangs leaves the leases to the next pass.
  Nothing it watches counts as in flight, so a node with an idle timeout
  stops as it did before it, and exits 1 for the unreported result, as it
  did; without one it keeps the lease until the first node signs the
  task's end or the node is stopped. Only this case is watched: a result
  left unreported after a panic, by a granted continuation that was not
  started or by a cancellation that could not be acknowledged, and a
  lease of an earlier process, still wait for the next start, and the
  docs say so.

  The tests run the real task start and poll loop with a Result whose
  report fails: the task ends with its checkout gone and its lease
  watched, and the loop stops as idle with the lease still held. Either
  fails with the wait put back on the task goroutine, and the first with
  the call removed. Serve returns when the node stops with a lease still
  watched, which fails with its wait for the node's goroutines moved
  before it ends the serving context, and a pass that hangs on the slot
  journal's lock ends at its bound. The one-slot test now goes through
  the watch and checks that a wake with an unmoved ledger reads only its
  tip.

- stop waiting for a discarded checkout when the context ends ([3a70f10](https://github.com/yohimik/dispat/commit/3a70f10a8e7ede97e5609ed70db8923fdaa1a9a0)) (by yohimik, Claude Opus 5.5)
  A checkout made ahead and a task's start waited for the removal of a
  checkout discarded aside at the same folder whatever their context: a
  removal that hung held them, and the node's stop, for as long. A
  checkout ahead whose context ends now makes nothing and leaves the
  folder to the start, and a start whose context ends fails before it
  materializes; its cleanup still waits for that removal before it
  deletes the folder. Both wait through one helper, which takes a folder
  with nothing discarded as free before it looks at the context, so a
  checkout ahead under an ended context still judges the configuration
  and says why it stopped.

- answer a kept object only while its file is a regular one ([59aa91a](https://github.com/yohimik/dispat/commit/59aa91aa2528272cd4636ab30dfbff325483309d)) (by yohimik, Claude Opus 5.5)
  An object kept in memory was answered while its loose file had the
  size it was written with; a symbolic link or other entry of that size
  in its place passed too. It must now still be a regular file.

- wake only the git invocations that may take their turn ([172c46c](https://github.com/yohimik/dispat/commit/172c46cb90f76a79fc105a4665831403929a2cf5)) (by yohimik, Claude Opus 5.5)
  A change of a repository's worktree turn woke every waiting invocation,
  so n waiters cost n squared wake-ups; it now wakes those that may enter
  after it. The turn is also given back on a panic, a lock file that
  cannot be locked is said as a warning, since other processes are then
  not kept out, and the test of the order of arrival waits for each
  waiter to be queued instead of resting on a 100 ms wait.

- say what a worktree's pre-delete did, and recover from it ([9e3a3d8](https://github.com/yohimik/dispat/commit/9e3a3d874db7d00ed781b46a64eb487369fc2edb)) (by yohimik, Claude Opus 5.5)
  The deletion of a worktree's files before its removal waits for the
  turn now says at trace level how many entries it deleted and how long
  it took, stops between entries once its context ends, and answers the
  entries it could not delete instead of dropping them.

  A removal refused after that leaves the folder holding only its .git
  file, with its record. Every caller deletes the folder then, and so does
  the start of a node, but git refuses to add a worktree again at a folder
  it still records. A task checkout now prunes before it adds unless the
  records are known to be current, so a checkout made again at that
  folder, in the same process or in the next one, is added.

- make the node's object folders again after compaction ([55336d9](https://github.com/yohimik/dispat/commit/55336d9a4ae2599e763ac282c272967979e78cd1)) (by yohimik, Claude Opus 5.5)
  A node makes its loose object folders ahead once per Serve, at its first
  poll. Its idle compaction prunes every unreachable object, and with
  them each folder it empties, so after the first compaction the node's
  transactions paid for creating those folders again.

  After a successful compaction the node now makes them again, once the
  making started before has ended, under the same Serve context.

  The test serves a task, compacts the idle cache and finds all 256
  folders made again; before, the compaction left them removed.

- release a failed return's lease once its finality is signed ([a038349](https://github.com/yohimik/dispat/commit/a038349547d5c9f23d378ef7f6ecfddcf8c89f19)) (by yohimik, Claude Opus 5.5)
  A task whose Result could not be reported kept its node slot lease, and
  its share of the run's budget, until the next Serve start recovered it
  from the retained ledger, so a one-slot node reserved nothing more until
  it was restarted.

  SPEC §28.4 keeps that lease until the pickup's exact signed finality,
  so the node does not release it earlier. Instead, while it serves, the
  task keeps resolving that one lease exactly as a restarted node does:
  the recovery reads the run's retained signed feed for it alone, on each
  finality event of the feed naming the pickup and at least every 15 s,
  and releases it once its terminal or retry-ready event is verified. No
  other lease is read, since each belongs to a task still running. The
  wait ends with the poll loop and leaves the lease durable for the next
  start; a task claimed outside Serve does not wait.

  The test has a one-slot node whose Result was accepted with no signed
  decision: the lease stays held and the slot reserves nothing; once the
  decision is signed the serving node releases it, with no restart and no
  hand settlement, and the slot takes the next task.

- settle an unanswered continuation by the signed ledger ([1ad85ba](https://github.com/yohimik/dispat/commit/1ad85ba128711ff686836a6c8d4329513c50fc3c)) (by yohimik, Claude Opus 5.5)
  Once the finished task's package was settled (or the run sealed), a
  continuation whose receipt lookup came back not found was released as
  unanswered on that unsigned 404 alone. The first node may have carried
  the claim in the settlement transaction and lost only the receipt, so
  the node released a slot the ledger still charged to a running target.

  The not found answer now settles nothing by itself: the node reads the
  signed ledger at a head at least as new as the settlement, as it does
  when the lookup fails, and is granted by its claim there or released as
  unanswered only where the settlement did not carry it. A ledger it
  cannot read leaves the continuation pending for the next poll.

  The tests show a 404 while the ledger carries the claim being answered
  as granted (it was released before), one where no settlement carries it
  still being released with the ledger cursor as evidence, and a node with
  no readable ledger keeping the continuation and its slot.

- empty only worktrees git itself records ([b131369](https://github.com/yohimik/dispat/commit/b131369c240cc556bcde2012e37c2f56627ff998)) (by yohimik, Claude Opus 5.5)
  The pre-delete before `git worktree remove` trusted a folder whose
  .git file named any record that pointed back at it. It now also asks
  that the record sit in the repository's own worktrees folder, takes
  only a lock file that is not there as proof of no lock (a lock that
  cannot be read leaves the files to git), and resolves a gitdir record
  written relative to its record folder, as git 2.48 can write it.

- start a continuation's checkout at its reservation ([b3c5817](https://github.com/yohimik/dispat/commit/b3c58173854852cf39faa3a65becdb822335bae5)) (by yohimik, Claude Opus 5.5)
  A continuation's task checkout was started only once its claim was
  granted and verified, beside the push of its pending ref. The worktree
  add of 5 to 7 ms outlasted that push, so the command waited for part
  of it in every hand-off of the chain, wide and long cells, while the
  node had nothing to do for the 25 ms the first node took to answer.

  The checkout is now started on its own goroutine as soon as the
  continuation's lease intent is reserved, from the finished task's
  snapshots, which are the inputs a continuation binds unless the first
  node binds others. At the start the checkout made ahead is used only
  where the verified claim names the same folder, package and frame and
  the same repositories; anything else discards it aside and checks out
  again, logged at debug with the reason. A continuation that is refused,
  left unanswered or never sent discards its checkout off the poll
  goroutine. A killed node's checkout stays while its journal holds the
  continuation's lease; the start-up cleanup clears it only when no lease
  is held, and a later commit removes it on a clean stop and makes it
  again for its attempt. Nothing of the task runs before the claim is
  verified and its pending ref pushed, and the decline rules are
  unchanged; a checkout made ahead that failed is made again at the start.

  Measured against its parent on origin/main fe3e46e9, on a quiet machine
  (inside the shared quiet lock), compilation mode, trace level, n=5 per
  cell. Turnover is the median time from a task's end to the next
  command's start on its node over every hand-off of the five runs; wall
  is the median run time.

    cell    turnover ms     wall s
    chain   44.8 -> 41.5    2.031 -> 2.005
    wide    60.3 -> 56.7    2.784 -> 2.753
    long    58.2 -> 55.8    8.474 -> 8.469
    ladder  76.9 -> 75.4    5.607 -> 5.605

  The ladder cell has no continuation (its joined successor is not ready
  when its predecessors finish), so its change is noise: the final head
  measures 76.7 ms there. In chain the command now starts 1.4 ms after
  the claim, against 5.9 ms before. The wall times are within their
  noise.

- redact a node's started endpoint as every endpoint is ([7dd4346](https://github.com/yohimik/dispat/commit/7dd434653e0a48674af6c7a899f984a3f1a37dbb)) (by yohimik, Claude Opus 5.5)
  The line a node starts with rendered its mailbox endpoint through
  RedactURL, which leaves the scp-like form alone, so a query or fragment
  written after host:path, which the endpoint check accepts, was logged as
  written. It now goes through RedactEndpoint, the one way an endpoint is
  written into a message or log line elsewhere.

- say that a removal refused its turn waited and was not run ([f65d1d2](https://github.com/yohimik/dispat/commit/f65d1d2bbf3f65685d7fcceaf0032f84ee311604)) (by yohimik, Claude Opus 5.5)
  A worktree removal whose wait for its turn reached the bound answered
  only "context deadline exceeded", which W244 then logged as if git had
  been slow. Its answer now says that the removal waited the bound for its
  turn in the repository and was not run, and still wraps the deadline. A
  refused invocation is logged at debug as not run, and no longer counted
  as a git process started.

  Two parts had no test that would fail without them: that a refused
  removal starts no git process, and that the in-process turn alone
  orders removals among themselves, which the lock files hid in a
  repository; the removal order test now also runs in a folder without
  lock files. The admission's description names everything it orders, and
  enter, which nothing outside the tests called, is gone.

- remove a discarded checkout off the poll path ([3bc7bf7](https://github.com/yohimik/dispat/commit/3bc7bf76e3f52f895caa22be8dda5e291af68c2a)) (by yohimik, Claude Opus 5.5)
  A returned claim that started no command removed its checkout ahead on
  the poll goroutine, on a context nothing cancels: it waited for the
  checkout's materialization to end and then for its removal, which now
  waits for the cache's worktree turn and can wait behind a queue of adds,
  up to a minute, while the node polled nothing.

  The checkout is now discarded on a goroutine of its own, which the node
  waits for before it stops, as it does for a task. A later claim of the
  same attempt that materializes into the same folder, ahead or at its
  start, waits for that removal first.

- empty a worktree before its removal waits for the turn ([9c6fb2e](https://github.com/yohimik/dispat/commit/9c6fb2ec9e63d0b6e649ae0648ab5b4f16975dd2)) (by yohimik, Claude Opus 5.5)
  `git worktree remove --force` deletes a checkout's files itself, inside
  the repository's turn, where it keeps the next worktree add out and,
  through that waiting add, every fetch that arrives after it. Measured
  with git 2.47 in a container, removing a checkout took 2 ms empty, 8 ms
  with 1000 files of build output, 60 ms with 10000 and 400 ms with
  50000; for that long a node's mailbox fetches waited.

  A worktree this repository added, unlocked and whose `.git` file points
  into the repository's own records and back, now has its files deleted
  first, outside the turn, all but that `.git` file; git then removes the
  record and an almost empty folder, as it does an empty checkout in about
  2 ms. Anything else is left for git to judge as before.

- take a removal's own lock file before the admission file ([f8fbf7a](https://github.com/yohimik/dispat/commit/f8fbf7a3881fff77b13ac64109a4c637e0a22701)) (by yohimik, Claude Opus 5.5)
  A removal took the repository's admission file shared and then waited,
  for up to a minute, for the removal file another process's removal
  held: all that time no third process could add a worktree or prune,
  although the waiting removal was not running. It now takes the removal
  file first; only removals take that file, so every invocation takes the
  two in the same order.

  A lock file that cannot be locked now keeps the in-process order alone
  for what that file orders, and the other file is still taken. Which
  file failed and what it orders is said once per file at info level
  rather than once per repository at debug level, and a wait for a lock
  file that the context ends is traced as a wait for the turn is.

- admit worktree adds and removals in the order they arrive ([5832989](https://github.com/yohimik/dispat/commit/58329899d0c37779c10d39bc991384032a441653)) (by yohimik, Claude Opus 5.5)
  A removal entered its repository's turn only while no add ran and none
  waited. With the slot hand-over a finished task removes its checkout
  beside the next task's add, so a node whose adds follow each other
  without a break admitted no removal until they stopped: in a simulation
  with real git and two or four slots of empty tasks every removal was
  still waiting when the adds stopped, and past a minute each would have
  been refused, with no prune after it.

  The turn now admits waiters in the order they arrived: one enters once
  nothing running keeps it out and no earlier waiter it may not run beside
  is still waiting. A waiter so waits only for what ran or waited when it
  arrived, never for a later one, and no add, removal or fetch can be kept
  out by the others. A fetch still waits for an add that arrived before
  it.

- release a continuation left unanswered once its result settled ([91b5753](https://github.com/yohimik/dispat/commit/91b57532a5904621c39516fbac387a34bee314f0)) (by yohimik, Claude Opus 5.5)
  A continuation whose submission ended without an answer was settled
  only by its receipt, or by the ledger when the first node could not be
  asked. A live first node that answered it held no receipt left it
  pending for good, holding its slot and lease intent, even after the
  finished task's package settlement, the one transaction that could have
  admitted it, was in the signed feed without it.

  SPEC §28 has a continuation that is refused, left unanswered or fails
  the node's verification release its own intent. Once the finished
  task's package settlement or the run's seal is in the feed, read before
  the lookup so the first node answers from a ledger at least as new, a
  not-found answer now releases the continuation as unanswered against
  the feed's head.

- copy a ledger transaction's objects from the bytes just written ([ae61b00](https://github.com/yohimik/dispat/commit/ae61b00953c3d50d233a22548512b54fdd227b35)) (by yohimik, Claude Opus 5.5)
  The first node writes each ledger transaction's records into its own
  store and then copies them into the canonical mailbox when that is a
  repository on this machine. The copy walked the new commits back to the
  mailbox's ref tips reading every object, and the parents it compares
  against, through the store's shared reader, one round trip each: a
  silent 2 to 3 ms between the last record written and the mailbox write
  in each package settlement transaction of the long cell.

  A handle with a remote that is a repository on this machine now keeps
  a copy of the content of the objects of the messages it wrote as loose
  files (at most 1024 objects and 4 MiB, oldest dropped first), and the
  copy's
  walk reads an object it finds there from memory. Every object it reads
  is still hashed and refused unless it hashes to its own name, whichever
  way it was read, and the walk, its boundary and the ref transaction are
  unchanged.

  Memory answers an object only while its loose file is still in the
  store with the size it had once written: one the store lost since (a
  prune) or whose file was cut short is read from the store as git push
  would read it, found missing or corrupt, and nothing is copied, so a
  pickup whose result was collected is still refused conservatively. A
  file damaged without changing its size is the one case where memory
  answers and git push would refuse; the configuration page says so.

  Measured against its parent on a quiet machine (inside the shared quiet
  lock), compilation mode, n=5 per cell. Turnover is the median time from a
  task's end to the next command's start on its node over every hand-off of
  the five runs; wall is the median run time. Binaries built from the
  commits before the rebase onto 808e0b38, which only moved the two worktree
  commits and two gitx fixes under them.

    cell    turnover ms     wall s
    chain   48.1 -> 46.2    2.076 -> 2.048
    wide    61.3 -> 59.6    2.756 -> 2.744 (n=4)
    long    63.3 -> 61.5    8.524 -> 8.498
    ladder  82.9 -> 78.4    5.633 -> 5.610

  The wide cell lost one run of five on this commit to the worktree
  add beside a removal (E227) that 3bfbff29 fixes on main.

  Touches local_object_copy.go (readForComparison only) and
  transport_message.go of the path-mailbox transport.

- make a node's loose object folders once its stores are ready ([96b24e2](https://github.com/yohimik/dispat/commit/96b24e26cc6b5a247e50bdf17e3ac3c8453d9f7d)) (by yohimik, Claude Opus 5.5)
  The execution trace of the chain cell shows each node making about 270
  loose object folders in the run, 60 to 70 ms of mkdir, nearly all while
  it fetched the canonical branches into its fresh cache, on the way from
  an answer to the command it starts.

  A node now makes the folders its cache, its mailbox's store and that
  mailbox's own store (a repository on this machine) lack on a goroutine
  of its own, once, as soon as its first poll has prepared those stores (a
  fresh node has none before); Serve stops it and waits for it once
  polling ends. As for the first node, a store only git may write, or one
  the object copy would not write into, is left alone, and an object
  written into such a folder is synced with its store directory as before.

  A pass that made nothing is not logged as made, and one stopped part
  way is logged as stopped rather than with its partial count; the first
  node and the nodes log through one helper, and the first node makes its
  folders on the context the choreography is attached with.

  Measured against its parent on a quiet machine (inside the shared quiet
  lock), compilation mode, n=5 per cell. Turnover is the median time from a
  task's end to the next command's start on its node over every hand-off of
  the five runs; wall is the median run time. Binaries built from the
  commits before the rebase onto 808e0b38, which only moved the two worktree
  commits and two gitx fixes under them.

    cell    turnover ms     wall s
    chain   48.6 -> 48.1    2.088 -> 2.076
    wide    64.0 -> 61.3    2.840 -> 2.756
    long    66.5 -> 63.3    8.510 -> 8.524
    ladder  85.5 -> 82.9    5.643 -> 5.633

  The wall times are within their noise.

- make the first node's loose object folders beside the run ([9abad46](https://github.com/yohimik/dispat/commit/9abad4678797da674b812e7e8c5be2ebda093e04)) (by yohimik, Claude Opus 5.5)
  A CPU profile and an execution trace of one chain run show the first
  node spending 103 ms of its 300 ms in system calls on mkdir: 512 of
  them, one per loose object folder of its own store and of the canonical
  mailbox's store, about 0.2 ms each. A fresh clone keeps its objects in a
  pack and has none of the 256 folders, so the first object of each
  folder that a package settlement transaction writes, or copies into the
  mailbox, made the folder inside the transaction (about 9 ms per hand-off
  in the chain cell).

  Once the broker is attached the coordinator now makes the folders those
  two stores lack on a goroutine of its own; Close stops it and waits for
  it before it touches the mailbox. A store only git may write, or a
  remote reached through the transport, is left alone, and a store that
  is gone is not made again. An object written into such a folder is
  synced with its store directory as before, since the writer syncs the
  store directory after every synced write, so nothing about durability
  changes.

  The folders made during graph initialisation, before the broker is
  attached, are still made by their first object. A local remote the
  object copy would not write into (an address rewrite such as insteadOf,
  a namespace, another owner, a hook or setting) gets no folder, since git
  push, not the copy, writes its objects.

  Measured against its parent on a quiet machine (inside the shared quiet
  lock), compilation mode, n=5 per cell. Turnover is the median time from a
  task's end to the next command's start on its node over every hand-off of
  the five runs; wall is the median run time. Binaries built from the
  commits before the rebase onto 808e0b38, which only moved the two worktree
  commits and two gitx fixes under them.

    cell    turnover ms     wall s
    chain   50.4 -> 48.6    2.085 -> 2.088
    wide    65.1 -> 64.0    2.806 -> 2.840 (n=4)
    long    69.1 -> 66.5    8.505 -> 8.510
    ladder  91.8 -> 85.5    5.653 -> 5.643

  The wide cell lost one run of five on this commit to the worktree
  add beside a removal (E227) that 3bfbff29 fixes on main; the wall
  times are within their noise.

- reserve a continuation while the result's pack is published ([764b852](https://github.com/yohimik/dispat/commit/764b8528248c200c226c36cf04522d139e8b3f93)) (by yohimik, Claude Opus 5.5)
  A finished task asked for its continuation only after its Result's pack
  was exported, indexed and published to the outcome branch; the slot
  journal's locked, durable reservation then ran alone (8.7 ms in the long
  cell after 7.5 ms of pack export and push).

  The request now starts as soon as the Result commit is signed and runs
  on the poll goroutine while the task goroutine exports and publishes the
  pack; the two join before the Result is submitted.

  SPEC §28.3 asks of a hand-over only that "that task's command has ended
  with no process of it left running and its Result is prepared": the
  Result commit is prepared once it is signed, so the finished task may
  hand its slot over from then on. The proposal still binds an "exact
  durable local lease intent", and it is sent only with the Result, after
  the reservation is durable, so nothing the first node sees changes.

  A Result that is never sent (its pack cannot be written or published,
  or its report times out first) settles its reserved continuation as not
  sent: nothing was proposed, so its slot, lease intent and pending entry
  are released at once, against the signed ledger head the proposal was
  built against, and a one-slot node can claim the target or the retry.
  Only a continuation handed to the return client is settled as a
  submission that ended without an answer.

  The node logs how long the reservation took (reserve) and, when a
  continuation was requested, how long the Result waited for it (waited)
  at debug level. A continuation's answer, not sent included, is logged
  once however often a failed release has it settled again.

  Measured against its parent on a quiet machine (inside the shared quiet
  lock), compilation mode, n=5 per cell. Turnover is the median time from a
  task's end to the next command's start on its node over every hand-off of
  the five runs; wall is the median run time. Binaries built from the
  commits before the rebase onto 808e0b38, which only moved the two worktree
  commits and two gitx fixes under them.

    cell    turnover ms     wall s
    chain   51.2 -> 50.4    2.062 -> 2.085
    wide    67.1 -> 65.1    2.822 -> 2.806
    long    73.1 -> 69.1    8.509 -> 8.505
    ladder  93.1 -> 91.8    5.659 -> 5.653

  The wall times are within their noise.

- stage a sweep's output sets as they are admitted ([4fcd3a2](https://github.com/yohimik/dispat/commit/4fcd3a2dabfd03aac7365d42ea83ade85361801c)) (by yohimik, Claude Opus 5.5)
  The merge at the end of a sweep assembled every admitted set in a staging
  folder of its own, reading each tree and writing each file, after the
  last task had answered, and only then moved the sets into the checkout:
  about 13 ms of the 20 ms between the last acceptance and the run's
  finish in the mode cells. The assembly reads only immutable objects and
  writes only the set's own folder in the Git directory, and an admitted
  set does not change, so each set is now assembled as soon as it is
  admitted, on one goroutine with one object reader, while the sweep
  waits for its other tasks. It takes no snapshot guard, so a frame the
  first node keeps never waits for it.

  At most one batch of sets, 128, is staged ahead; the merge stages the
  rest as before. The merge still decides at the end which sets it merges
  and moves them in task order. A set left out for a conflict found later
  is removed unmoved, a set whose early assembly failed is staged by the
  merge, every set staged through a reader that did not end cleanly is
  staged again, a cancelled run stages nothing more, and a sweep that
  merges nothing removes what it staged when it closes.

  Compilation, skew, medians inside the quiet lock: last acceptance to the
  run's finish 19.5 -> 8.9 ms, the mechanism's own saving, measured before
  the stager gave up the snapshot guard and gained its bound. No window is
  claimed: that lock had another container's load (long n=9 after three
  exclusions), and the earlier clean lock measured a build whose stager
  never ran.

- plan while the run identity is made durable ([b929df0](https://github.com/yohimik/dispat/commit/b929df02e0cca1c560450d84387d7fda441e338f)) (by yohimik, Claude Opus 5.5)
  Before a distributed sweep could offer its first probe, its coordinator
  made the run's return identity durable and only then captured the
  sources and built the private planning store, one after the other. The
  identity is only read once the plan is fixed, and the capture and the
  planning store stay on this machine, so the identity is now written on a
  goroutine of its own and awaited right after planning, before the
  window is pinned, the journal is read, the return listener binds or
  anything reaches another machine. A refusal of the identity is still the
  run's refusal, reported once; it now comes after planning instead of
  before it.

  The planning store itself is read once and removed: its fetch no longer
  flushes the pack to the disk, and it starts from no template, so no hooks
  or sample files are written into it.

  Compilation, rotated inside the quiet lock, both parts measured
  together, first build, medians with the 95% bootstrap interval of the
  difference of medians: wide 226.4 -> 216.1 ms (-10.3 [-20.6, -4.1]),
  long 194.2 -> 182.5 ms (-11.8 [-26.1, -4.4]), skew 221.0 -> 212.5 ms
  (-8.5 [-15.7, -5.3]); no window changed beyond its noise. n=12 per side
  except the wide base, n=9: three runs were excluded for another
  container's load, and that lock's wait for an empty machine ended with
  that container still running. The identity part alone moved the probe
  3 to 6 ms but no cell beyond its noise.

- derive an interpreted plan while the node waits for its notice ([16dd6fd](https://github.com/yohimik/dispat/commit/16dd6fd37ea89dda91d097db3450d70150e66c15)) (by yohimik, Claude Opus 5.5)
  A peer of an interpreted sweep derived the plan from the pinned envelope
  only after it read the run's notice: a private checkout and a planning
  pass, about 32 ms, before it could join. The envelope is the bootstrap the
  node already read and verified when it answered the probe, and the
  derivation reads nothing else, so the node now starts it as soon as the
  probe is answered and the join takes the result.

  The join still verifies the graph carrier first, takes the result only
  for the same bootstrap, store and checkout folder, and compares its graph
  with the signed carrier as before. A derivation ahead that differs from
  the signed run is the join's refusal, since the same pinned inputs give
  the same answer; one that failed otherwise is done again at the join.
  Nothing is derived for an algorithm version the join refuses, a node
  holds at most two derivations, and a derivation lives two minutes, long
  after any healthy join, or until the node stops; the eager poll window
  no longer decides it. Code the node's own Git configuration names, such
  as a post-checkout hook or a smudge filter, can now run in the planning
  checkout at the probe, also for a run the node never joins; the docs say
  so.

  Interpretation, rotated inside the quiet lock on this code, medians with
  the 95% bootstrap interval of the difference of medians, n=12 per side
  (wide candidate n=9: three runs excluded for another container's load):
  first build wide 250.2 -> 235.1 ms (-15.1 [-41.5, -1.8]), long 208.4 ->
  191.5 ms (-16.9 [-31.1, -1.5]), skew 256.7 -> 237.8 ms (-18.9 [-31.6,
  -4.0]); window wide -30.4 ms [-87, -10], long -10.9 ms [-21, +3], skew
  -18.3 ms [-41, +19].

### Authors

- yohimik
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.18 (2026-12-24)

### Fixes

- refuse to clean declared roots against a missing baseline index ([fe3e46e](https://github.com/yohimik/dispat/commit/fe3e46e9d53d90a818a5fad87a26a7a1ef975d3c)) (by yohimik, Claude Opus 5.5)
  Cleaning a package's declared roots hands the baseline index to git,
  which reads a missing index as an empty one: the roots were then restored
  to nothing and the call succeeded. It now refuses a baseline index it
  cannot read before anything is removed, as a capture already does, and
  leaves the roots as they are.

- let the close wait for claims still resolving their bindings ([9de03b3](https://github.com/yohimik/dispat/commit/9de03b3604afac6fcc85c73f4d0305ed99fb1539)) (by yohimik, Claude Opus 5.5)
  A claim resolves its bindings outside the broker's lock, and the
  resolution captures the first node's checkout against the run's snapshot
  baselines. The run's return listener outlives the coordinator's close,
  which still settles Results and Acks through it, so a claim that passed
  the check before the stop fence could still be capturing when the close
  sealed and removed the baselines: the data race CI's race lane reported.

  The close now writes the fence, starts no new resolution and gives the
  ones under way a wait of their own, at most a claim's 30 second control
  timeout and a quarter of what the close has left, so each is refused for
  the stop before the seal. A claim after the fence is refused without
  resolving. A resolution that outlives the wait no longer fails the
  close: it warns, seals, and the late claim is refused as sealed. A
  resolver that panics gives its count back. When the close could not
  write the fence, any claim decided after it, resolved or not, gets an
  unsettled answer and asks again, rather than a fatal binding error
  caused by the close's own teardown.

- refuse a claim decided after the seal without a ledger write ([c1d4e0c](https://github.com/yohimik/dispat/commit/c1d4e0c484726effce14cf307e60ee082db29d9b)) (by yohimik, Claude Opus 5.5)
  A claim refused for the stop after the run's seal tried to write its
  refusal event, which a sealed ledger rejects, so the node got an
  unsettled answer and asked again. The refusal now names the seal as its
  fence and reads sealed, as one found by the receipt lookup already does,
  and nothing is written after the seal.

- close the snapshot baselines under their own lock ([f7cc6b5](https://github.com/yohimik/dispat/commit/f7cc6b59046657a8732c354b4804c6e62c2c9dde)) (by yohimik, Claude Opus 5.5)
  The run's snapshot baselines are read by a claim's capture on the return
  listener and removed by the coordinator's close, and again by the pinned
  sources' close, which share them. The removal took no lock, so a capture
  still running at either close raced it. Every read and write of the
  baselines now takes the snapshots' own lock; the close swaps the map out
  under it and marks the baselines closed. A capture that already copied
  its index completes on that copy; a later lookup or record fails with an
  error and nothing is created again. A second close removes nothing twice.

- recover the ref locks an ended process left in a node cache ([2f2a3ad](https://github.com/yohimik/dispat/commit/2f2a3addeebd32ec8c98190a5db870419c632f48)) (by yohimik, Claude Opus 5.5)
  A ref lock left in a node's cache, by a worker killed mid-fetch for
  example, made every later fetch of that branch fail for as long as the
  file stayed, and made the start-up removal of leftover coordination refs
  fail as a whole, since one update-ref batch removes them all. A stale
  packed-refs.lock made every ref removal and every compaction fail, at
  debug only, so the cache grew and nobody was told.

  The node now claims its cache when it opens it and removes the transport
  ref locks and the packed-refs lock older than ten seconds there, and the
  packed-refs.new a killed rewrite leaves unless a younger
  packed-refs.lock shows a running git writing it, before it removes the
  leftover refs. It sweeps them again before each idle compaction. A fetch
  into a claimed cache that fails removes such locks of its own branches
  and, if it removed any, is made once more. A younger lock may still be
  held by a running git and stays. When one makes the start-up removal
  fail, the node waits until it is ten seconds old, once and for at most
  ten seconds, and tries again unless it is stopping, also when the lock's
  holder removed it meanwhile. A store no node claimed, such as a checkout
  other processes use, is never touched. Each removal is an info line
  naming the refs. A start-up removal or a compaction that still fails is
  a warning unless the node is stopping.

  The removal knows the files ref format only, so a new cache is made in
  it whatever git's default. A cache already there is reopened without the
  pin: a git from 2.45 until re-init kept the existing format resets a
  reftable store's repository version when given one, and no git opens the
  store after that. The stop warning of a ref transaction session no
  longer says only the operator can delete a lock it left.

- remove the ref lock a fetch this process ended left behind ([cb85169](https://github.com/yohimik/dispat/commit/cb85169366f5631e11494ba2f03065b7600378bd)) (by yohimik, Claude Opus 5.5)
  TestExecutionHybridProviderPublicationGatesLaterCompiledConsumerBuild
  failed in the Build lane of bebfc613: a worker asked to stop exited 1.
  The signal ended its poll while a fetch of the run's task branches was
  updating them. git, ended there, left the lock of the ref it was on, and
  the drain's fetch of the same branches then failed with "cannot lock ref
  ... File exists", so the drain could not settle.

  git usually removes its locks when it is terminated, but not always: in
  a probe that cancelled 2400 fetches at random points, 2 left a lock. A
  git killed while it holds a lock always leaves it, as on Windows, where
  a stopped process is terminated. A fetch ended by a signal (on Windows:
  whose caller's context ended) now removes the locks of the refs it was
  asked to update, if they are regular files made no earlier than one
  second before it started; the second is for file systems that keep
  whole-second times. The transport refs of one store have one writer at a
  time in this process, so such a lock is the ended fetch's own. A git
  that exited by itself removed its own locks, so after one nothing is
  removed. Each removal is logged at debug.

  Every lock path is built from a name validRefName accepts, so no name
  climbs out of the transport namespace, and the folder the lock is in
  must resolve, symbolic links and all, inside that namespace. A name or a
  link that fails either check refuses the whole removal.

- read a receipt branch held here without fetching it ([68ed8dd](https://github.com/yohimik/dispat/commit/68ed8ddc93af5063bce0d57b254bfc23932dcc06)) (by yohimik, Claude Opus 5.5)
  A Result that comes with a continuation is looked up on two task branches
  before it is accepted: the continuation's, for an earlier decision of the
  same claim, and the Result's own. The step listed both branches on the
  mailbox and then fetched them into this checkout's store, and the fetch was
  almost all of the lookup: in the probe traces it took 1.8 ms of a 2.0 ms
  lookup in chain and 3.8 ms of 6.1 ms in long, where it also waited behind
  the transport refs of other Results' transactions. It copied nothing: every
  object it walked was already in the store, because the first node wrote it.

  The listing stays, so the tip a lookup reads is still the durable one the
  mailbox holds. Only the fetch of a tip already held here is skipped: a task
  commit of a settled ledger event this process indexed (every ledger commit
  names that commit as a parent, and this process holds a ledger commit only
  with every object it reaches), or the task's reservation when the objects
  its verification reads are present. Any other tip is fetched as before. If
  the walk of a tip read without a fetch fails, for an object removed from
  the store after the check, the lookup fetches the branch once and walks it
  again. Only the walk is tried again: a failed read of the ledger after it
  fails the lookup as before, so an admission step that cannot read the
  ledger before its CAS decides nothing. A trace line names each decision (branch, tip, reason). The same
  rule applies to a lookup outside the step.

  Measured interleaved inside quiet on origin/main 2452f5ee, compilation,
  2 rounds of 3 runs each (66 chain and 36 long hand-offs per binary),
  against the fix before it, medians:

  | measure (ms)                      | chain base | chain head | long base | long head |
  | --------------------------------- | ---------- | ---------- | --------- | --------- |
  | mailbox fetches per Result        | 1.00       | 0.00       | 1.60      | 0.00      |
  | Result sent -> answered (node)    | 25.60      | 24.55      | 29.62     | 29.17     |
  | /result served (first node)       | 24.87      | 24.07      | 26.34     | 27.47     |
  | task end -> next start (node)     | 50.5       | 49.6       | 68.4      | 69.6      |
  | wall (s)                          | 2.103      | 2.111      | 8.513     | 8.527     |

  The long difference is within its run-to-run spread.

  TestResultWithContinuationReadsBothReceiptBranchesTogether asserts that
  no receipt branch is fetched between the Result's arrival and its answer;
  it fails before the change (both branches fetched).
  TestReceiptLookupFetchesAHeldTipWhoseWalkFails fails without the fetch
  after a failed walk, and
  TestReceiptLookupFailsWhereItsLedgerReadFailsAfterAHeldWalk fails where
  the fetch also follows a failed ledger read. TestReceiptLookupFetchesATipNotHeldHere covers a tip
  that is not held, and TestReceiptTipIsFetchedUnlessItsObjectsAreHeldHere
  and TestReceiptTipWithAnAbsentObjectIsFetched pin which tips are fetched.

- bind a continuation to its settlement's own preparation ([ee6e5ea](https://github.com/yohimik/dispat/commit/ee6e5ea324dad2bb2edf664663f48d7c55c74222)) (by yohimik, Claude Opus 5.5)
  When a package settlement transaction prepared the task a continuation
  named, the first node resolved that task's bindings twice: once for the
  preparation and once more for the continuation. Each resolution captured
  the coordinator checkout again (git rev-parse, git add of the whole
  checkout into a temporary index, git write-tree) and wrote a prepared
  carrier. The continuation must bind exactly the transaction's
  preparation, so the second capture could only cost time or lose the
  continuation: where it read a changed checkout, or wrote its carrier in
  another second (the commit time has whole seconds), it named another
  prepared input and the continuation was refused as not ready, about one
  chain hand-off in 200. The node then proposed again.

  The continuation now takes the bindings its transaction's preparation was
  resolved with. Nothing signed changes, and the broker still refuses a
  continuation whose task was prepared with another input.

  Measured interleaved inside quiet on origin/main 2452f5ee, compilation,
  2 rounds of 3 runs each (66 chain and 36 long hand-offs per binary),
  medians:

  | measure (ms)                      | chain base | chain head | long base | long head |
  | --------------------------------- | ---------- | ---------- | --------- | --------- |
  | Result sent -> answered (node)    | 28.03      | 25.60      | 31.35     | 29.62     |
  | /result served (first node)       | 27.51      | 24.87      | 28.73     | 26.34     |
  | task end -> next start (node)     | 53.7       | 50.5       | 68.6      | 68.4      |
  | wall (s)                          | 2.153      | 2.103      | 8.502     | 8.513     |

  Long does not prepare at the settlement; its wall is unchanged.

  Tests that fail before the change:
  TestContinuationBindsItsSettlementsPreparationWithoutASecondCapture
  (two captures), and
  TestContinuationIsAdmittedWhereASecondCaptureWouldNameAnotherInput
  (the continuation is refused).
  TestContinuationIsRefusedWhereItsTaskWasPreparedWithAnotherInput pins
  that the broker still refuses a continuation whose task's prepared input
  really changed.

- stop logging an interrupted output admission as rejected ([44f5f3a](https://github.com/yohimik/dispat/commit/44f5f3a0460f52bdcf766da58b29cc94fb667224)) (by yohimik, Claude Opus 5.5)
  A run cancelled while this machine captured its own frame's outputs, while
  a sweep's set was checked, or while a sweep's sets were merged logged
  "outputs rejected" at warn, with the integrity code and an empty reason,
  although nothing was found against the set. The plain admission stopped
  doing this earlier; these paths did not go through its check.

  They now share it. When the context ended before a rule the set breaks was
  found, the coordinator writes a debug line "output admission interrupted"
  with the context error, and answers an error that wraps the cancellation
  and says what was interrupted: a frame's admission, a sweep task's
  admission, or the merge of a set that was already admitted. These three
  paths no longer answer E227 in the io-integrity category, so a cancelled
  run's error line carries no code or category for them. A set that breaks a
  rule is refused with the warning and E227 as before.

  The summary of a sweep set whose merge was interrupted changes from
  rejected to admitted, as the ledger records it and as the sets of a sweep
  interrupted before its merge already were. A sweep task whose admission
  was interrupted is still summarized as rejected, as its settlement
  records; the summary's definition of rejected and the distributed
  execution page now say the word also covers a set the run's end stopped.
  Nothing else in the summary or the settlement changes.

  TestInterruptedLocalCaptureRejectsNothing,
  TestInterruptedSweepAdmissionRejectsNothing and
  TestInterruptedSweepMergeRejectsNothing found the warning before.

- start the longest chain first in a local run ([289b5d0](https://github.com/yohimik/dispat/commit/289b5d0f62a32ec760040f072c3a4648eb1772d9)) (by yohimik, Claude Opus 5.5)
  On one machine `dispat run` started ready packages in the order they
  became ready. In the chains mode cell (chains of 1, 2, 4 and 8 builds of
  750 ms beside 4 builds of 250 ms, two slots) the head of the 8-build chain
  started second to last among the heads, and the chain ran alone for
  several seconds at the end: 7.34 to 8.12 s, against Turborepo's 6.94 s.

  A `dispat run` sweep whose budget is above one now asks the scheduler to
  order each class's ready nodes by the number of nodes on the longest path
  from them to the end of the graph, the node itself counted, as the
  distributed nodes already order their proposals. It writes one debug line
  when it does. Ties keep the order nodes became ready in. A node that needs
  more than one slot is never overtaken by a node that became ready after
  it, wherever it waits in the queue, so the wait that keeps a heavy package
  from starving holds as before. A node is placed by a binary search over
  the part of the queue it may enter. The insert still moves the queue's
  tail: a frontier of 32 000 roots appended in one batch drains in 79 ms,
  against 43 ms in ready order (BenchmarkDrainLongestPathFirstWideFrontier),
  but 32 000 nodes that each go to the front of the queue take about 560 ms,
  against 57 ms.

  A sweep with a budget of one, a sweep that signs for observers, the step
  commands (changelog, autoversion, autowriter, autoreplacer, whose listing
  follows the order packages finish in) and the release executor keep the
  order nodes became ready in. Edges, classes, budgets and weights are
  unchanged.

  Measured on the final code, local mode, five runs each, base and change
  interleaved under the quiet lock: chains 7.36 s to 6.34 s (6.34 to 6.36);
  wide, chain, narrow, skew, long, ladder and release within 0.02 s of their
  base medians.

- name how a worker reaches its mailbox on its started line ([92c2856](https://github.com/yohimik/dispat/commit/92c28560d6a32009780f96f826772dd3c4ed4ffd)) (by yohimik, Claude Opus 5.5)
  At info nothing said whether a worker read its mailbox in place or went
  through the git transport; only debug lines did. The `worker started` line
  now carries mailboxAccess, `in place` or `git transport`, judged as the
  first poll would judge it. A path that is found readable in place after
  an earlier judgement gave a reason, such as a mailbox made after the
  process started, now says so at info rather than debug.

- warn once when a stated store setting sends writes to git ([3bdcd17](https://github.com/yohimik/dispat/commit/3bdcd17421d2c88b1e4d41314c6ff4ec1032e90b)) (by yohimik, Claude Opus 5.5)
  The docs promise a warning, once per reason, when an operator set up the
  reason an operation goes through the git transport. A store setting such
  as core.sharedRepository, which git init --shared writes, GIT_CONFIG, and
  an unpack limit that keeps every transfer as a pack were handed over with
  a debug line only, so a shared mailbox sent every write to git without a
  warning. Such a reason now carries that an operator stated it, and the
  push and fetch hand-overs warn once for it and repeat at trace. The
  unpack limit reason names the setting it was read from. A copy over its
  limits and a store git cannot describe stay debug lines.

- trace a local fetch that ends with its caller ([78a3cc3](https://github.com/yohimik/dispat/commit/78a3cc3198f322409de3500c8ac8d42cee77b971)) (by yohimik, Claude Opus 5.5)
  A fetch from a mailbox read in place whose caller ended while it copied
  objects or set its refs returned the error and logged nothing: it hands
  nothing over to the transport, so no fallback line names it, and its
  operation line was only written on success. It now writes the operation's
  trace line with the error, as a failed listing does, so a trace log shows
  where the fetch stopped.

- say that a failed maintenance after a fetch was this checkout's ([3eae2db](https://github.com/yohimik/dispat/commit/3eae2dbfb60723999270e1845bc637a9c8fa1470)) (by yohimik, Claude Opus 5.5)
  The automatic maintenance a fetch from a local mailbox runs in this
  checkout logged `automatic maintenance of a local coordination remote
  failed` with the mailbox as its remote, the same line a failed maintenance
  of the mailbox gives. An operator then looked in the wrong repository. The
  warning now says `automatic maintenance of this checkout failed after a
  fetch from a local coordination remote`, with the checkout's folder in dir
  beside the remote.

- give an attached continuation's reason in the reason field ([be0b2dd](https://github.com/yohimik/dispat/commit/be0b2dd2a582d80a12130d96acb697e8768be49e)) (by yohimik, Claude Opus 5.5)
  The debug line `continuation attached to the result` gave its reason in a
  field named why. Every other choreography line, and the checkout lines this
  branch renamed, use reason, so a search for one field missed this line. It
  now uses ChoreographyReasonLogField. No test or document read the old
  name.

- warn again when a watch reason returns after a long stamp ([0576b2d](https://github.com/yohimik/dispat/commit/0576b2de2c79e50006b5f3a268310980c9c7e2ed)) (by yohimik, Claude Opus 5.5)
  A mailbox watch logged each state at its level once and at trace when it
  came back, however long the mailbox had been stamped in between. A
  mailbox that was stamped for ten minutes or more and then fell past the
  entry bound again only got a trace line, which an operator does not see.
  The watch now forgets the states it reported once the mailbox stayed
  stamped that long, so the reason is a warning again. A mailbox that flaps
  sooner still repeats at trace.

- carry a failed listing's error on its in-place trace line ([a0841cf](https://github.com/yohimik/dispat/commit/a0841cf1017ee93bd902d1f4516dd8e00a889c70)) (by yohimik, Claude Opus 5.5)
  A listing of a path mailbox answered in place logs one trace line with
  its arguments and how long it took. A listing that failed, as one past
  the bound on the branches it names, logged the same line with no word
  of the failure. The line of a listing now carries its error.

- name the same log field the same way in the mailbox path ([0787f2b](https://github.com/yohimik/dispat/commit/0787f2be6c40aa830d09667ff669be2c4998a74c)) (by yohimik, Claude Opus 5.5)
  Four new lines named a field differently from the lines beside them:
  the repository a path mailbox is read in was `repository` where the
  package says `dir`, the reason a task checkout is not made ahead and the
  reason outputs are left to git were `why` where the new code says
  `reason`, and the worker's poll period was `pollInterval` where the poll
  line says `interval`. They now use the common names.

  `outputTree` stays: the older "outputs captured" line and the manifest
  name the output tree so.

- make four log lines say what happened ([8f7d6f0](https://github.com/yohimik/dispat/commit/8f7d6f02ce59c70366cbf4f74b186507dbeed8b5)) (by yohimik, Claude Opus 5.5)
  - A task checkout whose worktrees were all removed, and whose records
    only failed to be pruned, warned "a task checkout was not removed". It
    now warns that the records of removed task checkouts were not pruned,
    with the same code and category.
  - A ref transaction exchange that failed logged its trace line with no
    error; the line now carries it.
  - An output entry that could not be read was reported as "an entry is
    not a regular file"; the reason now gives the error.
  - The tree listing left to ls-tree named its bound `blobBytes`, read as
    the tree's weight; the field is now `maxBlobBytes`.

- log three decisions that dropped their error ([11b98b3](https://github.com/yohimik/dispat/commit/11b98b3607fd099ad05d85a03c057bafa181b530)) (by yohimik, Claude Opus 5.5)
  Three fallbacks of the coordination path were taken with no line:

  - the first node writes no reservation root ahead when the sweep's
    tasks cannot be listed, and dropped the error;
  - a worktree record left locked by a killed `git worktree add` whose
    lock could not be removed stays locked for good, silently;
  - a ref transaction process that did not answer the start of a
    transaction is replaced once, with no word of why.

  Each is now a debug line with the error.

- say whether a result's settlement wait ended at its bound ([8651702](https://github.com/yohimik/dispat/commit/86517026a41387456ab1c9cf885935de50d96aaf)) (by yohimik, Claude Opus 5.5)
  A Result that arrives while an earlier Result's package settlement is
  under way waits for it, for up to 25 milliseconds. The wait that ran to
  its bound and the one that ended when every earlier settlement came
  logged the same line, so which happened could only be guessed from
  `waited`.

  The line now carries `bounded`, true when the wait ended at its bound.
  The message and its other fields do not change.

- say that a filter driver declines a task's checkout made ahead ([d33437f](https://github.com/yohimik/dispat/commit/d33437faa3650a5dc6a7e18afecd08183f1e6026)) (by yohimik, Claude Opus 5.5)
  A worker does not make a task's checkout while the claim is confirmed
  when git could run a program of the node during it. Any filter.*.smudge
  or filter.*.process setting is such a case, and git lfs install writes
  one for every repository of the user, as on GitHub-hosted runners. The
  info line said only "filter.lfs.process is configured".

  The reason for a filter now says that it is a filter driver git could
  run while it checks files out. For a filter.lfs.* setting it adds that
  git lfs install states it; other filters do not get that text. What is
  declined does not change.

- log what became of a task's checkout made ahead ([c0601ab](https://github.com/yohimik/dispat/commit/c0601ab4dbf651cb17b65a10c08c27160d42d534)) (by yohimik, Claude Opus 5.5)
  The checkout a worker makes while a claim is confirmed logged wrongly in
  four places. Its trace line came before the check of what git could run,
  so a checkout declined ahead was logged as materialized, and it named
  the task twice in one JSON line. Removing a checkout whose claim did not
  start logged no run, task or attempt when the returned-claim path removed
  it. A task that ran in the checkout made ahead said nothing of it. And a
  configuration git could not read was printed at info as if it were a
  reason, where it is a failure.

  The trace line now follows the materialization, with how long it took
  and the error, and a trace line before it says the materialization
  began, so one that hangs shows as a line without its end. Removal lines
  go to the logger the checkout was made with. A task that starts in its
  checkout made ahead says so at debug. A configuration that cannot be
  read is a warning with the error, once while it lasts; the checkout is
  declined ahead as before.

- say once that a worker's mailbox watch fell to the poll rhythm ([05173e0](https://github.com/yohimik/dispat/commit/05173e010a2aafaafcd7b6c2d63b473f0eec9d4d)) (by yohimik, Claude Opus 5.5)
  A worker whose looks at the mailbox kept waking it for nothing doubles
  the time between looks until it reaches the poll period, and from then
  on finds new work on its poll rhythm only. That state, which is why such
  a node notices a run late, was a trace line at every poll period, and
  leaving it a trace line too.

  Reaching the poll rhythm is now a debug line once, and a trace line for
  each poll period after it; the reset that leaves it is a debug line.

- say why a worker's mailbox watch is off ([fd602c9](https://github.com/yohimik/dispat/commit/fd602c93a187894bca0465a17f4b3c44eebc829f)) (by yohimik, Claude Opus 5.5)
  A worker on a mailbox read in place looks at the mailbox's ref files
  between polls. The look is off for a mailbox reached through the git
  transport, for a refs/heads that is or holds a symbolic link, and for one
  that holds 1024 entries or more, which a mailbox kept across runs
  reaches. The worker logged "the mailbox is not stamped" at debug for all
  of them alike, so a pool past the bound, which finds new runs on its poll
  rhythm only, could not be told from one on a remote mailbox.

  The line now carries the reason, and for the entry bound what moves the
  branches out of the folder (git pack-refs --all). A remote mailbox stays
  a debug line; a path mailbox the watch cannot read is a warning, since
  its operator can change it. A state the watch enters again is logged at
  trace.

- warn once when a mailbox path cannot be read in place ([9fd6e88](https://github.com/yohimik/dispat/commit/9fd6e884f1e13b9089e4787e5d0f94ad842d0a68)) (by yohimik, Claude Opus 5.5)
  A mailbox named by its absolute path is named so to be read in place.
  When the path is not a bare repository this process can open (it has a
  working tree, belongs to another user, holds no repository yet, or
  GIT_NAMESPACE is set), every operation went through the git transport
  with one debug line, while the same owner reason found later at an
  operation was a warning. A path that holds no repository is judged again
  every minute and repeated that debug line each time.

  The judgement is now a warning with the reason the first time, and a
  trace line when a later judgement finds the same reason. Two cases stay
  debug lines, since no operator can remove their reason: a judgement made
  while the caller's context ended, which is not kept, and the owner
  reason on Windows, where the owner is not read and every path would
  give it. A mailbox named by a URL keeps its debug line.

- log a path mailbox's repeated fallbacks at trace ([3c289ec](https://github.com/yohimik/dispat/commit/3c289ec56e888b9e2518bc106a3b81056a0b54ff)) (by yohimik, Claude Opus 5.5)
  A reason that hands operations of a path mailbox to the git transport
  holds for every later operation, and a serving node lists its mailbox
  every 50 ms to 5 s. After the first warning, such a reason was logged at
  debug for every operation, and a reason no operator set was debug every
  time from the start. Ref files that could not answer a listing or a
  read of exact refs, as in a mailbox with a symbolic branch, were a debug
  line every time too.

  Each is now logged at its level the first time, per operation and
  reason or per cause, and at trace after it, as the loose object store
  already logs a declined write. The operator reasons warned about and
  the operation keys are kept in two sets of 64 per handle, so many
  distinct operations cannot make an operator reason warn again. Past 64,
  a set is emptied and its keys are said once more. A reason that names a
  ref or an error is new for each ref or error, and each is a debug line.

- warn with its path when a stopped write leaves a ref lock ([7c3d7f9](https://github.com/yohimik/dispat/commit/7c3d7f9ad7f12e798f3999155b3b83d967e522a4)) (by yohimik, Claude Opus 5.5)
  A ref transaction process that does not end within ten seconds of its
  input closing is sent SIGTERM, and killed if it ignores that. The stop
  was one debug line saying a lock "may be left behind", for a stop between
  transactions too, and without the file. A lock file that is left fails
  every later write of its ref as refused until someone deletes it.

  A stop while a transaction was open is now a warning with the refs of
  that transaction, and with the paths of their lock files, and of
  packed-refs.lock, that are still there; git removes its lock files on
  SIGTERM, so most such warnings name no lock. A stop between transactions
  stays a debug line, with the repository and the process id only. The
  stop takes the open commands as a parameter, so the session keeps no
  copy of the caller's slice.

- say once that a mailbox named by a URL uses the transport ([30d3545](https://github.com/yohimik/dispat/commit/30d3545a0c90532c3f26579a3645701b591f52f3)) (by yohimik, Claude Opus 5.5)
  A mailbox named by an https, ssh or file:// URL was never judged, so no
  line said how it is reached, and the reason "it is not an absolute path"
  could not be printed. From a log, the transport was only the absence of
  the line a path mailbox gets.

  The handle now logs once at debug that such a remote is reached through
  the git transport, with the reason and the URL redacted. It compares a
  digest of each URL with the last one it reported, so a repeat costs no
  allocation, no lock and no map lookup. A new URL is remembered by its
  redacted form only, so no credential is kept and a rotated token counts
  as the same remote, in a set of at most 64 that starts over when full.
  It does not wait for the judgement of a path.
  TestLocalRemoteJudgementOfAURLSaysWhy reads that line, also under a
  caller whose context ended, and
  TestLocalRemoteURLsAreRememberedBoundedAndRedacted checks the bound, the
  redaction and the allocations of a repeat.

- say why the shared object reader ends and when a read leaves it ([118504f](https://github.com/yohimik/dispat/commit/118504f83270e5d2924fa0b4b81f57a78836f7eb)) (by yohimik, Claude Opus 5.5)
  Each end of the shared reader logs one line with its cause: idle, failed,
  caller ended or closed. A read the shared reader failed logs that failure
  at debug before git answers it in a process of its own, so a store whose
  reader keeps dying shows in the log.

- warn once when a newer git leaves object writes to git ([08933ad](https://github.com/yohimik/dispat/commit/08933ad12007cdaeeb418a23018436b6e39383a3)) (by yohimik, Claude Opus 5.5)
  A git newer than 2.56 turned every in-place object write off with one
  debug line per store. A store now warns once, naming the git found and the
  range verified; each write still logs its reason at debug, then trace.
  CONTRIBUTING.md says what to check before the range is raised.

- send a mailbox with a reference-transaction hook to git push ([2c6c6eb](https://github.com/yohimik/dispat/commit/2c6c6ebce27ebba5b923717f4383075864c6c2af)) (by yohimik, Claude Opus 5.5)
  A write in place to a mailbox named by its path states a verify line for
  each ref it relies on, and git handed the mailbox's reference-transaction
  hook each of them as "<old> <zero> <ref>", the line a delete makes. A
  hook that refuses deletes of coordination branches therefore refused
  writes that delete nothing, and a sweep that ends with exit 0 through the
  mailbox's file:// URL failed through its path; a push never sends such
  lines. A mailbox with a reference-transaction hook, in its hooks folder
  or its core.hooksPath, now has its writes and deletes made by git push,
  warned once as the other hooks are. A fetch in place into a checkout
  with such a hook, its global core.hooksPath included, goes to git fetch
  for the same reason.

  The gitx tests that relied on the hook running in place change with the
  rule: the write and fetch gates gain the hook, the veto parity case and
  the hook-recording test now expect the transport, and the lost
  acknowledgement test installs its hook once the write was let in place.

### Authors

- yohimik
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.17 (2026-12-23)

### Fixes

- keep a cut-short copy from sending path fetches to git ([808e0b3](https://github.com/yohimik/dispat/commit/808e0b38a5e7682634ae201e0bf03009dcab4c70)) (by yohimik, Claude Opus 5.5)
  TestExecutionPathMailboxStartsNoTransport/run failed in the TinyGo lanes
  of runs 51414731568 and 51429036416: in a `dispat run` over a path
  mailbox, the worker fetched the ledger branch with `git fetch`.

  The worker's debug line gave the reason: "the objects exceed the copy's
  ceilings: the same objects exceeded the copy's ceilings before". The
  ledger copy was not too large. An earlier fetch of the same ledger tip
  was cut short because its caller stopped waiting. That kills the shared
  object reader, and a read on a broken reader reports a transport limit.
  The copy took this for a copy past its ceilings and remembered it, so the
  next fetch of the same objects went to git. A write could meet the same
  memo. The fetch that was cut short handed nothing over and logged nothing.

  A copy whose caller has ended now returns the caller's end and is not
  remembered. The test's failure message now names the transport commands
  it counted.

  The subtest ran with a coverage-built dispat, four busy loops on two
  CPUs and four runs at a time. Before the change it failed 3 of 144 runs,
  each time on the ledger fetch with this reason. A temporary probe showed
  that the only remembered ceiling was written with the context cancelled.
  After the change it passed 200 of 200 runs, and no operation went
  through the transport.

- redact the address of a rewrite in a hand-over reason ([c21ca3b](https://github.com/yohimik/dispat/commit/c21ca3bc0dcb5d955cbbebeb2f99e6fbcdec4198)) (by yohimik, Claude Opus 5.5)
  A path mailbox that a url.<base>.insteadOf or pushInsteadOf of the
  checkout rewrites is handed to the git transport, and the reason names
  the setting. The setting's name holds its base, an address that can
  carry a credential, and the reason was logged at warn the first time
  and at debug after it with the credential in it.

  The base is now redacted the way a remote is before the reason is
  formatted. TestLocalRemoteRewriteReasonHidesACredential states a
  pushInsteadOf whose base carries a token and reads the log.

- order worktree removals among themselves ([3bfbff2](https://github.com/yohimik/dispat/commit/3bfbff296802211c95f7dcab6d14da2361663234)) (by yohimik, Claude Opus 5.5)
  A worktree removal took the turn a fetch takes, so removals ran beside
  each other. `git worktree remove` reads the record of every worktree,
  and one beside another that is deleting its own record fails with
  "Invalid path '.git/worktrees/<name>'" or a missing commondir: under
  load, 1 run in 25 of the test that adds worktrees beside removals did.

  A removal now runs beside fetches, which it never disturbed, but alone
  among adds, prunes and other removals, in the process and, through a
  second lock file, across processes. It waits for its turn a minute at
  most, since its cleanup context is often never cancelled; one that did
  not get it is not run and fails, as preview's and local isolation's
  removals then do. The wait trace names removals.

- order a worktree removal against a worktree add ([e73e89b](https://github.com/yohimik/dispat/commit/e73e89b63ad653c323565e69960b0d8b71e5dcb2)) (by yohimik, Claude Opus 5.5)
  A node removes the checkout of the task it finished while it adds the
  checkout of the next one, which the checkout made ahead of a claim and
  the continuation requested while the result's pack is published now
  make the common case. `git worktree remove` deletes the repository's
  worktrees folder once it is empty, and an add that had just made that
  folder then failed to make its own record in it: "could not create
  directory of 'worktrees/checkout': No such file or directory". The task
  failed with E227 and the run with it, two runs in three of the chain
  cell.

  A removal now takes the turn a fetch takes in the repository's worktree
  admission: it waits for a running worktree add or prune, an add waits
  for it, and it still runs beside fetches and other removals, which it
  never disturbed. The file lock across processes is taken the same way.

- log a continuation's answer once ([5d1ff48](https://github.com/yohimik/dispat/commit/5d1ff48bc1b839ef92f55c9f368c61e25e800a72)) (by yohimik, Claude Fable 5.2)
  A node settles a granted continuation again at each poll until its feed
  has applied the claim, and it logged "continuation answered" with the
  outcome every time. A grant the feed was slow to show was therefore
  logged twice or more, and the node's log named more answers than it had
  continuations.

  TestExecutionLeaseHandoverRefusedContinuationReturnsTheWeight counts
  those lines against the hand-overs and failed on it in the tests
  workflow's TinyGo integration lane (run 51419153750): four hand-overs,
  four grants and one refusal.

  The answer is now logged at the first settlement only. Nothing else of
  the settlement changes.

### Authors

- yohimik
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.16 (2026-12-23)

### Fixes

- state the ref folder size a local mailbox is watched up to ([e225478](https://github.com/yohimik/dispat/commit/e225478cee64a6dd63c598fe0266a0d28cee7307)) (by yohimik, Claude Opus 5.5)
  Review E, finding 13, on 74ab8aa7. The walk of a local mailbox's
  refs/heads counts the folder itself among its 1024 entries, so a
  mailbox with 1024 entries under it is already not watched; the page
  said "more than 1024". It now says "1024 entries or more", which is
  what the code does.

- let a read queued for the shared reader end with its caller ([7a78486](https://github.com/yohimik/dispat/commit/7a784863c33437199b5e8812e78f6b83a2cd9976)) (by yohimik, Claude Opus 5.5)
  Review E, finding 12, on 3f75c81f. The reads of a store's shared object
  reader took turns on a mutex, so a read queued behind a stalled one was
  released only by the holder's context, not by its own: a caller whose
  deadline passed kept waiting for as long as the holder did.

  The reads now take turns on a one-slot channel and wait for it on their
  own context, so a queued read answers its caller's end at once; the read
  that holds the reader still ends it when its own caller ends. The stop
  function of the kill is named for what it is.

- unlock a relative worktree record of a gone task folder ([f18989f](https://github.com/yohimik/dispat/commit/f18989f0358dc76dcd7c4236e34c4a17a0bebc27)) (by yohimik, Claude Opus 5.5)
  Review E, finding 11, on a64858dd. A git that writes worktree records
  with relative paths (worktree.useRelativePaths, git 2.48 and later)
  states the record's gitdir relative to the record itself. The unlock of
  a killed add's record resolved it against the process's directory, did
  not find it under the owned task folders, and left it locked, so git's
  prune kept it for good, as before a64858dd.

  The path is now resolved against the record when it is relative.

- remove a panicked task's checkout once its command ended ([c1b342f](https://github.com/yohimik/dispat/commit/c1b342f2f6ab7e918089ecc88fe4d676c818910a)) (by yohimik, Claude Opus 5.5)
  Review E, finding 4, on 15d2f5c5. recoverTask removes the checkout of a
  panicked task whose command never started or whose process group is
  known stopped, but the task was marked stopped only in answerTask, after
  runTask returned. A panic in runTask after the command had ended (the
  output capture, the stray-write count, the checks after the frame) left
  the folder and its worktree records until the next start of the node.

  runTask now marks the process group ended as soon as the frame returned
  without unsettled effects: the runner has then killed and waited for
  the group, so nothing of the task can still run in the checkout.

- let a Result wait for a settlement only while it can come ([fc45a88](https://github.com/yohimik/dispat/commit/fc45a88651b7955dd3caf03d1a4b1db152f79f84)) (by yohimik, Claude Opus 5.5)
  Review E, findings 2, 3, 6 and 7, on 83265395.

  A continuation joined the settling list only after its Result's first
  transaction was written, so a Result arriving during that transaction,
  the closest form of two nodes finishing together, queued on the broker
  mutex and was judged before the earlier Result's T2. It now joins when
  it is registered, in the Result's arrival order; a Result refused with
  it abandons it and that releases its waiters at once.

  A continuation whose T2 is slow (large output admission, a failed
  cause, an unresolved push) made every Result arriving meanwhile wait
  the full 25 ms for nothing. A Result no longer waits for one pending
  longer than twice the wait, nor for one that an earlier Result already
  waited for until the bound.

  The answer of a decided continuation no longer starts one goroutine per
  answer to forget it: it forgets the entry when the broker is free, and
  otherwise the next registered continuation forgets every decided one.

  The test of the wait asserts the order (the earlier continuation was
  decided when the later Result's judgement ended) instead of comparing
  two clocks taken in two goroutines.

- let a stopped read ahead finish its read in flight ([a751ea5](https://github.com/yohimik/dispat/commit/a751ea5d6e8651254eb34a770e0fc382f8d42f98)) (by yohimik, Claude Opus 5.5)
  Since 3f75c81f a shared read whose caller's context ends kills the
  shared cat-file reader under it. The turn of a Result read ahead stops
  the reads ahead once the unpacking is over, which is the moment their
  first shared read is in flight, so every accepted Result that was read
  ahead killed the first node's reader and its turn, under the broker
  mutex, started another: 16 of 16 Results in the review's counter.

  The reads ahead now run on a context of their own, without the turn's
  cancellation and bounded at 2 s, and look at the turn's context between
  their reads: a stop ends them after the read in flight, and a read
  still blocked at the bound is ended as before, so a stalled reader is
  still killed and its caller released (review D-3). The same counter
  now starts 0 readers over 16 Results.

- flush the objects of a synced copy at once ([ba248c7](https://github.com/yohimik/dispat/commit/ba248c73d625796a5847b863c8f41faa05230c6c)) (by yohimik, Claude Opus 5.5)
  A copy of 100 objects or more syncs every object file before its name
  appears, then the folders and the store. It flushed one file after the
  other, so graph initialization in the wide cell waited 36 ms for 100
  flushes of 0.37 ms each, while a copy of 95 objects in the chain cell
  synced nothing and took 14 ms.

  A synced write now writes and flushes every object to a temporary file
  on eight workers, then gives the objects their names layer by layer,
  the objects a name refers to first, then flushes the folders at once
  and the store last. Every object is still on disk before its name is,
  and everything before the write returns and the refs move. A write of
  fewer objects is unchanged. In the wide cell graph initialization went
  from 56 to 36 ms (median of three, 34 to 44 ms).

- persist a probe's claim and result in one push ([ffe6e40](https://github.com/yohimik/dispat/commit/ffe6e40cefd3ece7448f1a25c3ca56145b786199)) (by yohimik, Claude Opus 5.5)
  The first node persisted an accepted probe reply with two leased pushes,
  first the claim and then the result, about 3 ms each, before it answered
  the node. §28.4 asks the first node to persist the Claim and the Result
  on its owned probe ref; nothing reads the ref while it holds the claim
  alone, and every reader accepts a result whose parent is the claim.

  The mailbox can now write a chain of messages and move the branch to
  the last of them in one push under the same lease. A probe reply uses
  it, so the ref goes from the assignment straight to the result. A ref
  an earlier release left at a claim still gets its result.

- write a release's reservation roots while probes are out ([24319ec](https://github.com/yohimik/dispat/commit/24319ecf9240c78ea1b3e5531d0f651cd8470ca5)) (by yohimik, Claude Opus 5.5)
  A sweep wrote the reservation roots of its command tasks while it
  waited for the probe replies. A release did not, so its graph
  initialization wrote every root itself: 115 objects and 20 ms in the
  release cell, on the path to its first task.

  Release preflight now names the same roots from the inventory it already
  computes, before it offers the probes. As for a sweep, the first node
  stands in for the roster, and graph initialization checks each root
  written ahead against the one the fixed graph needs.

- do not stamp a mailbox whose branch folder is a link ([74ab8aa](https://github.com/yohimik/dispat/commit/74ab8aa704ba563bca19a7cb277b8f6c875862f4)) (by yohimik, Claude Opus 5.5)
  A local mailbox's change stamp walks the ref files under refs/heads. A
  walk does not follow a symbolic link, so a linked refs/heads or a
  linked folder inside it gave a stamp that never changed, while the
  worker still logged that it watched the mailbox.

  The stamp now answers not stamped when refs/heads or an entry under it
  is a symbolic link, so the worker keeps its poll rhythm. The page on
  distributed execution now names that case and the 1024-entry bound.

- see an interrupt while graph init waits for roots ahead ([4ad5ccf](https://github.com/yohimik/dispat/commit/4ad5ccfe50283e6bb09309a1c21a1a81df260a62)) (by yohimik, Claude Opus 5.5)
  Graph initialization waited for the writer of the reservation roots
  written ahead without its context. The writer runs detached from the
  run's cancellation, so an interrupt in that wait was not seen until
  every root was written.

  The wait now also selects on the context. On an interrupt it stops the
  writer, waits for it to end, so nothing is left running, and answers
  the interrupt itself rather than a write error.

- answer a checkout removal's failure as an error ([3e752ac](https://github.com/yohimik/dispat/commit/3e752acfe3307cd27fca173385c68e981636413b)) (by yohimik, Claude Opus 5.5)
  Checkout.Remove answered a bool, which the naming rules read as a
  predicate; it answers the removal's error instead, nil when every
  worktree was removed.

- write an accepted Result's settlement before a later Result ([8326539](https://github.com/yohimik/dispat/commit/83265395f99dec45bc0d51094f7fd7f785addf06)) (by yohimik, Claude Opus 5.5)
  Two nodes that finish together were answered after four transactions in
  the order T1a, T1b, T2a, T2b: the later Result took the broker while the
  earlier one's package settlement (T2a) waited for it, and the earlier
  node's answer then waited for the broker again after T2a was written.

  A Result now waits, before it is judged and for at most 25 ms, while a
  continuation that came with an earlier accepted Result waits for its T2,
  and a decided continuation is answered without taking the broker. The
  order becomes T1a, T2a, T1b, T2b and the first node is answered at T2a.
  §28.4: "The first node decides proposals and Result submissions in the
  order it receives them"; the continuation arrived with the earlier
  Result, before the later one. "An admitted continuation is the last
  event of the package settlement transaction" and "The first node answers
  the Result once its acceptance is durable" are unchanged.

  Long, first turnover pair (ms after the first work end): first node
  answered at 54 instead of 63, second at 73 (71 before); gaps 67-71 against
  73-82 (one run each; REPS=3 in the hand-back).

- keep the shared reader when a tree is left to ls-tree ([c76b791](https://github.com/yohimik/dispat/commit/c76b791e3970987de7e3775977d3cbd61aaf9bda)) (by yohimik, Claude Opus 5.5)
  A tree whose blobs weighed more than the shared listing reads was refused
  mid-blob, which ended the shared reader; the next read started another.

  Each blob's size is now taken from its header before its contents are
  read: a blob is read past, and once the total passes the bound the walk
  stops with an answer that leaves the reader at an object boundary. Only a
  blob over 8 MiB, which costs more to read past than a new reader, still
  ends it. The fallback is logged at debug.

- forget the locked record a killed worktree add leaves ([a64858d](https://github.com/yohimik/dispat/commit/a64858dd04b28d66a9e255a28d5e57cd70a15cca)) (by yohimik, Claude Opus 5.5)
  A `git worktree add` locks the record it writes and unlocks it when done.
  One that was killed never unlocks, and `git worktree prune` keeps a locked
  record for good, so the cache kept a record for a task folder the next
  start of the node had deleted.

  The prune of a task checkout now first unlocks every record whose folder
  lies under the node's own task folder and is gone, which is what `git
  worktree unlock` does, and the prune then forgets it. A record of a folder
  elsewhere, or one whose gitdir was not written yet, is left alone.

- expire the shared prune once a failed checkout's folder is gone ([de199ea](https://github.com/yohimik/dispat/commit/de199ea97588ffe4b394189b8561af7507753f03)) (by yohimik, Claude Opus 5.5)
  A removal that failed expired the process's prune before its task folder
  was deleted. Another task's prune that ran in between still saw the folder,
  kept its record and marked the records current again; the folder was then
  deleted and its record was never forgotten.

  Remove now answers whether it removed every worktree, and the worker's
  removeTaskCheckout expires the prune after deleting the folder, so the next
  prune sees the folder gone.

- give a worktree prune the turn a worktree add takes ([b2d9e17](https://github.com/yohimik/dispat/commit/b2d9e170827261301811a8722bf6026ff5e1183a)) (by yohimik, Claude Opus 5.5)
  The process's prune ran outside the worktree admission, so on a node with
  one slot it could run beside the worktree add of a continuation whose
  record was still being written. A prune now takes the exclusive turn of a
  worktree add: it waits for a running add, and an add waits for it.

- end a shared object read when its caller ends ([3f75c81](https://github.com/yohimik/dispat/commit/3f75c81f26a0cc5618c3ff00cded34e0ed9ad81b)) (by yohimik, Claude Opus 5.5)
  A read on the shared cat-file reader ran on a reader started without the
  caller's context, under the batch's lock, so a reader that stopped
  answering held its caller and every read queued behind it for good.

  The caller's context now kills the reader's process when it ends during
  the read (cancelling it only asks, which a stopped process never hears).
  The read returns the caller's error at once, the reader is ended like
  after any other failure, and the next read starts a fresh one. Only the
  read holding the reader is on it, so no other caller's answer is touched.
  A caller that ended is not repeated on a reader of its own.

- remove a task's checkout when the task panics ([15d2f5c](https://github.com/yohimik/dispat/commit/15d2f5c5eff2ab3985f501abe9097d32fa1dcc89)) (by yohimik, Claude Opus 5.5)
  The release of a task's checkout was registered by answerTask once runTask
  returned, so a panic inside runTask unwound past it and left the folder
  and its worktree records until the next start of the node.

  runTask's deferred function now also puts the release on the task, and
  recoverTask runs it after reporting the failure when nothing of the task
  can still run in the folder: its command never started or its process
  group is known stopped. A command the panic interrupted keeps its folder
  for the next start to clear, as before. The slot is returned by the
  goroutine's own deferred release, unchanged.

- decline a checkout ahead on every way git could run code ([7b1bc37](https://github.com/yohimik/dispat/commit/7b1bc37bf793f6847d8a8fec5494b67e8dacfca3)) (by yohimik, Claude Opus 5.5)
  The probe enumerated two hooks and resolved core.hooksPath against the
  cache, so a post-index-change hook, a relative core.hooksPath (resolved in
  the new worktree, running the snapshot's own files), a configured hook and
  configuration included for the new worktree's git directory all ran
  before the claim was confirmed.

  What `git worktree add` can execute on git 2.30 to 2.54, and the check:
  - a hook file of any name in the hooks folder (post-checkout,
    reference-transaction, post-index-change, any later one): the folder is
    listed and any executable non-sample file declines; on Windows any
    file, <name>.exe included;
  - a hook found through a relative core.hooksPath: declines;
  - a hook in an absolute core.hooksPath: that folder is listed;
  - a configured hook (git 2.54 hook.<name>.command/event): any hook.*
    setting declines;
  - a smudge or long-running filter driver: filter.*.smudge/process
    declines;
  - a file-system monitor: core.fsmonitor declines unless false or empty;
  - config the new worktree reads and the cache does not: an includeIf on
    gitdir:, gitdir/i: or onbranch: declines; include and hasconfig: read
    the same and are covered by the checks above.

  The configuration judgement is remembered per process until the store's
  config file changes or a minute passes, like the path mailbox settings,
  so a hand-off starts no git process for it; the hooks folder is listed
  each time. The reason is logged at info once, then at debug.

- name the probed worker in its own field of a probe lock line ([084e7d5](https://github.com/yohimik/dispat/commit/084e7d5fc6dd448aeeb7dd2eb7970ab7d368c8cc)) (by yohimik, Claude Opus 5.5)
  The trace line written when a probe reply takes its node's lock put the
  probed worker under the node field, which names the machine that wrote
  the line, so the first node's own line named the worker instead of
  itself. The worker now goes under the worker field the first node's
  other lines about a worker use. TestExecutionEveryLogLineNamesItsNode
  failed on every run without this and passes with it.

- remove a task's checkout after its result is sent ([176ea95](https://github.com/yohimik/dispat/commit/176ea957556701d8f5228a8f994f7401bfbb792e)) (by yohimik, Claude Opus 5.5)
  A finished task removed its worktrees and folder before its Result was
  built, so every hop waited for a worktree removal, an occasional prune
  and a recursive delete. Nothing the Result carries is read from the
  checkout by then: its outputs are objects in the store and its exports
  are values. The task now hands the removal to its caller, which runs it
  once the reply is sent, whatever the reply was; a task whose process
  group was not proved stopped still keeps its folder.

- list a small output tree on the store's shared reader ([b5ddb6e](https://github.com/yohimik/dispat/commit/b5ddb6e58ae3de7fde1f30a62d6d057b6fc76abe)) (by yohimik, Claude Opus 5.5)
  Every Result's output tree was listed by ls-tree before it was checked
  against its manifest, on the admission path. A small tree is now read
  on the store's shared object reader: its tree objects, and each blob's
  header for the size ls-tree prints, reading past at most 1 MiB of blob
  contents per listing. The listing is read whole before anything is
  visited, so any object it leaves to git costs one ls-tree and never a
  visit twice. A collection now ends the shared reader too, whose process
  may still hold the packs the collection deleted.

- materialize a claimed task's checkout while its claim settles ([9155d8b](https://github.com/yohimik/dispat/commit/9155d8b3783a5fab6bfc61fe5334ed2c9d8d8111)) (by yohimik, Claude Opus 5.5)
  Once the first node accepts a claim, the node publishes its pending ref and
  reads the task branch again before any command of the task may start, and
  only then began to add the task's worktrees: about six milliseconds of
  `git worktree add` on every hand-off, after two steps it does not depend
  on.

  The checkout is now materialized beside those two steps, from the verified
  assignment's exact snapshots into the attempt's own task folder, and the
  task waits for it before it installs its inputs. No command runs before the
  pending ref is confirmed and the branch read again, as before. A claim that
  does not start (a withdrawal seen after the pending ref, an error, a seen
  set that cannot be written) removes the checkout and its task folder; the
  folder of a process that stopped in between is cleared by the node's next
  start like any other.

  The inputs a granted continuation binds are verified before
  startReturnedClaim, so before anything is materialized: a mismatch is
  reported without a checkout.

  Materializing ahead must run no configured code before the pending ref is
  confirmed. It starts `git config -z --get-regexp` for the filter drivers
  and file-system monitor, `git rev-parse --git-path` for the post-checkout
  and reference-transaction hooks, and one `git worktree add --detach` per
  repository; a checkout that does not start adds `git worktree remove
  --force` and, when due, `git worktree prune`. Of these only `worktree add`
  can run configured code: those two hooks, a smudge or long-running filter
  driver (Git LFS's among them) and a file-system monitor, from the node's or
  the cache's configuration. The task's own checkout runs them exactly as
  before, so where any is configured nothing is made ahead: the checkout is
  materialized after the pending ref is confirmed, with a debug line naming
  the reason.

  Tests: a checkout materialized ahead holds every repository at its snapshot
  in the attempt's folder and is removed with no worktree record left; a claim
  the branch moved past, a claim whose mailbox is gone and a claim whose lookup
  is cancelled each remove the checkout they materialized and leave no
  record; a started task runs in the checkout materialized ahead; with either
  hook (in the hooks folder or core.hooksPath), a smudge or long-running
  filter or a file-system monitor configured, nothing is added ahead and the
  task still runs; a hook file git would not execute holds nothing back; a
  continuation that fails its verification adds no worktree.

- prune task worktrees when records may have been left ([186f2dc](https://github.com/yohimik/dispat/commit/186f2dc6f089e36022016296ff362178dd628f26)) (by yohimik, Claude Opus 5.5)
  Every task ended with `git worktree remove` and then `git worktree prune`.
  A successful remove leaves no record behind, and a failed one skips the
  prune, so a prune forgets only records an interrupted earlier process left,
  or the record of a removal that failed once its task folder was deleted
  around it. A serving node now prunes at the first removal of the process
  and at the first removal after one that failed; every other task removes
  its worktree alone.

  Tests: three checkouts of one process add and remove their worktrees, the
  first also pruning the record an interrupted process left, and none leaves
  a record behind; after a removal that failed and whose folder was then
  deleted, the next removal prunes the record it left, and the one after it
  does not prune again.

- capture a small output set without a git process ([c3c33c1](https://github.com/yohimik/dispat/commit/c3c33c16bb43bc2c65cd7b5e3fffb4f9186b78fb)) (by yohimik, Claude Opus 5.5)
  Capturing a task's outputs staged them through a temporary index
  (`rev-parse --show-prefix`, `hash-object`, `update-index`, `write-tree`),
  listed the tree with `ls-tree` and read every blob back through a batch
  reader to digest it: six git processes for a set that is usually a handful
  of files.

  A node now captures a set of at most 256 regular files and 8 MiB in process
  when every name is plain and the package folder sits at its package path in
  the checkout. The files are read once; their blobs and trees are the ones git
  writes for them, named by the same hash, and are written into the node's
  store by the loose object writer, which leaves anything it cannot prove to
  `git unpack-objects`. The listing comes from what was written and the
  digests from the same bytes. A link, a nested repository, a hidden name, a
  name with a character other than a letter, a digit, `-`, `_` or `.`, a
  larger set and a folder reached through a link are captured by git exactly
  as before, from nothing.

  Tests: for an empty root, nested folders, the executable bit, names that
  sort with care (`a.b`, `a/b`, `a-b`, `a0`, `A`), a package at the root and a
  one-megabyte file, the in-process capture answers the tree, entries and
  digests git's capture answers, and `git fsck --strict` finds every object it
  wrote; a link, a hidden name, a space and a set past the bound fall back to
  git with the same result; a second capture starts no git process.

  The integration rows that fail a capture's git processes build one more,
  empty output whose name holds a space, which keeps their capture on git.

- read signed messages on the store's shared object reader ([ddc0c56](https://github.com/yohimik/dispat/commit/ddc0c56aca600862179a7c83ff5530fa4d0c4895)) (by yohimik, Claude Opus 5.5)
  A store that keeps an object memo also keeps one `git cat-file --batch`
  running, yet the reads a hand-off makes most often each started a reader of
  their own: every signed document and its signature, every receipt chain's
  parents and every prefetch of message trees. In a traced twelve-task chain
  that was fourteen reader processes per task on the node that ran it and nine
  on the first node.

  These reads now go through the shared reader. Its answers are checked as
  before, object by object: a header naming the exact id, the length within
  the read's ceiling and the terminating newline, and a document is accepted
  only under a valid signature. A read the shared reader cannot answer is
  repeated on a reader of its own, which must end cleanly; a read past a
  ceiling is refused without a repeat and ends the shared reader. A cancelled
  read stops before it asks. The exit status of the shared reader's process,
  which outlives the read, is no longer part of accepting a document.

  Tests: signed documents read again after the cache is forgotten start no git
  process once the shared reader runs, and a prefetch starts none either; a
  reader that does not answer fails the read; the document cache's tests
  observe a store read by the shared reader starting again.

  No reader process starts on the first node after a Result arrives, so the
  integration rows about a read that fails there now fail one request of its
  reader, armed by the pack index of the Result's objects. The stand-in that
  answers a corrupt message size looks at every request of a reader, not
  only its first.

  A receipt lookup reading its task branch's history three times starts no
  reader process; before, each lookup started one (test). The integration
  row about the ready frame's transient import failure now fails the shared
  reader's answer about the provider's Result commit, the first such request
  after the frame reads its pinned snapshot, and then the `rev-parse` it
  falls back to.

- answer object types and commit trees on the shared reader ([fe1aaf0](https://github.com/yohimik/dispat/commit/fe1aaf062732ab4df666528d93c5a89561c4624c)) (by yohimik, Claude Opus 5.5)
  Every Result a first node admits asked `git cat-file -t` whether the
  unpacked commit is a commit, every result a node packs asked the same, and
  every input capture asked `git rev-parse <commit>^{commit}` twice to import
  a snapshot from the checkout into the store that is the same repository.
  The type of an object and the tree a commit names are part of the object's
  bytes, which its id is a digest of, and a store that keeps the shared batch
  reader already has a process that answers them.

  ObjectType and CommitTreeOID now ask the store's shared reader first, with
  replacement objects disabled as before, and ImportCommitFrom asks it whether
  the source and the store hold the commit, using the store itself as the
  source when the source is the store's own folder. Nothing is kept between
  reads. An object the shared reader does not hold, a store without one and a
  read that fails are asked of git as before, so a miss is answered exactly as
  it was. Each answer leaves a trace line naming the question and the object.

  Tests: a store with a running shared reader answers object types and commit
  trees, and imports a commit from its own folder, with no git process; an
  absent object is still asked of `cat-file`; a tree is still refused as a
  commit; an import from another repository still fetches.

  Whether a store holds a commit is asked of the shared reader alone. A read
  it fails is answered by `rev-parse`, not repeated first on a reader of the
  question's own: such a reader reads the same store the one-shot command
  reads, so it answers nothing the command does not. A failure on the shared
  reader during a ready frame's import therefore still reaches `rev-parse`,
  which is the call whose failure a choreographer's selection retries.

  More tests: a corrupt shared answer about a commit is left to `rev-parse`
  with no other reader started; on the shared reader, the parents of a commit
  cost no process, and an answer with another id, short contents, no
  terminator, another type, an invalid size, a malformed body or a claim of
  absence is never accepted: the read is repeated on a reader of its own,
  whose answer rules, and fails when that reader gives the same answer; a
  commit header past its bound is refused without a repeat and ends the
  shared reader.

- stop at a remembered closure only while the source holds it ([61beb14](https://github.com/yohimik/dispat/commit/61beb14e8472650abb54c1eb528203d660d625fd)) (by yohimik, Claude Opus 5.5)
  The closure memo let a path write stop at a commit it copied before
  without reading this side. git push reads every commit no ref of the
  destination reaches, so when this side lost such a commit, for example to
  an idle collection after a failed publication, git push fails while the
  path write succeeded. The execution test of a result pack kept unresolved
  across a collection caught it: the refusal it requires became a
  publication.

  The walk now stops at a remembered commit only when the destination still
  holds it readable and this side can read it too. For a parent the read is
  the one the walk makes anyway; for a tip it is one more read.

  The feed read test counted git processes to show that another reader
  lists the remote on every read. Pattern listings of a path remote now
  read ref files, so the test states GIT_ALLOW_PROTOCOL to keep the listing
  a process it can count.

- stop path copies at held closures and list patterns from files ([311034f](https://github.com/yohimik/dispat/commit/311034f511d5c00c8c3f679a70e5375e5a5dc45a)) (by yohimik, Claude Opus 5.5)
  Three costs remained on a path hop after the copy past the unpack limit.

  A fetch walked past commits the checkout already held, about 50 objects a
  hop, because no ref points at the coordinator history an earlier hop
  fetched. A copy now remembers, per handle, the commits it copied whole for
  an hour. git prunes no unreferenced object younger than gc.pruneExpire,
  two weeks by default, so such a commit and all it reaches are still there.
  A remembered commit counts only when the store still holds it readable,
  and a store that states gc.pruneExpire uses only its refs. The memo keeps
  at most 4096 commits.

  A fetch started one git update-ref per operation. It now uses a ref
  transaction session of its own, like a write. Each exchange with a
  session has a trace line with its steps and time.

  A pattern listing always ran git for-each-ref. It now reads the ref files
  too. A wildcard pattern whose matches include a tag object still goes to
  for-each-ref, which peels it.

  Chain compilation, three runs each, quiet host, p22b image:
  - the previous commit: hop median 69.8 ms, wall 2.43 s
  - this commit without the memo: 65.0 ms, wall 2.37 s
  - this commit: 62.7 ms, wall 2.29 s
  - coordinator for-each-ref 69 to 0, update-ref 29 to 4; git processes
    443 to 342 (coordinator), 471 to 378 (node-2)
  - the path share of a worker hop went from about 11 ms to about 5.8 ms

- hold a loose object another path write landed alongside ([b629a2a](https://github.com/yohimik/dispat/commit/b629a2a45f5424b79c9d0b63163ea0fd9d3f3b90)) (by yohimik, Claude Opus 5.5)
  A path write looks at an object's loose file and then asks the store's
  object reader about the objects it did not find. When another write to the
  same store lands the same object in between, the reader answers that it
  holds it, and the write was judged to meet an object held only in a pack
  and went to git push.

  That was every "outside its loose objects" hand-over seen in the chain
  measurements: four of twelve runs, each on an object the coordinator had
  just written in process. The loose file is now read again before the
  object is judged to be in a pack; a whole file is held and renewed.

- copy past git's default unpack limit and sync such copies ([5b8d47a](https://github.com/yohimik/dispat/commit/5b8d47a9f7ef65f7ed1c039fd42007a30d2dc385)) (by yohimik, Claude Opus 5.5)
  A path copy of 100 objects or more was left to git push or git fetch,
  because git keeps such a transfer as a pack. That cost three git fetches
  per worker and run. The limit is now obeyed only when a configuration
  states it (receive.unpackLimit for a write, fetch.unpackLimit for a
  fetch, else transfer.unpackLimit, as git resolves them). With git's
  default, a copy goes up to its own ceilings of 1024 objects and 8 MiB,
  which are found before anything is written.

  git syncs the pack it keeps, and does not sync loose objects. So a copy of
  100 objects or more now syncs every object file it wrote or found held,
  then each folder they are in and the object folder, before it returns
  and before the refs move. A store whose configuration states how git
  syncs is already left to git, so the default fsync method is the one
  applied; on macOS Go's Sync is a full flush, as git's is there.

- check path mailbox gates at every operation and close gaps ([212d5e1](https://github.com/yohimik/dispat/commit/212d5e1e5888890aec4203dd1993183786e513f8)) (by yohimik, Claude Opus 5.5)
  Several reasons to leave an operation to git were missed or judged once:
  - A url.<base>.insteadOf or pushInsteadOf stated several times was read by
    its last value only. Every value is now checked.
  - GIT_ALLOW_PROTOCOL, protocol.allow and protocol.file.allow, by which git
    may refuse a path, were not looked at. They now leave the operation to
    git, which decides.
  - In a reftable mailbox HEAD is a stub file, so a delete of the branch
    HEAD names was not refused as receive-pack refuses it. Deletes in such a
    repository now go to git push.
  - The address rewrites, GIT_NAMESPACE and the owner were judged once per
    handle, and the checkout's pre-push hook path was resolved once. They
    are now checked at every operation; the checkout is described again
    when its configuration file changes and at least once a minute.

  Also:
  - An exact listing falls back to for-each-ref on any ref file error, not
    only on the reader's own refusals.
  - A ref id of the other object format's length is taken for broken.
  - A failed settings read on a fetch is no longer warned as an operator's
    reason.
  - The delete line names its results.
  - The delete helpers take one batch value.

  The docs state the remaining fallbacks of the reader, a fetch of a
  branch the repository does not hold, that a shallow checkout gets a debug
  line, the per-operation checks, the loose objects a refused write leaves
  until git gc, and that git's SHA-1 collision detection is not repeated.

- answer unknown when a path ref helper cannot start or dies ([5102c42](https://github.com/yohimik/dispat/commit/5102c429c2c88fa0427de7a269f87e1ec5effbc1)) (by yohimik, Claude Opus 5.5)
  A transaction whose `git update-ref --stdin` could not be started, or was
  ended by a signal before it prepared, was answered as refused. Nothing had
  moved, but nothing had answered either: the transport answers unknown
  when its helper dies, and the ledger drops a pending transaction once its
  refusal retries are used up. Such a transaction is now unknown. Refused
  stays for a transaction git itself declined to prepare, which is a
  process that exited on its own with an error status.

  The start of a transaction, its commands and its prepare step now go to
  git in one write, and the answers are read in order; the commit step is
  still sent only after `prepare: ok`. A reused process that does not answer
  the start is replaced once, as before.

  Tests cover a lock git refuses at prepare, a helper that cannot start, and
  a caller that stops waiting after the commit step was written.

- verify the refs a path copy stopped at in its transaction ([2f37361](https://github.com/yohimik/dispat/commit/2f37361f6d2e6e805d9329e7658040c31a61d55d)) (by yohimik, Claude Opus 5.5)
  A copy leaves objects out because a ref of the destination reaches them.
  Only the leased refs were stated in the write's transaction: a ref the
  copy widened to, and every ref of a fetch, were read, relied on and never
  checked again, and a fetch set its transport refs with no old value.

  The walk now records each ref it stopped at with the value it read. A
  write adds a verify line for each one it does not lease; a fetch states
  the value each transport ref was read at and verifies the rest. When a
  verified ref moved, nothing moves and the operation is left to git push
  or git fetch, which copy against the refs as they are then. A leased ref
  that moved is still a lost lease.

  A `git gc --prune=now` that removes objects a ref still reaches is
  outside this, as it is outside git push, whose connectivity check and ref
  update are not atomic either. The header comment says so.

- read held loose objects back before a path copy trusts them ([5cdcaa0](https://github.com/yohimik/dispat/commit/5cdcaa0e5d3461fa7cafaa40cf3094ced0c3a439)) (by yohimik, Claude Opus 5.5)
  A loose file under an object's name was taken for the object without being
  read. An empty or cut file, as a power loss after an unsynced write leaves
  it, let a direct write move a branch onto a tree git cannot read, and let a
  direct fetch answer success over it. git push and git fetch over file://
  refuse the same state.

  The writer now reads a held loose file back whole, inflates it and compares
  it byte for byte with the object, before it renews the file and counts the
  object as held, and does the same when a link finds the name taken. A file
  that does not hold its object leaves the write to git, and is kept.

  A ref value of the destination now counts as boundary only when the
  destination holds that commit and can read it: a loose file that inflates
  whole and hashes to its name, or else one the store's reader types as a
  commit. A transport ref naming a commit the checkout lost no longer lets a
  fetch answer success without the commit; the commit is copied again.

  The tests that used `git fsck --connectivity-only` as their oracle, which
  finds missing objects but not unreadable ones, use `git fsck --strict`.

- read path mailbox refs loose first and recheck lease losses ([d1e7592](https://github.com/yohimik/dispat/commit/d1e7592af5f450297bd98bf0e369159a5ed09c24)) (by yohimik, Claude Opus 5.5)
  The ref file reader read packed-refs before the loose files. A ref packed
  by `git pack-refs --prune` between the two reads was found in neither, or
  at an old packed value. It now reads as git's files backend does: every
  loose file first, then packed-refs, opened after the loose misses, for
  exact reads and listings alike. A packed-refs parse is kept only when the
  file was older than the parse by two seconds, git's rule for racy
  timestamps, and a lost lease is reported only after a fresh parse.

  At-most-once was not broken by the old order. Every mutation of the
  mailbox is an update-ref transaction that states each ref's old value
  and is checked under git's lock, so a stale read can only make a write
  fail, never apply one that should not. Per caller:
  - worker_pickup.go:304 (pickupRemoteTip): a false absent fails the
    result return with workerPickupPendingMissingError. The worker logs
    that the result could not be reported, the same path as a lost report.
    No ref moves.
  - mailbox.go:744 (readRemoteTips, ledger exact listing): a false absent
    or old value becomes the lease of the next write, which git rejects.
  - mailbox.go:811 (vanished): a false vanished drops the fetched ref and
    its memo; the next poll fetches it again.
  - decideUpdates to ActivateReserved: a false ErrLeaseRejected is
    reported for a write that indeed did not happen, before any
    transaction ran; pushNotLanded is true.
  These were liveness faults: spurious stale answers and one failed
  result return.

- list the ledger once per close decision ([db004c7](https://github.com/yohimik/dispat/commit/db004c729108d33355d1828e67adad5912018ddf)) (by yohimik, Claude Opus 5.5)
  A run's close fences admission and seals the ledger, two signed ledger
  transactions. Each listed the ledger branch before its write, again for
  the write's compare and swap, and again after the write landed: seven
  listings in a close, six on the path of a finished run, 0.5 to 0.6 ms
  each after the last result.

  The fence and each seal now run as one ledger read step, as claim
  admission, Result admission and settlement already do. Within the step
  the tip read first, or the tip the write was seen to land at, stands for
  the remote tip. Nothing is kept from one step to the next, so the seal
  still lists the ledger after the fence. A close lists it 3 times instead
  of 7.

  Kept: the fence and the seal are still separate signed transactions in
  the same order, each still a leased compare and swap on the exact prior
  tip, and a seal still refuses an active or unfinished task. The probe
  refs are still deleted with their leases after the seal.

- create the graph root with the task refs it enumerates ([7ef821d](https://github.com/yohimik/dispat/commit/7ef821d96ded2a1ae97149fad290f1f84cab9201)) (by yohimik, Claude Opus 5.5)
  Graph initialization made four atomic changes after preflight: the task,
  ledger and slot refs, then the graph root, then the signed
  initialization-complete ledger event, then the slot activations. The
  graph root's own create cost a push and its reads, 3 to 4 ms.

  The root enumerates the reservation roots of the task refs, which are
  known before any ref is created, so it is now written first and created
  in the final atomic push of the initial refs: when they fit, the same
  push; when the final push is full, one push right after it, as before.

  Section 28.3 says: "A signed initialization-complete ledger event names
  the root OID; the first node publishes that event only after every
  bounded task-ref initialization batch settles at exact OIDs." Section
  28.4 says: "The complete initialization must settle at exact OIDs and
  publish its signed graph root before execution or late-join acceptance
  starts." Neither orders the root after the task refs. The event still
  follows every settled push, and the slot activations still follow the
  event. A reader can no longer see task refs without their root; it sees
  no state it could not see before, because the root has always been
  visible with every task ref and without the event in between. The root
  is never in a push ahead of a task ref it names.

  Mechanism check in the wide cell: three atomic changes instead of four,
  and graph initialization took 41 ms instead of 51 to 58 ms with the
  roots written ahead.

- write the reservation roots while probe replies are awaited ([27ba44e](https://github.com/yohimik/dispat/commit/27ba44ecef4643f1957f4506f8dbf4954f6d077b)) (by yohimik, Claude Opus 5.5)
  After the last probe is offered the first node waits about 40 ms for the
  replies and does nothing. Graph initialization then wrote the signed
  reservation root of every command task, 80 objects and 15 ms in the wide
  cell, before its first push.

  A root names the run, plan, generation, task, kind, attempt bound and
  retained bootstrap, and nothing about which nodes answer. Preflight now
  writes the roots of the sweep's command tasks once every probe has been
  offered or has failed, and graph initialization uses a root written
  ahead only when it equals the one the fixed graph needs, apart from its
  time of issue. Any other root is written there as before.

  Ordering argument. The writer starts after the bootstrap and after every
  probe was offered, so the probes and the bootstrap they carry come first
  as before. It writes only unreferenced objects into the first node's own
  store, where graph initialization writes them anyway. It creates no ref
  and copies nothing to the canonical mailbox: the roots reach the mailbox
  only through the first atomic create of graph initialization, after the
  roster is fixed, in the same push as today. A refused preflight, a
  failed probe or a closed run stops the writer and waits for it before it
  returns, so nothing is written afterwards, and what it wrote stays
  unreferenced. A smaller roster changes no root: the roster only names
  the nodes a task may run on. A graph whose tasks, kinds or bounds differ
  from the drafts misses the exact match and gets fresh roots. The time of
  issue is the writer's clock after the bootstrap, and it bounds replay and
  nothing else.

  Mechanism check in the wide cell: 16 roots written ahead in 24.5 ms while
  the replies were awaited, and graph initialization used all 16.

- capture the input state once and keep it after planning ([d2bba86](https://github.com/yohimik/dispat/commit/d2bba8650b7d2a28ba905522c0bc74b510b58cd6)) (by yohimik, Claude Opus 5.5)
  A distributed run captured the checkout before planning and again after
  it, with the plan's output roots, and refused when the two trees
  differed. Each capture hashed the working state twice, once for its
  baseline and once for its commit, wrote a commit, imported it into the
  store and read its tree back: 13 git processes, 7 to 8 ms before the
  probe, twice.

  A capture now commits its baseline's tree: the baseline is the working
  state hashed under the snapshot guard an instant earlier, so it is a
  capture of its own. Its tree is known, so it is not read back, and a
  store that is the checkout itself is not asked to import what was just
  written there. The capture after planning is handed the one before it:
  a repository whose baseline still hashes to the planned tree on the
  planned head keeps the planned commit, and the index locations are not
  asked for again. That capture runs 3 processes instead of 13.

  The check is unchanged. A checkout that moved during planning hashes to
  another tree, gets a commit of its own and is refused as before, and
  the commit a run signs is now the one the planner was handed.

- keep the planning snapshot's import as one pack ([8e1ebc7](https://github.com/yohimik/dispat/commit/8e1ebc70d558f3a478a3a0df6145a39fb66db813)) (by yohimik, Claude Opus 5.5)
  The first node plans from a private copy of the pinned input state. Its
  import fetched the snapshot commit and history from the checkout, and a
  fetch below Git's unpack limit of 100 objects writes every object as a
  loose file and fan-out folder. That was most of the 24 to 26 ms the
  materialization took before the first probe.

  The private store now imports with fetch.unpackLimit=1 and automatic
  maintenance off, so the objects stay the one indexed pack the checkout
  sent: the same objects under the same ids, read by the planner the same
  way. The store is removed when planning ends, so no pack piles up. Every
  long-lived store keeps the old import.

  The copy is still a separate immutable store, as section 28.3 requires:
  nothing reads the checkout's objects in place.

  Measured in the modes image (git 2.47, one CPU, 16 packages, 49 files,
  five runs): the import fetch takes a median 6.4 ms instead of 21.2 ms.
  The private store's git calls are now traced too.

- back off a local mailbox's change checks that bring nothing ([1062d12](https://github.com/yohimik/dispat/commit/1062d12f7beab619437987a87bd9299458eafb38)) (by yohimik, Claude Opus 5.5)
  A node waiting on a local mailbox polled at every change of its stamp. On a
  mailbox that other runs keep moving, an idle node with nothing to do polled
  up to four times a second for as long as it ran, twenty times its 5 s
  rhythm, each poll a git process.

  The change watch now judges every poll a change check started. From the
  fifth such poll that brings the node nothing, each one doubles the check
  period, until the period reaches the poll period and the watch arms no
  check: the poll rhythm alone decides. Progress for the node (a probe, a run,
  a task) and a shorter poll period, as a new eager window brings, reset it.
  The four free wakes cover the burst in which the first node publishes a
  run, four ref transactions before the one that names the node's work, so
  the node still polls within one 5 ms check of that write. All state stays
  in the watch, the poll goroutine's own.

  The distributed execution page states the bound.

  Tests: an idle node on a mailbox whose stamp moves at every look polls
  exactly as often over a minute as one on an unstamped mailbox; past the
  free wakes each futile wake doubles the period, a change is still seen at
  the backed-off period, progress resets it, the period stops at the poll
  period, and a shorter poll period resets it.

- widen a path mailbox copy's boundary to every ref ([62c14c7](https://github.com/yohimik/dispat/commit/62c14c7e3e2a7923a2af8d5eb41cde180d01822d)) (by yohimik, Claude Opus 5.5)
  When a fetched commit's parent was outside the transport refs the fetch
  read, the copy widened its boundary only to the other transport refs,
  so a checkout holding that parent under a branch of its own copied the
  whole history again. git's negotiation counts every ref of the
  receiving side, so the widened boundary is now every ref of the
  checkout for a fetch and of the mailbox for a write.

- copy path mailbox trees whatever their entry names ([6bf9f94](https://github.com/yohimik/dispat/commit/6bf9f94fcc964b5a388b99b6418f0c4043d6f7af)) (by yohimik, Claude Opus 5.5)
  Since every new tree goes through the loose writer, a tree holding a
  .gitignore sent each fetch of a path mailbox to git fetch: the writer
  declines names unpack-objects --strict judges. git's own transport
  writes them without --strict unless an fsckObjects setting asks for it,
  and those settings already send the operation to git, so a copy no
  longer judges entry names.

- read a path mailbox's exact refs without a process ([820a00e](https://github.com/yohimik/dispat/commit/820a00e02419f043ded2f4308ed29bef2b7cb93d)) (by yohimik, Claude Opus 5.5)
  Every exact listing, lease read and copy boundary of a mailbox named by
  its path ran git for-each-ref. They now read the loose ref files and
  packed-refs directly. packed-refs is parsed again only when its identity,
  size or time changes, so a create, move, pack or delete by another
  process is seen at the next read.

  A name is read only as the full ref it spells, never through revision
  lookup. A symbolic ref, a symbolic link, a malformed file, a reftable
  or a linked worktree's repository is left to for-each-ref, as are
  pattern listings. A branch whose object is missing is listed, as
  ls-remote lists it.

- copy every object a path mailbox write or fetch needs ([2107a43](https://github.com/yohimik/dispat/commit/2107a439dcee4098a0a82ca5df51a3d2d5d1f769)) (by yohimik, Claude Opus 5.5)
  A write to a mailbox named by its path, and a fetch from one, left out
  any object the other side already held. A held commit or tree says
  nothing about what it reaches, so a fetch could set a transport ref on a
  commit whose tree was missing, and a write could point a branch at a
  tree whose blob was missing.

  The copy now computes the new objects in the source: the commits from
  each new tip down to the values the operation read (the leased refs for
  a write, the transport refs for a fetch, widened once to every branch),
  and the trees and blobs that differ from their parents'. Every one of
  them is written through the destination's loose writer, which renews
  the time of a copy it already holds. A closure over 1024 objects, over
  8 MiB, at the receiving side's unpack limit, or holding a tag, a
  submodule, a link, an unusual mode or name goes to git before anything
  is written.

  The review of the path mailbox also found that a waiting write ignored
  its context, an atomic write of one ref skipped the receive.advertiseAtomic
  check, a delete of the branch HEAD names was not refused, the checkout's
  pre-push hook and url.*.insteadOf were not honoured, another user's
  repository skipped git's ownership check, a shallow mailbox was fetched
  from, and fallback warnings repeated. Each is fixed and pinned by a test
  that compares the answer with git's own transport.

- answer the probe replies of different nodes at once ([e38701a](https://github.com/yohimik/dispat/commit/e38701a8c5bf69ade8e309549d989f1b8ccf46b2)) (by yohimik, Claude Opus 5.5)
  The first node answered every probe reply under one mutex, so the second
  node's reply waited for the first node's two probe-branch writes: about
  10 ms more before the second node, and the run, was ready.

  Replies are now held per node. Two copies of one node's reply still never
  interleave their reads and writes of that node's probe branch; different
  nodes write different branches through their own mailbox and are answered
  together. The lock is taken only for a node the run knows.

  Mode cells, three repetitions each: executors ready 0.16 s to 0.14-0.15 s in
  wide and 0.13 s in long (0.19 s before both changes), both nodes' probe
  exchanges finishing within 2 ms of each other.

  Tests: a reply of one node does not wait for another node's, and a second
  reply of the same node waits for the first.

- wake a node waiting on a local mailbox when a branch moves ([b0a2d03](https://github.com/yohimik/dispat/commit/b0a2d0313393626823b303ddaf73b5d01ba03f96)) (by yohimik, Claude Opus 5.5)
  A node learned of a probe and of its run only by polling the mailbox, every
  50 ms in its eager windows and up to every 5 s when idle, one git process per
  poll. In the mode cells the probe waited 40 ms for the next poll and the
  run up to 50 ms more, before the node did anything.

  When the mailbox is a bare repository the node reads in place, a node that
  holds no run, or waits for the notice of a run it was probed for, now stamps
  the mailbox's ref files (packed-refs, reftable's table list, every folder and
  loose ref under refs/heads with its size, time and inode) ten times per poll
  period, every 5 to 250 ms, and polls at once when the stamp moved. A stamp
  starts no process and reads at most 1024 entries; a larger mailbox, a
  remote mailbox and a node inside a run keep the poll rhythm alone, which
  also bounds any change a stamp misses. The poll rhythm itself is unchanged.

  Mode cells, three repetitions each, the change against 4a023d58: wide first
  task 0.38 s to 0.32 s, executors ready 0.19 s to 0.16 s; the node now polls
  1 to 6 ms after the probe lands.

  Tests: a local mailbox's stamp differs after a branch is created, moved,
  moved below a folder, packed and deleted, stays equal while nothing moves,
  starts no git process, is refused past its entry bound and for a file://
  remote; an idle node polls within one check period of a change and once per
  change, a node with an unstamped mailbox keeps its rhythm, and a node inside
  a run does not wake on mailbox changes.

- fetch from a mailbox that is a local repository without fetch ([fef9944](https://github.com/yohimik/dispat/commit/fef994477a2a33ef44852a7109c1b704eeb329b4)) (by yohimik, Claude Opus 5.5)
  Every read of a hand-off's inputs ran `git fetch`, which starts
  `git-upload-pack`, negotiates, packs and indexes, when the mailbox is a bare
  repository on the same disk. With listings and writes already made in place,
  fetching was the last transport process a run started against such a
  mailbox.

  The tips are read with the exact listing, the objects this checkout lacks
  are copied into its store by the same copier a write uses, each checked
  against its name, under the same ceilings and through the checkout's own
  loose object writer, and the transport refs are set in one
  `git update-ref --stdin`. What is left is what a fetch leaves: the refs at
  the remote's objects with every object they reach, no FETCH_HEAD, no tag, no
  alternate and no shared object folder, so ResolveFetchedCommit and every
  reader after it see the same. The automatic maintenance a fetch runs in the
  checkout runs at the same pace. A checkout that checks fetched objects
  (fetch.fsckObjects, transfer.fsckObjects) or is shallow, a store only git may
  write, a branch the remote lacks, a listing past its bound and a copy the
  copier declines are fetched by git as before.

  The endpoint reference and the distributed execution page say what a path
  endpoint is, when it is used in place and when git's transport is, and that
  a file:// URL keeps the transport.

  Tests: a fetch over the path and over file:// sets the same refs, resolves
  the same commits and reads the same trees, fails the same for an absent
  branch, writes no FETCH_HEAD or alternate and starts no fetch; a corrupt
  object fails the fetch with no ref set; fsck settings and an unshared store
  fetch with git. Integration: a distributed release and a distributed `dispat
  run` through a path mailbox end with the same exit, placement, tags, signed
  ledger events and task history as through its file:// URL, and a stand-in
  git on both nodes records no push, fetch, ls-remote, receive-pack or
  upload-pack against the path mailbox, against several through the URL.

- write a mailbox that is a local repository without push ([739db9e](https://github.com/yohimik/dispat/commit/739db9e698fee8ed669b58133d7ae5c54822fe27)) (by yohimik, Claude Opus 5.5)
  Every claim, hand-off and close of a coordination branch ran `git push`,
  which starts `git-receive-pack` and, for new objects, `pack-objects`,
  `index-pack` and a connectivity check, when the mailbox is a bare repository
  on the same disk. Writes to such a mailbox are now made in place.

  The objects the new tips need are copied into the repository's store by
  walking from the tips and stopping at every object it already holds. Every
  object read is hashed and refused unless it hashes to its name, as the
  receiving side of a push refuses it, and is written through that store's
  loose object writer under its own gates, referenced objects first, so an
  object the store holds always has its closure. A tip this checkout does not
  hold is pushed by git, which fails it, rather than found in a copy an earlier
  attempt left. A copy past 1024 objects or 8 MiB, or holding a tag, a gitlink
  or a link, is pushed by git as before.

  The refs then move in one transaction of the repository's own ref backend,
  through a held-open `git update-ref --stdin`: a lease is the expected old
  value of an update, a create expects the zero id, a ref already at its new
  object is verified rather than moved, and a delete carries its lease. The
  outcome is read from git's acknowledgements, never its wording: without
  `prepare: ok` nothing moved and one exact read tells a lost lease from a
  refusal; told to commit without `commit: ok` the outcome is unknown. Nothing
  is retried inside an operation. A cancelled or idle session loses its
  standard input and git aborts, releasing its locks; the session, its reader
  goroutine and the repository's object reader end with their owner.

  receive-pack's own behaviour is kept by a gate read before every write: a
  receive hook in the hooks folder or core.hooksPath, a receive or transfer
  setting that refuses or alters a push, linked worktrees, a shallow
  repository, a git without transaction verbs, or Windows send the write
  through the transport, with a warning when an operator's hook or setting is
  the reason. The reference-transaction hook runs as it does for a push.
  Closing branches runs the automatic maintenance receive-pack would have run,
  paced as a fetch's.

  Tests: create, create over an existing ref, advance, a lost lease, a ref
  already at its object, atomic batches with a stale or occupied ref, and
  leased deletes answer identical sentinels, outcomes and refs over file://
  and over the path, which starts no push; a corrupt object is refused and not
  copied; large closures and a tip this checkout lost go through push; a ref moved between read and
  transaction is a lost lease; a hook installed and removed mid-run, each gate
  setting, the reference-transaction hook; a session killed before prepare,
  after prepare and after commit, and cancelled before commit, with no lock or
  goroutine left behind. The worker result pack tests observed the publishing
  `git push` against a path mailbox; they now observe its ref transaction too,
  with sessions the fixture opened closed before the observer is installed.

- list a mailbox that is a local repository without ls-remote ([f035b6b](https://github.com/yohimik/dispat/commit/f035b6bd97c249d19e7c1877082a30f0939e876e)) (by yohimik, Claude Opus 5.5)
  Every poll and every exact read of a coordination remote ran `git ls-remote`,
  which starts `git-upload-pack` and speaks the Git protocol to it, about
  2.7 ms a listing and eight of them on a hand-off's path when the mailbox is a
  repository on the same disk. Git itself reads a remote written as a path
  without its transport, and dispat now does the same for its listings.

  A remote that is an absolute path to a bare repository this process can open
  is listed by one `git for-each-ref` in that repository. The answer is the one
  ls-remote gives: the patterns match the end of a ref the way ls-remote's do,
  `*` across slashes, so a ref that merely ends in a requested name is listed
  and counts against an exact listing's bound as it does there; a branch that
  holds an annotated tag yields the peeled line that the listing then refuses;
  absent refs are absent and the order and ceilings are unchanged. The
  repository is opened in the environment git's local transport gives the
  remote side, with the variables it clears cleared. A file:// URL, a remote
  with a working tree, a path git reaches only by adding a suffix, a pattern
  with other glob characters, a set GIT_NAMESPACE and a repository that hides
  refs from upload-pack all still go through ls-remote. The choice is made once
  per remote and logged at debug level; a fallback for a repository setting is
  a warning once.

  The choice sits behind one small strategy per remote inside gitx, so pushes
  and fetches can follow it without the callers changing.

  Tests: the same pattern and exact listings, an exact listing past its bound,
  a branch holding an annotated tag and revision-syntax names give identical
  answers and errors over file:// and over the path, and the path starts no
  ls-remote; a listing sees later updates; hidden refs, a working tree, a
  missing repository and a URL are listed by the transport; the cleared
  environment.

- unpack a Result while another one is being decided ([fb2dc60](https://github.com/yohimik/dispat/commit/fb2dc60a61ad818a329776954db9ef10c1a7b140)) (by yohimik, Claude Opus 5.6)
  The first node decides one Result at a time, and it did everything for it in
  that turn: it unpacked the Result's pack and read the signed Result, its
  claim, its assignment and its output tree, then checked them and wrote the
  ledger transaction. When two nodes finished together, the second Result
  waited for all of that before its own pack was touched, about 29 ms in the
  traced synchronized hand-offs and at the end of the run.

  A Result is now unpacked and read as soon as its request is complete, while
  the request waits for its turn, and beside the receipt lookup when there is
  nothing to wait for. Nothing is decided there, and every check still runs
  inside the turn in the same order and on the same objects. The turn waits for
  the unpacking alone and ends the reads that follow it, so with nothing else to
  wait for it can end a listing under way and start it again. When the unpacking
  failed, the turn unpacks once itself, so a passing shortage of processes or
  descriptors costs no Result.

  At most two Results are read ahead at one time, whatever the members send,
  and each pickup's Result by one request only. Any other request does all of
  its work in its turn, as before. Two is what the measured hand-offs of two
  nodes need. Documents above 512 KiB are not read ahead.

  Before it writes anything the read ahead compares the proposal with the first
  node's own ledger index: the run, the task and its branch, the claim, pickup,
  node, attempt and inputs, and that nothing ended the wait for that pickup. The
  received bytes must have the length and digest the proposal signed. This is
  the state before the turn, not in it. Whether the node still owns the run is
  asked only in the turn, and a cancellation can land in between, so a Result
  the turn then refuses can leave one pack that no ref names, as a Result
  refused after its unpacking always did.

  Tests: a Result is unpacked while the test holds the turn, is not answered
  before it, and is unpacked once, also when four requests bring it or a
  continuation comes with it; Results beyond the limit are left to their turn;
  eleven altered proposals, an accepted Result and a pickup that was cancelled,
  lost, settled or retried unpack nothing; a cancellation after the unpacking
  still wins; a failed unpacking is tried once more in the turn; the turn does
  not wait for the later reads; a panic is reported as an internal error and
  costs no Result; a request cancelled while git unpacks ends git first; and
  Results of two tasks are accepted side by side under the race detector.

  BenchmarkResultTurn, git processes inside the turn of a Result that arrived
  while another decision held it, over 10 Results on one machine: 13 at the
  commit before, 8 with this change.

- list a Result's output tree once instead of five times ([418e3f3](https://github.com/yohimik/dispat/commit/418e3f309253c961019f179d6daf6b8a5e286295)) (by yohimik, Claude Opus 5.6)
  The first node holds one Result's outputs to their signed manifest at every
  point that needs it: before the acceptance, as part of the claim's own proof,
  for the accepted record, and at admission. Each time it started one `git
  ls-tree` for the same immutable tree, five for every task with declared
  outputs, three of them before the acceptance could be pushed and two before
  the outputs were admitted.

  The validation now keeps small tree listings in the store's object memo, if it
  has one, under the exact object id only. Every check still runs and still
  compares every entry's kind, mode, size and name with the manifest it was
  given; what is saved is asking git for the same bytes again. A listing is
  kept only when git finished it and no entry was refused. One listing is kept
  up to 1 MiB and all of them up to 4 MiB, after which the memo starts again. A
  listing answered from memory has its own trace line.

  A listing describes objects the store holds, so a serving node drops all of
  them when it collects its cache's garbage: a later run that names a deleted
  tree is refused for its missing bytes, as before. A name that can move is
  listed every time. That includes a name as long as the ids of the other hash,
  which git reads as a branch, so a store whose hash is not known yet is asked
  for it once.

  Tests: a store with a memo lists an exact tree once and one without lists it
  each time; a refusing visit stops a kept listing at the same entry; a failed
  listing is asked for again and a cancelled caller gets no answer; the memo
  stays within its bounds; a collection, also a failed one, ends every listing;
  a branch named like an object of the other hash is read again after it moved,
  in SHA-1 and SHA-256 stores; and a manifest altered after the first
  validation is refused for the same reason as before. In a traced chain of
  twelve tasks the first node starts 13 ls-tree processes, 72 before.

  BenchmarkResultOutputListings, listings of the output tree per Result, from
  its acceptance to one admission check, over 10 Results on one machine:
  3 at the commit before, 1 with this change.

- stage a sweep's small output sets through one git process ([6cbe196](https://github.com/yohimik/dispat/commit/6cbe196dc79fa824c2628e440c489d28a9911c52)) (by yohimik, Claude Opus 5.6)
  At the end of a distributed `dispat run` the first node merged the output
  sets one after another, and each set cost three git processes: one to find
  the checkout's private folder, one to list the set's tree and one to read
  the bytes. A sweep of sixteen packages that each write one small file
  started 48 of them after its last task had finished.

  Sets are now staged together, up to 64 MiB, 20000 files and 128 sets,
  through one object reader, and then moved into the checkout one by one in
  task order as before. The same reader reads each set's tree again, so a
  tree, a folder or a file that is gone since admission still refuses its set
  as missing bytes. The private folder is located once for each repository.
  Every byte is still hashed against the manifest while it is written, the
  reader must end cleanly before the first file is moved, and each set is
  still merged all or nothing. A set over one of the bounds is merged alone.

  When the sets of a batch cannot all be staged, none of that staging is used
  and each set is merged alone, exactly as before, which refuses the set at
  fault for its own reason and merges the others. A set that cannot be renamed
  out of the private Git directory is staged a second time beside the
  checkout, as before.

  One refusal reads differently on purpose. A merge cancelled while it listed
  a tree was reported as a set with missing bytes. It now says that the run
  was cancelled, with no output reason, because nothing is wrong with the set.

  Tests: one, two or ten sets cost two git processes, 3, 6 and 30 before; the
  order between a file and a folder of one name, a set with other bytes, a
  missing object, tree or folder, an unclean reader exit and an interrupted
  merge leave the checkout as merging one set at a time does; a merge
  cancelled while staging or before the first move names the cancellation; the
  bounds hold at their edges; and a sweep in a linked worktree on another
  filesystem still merges every file, each staged twice.

  BenchmarkSweepMerge, git processes per merged set over 20 merges, cdb75e1d
  and this change on one machine: 3 -> 2 for one set, 3 -> 0.125 for sixteen.

- know the empty tree by its id when capturing outputs ([cdb75e1](https://github.com/yohimik/dispat/commit/cdb75e1d28d35fca8300382817d657d0c9778676)) (by yohimik, Claude Opus 5.6)
  After it wrote the tree of a task's outputs, a node asked `git mktree` for
  the empty tree, only to compare the two ids, once for every task with
  declared outputs. The id of the empty tree is fixed for each hash, and the
  length of the captured tree's id tells the hash, so the comparison needs no
  process. When a build left only empty folders, write-tree has just written
  the empty tree itself, and that object is what the result names.

  Tests: the ids are compared with what mktree writes in SHA-1 and SHA-256
  repositories, and a capture of empty folders names the empty tree, finds its
  object in the store and costs four git processes, five before.

- store signed messages without starting a git process ([84b3e31](https://github.com/yohimik/dispat/commit/84b3e315cb34d3394eddfa200a288e96d7334a42)) (by yohimik, Claude Opus 5.6)
  Every signed transport message of a distributed run was stored by one `git
  unpack-objects`. The first node writes about fourteen of them for each task
  of a chain and a node two, so these processes were a fifth of all the git
  processes the first node starts.

  A store that keeps a shared object reader now writes a message's five
  objects itself, as loose objects: a read-only temporary file beside the
  final name, linked to it when complete. A link never replaces a file that is
  there. A file system without links gets a rename, after a check that the
  name is free. The objects a message names are looked up on the shared reader
  first, with the type git requires of them, and an entry that names one of
  the message's own objects must have that object's type. An object the store
  already has gets a new time instead of a second copy. Every object still has
  its trace line, with its kind, id, message and duration.

  The writer writes only what it can prove right, and otherwise leaves the
  whole message to `unpack-objects --strict`, which stores or refuses it as
  before: a missing or wrong object, a symbolic link, an entry name or mode
  git judges by rules of its own, an object above 16 MiB or already in a pack,
  any setting of core.fsync, core.fsyncMethod, core.fsyncObjectFiles,
  core.sharedRepository, core.createObject or the compression, an unknown
  extension, a GIT_CONFIG variable, which hides those settings from `git
  config` alone, a git outside 2.31 to 2.56, and Windows. A log line says why,
  at debug for a single message and for the first one of a store that is left
  to git, at trace for the later ones there. The description of the store
  expires after a minute, so a node that runs for days honours a setting made
  meanwhile.

  Without those settings unpack-objects syncs no loose object in these
  releases, so none is synced here; a test holds that against the installed
  git. A file and a folder of one name are now refused before git is asked,
  also when they are not neighbours in the tree. A read that the shared reader
  refuses for its size is no longer repeated on a second reader.

  The integration suite's git faults that name unpack-objects would no longer
  meet one. The fault harness now leaves the store of such a run to git, beside
  the settings the scenario has of its own, and new tests cover the default
  path: a traced release stores its messages in process on both nodes with
  every store passing `git fsck --strict`, the same release under core.fsync
  leaves them to git, and a store that takes no object stops the run before a
  stage, fails the decision of a claim, and never has a command run twice for
  the result it refused. Unit tests compare ids, raw bytes and file modes with
  git's own commands, and hold each refusal, in SHA-1 and SHA-256
  repositories.

  BenchmarkTransportMessageWrite, git invocations per message: 1 -> 0.08 over
  50 messages, the 0.08 being the four processes that describe the store and
  read its objects.

- install output sets into the source checkout one at a time ([0c2215c](https://github.com/yohimik/dispat/commit/0c2215cb1ac4501340dd355d427868d8cf23fde0)) (by yohimik, Claude Opus 5.6)
  The first node installs an admitted output set by moving the previous root
  aside and renaming the staged one into its place. Two stages the flow leaves
  unordered share a root, and both installs held only the shared side of the
  snapshot guard, so they could interleave: each saw the same previous root,
  one moved it aside, and the other failed its package with E227 "moving the
  previous build output root aside: no such file or directory". The native
  ARM64 export hit this in TestExecutionLocalParallelStagesHaveIsolatedOutputs.
  A rollback could also remove the root another install had just put in place.

  The coordinator now owns one turn for its checkouts. Admissions, a local
  publisher and a sweep's merge take it for their renames and for the rollback
  of a failed install, never while a set is read from Git or assembled. A
  rollback renames what the install had put in place and removes it after the
  turn, as an install does with what it replaced, so a large output never
  keeps another install waiting while it is deleted.

  An install cancelled before its turn moves nothing. An admission that a
  cancellation interrupts, there or earlier, now reports the cancellation. It
  used to log "outputs rejected" with the integrity code and no reason,
  although the set could be valid. A set that breaks a rule is rejected as
  before, and the signed settlement still offers no consumer a set that was
  not admitted.

  TestInstallsIntoOneRootNeverInterleave and
  TestInstallRollbackNeverTakesBackAnotherInstall order the two installs
  rename by rename and fail with the turn removed.
  TestInstallRollbackRemovesNothingInsideItsTurn finds the taken back output
  still there when the turn's moves are over.
  TestEveryInstallIntoTheRunsCheckoutTakesItsTurn holds the three callers to
  the turn. TestCancelledInstallMovesNothing and
  TestInterruptedAdmissionRejectsNothing cover the cancellation.

- read a package's placement under the run lock for its outcome event ([e51788e](https://github.com/yohimik/dispat/commit/e51788e0f6f83008b54ec9f17c5118d04192aac4)) (by yohimik, Claude Opus 5.6)
  A package's outcome event names the node its delegated work ran on, and
  failTask, publishTail and containPanic read Result.Worker for it without
  r.mu. A stage that runs beside the settling one records its own placement
  under that lock meanwhile, so the read could return a half-written string.
  The race lane caught it between failTask and recordPlacement.

  The four reads now go through readPlacement, which takes r.mu as
  recordPlacement does. None of them is reached with the lock held.

  TestOutcomeEventReadsThePlacementUnderTheRunLock settles a package in each
  of the four ways while a sibling stage is placed on a node. Under -race it
  reports each read without the lock and passes with it.

### Authors

- yohimik
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.15 (2026-12-22)

### Fixes

- name the remedy when a receipt is kept and warn before removing one ([650380d](https://github.com/yohimik/dispat/commit/650380dbe3334ba65b376c1c48f93c430ab2c293)) (by yohimik, Claude Opus 5.6)
  The three refusals over a tagged receipt say how to settle it: repair or push
  the tag, release from a fresh clone, or remove the receipt once the record is
  verified. The warning about a receipt that is no longer needed announced its
  removal as done, also when the deletion then failed.

- warn what a removed receipt may leave unwritten and why one is kept ([e5b9abf](https://github.com/yohimik/dispat/commit/e5b9abf7b6adef6d3ac8ac11853192f8a9ca8597)) (by yohimik, Claude Opus 5.6)
  Removing a receipt whose tag is on the remote drops the last sign that the
  stopped run wrote neither the GitHub release nor the changelog entry. The
  removal is now a warning that names both and the repair.

  A kept receipt is reported with its cause: the local tag at another commit,
  no such tag on the remote, or the remote tag at another commit. A run that
  stopped by itself warns before it records what published, also when a
  distributed run does so with unsettled state, and an interrupt no longer
  repeats that line.

- remove a receipt whose release tag is on the remote at its target ([aba65c9](https://github.com/yohimik/dispat/commit/aba65c998b08c7df40eb6da901434bd912938dff)) (by yohimik, Claude Opus 5.6)
  A publish stage that runs `dispat commit --tag --push` has its tag on the
  remote before the run writes its receipt. A run stopped before finalize left
  both, and with release commits every later release refused to start on it.

  The receipt is now removed when the local and the remote tag both name its
  own target. A tag at any other commit still keeps it and stops the run. The
  test of that refusal names the planned commit, which is the ambiguous case.

- record what published when a release stops before its graph ends ([1b4ec5a](https://github.com/yohimik/dispat/commit/1b4ec5ad955c58ede8032825804eb6fbc156a043)) (by yohimik, Claude Opus 5.6)
  A task graph that ended with a capacity or coordination error returned from
  the release at once. A wait for the local slot that reached its limit, or an
  interrupt during it, therefore left every package published before it with a
  receipt alone: no release commit, tag, GitHub release or summary.

  Such a run now goes through the closing phase and still fails. A distributed
  run that lost its coordination state records only what it knows published,
  without hooks, and keeps its lock.

### Authors

- yohimik
- Claude Opus 5.6


## services/dispat/v1.11.0-rc.14 (2026-12-21)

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

- stamp dispat's treasury wallet into the release binaries ([b3cda69](https://github.com/yohimik/dispat/commit/b3cda6913f897e0dbd9d36e47764ffec5ff62f21)) (by yohimik, Claude Opus 5.5)
  The release build reads DISPAT_TREASURY, dispat's treasury wallet, and
  stamps it into internal/sonic.buildTreasury of the six gc binaries with
  -X. scripts/treasury-ldflags.sh checks the value first (0x and 40
  hexadecimal digits, not the zero address) and fails the build on a
  malformed one; it prints only whether the wallet is set. An unset or
  empty variable builds as before, which is every local build and fork.
  The TinyGo binaries are not stamped: they carry no Sonic client.

  The release-build and smoke scripts always pass the variable (empty
  when unset) and the export-binaries and test-binaries runtimes forward
  it by name, so the value reaches Buildx through its environment and
  never appears on a command line. The smoke stage refuses a linux gc
  binary that does not name the wallet the release set.

  dispat marketplace verify-deployment adds one information line when the
  build names a treasury: the deployment pays this build's treasury
  wallet, or it is an independent deployment and its commission goes to
  the escrow's own treasury. The exit status is unchanged. A verbose
  --version (--log-level debug or trace) names the build's treasury wallet
  or none, so a published binary can be checked without a chain; the
  plain --version is unchanged.

  Tests: the accessor (unset, valid, malformed, zero address), the note on
  the fake chain (none, match, independent, malformed), the verbose
  version line, and scripts/treasury-ldflags-test.sh, run by the
  test-bootstrap stage, which builds dispat with the flag the script
  prints and reads the address back from --version. Seven mutants killed.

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

- show each jury seat's outcome and refund a silenced job's sponsors ([c8713cb](https://github.com/yohimik/dispat/commit/c8713cb209fd1ee890e9155358031702ea58081e)) (by yohimik, Claude Opus 5.5)
  A silenced bonded job cancels its escrow at once, but marketplace refund
  refused it as settled and the client's duty never took the deposit back,
  so a sponsor's money waited for nothing. Refund and the duty now return
  it while the disclosers' compensation waits for the window.

  A juror whose bond was cut after a job's creation could still lock it on
  chain, yet BestTickets counted only the remaining bond, so such a juror
  left seats it was owed to others; it now counts the releasing part.

  marketplace case status prints, once a case is final, every seat's vote
  and what the seat table gave it: lock back and one fee, lock back
  without a fee, three fees lost, the whole lock lost, or absent.

  Real-binary tests (MNR-07..09) cover the silenced flow and its winning
  challenge, seed reschedules and lapses by the case steps and the client
  duty, a lapsed appeal, deployment verification, the juror bond release
  and the trio stake refusal, with the fake chain driving miners through
  new fake_openJob, fake_join and fake_reveal controls.

- release cut juror bonds and verify the bonded deployment ([1e59869](https://github.com/yohimik/dispat/commit/1e59869b77c530e0d1f2df2c811bd6c6b3d7dd4d)) (by yohimik, Claude Opus 5.5)
  R4 changed what the bonded client must do. A cut juror bond now stays
  lockable until its release time, a job is created only on a pool of 16
  seat locks outside its client, a seed lapses after a day, and a jury
  built with other settings is refused by the vault.

  - dispat miner juror release returns a released bond; juror unbond and a
    lower bond report the releasing amount and releaseAt; stake status and
    juror status show both.
  - dispat miner|marketplace verify-deployment prints each wiring, code
    hash, treasury and library check and exits 1 on a mismatch; staking,
    a bond rise, posting and taking a bonded job are refused on a failing
    deployment, checked once per chain and marketplace address.
  - The pool check names the chain's ShallowPool gate first, counts a cut
    bond only for jobs created before the cut, and warns when one wallet
    holds so much that an appeal could not be seated.
  - Juror loops draw the seed of every case their bond reaches, miners and
    clients theirs; past the hash horizon a draw reschedules, past the
    seed deadline it lapses the round (steps reschedule and lapse).
  - A three-miner quorum needs bonded.stakeMultiple 5; a miner does not
    commit without free stake for its rank's lock; estimate shows the
    locks and the grossed-up silent charges of a bonded quorum.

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

- add bonded stake, juror, pool and case commands with a client duty ([1307ef6](https://github.com/yohimik/dispat/commit/1307ef66b8f3e2fc60f6b525581150ba2da825b7)) (by yohimik, Claude Opus 5.5)
  Bonded mode had no command line: stake, juror bonds and every
  permissionless step of a job or its case needed the miner daemon or a
  counterparty. New commands, each refused with its reason before
  anything is signed and each behind CheckBondedMode:
  - dispat miner stake deposit|request-withdraw|withdraw|status
  - dispat miner juror bond|unbond|status [--reward]
  - dispat miner|marketplace pool [--reward]: the pool numbers and verdict
  - dispat miner|marketplace case <step> <jobId>: status, challenge,
    escalate, finalize, expire, draw, claim-seat, seat, vote, rule,
    appeal, close, resolve, next
  - dispat marketplace duty: the client's loop over the jobs it opened;
    it draws cases on them whoever opened them, finalizes, resolves,
    refunds, and appeals a ruling that upholds a digest its own
    re-execution disputed (journaled, so a restart neither loses nor
    repeats it)
  A client challenge now keeps an appeal bond in the run budget and the
  wallet, and is refused by name without one.

  Fixes found while testing against a stateful loopback chain
  (internal/sonic/sonictest, also served by sonictest/fakesonic):
  - a miner's automatic appeal and challenge of a wrong discloser were
    always refused by the spending journal: its bonded budget had no
    limit for bonds; it is now one challenge and one appeal per job
  - a juror restarted after finding a case and before voting lost the
    seat: the duty state now journals the cases it serves

- challenge a wrong discloser and size the bonded reserves in Go ([be08d47](https://github.com/yohimik/dispat/commit/be08d478b3d03a3cb91b397d4f19bc2fe0a52d3c)) (by yohimik, Claude Opus 5.5)
  - A miner that left a bonded job silent challenges the disclosers' digest
    inside the window when it differs from its own committed result; its
    journaled reveal is kept for that until then.
  - The appeal reserve covers one appeal bond for every bonded job the
    miner still holds stake in plus the new one, with a named message.
  - The pool check also reads past juries' turnout from JurorDrawn and
    VoteRevealed events and asks for 9/10 of seats voting over the last
    64 seated rounds, warning only when no jury has sat yet.
  - Silenced jobs are finalized after their window by the duty loops and
    by recovery of the first node.

- claim the best tickets and appeal false convictions in Go ([d10ba58](https://github.com/yohimik/dispat/commit/d10ba5860cd6730157d8fc52ae4019315cd71247)) (by yohimik, Claude Opus 5.5)
  The Go bindings follow R3. A juror claims its lowest-key tickets, at
  most one per seat, from the bond it held before the job was created.
  Client and miner refuse a pool under 64 tickets, with less than 4/5 of
  the bond outside the parties usable as tickets or a wallet above a
  tenth; allowShallowPool overrides down to 32 tickets. A miner keeps the
  appeal bond in its wallet before taking a bonded job and appeals a
  first-round conviction of the digest it committed.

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

- read the ticket jury and link the settlement library in Go ([b11de26](https://github.com/yohimik/dispat/commit/b11de26245058b22ee89c5cf2c1babf0a4afcc60)) (by yohimik, Claude Opus 5.5)
  The Go bindings follow the R2 contracts: juror bonds replace opt-in, a
  round is seeded, its winning tickets claimed and its jury seated, and an
  absence can be reported. The client computes ticket keys locally with
  the jury's encoding, lists its winning tickets from the bond it held
  before the round opened, and finds seeded rounds by their SeedDrawn
  events. The local EVM test deploys the jury and the settlement library
  first and links the library into the marketplace.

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

- add Sonic client calls for stake, jury and bonded jobs ([a135df9](https://github.com/yohimik/dispat/commit/a135df9f8a2e1d735e1dfaebd3ff8e8930fcdd4e)) (by yohimik, Claude Opus 5.5)
  The client reads the stake vault and the jury from the marketplace on
  first use and signs deposits, unbonding, withdrawals, juror opt-in and
  opt-out, challenges and appeals bonded with the seats times the juror
  fee, escalation, finalize, resolve, input announcements, draws, rulings
  and closing. A juror vote is journaled with its salt before the
  commitment is signed, so a restart reveals the same vote and never
  commits another digest in the same round.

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

- select pinned runtimes and place eligible package tasks on miners ([eb8efb1](https://github.com/yohimik/dispat/commit/eb8efb1aea54b2ff1030289e57f92b65e25cc27f)) (by yohimik, OpenAI GPT-6)

- exchange signed Git assignments and verify Sonic miner results ([e7fff71](https://github.com/yohimik/dispat/commit/e7fff71e40a26960665cf6c1b43819abeb0197d8)) (by yohimik, OpenAI GPT-6)

- run isolated scripts and declarative Buildx tasks through Docker ([f3af115](https://github.com/yohimik/dispat/commit/f3af1150b667df0fb027ff79cd2c7b20ebe251a6)) (by yohimik, OpenAI GPT-6)

- coordinate Sonic transactions with generated Go Ethereum bindings ([f51690a](https://github.com/yohimik/dispat/commit/f51690a484083bf5ddfe22921621512b2b94a6fd)) (by yohimik, OpenAI GPT-6)

### Fixes

- keep a miner's journaled delivery when its duty announces a dispute ([de3f881](https://github.com/yohimik/dispat/commit/de3f8814a9a8fd4a85aca997d81649096383130d)) (by yohimik, Claude Opus 5.5)
  A convicted honest miner sometimes never appealed. Its duty sweep read
  the job's bonded record, the miner's assignment then journaled its
  held delivery, and the sweep's announcement of the disputed job wrote
  back the whole record it had read, without the delivery. With no
  delivery journaled the sweep never appealed the conviction, and would
  not have delivered after a final payout. The window is the few
  milliseconds between the sweep's read and its write, while a dispute
  lands as the miner journals its delivery: on a real chain a challenge
  right after the payout hits it too.

  The journal now changes a bonded record in place under one hold of
  the signer's journal lock (sonic.Client.UpdateBonded). The offer,
  mirror, delivery and announcement writers of a miner all use it, so
  none drops a field another wrote meanwhile.

- trace why the miner duty leaves a disputed job unappealed ([c3dfa18](https://github.com/yohimik/dispat/commit/c3dfa1872628260c0469a032fffd50bc896a2020)) (by yohimik, Claude Opus 5.5)
  A convicted miner whose duty sweep decided not to appeal said nothing:
  every false path of appealConviction and sweep returned silently, so a
  lost appeal (and the miner's bond) left no trace of its reason. The
  duty now logs at debug, once per change of reason and job, why it
  leaves a disputed job it was paid for unappealed: no delivery
  journaled, already appealed, case not ruled, ruling not a conviction
  of the committed digest, or appeal window closed by this machine's
  clock, with the case's phase, round, appeal end, the clock, the paid
  digest and the first verdict.

- publish a bonded proof on the delivery context after the window ([acb4bb4](https://github.com/yohimik/dispat/commit/acb4bb4dd8a8315aed03346238aeb79a37bcc1e4)) (by yohimik, Claude Opus 5.5)
  ba85e1ab let the payout sample outlive the job's deadline, and
  awaitFinal already waited on the delivery context, but settle then
  published the verified proof on the job-deadline context: a bonded job
  whose sample or finalization ended past the deadline failed with "Git
  hash-object failed for mining evidence: context deadline exceeded"
  after its payout was final, and collected no artifacts. A bonded job
  now publishes the proof on the delivery context, as collectPaid
  already does; each Git command keeps its own bound. No other step of
  settle after check and awaitFinal runs on the deadline context.

  The sample's comment now says what is true: it runs on the delivery
  context and ends at its own bounds or at shutdown, not at the job's
  deadline; nothing ties it to the challenge window yet. Its context is
  named reexecution beside the predicate r.sample. A sample cut by
  shutdown logs one warning and does not challenge.

- pass only Git's own probe link in a miner storage scan ([7846c13](https://github.com/yohimik/dispat/commit/7846c13515c965e7468970b8e8b5a547b210ecd0)) (by yohimik, Claude Opus 5.5)
  2fb73c4f let any linked or vanished path stand for one scan, which also
  let a FIFO, a too-deep path or a gone slot folder pass once, a
  flickering link live on and a failed scan skip its size check. Go
  back to failing at the first scan and narrow the exception to exactly
  what the host's Git makes: a symlink named t plus six characters,
  directly in <slot>/.git or <slot>/rerun/.git, whose target is
  "testing". The task's container mounts only the source folders, so a
  workload cannot write there. The scan counts on past that link, so the
  size check always runs.

  A folder removed between its Lstat and its listing is now gone like a
  vanished file; the slot folder itself gone stays fatal at once.

- run the bonded payout sample on the delivery context, not to expiry ([c9efe64](https://github.com/yohimik/dispat/commit/c9efe642a2c2248c8b5617639495dd03e9d5311e)) (by yohimik, Claude Opus 5.5)
  The client's sample re-executed a bonded payout on the job's deadline
  context, so a payment that landed near expiry cut the re-execution and
  left the payout unchallenged. It now runs on the delivery context, as
  awaitFinal does: it ends at its own bounds or at shutdown, not at the
  job's deadline. Nothing ties it to the challenge window yet.

- let a miner storage scan pass Git's own symlink probe ([2fb73c4](https://github.com/yohimik/dispat/commit/2fb73c4f76fda46eef185b81b7f73f1235f62cf7)) (by yohimik, Claude Opus 5.5)
  git init probes core.symlinks with a link in .git that it removes at
  once. A storage scan that met that link took it for a linked path of
  the workload, cancelled the task and SIGTERMed the init. The client's
  bonded payout sample then failed with "Git init failed ... signal:
  terminated" plus the linked-path error and left a wrong paid digest
  unchallenged; miner pickups and juror re-executions share the watch.

  A linked or vanished path now ends the task only when the next scan,
  a storage interval later, still meets it. finish() keeps its strict
  final scan, and a growing workload is still cancelled at once.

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

- time a silent miner out when its deadline kills an evidence read ([4836b23](https://github.com/yohimik/dispat/commit/4836b23b29ecd04cf9a697744cc749dc4a099574)) (by yohimik, Claude Opus 5.5)
  On the arm64 TinyGo gate a pinned run failed its package with the
  escrow locked instead of timing its silent miner out: the miner's
  deadline fell while a git ls-remote of its evidence ran, the deadline
  killed it, and the read ended in "Git ls-remote failed for mining
  evidence: signal: terminated". The outcome read took only an error that
  is the context's own deadline as the miner's deadline, and a killed Git
  command does not return that.

  The read now asks its deadline context: when that passed and the run
  goes on, a Sonic miner is silent, timed out and replaced, and a Git-only
  approval's read ends with its deadline, whatever the killed read
  returned. Two unit tests with a git whose ls-remote never answers fail
  with the CI error before and pass after; the pinned silent-miner test
  passes 3 runs quiet and 3 under race-built load, and every pinned test
  passes.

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

- leave the five mixed-release scenarios out of the TinyGo gate ([c8435d4](https://github.com/yohimik/dispat/commit/c8435d494bce592a435093e313df730e1c874031)) (by yohimik, Claude Opus 5.5)
  The TinyGo acceptance gate refuses any skipped test, and five scenarios
  skip wherever DISPAT_IT_PREVIOUS_BINARY names no earlier release: the
  three claim-binding ones, the lease hand-over journal and the runtime
  frame against a previous release. CI reported them as its 5 skips.

  tiny-test now leaves them out by name beside the go install test, as
  its comment says it does for a test that cannot run there.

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

- give the workspaces without ./tools the checksums they need ([71b12bf](https://github.com/yohimik/dispat/commit/71b12bfe672c22a69d5372c1320090d7a44e20c1)) (by yohimik, Claude Opus 5.5)
  The tiny-test stage failed on both runners before listing a test: its
  workspace drops ./tools, and the go.mod sums of golang.org/x/tools
  v0.37.0, gopkg.in/check.v1 of 2020-11 and others lived only in
  go.work.sum, which the stage did not copy, or in tools/go.sum alone, so
  Go asked the checksum database the stage cannot reach.

  go.work.sum now holds the check.v1 line too, the build context admits
  it, and tiny-test and bootstrap-deps, whose workspaces leave ./tools
  out, copy it beside go.work. In copies of those stages with the module
  cache fed offline and the database unreachable, the listing of the
  integration suite failed before and lists 1969 tests now.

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

- journal a bonded challenge on the detached finalization context ([9c1a9e2](https://github.com/yohimik/dispat/commit/9c1a9e2626efd7a31c436a6f811d69221dec3109)) (by yohimik, Claude Opus 5.5)
  The client's challenge of a bonded payout announced the offer and sent the
  challenge on a detached finalization context, but journaled the differing
  digest with the run's cancellable context. The journal lock honours the
  caller's context, so an interrupted run whose lock was contended failed the
  write at once and left the payout unchallenged.

  The challenge record is now journaled with the finalization context, like
  the announcement and the challenge around it, and a unit test pins that the
  journal sees a live context after the run is interrupted.

- fail the smoke stage when a required treasury wallet did not arrive ([a59a398](https://github.com/yohimik/dispat/commit/a59a398a6d405c59d06fa007a3605542400b8ad1)) (by yohimik, Claude Opus 5.5)
  The smoke stage compared the binaries' wallet with DISPAT_TREASURY only
  when that value was non-empty in the stage, so a wallet lost between
  the runner and the builder, common to both builds, shipped unstamped
  binaries without a failure. The smoke script and the test-binaries
  runtime now also pass DISPAT_TREASURY_REQUIRED (always exported, empty
  when unset, as DISPAT_TREASURY is), and the Dockerfile's test stage
  fails first with "this release must carry the treasury wallet, and the
  test stage received none" when it is set and DISPAT_TREASURY is empty.

  Checked without Docker: with a recorder docker the engine passes both
  variables as name-only build arguments, valued in the client's
  environment, in all four combinations; the extracted RUN script passes
  sh -n and busybox sh -n; the check alone fails only when required and
  empty. No Docker build was run.

- check the Sonic journal before a release or run does anything ([e7c8114](https://github.com/yohimik/dispat/commit/e7c8114c2944cab99345f4a40c11312d836a8b99)) (by yohimik, Claude Opus 5.5)
  A release checked the journal after it had taken its locks, written
  its dispatch refs and sent the "release started" webhook event, so a
  refusal at start was announced as a started release that failed; a run
  checked it after planning. Both now check it right after their
  arguments are validated, before the release logs that it started and
  before any lock, ref or event, so a refused command has done nothing.
  The app tests drive a release and a run against a journal another
  marketplace holds and see the refusal, no webhook request and nothing
  written in the repository folder.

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

- let an interrupt end the wait for the Sonic journal lock ([fd7952b](https://github.com/yohimik/dispat/commit/fd7952b49ea22fcd59fe18c07f32df36ad167ff5)) (by yohimik, Claude Opus 5.5)
  The journal operations waited for the signer's journal lock on
  context.Background(), so an interrupt was not honoured until the 30 s
  bound ran out. The journal methods of the Sonic client (records, duty
  state, exposure ledger and their forgets) now take the caller's
  context, and so do the miner's wrappers and helpers that call them; an
  interrupt ends the wait at once and the 30 s bound still holds. The
  lock is released explicitly before its file is closed, as the node
  slot lock is.

  Tests: a holder that never lets go ends the wait at a shortened bound
  with "the Sonic journal lock <path> was not taken: context deadline
  exceeded", and a cancelled context ends it at once.

- stop a command at its start on the journal's refusal alone ([e65127a](https://github.com/yohimik/dispat/commit/e65127afb7511b4486f4ad981fdeddc5436c4579)) (by yohimik, Claude Opus 5.5)
  The start-up binding of the Sonic journal returned every error it met.
  A run whose marketplace tasks all stay local, or a miner, with no
  signer key in its environment, then failed at its start, although it
  never opens a job and ran before (the mining configuration integration
  test runs such a project). Only the refusal of a journal that another
  marketplace holds now stops the command, through sonic's new
  ForeignJournalError; any other error is a debug line, "Sonic journal
  not checked at start; the first operation that journals reports why",
  and the first operation that journals reports it as before.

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

- put the CLI's doc comments back on their functions ([06cf86e](https://github.com/yohimik/dispat/commit/06cf86e4662fe4b1f346a32395daf705b36d2434)) (by yohimik, Claude Opus 5.5)
  Adding sonicNetworkRequest between two comments left the doc comments of
  isOfflineEstimate and authorCommitWithoutConfig stacked on the new
  function, so godoc showed three descriptions on one method and none on
  the two it described. Each comment is on its own function again and
  sonicNetworkRequest has its own.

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

- fail a release that must carry the treasury but has none ([dfd7f78](https://github.com/yohimik/dispat/commit/dfd7f78fc3a71719f51aab5eb3d906ddb91d40fb)) (by yohimik, Claude Opus 5.5)
  A release whose DISPAT_TREASURY was empty at the runner, because the
  secret was missing, renamed or scoped to another environment, built and
  published unstamped binaries: the build printed "treasury wallet: not
  set" and the smoke stage skipped its comparison. Nothing failed.

  scripts/treasury-ldflags.sh now fails with one line when
  DISPAT_TREASURY_REQUIRED is non-empty and DISPAT_TREASURY is empty. The
  release-build script runs it on the runner before the builder starts,
  so that check is enough; the Dockerfile's build stage never receives the
  requirement and still stamps whatever value it gets. A fork that leaves
  the requirement unset releases without a treasury as before.

  The script's test covers required and empty (fails), required and set
  (stamps), not required and empty (passes), and values with an embedded
  newline, which only the length check refuses: without it the script
  printed a second -X flag.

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

- keep a signer's Sonic journal with the marketplace that holds its jobs ([307c9b4](https://github.com/yohimik/dispat/commit/307c9b4cbc65b39e13267e681df10eb42e1b635d)) (by yohimik, Claude Opus 5.5)
  The Sonic journal names its files by chain id and signer, and the job
  records, the duty journal and the exposure ledger are listed by that
  prefix alone. Two marketplace deployments on one chain, now one named
  network away from each other, would read, reveal, dispute and report
  each other's jobs and share one exposure ledger.

  The signer's journal on a chain is now bound to one marketplace on its
  first use. A journal that still describes a job is refused to another
  marketplace with the addresses of both; one that describes none moves.
  A journal written before the binding is adopted by the first
  marketplace that opens it. The pending-transaction journal stays the
  account's on the whole chain. Networks with different chain ids were
  already apart.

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

- pin that the shared reader refuses every malformed commit header ([f2e610c](https://github.com/yohimik/dispat/commit/f2e610c3a6463daa1414426856e62c35e45ce2fd)) (by yohimik, Claude Opus 5.5)
  Commit parents (memo misses) and the mailbox's chain inspection read raw
  commit headers on the shared batch reader since 6e5277a7, with the same
  parser a reader of their own used, so no new input is accepted. Nothing
  tested that path with a malformed commit, though.

  The test writes each malformed header class (no, invalid or repeated
  tree; invalid, repeated or misplaced parent; no terminating blank line;
  a header line over its bound) and reads it twice through the store and
  once through UseObjectReader, as the chain inspection does: refused
  every time, never remembered, the shared reader ended, and a sound
  commit read afterwards. Mutants: refusal ignored and remembered, reader
  kept after a refusal: killed.

- read a tree object no more loosely than its ls-tree listing ([00ae6ca](https://github.com/yohimik/dispat/commit/00ae6ca0470212cc252f7f72ec75f82c52a9e694)) (by yohimik, Claude Opus 5.5)
  Since the shared batch reader (6e5277a7) a message tree and a Result's
  outputs entry are read from the tree object instead of `ls-tree`. That
  parser accepted two things the listing path did not give it:

  - an entry name of any length up to the 16 MiB object bound, where the
    listing parser refuses a record over MaxTreeEntryBytes (64 KiB);
  - any octal mode, read as itself, where `ls-tree` prints the canonical
    mode git stands for (a zero-padded "040000" directory was walked as a
    blob, so its entries were not seen).

  A tree object entry is now refused unless its mode is one git writes
  (100644, 100755, 120000, 40000, 160000) and its full path, as the walk
  names it, is within MaxTreeEntryBytes less the largest listing header.
  A refused tree ends the shared reader, and the caller lists the tree
  with `ls-tree`, whose parser decides as it did before the reader. The
  same parser serves the join prefetch, which now refuses the same trees.

  Tests: every malformed tree object class (no path terminator, no mode,
  empty mode or name, truncated id, trailing bytes, oversized entry or
  nested path, non-canonical or non-octal mode) refused by the walk and
  the top-level entry read, nothing visited, reader ended and restarted;
  a path at the bound accepted; malformed reader answers about a tree or
  commit (header, other object or type, size, cut short, no terminator)
  refused, broken where the pipe is mid-object. Mutants (overlay): mode
  check, entry bound, path bound, ending the reader, empty name, broken
  flag: all killed.

- release the slot of an attempt the ledger decided without the result ([6f96df6](https://github.com/yohimik/dispat/commit/6f96df6b8bf7d31b36c9c780e4779ccd3da567ec)) (by yohimik, Claude Opus 5.5)
  When the first node did not answer a Result and the signed ledger held no
  acceptance of it, but the terminal or retry-ready event of the node's own
  pickup decided the attempt by another receipt, the node submitted the
  Result again until its report budget ended, logged E229 and kept the
  task's slot until its next start; a restart did not free it either where
  the ledger held no accepted effect of the pickup.

  isAttemptDecided now has a third outcome, decided elsewhere: the pickup's
  own decision, read from the ledger's root, where the Result has no
  acceptance. submitResult and submitResultWithContinuation stop on it (the
  continuation is released by the same evidence, as after a withdrawal),
  and returnTaskResult releases the slot through settleClaimedNodeSlot with
  that event as evidence and warns what happened instead of E229. The seal
  alone is still no evidence: the pickup's own decision precedes it.
  RecoverHeldNodeSlots applies the same rule to a pickup lease with no
  accepted effect in the ledger. Where the ledger accepted the node's effect
  and the decision names another receipt, the node still fails closed (only
  a faulty first node writes that), now also on the live path, and both
  errors say what the operator does.

  Tests: one submission then a release and the warning, alone and with a
  continuation; the seal and another pickup's decision settle nothing; the
  restart rule for terminal and retry-ready, a contradicting acceptance
  before or after, a pickup settlement and a lease without a pickup. Ten
  overlay mutants, one per decision, are each killed.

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

- answer a store's small object reads on one shared batch reader ([6e5277a](https://github.com/yohimik/dispat/commit/6e5277a7a7bddeac99e21ac09eb822ae09cbc64a)) (by yohimik, Claude Opus 5.5)
  A first node started about 13 `git cat-file --batch` readers and 19
  `ls-tree` processes per hand-off to read commit parents, message trees
  and a Result's outputs entry; a node about 7 and 3. A store that keeps
  the immutable object memo now keeps one batch reader for these reads:
  started by the first read, ended after 2 s idle and at any read that
  leaves its pipe mid-object, and every failed read is repeated on a
  reader of its own. Message trees of exact commit IDs are walked on it
  with the entries and order `ls-tree -r` lists; anything else is still
  listed by `ls-tree`. Signed document reads keep a reader of their own,
  whose clean exit is checked per read.

  Measured on the VM (traced chain): first-node processes per hop 52 -> 39
  (ls-tree 19 -> 6), node 24 -> 22; a commit read 0.41 -> 0.03 ms
  (BenchmarkCommitParentsOnObjectReader, 1 -> 0.005 processes per read).
  Objects written by another process after the reader started, loose or
  packed, are read without a restart on git 2.34.

- read a Result's two receipt branches with one listing and fetch ([d8673ed](https://github.com/yohimik/dispat/commit/d8673ededc0279800f773bf80e11a27606fe1454)) (by yohimik, Claude Opus 5.5)
  A Result that comes with a continuation is looked up twice before it is
  admitted: the continuation's claim on its task branch and the Result on
  its own, each with a listing and a fetch of its branch. Both lookups now
  read the two branches together, one listing and one fetch.

  The shared answer stands only while the first node has written nothing
  since it listed: every write of a canonical task branch is a ledger
  transaction of the first node, so a lookup made at the ledger tip of the
  listing sees what a new listing would. Once the ledger moved, or while a
  transaction with an unknown outcome is pending, the lookup lists and
  fetches again. Each lookup still reads and verifies the branch history
  as before; nothing written changes.

  Per lone hop (traced chain run): first-node git processes 54 -> 52,
  ls-remote 8 -> 7, fetch 2 -> 1.

- read a granted claim's task branch once before its pending push ([204e78d](https://github.com/yohimik/dispat/commit/204e78d4ceb5c2bdb7500fa602c341257d5e2274)) (by yohimik, Claude Opus 5.5)
  A node that was granted a claim read its task branch three times before
  the command started, each time with a listing and a fetch: to verify the
  claim, again before pushing the pending ref, and again after it. Now:

  - the verification fetches the branch without listing it first (the
    fetch reads the remote's tip; a failed fetch is followed by one listing
    that tells a branch that is gone, still a rejection, from a transport
    failure, still an error) and answers the tip it walked from;
  - the start reuses that verified tip instead of reading the branch again
    before the pending push;
  - after the pending push the branch is listed, as authority is checked
    again before any command (SPEC 28.4), and fetched only when it moved
    past the claim, whose objects the node already holds.

  The pending ref is still confirmed at its exact remote OID before any
  command or hook, and a Cancel that lands meanwhile is still found by the
  read after the pending push. Per lone hop (traced chain run): node git
  processes 28 -> 24, ls-remote 6 -> 4, fetch 3 -> 1.

- confirm hand-off pushes without listings the push already answers ([3fc9c78](https://github.com/yohimik/dispat/commit/3fc9c789895e69285a60cc7492a38646f3416d07)) (by yohimik, Claude Opus 5.5)
  Five git listings per lone hand-off told the engine nothing that the push
  before or after them did not:

  - a pickup ref (pending or outcome) is created by a create-only push,
    which refuses a branch that carries another object and answers success
    for this exact one, so the listing before it goes; the read that settles
    a push which did not report success stays (SPEC 28.4: a lost push reply
    is reconciled against the same immutable ref and object);
  - a ledger transaction whose atomic push reports every ref applied is not
    read back; one exact listing of all its refs still decides every other
    outcome (SPEC 28.4: "Where a push's outcome is unknown, one exact
    listing of all the transaction's refs decides it");
  - the first node reads a pickup's pending and outcome refs with one exact
    listing instead of two (both refs are create-only).

  Nothing written to the ledger changes. Per lone hop (traced chain run on
  the VM): ls-remote node 8 -> 6, first node 13 -> 8; git processes node
  30 -> 28, first node 59 -> 54.

- say why a claim answered from its receipt keeps the share's order ([05cbf84](https://github.com/yohimik/dispat/commit/05cbf84407f4d59dd6f10efaf1eef3581cd26d80)) (by yohimik, Claude Opus 5.5)
  The first node numbers a claim for the share when it answers the claim
  from a durable receipt, not where the claim stands in the ledger. Only
  a push of unknown outcome leaves a written claim unrecorded, and its
  fault stops every later admission and settlement transaction, so no
  claim is numbered in between. The comment says so.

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

- test a joined node's capacity and a two-slot node's continuation ([eabeee9](https://github.com/yohimik/dispat/commit/eabeee90f11acde14af741981231da2d0a2a699c)) (by yohimik, Claude Opus 5.5)
  The frontier reads a node's capacity from membership events, but a
  frontier that ignored the capacity of a join or a change passed every
  test. And no test told the claim before the finished task's from the
  node's latest previous claim: they differ only on a node of several
  slots that finishes an older task.

  One test now raises a node's capacity and lets another join and drain,
  and checks whether each counts for a share. Another lets a two-slot
  node name its continuation after an older and after a newer task at one
  feed position: the other node is left out for one and counted for the
  other.

- test that a node's share and the first node's read one ledger alike ([3180d7f](https://github.com/yohimik/dispat/commit/3180d7f99c7701bd60af6d9601ff7bf5920b478c)) (by yohimik, Claude Opus 5.5)
  A node takes its share from its frontier and the first node from its
  replayed state, and a continuation is admitted only where the two
  agree. No test fed both the same events: the frontier released a
  contact-lost pickup's weight that the first node kept, and no test
  noticed.

  One event list now goes to a node's frontier and to the first node's
  replay: claims of weight one and two, a cancel and a contact loss, a
  newer pickup of the task, the older pickup's reply and terminal, the
  newer pickup's settlement, a retry and its claim. At every position
  both sides charge each node the same weight and agree on whether it
  counts for a share, counted from every earlier claim. Releasing at a
  contact loss on either side, releasing the newest claimer at an older
  pickup's terminal, ignoring a claim's weight or not numbering a claim
  each fail it.

- test the share's claim numbering through a signed ledger ([b30019e](https://github.com/yohimik/dispat/commit/b30019ebf4a1b30ffe2a71585bb3fdb56bfdc617)) (by yohimik, Claude Opus 5.5)
  The first node numbers admitted claims in ledger order at four sites
  (AcceptClaim, its answer from a durable receipt, a continuation's
  settlement and a replay), and a continuation's share counts from the
  claim its node held before the finished task's. No test went from the
  ledger to that number: a first node that skipped any site, or passed
  none at the call, still passed.

  The test admits claims of two nodes on a real signed ledger, lets the
  package settlement transaction admit a continuation for the node's
  share, and checks the share counted from the build's and from the
  continuation's previous claim at the first node and after a replay.
  Each of the five hand-made mutants (one per site, and the call site
  counting from no claim) fails it.

- charge a node's share weight per pickup as the first node does ([9cd2b60](https://github.com/yohimik/dispat/commit/9cd2b607540012f51cb2fd64482124dd2f0f1721)) (by yohimik, Claude Opus 5.5)
  A node's frontier released a node's claimed weight for the share at a
  pickup's contact loss, while the first node keeps that node's capacity
  charged until the pickup is settled, as section 28.3 says. With retries
  after an uncertain attempt a lost one-slot node then counted on every
  node and was left out at the first node for the rest of the run, so every
  share continuation with two or more entries was refused. A terminal
  carried by an older pickup also released the newer claimer's weight.

  The frontier now charges each pickup's claim to that pickup's node and
  releases it at that pickup's terminal, retry or settlement, never at a
  contact loss, where the first node releases it.

- make the hand-off requirement rows say what their tests show ([ab23830](https://github.com/yohimik/dispat/commit/ab23830018b7f47a3914e5f923477c8532a19ff2)) (by yohimik, Claude Opus 5.5)
  EXE-90 said a continuation is decided after earlier proposals; it is
  decided as though after them, and its busy half is driven by one node's
  proposals, the fixture having one member. The busy test now asserts the
  reason the engine signs, stale with no event written, since the refusal
  is decided after the transaction made the bound position stale. The row
  says the node's identity check meets a fake first node and maps the real
  first node's acceptance of the failed Result, the refused-Result cases
  and the refusal a node derives from the ledger. EXE-89 says what its
  crash tests assert, and EXE-92 which test runs an earlier release.

- correct six comments of the hand-off that the engine contradicts ([575a664](https://github.com/yohimik/dispat/commit/575a664419ce3a14a2bbc3b2f769820bd5a6a180)) (by yohimik, Claude Opus 5.5)
  The broker header said every continuation not admitted is refused
  through PersistRefusal (one it cannot validate is answered undecided);
  the share comment omitted the nodes held up; the node-differs error is
  also returned for an unmarked proposal; LookupReceipt is called first by
  every claim and continuation entry, not only on reconciliation; a
  transaction's refusal of its continuation is always made durable after;
  and a node settles its Result from the ledger by the acceptance and the
  decision of its attempt, which need not be one transaction.

- test that the first node accepts a granted continuation's failure ([d4c7d95](https://github.com/yohimik/dispat/commit/d4c7d9597a2308129e5eea4a558bd61872a17a8d)) (by yohimik, Claude Opus 5.5)
  Both mismatch tests ended at a fake that answered a terminal receipt, so
  no test showed what the real first node does with the failed Result a
  node reports when it finds a granted continuation's identity wrong. The
  first node accepts it as the answer to the continuation's claim, checked
  against the inputs digest the claim bound, so the task's retry rule
  decides the attempt; it is not refused for its inputs digest, which
  would have left the node submitting until its report budget ran out.

- forget a decided proposal's arrival before the broker unlocks ([2e32e46](https://github.com/yohimik/dispat/commit/2e32e4633b82b4467acb94e5a6b6e971cb0d8ae8)) (by yohimik, Claude Opus 5.5)
  AcceptClaim forgot an ordinary proposal's arrival in a deferred call that
  ran after the broker mutex was released and took it again. A package
  settlement transaction built in that hand-over judged its continuation
  against a proposal already decided as though it were still undecided: an
  admitted one counted twice against the node's capacity and run budget, a
  refused one still took its task, and the continuation was refused as busy
  for nothing. The arrival is now forgotten under the mutex that decided
  it; the earlier deferred call stays for the paths that return before the
  decision. The window is one mutex hand-over that Go's mutex lets the
  releasing goroutine win, so no unit test opens it deterministically.

- test the refusals a node and the first node derive from the ledger ([6ff1710](https://github.com/yohimik/dispat/commit/6ff17108dea70574d8fb892738a2cf60518b49b3)) (by yohimik, Claude Opus 5.5)
  No test settled a continuation by a refusal derived from the ledger, and
  none asserted which form the first node's refusal of a continuation that
  names its finished task takes. The node now settles a continuation as
  refused, stale, where the ledger at its head shows that the claim can no
  longer be admitted, with no event written; a feed page that ends inside
  the package settlement transaction, after the preparation and before the
  claim, still settles it by its claim. The first node's refusal of a
  continuation for the finished task is signed stale and derived, since the
  Result's acceptance and terminal follow its bound position.

- answer a continuation for a task the run lacks as undecided ([7b63ec5](https://github.com/yohimik/dispat/commit/7b63ec509c26e8d15d2411fb44951874e6412301)) (by yohimik, Claude Opus 5.5)
  A continuation that named a task the run does not have passed the
  continuation's identity checks; looking its receipt up then failed, as
  no task ref exists, and the first node answered it as unsettled on every
  resubmission, so the node submitted the same pair until its report budget
  ran out. Such a continuation binds nothing a refusal could bind: the first
  node now answers it as a first node that does not decide continuations,
  accepts the Result and writes nothing.

- judge a continuation only with the Result it came with ([52e102f](https://github.com/yohimik/dispat/commit/52e102ff7c92a7facbdb32f29438dc070da3049a)) (by yohimik, Claude Opus 5.5)
  The first node registered a continuation by its finished task before the
  Result was judged. A Result it then refused (another member's, or a fenced
  earlier attempt's) left its continuation registered for that task: the
  real Result's continuation arriving in that window was refused as busy,
  and a package settlement transaction built then judged the stranger's
  continuation with the real Result.

  The entry is now tied to the node and attempt of its Result. Only the
  continuation of the task's accepted Result is captured and judged at the
  package settlement transaction; a refused Result's entry holds up no
  other Result's continuation and is dropped with it, and a continuation
  that came with an earlier attempt's Result is refused.

- leave a node held up by a longer task out of the share ([04ea97d](https://github.com/yohimik/dispat/commit/04ea97d12d9b1f25836981e1e637dbc6cee6dd2b)) (by yohimik, Claude Opus 5.5)
  The share of the ready tasks was taken among every executor of the head
  task, so a node kept its place at the head while it ran a long task. In
  the skew cell the second 4-second build was node 1's share while node 1
  ran the first, and node 2 ran all 14 short builds before it: the second
  long build started 3.3-3.7 s late in every compilation run.

  The share now leaves out a draining node and a node held up: one whose
  admitted claims not yet final leave less than the head's weight of its
  signed capacity and that was admitted no claim since the choosing node's
  claim before the task whose slot it fills. Such a node runs a task
  longer than the choosing node's last one. A node busy with a task as
  recent as that claim still counts, so two nodes finishing tasks of one
  length in turn keep their places although a feed lags one claim behind;
  leaving out every node without room made both name the head and refused
  12 of 15 continuations as stale in the skew test. The node choosing
  always counts, so a finishing node counts the slot it hands over. A
  node's frontier reads capacities from the roster and the membership
  events and claims from the feed; the first node reads the same facts at
  the package settlement tip, claims numbered in ledger order.

- test two Results of one node settling with their own continuations ([a816dea](https://github.com/yohimik/dispat/commit/a816deaca7af9fca213c646fc8013372a7ab31d6)) (by yohimik, Claude Opus 5.5)
  A node of two slots runs two builds at once and each Result carries a
  continuation for the task its own package settlement readies. The test
  settles both: each settlement transaction carries at most one claim, its
  own continuation's, naming that transaction's first event, and the node's
  capacity is never exceeded; with one slot only the first continuation is
  admitted and the second is refused without a claim.

  Mutants that fail it: no node capacity check at T2's tip; a settlement
  that takes the latest waiting continuation instead of its own Result's.

- test the mismatch path of a handed-over continuation lease ([bd49344](https://github.com/yohimik/dispat/commit/bd493445565762beb8e2f70a2ca0e3f167edcc2d)) (by yohimik, Claude Opus 5.5)
  A one-slot node's granted continuation holds the lease its finished task
  handed over. Where the claim binds another input identity than the one the
  node derives, nothing of the task runs and the attempt is reported failed;
  the new test shows the node-slot journal keeps its used capacity at 1, both
  leases held, until the finished task's lease and the failed Result's lease
  settle, and no other lease fits meanwhile. The existing mismatch test's
  setup moves into a helper both tests share.

  Releasing the continuation's lease when the report ends, instead of at the
  Result's finality, fails the test.

- test the continuation's claim rule through real settlements ([4636956](https://github.com/yohimik/dispat/commit/46369569550380a356cf2569e4a13798349ccf6f)) (by yohimik, Claude Opus 5.5)
  The continuation of §28.3 is judged at T2's tip as an ordinary proposal of
  its node. New tests drive it through the package settlement transaction:

  - refused, no claim written, where the node is ineligible or draining, the
    membership epoch differs, the run budget is full with no competing
    proposal, or the run stops or is sealed while T2 is prepared;
  - refused where an earlier ordinary proposal takes its free target, decided
    before T2 or still undecided at its tip (that proposal is then admitted);
  - admitted for the one claimable task the settlement readies although the
    share names another, and for the node's share, a task free before;
  - vector 61: a proposal for the readied task decided before T2 is refused
    as not ready, one bound before T2 and decided after it as stale.

  Mutants that fail the tests: no eligibility check, no epoch check, no
  budget check, no single-readied rule, no share match, no same-task
  arrival, ordinary claims without the readiness or binding check. The
  stopping, sealed and already-claimed checks of the judgement are backed by
  later checks (T2 writes no preparation; the share skips claimed tasks), so
  removing one alone changes no outcome.

- test the continuation against proposals registered by AcceptClaim ([89d2ee9](https://github.com/yohimik/dispat/commit/89d2ee94cc4d4a17bef50054cc687f4ff2562b36)) (by yohimik, Claude Opus 5.5)
  The busy rule of §28.3 sums every ordinary proposal that reached the first
  node before the Result and is undecided at T2's tip. Earlier tests injected
  those arrivals; this one sends two proposals of the node through
  AcceptClaim and holds them in the binding resolution, the step the claim
  takes outside the broker mutex after registering its arrival. With room
  for both proposals but not the continuation as well (node capacity or run
  budget), the continuation is refused and T2 carries no claim, and both
  proposals are admitted; with room for all three, all are admitted.

  Counting each earlier proposal alone (max instead of sum, node or run
  weight) fails the test.

- test resubmission to a recovered first node and crash outcomes ([8e38558](https://github.com/yohimik/dispat/commit/8e3855866f83f1fee8605dcbfd322d278c6ca786)) (by yohimik, Claude Opus 5.5)
  A node whose answer was lost submits its Result and continuation again.
  New unit test: the first node stops after the Result's transaction, after
  the package settlement transaction that carries the claim, or after it
  answered; the node resubmits to a first node recovered from the ledger and
  gets the same Result receipt, the same claim receipt where the claim was
  written (a refusal through the ledger where it was not), and nothing is
  written twice; a cold read shows one acceptance, one terminal, at most one
  settlement and at most one claim.

  The two crash integration tests now also assert, task by task, at most one
  acceptance, one terminal and one package settlement and one claim per named
  settlement on the ledger the command line's recovery closes, and log what
  each crash point leaves of core's events.

- test that readers refuse a second claim and unknown fields ([e73d9b8](https://github.com/yohimik/dispat/commit/e73d9b8d78c3a055f29e779db833c9b23c5ad3bb)) (by yohimik, Claude Opus 5.5)
  Two reader rules had no test. A package settlement transaction carries at
  most one continuation claim: a ledger forged below the writer (which
  refuses to write it) with two claims naming the same settlement is
  refused by a cold reader, a restarted first node and the retained feed,
  while the second claim alone passes. Records, events and pages are decoded
  strictly: a ledger whose last record is replaced by a signed twin with one
  unknown field, in the record or in its event, is refused by the same three
  readers, and a node refuses a signed feed page with an unknown field on
  the page or in an event; the twins without the field pass.

- test how a node settles from the ledger at its edges ([e096402](https://github.com/yohimik/dispat/commit/e096402798489ccf0b199ea71388ab4545d51a51)) (by yohimik, Claude Opus 5.5)
  The node settles an unanswered Result and continuation from the signed
  ledger. New tests build the node's frontier from the ledger's own events
  rather than setting its state by hand:

  - the feed shows the finished task's package settled and the ledger holds
    the claim that names that settlement: the continuation is granted, also
    when the feed page ended inside the transaction, between the settlement
    and the claim, because the claim is looked up at a head at least as new;
  - a finished task without a package: its terminal event shows that no
    package settlement follows, and only from that event on is the
    continuation released;
  - an acceptance written alone, the first node gone: the Result is not
    settled and its lease stays held; after a first node recovered from the
    ledger decides the attempt once, the Result settles with its receipt.

- report a granted continuation that binds another identity ([1705c6b](https://github.com/yohimik/dispat/commit/1705c6bb266ffd4279d3a2656296859f10dfcb03)) (by yohimik, Claude Opus 5.5)
  A node that is granted a continuation whose claim binds another input
  identity than the one it derives from the signed feed must not run the
  task and must report the attempt failed before its inputs. That report
  never left the node: an attempt's outcome is published only on a
  confirmed pickup, and the continuation's pending ref is, by design, not
  pushed before the verification. The node logged that the report failed,
  ended with that error and kept the lease until the first node gave up on
  the pickup.

  The node now confirms the pickup only after the verification failed, as a
  cancelled pickup does, and then reports the failure; no command starts.
  The step after the assignment is fetched is a function of its own so the
  test can drive it with a real pickup ledger and a first node that records
  the Result: one failed Result, nothing of the task begun, the slot given
  back. Deleting the verification or the pickup confirmation fails it.

- grant a continuation only by the settlement of its own Result ([50583d5](https://github.com/yohimik/dispat/commit/50583d56a773ee204c1a6085b62cf8ccf6d7be5f)) (by yohimik, Claude Opus 5.5)
  A node took a granted continuation's claim as valid when it named any
  package settlement the feed had applied; nothing tied it to the task whose
  Result the continuation accompanied. The first node is the trusted writer,
  so this was reader strictness, not a hostile path.

  The node's frontier now records which task each applied package
  settlement settles, and the node verifies that the claim names the
  settlement of its finished task; any other one is a mismatch, as a claim
  that binds another input identity is. Ledger readers do not get the same
  check: neither the continuation document nor the claim event carries the
  finished task, and protocol 5 documents stay unchanged.

- test the first node's continuation entry end to end ([6aeefba](https://github.com/yohimik/dispat/commit/6aeefba31ca557483e40130e5f6321c196a7335f)) (by yohimik, Claude Opus 5.5)
  AcceptResultWithContinuation, the entry a node's Result and continuation
  reach, had no unit test of its own: the tests registered continuations
  directly. New tests drive it with the build's Result held back by the
  settlement fixture: a Result whose terminal leaves no package settlement
  pending gets its continuation refused through the ledger and no claim; a
  second, different continuation for the same Result is refused as busy
  while the first is carried by the transaction; and a resubmission after a
  lost answer is answered from the ledger first, with the same Result and
  continuation receipts and nothing written again, for a granted and for a
  refused continuation.

- accept a Result whose continuation is not valid for it ([183f359](https://github.com/yohimik/dispat/commit/183f3598236f3fb0859494abad3c11813b21a630)) (by yohimik, Claude Opus 5.5)
  A continuation that failed validation (another node's, the finished task
  itself, one that binds its inputs) made the whole Result submission fail
  before the Result was accepted, and the node submitted the same pair again
  and again until its report budget ended. Unreachable for an honest node.

  The first node now accepts the Result as if no continuation came with it
  and writes no claim. A continuation of the node's own finished task, valid
  in every other respect, is refused through the ledger like any proposal
  and a resubmission gets the same refusal; any other one binds nothing and
  is answered as a first node that does not decide continuations answers it,
  so the node releases it. Tests drive the real entry,
  AcceptResultWithContinuation, and the wire answer.

- find a Result's decision beyond the first page after its acceptance ([b219f54](https://github.com/yohimik/dispat/commit/b219f54b64e5559553957a27579bfe0c8b1dc7a2)) (by yohimik, Claude Opus 5.5)
  A node whose Result went unanswered settles it from the signed ledger by
  the acceptance and the decision of its attempt that follows it and names
  it. The node read only one page (32 events) after the acceptance, so in a
  busy run, where a first node writes the two singly with other events
  between, the decision was never found and the node kept resubmitting.

  The node now reads page after page until it finds the attempt's first
  decision, the feed's end or the run's seal, and stops when its context
  ends. The test writes 40 other events between the acceptance and the
  decision: the Result settles, and a decision that names another receipt
  settles nothing. The file's doc comments no longer say the two events are
  one transaction.

- refuse a bonded job when a held job's appeal bond cannot be read ([6b7f0fa](https://github.com/yohimik/dispat/commit/6b7f0fa1d1130e855f548a5c9472640c04231ba0)) (by yohimik, Claude Opus 5.5)
  Before a miner commits stake to a bonded job, its wallet must hold an
  appeal bond for that job and for every bonded job it still holds. A held
  job whose read failed was left out of the sum, so a dropped read let the
  miner take the job with less than the reserve the rule requires. The
  check now refuses the job with the read's error; a job the chain no longer
  knows is still left out. The test drops each read of the check in turn and
  failed on the held job's read before this change.

- test the end-of-run duty notice against dropped reads ([71b279a](https://github.com/yohimik/dispat/commit/71b279ab161e6a144ceaadc7e00b0c9c64379ac7)) (by yohimik, Claude Opus 5.5)
  The notice that names the jobs still needing `dispat marketplace duty`
  had its read failures uncovered (duty_notice.go 82.5 %). Each chain read
  of the notice is now dropped in turn, and each must be reported in the
  notice's warning rather than leave a run that names no job; with every
  read answered the notice names the disputed job.

- parse the juror's reward once before warning about bond slack ([25547ed](https://github.com/yohimik/dispat/commit/25547edce7f1dd3abc4776586c3ac9c67278bb99)) (by yohimik, Claude Opus 5.5)
  The juror bond and status commands parsed the reward, then the slack
  warning parsed it again and returned an error neither caller could
  receive: both had refused a bad reward already. The warning now takes the
  parsed reward and returns nothing, which removes two unreachable error
  returns; the warning's text and when it is given are unchanged.

- settle a hung appeal's first round by the first ruling in case status ([1279344](https://github.com/yohimik/dispat/commit/12793440d223dad875c33e82fb396a7416a0d295)) (by yohimik, Claude Opus 5.5)
  DispatJury.settleJurors settles an appeal's seats by the appeal's strict
  majority and the first round's seats by the appeal's majority when it has
  one, else by the first round's own. The case status computed one majority
  for every round: for an appeal without a strict majority it showed the
  first round's seats in the "no majority" column, so a first-round vote for
  the paid digest against a conviction read "paid" while the chain took its
  lock, and the hung appeal was marked as the deciding round although the
  first ruling stays in force. Each round now gets the chain's column and
  the deciding round is the one whose majority stands; the extra read of the
  appeal round is gone (a lapsed or unseated appeal has no seats).

- test corrupt and unwritable Sonic journals ([22ece09](https://github.com/yohimik/dispat/commit/22ece09e664c1866c1195e0de7849849ad5a2c5a)) (by yohimik, Claude Opus 5.5)
  The client's file-system branches were uncovered (settlement.go 83.6 %,
  spending.go 88.1 %, the cursors in bonded.go). Corrupt juror-pool, turnout
  and duty cursors are now refused with the cursor error, a cursor that is
  not a file passes its read error on, an earlier build's bare duty block
  still reads, and a corrupt spending journal refuses the budget's figure
  and any signing under it. With the journal folder read-only, records and
  cursors fail with the permission error and no transaction is signed
  without its record.

- warn when a miner cannot read the case of a job it was paid for ([9086fd5](https://github.com/yohimik/dispat/commit/9086fd5481cbdad62772339587d7f57dad26459a)) (by yohimik, Claude Opus 5.5)
  Before appealing a first-round conviction of its own reproduced digest, a
  miner's duty reads the job's case. A failed read returned without a word,
  so the pass looked as if no appeal was due while the appeal window ran.
  The read now warns, the next pass tries again, and the case is no longer
  read for a job this miner already appealed. The dropped-read test of the
  miner's duty now carries a paid delivery and failed on the case read
  before this change.

- warn when the client duty cannot read one of its opened jobs ([6cc60ec](https://github.com/yohimik/dispat/commit/6cc60ecdcfe3a49692090f29fbe65e3a62d12702)) (by yohimik, Claude Opus 5.5)
  The client duty reads each job it opened to refund, advance or settle it.
  A failed read was passed over without a word and the job went to the
  settlement step, which read it a second time; a bonded job whose read
  failed was not advanced in that pass. The duty now warns and leaves the
  job to the next pass; an unknown job still goes to settlement, which
  forgets it. The test drops each read of the pass in turn, before and after
  the job expires, and failed on the second read before this change.

- warn when a silenced job of a journaled commitment cannot be read ([19315e6](https://github.com/yohimik/dispat/commit/19315e6359e3e08fe3531ecc699d307240c7ffe3)) (by yohimik, Claude Opus 5.5)
  A miner's duty challenges a silenced job's disclosed digest when it
  differs from the result this miner committed and never disclosed. When
  the job or its challenge window could not be read, the pass skipped the
  commitment without a word, so an unreachable endpoint looked like nothing
  to do while the challenge window ran out. Both reads now warn and the next
  pass tries again. The test drops each read of that pass and of the pass
  over bonded jobs in turn and requires every fault to be reported; it
  failed on the first dropped read before this change.

- test the juror loop against dropped reads and a refusing journal ([e5bc138](https://github.com/yohimik/dispat/commit/e5bc1383f083cccf3fbe44e9206fd52c269a11a5)) (by yohimik, Claude Opus 5.5)
  The juror's duty loop and the miner's pass over its bonded jobs had their
  error branches uncovered (juror.go 84.8 %). A juror now runs a case through
  its claim, commit, reveal, ruling and closing while each chain read of
  every pass is dropped in turn, and each fault must come back as the pass's
  error or a warning; the case still ends revealed and resolved. A read-only
  journal folder leaves a disputed job's inputs unannounced and an ended
  job's record in place, each with a warning, and the next pass does both; a
  corrupt record stops the pass before it acts on half a journal.

- name the inline error messages of the mining and Sonic packages ([43c2bdb](https://github.com/yohimik/dispat/commit/43c2bdb2d802f2a30b379cd3f9b268fa6d044c65)) (by yohimik, Claude Opus 5.5)
  CONTRIBUTING asks for every error message as a named package-level
  constant. The round-3 review (N13) counted the inline literals of the
  mining package; 55 were left there and 8 in the Sonic client. Each is now
  a constant named after what is wrong (Error) or a format (Format); the
  texts are unchanged, so no user-visible message moves.

- name the platform when a miner skips another architecture's offer ([ae5abab](https://github.com/yohimik/dispat/commit/ae5abab65de1589cf6ffb0faa9af51358718e06d)) (by yohimik, Claude Opus 5.5)
  An offer carries the first node's own platform (linux/<arch>), and a miner
  executes only its own. A miner skipped an offer of another architecture
  with "miner requires an explicit Git project URL and a pinned Docker
  workload", which names neither cause nor platform (open item N10 of the
  round-3 review). The skip now says which platform the offer is for, which
  one the miner executes, and that an offer carries its first node's
  platform.

- pin the bounds of the daemons' long-lived maps and journals ([7375e50](https://github.com/yohimik/dispat/commit/7375e505faaa9a423fd30c1f7bbeb63fbf202e85)) (by yohimik, Claude Opus 5.5)
  The juror duty, the client duty, the exposure ledger and the turnout
  cursor keep state for as long as a daemon runs. Each structure now has a
  test that runs it through more cycles than its bound and requires it to
  return to that bound: the juror's cases, claim and reveal marks,
  re-execution backlog, journaled duty state and pending votes are empty
  after every closed case; the client's opened-job and challenge journals
  are empty after every ended job; the exposure journal holds one 40-day
  window and nothing stays pending; the turnout cursor keeps the latest 64
  rounds and forgets the seat holders of older ones. None of them grew.

- skip wallets that left the juror pool when checking a new job ([f1c1a0c](https://github.com/yohimik/dispat/commit/f1c1a0c64c1daa769352b92769210a28b45b5c90)) (by yohimik, Claude Opus 5.5)
  The juror-pool journal lists every wallet that ever bonded, and the pool
  check read two bonds of each, also of wallets whose bond is now zero. For
  a new job the pool's own read up to the head already says such a wallet
  holds nothing, so the check skips it. A created job still reads every
  wallet: a wallet that left after the creation seats from its earlier bond,
  which is why the journal is not pruned.

  BenchmarkPoolCheck (testreport bench, linux/arm64 VM, -benchtime 3x, the
  loopback fake chain in process, so B/op includes the fake's side):

    shape (wallets/left)  before c316253d      after
    100/0                 10.6 ms  204 reads   11.0 ms  204 reads
    100/90                12.3 ms  204 reads    2.2 ms   24 reads
    10000/0                899 ms 20004 reads   911 ms 20004 reads
    10000/9000             886 ms 20004 reads    91 ms  2004 reads

  Threshold: skip when departed wallets are over a tenth of a check's reads;
  here they were 88 % and 90 %. Allocations fall in step (406 MB to 44 MB).

- drop the appeal pool warning that no admitted pool can trigger ([9921012](https://github.com/yohimik/dispat/commit/9921012a1b997af4b7918005a7487b9e46e575f8)) (by yohimik, Claude Opus 5.5)
  The pool check warned "an appeal would end unseated" when the bond outside
  the largest wallet held fewer than 11 tickets. That reason dates from the
  wallet-level appeal bar. DispatJury.claimSeat now bars only the appellant
  and the tickets that sat in the first round, and the check refuses any pool
  with a wallet above a tenth of its dependable tickets or fewer than 32 of
  them. Every pool it admits keeps at least 24 fresh dependable tickets for
  the appeal's 11 seats, so the warning was unreachable and its condition was
  stale. A test enumerates every admitted pool up to 128 tickets and pins the
  invariant; the reason is stated where the rule lives.

- let a release build's continuation carry the next build ([48af9b2](https://github.com/yohimik/dispat/commit/48af9b2947ab9ae3f4157b80c9f205373bc1f7fa)) (by yohimik, Claude Opus 5.5)
  The first node admits a continuation for the one task its package
  settlement makes ready, where it makes exactly one, and otherwise for the
  node's share. A release build's settlement makes ready its package's next
  stage, which the first node runs, so every continuation of a release
  build was refused and release flows gained nothing from the hand-off.

  Only tasks a node can claim now count as made ready: executor-owned and
  virtual tasks are left out, on the first node and on the node alike. The
  first node also admits the node's share where one claimable task is made
  ready, since a node whose feed does not yet show that task's other
  predecessor ended names its share; a share is the node's own, never an
  idle node's. The node sends no continuation whose share needs a prepared
  input that neither exists nor comes with the settlement, which the first
  node would refuse. In a compilation release of three packages a finished
  build now carries the next one on a one-slot and a two-slot worker with
  no refusal; the sweeps' counts are unchanged (six tasks: 3 ordinary and 3
  continuations; a five-step chain: 4 hand-overs, 1 ordinary proposal).

- cover retiring a sealed run whose continuation was not answered ([d9db453](https://github.com/yohimik/dispat/commit/d9db4538f5ab297d0c0384018b138e1d7768ef8c)) (by yohimik, Claude Opus 5.5)
  A mutation that dropped the retirement path's settlement of unanswered
  continuations survived the unit tests, and the crash integration test
  too, because there the recovering first node still serves the run's
  feed. The new test seals a run whose first node is gone and checks that
  the retirement releases the continuation's slot and retires the run.

- settle an unanswered result from the signed ledger ([69d1a85](https://github.com/yohimik/dispat/commit/69d1a85e90a5a2a8fa950f732235f9edd3fc8206)) (by yohimik, Claude Opus 5.5)
  A one-slot node that sends a continuation gets its Result's answer only
  once the package settlement transaction is durable. When the first node
  died while that transaction's push was held, the node never got an
  answer: it resubmitted until its report budget ended and exited with
  E229, although the transaction that accepts the Result and decides the
  attempt was already in the ledger.

  A node now settles a Result the first node does not answer from its
  run's retained feed, as it already settles the attempt's finality: the
  acceptance and the attempt's decision naming it are the receipt the
  first node would have answered. Its continuation is settled only by the
  claim or refusal event that binds it, and otherwise released once the
  feed shows its finished task's package settled or the run sealed; while
  the first node cannot answer, the retirement path settles it, so the
  continuation's intent never holds the run open. The submission loop of a
  Result without a continuation moves into submitResult.

- attach a continuation only where a settlement can carry it ([0257d78](https://github.com/yohimik/dispat/commit/0257d7804d1487dc74e542ce1c89cc03731c5f61)) (by yohimik, Claude Opus 5.5)
  A continuation is admitted only in its finished task's package settlement
  transaction, and where that transaction makes exactly one task ready it
  may name only that task. A release build's settlement makes its package's
  publication ready, which no node can claim, so the first node refused
  every continuation a finished release build sent: one wasted round trip
  per build. The node missed it because its feed had not yet shown the
  publication's other predecessor end. The node now attaches a continuation
  only when the finished task has a package the first node does not settle
  itself and none of its unfinished children is a task no continuation can
  name, and it records whether the feed shows a task's package settled.

- persist a continuation refusal after its node disconnects ([c3c8281](https://github.com/yohimik/dispat/commit/c3c828126cf1f19cda7ec8625d6de7fac4060f95)) (by yohimik, Claude Opus 5.5)
  When the first node's hold of a Result's answer ended because the node's
  request was cancelled, the refusal of the continuation was persisted with
  that cancelled context and failed. The continuation then stayed undecided
  and the package settlement transaction admitted it for a node that never
  got an answer. The refusal is the finalization of a decision already
  taken, so it is now written with a bounded context detached from the
  request, as SPEC 28.3 requires a durable refusal before the answer.

- cover a second hand-over record and a journal handing nothing over ([cd043f2](https://github.com/yohimik/dispat/commit/cd043f2941f7deac6264b2f8ebe79e2868ff1114)) (by yohimik, Claude Opus 5.5)
  Two unit scenarios the mutation pass found uncovered: with two hand-overs
  on a two-slot node, ending one keeps the hand-over version for the other;
  and where the journal no longer holds the finished task's lease, it hands
  nothing over and the finished task keeps its in-process slot to give back.

- send a continuation from a full node on its finished task's lease ([7f82d53](https://github.com/yohimik/dispat/commit/7f82d53e614d000591c425a44469901985a44df0)) (by yohimik, Claude Opus 5.5)
  A finished task's continuation was reserved only on a free slot, so a
  node whose slots were all busy, every one-slot node of a chain among
  them, never sent one and paid an ordinary proposal round trip per task.
  When no slot is free the node now reserves the continuation's intent
  by the lease hand-over: only while the finished task's lease is still
  held and not settled, its command returned with its process group known
  stopped, and its Result prepared and pushed. The finished task's
  in-process slot passes to the continuation, whose release or run gives
  it back, so no two commands run on the shared weight. A handed-over
  continuation that is not admitted releases its own intent and nothing the
  finished lease holds (warned once); a node that restarts on a journal
  with a hand-over warns that it recovers one.

  A chain of five tasks on one one-slot node now runs with one ordinary
  proposal and four continuations, used capacity 1 throughout.

- let a node slot journal hand a lease's weight over to its successor ([4a6d42f](https://github.com/yohimik/dispat/commit/4a6d42f083e16ce9d590ec53485d6e2a84029ecd)) (by yohimik, Claude Opus 5.5)
  A node whose slots are all busy, every one-slot node among them, could
  send no continuation: the finishing task's lease stays held in the slot
  journal until its finality, and a second lease of weight one does not fit
  beside it. TryReserveHandover lets a successor lease take over the weight
  of a held predecessor lease (SPEC §28, lease hand-over): used capacity
  grows only by the successor's excess weight, a record beside the two
  ordinary lease documents names the pair, and every count of the node's
  slots (summary, audit on open, Held, recovery) subtracts the shared weight
  once. Releasing either lease frees only what the other does not hold and
  drops the record. A lease takes part in one hand-over at a time, so a
  chain hands over at every step once the earlier predecessor settled.

  While a record exists the summary carries version 2, which a release
  without the hand-over refuses as an invalid summary, and the hand-over
  write-ahead transactions carry a field such a release cannot decode: an
  older process fails closed instead of counting shared weight twice. The
  last record's release writes version 1 again, so a journal without
  hand-overs keeps its format in both directions.

- make a juror's seat claim lock at least the absence charge ([2cc985d](https://github.com/yohimik/dispat/commit/2cc985d5b783469d636e0fda4e99428aaaf7619a)) (by yohimik, Claude Opus 5.5)
  A claim locked the seat lock, or the wallet's free bond down to an eighth
  of it. Such a seat could not pay its charges: three floor seats that
  convicted a paid digest left the pot short, so a right appellant was
  repaid as little as 7.1 of its 11 fees (economics N2, security N2,
  mutation finding S1), and a hostile seat risked 1.375 fees.

  DispatJury.claimSeat now refuses a claim below the absence charge,
  ABSENCE_MULTIPLE (3) fees. The floor is written lock / JUROR_LOCK_MULTIPLE
  * ABSENCE_MULTIPLE, exactly 3 fees: the form ABSENCE_MULTIPLE * c.fee
  made the jury's via-IR code differ between the whole src folder and the
  smaller file set the tests compile (setUp reverted in CI order). The
  SEAT_FLOOR_DIVISOR getter is removed; the resolve notice now states the
  real order (seats, then the appellant). JURY_CODE_HASH is 0xa6f8618e...;
  the bindings are regenerated, the fake chain and the client's bond-slack
  warning use the same floor, and the tests assert it.

  New BondedK1.t.sol ports the reviews' traces with their K1 outcomes, the
  S1 states (challenged and silenced) and a fuzz over every lock a claim
  accepts; the settlement fuzz now asserts full payment of every named
  payee. Forge, CI order: 392 tests in 31 suites pass.

- test the Sonic escrow commands against the fake chain ([53d874e](https://github.com/yohimik/dispat/commit/53d874e546942b02b768435934e10d5478bad402)) (by yohimik, Claude Opus 5.5)
  `dispat marketplace fund|refund|jobs|balance|withdraw` and `dispat miner
  status|withdraw` ran only through argument checks. A test drives them on
  the fake chain: a fund above rewards.maximumPerRun and a refund of a job
  still active or already paid are refused before signing, an elapsed job
  is expired and both deposits are credited, and the reads print what the
  chain holds.

- refuse an unreadable --reward before setting the juror bond ([5454488](https://github.com/yohimik/dispat/commit/54544883c986906c26c44616879d2706f5371fb2)) (by yohimik, Claude Opus 5.5)
  `dispat miner juror bond 5 S --reward=many` signed the new bond and only
  then failed on the reward its slack warning reads, so the command exited
  with an error after it had changed the bond. The reward is now parsed
  before the transaction. The test also pins the releasing bond and its
  date in the stake and juror reports after an unbond, and the commands
  refused without a signer configuration.

- test that reports and the juror's reveal rest on every read ([319f4ba](https://github.com/yohimik/dispat/commit/319f4ba8918daae854f0b48fe3b5075791e96d96)) (by yohimik, Claude Opus 5.5)
  The case, pool, juror and stake reports a person decides on, and the
  juror loop's reveal, read several contracts first; none was tested with
  a read that fails. Tests now drop each call of each JSON-RPC method in
  turn: every report fails with the node's answer instead of showing a
  zero, a reveal command signs nothing, and a juror pass that lost a read
  before its reveal reports it and signs nothing, while a read lost after
  the reveal only delays moving the case on.

- test that the client duty and the exposure bound act only on reads ([e3ea3e4](https://github.com/yohimik/dispat/commit/e3ea3e4ab4928a9d7eee94c26ab8a06458fec92b)) (by yohimik, Claude Opus 5.5)
  The client duty appeals a ruling that upholds the paid digest, and the
  miner's exposure bound decides whether stake is locked for a client;
  neither was tested with a read that fails. Tests now drop every read the
  appeal decision rests on, one pass at a time: each pass that lost one
  reports it and appeals nothing, a refused appeal is an error, and the
  pass that reads everything appeals. The exposure bound refuses the job
  on a chain without its journal and on every dropped head or block-time
  read, rather than count the client's earlier rewards as none.

- test the seat table and a juror's NO_INPUTS verdicts ([fefd386](https://github.com/yohimik/dispat/commit/fefd3865396b2ec6a0f365481b05703b7c09c1e1)) (by yohimik, Claude Opus 5.5)
  The seat table a case report shows was checked only on the outcomes one
  flow produced. A table test now walks every row of DispatJury.resolve
  (absent, NO_INPUTS returned or charged, the paid digest's lock, other
  losers, no majority) and the strict-majority rule. A juror whose run
  keeps failing for another reason than missing inputs commits NO_INPUTS
  at the commit margin and logs the failure as an error, and announcements
  that are not the job's offer (an offer of another recipe, a mirror, a
  foreign URL) leave the juror without inputs.

- test the source-mirror fallbacks when the project is gone ([56f48d3](https://github.com/yohimik/dispat/commit/56f48d34932e61b576e6a9a4ba2f43ab358ff041)) (by yohimik, Claude Opus 5.5)
  A juror passes over a mirror that cannot be read for the next one, names
  every failed attempt when none serves the commit, refuses an invalid
  source object ID before fetching, and never tries or announces a mirror
  over plain HTTP; a miner whose project is gone has nothing to mirror.

- stop the Git remote helper with a cancelled mining fetch ([b73ca19](https://github.com/yohimik/dispat/commit/b73ca19d3ddc3be94933df8888955ea5278744cc)) (by yohimik, Claude Opus 5.5)
  A juror's fetch from a source mirror that accepts the connection and
  never answers was cancelled at the deadline, but only the git process
  was killed: its remote helper (git-remote-https) lived on and held the
  connection open until the server gave up, one leaked process per stalled
  fetch. Mining Git commands now run in a process group of their own, as
  gitx's do, so cancelling one signals the helper too. The test fails
  without the change: the stalled server's request is never released.

- test that a client challenges a sample only announced and journaled ([84c10d3](https://github.com/yohimik/dispat/commit/84c10d3b7e5279ca0890fd368b0fbfa749c20783)) (by yohimik, Claude Opus 5.5)
  The client's challenge of a bonded payout whose re-execution differs has
  three steps before money moves: announce the offer for the jury, journal
  the digest for the duty's appeal, then bond the challenge. Only the path
  where all succeed was tested. A test now fails each step in turn and
  requires that no challenge is signed without the two before it, that
  every failure is logged as an error and returned, and that an unsampled
  payout is neither re-executed nor challenged. awaitFinal is pinned for a
  payout another party challenged, one paid for another digest, a chain
  without bonded steps and a cancelled wait.

- pin the claim, payment, delivery, own-key and output-link checks ([d7a1544](https://github.com/yohimik/dispat/commit/d7a154458b00329bf437f914ce76c579c1ca2ded)) (by yohimik, Claude Opus 5.5)
  Five checks of the first node survived mutation because no test failed
  without them (Ca, Cd, Ck, M16, M19 of the round-3 review): a Sonic
  claim with a zero digest or with artifacts, a job paid for another
  digest, the delivery of a miner that claimed another digest, the first
  node's own key offered as a miner, and a declared output under a linked
  folder. A test now fails for each mutant (checked by hand: every one of
  the five mutants fails its test). The bonded delivery that disputes
  nobody and warns instead is asserted beside Ck.

- test the pinned chain steps, recovery and stake checks on the chain ([9f9c56f](https://github.com/yohimik/dispat/commit/9f9c56fbf4af810210223fdf0dd552b25fd505a9)) (by yohimik, Claude Opus 5.5)
  The project's pinned wrappers (excuse, timeout, disagreement, dispute,
  expire), RecoverOpened and the miner's two stake checks ran only through
  interface fakes or not at all. Tests now drive them against the stateful
  fake chain: each wrapper refuses an unknown job and a step the contract
  would refuse, without signing; a restarted first node leaves a running
  job alone, expires an elapsed one, takes both deposits back and forgets
  a journaled job the chain never saw; a silenced bonded job returns the
  deposit once and stays open for its window; and a stake check refuses
  the lock its free stake cannot cover and fails on every dropped read.

- test that every bonded case step refuses another state in words ([829230b](https://github.com/yohimik/dispat/commit/829230bf841e137e2c61a8d78ea4faeccc05b023)) (by yohimik, Claude Opus 5.5)
  The case commands were tested along one path only, so their guards (job
  status, case phase, windows, the first-round juror's appeal, a reveal
  with no journaled vote) ran without an assertion. A test walks a case
  from challengeable to resolved and, at each state, sends every other
  step, requiring a refusal that names the state and no transaction.
  Expiring and escalating an open job are pinned the same way.

- keep the node's answer in Sonic read and estimation errors ([8dec648](https://github.com/yohimik/dispat/commit/8dec648b3c7ac71fc6c2d23c100ea91d25e79b76)) (by yohimik, Claude Opus 5.5)
  A refused estimate, a failed contract read, an event page and a head read
  replaced every cause with a constant, so a person saw "rejected during
  estimation" without the revert reason the contract gave (N4), and every
  event page failure was called an input-announcement failure. The client
  now keeps what the node answered (a JSON-RPC error such as a revert
  reason) and still drops a transport failure, whose text can carry the
  endpoint address and its credentials.

  The fake chain gains a fault endpoint that drops a chosen call of a
  method. A test drops every call each decision read makes, one run at a
  time, and requires each run to fail with the node's answer rather than
  read a missing answer as zero.

- explain why a first node publication's turn cannot deadlock ([a9d1c82](https://github.com/yohimik/dispat/commit/a9d1c8272f491858bf83a35d582bd12c59b57f60)) (by yohimik, Claude Opus 5.5)
  A publication of the first node waits for every first node frame that
  became ready before it. A frame that never claimed would block every
  later publication for good, so the wait was checked for that: the drain
  starts every queued frame unless the run's tasks stop, which ends the
  wait as well; frames and publications take slots of different budgets,
  so a waiting publication holds nothing a frame needs; and a frame never
  waits for a publication that became ready after it, because reading a
  publication's outcome makes the frame its successor in the graph. The
  comment on awaitTurn records the argument.

- hold a feed read over the execution start for the roots' preparation ([b160f20](https://github.com/yohimik/dispat/commit/b160f204454d0ca795812eb6b4852a5f5fede29a)) (by yohimik, Claude Opus 5.5)
  The execution start makes the roots ready, and the first node starts its
  ahead preparer only after signing it. A node whose held feed read
  returned the start in between proposed a root before its preparation;
  the preparation then lay between the proposal's bound position and its
  decision, so the proposal was refused as stale and the node paid a
  second round trip for its first task. The held read did not wait,
  because only the end of a task counted as an event that makes a
  preparation due, and candidates found by the preparer's first full
  evaluation counted as due since before every event.

  The broker now announces at the execution start that a preparer is about
  to run, a read over the start is held (at most the existing 150 ms)
  while a root's preparation is due, and the first evaluation counts its
  candidates since the start. A read that already has the start is never
  held.

  TestExecutionPreparedAheadClaimsEachTaskWithOneProposal failed 3 of 6 and
  2 of 14 runs before (first proposal refused stale at run start); after:
  30 of 30 under a load of 4 to 9, with "6 proposals for 6 claims" in the
  two-node case every time (7 to 9 before), and
  TestExecutionPreparedAheadPreparesIndependentReleaseBuilds 12 of 12.

- decide a continuation after earlier proposals competing for it ([f7c5da3](https://github.com/yohimik/dispat/commit/f7c5da36d6d0f8618d6e3b7f68b6f21082895dfb)) (by yohimik, Claude Opus 5.5)
  The first node decides proposals in the order they reach it (SPEC 28.3),
  but it tracked earlier arrivals per task only: an ordinary proposal of
  another task, still undecided when the Result's package settlement was
  built, could lose the node capacity or the run budget to a continuation
  that arrived after it. Each undecided arrival now records the node,
  budget and weight it would charge; the continuation is refused as busy
  where the capacity left does not hold it together with those earlier
  proposals, so a continuation never starves an ordinary proposal.

  Adds the broker tests for the continuation refusals the text implies: a
  task with a virtual predecessor (the binding resolution names every
  predecessor, so only that rule refuses; without it the claim would be
  written), a task with a pinned input identity, one offered to another
  node, and one decided before execution started. No claim is written for
  any of them.

- refuse a claim whose document has the wrong form for its event ([a387d1b](https://github.com/yohimik/dispat/commit/a387d1b3d61e0e32a369e2118b02e50ef4abd4a0)) (by yohimik, Claude Opus 5.5)
  A claim that names its settlement transaction must carry a continuation
  document and an unnamed claim must not (SPEC 28.3). The ledger replay
  already refused both, but the input invalidation reader accepted either
  form for an event it was handed, and a node started a granted
  continuation from a claim the feed showed without naming a package
  settlement. Both readers now check the form; the replay shares the same
  predicate.

  Tests forge ledgers through the persistence below the broker: a named
  claim of an ordinary proposal, an unnamed claim of a continuation, and a
  named claim binding another inputs digest are refused by a cold ledger
  reader, a restarted first node, the retained feed that verifies attempt
  finality, and (for the form) the input invalidation reader; the valid
  named claim passes all of them.

- send a finished task's continuation from the node with its result ([6f9c034](https://github.com/yohimik/dispat/commit/6f9c03401b288d189d0b354faf503bbdf384331e)) (by yohimik, Claude Opus 5.5)
  A node that finishes a task successfully now asks its poll goroutine, which
  owns the compiled run, for one continuation: the task the Result's package
  settlement makes ready when it makes exactly one, otherwise the node's share
  of the ready tasks with its own put-back counts. None is sent while an
  ordinary proposal of the node for that task is pending, for a pinned input
  identity or a virtual predecessor, in an interpreted run, while the node
  drains or stops, or without a free slot: the lease intent is reserved
  exactly as an ordinary proposal's, so a full node sends none yet.

  The answer is settled on the poll goroutine. A grant waits for the claim in
  the applied feed, verifies the assignment against the input identity the
  node derives from the predecessors' terminals and the preparation, never
  the proposal's unbound one, and starts through the pending-ref check. A
  mismatch is not run and is reported as a failed attempt before its inputs.
  A refusal, or a first node that did not decide it, releases the intent and
  the node proposes as usual; it is never sent again for the same Result. An
  unsettled or lost answer resubmits the same Result and continuation.

  A late ledger refusal of a continuation the node already gave back no
  longer marks the task's next ordinary selection as refused.

  A continuation's signed document leaves its inputs digest unbound, so
  every check that compares a claim document with an assignment, a Result,
  a pending ref or a ledger event now accepts that unbound form for a
  continuation only, against the digest the other object binds; the first
  node records the digest the claim binds, so the Result that answers it is
  accepted, and the pending ref carries the assignment's digest. A replaying
  reader still derives a named claim's digest from the ledger.

- let a node submit the same result file again after no answer ([24dadf4](https://github.com/yohimik/dispat/commit/24dadf4d8645c3ce8ff75c9c85521bf9a14d7f87)) (by yohimik, Claude Opus 5.5)
  A node that got no answer to its Result submits the same prepared file
  again. The client handed the file itself to the HTTP request as its body,
  and the transport closes a body that can be closed, so every resubmission
  found a closed file and failed as "payload length changed": the Result
  could never be answered and the node's slot stayed held. The body is now
  passed without its Close.

  The first node now warns with the cause when it answers a proposal as
  not settled, and the node logs each resubmission at debug, so the cause of
  an unanswered Result is visible in the logs.

- decide a result's continuation claim in its package settlement ([1eae97e](https://github.com/yohimik/dispat/commit/1eae97e1a88df8733c58db20228837cafa74cd09)) (by yohimik, Claude Opus 5.5)
  A node's successful, final Result may carry one claim proposal of the same
  node in HTTP headers, never in the strictly decoded Result document, so a
  first node without the feature still reads the Result. The first node
  holds the answer for at most 150 ms and judges the continuation when the
  package settlement transaction is built, at its tip: ready, prepared in
  that transaction or earlier, unclaimed, eligible, within node and run
  capacity there (the terminal freed the slot one push earlier), not stale
  (the Result's events name the finished task and are no dependency), after
  every proposal for the task that reached the broker first, and the one
  task the settlement makes ready or the first node's share otherwise.

  The proposal leaves its input identity unbound, marked continuation: the
  predecessor's terminal and the preparation do not exist when it is sent.
  The claim binds the inputs digest the first node derives, and a replaying
  reader re-derives it for a claim that names its transaction only. Every
  refusal goes through PersistRefusal, durable before the answer, so a
  resubmission after a lost answer or a restart is answered by lookup and a
  later transaction never carries a refused continuation. An unknown push
  outcome answers the continuation as unsettled.

- drop the membership spread that the share pick no longer reads ([0bd89a4](https://github.com/yohimik/dispat/commit/0bd89a4ce363610cf3d554fa2d99862f689e6e79)) (by yohimik, Claude Opus 5.5)
  The pick takes a node's share among a task's eligible executors
  (chooseFrontierShare), so FrontierSelectionSpread, SpreadSelection and
  the frontier's spread field were written by the compiled worker and read
  by nobody. They are removed with their constructors and the test that
  only exercised them; the share tests are unchanged.

- assert the held feed read on the signed preparation, not a clock floor ([0970bcf](https://github.com/yohimik/dispat/commit/0970bcfb886864e09c3070bda7a5b998f6011266)) (by yohimik, Claude Opus 5.5)
  TestFeedReadWaitsForThePreparationAnEventMadeDue measured the wait from a
  clock reading taken after the signing timer was armed and required at
  least the timer's 40 ms, so a scheduling delay between the two made it
  fail once with 37.8 ms. The property is that the read is answered only
  after the preparation is signed: the test now asserts that directly and
  keeps the upper bound against the hold limit.

- let a settlement transaction end with a named continuation claim ([817032e](https://github.com/yohimik/dispat/commit/817032eeae29553b816f3774496ae6445ffcd1ab)) (by yohimik, Claude Opus 5.5)
  A continuation claim is admitted as the last event of the settlement
  transaction it rides on, so the transaction's own preparation of the
  claimed task follows the claim's bound position. The claim event now names
  the transaction by the ledger commit of its first event, the package
  settlement, and readers exempt from the claim's stale rule exactly that
  transaction's events, and only through the reference: the named commit must
  be a settlement followed by preparations alone up to the claim, and no
  event the claim depends on may lie between its bound position and the
  commit. A claim that names anything else is invalid for every reader.

  The first node writes a continuation only under protocol 5, only for a
  task whose preparation is in the transaction or earlier and whose claim
  binds that prepared input, and never outside the transaction: a refused
  transaction writes the settlement alone and refuses the continuation. The
  claim's dependency marks keep each task's earlier mark for the reader rule
  and no longer record one event twice. The broker and the wire protocol do
  not send continuations yet.

- settle a package and prepare its consumers in one push ([db14ce2](https://github.com/yohimik/dispat/commit/db14ce28cdb863e0ef2045b26d1f883de50cf619)) (by yohimik, Claude Opus 5.5)
  The first node wrote a finished task's package settlement and then, from
  its background preparer, one preparation event per consumer the settlement
  made ready: one push each, and a reader between them saw a ready task with
  no preparation. The settlement now carries those preparations in one
  ledger transaction (T2): the inputs are captured before the settlement is
  signed, reading the ledger as if it were, under the native input lane, and
  the preparer skips the tasks the transaction prepared. A refused
  transaction falls back to the settlement alone and the preparer prepares
  the consumers as before; an unresolved one stays pending and its retry
  pushes the same commits. Only a settlement that releases its edges
  unchanged carries preparations: a succeeded task with admitted outputs
  whose outcome kills no package.

- accept a successful result and decide its attempt in one push ([89623d6](https://github.com/yohimik/dispat/commit/89623d6f481c1ec58846c0670d231e457e878a66)) (by yohimik, Claude Opus 5.5)
  A successful Result is final for its attempt, yet the first node wrote its
  acceptance, answered the node, and only then wrote the terminal from the
  coordinator's wait: two durable writes and a goroutine hop on every
  hand-off. The broker now writes both in one ledger transaction when the
  Result answers the task's active claim, succeeded, and passes the
  coordinator's output check, which the coordinator's wait registers with
  the broker for its task. The output is imported and verified before the
  transaction is built, and the node is answered only once the transaction
  is durable. The coordinator's wait finds the pickup already decided and
  admits the outputs exactly as after its own decision; the package's
  settlement and the release of its consumers stay after output admission,
  as before. A refused transaction, or a decision that cannot be prepared,
  falls back to the acceptance alone and the decision follows as before.

  The crash test that held the decision push now holds the transaction: no
  reader sees either event while it is held, and recovery settles the
  attempt once without running the command again.

- warn a bonded run that samples below 2/(1+stakeMultiple) ([80d9e33](https://github.com/yohimik/dispat/commit/80d9e334bf2ea9115b0933dcf2d886bf1e3cc253)) (by yohimik, Claude Opus 5.5)
  The configuration refuses a challenge probability at or below the
  refusal floor 1.2/(1+stakeMultiple) and defaults to 2/(1+stakeMultiple).
  Between the two it was accepted silently, yet the economics review (e4,
  m7) finds that there a garbage quorum breaks even with about 0.38 of the
  jury's seats, not 0.5: the floor is not a safe setting. A run of an
  open-market project now warns once, naming both numbers.

- pin the silence refund of a trio's timed-out committer on the fake ([bf74463](https://github.com/yohimik/dispat/commit/bf744630ea930fa563bcf0b4c77a453f688ba62c)) (by yohimik, Claude Opus 5.5)
  The R5 security re-check's n1 rule says the refund of a convicted
  silenced job goes only to the committer the silence charged. The fake
  chain had no test with the contract's amounts. The new test replays
  BondedR5.t.sol's n1 trace on the fake through the client: a 10 S trio at
  stake multiple 5, C timed out first for one 0.5 S fee, B silenced for
  4.5 S after A's late reveal; C may not challenge, and after B's challenge
  convicts A, B is credited 9 S (4 S beyond one fee and twice its 2.5 S
  bond) and C nothing. The fake agreed with every amount.

- bind the jury's reservation events and seat counts in the fake ([b7bad2c](https://github.com/yohimik/dispat/commit/b7bad2c8d9ea9f5d8a6e5b2dac2bc38bce3b1179)) (by yohimik, Claude Opus 5.5)
  DispatJury emits SeatsReserved and SeatsReleased and serves seatedCount
  and revealedSeats, but the client binding did not declare them, so the
  fake chain dropped the events (its emitter skips undeclared names) and
  could not serve the reads. generate.sh now asks for the four names and
  the regenerated Jury binding declares them; Deployment.go and
  DeploymentCode.go come out byte-identical. The fake serves both reads,
  counting only seats that revealed a digest, as the contract does.

- keep a miner serving when a project's repository cannot be listed ([5131ba3](https://github.com/yohimik/dispat/commit/5131ba38d8cee08decfc79059ec3d6828f5a9a24)) (by yohimik, Claude Opus 5.5)
  The miner daemon returned, and with it its duty loop, as soon as listing
  the offers of one configured repository failed. A client that took its
  repository down after challenging an honest result therefore stopped the
  miners that could appeal the conviction, record seeds and deliver: the
  end-to-end test of a withholding client found the daemons gone before the
  appeal round was resolved.

  A repository that cannot be listed is now reported once per outage at
  warning level, the miner keeps serving the others and its duty, and the
  recovery is reported at info level.

- warn a juror whose bond holds no slack above its seat locks ([9c04d95](https://github.com/yohimik/dispat/commit/9c04d95df3447a13cad1b697f26d625983de6a92)) (by yohimik, Claude Opus 5.5)
  DispatJury.claimSeat locks what is free down to an eighth of the seat
  lock. Once a smaller case's seat locked part of a ticket, the rest of a
  bond that holds exact seat locks cannot claim again: the R5 economics
  review (e5, C4 and n2) finds slack below the claim floor worthless and
  asks that honest bond not sit at an exact multiple of a seat lock.

  `dispat miner juror bond` and `dispat miner juror status` now warn when
  the bond holds whole seat locks of the reward (--reward, 2 S by default)
  with less to spare than the claim floor, and name both amounts. The
  floor's divisor is one constant beside the pool check's, to follow the
  contract when the floor becomes the absence charge.

- count a juror's claimed seats in its re-execution backlog ([c26b241](https://github.com/yohimik/dispat/commit/c26b241dc0b3a1ace76ce39bee79e88e560c7c6a)) (by yohimik, Claude Opus 5.5)
  A juror's claim checks that the seat's re-execution, queued after the runs
  it already owes, ends before the commit deadline. Runs start only once a
  jury is seated, so seats claimed in one claim window were not counted: a
  juror with one slot claimed two cases whose runs could not both finish,
  and the second voted NO_INPUTS at its commit margin. A claimed seat now
  reserves its run's timeout in the backlog until the run starts or the case
  ends, and the backlog lays the owed runs on the slots instead of dividing
  their sum, so a free slot means no wait.

  The R5 economics review (e5, C1 and C4) asks that a busy juror still
  seats, commits, reveals, rules, closes and resolves on time with nobody
  else acting; a new test runs one case through all of these while another
  case's re-execution is still running.

- warn at the end of a run that a bonded job still needs its duty ([2b22902](https://github.com/yohimik/dispat/commit/2b229024777df1b2918697551bd4aeeb4e5c52d1)) (by yohimik, Claude Opus 5.5)
  The economics review (e4, client precondition 6) requires the client's
  duty to run for a day after any challenge on its job, whoever sent it: a
  client whose duty stopped cannot record the seed, appeal or collect. A run
  whose payout a third wallet challenged ended with "Sonic job ended without
  paying this miner's result" and nothing said the duty had to run.

  Closing a mining session now reads every bonded job this signer opened
  that still needs the client duty and warns, per job, what to keep running
  and until when: for an open case the latest deadline it holds (the seed
  deadline a day after the challenge, the reveals and, after a first round,
  the appeal window), for a payout still in its window the window's end. The
  report runs on a bounded context of its own, as the run's may already be
  cancelled. `marketplace duty` already resumed from the journal; the new
  end-to-end test proves it after a stop before the seed block.

- prove the deployment check refuses rogue bonded deployments ([fa2563e](https://github.com/yohimik/dispat/commit/fa2563e6e399170e19acf80f6b5771d8a03d0288)) (by yohimik, Claude Opus 5.5)
  A local-chain test deploys the genuine market in the deploy script's order
  and requires every check to pass, then deploys the reviewer's installer:
  the build's marketplace runtime code whose constructor made a vault with a
  sweep, another escrow, or a proxy for the reputation, plus a jury with
  other code and a marketplace linked to another library. Each fails with the
  check that names the contract, and the sweep takes a staker's deposit from
  the vault the check refused. The rogue contracts import nothing from the
  Solidity package, so the compiled fixtures outlive its next change.

- compare the code of every contract of a bonded deployment ([c9c7b07](https://github.com/yohimik/dispat/commit/c9c7b0790395cd46f556411c900af3c4b534e41e)) (by yohimik, Claude Opus 5.5)
  verify-deployment compared neither the marketplace's nor the vault's code
  and took the jury's pinned hash from the vault under test, so a deployment
  whose constructor created a vault with a sweep passed every check.

  generate.sh now emits the keccak256 of each contract's runtime code with
  its immutable and link ranges zeroed (marketplace, stake vault, jury,
  escrow, reputation, settlement library), the ranges themselves and the
  sources they came from. The verifier masks the code at each address the
  same way and compares it with those hashes, holds each immutable to one
  value and to the deployment's own addresses, compares the vault's pin with
  the build's jury, and names each of its 26 checks. A passed check is
  journaled per build, so an older build's record does not skip new checks.

- count a jury's turnout only once its reveal window has ended ([37603b8](https://github.com/yohimik/dispat/commit/37603b849f005c2fbc063175a0284e6da360da08)) (by yohimik, Claude Opus 5.5)
  The pool check sums the seats and revealed seats of the latest juries and
  refuses below 9/10 voting. A round still in its commit or reveal window
  counted as seated with nobody voting, so while any jury was mid-vote
  every bonded job was refused for turnout: a project's second disputed
  run failed this way in the juror re-execution end-to-end test. Turnout
  now records each round's reveal deadline (read once per round and kept
  in its cursor) and the pool check and the juror position report count only
  rounds past it.

- explain a juror release held back by the jury's reservations ([e8947ec](https://github.com/yohimik/dispat/commit/e8947ecda9fe199917ef04ec6e6e8ead65c96593)) (by yohimik, Claude Opus 5.5)
  Under R5 the vault releases a cut juror bond only above the reservations
  of open bonded jobs, so `miner juror release` failed with an opaque
  estimation error while jobs held the pool's whole lockable bond. It now
  says that the release waits for those reservations and goes once a job
  ends. The real-binary test of a cut bond meets that refusal before
  another juror's bond backs the old job's reservation.

- state the worst case each bonded reserve covers under R5 ([4f262d4](https://github.com/yohimik/dispat/commit/4f262d4f6300266f80522d79a547387351f7e266)) (by yohimik, Claude Opus 5.5)
  R5 changed what a hung appeal and a neutral escalation cost, so the client's
  posting reserve (reward + 16 fees) and the miner's wallet reserve (11 fees
  per open bonded job) were re-derived. Both stay: a client loses at most a
  challenge bond and an appeal bond, now also when the appeal hangs; a miner
  sends one appeal or one challenge per job, never both; a neutral
  escalation's five fees fall on the disclosers' stake locks, capped at the
  lock. The comments now show these cases and a test pins the amounts.

- check the R5 reservation and neutral charge on the real contracts ([630d23e](https://github.com/yohimik/dispat/commit/630d23e5f6836f1b6a3ae386085969e2239cc478)) (by yohimik, Claude Opus 5.5)
  Nobody had run the local-chain bonded test on the R5 contracts. It passes
  unchanged (its jobs end one at a time, so the 88 S pool holds each one's
  reservation) and now also checks what R5 added: a funded job reserves 176
  fees, a second job is refused while the pool holds the first and admitted
  once it ends, the client's capacity read gives the chain's numbers, and a
  neutral escalation charges the disclosers one fee per seated seat while
  NO_INPUTS seats get their locks back. The same neutral case runs on the
  fake chain with the same amounts.

- gate bonded jobs on the juror pool's reserved capacity ([051b823](https://github.com/yohimik/dispat/commit/051b823ec5da3db563d531857031234e86835101)) (by yohimik, Claude Opus 5.5)
  Under R5 every funded bonded job reserves 176 juror fees of the pool until
  it ends, so the client's gate counted seat locks against a frozen bond the
  chain no longer uses alone: a second job was posted and then refused with
  an opaque estimation error, and a sponsor's funding failed the same way.

  The gate now reads what DispatJury.admit measures (bond before the
  creation block outside the client, bond nobody is releasing, reserved())
  and refuses in words: the pool's capacity is exhausted, it must hold 8.8
  times the rewards of all open bonded jobs, and the user can wait, lower
  the reward or post pinned work. A refused `marketplace fund` gets the
  same explanation. An appeal excludes only the tickets that sat in round
  0: the juror loop, `case claim-seat` and the seat draw offer the wallet's
  other tickets instead of skipping the appeal.

- follow the R5 bonded contracts in the fake Sonic chain ([7c46d1c](https://github.com/yohimik/dispat/commit/7c46d1cc6b373f40d6d99e39271ebff76bdf2e17)) (by yohimik, Claude Opus 5.5)
  The fake chain still modelled revision 4: it admitted a bonded job at
  creation against the frozen bond alone, locked whole seats, ruled a hung
  appeal by itself and paid a neutral escalation per revealed seat, so every
  test of the bonded client ran against rules the contracts no longer have.

  Admission is one function, DispatJury.admit at full funding (openJob,
  openJobs counting the batch's earlier jobs, or the escrow funding that
  completes a job): 176 fees of bond before the creation block outside the
  client and of bond nobody is releasing must cover every reservation.
  Finalize, the bonded expire tail, cancel, a withdrawal that leaves the job
  unfunded and settleJurors release it; reserved and reservations are read
  like the contract's views. Claims lock what is free above 1/8 of the seat
  lock and every charge is capped at the seat's lock; only the tickets that
  sat in round 0 are barred from the appeal; an appeal without a strict
  majority leaves the first ruling; seats settle appeal first, by the round
  that has a winner; a neutral escalation charges one fee per seated seat;
  a silence needs every slot committed and marks the committers it charged;
  a juror's bond is released only above the reservations.

  Tests replay BondedR5.t.sol with its amounts (ten cases), including the
  captive-bond rule of rc 50bcd1c1.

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

- report a draw that landed past the horizon as a reschedule ([18ae665](https://github.com/yohimik/dispat/commit/18ae66522cf4e41394bf2ece2518fb3f5287310f)) (by yohimik, Claude Opus 5.5)
  A draw sent while the seed block was drawable but mined past the
  256-block horizon only schedules a new seed block. Every duty loop and
  case next read the round afresh on their next pass and drew again, but
  they reported the late draw as "draw", so the log said the seed was
  recorded when it was not. The step now reads the round after the draw
  and reports "reschedule" when the round was rescheduled.

  A fake-chain control mines blocks between a transaction's estimate and
  its inclusion; a test drives the miner, juror and client duty loops and
  case next through a late draw and shows each draws again until the seed
  is recorded.

- skip the client-score tiers for a project the miner names by key ([30cb9c3](https://github.com/yohimik/dispat/commit/30cb9c329413fadef4c87739a9aa3c89c6c0b931)) (by yohimik, Claude Opus 5.5)
  A miner that lists a project with its URL and signing key has made the
  trust decision itself, so the default client-score tiers no longer apply
  to that project; an explicit minimumProjectReputation still does, and a
  project served without being named keeps the tiers. The pinned miners of
  the end-to-end harness now take a new project's paid jobs with no client
  score setting at all.

  The fake chain reverts a dispute of a missing job with Unauthorized, as
  DispatMarketplace does, and its package comment lists what it still does
  not model.

- reserve juror bond per funded bonded job and price hung rounds ([10c474b](https://github.com/yohimik/dispat/commit/10c474bc8a0c0bc88bbad7dacc58ece0b87a88b2)) (by yohimik, Claude Opus 5.5)
  The creation gate admitted every bonded job against the same frozen bond,
  while a seat lock is exclusive until resolve: decoy escalations without
  inputs locked the honest pool for free and a challenged garbage quorum
  went unjudged and paid (security re-check F1, economics re-check B1).

  DispatJury.admit now reserves 16 seat locks per job once it is fully
  funded (openJob or the escrow's funding hook) and refuses with
  ShallowPool unless the bond before the creation block outside the client
  and the lockable bond both cover every reservation; finalize, expire,
  cancel, a withdrawn funding and settleJurors release it. The vault keeps
  its lockable bond above the reservations when a cut bond is released.

  A claim locks the seat lock or the wallet's free bond above 1/8 of it,
  and a seat loses at most what it locked, so smaller locks elsewhere never
  take a ticket away. A neutral escalation charges its disclosers one fee
  per seated seat. An appeal changes a ruling only by a strict majority for
  a digest; its seats are paid from the lost appeal bond before any
  repayment. Only the tickets that sat in round 0 are barred from the
  appeal. A silence needs every slot committed, and only the committers it
  charged are refunded or may challenge.

  Regressions with the reviewers' pools in test/BondedR5.t.sol (21 tests);
  walks and invariants check the reservation sum; bindings regenerated.

- name a journaled delivery's mode instead of calling it bonded ([53b7ea7](https://github.com/yohimik/dispat/commit/53b7ea70e3e074e553be0eb9c70da9128856d717)) (by yohimik, Claude Opus 5.5)
  The duty sweep now also delivers pinned results a restarted miner
  journaled; its two delivery log lines called every such result bonded.
  They name the journaled result and carry whether its job is bonded.

- keep the pinned fake-chain tests out of the tinygo build ([e16d009](https://github.com/yohimik/dispat/commit/e16d009fd2e81f42ab0db8d05805a652b581ac44)) (by yohimik, Claude Opus 5.5)
  The sonic package's fake-chain tests build without tinygo only, as the
  fake chain does; the pinned ones lacked the constraint, so the tinygo
  vet of the package failed.

- test pinned timeouts and disputes end to end with a shorter grace ([263cf0a](https://github.com/yohimik/dispat/commit/263cf0a794fbab6b61623cd3c2835c899c19d0e3)) (by yohimik, Claude Opus 5.5)
  A pinned run waits two minutes past a miner's deadline for its claim and
  ten minutes for a paid delivery, so no integration test reached the
  timeout or the dispute. A test-only linker variable, graceOverride, can
  shorten both waits the way dutyPaceOverride shortens the duty pauses; the
  release build sets neither, which a unit test pins.

  With a 4 s grace, a silent confirmed miner is timed out on chain for two
  points and the run cancels the job into a refund, and a paid pair that
  cannot deliver is disputed once each, keeps its shares and counts twice
  against the project.

- keep an early pinned proposal for the slot a disagreement opens ([26927cc](https://github.com/yohimik/dispat/commit/26927cc0f4eb7e3e9423d058b30c0c3856ae9c81)) (by yohimik, Claude Opus 5.5)
  The first node marked every proposal it read as seen, also those it read
  in the poll that filled the quorum and never weighed. When the first two
  pinned results then disagreed and the run recorded the disagreement, the
  third miner that had proposed with them was skipped for good, and the
  run failed with "miner admission: context deadline exceeded" while the
  escrow stayed locked until the job expired.

  A proposal now counts as seen once admission weighs it. The pinned
  end-to-end tests cover this case and the ranked trio (0.52, 0.455 and
  0.325 S of 2 S) and three output-less shards whose carried commission
  remainder pays the treasury one more wei than each shard alone.

- deliver a pinned result after a miner restarts before its reveal ([d33f188](https://github.com/yohimik/dispat/commit/d33f188c3ef5455fd4a920c423d1fc065883d5be)) (by yohimik, Claude Opus 5.5)
  A pinned miner kept its sealed outcome only in memory. Restarted between
  its commitment and the payout, it revealed the journaled commitment, the
  contract paid it, and nobody delivered the artifacts: a one-miner job's
  run waited the ten-minute delivery window and then disputed the miner.

  The miner now journals a pinned outcome before it commits, as it already
  did for bonded jobs, and its duty sweep delivers the record once the
  contract paid that digest and removes it when the job ends. A miner that
  delivers in process removes the record itself. The sweep no longer tries
  to escalate an open pinned job.

- let a miner's explicit project floor serve a new project's paid job ([999a6b9](https://github.com/yohimik/dispat/commit/999a6b901993826406b97ed377208f350d0f2912)) (by yohimik, Claude Opus 5.5)
  A miner required a client score of at least 1 for any paid pinned job
  below 10 S, and economics.minimumProjectReputation could only raise that
  tier. A project's score grows only from work some miner was paid for, so
  no miner could take the first paid job of a new project: the first
  end-to-end pinned run against a chain that keeps reputation stopped at
  "client reputation 0 is below the required 1".

  An explicit minimumProjectReputation now replaces the reward tiers, so a
  miner that sets it to 0 serves a new project. The pinned end-to-end
  harness drives dispat run and two pinned miner daemons through a paid
  job: 0.715 S and 0.585 S to the ranked pair, 0.7 S to the treasury, two
  points to each miner and to the project, the delivery installed.

- model pinned jobs, reputation and the escrow carry in the fake chain ([a0d7082](https://github.com/yohimik/dispat/commit/a0d7082ad0cd0e786b64c1315894936a5c3f2b31)) (by yohimik, Claude Opus 5.5)
  The fake Sonic node modelled only what bonded jobs need: reputation reads
  returned zero, and dispute, excuseFailure, recordDisagreement,
  withdrawFunding, openJobs and acceptJobs were missing, as were the
  last-attempt rule of a partition, the refuted-disagreement ranks of pay
  and the escrow's commission remainder carried within a task group.

  Each rule now follows the Solidity it cites, and sonic tests drive the
  real client through it with the amounts of Marketplace.t.sol, Escrow.t.sol
  and Reputation.t.sol. Two existing fake tests opened attempt 0, which the
  contract refuses; they open attempt 1 in their own partitions now.

- journal a bonded job's announcement instead of resending it ([5d94dac](https://github.com/yohimik/dispat/commit/5d94dac6c1c0db2471580d54d891aebc38465814)) (by yohimik, Claude Opus 5.5)
  A miner's duty remembered in memory which disputed jobs it had
  announced to their jury, so every restart sent the announcement of
  every disputed job again, a paid transaction each. The bonded record
  now carries Announced, written after the announcement. The duty also
  forgot neither the jobs it had appealed nor the cases whose tickets it
  had claimed; both are dropped with the job or the case now, so a
  long-running daemon's memory stays bounded by its open jobs and cases.

- assert that a release build paces its duty loops at 30 seconds ([96cccf5](https://github.com/yohimik/dispat/commit/96cccf5595ac794fb7a1827866cc2649053a616b)) (by yohimik, Claude Opus 5.5)
  The test-only linker variable mining.dutyPaceOverride is an unexported
  package variable: only -X sets it, no configuration or environment path
  reads it, and the release build scripts pass no such flag. A test now
  asserts that a build without the flag pauses the duty loops and the
  first node's wait for a final payout 30 s, and that the override only
  shortens: a longer, zero, negative or malformed value changes nothing.

- test a restarted miner's reserve and the unwired vault and jury ([b2ed181](https://github.com/yohimik/dispat/commit/b2ed181e6fefdae48b1e742c947a31b1f601f627)) (by yohimik, Claude Opus 5.5)
  A miner restarted while its first bonded job waits in the challenge
  window still counts that job's appeal bond: the project's next job is
  refused naming 2.2 S for 2 jobs and no task starts. A client of a
  marketplace deployed without its stake vault and jury refuses each
  vault and jury operation by name and sends nothing.

- test the bonded refusals through the real run and daemons ([37bd7d4](https://github.com/yohimik/dispat/commit/37bd7d4bc7179d7836f7e3091e1ece6629ab7bf1)) (by yohimik, Claude Opus 5.5)
  `dispat run` with openMarket refuses, by name and with no job opened, a
  reward below 2 S, a trio below stake multiple 5, a budget below the
  reward and 16 fees, private visibility, a pool below the chain's gate,
  a fair pool below 64 dependable tickets and a failing deployment;
  allowShallowPool opens on 42 tickets while a miner without its own
  allowance refuses. A miner without its appeal reserve, a miner of a
  refused build and a first-round juror asking for an appeal seat are
  refused by name and claim nothing. The fake chain can set a wallet's
  balance (fake_setBalance). Row MNR-15.

- refuse an appeal seat to a first-round juror before signing ([a9baad6](https://github.com/yohimik/dispat/commit/a9baad60b56e6fadc49bd9389b2ff91c7782b5d4)) (by yohimik, Claude Opus 5.5)
  DispatJury bars a juror seated in the first round, and the appellant,
  from the appeal. `miner case claim-seat` sent the claim anyway and
  reported only "Sonic transaction rejected during estimation", and a
  juror daemon spent an estimate on every winning ticket each pass. Both
  now read the first round's seats and the appellant first: the command
  names the rule, and the daemon leaves the appeal to other jurors.

- keep a miner of a refused build from taking bonded jobs ([a6a94c2](https://github.com/yohimik/dispat/commit/a6a94c2bbe66052af492793b189f42942d0c132e)) (by yohimik, Claude Opus 5.5)
  A build that ships bonded mode refused refused every bonded command and
  never opened a bonded job, but its miner daemon still claimed, ran and
  committed stake to another client's bonded job: nothing on the miner's
  admission path read the release switch. Eligible now refuses a bonded
  offer in such a build; pinned work goes on.

- name the 2 S floor when a bonded job's reward is below it ([1316f8d](https://github.com/yohimik/dispat/commit/1316f8d1c678f56514d7b41336af0ec5ece51f25)) (by yohimik, Claude Opus 5.5)
  A bonded job whose per-shard reward was below DispatMarketplace's 2 S
  floor was refused only when its job spec was built, as "Sonic job has
  invalid partition, attempt, duration, reputation or quorum", which
  names everything but the reward. The terms of a run now refuse it
  first and say the reward, the floor and the way out.

- stop escalating a bonded job a miner already sent to the jury ([09d8db7](https://github.com/yohimik/dispat/commit/09d8db7afe6071cff9dbf3e32f80132a88cea4b2)) (by yohimik, Claude Opus 5.5)
  When two miners disagree, the first node escalated the job and waited
  until its own Advance call took a step. A miner's duty escalates the
  same job, often first; the first node then found no step until a seed
  block was drawable and, on a chain without new blocks, held the task
  until the job expired. It now reads the job first and ends the task as
  soon as the job has left the open state, whoever escalated it.

- refund a silenced job's sponsors from the client duty at once ([9be39de](https://github.com/yohimik/dispat/commit/9be39decb41f5d22aa50fe6a1c0e4773176e49bc)) (by yohimik, Claude Opus 5.5)
  The silence rule cancels a bonded job's escrow at once, and the commit
  that introduced the silenced refund says the client duty returns the
  deposit then; `dispat marketplace duty` only advanced a silenced job, so
  the deposit came back after the window, at finalize. The duty now
  refunds a silenced job's deposit on its next pass, and a disputed one
  too, since the silent miner's challenge can turn a silenced job into a
  disputed one before the pass and its escrow stays cancelled. The
  contribution the chain still holds keeps the refund to one; a disputed
  job whose escrow is not cancelled is refused at estimation and skipped
  (sonic.ErrRejectedEstimate names that refusal).

  The help of `marketplace refund` now says it also refunds a silenced
  job at once.

  The fake chain can fail one method for one sender (fake_failFrom), so a
  test can silence one miner. Tests: a silent miner's job refunds the
  sponsors at once and exactly once and pays the discloser at the
  window's end; a silent miner challenges a wrong disclosure from its
  duty and wins, with the sponsors refunded while the case is open. Row
  MNR-12.

- drive bonded runs end to end through the real daemons ([8f9ecc1](https://github.com/yohimik/dispat/commit/8f9ecc1df12ba2cc7374f74b3b447ea8669bbd34)) (by yohimik, Claude Opus 5.5)
  The bonded integration tests drove each step with a command or a fake
  shortcut; nothing ran `dispat run` against miner and juror daemons. A
  new harness starts the fake chain, a project with openMarket and the
  fake docker, two `dispat miner` daemons and juror daemons, all built
  with a test-only linker variable (mining.dutyPaceOverride) that
  shortens the 30-second pauses of the duty loops and of the first node's
  wait for a final payout; it can only shorten a pause.

  The fake chain now mines a transaction whose execution reverts with a
  failed receipt, as a chain does when another sender's transaction
  overtakes it; it used to reject it at sending, which left the sender's
  pending journal blocking every later transaction. It also lists its
  jobs (fake_jobs), so a test can follow the job a real client opened.

  Tests: a run delivers only after the challenge window is finalized;
  a challenge from the client's sample convicts wrong miners through a
  juror daemon, their appeal goes unseated and the duty refunds the
  escrow. Rows MNR-10 and MNR-11.

- serve bonded jobs of a project that has no reputation yet ([9a1a4d3](https://github.com/yohimik/dispat/commit/9a1a4d36346f897c70c0341ade08657e40093b8a)) (by yohimik, Claude Opus 5.5)
  A miner required at least one client reputation point for any paid job
  below 10 S, and a project starts at zero points on chain, so every
  miner with default economics refused every bonded job of a new project
  ("client reputation 0 is below the required 1"). The bonded design makes
  reputation informational: escrow, stake and the jury answer for each
  side. A bonded job now needs only the miner's own explicit
  minimumProjectReputation; pinned jobs keep the reward tiers.

- give a bonded job its disclosure window in the job lifetime ([d776c89](https://github.com/yohimik/dispat/commit/d776c89907dbeb29fdda438e474ffc6b37d09f7d)) (by yohimik, Claude Opus 5.5)
  DispatMarketplace opens a bonded job only when now + timeout + disclosure
  window (15 minutes) + acceptance (1 minute) is before expiresAt, and
  admits a miner only while that holds. The first node set expiresAt to
  the admission and execution of every round plus a 5-minute buffer, so
  every bonded job with an admission under 11 minutes was refused at
  estimation ("Sonic transaction rejected during estimation") and no
  bonded job ever reached a miner. The lifetime of a bonded job now adds
  its disclosure and acceptance windows; pinned jobs keep theirs.

  Found by the first end-to-end run of `dispat run` on the fake chain.

- keep a first node's publication behind its earlier ready frames ([c16d6c7](https://github.com/yohimik/dispat/commit/c16d6c7b7b6295d4240a5350f88634916dcf213b)) (by yohimik, Claude Opus 5.5)
  A compiled run's first node takes its own sign and version frames from
  the first node budget, in the order they became ready, but its
  publications and records from the publish budget. Both then take a slot
  of the same node, and nothing ordered the two: a provider's publication
  that became ready while its consumers' version frames still waited for
  the node's only slot took it first and held it through its hooks. The
  consumers' builds, which those frames release to the other nodes, waited
  for the whole publication.

  b28cd2be made nodes poll every 50 ms while a run starts, so a provider's
  build is now admitted before the consumers are versioned. Since then
  TestExecutionChangedProviderWithholdsDependentPublications and
  TestExecutionRelevantNativeChangeWithholdsPublication fail: assets'
  postPublish waits for a consumer's build that waits for the slot the
  hook holds, and gives up after 30 s with exit 9. Bisect over the 47
  engine commits of 2c7f3f17..c8713cb2: b4469647 passed 14 of 14 runs,
  b28cd2be failed 2 of 4.

  A first node publication or record now waits until every first node
  frame that became ready before it has claimed its slot or ended. The
  wait follows claims, not ends, so it never leaves the node's capacity
  idle. TestFirstNodePublicationWaitsForEarlierReadyFrames fails 8 of 8
  runs without the wait. On this VM the two integration tests passed 8
  and 10 runs with it (rc head: 1 of 7 and 3 of 8 failed).

- test the real bonded contracts through the client on Anvil ([f920a6a](https://github.com/yohimik/dispat/commit/f920a6a46a6ce68adee059fd31962f36e2808962)) (by yohimik, Claude Opus 5.5)
  The local-chain test is the one place the deployed contracts and the Go
  client meet, and it exercised only pinned jobs. It now deploys in the
  order of script/DeployBondedMarket.s.sol (library, jury, marketplace
  from one account, the jury's code matching the vault's pin) and drives
  the bonded market through the client: the deployment check, an 88 S
  juror bond, a job finalized after its window, a challenge convicted by
  five seats (5 S to the challenger, 2.5 S in fees, the 10.725 S lock
  taken), a silenced 10 S job (6 S charge, 10 S refunded at once, 3.575 S
  to the discloser and 1.925 S to the treasury), a seed rescheduled past
  the hash horizon and lapsed after a day, and a juror bond released after
  15 d 6 h. The fake chain agreed with every amount.

  A jury replaced by other code does not answer its wiring reads, and
  verify-deployment then failed with a read error instead of naming the
  check; an unanswered read is now a failed check ("no answer").

- model the R4 bonded contracts in the fake chain ([801704c](https://github.com/yohimik/dispat/commit/801704c21530195d4872cd3552f9b78cec1b0c4f)) (by yohimik, Claude Opus 5.5)
  The fake Sonic chain is the reference the real-binary tests run against,
  and it still followed the bonded contracts before R4: every draw seeded,
  no pool gate, a bond cut took effect at once, every voting seat was paid,
  and the miners' commit, reveal and silence steps were not modelled.

  The fake now follows DispatJury, DispatStake, DispatMarketplace and
  DispatBondedSettlement: seeds reschedule past the hash horizon and lapse
  after a day, the first commit seats the jury, the appeal window is
  absolute and first-round jurors cannot claim appeal seats; the pool gate
  refuses a shallow pool; a cut bond is releasing and stays lockable until
  releaseJurorBond; the seat table, the silent committer's grossed-up
  charge, the held compensation and the challenger's payout match the
  contract tests (a 10 S job: 6.0 S charge, 3.575 S to the discloser,
  1.925 S to the treasury, 0.5 S burned). Claims, confirmations, commits,
  reveals, timeouts, the escrow and the deployment wiring are modelled too.

  The bindings gain the release, total, wiring and code-hash reads, the
  case and job events, and the settlement library's link offsets and code,
  so the client can check a deployment; the client reads the releasing
  bond, releases it, and lists opened cases.

- take a node's share among the task's eligible executors ([3b8e11a](https://github.com/yohimik/dispat/commit/3b8e11a1fdf54918e791f0efa41a09316a15f0b1)) (by yohimik, Claude Opus 5.5)
  A node picked pool[rank*len/count] of its sorted ready window with rank
  and count from the signed membership, which counts the first node even
  when it runs no executor task. With two executors they were ranks 1 and
  2 of 3 and started at a third and two thirds of the pool, so the head,
  the longest chain, was taken last.

  chooseFrontierShare is now the one definition of a node's share: over a
  pool ordered by the longest chain below a task, then tasks this node put
  back fewer times, then task name, the node takes rank*entries/count
  among the entries eligible on the head's executors, ranked in that
  sorted list. Equal pools give every node the same order, and two
  executors of a task never meet on one entry while it has as many
  entries as executors. A late joiner counts at its name's place in a
  list one longer; slots and durations do not enter.

  Measured on the VM (exp/claimorder, chains cell, 2 executors, 10
  interleaved rounds): -2.26 s median paired difference, faster in 10/10.
  The integration test shows the head of a four-task chain among the
  first two claims; with the membership index it was claimed fifth.

- keep bonded juries seatable, lapse-proof and paid by the seat table ([d249a3d](https://github.com/yohimik/dispat/commit/d249a3d8df73fc0baec92e7bee6ccd1aca1dd166)) (by yohimik, Claude Opus 5.5)
  A self-challenge could let three seed blocks lapse and void the jury, a
  pool emptied after a job's creation left its challenge unjudged, honest
  minority jurors were slashed when no digest won, first-round jurors sat
  on their own appeal and a silent second wallet bought a result without
  commission. The contracts now refuse or price each of these.

  - A lapsed or zero seed block only reschedules (counted in
    SeedRescheduled); a round with no seed a day after it opened lapses:
    the paid digest stands and the bond is burned, an escalation ends
    neutral, a lapsed appeal keeps the first ruling and its bond.
  - Deadlines are absolute, so the longest bonded job is 15 d 6 h; a
    juror's bond cut stays lockable for that long (releaseJurorBond).
  - A bonded job needs 16 seat locks of bond outside its client before
    its creation block (DispatJury.admit, ShallowPool).
  - Seats follow one table: without a strict majority only absence pays,
    NO_INPUTS gets its lock back but no fee, and round-0 jurors cannot
    claim appeal seats; the first commit seats the jury.
  - A silent committer pays the disclosers' shares grossed up by their
    commission, which the escrow credits to the treasury; three-miner
    jobs need a stake multiple of 5 so the lock covers it.
  - The stake vault accepts only the jury with the pinned code hash, the
    jury attaches only to its deployer's marketplace, slashAbsent is gone.
  - m2, m5, m8, m10, m11: no fee for a lone committer, only silent
    committers challenge a silenced job, a bonded slot needs stake, inputs
    can be announced while silenced, events for every state.
  - resolve moved into DispatBondedSettlement: the marketplace is 21,818
    B (2,758 spare). Go bindings regenerated; the fake chain drops the
    removed drawsLeft field.

- drive the bonded commands through a loopback chain in integration ([fb3df16](https://github.com/yohimik/dispat/commit/fb3df161206326a99b9881483173bb541d0dc1d5)) (by yohimik, Claude Opus 5.5)
  The integration suite had no chain that keeps state, so no bonded
  command ran end to end through the binary. The harness now builds and
  starts sonictest/fakesonic (stake vault, jury and the bonded branch of
  the marketplace, steered through a fake_ namespace) and can build dispat
  with bonded mode refused through a linker flag.

  New scenarios under MNR-04..06: stake and juror commands, a conviction
  through a seated jury with the bond repaid, an upheld false challenge,
  an escalation and unseated rounds, a juror vote across a restart, the
  frozen pool check, the challenge reserve in the run budget, the client
  duty drawing a case a third wallet opened, the refused build, and
  invalid open-market settings.

- check the juror pool frozen at the job's creation block ([9e82abd](https://github.com/yohimik/dispat/commit/9e82abdf0862ea2e01cc0a1389ad04fdae0cccdd)) (by yohimik, Claude Opus 5.5)
  The jury seats from bond as it stood before the job's creation block,
  but the pool check read the live pool. A cartel could bond one block
  before a job, unbond at once and bond again only to claim: absent from
  the live pool, it passed the check (economics re-check R3-2).

  The check now reads every wallet that ever bonded at the creation
  block (the next block for a job not yet created). Bond is dependable
  only when it was bonded three days before, at creation and still now;
  the rest of the snapshot may be at most a quarter of the dependable
  tickets. 64/32 apply to dependable tickets, no wallet may exceed a
  tenth of them, and allowShallowPool lowers only the 64. The rule that
  4/5 of the bond be usable did nothing once there is no total to
  dilute and is removed. The printed turnout says it counts seats that
  voted among seats seated, not tickets claimed.

  `dispat miner|marketplace pool` takes an optional job ID and prints
  the dependable and other tickets with the frozen and aged blocks.

- put the plan package's doc comments on their declarations ([a2e4fef](https://github.com/yohimik/dispat/commit/a2e4fefe3c6af11c950cf0eac068e412fc178a48)) (by yohimik, Claude Opus 5.5)
  Verification pass 4 (F4-STYLE-1) found the doc comment of IsInvalid on
  IsPickupDeferred. IsChanged, IsReleasing and IsFreshOwnBump still named
  their pre-rename predicates, and inert's comment began with a fragment.
  restoreDeferredPickups said a take-back keeps the graph acyclic; it keeps
  a cycle off the waits taken back, which is what its check reads.
  releaseTagCommits' comment was correct and is unchanged. Comments only.

- state the same-second round-trip gap of the capture reading ([d596984](https://github.com/yohimik/dispat/commit/d596984b9c39a105c2318dad3e9256767031bb83)) (by yohimik, Claude Opus 5.5)
  CaptureSequence's comment claimed that taking a commit's first capture
  reading can only report a change, never miss one. Pass 3 (F3B-READ-1)
  showed one exception. Snapshot commits carry a one-second time, so a tree
  that changes and comes back within one second gets its first commit back.
  A build that read the state on its return is given the earlier reading. A
  foreign write that leaves exactly the content a writer between the two
  readings registered or left is then taken for that writer's.

  The comment now states the gap, what it needs (a round trip within one
  second and a foreign write of those very bytes), and what would close it:
  keying the reading by capture rather than by commit. That would change
  every caller of the clock, so the reading is unchanged.

- tell a publication command's end however its commands end ([5f870bf](https://github.com/yohimik/dispat/commit/5f870bf69c33513e048dcd5a44a963055051d326)) (by yohimik, Claude Opus 5.5)
  stageFrame told the observer that a publication command had ended only
  after the commands returned. A panic in the command sequence left the
  command's window running, and every later capture of the checkout would
  keep that folder as the command's check read it.

  The commands now run in runStageCommands, which defers the end. The rest
  of the frame is unchanged: the choreographer placement and the sequence
  run as before. TestPublicationCommandEndIsToldWhenItsCommandPanics panics
  in the publication command and expects the observer to have been told
  "started" and then "ended". Without the defer, it is told only "started".

- report a failed release of the worktree order's lock file ([102c66d](https://github.com/yohimik/dispat/commit/102c66d8e5f74e301a9828f2ec31d7ba2decd131)) (by yohimik, Claude Opus 5.5)
  The Windows unlock of the worktree order's lock file discarded the errors
  of UnlockFileEx and of Close with `_ =`, and the Unix one discarded the
  error of Close. CONTRIBUTING never ignores a cleanup error. Both now return
  the failures, joined on Windows, and the caller logs them at debug level.
  The lock is dropped with the handle, or with the process at the latest, so
  a failed unlock costs another process a wait at most.

  The order's comment now states the limit pass 3 named (F3B-WT-2): the file
  lock gives a waiting worktree add no preference over the fetches of other
  processes, as the in-process turn does. An add can therefore wait as long as
  other processes keep the shared lock taken without a break. Polling
  LOCK_NB / FAIL_IMMEDIATELY offers no fair queue to build one on.

  TestWorktreeAdmissionUnlockAnswersItsFailure gives a handle back twice and
  expects the second unlock to report an error. The Windows path is vetted and
  built only.

- read live provider updates under the run lock in settleOutcome ([c99991a](https://github.com/yohimik/dispat/commit/c99991ac9093f9f6b814677f1e382f635da43ff3)) (by yohimik, Claude Opus 5.5)
  settleOutcome resolves which provider updates are still live for the
  outcome hook of a package that nothing runs for any more. It read
  r.results without r.mu, while other packages' tasks settle their results
  under it: markPublished writes res.Status. Pass 4 caught the race under
  -race in TestVersionStageRunsUnderItsConfiguredName. The other two callers
  of liveProviderUpdates already hold the lock.

  The read now takes r.mu around that one call (executor.go, the three lines
  around liveProviderUpdates in settleOutcome). Both callers of settleOutcome
  release the lock first.

  TestOutcomeHookReadsProviderResultsUnderTheRunLock settles the provider
  under the lock beside the hook, with nothing else ordering the two. Under
  -race it reports the read in liveProviderUpdates without the lock and
  passes with it. The release unit suite passed 10 runs under -race.

- match a read's excepted folders by binary search ([59f363f](https://github.com/yohimik/dispat/commit/59f363f4097cb1c626db436fa17f771bc5f846cd)) (by yohimik, Claude Opus 5.5)
  To find the writers a read meets, the ahead preparation tested every
  written path against every excepted folder of the read. Under
  `include: [packages]` each of P independent packages reads the include
  with the other P-1 package folders left out, so the pass that counts each
  task's blockers once per run made P x P x P string comparisons under the
  broker's mutex.

  isExcepted now looks up the path and each folder holding it in the sorted
  Except list, one binary search per segment. collectBlockers sorts a read's
  Except when the scope did not, copying it rather than sorting the scope's
  list in place. The pass is now P x P x log P, and it stays under the mutex:
  it reads the broker's task table once per run, and at 2,000 packages it
  takes a fifth of a second.

  BenchmarkExceptedIncludeReads, the pass-4 kernel (each package's own
  folder plus the excepted include), on the shared VM:

    packages   before        after
    1,000      4.03 s/op     36.2 ms/op
    2,000      33.30 s/op    211.7 ms/op

  TestExceptedReadMeetsOnlyTheWritersOutsideItsExceptions covers a nested
  folder, a sibling whose name begins with an excepted one, a holder of the
  read and an Except listed out of order. Skipping the ancestor walk or the
  sort fails it.

- read the index time before copying its bytes ([2b5881f](https://github.com/yohimik/dispat/commit/2b5881f1626551cf63e1f7148fcb0bf705f9e3ac)) (by yohimik, Claude Opus 5.5)
  copyRepositoryIndex copied the index and only then read the time of the
  index file by its path. If git replaced the index in between, the copy got
  the old entries under the new index's time. A racily clean entry then
  looked older than its index, and a same-size rewrite of its file was
  captured with the old blob: the stale-blob condition that the copy keeps the
  time to prevent.

  The time is now read from the open index before its bytes and again after
  them. Git replaces its index by renaming a new file over it, so the open
  file stays the old index, and the copy holds that index's bytes under that
  index's time. A writer that rewrites the file in place between the two
  reads changes its time or size. The copy is then taken again, up to three
  times, before the capture fails.

  TestIndexCopyHoldsOneIndexWithItsTime rewrites the index between the
  reading of its time and its bytes, by a rename and in place. Reading the
  time by path after the copy fails the rename case. Dropping the second
  reading fails the in-place case.

- read every paid miner together before disputing a delivery ([7025d57](https://github.com/yohimik/dispat/commit/7025d578a25ddc1b4d1e29704543e99b3fb57257)) (by yohimik, Claude Opus 5.5)
  The first node read paid miners one after another and disputed the first
  one as soon as its outcome did not arrive, although a second paid miner
  could still deliver. It now polls every paid outcome ref together,
  installs the first delivery whose artifacts hash to the paid digest,
  disputes a wrong delivery, and disputes a silent miner only when its
  whole delivery window passed with no valid delivery. Disputes run in
  their own bounded context, since the window may already be over.

- write consecutive ledger events as one leased transaction ([e966748](https://github.com/yohimik/dispat/commit/e966748e9efd357a2616000a07ddbfb04ad0943d)) (by yohimik, Claude Opus 5.5)
  A hand-off on the first node writes several signed ledger events in a row
  (result accepted, terminal, package settlement, preparation, claim), each
  with its own push, read-back listing and pre-read. persistChain writes such
  events as one transaction: every event stays its own signed commit whose
  ledger parent is the previous event, and one atomic push leases every ref
  the events move on its exact prior OID and advances it to the OID the last
  event leaves. One exact listing decides the outcome: all refs new is
  landed, all prior after a refusal is not landed, anything else is
  unresolved exactly as an unresolved single write. A lost reply keeps the
  transaction pending even when the refs are all prior, because the push may
  still land; its retry pushes the same commits. A pending transaction counts
  as indexed only when its last commit is.

  persistAtomic is now the one-event transaction, so every existing write
  runs through the same code; the claim write is split so a later step can
  put a claim inside a transaction. Nothing writes a chain yet.

- read a run's graph and ledger once when a node joins it ([9b1bedf](https://github.com/yohimik/dispat/commit/9b1bedf2f020bce315809bcd37afa4a785bfbb91)) (by yohimik, Claude Opus 5.5)
  A node joining a run read the ledger branch four times, each a listing
  and a fetch of its own (the initialization check, the task-ledger
  projection, the ledger root and again for the roster), the graph branch
  once more, and the message tree of every task ref with an ls-tree of its
  own. In the 16-task wide cell the join took 85 ms of the 0.36 s before
  the first build on a quiet VM.

  The join now runs under a read step: the graph and ledger branches are
  listed together and fetched together once, and every later read of
  them within the join answers from that read. Only reads run under the
  step; the graph carrier's coherence retry forgets the ledger first so
  it sees the ledger as it is now. The task refs' message trees are read
  through one cat-file --batch before they are verified, with exactly
  what readTree reads (the message folder at any depth), so the checks
  that follow find them cached; anything not a complete message is left
  to readTree.

  BenchmarkJoinVerification (testreport bench, 10x, count 2; rc 5f26a254
  with its own benchmark file):
    16 tasks: round-trips/join 8 -> 4, fetches 4 -> 2, git processes 63 -> 44,
              100-117 -> 38 ms/op
    64 tasks: round-trips/join 9 -> 5, fetches 5 -> 3, git processes 208 -> 141,
              245-271 -> 92-95 ms/op

- write a signed message's objects with one git process ([9ebaeaa](https://github.com/yohimik/dispat/commit/9ebaeaa37691c4a955cfca7bbec0ee7e19908506)) (by yohimik, Claude Opus 5.5)
  Every signed transport message is two blobs, two trees and a commit, and
  each was written by a git process of its own: hash-object twice, mktree
  twice, commit-tree. The first node writes several messages for every
  task of a distributed run, so in the 12-task chain cell it started about
  600 processes for them alone.

  The transport now computes the five objects itself, in the repository's
  own object format (SHA-1 or SHA-256, read once per repository), and
  hands them to one `git unpack-objects --strict` as a pack. Git still
  writes every object, with its own permissions, fsync and temporary-file
  rename, and --strict refuses a carried entry or a parent the store does
  not hold, as mktree and commit-tree did. The ids are the ones those
  commands wrote: a test compares both writes in SHA-1 and SHA-256
  repositories, with git's special tree ordering, executable and symlink
  entries and two parents.

  The message kind stays on the command line as `-c dispat.message=dispat
  transport <kind>`, so the integration suite's Git fault stand-in still
  selects one message: every pattern that named `commit-tree ... dispat
  transport <kind>` now names `dispat transport <kind> unpack-objects`, and
  the preflight and worker cases that failed the first blob, tree or commit
  of a message now fail its one write. Each changed fault test was run and
  its fault fired (held, armed or matched as the test asserts).

  BenchmarkTransportMessageWrite (testreport bench, 50x, count 3):
  git-invocations/message 5 -> 1. Chain cell, compilation, 5 interleaved
  pairs against rc 5f26a254: first-node git processes 2609-2611 -> 2014-2016
  per run, hand-off median 0.167-0.195 -> 0.162-0.164 s.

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

- keep a feed read off the broker lock while a claim is decided ([d06d395](https://github.com/yohimik/dispat/commit/d06d3954717438bacdbd51ea971e2b10a4b90283)) (by yohimik, Claude Opus 5.5)
  The previous commit asked the broker under its mutex, on every feed read,
  whether a preparation was due. A claim decision holds that mutex for a
  whole ledger write, so a node's feed read now waited for other nodes'
  claims; TestExecutionInterpretationTwoPeersRaceOneTaskOneClaimAccepted,
  which holds the first claim decision, saw the second peer never propose.

  A read now takes the mutex only after the events it has not read name a
  task whose end can ready a task the preparer prepares ahead, which the
  graph fixes and the broker keeps outside the mutex; and then only with
  TryLock: a busy broker counts as due, and the read asks again every
  5 ms within its 150 ms hold. Reads after any other event, which are
  nearly all of them in a wide run, are answered as before.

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

- list the ledger once per first-node decision step ([158df56](https://github.com/yohimik/dispat/commit/158df567b9d1d185cf90a2e41ff77b978fa9383c)) (by yohimik, Claude Opus 5.5)
  A claim admission already read the ledger tip once per step. Admitting a
  Result, deciding an attempt, settling a task's package and signing a ready
  task's preparation did not: each read the ledger head and then listed the
  ledger again for its compare-and-swap, so one decision listed the same
  ref two or three times within milliseconds. In the 12-task chain mode
  cell the first node made 35 listings per hand-off.

  Those decisions now run in a ledger read step too. Within a step the tip
  read first, or the tip this process has just pushed and read back,
  stands for the remote tip; a step that sees the local tip move lists
  again, and nothing is kept across steps. The first node is the ledger's
  only writer and every write is a leased atomic push, so a ledger moved by
  anyone else is still refused by the push itself and read back as an
  unresolved outcome.

  Chain cell, compilation, this VM: first-node listings per hand-off
  35 -> 26 (with the one-listing read-back). The preparation step lists
  the ledger twice (before and after its write) instead of three times;
  TestReadyPreparationListsTheLedgerOncePerStep pins it.

- read a ledger write's refs back with one remote listing ([4745ab8](https://github.com/yohimik/dispat/commit/4745ab8418f17fe9033aaf9a0146e728f04c10c4)) (by yohimik, Claude Opus 5.5)
  Every signed ledger write of the first node moves the task ref, the ledger
  and sometimes a slot ref in one atomic push, and then read each of them
  back with an ls-remote of its own before it answered. A claim, a Result,
  a decision, a preparation and a settlement each paid two or three
  listings for one transaction; on a hosted remote each is a round trip on
  the hand-off between two tasks.

  The read-back now lists the refs of the transaction together in one
  exact listing. It settles the push exactly as before: landed when every
  ref is at its new tip, refused when every ref is still at its old one,
  unresolved otherwise, and one listing gives one consistent view of them.

  BenchmarkAcceptClaimRemoteReads (testreport bench, 10x, count 3; rc
  0ff7f06d with the same file):
    remote-listings/claim  4 -> 3
    git-invocations/claim 28 -> 27
  Test transports that fail or count pattern listings see the exact
  listing as one pattern listing per ref, so their faults stay where they
  were.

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

- read a release tag in the repository of the unit it may have shipped ([b446964](https://github.com/yohimik/dispat/commit/b4469647d0f4804780aa9f24ec4664b252bee3f1)) (by yohimik, Claude Opus 5.5)
  Round 14 resolved a polyrepo package's release tags only in the
  repositories its windows cover, so a unit the control repository's
  history carries for the package, and a cancel there, were asked about
  against no tag at all: beta.0 shipped the unit, a later cancel covered
  it, and once beta.1 was cut the plan failed with E195. Each tag is now
  read in the repository of the commit asked about, at the revision its
  checkpoint proves there. An integration test writes the unit and the
  cancel in the control repository; resolving only the package's own
  repository fails it with E195.

- say when a dev-cycle pickup is given up for the run ([fc286f9](https://github.com/yohimik/dispat/commit/fc286f906572a23abc9558dea5ce05bc2060e787)) (by yohimik, Claude Opus 5.5)
  The plan logs one info line per provider version a package gives up to
  avoid a dev-dependency cycle, and the version stage a debug line when it
  writes the pre-run version instead; until now the first word was W197 at
  the package's next release. The autoversion page says so.

- test a cancelled only unit, W171 and the pickup order ([e7371f0](https://github.com/yohimik/dispat/commit/e7371f0aaa88024e32899917527dae4f08001257)) (by yohimik, Claude Opus 5.5)
  Integration tests release beside a package whose only unit was cancelled
  and plan a cancel on a train that keeps what beta.0 shipped with W171. A
  unit test lists one dependent's dev providers in three orders and gets
  the same pickups given up.

- read every release tag of a polyrepo package for a cancel ([8f0169a](https://github.com/yohimik/dispat/commit/8f0169a729ce7d19b389581a36b64c3563000fbd)) (by yohimik, Claude Opus 5.5)
  Across several histories the releases that can have shipped a unit were
  only the stable and published boundaries, so a unit beta.0 shipped and a
  later cancel covered counted as never shipped once beta.1 was cut: the
  cancel retracted published work and the plan failed with E195, where one
  repository continues the train. Every release tag of the package is now
  read in each repository its windows cover, at the revision the release
  carried there, resolved as the boundaries are, so both layouts ask the
  same set. An integration test runs the control layout with a cancel after
  the tag, before it, and a unit landed again.

- read bonded marketplace jobs through regenerated bindings ([97e372b](https://github.com/yohimik/dispat/commit/97e372bdc236126b8fd89ab7dce1cc41e971f539)) (by yohimik, Claude Opus 5.5)
  The marketplace's job spec gained the bonded fields and two job states,
  challengeable and disputed. The bindings are regenerated with the
  abigen v1.16.7 library from the new ABI, and job reads name the new
  states instead of refusing them as unknown. Pinned jobs set the bonded
  fields to zero, so their job IDs and behaviour are unchanged.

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

- bind a runtime-bearing frame only under a protocol that runs it ([0ed4c5b](https://github.com/yohimik/dispat/commit/0ed4c5b466a339918c4df963093187ef1af5d3a9)) (by yohimik, Claude Opus 5.5)
  A node of 1.11.0-rc.13 or earlier decodes an assignment frame without
  rejecting unknown fields, so a frame naming a Docker image would run on
  its host. Today such a node refuses every run first, because each new run
  signs bootstrap protocol 5, which it does not implement; the
  mixed-version test confirms that no task runs on its host. Nothing tied
  runtimes to that protocol, though: binding a resumed run signed with
  protocol 3 or 4, or offering a protocol 2 assignment, could still place
  such a frame on a node of an earlier release.

  Protocol 5 is now also the first protocol whose readers execute runtimes.
  Binding a compiled template, on the first node and on an interpreting
  node, refuses a frame that names an image or a Buildx target unless the
  run's bootstrap protocol is 5 or later, and a protocol 2 offer refuses it
  before any effect and returns its slot. An explicit OS runtime is what an
  earlier reader does anyway and stays allowed.

- bind a miner's failure evidence to the run it reports ([8c745b5](https://github.com/yohimik/dispat/commit/8c745b5aa1df075ad9df77f70a935fb2685a7479)) (by yohimik, Claude Opus 5.5)
  A failure report carried the success digest of a failed result with no
  artifacts: sha256 of the offer, a false flag and nothing else, the same
  constant for every run. Any miner could report it without running, and
  the first node excused every signed failure claim, so leaving a held
  slot was free in the shipped client.

  The evidence is now the hash of the signed offer and the console log
  the miner sealed for the client. The first node excuses a failure only
  when the claim it decrypted carries exactly that hash for the log it
  contains, and the contract's excuse still checks that the hash is the
  one reported on chain; any other claim is left to time out with the
  missed-deadline penalty.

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

- persist a consumer blocked behind a record-blocked provider ([4a38afe](https://github.com/yohimik/dispat/commit/4a38afe179141f104e8e02c84abaadc151447ab0)) (by yohimik, Claude Opus 5.5)
  TestExecutionControlCheckpointFailureKeepsSourceSuccess failed on rc and
  on the pre-merge integration build, not in this VM's environment: it
  passes on remotemain and 5cd90742, and bisecting rc puts the first bad
  commit at 44d6cc6a "fix: skip a consumer blocked before any node claimed
  its build". The provider publishes while the control repository's
  checkpoint fails, so its outcome is record-blocked, and the executor
  skips a consumer whose build no node claimed, carrying that outcome over
  to it (markBlocked). Before 44d6cc6a such a consumer failed, which the
  persisted blocked terminal accepts; since then it is skipped with the
  record-blocked outcome, and PersistBlocked refused that outcome as not
  matching the planned package outcome. The run then stalled and ended
  without a summary, so the test saw no published package.

  PersistBlocked now accepts record-blocked, as it accepts failed, for a
  task blocked by another package; a package blocked by itself still
  cannot carry it. The new unit test fails without the change; the
  integration test passes 3 of 3 (one consumer's build, claimed before the
  provider's record failed, still waits out the test's rendezvous, which
  takes it about 35 s).

- check a configured image with the runtime's own reference rule ([b414295](https://github.com/yohimik/dispat/commit/b414295945c1819b0b2f9ddd11cb8d723d258b8e)) (by yohimik, Claude Opus 5.5)
  The configuration kept a second copy of the Docker image pattern, and no
  test covered its refusal of a registry host that starts with a dash; a
  change to one copy would have let the two layers disagree. The runtime
  and image settings now read the reference through the runtime's single
  IsDockerImageReference, and a configuration test checks valid and
  refused references for both `image` and `build.image`.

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

- mark a restoration's paths written once its checkout has run ([91b546a](https://github.com/yohimik/dispat/commit/91b546a87d4254100e24a8976bae719f6a91bf95)) (by yohimik, Claude Opus 5.5)
  A restoration registered its paths before writing and never marked them
  written, so they counted as written at its end. A check after that end,
  for a build that read a foreign write landing between the restored
  content and the end, then took the restored content for the
  restoration's own: a later revert to it went unreported when no check
  fell between the end and the revert.

  The executor now tells the restoration observer once the folder has
  been restored (FolderRestored, not told when the restoration fails), and
  the check marks every path the restoration registered written then.
  The run guards a restoration from registration to end, so a capture
  between its write and its end does not happen today; the mark keeps the
  record exact whatever runs there.

  Tests: the coordinator marks only unmarked paths and none after the end;
  the check marks on FolderRestored before the end; the executor tells
  FolderRestored between the restore and the end, and not after a failed
  one. Dropping any of the three fails its test.

- keep the index time on a capture's copy of the index ([3fe014b](https://github.com/yohimik/dispat/commit/3fe014bbd98e3ed88ae6657d87cdef2bf3288d90)) (by yohimik, Claude Opus 5.5)
  A capture hashes the working tree through a copy of the repository's
  index, and the copy was stamped with the time it was made. Git trusts an
  entry's cached stat only where the entry is older than its index file;
  an entry as recent as the index is racily clean and its file is hashed
  again. Against a newer copy every such entry looked older, so a file
  rewritten with the same size in the timestamp of the index write was
  captured with its old blob: a version frame's 1.0.0 -> 1.0.1 edit right
  after the run started went missing from every capture, the build ran
  without it, and the check after the next frame withheld the package for
  its own package.json (E227). Reproduced with plain git (copy the index,
  then git add) and in the logs: the captures after the edit returned the
  tree from before it, while the file held 1.0.1. A faster restarted VM put
  the edit into the index's timestamp; slower runs had hidden it.

  The copy now keeps the index's modification time. The new unit test
  fails without it. The three integration tests that failed 3 to 4 runs
  of 6 on the base pass 20 runs of 20 unloaded and 20 of 20 with three
  CPU burners (load up to 7.7).

- build go-mod-tidy and release-test from the repository root ([df3126a](https://github.com/yohimik/dispat/commit/df3126a99b0cce6e1daa72c31cb29fd1537d0c3a)) (by yohimik, Claude Opus 5.5)
  Both Buildx targets named their context and Dockerfile as ../.. from the
  package folder, which holds only for a module two levels down: `dispat
  exec go-mod-tidy --for pkg:tools` failed with "Docker runtime path must
  stay inside the repository root". The callers now start the build at the
  repository root with --in root, the targets name the root's own context
  and Dockerfile, and tidy-export writes go.mod and go.sum under the
  module's path, so the local export lands in the module at any depth.
  Checked with a recording docker for tools, the six pkg modules and
  services/dispat (tidy) and for models, writer and dispat (release-test):
  the root Dockerfile and context, each module's MODULE and cache scope. The
  comment states that a run by hand needs --fallback and --env dispat for
  the cache scope's DISPAT_PACKAGE.

- report a Buildx builder that cannot be created by name ([21b693a](https://github.com/yohimik/dispat/commit/21b693afc8dafb8d0967da62d0c521da22369b5e)) (by yohimik, Claude Opus 5.5)
  When `docker buildx create` failed, the error carried Docker's own exit
  status, so `dispat exec` ended with that status and printed nothing of
  its own, as if the build had exited with it. The failure now names the
  builder and exits 1 like any other runtime error, while Docker's own
  message still reaches the task's error stream.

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

- refuse a Docker registry host that starts with a dash ([9525582](https://github.com/yohimik/dispat/commit/95255821f5e25f47f9d228900455e2aba19cc559)) (by yohimik, Claude Opus 5.5)
  The image patterns of the runtime configuration and of the Docker runtime
  accepted a registry host with a port whose name started with "-", such as
  "-registry:5000/node:24". That reference reached `docker run` and
  `docker buildx imagetools inspect` as an argument Docker could read as an
  option. A registry host must now start with a letter or a digit.

  The runtime tests also cover an output file in the temporary folder whose
  name lacks the dispat-output- prefix, which no test refused before.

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

- show a live reader compares a folder strictly after a lost end ([ef24bee](https://github.com/yohimik/dispat/commit/ef24beed96b30a55e18f44ded4c6f5a54ce5e60e)) (by yohimik, Claude Opus 5.5)
  A frame run in the checkout itself, a package with no declared output
  roots on the first node, reads a running command's folder live, while
  §28.3 now takes a read during a command as the command's revalidation
  capture. That only differs once the command's end was not captured, and
  there the engine already fails closed: such a frame is recorded against
  no capture, so its check reads at no clock reading against the planned
  head, and the window of an uncaptured end takes nothing, so what the
  command left is reported. A unit test pins both answers, and the comment
  on the kept folders says so; no engine change.

- expect a path a writer wrote before the read as the build read it ([9840f7f](https://github.com/yohimik/dispat/commit/9840f7fa68a1d012599dcab5ac7d5635fc29179a)) (by yohimik, Claude Opus 5.5)
  A registered writer's end made its content the only one expected at a
  path for every build that read before the end, also where the writer
  had written the path before the build read it. Checker C's case was
  then missed: a frame writes its version edit, something else writes
  the file, the build reads that, the frame ends, and the version edit is
  put back by somebody else; the check took the edit for the frame's.

  A registration now keeps, per path, the clock reading taken once the
  writer wrote it: the native step marks each file after writing it
  (NativeWriteDone), and a path never marked, every path a restoration
  takes back, is written by the end. At the end, a path written after the
  build read it is expected to hold the registered content alone; a path
  written before is expected as the build read it, the registered content
  no longer, unless that is what the build read. Marking at the write, not
  at the registration, keeps a capture taken between the two from being
  read as having seen the write.

  The timeline is a unit case (reported now; both mutants, the old end
  rule and keeping the registered content, miss it). An integration test
  cannot order it: a build's capture never falls inside a frame's guard.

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

- say why a kept folder is never an input a build did not read ([a448e90](https://github.com/yohimik/dispat/commit/a448e900657b54c39a10e6e0820b624dd6c66ce4)) (by yohimik, Claude Opus 5.5)
  Checker A asked whether a build that runs during another package's
  publication command can be recorded against that command's kept folder
  while its process reads the live tree, with the command's in-progress
  files in it. It cannot: every build recorded against a capture also runs
  on it. A node's task, the first node's own included, materializes the
  snapshot commit as a detached worktree, and a frame isolated on the
  first node is a worktree of the commit its manifest names, so the
  remembered snapshot, a signed result's input identity and reused outputs
  all hold what the build read. Only a frame run in the checkout itself,
  for a package with no declared output roots, reads the live tree, as on
  one machine; it is recorded against no capture, its check compares the
  planned head, and it signs no result and admits no outputs. The comment
  on captureKeepingRunningFolders now says so.

- say when a restored path cannot match its registration ([611d04f](https://github.com/yohimik/dispat/commit/611d04f71622e91931ad75b6c46cb46d6ef515a2)) (by yohimik, Claude Opus 5.5)
  A restoration registers each tracked path it takes back with the index's
  blob, which is what a capture stores for the file the checkout writes
  only where the path's filters give that blob back. For a blob committed
  with CRLF line ends before a text attribute, or ahead of a clean filter,
  a capture stores the blob where git trusts the file's cached stat and
  the filtered bytes where it hashes the file again. In a scratch
  repository the capture after the restoration stored the filtered blob,
  not the registered one. No one registered content matches both, git status
  reports such a path modified whenever it hashes it, which usually makes
  the release refuse the folder first, and git add --renormalize removes
  the case, so the comment of RevertDirContents now says so rather than
  the registration doubling its git calls for a rare repository.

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

- write the first node's own result pack outside the checkout ([9b3119b](https://github.com/yohimik/dispat/commit/9b3119b4f1a2300dc8d486003b62c56b9ed2ecb1)) (by yohimik, Claude Opus 5.5)
  The first node hands the result of a task it ran itself, a version frame
  for example, to its broker as a pack file. It created that file with
  os.CreateTemp in its plumbing folder, which is the root of the checkout
  being released. While the pack was written, every capture of the
  worktree could read it as an untracked file of the repository: with a
  commit.include of "." a package's check found
  "dispat-local-result-NNN" changed and withheld it with E227, and so
  could the check of a package at the repository root; a run killed
  meanwhile left the file in the checkout.

  The pack is now created in the process's temporary folder, where the
  return channel already writes the result packs nodes send. The broker
  reads it through the open file, so where it lies changes nothing else.

  TestExecutionFirstNodeKeepsItsResultPackOutOfTheCheckout holds the git
  command that writes the first such pack and finds it in the checkout
  before this change (2 of 2 runs) and in the temporary folder after it
  (6 of 6). Also ran: the execution unit tests matching
  Local|FirstLocal|ResultPack|Return, and the integration first-local,
  restart, prepared-ahead, publication, overlap, mode and hybrid slices.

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

- unlock the worktree admission file before closing it on windows ([6b2d372](https://github.com/yohimik/dispat/commit/6b2d372bc6801daff43eb11b3581779d7af02e0a)) (by yohimik, Claude Opus 5.5)
  On Windows the admission lock was given back by closing the handle only,
  and Windows may release the lock of a closed handle some time later, so
  another process waiting for a worktree add or a fetch could wait that
  long (pass 3b F3B-WT-2). The byte range is now unlocked with UnlockFileEx
  first; closing still drops it where that fails. Compiled for Windows; the
  cross-process admission test runs only on a Windows machine.

- stage a native write's copy outside the package folder ([dfd3618](https://github.com/yohimik/dispat/commit/dfd361865b1a777c7b59f608936587d881bf9465)) (by yohimik, Claude Opus 5.5)
  The native step ran each manifest writer on a copy in a hidden folder
  beside the manifest, under the manifest's own name, so a process killed
  while it existed left a second package.json inside the package folder
  for later runs and for other tools' workspace globs (pass 3b F3B-NAT-1).
  The copy now lives in a folder of the system's temporary folder, which no
  capture of a checkout reads, and its bytes are written over the manifest
  through a temporary file beside it, the way the writers write their own,
  so the copy no longer has to share the manifest's file system.

- compare a folder strictly once its command's end is not captured ([f706fc9](https://github.com/yohimik/dispat/commit/f706fc90f496597707998617df92500f76b81e7c)) (by yohimik, Claude Opus 5.5)
  When the capture at the end of a publication command failed, its window
  stayed open for the rest of the run, and every later check took a path
  of that folder that differed from the command's check for the command's,
  so a write there after the command ended, by a hook or an overlapping
  command, went unreported (pass 3b F3B-WIN-1), while the warning said the
  check would read such writes as changes. The window now closes with
  nothing left and takes nothing: later checks compare the folder as
  anybody's, the command's own writes included, and the warning and the
  comments say so.

  The new integration case leaves a file nobody may read in the command's
  folder, so the end capture fails, and its postPublish hook writes the
  folder: the consumer is withheld with E227 where it was recorded before.
  It is skipped as root, who reads such a file.

- register a native write as git stores it at its path ([79e76a0](https://github.com/yohimik/dispat/commit/79e76a06d268c533f6fb79ae019d2d52714d1a76)) (by yohimik, Claude Opus 5.5)
  The native step of a version group member's frame registered the bytes
  it writes hashed with git hash-object --stdin, which applies no
  attributes, while every capture stores what git add stores. With a text
  eol=crlf attribute, core.autocrlf or a clean filter the two never match,
  so a member's own version write withheld its sibling with E227 (pass 3b
  F3B-CRLF-1): the CRLF case added to the group frame test fails before
  this change and passes after it. The step now hashes with --path, which
  applies the path's attributes and filters.

  A restoration registers index blobs, which a capture of the restored
  files reproduces: a new gitx test restores a folder of a CRLF checkout
  and compares every registered path with what a capture then reads, an
  untracked file removed as absent included, which no test pinned before.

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

- name the dependency of a stale refusal the claim lookup finds ([06114f4](https://github.com/yohimik/dispat/commit/06114f4a6f7a319831634bd9de22181a757decc3)) (by yohimik, Claude Opus 5.5)
  Found in round 6 while driving two nodes into one task: the receipt lookup
  refuses as stale a proposal bound to a ledger position that a dependency
  event follows, before the decision runs, and AcceptClaim returned that
  refusal with only the generic "claim refused" line (reason stale-epoch).
  The distributed-execution page says the debug log names the dependency that
  made a proposal stale, which held only for the decision's own stale path
  (an unknown position, or a dependency that moved before the CAS).

  AcceptClaim now calls logLookupStaleClaim for a stale refusal from the
  lookup: when debug lines are written it judges the binding again and logs
  the decision's "claim refused as stale: ..." line with dependency,
  boundSequence and headSequence; with debug off it judges nothing. A verdict
  it cannot read leaves the refusal line alone; the answer is unchanged.

  TestClaimBindingLogsTheDependencyOfAStaleRefusalTheLookupFinds requires one
  line each for a lookup-path stale refusal (dependency task, bound = head - 1)
  and a decision-path one (dependency ledger-position). Without the broker
  change it fails with only the second line. Listed under the test plan's bug
  fences. The execution unit package passes (114 s).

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

- skip a consumer blocked before any node claimed its build ([44d6cc6](https://github.com/yohimik/dispat/commit/44d6cc6a2a65968fda0b415ea9934dd56209bf1b)) (by yohimik, Claude Opus 5.5)
  A consumer whose delegated build was placed while its provider was alive,
  and which the shared outcome policy then blocked before any node claimed
  the build, ended failed with "compiled task ... was blocked by <provider>",
  where a release without nodes skips it with W194 at its next admission.
  None of its work ran, and the decision is section 19.3's block.

  The executor now settles such a stop as that block, when its own section
  19.3 evaluation names the same provider: the package is skipped with W194
  and blockedBy, it gets the package.skipped event and webhook, its onSkip
  script instead of onFail, the skipped status in the summary and in
  release.finished, and the signed Blocked terminal carries the skipped
  outcome. Any other stop without a claim still fails the package.

  TestReleaseBlocksAConsumerAlikeWhereverItsBuildIsPlaced releases vectors
  70 and 104 under vector 79's plan on one machine and with the consumer's
  build on a choreographer stopped until the consumer settles, and requires
  the same outcome from both; it and
  TestDelegatedTaskBlockedBeforeAnyClaimSkipsThePackage fail before this
  change. Requirement EXE-88 maps them.

- sign the edges of every package the plan's graph names ([f1fd7ac](https://github.com/yohimik/dispat/commit/f1fd7ac3c6906b5e664c0f3bd3f7f3d6b9decb2a)) (by yohimik, Claude Opus 5.5)
  Section 19.3 decides a block over the whole workspace graph, packages the
  run does not release included. The executor walks the plan's graph, while
  the first node's shared evaluator and the nodes walk the package policies
  signed into the graph root, which came from the plan's releases only. A
  computed plan holds a release for every workspace package, so the two
  agreed there; a plan that names a package only in its edges did not, and
  a consumer blocked through that package was blocked by the executor and
  let through by the evaluator.

  PackagePolicies now also signs, for every package the graph names without
  a release, the part of a policy the graph alone gives: its edges, the
  providers it reaches and their relations. A computed plan's policies are
  unchanged. TestSignedPoliciesDecideThroughAPackageThePlanDoesNotRelease
  fails before this change.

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

- give each repository its own turn between worktree adds and fetches ([0ab92ee](https://github.com/yohimik/dispat/commit/0ab92ee2eeeba9ad1a8c7943a9163159b0b83e9d)) (by yohimik, Claude Opus 5.5)
  Verification measured a slow fetch into one repository holding a worktree
  add into another for 1.70 s, and a fetch into a third behind it for 1.41 s.
  The turn is now one per repository, keyed by its common git folder, so an
  add waits for the fetches into its own repository and nothing else. A
  waiting add still goes before the fetches that arrive after it, and now
  leaves when its context ends.

  An invocation that had to wait says so at trace level with how long, in
  this process or at the lock file, and so does a fetch that runs without
  automatic maintenance because of the pace. The three constants for git's
  fetch are one.

  Tests: an add into one repository and a fetch into a third enter while a
  fetch into another is held; a stopped add leaves and lets the fetch behind
  it run; the invocations that never wait are entered with a bound, so a
  regression fails instead of hanging. Each mutation fails within 2 s.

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

- order worktree adds against fetches across processes ([fc67d08](https://github.com/yohimik/dispat/commit/fc67d08c3a6504e3b5c08f68651ae92eeac74f50)) (by yohimik, Claude Opus 5.5)
  The admission that keeps a fetch from reading a worktree's unfinished HEAD
  held within one process only. Another process can use the same repository
  at the same moment: `dispat preview` adds a history worktree to the
  checkout a distributed run fetches its replies into, and a second command
  started in a busy checkout fetches before the run journal refuses it.

  The turn is now per repository, keyed by its common git folder, which is
  read from the folder rather than asked of git. After the in-process turn a
  fetch takes a shared and a worktree add an exclusive advisory lock on a
  file in that folder, without blocking first and then polling until its
  context ends. The kernel drops the lock with a process that dies, so a
  crash leaves only the empty file; a filesystem without advisory locks
  keeps the in-process order alone.

  A test races 150 fetches against another process adding worktrees; without
  the file lock it fails 3 of 3 runs with the production message. A fetch's
  turn costs 2.2 to 2.4 us with the lock and 1.5 to 1.6 us without, against
  4.0 to 4.3 ms for the fetch itself.

- reject a replayed claim under a reused proposal ID ([0382851](https://github.com/yohimik/dispat/commit/0382851c5d7d3de1c290c277a11375afe3b2e1de)) (by yohimik, Claude Opus 5.5)
  Checker C (round 8, N8): the reader did not test proposal-ID reuse. Checked
  first: the broker answers a proposal under the ID of a claimed or refused
  proposal of its task with other fields without a signature, but replay
  accepted a claim under such an ID when the persistence below the broker
  wrote one (new test, which failed before the change). verifyAcceptedClaimEvent
  now rejects a claim whose proposal ID an earlier claim or refusal event of
  its task binds with another digest, the same per-task scope as the broker's
  check; removing the condition fails the test.

  Checker A (round 8) asked whether the rule's new MUST admit binds an
  orchestrator that lost its lock. The lock-loss test now pins what the engine
  does: after the loss neither a proposal that would be admitted nor one that
  would be refused in writing gets a signed answer, nothing is written, and a
  claim decided before the loss still gets its receipt. Execution unit tests,
  the race slice of the claim tests and the claim, handoff, pickup, recovery,
  restart, claim-race, interpretation and failover integration slices pass with
  a binary built from this tree, the mixed-release claim tests with dispat-base.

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

- add a worktree only while no fetch of the process runs ([044e0ee](https://github.com/yohimik/dispat/commit/044e0ee6a147b54b588988fd5eb190cae19f7e6f)) (by yohimik, Claude Opus 5.5)
  TestExecutionRunSweepUnderRunOnlyOrchestratorStaysLocal failed about once
  in 140 runs, on both builds: the orchestrator's fetch of a task reply
  failed with "fatal: bad object worktrees/checkout/HEAD", the run was
  interrupted and the sweep exited 1. The test was right; the engine raced.
  `git worktree add` writes the new worktree's HEAD as the null object id
  before it points it at the commit, and a fetch's connectivity check walks
  the HEAD of every worktree. A frame isolated on the orchestrator adds its
  worktree to the repository the mailbox fetches into, and a node adds task
  checkouts to the cache its poll fetches into.

  Every git invocation now passes a process-wide admission: a worktree add
  runs while no fetch runs, fetches still run beside each other, and no
  other command waits. Removing or pruning a worktree needs no turn.

  Measured with git alone: 13 of 300 fetches failed beside a loop of adds,
  0 of 400 with the adds ordered. A gitx test races 150 fetches against
  adds; without the admission it fails 5 of 5 runs with the production
  message. The sweep test passed 277 of 277 runs with the fix (load 1.5 to
  5.1); the integration head failed it 2 of 285.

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

- settle a refused claim by its event and check proposal identity on replay ([319a6fc](https://github.com/yohimik/dispat/commit/319a6fc5cdf7886fbcf5576b8f7a41cd50f45e25)) (by yohimik, Claude Opus 5.5)
  Checkers A and C reviewed the round-3 claim rule; each finding was checked
  against the engine with a unit test first.

  A node that restarts with a proposal pending settled it only by a fence:
  under protocol 5 that is a later dependency event, and since round 2 a
  claim refusal is no dependency, so the refusal event that binds the exact
  proposal was read and then ignored, leaving the lease held until the next
  event of the task or node, or run stopping. settlementEvidence now settles
  on that event (regression test; removing the clause fails it).

  A ledger reader accepted a claim of a proposal that an earlier refusal
  event binds, because the refusal is no dependency; the broker never writes
  one, but the persistence below it does when handed one. Replay now rejects
  such a claim. A proposal under the ID of a refused proposal with other
  fields was decided again and could be refused a second time under the same
  ID; it now gets no signed answer, as one under the ID of a claim already
  did. A join refusal is no dependency: it changes no member epoch and the
  engine writes none.

  Pinned as the engine already does it: an admitted proposal delivered again
  after a lost receipt gets its receipt, though its own claim and another
  claim follow its bound position, before and after a restart (a mutation
  that skips receipts in the lookup is killed); a written refusal is answered
  only once its event is on the remote, an unknown push giving no answer, and
  the reply names the remote head. A refused node's own claim still settles
  its lease as admitted. Mutations of each of the four fixes are killed. The
  execution unit tests and the claim, handoff, pickup, recovery, restart,
  interpretation, late-join, hybrid, sweep and run integration slices pass
  with a binary built from this tree, the mixed-release claim tests with
  dispat-base.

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

- let a node propose the ready task with the most work behind it first ([5001c33](https://github.com/yohimik/dispat/commit/5001c33bae545ae1a41b676ad726383eba33d216)) (by yohimik, Claude Opus 5.5)
  A node picks among its ready tasks, prepared ones first, in the order they
  became ready. A repository's publications are recorded in plan order, so
  when several builds of one repository were ready at once the node could
  build the package whose publication comes first last, and every
  publication then waited for it. On the six-package release cell it built
  ui, cli, api while the publications run api, cli, ui.

  The frontier now measures once, from the signed graph, how many tasks the
  longest path from each task to the graph's end holds, and a node takes
  the ready task with the longest path first, prepared tasks still before
  unprepared ones and the node's share of the queue unchanged. The order is
  the node's private selection (§28.3); claims are validated as before.

  TestFrontierSpreadPrefersTheTaskWithMoreWorkBehindIt fails without the
  ordering. BenchmarkFrontierSpreadCollisions is unchanged (0 same-task
  proposals per round with spreading at 2 and 4 nodes).

- read a mode run's probe claim at the run's protocol ([69443ce](https://github.com/yohimik/dispat/commit/69443ce15f64181f0635401bbe6cdd18758594e8)) (by yohimik, Claude Opus 5.5)
  In a distribution-mode run the first node writes a peer's probe claim and
  then its result as two pushes of its own. The preflight waiter rereads the
  probe branch on its own timer, and when it read between the two pushes it
  verified the claim at the legacy protocol, refused the run's own v3 claim
  and logged "result rejected" with reason protocol and E226 before the
  result arrived and preflight passed. The owner's Docker mode cells showed
  it in 10 to 30 percent of runs. The same check accepted a legacy claim in
  a v3 run as the probe's cleanup boundary.

  A claim is now verified at the protocol of the assignment it answers, and
  the probe the waiter reads carries the run's probe protocol. A forged
  claim for another kind of work is refused for what it binds (replay), no
  longer for its protocol.

  Measured on a two-package fixture with two choreographers and every git
  push delayed by 300 ms: main 20 of 20 compilation runs and 3 of 3
  interpretation runs logged the warning, this change 0 of 15 compilation,
  0 of 3 hybrid and 0 of 3 interpretation runs. Without the delay local
  pushes close the window and both showed 0 of 30.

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

- stage an ignored output root beside a kept folder ([843f49c](https://github.com/yohimik/dispat/commit/843f49cf134af013f5d0cbf8cd771c43119d4f2f)) (by yohimik, Claude Opus 5.5)
  A capture that keeps a folder from an earlier snapshot excluded every kept
  path from its git add walk, the package's declared output roots included.
  Those roots are usually ignored, and git add (2.34 here) refuses an
  exclusion that names an ignored path with "The following paths are
  ignored", so the capture failed and the orchestrator ended the run with a
  fatal choreography input binding. It was reached by a check beside a
  running sibling's command when the packages declare build outputs, and is
  reached by every capture beside a publication command once those read the
  command's folder as checked.

  An output root now stays in the walk, which skips it as ignored exactly as
  an ordinary capture does, and its entries are still restored from the
  baseline tree afterwards; only a folder kept unread is excluded.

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

- keep a node's repeated warnings bounded and their causes stable ([75cb80e](https://github.com/yohimik/dispat/commit/75cb80e3191be82b63fd8f8f56ef09a43e450cb7)) (by yohimik, Claude Opus 5.5)
  The held-capacity warning remembered every lease that ever held a long-
  lived node's capacity, one entry per lease for the life of the process.
  It now forgets a lease once a pass finds it no longer held, so the
  entries never outnumber the leases held at once.

  A warning's cause was compared by its whole text, so a cause naming the
  object or attempt it failed on changed on every poll and was logged on
  every poll despite the rate limit. Causes are now compared with object
  ids and numbers left out; other wording is still a new cause, logged at
  once. The entries were already keyed by subject, not by cause text, so
  distinct texts never grew the map.

  With the pruning removed the worker test fails, and with raw texts
  compared the cause test fails (2 of 2 runs each).

- keep the claim rule's refusals final without an admission floor ([aa24d20](https://github.com/yohimik/dispat/commit/aa24d20be049bd79dec17aef9f9897e97a62027a)) (by yohimik, Claude Opus 5.5)
  Two independent checks of the dependency-scoped admission rule found that a
  proposal refused once could be admitted later if its refusal left no ledger
  event. The engine already writes every refusal of a proposal bound to the
  current head that is not stale (capacity, budget, busy, not ready,
  stopping, bindings mismatch): new tests deliver each such proposal again
  after an unrelated event, as a duplicate or a node's retry would, and it
  gets the same refusal and fence every time; a stale refusal stays stale.
  So no claim was admitted after a refusal reply.

  Three things change:
  - A claim refusal event no longer counts as a dependency of the task it
    names. It changes no state, and the refused proposal stays refused by
    its identity (the refused-digest index), so another node's written
    refusal no longer makes a proposal for the same task stale. With the
    task mark it could starve a free node behind a busy one's refusals.
  - The admission floor is removed. The dependency marks are rebuilt by the
    ledger replay every restarted first node makes before it admits a
    claim, so every refusal a previous process derived from them is derived
    again, and written refusals are found by digest; a proposal bound before
    the restart that nothing it depends on followed is judged on the current
    state. Within one run the rule never changes between processes.
  - A pinned-identity refusal that became stale before it could be written
    no longer marks its node as refused for good: the first node now
    records the reason the reply carries, which is what a replay of the
    ledger finds.

  Mutations (claim binding unit tests): a refusal moving the task mark,
  leaving head-bound refusals unwritten, and admitting an unknown position
  are each killed.

- say at debug why a publication took its owner lane alone ([fa66561](https://github.com/yohimik/dispat/commit/fa66561a9a7ecda2a84dd2fd962a6805bf21def2)) (by yohimik, Claude Opus 5.5)
  With overlapping publications on, two publications that both have a
  preparing write never run their commands at once, and nothing in the
  log said which write made a publication take the lane exclusively. Each
  publication now logs, at debug, the mode it enters its owner's lane in
  and the first preparing write that decided it (a reconciliation to the
  providers that published, a beforePublish hook, a native step, admitted
  build outputs to install, a pending space login), or that it writes
  nothing before its revalidation and shares the lane. A run without lanes
  logs nothing new.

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

- let a task end unclaimed once its only node was refused for good ([6974573](https://github.com/yohimik/dispat/commit/69745734d02f41f0a33a8272445c8d457dc789d5)) (by yohimik, Claude Opus 5.5)
  A pinned-identity refusal (bindings-mismatch, E227) is final for that
  node in that run: its inputs are immutable, and the node quarantines the
  run and proposes nothing more (28.3). The first node's no-claim expiry
  still counted that node as admitted and compatible, so a task no other
  node could claim never reached its signed no-claim failure and the run
  waited with no end.

  The first node now remembers, per run, the nodes it refused for that
  reason, from the refusal it persists and from the ledger when a
  restarted first node replays it, and neither the expiry nor the
  admitted-node check counts them as eligible. No other refusal is final:
  a node refused for any other reason keeps the task waiting as before.

  Reproduced in a unit test (one worker peer, its pinned claim refused,
  the admission deadline past): before the change the peer still counted
  as admitted and the expiry refused with "compatible node remains
  admitted"; with the change the no-claim event is signed. With the
  replay of the refusal removed, the restarted first node counts the peer
  again (2 of 2 runs fail). The existing integration hook for a diverged
  peer reaches the plan quarantine, not this refusal, and that run already
  ends (exit 1, 30 s), so no integration reproduction was possible here.

- revalidate overlapping publications against what each command may write ([79f9000](https://github.com/yohimik/dispat/commit/79f9000accc208e2bb5624ba08c6d489da68d383)) (by yohimik, Claude Opus 5.5)
  With execution.overlapPublications on, the check before a shared-entry
  publication captured the whole worktree while sibling commands of the
  repository ran. A sibling in the same version group writing into its own
  folder made that check withhold the publication with E227, and files a
  sibling created and removed there could fail the capture itself. A new
  integration test reproduces the first case deterministically: on the
  integration head docs is withheld for packages/ui/published-by-ui.txt.

  The check now reads the folder of every command already running as the
  capture that package's own check accepted right before its command, so
  changes made there before the command started are still found and what
  the command writes is neither compared nor read. No command starts while
  another check reads, so the list of running commands stays true. The
  folders come from one definition shared with the revalidation after the
  command, which leaves the same folders out.

  The revalidation after a command could also run after a sibling's record
  or postPublish hook (the lane let a waiting record in first, 1 of 500 in
  the verifier's lane test), and then reported that hook's write as E234
  against a command that had already ended. The lane is now handed over in
  a fixed order instead of raced for: a revalidation first, so it reads the
  checkout as the overlapping commands left it, then records, then
  preparations. A revalidating task lets any other waiting revalidation
  read before it records. The handover also makes the record-before-
  preparation test deterministic: with that priority removed it now fails
  20 of 20 runs (it survived 1 of 4 before).

  Mutations, each reverted: executor names no running command (integration
  test fails, E227 on docs); record priority removed (20/20 fail); a
  revalidation queued as a record (10/10); no yield to a waiting
  revalidation (10/10); a command starting during another check (10/10).
  With the setting off nothing changes: no lane, the golden graph and the
  serial tests pass.

- admit a claim at a later head when nothing it depends on changed ([58e9435](https://github.com/yohimik/dispat/commit/58e943528a2a1979014822615f60b093e437c390)) (by yohimik, Claude Opus 5.5)
  In a run signed with bootstrap protocol 5, the first node no longer refuses
  every proposal whose expected ledger epoch is not the current head. A claim
  of task t by node n bound to position e is refused as stale only when e is
  not a position of this run that the process read or wrote since it last
  started (the admission floor), or when an event naming t, a membership event
  naming n, or a run-level event followed e (SPEC 28.3). Per-task, per-node
  and run marks are kept as events are appended or replayed, so the decision
  is O(1) and walks no ledger; they are sized by the graph's tasks and
  admitted nodes and released with the run's persistence.

  Otherwise every current-state check runs as before under the broker lock,
  capacity and budget are charged from the current counters one admission at
  a time, and the ledger compare-and-swap lands on the current head after the
  binding is judged again under the persistence lock. A refusal of such a
  proposal is written to the ledger, because no later movement fences it; a
  receipt lookup answers a stale refusal only when the rule does. Every
  reader (the first node's replay, a node's retained feed, a later
  reconciliation) accepts a claim bound to an earlier position exactly when
  no dependency event lies between, and only under protocol 5; a node that
  restarts with an unsettled proposal releases its lease only on such an
  event. Runs of protocols 3 and 4 keep the earlier rule unchanged. No signed
  claim, reply or refusal bytes change.

  BenchmarkClaimBindingProposals (two peers, one feed position, refresh on
  refusal, 5x): protocol 3 1.5 proposals and 29.5 Git processes per accepted
  claim, protocol 5 1.0 and 27.5.

- sign bootstrap protocol 5 so older readers refuse dependency-scoped runs ([d8722cf](https://github.com/yohimik/dispat/commit/d8722cf5c70b9e5aca4771fa9c2da8547dc52628)) (by yohimik, Claude Opus 5.5)
  A first node that admits a claim bound to an earlier ledger position
  (SPEC 28.3) writes a claim event whose parent is not the position the
  node-signed proposal names. Every earlier release verifies, whenever it
  replays a ledger, that the two are equal: the first node's own sync, a
  choreographer's retained feed when it retires a run, and a later dispat
  that reconciles a run from its checkout. Such a reader would fail late,
  after the run, with "accepted claim differs from signed node, lease or
  complete graph identity".

  Every new run therefore signs bootstrap protocol 5, in all three modes.
  In interpretation it carries protocol 4's pinned input identity as well.
  A release that does not implement protocol 5 reads the bootstrap as
  unreadable before any effect: a choreographer or late joiner never
  answers the preflight, and the orchestrator's E225 refusal now names the
  protocol in every mode ("does not implement coordination protocol 5"); a
  later reconciliation refuses the retained bootstrap. Runs signed with 3
  or 4 keep their own rules. This commit adds only the signal; the
  admission rule that reads it follows separately.

- forget a repository's maintenance pace once its interval has passed ([1c3001f](https://github.com/yohimik/dispat/commit/1c3001f4140f5fd87c7ff337b53a42c71b2a2a4c)) (by yohimik, Claude Opus 5.5)
  The pacer kept one entry per repository folder for the life of the
  process. A node that fetches into one checkout per task, as an
  interpretation node does, would have kept an entry per checkout for as
  long as it ran. An entry whose interval has passed decides nothing, so
  each run that is due now drops them, and the map holds only the
  repositories fetched within the last interval.

- answer the first node's feed reads from the events it read back ([e2986ef](https://github.com/yohimik/dispat/commit/e2986ef23832dabe6b961d0056b850d7129dd987)) (by yohimik, Claude Opus 5.5)
  The first node listed the remote ledger before every feed read: every
  /events page it served, every observer's wait for its task's next event,
  every interval read and every receipt lookup. In a 128-package sweep, 34
  of its 43 ledger listings per task were such reads. ls-remote --heads
  lists every branch of the remote (one per task, plus the outputs and
  pending refs of finished tasks), so each listing grew with the run: 1.0
  ms against one ref, 4.2 ms against 1,087.

  The first node is the ledger's only writer. It appends an event to its
  index only after it has read its own push back from the remote. Between
  its pushes, the replayed index therefore is the remote ledger. Its own
  persistence (IsLedgerWriter, set only where the app builds the first
  node's live persistence) now answers these reads from the index once it
  has replayed the remote. A write still reads the remote tip before its
  compare-and-swap and reads its push back. A push with an unknown outcome,
  a persistence that has not replayed yet, recovery readers and every node
  still list the ledger. The signed events and their order are unchanged
  (SPEC 28.4: the first node writes the one signed event chain; a peer
  verifies what it reads).

  BenchmarkFirstNodeFeedRead (testreport bench, 50x, count 3; the "before"
  column builds the same persistence without the option, which does not
  exist at 62889012): 2.000 -> 0 git invocations per read, 1.8-2.1 ms ->
  0.4-0.6 us per read. 512-package sweep (two one-slot nodes, root budget
  3): ls-remote per completed task 66 -> 36; 2.44 tasks/s after the first
  16, against 1.94 at 17195db1.

- run a repository's automatic maintenance at most once a minute ([bf7d162](https://github.com/yohimik/dispat/commit/bf7d162f0f32eb86dffa381f2b823ec49f9b176f)) (by yohimik, Claude Opus 5.5)
  Every fetch keeps Git's automatic maintenance attached to it, so that a
  long-lived node never leaves an orphaned maintenance process behind. An
  attached gc never writes the gc.log that stops a detached one from
  retrying. The first node's checkout writes objects that it pushes but
  never references itself, so they stay loose until they are two weeks
  old. Once there are more than gc.auto of them, every fetch ran gc, which
  repacked and pruned without lowering the count. In a 512-package sweep,
  the first node ran 127 prunes in 30 s, and a task-ref fetch grew from
  6 ms to 155 ms over the run.

  A repository's fetches in one process now run automatic maintenance on
  the first fetch and then at most once per 60 seconds. The other fetches
  turn it off for that invocation with -c options. Repository
  configuration is not changed, and maintenance stays attached.

  BenchmarkFetchAutomaticMaintenance (testreport bench, 20x, count 3, a
  repository with 3000 unreachable loose objects and gc.auto 100):
  integration 62889012: 1.000 gc runs per fetch, 23.9-28.6 ms per fetch;
  this commit: 0.050 (one per benchmark run), 3.8-4.4 ms per fetch.
  512-package sweep, 150 s window: mean task-ref fetch on the first node
  28 -> 12 ms.

- read a task's large documents under the run's signed manifest bound ([97b2a1c](https://github.com/yohimik/dispat/commit/97b2a1c687f659a1b450124b851afefd7c0b12c4)) (by yohimik, Claude Opus 5.5)
  A distributed sweep of 512 packages built nothing: every proposal was
  answered HTTP 503 "claim reply is unsettled". Each task's prepared carrier
  and assignment carry the task environment, which names every workspace
  package (four DISPAT_WORKSPACE_* entries each), so at 512 packages one
  carrier is 80,400 bytes. The first node writes it under the run's signed
  transfer.maxManifestBytes (8 MiB by default, documented as the bound of
  every coordination document) but read it back for the preparation event,
  claim admission, cancellation, queue decisions, receipt lookups, input
  invalidation and ledger replay under the fixed 64 KiB reply ceiling, and
  refused its own document as oversize.

  These reads now use the larger of the reply ceiling and the
  maxManifestBytes signed into the task's compiled template, the value the
  writer used. Nothing accepted before is refused now. Carrier bytes, the
  graph and every signed identity are unchanged.

  Measured (zero-length tasks, two one-slot nodes, root budget 3, 150 s
  window, compilation): 512 packages 0 -> 265 tasks completed.

- let a waiting record take the owner lane before a preparation ([f1ab00e](https://github.com/yohimik/dispat/commit/f1ab00e3c80e55f5886894b331b757a9221fd1a2)) (by yohimik, Claude Opus 5.5)
  With overlapPublications, a package whose command ended waits for the
  lane exclusively to write its record while a sibling's command still
  runs. A package that prepares its publication (a beforePublish hook or
  output installation) waits for the lane exclusively too, and the lane
  woke both and let whichever came first enter. When the preparation won,
  it downgraded and started its command, so the record waited for a
  command that started after it asked: the documentation's promise that a
  record waiting to be written stops new commands from starting did not
  hold, and the detached wait after a command was extended by later
  commands.

  A waiting record now goes first: a preparation enters only while no
  record waits. The record task, the pending-record path and every write
  after a command take the lane as records. No wait cycle is added: a
  record waits only for commands already running and a holder already
  inside.

  TestOwnerLaneLetsAWaitingRecordGoBeforeTheNextPreparation failed before
  the change (the preparation won in the first of its 40 rounds) and fails
  again with the priority condition removed. The lane and executor unit
  tests pass with -race; the overlap integration tests pass.

- keep the parents of exact commits a coordinating store has read ([8a1faac](https://github.com/yohimik/dispat/commit/8a1faac3a9b6b81a785d2428ba7f434eb16c99e5)) (by yohimik, Claude Opus 5.5)
  Every ancestry check, first-parent replay and fetched-commit check started
  its own `git cat-file --batch` process, and a run walks the same ledger and
  task-ref commits again and again: 763 such starts per 16-task run on the
  first node. A commit's parents are part of its content and its ID is a
  digest of that content, so the parents read once for an exact commit ID
  stay its parents. A mailbox's store now keeps them (gitx
  RememberImmutableObjects, turned on by NewGitMailbox), at most 32768
  commits, emptied when full; a walk starts a batch reader only for the
  first commit it does not hold, and closes it as before. Nothing keyed by a
  ref name or revision expression is kept, so every ledger head read before
  a compare-and-swap, every read-back after a push, every lock-ownership
  check and every task tip read before a refusal stays a fresh read.
  Protocol trees and documents already had their own bounded cache in the
  mailbox, so tree listings are left to it.

  BenchmarkJoinVerification (testreport bench, 10x, count 2), git processes
  per join, previous commit -> this one: 16 tasks 83 -> 63, 64 tasks 276 ->
  208. BenchmarkAcceptClaimRemoteReads (fresh store per claim) 29 -> 28: one
  claim alone re-reads little; the gain is across a run.

  Two one-slot nodes, wide 16 x 250 ms, 5 interleaved traced runs, previous
  commit -> this one, median (range):
    compilation: git processes per task first node 210 (209..211) -> 179
    (179..180), per node 90.3 (90.3..90.4) -> 66.6 (66.5..66.7); hop 291
    (284..298) -> 276 (274..283) ms; wall 5.11 (5.10..5.14) -> 4.97
    (4.96..4.98) s.
    interpretation (1 run each): node 138 -> 102, first node 187 -> 156.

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

- start each node's ready selection at its own share of the queue ([3f45f29](https://github.com/yohimik/dispat/commit/3f45f298ebd40b8832992cfc6afa4220009aa597)) (by yohimik, Claude Opus 5.5)
  Every node of a run builds the same ready queue from the same signed graph
  and feed, so nodes that select at the same moment all propose the head of
  it and all but one lose the race at the first node. A node now starts each
  selection at its own share of the queue: its index in the signed initial
  membership over the membership's size, or a share from a hash of its name
  for a late joiner. The first member keeps the head. A task put back to be
  proposed next after a stale or not-ready refusal keeps the head, so the
  node never walks to another task. Selection looks at most 64 entries past
  its share for a task that is still ready, then falls back to the head.

  Only this node's private order among equally ready tasks changes. SPEC
  28.3: "A peer's private ready-task selection is neither a task-ref
  transition nor a capacity lease", and a choreographer "picks an eligible
  ready task" with no prescribed order. Claims stay exact signed proposals
  the first node validates; readiness stays indexed and incremental.

  BenchmarkFrontierSpreadCollisions (testreport bench, linux/arm64, 20x,
  count 3), same-task proposals per selection round over 64 ready tasks:
  2 nodes 1.000 -> 0, 4 nodes 3.000 -> 0.

  Two one-slot nodes, wide 16 x 250 ms, compilation, 5 interleaved traced
  runs: refusals of a task another node then claimed 7-9 -> 0-2 per run.
  Four one-slot nodes, 4 runs each: 35-43 -> 9-19 per run. Proposals per
  accepted claim do not fall (2.5 -> 2.31 with two nodes, 4.38 -> 4.31 with
  four, ranges overlap): the remaining refusals are the first proposal of
  each task, refused while the first node signs its prepared inputs, and
  refusals of a node's own task as stale because any ledger write between
  its feed read and the first node's check moves the epoch it bound.

- fetch every task ref of a joining node in transport batches ([4e15c9d](https://github.com/yohimik/dispat/commit/4e15c9d511260a35b7a7f4968523c26eca9c66e4)) (by yohimik, Claude Opus 5.5)
  A node joining a run verified each task ref with its own listing and its
  own fetch, two round trips per task on top of the one listing of all task
  refs it had already made. It now fetches the listed task refs in batches
  of the transport limit (32 refs per fetch) and verifies each root from the
  tip the listing returned. Every check stays: the root below each tip is
  this task's exact signed reservation on legal first-parent ancestry from
  the bootstrap, each tip must equal the ledger's, the ref count must match
  and an additional ref fails. A ref only advances by descent, so a listed
  tip is in the fetched history; one that is not fails the join.

  The prototype of this change fetched all refs at once, which the
  transport refuses above 32 refs: a graph of 33 or more tasks could not be
  joined. TestGraphCarrierJoinFetchesEveryTaskRefInTransportBatches joins
  graphs of 3 and 33 tasks and fails both with the per-ref reads and with an
  unbatched fetch.

  BenchmarkJoinVerification (testreport bench, linux/arm64, 4 CPUs,
  -benchtime 10x -count 3; the same test file on integration@9f70ada0):

    tasks  git-processes/join  round-trips/join  fetches/join  ms/join
    16     114 -> 83           39 -> 8           19 -> 4       113-118 -> 70-74
    64     402 -> 276          135 -> 9          67 -> 5       436-492 -> 146-160

  Two one-slot nodes, 5 interleaved traced runs each, median (range), join
  from the run assignment to "choreographer joined run":
  wide 16 x 250 ms: join 191 (141..229) -> 99 (69..126) ms, first task start
  0.94 (0.83..0.95) -> 0.81 (0.77..0.88) s; chain 12 x 100 ms: join 113
  (112..218) -> 63 (61..66) ms, first start 0.81 (0.80..0.91) -> 0.75
  (0.74..0.77) s.

- keep a fetched ref another mailbox of the store still holds ([2dfca96](https://github.com/yohimik/dispat/commit/2dfca96d3ffa0421b9c557fb9e1a5788d6aa02fe)) (by yohimik, Claude Opus 5.5)
  An interpretation first node holds two mailboxes on one repository: its
  coordinator's and the run's own. Each remembered the transport refs it had
  fetched and deleted all of them on close, and dropped them when a poll
  found the branch gone. The run mailbox closes first, so it deleted refs the
  coordinator's mailbox had fetched too and could still read, while that
  mailbox's memo said the branch was already fetched.

  The store's shared state now counts, per fetched ref, the mailboxes that
  hold it; a mailbox gives its holds back on close, on a vanished branch and
  when its store is rebuilt, and a ref is deleted only when no mailbox holds
  it. Deletion stays under the store's one-writer semaphore, as fetching
  does, so a hold and a deletion never interleave. The new test closes the
  run mailbox first: it deleted the shared ref before, now only the ref it
  alone fetched, and the coordinator's close deletes the shared one.

- warn once about a selection failure or held capacity that persists ([aa36ea6](https://github.com/yohimik/dispat/commit/aa36ea661dccdc95565b4674576b9d1db7695dfc)) (by yohimik, Claude Opus 5.5)
  A retryable selection failure that persists (a pinned object that stays
  unreadable, a node-slot journal another process keeps locked) warned on
  every poll, about four lines a second while the node awaits work. The
  held node capacity warning repeated on every selection pass while the
  lease stayed held, and a failure to read the node-slot journal for it was
  dropped without a word.

  Both warnings now go through one small rate limit: the first warning of a
  task (or held lease) is logged, identical repeats are counted, a changed
  cause is logged at once, and a cause that persists is logged again after
  one minute (workerRepeatedWarningInterval), each line carrying
  suppressedRepeats. The journal read failure is logged at debug. No W code
  exists for held or unavailable node capacity (codes.go has W244 only, the
  plan-errors table none for it), so none is added.

  Twelve polls with a persisting pinned-read failure now log one warning per
  task instead of one per poll; twelve passes with a held lease log one.

- bound the event requests a first node holds and join their holders ([f3e06df](https://github.com/yohimik/dispat/commit/f3e06df4ee74b333217d97994bbcd50add6d37fa)) (by yohimik, Claude Opus 5.5)
  A first node held every event request it was sent for up to 900 ms, with
  no bound on how many; a persistence that cannot wake held requests still
  held each one for the whole wait; and the node's goroutine holding a
  request was cancelled, not awaited, when its run retired or the node
  stopped serving.

  The return listener now holds at most 2 requests per node and 64 in all
  (returnEventWaitPerNodeLimit, returnEventWaitTotalLimit). A request over
  either limit, or one to a persistence without a wake, is answered at once
  with the ordinary page, never with an error that would read as lost
  contact. A node whose request comes back with nothing new in less than
  half the wait treats the first node as not holding: it stops asking in a
  loop and polls at its shortest interval, asking again on its next poll.
  Stopping a held request cancels it and waits for its goroutine, both when
  its run retires and when the poll loop ends.

  Each guard has a unit test that fails with it removed: a third request of
  one node held for the full wait, a wake-less persistence held 900 ms, a
  node that kept asking for 5 s, and the retired run's holder still alive.

- cover the first node picker's wake on an appended event ([697d229](https://github.com/yohimik/dispat/commit/697d2292427843689135b0338ac19332c5f05531)) (by yohimik, Claude Opus 5.5)
  Replacing the picker's event wake by a nil channel, which leaves only its
  one-second fallback tick, failed no unit test and no integration test: the
  first node's own hand-off grew from 155-165 ms to 830-870 ms, inside the
  hand-off test's one-second bound.

  The picker's wait is now a small value, compiledLocalWakes, built from the
  broker and run with the selection pass; RunCompiledLocal is unchanged in
  behaviour. The unit test runs it with an hour-long fallback, appends an
  event to the persistence and requires the next pass within 200 ms (5 ms
  measured), and no pass while nothing happens. With the wake wired to a
  nil channel it fails. The hand-off integration test now also bounds the
  first node's own claim at 600 ms; with the mutated binary it fails at
  835 ms, and 12 of 12 loaded runs pass at 172-215 ms.

- read only the run's feed when a held event request wakes a node ([456cf47](https://github.com/yohimik/dispat/commit/456cf479f9c15dbcff5964799906c337bf2b6d2b)) (by yohimik, Claude Opus 5.5)
  Every wake of a held event request ran a full poll tick, so a node that
  awaited work listed its mailbox (the worker and slot patterns, two
  ls-remote) once or twice per signed event of the run, although everything
  such an event can offer it arrives in the run's HTTPS feed. Against a
  hosted remote each listing is a network round trip.

  A held request's wake now reads and applies the run's signed feed and
  selects from it, without listing. The listing keeps the timer's rhythm,
  unchanged when idle and in the 3 s start-up window (a probe for a run is a
  mailbox branch, so the window still lists per tick), and is done at once
  when an event offers an assignment to this node, the one event that names
  a mailbox branch of it. A node whose held request stops answering goes
  back to the shortest interval.

  BenchmarkNodeListingsPerHandoff (30 events 100 ms apart, 3 counts): wake
  per event 2.000 ls-remote/op, feed-only wake 0. Integration cells (fix-b
  before / after, mailbox-pattern listings per node, all ls-remote in
  brackets): distributed six release 48 [131] / 38-40 [91-121], main 38-40
  [119-121]; 16 tasks 54 [201-286] / 36-40 [201-358]; 64 tasks 196-202
  [500-767] / 142-160 [451-750]; idle 30 s 40 / 40. First pickup 16 tasks
  0.824-0.832 / 0.818-0.831 s, 64 tasks 1.23-1.25 / 1.26-1.27 s; hand-off
  155-216 / 158-195 ms. The remaining node ls-remote are task, ledger,
  pending and output reads around a task and its run's end, not listings.

- prove a distributed sweep settles peer claims outside its budget ([81059dc](https://github.com/yohimik/dispat/commit/81059dc2ea2208e5528d5329060c8574974a4c3b)) (by yohimik, Claude Opus 5.5)
  TestExecutionRunSweepBeyondTheRootBudgetDrains no longer failed with the
  budgeted observer window put back (SignedObservers false in run.go): the
  stall it guarded needed peers to drift out of the window through the tail
  requeue of refused claims, and the frontier now proposes those tasks first.

  The new integration test makes the disjoint window deterministic. The
  orchestrator runs a gated a1 and an a2 that weighs the whole root budget
  of 3; two choreographers may claim only z1..z3, which sort after them. The
  peers finish z1 and z2 while a1 runs and claim z3 once it ends, so finished
  peer tasks hold the whole budget before a2 can be claimed. With the window
  of main the observed set is {a1} then {a2} and nothing ever settles the
  peer claims: both modes were killed at the 45 s bound (2/2). With every
  package observed both modes pass in 1.7 to 2.3 s (5/5 each).

  The decision is now one function, newSweepPolicy, which also gates the
  first node's picker, with a unit test that a sweep over a signed graph
  observes every package and a local or legacy sweep keeps the window.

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

- keep the node state lock out of task commands in the TinyGo build ([15b84c7](https://github.com/yohimik/dispat/commit/15b84c7525ef6e41ec845a50a6685f041a5c0698)) (by yohimik, Claude Opus 5.5)
  The node state lock beside worker.lock was opened with a plain os.OpenFile
  and its comment said the file was close-on-exec. That holds for the gc
  build only: TinyGo does not add O_CLOEXEC to an ordinary open, which is why
  fsx.OpenLockFile exists. In the shipped dispat-tiny-linux binary every task
  command a choreographer starts would inherit the locked descriptor, and a
  node restarted after a crash would be refused with E225 for as long as one
  of those commands, or anything it left running, was alive.

  Open the lock through fsx.OpenLockFile, which sets close-on-exec in the
  open itself, and say so in the comment. The new helper-process test owns a
  folder, starts a long-lived command that knows nothing about the lock,
  kills the owner and opens the folder again while the command still runs.
  Clearing FD_CLOEXEC after the open (what TinyGo's os.OpenFile leaves) makes
  it fail with "served by process N already"; under gc the old code passes
  it, so the TinyGo unit-test probe is where it guards the old open.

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

- propose a pinned sweep task's derived frame again after a stale refusal ([1538e14](https://github.com/yohimik/dispat/commit/1538e1406d7be7c00b89494ef69761f2b27682d0)) (by yohimik, Claude Opus 5.5)
  The S0 trace lines put interpretation's per-claim node cost in the ready
  frame's signed feed state read (42 to 58 ms each at 64 tasks: 1 fetch,
  5 ls-remote, 16.5 ls-tree, 31 object readers), and showed 57 to 78 frames
  per node for about 32 claims: every stale-epoch refusal made the node
  derive the same task's frame again.

  A pinned task of a sweep has a frame fully determined by its task,
  attempt, the digest of its signed predecessor finality and the exact
  predecessor result identities (a sweep task becomes ready only after its
  predecessors' package settlement, and its derivation reads nothing else).
  The node now keeps such frames for the run and proposes the kept frame
  after a stale refusal. Nothing is skipped: the frame is checked against the
  selected task before every proposal, the first node still compares its
  own derivation with the proposal's digest, and a release (whose frames can
  read provider outcomes) derives each time as before.

  BenchmarkPinnedProposalAfterStaleRefusal (testreport bench, 50x, count 3,
  same commit, reuse off = previous behaviour): 1.000 -> 0.020 derivations
  per proposal. End to end (64 tasks, 2 one-slot nodes, trace level, one run
  each): ready frames per node 71/71 -> 36/33 with 30/28 reused, feed state
  time per node 3.3 -> 2.4 s. Git processes per task on the nodes and wall
  time did not change beyond the noise of this VM (322 against 325 per task
  at 64 tasks; walls overlap), because the events a node reads are read once
  either way; the reads saved are one ledger listing and fetch per reuse.

- fetch the ledger tip a node reads when it opens a run's feed ([b080fd3](https://github.com/yohimik/dispat/commit/b080fd330636d43eaf4c5f00742b7f05b3016b9d)) (by yohimik, Claude Opus 5.5)
  ReadRetainedChoreographyIdentity verified the graph's task refs, which
  fetches the ledger as it was then, and afterwards listed the ledger tip
  again and walked its first-parent history without fetching it. In a busy
  run the first node appends events while a node verifies a wide graph
  (64 task refs take about half a second here), so the listed tip was often
  newer than the fetched history: the node failed to open the run with "the
  object store does not hold the object", re-planned on the next poll and
  failed again, and never claimed anything. Seen as one idle node in 1 of 3
  interpretation runs of 64 tasks on the integration base and 5 of 6 after
  claims got faster; reproduced from the node's GIT_TRACE2 log (ls-remote of
  the ledger, then cat-file of the new tip, no fetch in between).

  The tip that is read is now fetched before its history is walked.
  TestRetainedFeedOpensWhileTheLedgerAdvances appends a ledger event just
  before that listing and fails without the fetch with the same error.

- plan a run once on a node whose plan differs from the signed graph ([54f9fae](https://github.com/yohimik/dispat/commit/54f9faee29bf8d87e0454c58df3973b219fa2581)) (by yohimik, Claude Opus 5.5)
  A node opening an interpretation run whose own plan of the pinned
  envelope did not reproduce the signed graph (plan digest, semantic graph
  digest, task policy, coverage, retry policy) returned the error; the tick
  logged it, and the next poll read the same notice, materialized the
  pinned inputs and planned them again, every poll until the run ended.
  The inputs are immutable, so the answer can never change.

  Such a mismatch is now handled like the selection-time mismatch: the
  planning errors are typed (execution.NewInterpretedMismatch), the node
  logs one error (code E225, run, signed graph digest, signed and derived
  semantic digests; the plan and graph errors name both digests), remembers
  the run and skips its notice on later polls, and forgets it once the
  notice is gone. The node never joins or claims in that run and holds
  nothing in it, so nothing of it has to retire here. Transient opening
  failures are still returned and retried.

  Measured with a peer whose planner reset is answered without running
  (integration test): before, the peer logged "peer sweep plan differs from
  the signed run" three times within one second, one materialization per
  poll; after, one error and one materialization per run.

- derive interpretation input identity from the pinned snapshots ([829488e](https://github.com/yohimik/dispat/commit/829488ea08cd200c55f99d00f7b359360c8db250)) (by yohimik, Claude Opus 5.5)
  In interpretation every task's first proposal made the first node capture
  its checkout, write a prepared carrier, sign a FrameReady event and refuse
  the claim as not ready; the node then proposed again. When the graph has
  no native writer, nodes now derive each task's source identity from the
  signed bootstrap's pinned snapshots of its input closure, and the first
  node signs no preparation event: one proposal per task, which carries the
  digest of the complete bindings the node derived (frameBindingsDigest).
  The first node derives its own from the same signed inputs and refuses a
  differing digest with an exact signed refusal (bindings-mismatch) before
  any claim is persisted, reporting E227 once; the refused node reports E227
  and stops selecting in that run (the inputs are immutable).

  Safety premise, verified in this tree before the change:
  - The pinned snapshot is the capture the planner read:
    capturePinnedRunSources (app/execution_pinned_sources.go) captures with
    the declared output roots held at their pre-run baseline, and run.go /
    release.go refuse the run unless it equals the pre-planning capture.
  - Coordinator.Start seeds its snapshots from PinnedSources (build.go), and
    snapshots.capture reuses the pinned commit whenever the working tree is
    unchanged (snapshot.go reuse), with every declared output root excluded
    (baseline.roots). So a later prepared capture differs from the pinned
    snapshot only if something wrote the first node's checkout outside the
    declared roots, or a preparing stage refreshed a package's own roots
    (refreshPackageRoots, which only first-only preparation writes).
  - In a choreographed run nothing in dispat writes that checkout except
    first-only and local-authority tasks (the "native writers"): the first
    node's own picker runs assignments in private task folders like a peer
    (worker_compiled_local.go), and a sweep's outputs are only merged when
    the sweep ends (sweep.go admitSweepOutputs). Release build outputs land
    under declared roots, which captures exclude.
  - Dependent outputs (SPEC 28.5) and sweeps with runOutputs: a consumer's
    predecessor results are not in the snapshot. They are bound separately,
    as PredecessorResultOIDs, Inputs (verified output manifests and result
    OIDs) and Exports (verified carried exports), by the same resolvers on
    both sides, and the full-bindings digest covers every one of them.
  - Rule: interpretation, bootstrap protocol 4, and no non-virtual
    ExecutorOwned task in the fixed graph. Every release with a version,
    sign, lock-sync, beforeAll, observing or publish task keeps today's
    prepared path. A user edit outside the roots during a run is no longer
    carried to a pinned task; it builds the bytes the plan read.
  - TestPinnedBindingsEqualPreparedBindingsWhenCheckoutUnchanged shows the
    equality on a checkout with an uncommitted edit and an installed output.

  Protocol gate: interpretation runs sign bootstrap protocol 4; compilation
  and hybrid keep 3 (golden carrier and digest unchanged), and message
  headers stay 3 everywhere. Protocol 4 is accepted only with
  interpretation. An older choreographer reads the bootstrap as unreadable
  and never answers; the first node's E225 preflight refusal names the node
  and protocol 4 (checked by hand against main@5cd90742 as the node). A run
  is read with the protocol its retained bootstrap signs (DistributionPolicy
  from the bootstrap at peers, reconciliation and the local picker), so an
  older run keeps prepared inputs; an older orchestrator with this node runs
  interpretation on the prepared path (checked by hand).

  Measured (16 zero-length tasks, 2 one-slot nodes, one run each, same VM):
  FrameReady events 16 -> 0, proposals per accepted claim 3.4 -> 1.75.

- trace each step of a node's ready frame and of claim binding ([6f5270e](https://github.com/yohimik/dispat/commit/6f5270efc1acab8f7c7ffabfe4e437e1af181233)) (by yohimik, Claude Opus 5.5)
  Interpretation costs more per claim than compilation, and nothing in a run
  log said where. Each step of a node's ready-frame preparation (signed feed
  state read, stage request, prepared carrier read, snapshot-parent checks,
  binding import, template bind, and the whole frame) and of the first
  node's claim binding resolution (feed state read, carrier read, input
  capture, carrier write, and the whole resolution) is now one trace line
  with run, task, step and took, as CONTRIBUTING's trace level asks.

  Split measured with this build at trace level (2 one-slot nodes,
  zero-length tasks, budget = task count):
  - 64 tasks, interpretation, per node: 57 to 78 ready frames, 43 to 58 ms
    each; the signed feed state read is 98 % of it (42 to 58 ms), the
    carrier read 0.5 ms, the snapshot parents 0.4 ms, the binding import
    under 0.01 ms. One feed state read costs 1 fetch, 5 ls-remote, 16.5
    ls-tree and 31 object readers on average.
  - First node, per proposal: binding resolution 7.8 ms (feed state 4.6 ms,
    capture 2.8 ms, carrier write 2.8 ms on the first proposal of a task).

- let one store's mailboxes fetch into it one at a time ([693d35a](https://github.com/yohimik/dispat/commit/693d35ad35d1edafd4fe6772b8b3dbd6863135aa)) (by yohimik, Claude Opus 5.5)
  An interpretation first node holds two mailboxes on the repository it
  releases: the coordinator's and the one its own interpretation run opens.
  Each had its own transport-ref semaphore, so both could fetch the same
  moving task branch at once. Git then refused the second ref update
  ("cannot lock ref ... is at X but expected Y"), the first-only task's
  finality could not be persisted and the release stalled.

  The semaphore now belongs to the store (one per absolute directory in the
  process), so every mailbox of one repository orders its fetches and
  deletions of refs/dispat-transport/. Mailboxes of different stores, such
  as a choreographer's private cache, are not affected.

  Found by the new vector 8 test in interpretation (assets once on one
  choreographer, ui and docs on two others from its bytes, app from both):
  2 of 9 runs failed before, 25 of 25 pass after. The same helper now
  drives the compiled test, and hybrid passes 6 of 6.

- let a consumer version and build while its provider publishes ([0828031](https://github.com/yohimik/dispat/commit/0828031d311f249ab818322e67c4b679fb6ce749)) (by yohimik, Claude Opus 5.5)
  Since the configured-stage engine, a version frame that picks up a changed
  provider's version waited for that provider's record. Every autoVersion or
  version-script consumer therefore ran with the `publish` relation in
  duration, although `isBuildWaitingPublish: false` and `{build: build}` are
  documented, in 1.10 and today, as "version and build after the provider's
  build". The frame now reads the provider's planned version before its
  record exactly where SPEC 19.2a allows it: the provider's relation is not
  `publish`, and either it is blocking for this consumer or the consumer has
  no cause of its own outside what the provider owes it. A provider that then
  fails, is skipped or has an incomplete record blocks the consumer with
  W194 before its publish, so nothing built over the planned version ships
  and nothing is rebuilt. A consumer with a cause of its own, and every
  `publish` relation, keeps the wait.

  The decision is one predicate, pickupSpeculation, used by the one graph
  compiler, so local runs, preflight compilation and interpreting peers
  derive the same graph. Only edges change, and only for a plan with a
  speculative pair, whose graph digest therefore changes: a peer on the
  previous binary, or this binary retiring a sealed run the previous binary
  started, refuses the mismatch rather than running a different graph.
  The publication and outcome edges that order the provider's record before
  the consumer's are untouched. The W194 reason of a blocked speculative
  consumer now says that it had already versioned or built over the
  provider's planned version, and the version frame logs at debug whether it
  started before the provider's record or waited for it, and why.

  A consumer whose provider's publish step is misdeclared as `build` while
  its preparation resolves the provider from a registry now fails where the
  wait used to hide it; the remedy is `{build: publish}` on the provider.

  Tests: speculation_test.go covers the predicate, the graph and the run
  order, the provider's publish and record failures, a failing sibling,
  cancellation and the `publish` relation; speculative_release_test.go drives
  the binary through the success order (locally and with the consumer's
  build on a choreographer), a failed beforePublish in release-commit and
  tag-only modes with the retry converging, a refused record, an uncertain
  publication (E228, lock retained, build process stopped), a version group,
  a hold and a selection, an own-cause consumer and the `publish` relation.
  Two unit tests that pinned the old wait were changed:
  TestRunVersionPickupWaitsForProviderRecordWithoutBuildWaitPublish now
  lives on as TestRunVersionPickupSpeculatesWhenProviderFailureBlocksConsumer
  with an own-cause twin, and TestRunVersionWaitsForProviderOutcomeBeforePickup
  became TestRunSpeculativeVersionFrameNeverPublishesPastAFailedProvider.

- list the ledger once per claim admission step ([3d59532](https://github.com/yohimik/dispat/commit/3d5953225eee9905e5c5d2fcf4623772053b0f32)) (by yohimik, Claude Opus 5.5)
  One claim admission on the first node listed the canonical ledger branch
  four times within milliseconds, once for each check that synchronized the
  ledger before reading it. Against a file remote that is a millisecond each;
  against a hosted remote each listing is a network round trip, and the
  coordinator of a 16-task run made over a thousand of them.

  AcceptClaim now opens a ledger read step on its context. Inside the step
  the first listing, or the tip this process has just pushed and read back,
  stands for the remote ledger tip; nothing is kept across steps, and a read
  outside a step always lists. The read-back after a ledger CAS push is not
  coalesced, and the release-lock ownership check that precedes every new
  assignment reads other refs and is not touched.

  BenchmarkAcceptClaimRemoteReads, 10x, count 3: main@5cd90742 31
  git-invocations/claim and 4 ledger-listings/claim; this revision 29 and 2.

- retry a refused claim's task at once instead of walking the frontier ([4560a37](https://github.com/yohimik/dispat/commit/4560a37e223cdae62909e7f9072a86c6c1d91f14)) (by yohimik, Claude Opus 5.5)
  With the event wake in place the frontier walk came back in a faster form.
  Every task's first proposal makes the first node sign its prepared inputs,
  which moves the ledger, so the proposal is refused as stale; and two nodes
  proposing together fence each other's epochs. After a stale refusal the
  node requeued the task at the tail and proposed the next unprepared one,
  and after a not-ready refusal it went on selecting in the same pass. A
  node sent 17 to 19 refused proposals, one per task, before its first claim.

  A stale-epoch refusal now requeues its task as the next candidate, and a
  not-ready refusal triggers the same one immediate feed refresh and
  selection pass a stale refusal already had, so the node proposes the
  refused task again from the refreshed cursor once the signed preparation
  is applied. The refusal is logged at debug with its reason. Only local
  selection order changes; claims remain exact signed proposals.

  TestExecutionFirstPickupDoesNotWalkTheFrontier, 16 zero-length tasks on two
  one-slot workers: first task start 0.78-0.80 s after the sweep, 1-5 claim
  proposals before a node's first claim (17-19 before), 51-60 proposals for
  16 tasks.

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

- propose a task again first once its prepared inputs are signed ([26354e9](https://github.com/yohimik/dispat/commit/26354e9cbf5bd1bb6da1898477158c33297bfc54)) (by yohimik, Claude Opus 5.5)
  The first proposal of every task makes the first node capture its inputs,
  sign a FrameReady with the prepared snapshot and refuse the claim as not
  ready. The node then put the task back at the tail of its ready queue, so
  it proposed the next unprepared task on its next poll and walked its whole
  frontier, one refused proposal per poll cycle, before its first claim. The
  first pickup was bimodal: on main@5cd90742 with 16 zero-length tasks on two
  one-slot nodes it came at 1.55-1.58 s or 4.09-4.28 s (5 runs).

  The task now becomes the next selection candidate when its own NotReady
  refusal and its FrameReady have both been applied, so the next proposal is
  the same task, now claimable. Only the local selection order changes: the
  claim is still the exact signed proposal the first node validates, the
  prepared snapshot a peer reads is still the one the signed preparation
  event names (SPEC 28.3), and nothing is rescanned.

  Same fixture, this revision: first pickup 0.79-1.43 s (5 runs), polls
  before the first claim 2 per node instead of 9, window 4.02-4.39 s instead
  of 5.48-7.18 s.

- remove a release's receipts with one listing and at most one push ([deef723](https://github.com/yohimik/dispat/commit/deef7237bdb751458ba5468cc4da470bf1ccf168)) (by yohimik, Claude Opus 5.5)
  After a release-commit run pushed its branch and tags, the cleanup removed
  every receipt with a leased push and, when the push did not apply, an
  ls-remote of its own: O(P) round trips at the end of every release. In the
  common case all of them were for nothing, because the atomic release push
  already deletes the receipts together with the tags it records.

  Receipt cleanup now lists the receipts the remote still carries in one
  ls-remote, deletes those with one atomic push under a lease on each object,
  and removes the local copies in one update-ref transaction. Receipts still
  go only after their tags are on the remote, and a refused atomic push
  removed nothing, so the receipts are then removed one at a time exactly as
  before, and a failure there still only warns.

  TestWideReleaseRemovesItsReceiptsWithOnePush, six packages: main@5cd90742
  makes 7 receipt-deletion pushes, this revision 1 (the release push itself).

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

- keep polling at the shortest interval while a run can offer work ([452c1bd](https://github.com/yohimik/dispat/commit/452c1bd1c055045af2dec0652903abc43d689bc2)) (by yohimik, Claude Opus 5.5)
  A choreographer backed off from 250 ms to 5 s whenever a poll answered
  nothing. Its first poll usually comes before the run's probe exists, so the
  second wait was already 500 ms, and a node waiting for a predecessor that
  another node was building could pick the ready task up seconds late.

  The poll rhythm is now one small policy with an injected clock. A node
  keeps the shortest interval for a three second startup window and while it
  holds an admitted, unsealed run that still has an unfinished task it is
  eligible for and a free slot to take it. The frontier keeps that count as
  tasks reach logical finality and recounts only when this node's signed
  policy changes, so readiness stays incremental. A run whose feed the last
  poll could not read does not count, and an idle node backs off exactly as
  before: one ls-remote per five seconds.

- wake the first node's picker on the event that readies a task ([af4d0a4](https://github.com/yohimik/dispat/commit/af4d0a46bd996bbaab0532ef049d307a16e88bcb)) (by yohimik, Claude Opus 5.5)
  The first node's own compiled picker ran on a fixed 250 ms ticker, although
  its broker lives in the same process. A task that became ready right after
  a tick waited for the next one, and every idle tick repeated the settle,
  withdrawal, feed and selection pass.

  The persistence now closes a channel when a signed event becomes durable,
  at the same point it wakes per-task waiters, and the broker exposes it. The
  picker waits on that channel and on its own tasks ending, and keeps a one
  second ticker only as the fallback for an unknown claim reply. The feed is
  read the same way as before, from its cursor; nothing scans the graph.

  The coordinator's task-ref watcher needs no wake: AttachChoreography stops
  it before the first frame of a choreographed run.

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

- observe every package of a distributed sweep so held claims settle ([486d918](https://github.com/yohimik/dispat/commit/486d9187121c419f296f22849eae619f7c1965a0)) (by yohimik, Claude Opus 5.5)
  A distributed `dispat run` with more ready packages than the root
  `concurrency` budget could stop for good. The sweep driver started at most
  `concurrency` package observers, and the first node signs a peer task's
  terminal decision only inside that package's observer. Peers claim any
  ready task from the signed graph, and a stale-epoch refusal puts the task
  at the tail of the peer's ready queue, so peers drift past the observed
  packages. Once every peer slot held a finished task outside the observed
  set, the observed tasks had nowhere to run and nothing was logged: 1 of 6
  runs at 16 packages and every run at 64 packages (budget 3, two peers with
  one slot) sat idle until killed; one run was left for 150 s.

  The broker already charges the root budget, package weights and node
  capacity from accepted claim to terminal (SPEC 28.2), so the driver's
  window counted the same budget a second time, on observers that run
  nothing. A compiled, interpreted or hybrid sweep now observes every package
  with one unit each, bounded by the graph, as the release executor already
  does for its signed-graph observers. Root `concurrency` keeps its meaning:
  how many tasks run at once. Readiness, package settlement and admission
  are unchanged; a sweep without a signed graph keeps the budgeted window.

  Signing the terminal at result admission was not chosen because it moves
  the first node's decision out of the admitting observer and its export
  validation; refusing claims outside the window would need the window in
  the protocol and would idle peers next to ready work.

  Observing every package made each observer restart its ledger read on
  every capacity wake (one ls-remote per observer per release): 10175
  ls-remote at 64 packages. The observer now keeps its read across wakes;
  the same run takes 3874, and the 64-package hybrid sweep is as fast as an
  unhung baseline run (26.9 s against 26.9 s).

  A node logs why a claim was refused at debug level, and an observer says
  once which capacity keeps its ready task unclaimed.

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

- say which mode a choreographer refused, on both sides ([05fb358](https://github.com/yohimik/dispat/commit/05fb3583f5f20c258fb8bb9ecf3a129eec2c55c8)) (by yohimik, Claude Opus 5.5)
  A choreographer that does not implement a run's distribution mode already
  refuses the run before any effect: the signed bootstrap carries the mode
  and its reader rejects an unknown one, for the preflight probe and for the
  slot notice alike. The refusal was reported as an unreadable message, and
  the first node only saw a preflight that timed out, so neither side said
  that the mode was the reason.

  The bootstrap reader now refuses an unimplemented mode with its own reason
  and the mode. The choreographer reports it once at error, with E225, as
  "choreographer <node> (dispat <version>) does not implement distribution
  mode <mode>", and treats the run as refused instead of as a failed poll.
  When a probe times out, the first node's E225 preflight refusal names the
  run's mode and quotes the same sentence, with the version unknown because a
  refusing node never answers.

  No mode list was added to the probe report. The return channel decodes
  every signed document strictly (strictJSON rejects unknown fields), so a new
  report field would make every older first node refuse a newer choreographer
  in every mode, not only the unsupported one. An older choreographer that
  reports nothing is therefore neither assumed to be compilation-only nor
  trusted with any mode: it is unknown, and the signed bootstrap mode check,
  which every released choreographer applies before effects, is the refusal.
  Every mode this binary names it also implements, so the refusal path is
  tested with a doctored bootstrap in unit tests; the existing harness cannot
  start an older binary that lacks a mode, so there is no integration test.

- name the distribution mode and the mode decisions in the run log ([1e12a31](https://github.com/yohimik/dispat/commit/1e12a31ba717bea8d6500017e6ac4870ac331132)) (by yohimik, Claude Opus 5.5)
  No log line, summary field or metric named the distribution mode a run
  executed in, and the broker, frontier and pickup code that decides claims
  logged nothing. A reader of a CI log could not tell compilation, hybrid and
  interpretation runs apart or follow why a task waited.

  The mode is now on `plan fixed`, on the new info line "distributed run
  started" (run, mode, nodes, late-join links, total attempts), on the
  distributed execution summary and the metrics line, and on a new info line
  "choreographer joined run" that a choreographer writes for each run it
  serves. In hybrid every task outcome names its segment. The first node
  reports "task graph initialized" (tasks, refs, time) and, in hybrid, the
  partition at debug. Every interpretation node reports "plan independently
  derived" with the digests, task count, time and whether it materialized a
  checkout. Claims proposed, accepted and refused (with the reason), the
  first-only effect decision in hybrid and each packed result (files, bytes,
  time) are debug lines; a stale refusal that forces a refresh and a pickup
  whose contact was lost are warnings; a no-claim expiry is an error. A
  derived graph that differs from the bootstrap now says which run and both
  digests in the one error that reports it.

  A line about another node names it in `worker`, so `node` stays the
  writer. Existing messages and fields keep their wording: "worker started",
  "worker stopped", "worker ready" and the summary's `worker` field are
  parsed by tests, the experiments harness and users. No secret or command
  text is logged; hybrid first-only tasks are named by task identity only.

- let the caller interrupt the node-slot lock wait at open ([5b53d69](https://github.com/yohimik/dispat/commit/5b53d6903e98a14cd6a409b691f1971b022d9e11)) (by yohimik, Claude Opus 5.5)
  Opening the node-slot authority waited for the cross-process journal lock
  with a background context while holding the process-wide slot mutex. A
  process stuck holding that lock blocked choreographer start-up, a first
  node's preflight and every other slot operation of the process, and an
  interrupt could not end the wait.

  OpenNodeSlotAuthority now takes the caller's context and passes it to the
  lock wait, so a cancelled or timed-out start returns instead of hanging.
  The coordinator constructor and the local-slot preparation pass their
  context through to it.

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

- drop per-run worker records once a run is gone ([b6ac7d6](https://github.com/yohimik/dispat/commit/b6ac7d6015578d48795260c46dffe0bf12f984ef)) (by yohimik, Claude Opus 5.5)
  A choreographer serves until it is stopped, and two of its per-run maps
  outlived the runs they describe. The record of a run whose signed graph
  could not be read was removed only when a later read succeeded, so a run
  the node drained stayed recorded for the life of the process. The parked
  return entry of a run stayed as an empty map after the run retired.

  Retirement now removes both entries for the run, closing a leftover return
  channel. A drained run's record is removed when the mailbox poll finds its
  signed slot notice gone: the mailbox reports vanished branches to the
  serving node's poll goroutine, the only goroutine that owns these maps. A
  record whose drain proposal is still unsettled is kept, because that exact
  proposal still has to be reconciled.

- reuse the first node's pinned plan for its interpretation picker ([50b83a7](https://github.com/yohimik/dispat/commit/50b83a7d60cc83ca490e5b7246f51636d7ea6ad4)) (by yohimik, Claude Opus 5.5)
  In interpretation, the first node plans the run from a private
  materialization of the pinned inputs before it signs the bootstrap. Its
  own picker then materialized the same pinned inputs a second time, replanned
  and recompiled the graph, only to verify the result against the carrier the
  same process had just signed.

  SPEC section 28.3 says: "In `interpretation`, every node independently
  computes the same semantic plan and indexed task graph from the identical
  pinned envelope. It compares both digests before it proposes work." It also
  says the planner "MUST read an immutable materialization of those
  source/config bytes and exact ref map". The first node's plan already is
  that computation, read from that materialization, so a second pass in the
  same process from the same bytes adds no independence. Peers still derive
  the plan from their own private checkout.

  The picker now builds its interpreted run from the plan and compiled graph
  the first node holds, for releases and command sweeps. It passes the same
  checks a choreographer does: the logical graph digest against the
  bootstrap, the semantic graph digest and task policy against the signed
  carrier, the retry policy, and each derived ready frame against the signed
  template and the accepted assignment. Materializing pinned inputs now logs
  a debug line, which the integration test counts.

  Pinned-input materializations per interpretation run on the first node, from
  TestExecutionInterpretationFirstNodeMaterializesOncePerRun (release and
  sweep, same VM, one run each). The before column is this commit with the
  picker switched back to the recomputing planner, because the counted debug
  line is new here:

    revision                                 release  sweep
    this commit, recomputing picker (before)       2      2
    this commit                                    1      1

  The one-package fixture's wall time did not change measurably (1.47 s
  median over five runs either way); the saving grows with the size of the
  pinned closure.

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

- report interpretation checkout cleanup failures ([9a3837a](https://github.com/yohimik/dispat/commit/9a3837a236801daa293ebef666160f982351eec7)) (by yohimik, Claude Opus 5.5)
  Closing an interpretation run removes its private pinned checkout, which
  can be a full copy of every participating repository. Three paths dropped
  the error: retirement returned it to callers that discarded it, the refresh
  before a drain ignored every retirement error, and the peer replanning
  error paths, as well as the first node's prior-run reconciliation, closed
  the checkout with the result thrown away.

  A retired run's close failure is now a warning that names the run and the
  folder; the run has already left the node, so it is not a poll failure.
  The refresh before a drain returns what it could not read, and the node
  logs it before draining. A failed event poll that also fails to retire
  reports both causes. The replanning and reconciliation paths join the
  close error with the error they return.

- return a selected task to the frontier when it cannot be proposed ([25f156a](https://github.com/yohimik/dispat/commit/25f156a7355a00207fa66396cde90d609c0d66b8)) (by yohimik, Claude Opus 5.5)
  A choreographer moves a ready task to its local pending state when it
  selects it. Several steps can still fail before the proposal is recorded:
  the interpretation ready frame reads pinned Git objects, and the node-slot
  journal takes a cross-process lock. Each of those paths returned the error
  without undoing the selection, so the task stayed locally pending with no
  proposal and no lease. Nothing ever readied it again: with one eligible
  choreographer the run never progressed, and on the first node the error
  aborted the local picker.

  Selection is now split into preparing the proposal, reserving capacity and
  submitting it. Every failure between selection and a recorded proposal
  returns the task to the frontier and gives back the in-process slot. A
  failed pinned read or node-slot journal operation is reported as a warning
  naming the run and task and is retried by the next poll. A derived frame
  that differs from the signed graph cannot change on retry, because every
  input is pinned, so it quarantines the run on that node: selection stops,
  signed events still apply so the run retires, and the error is reported
  once.

  The integration test injects one failing ledger read into the only eligible
  choreographer's ready-frame preparation; before the fix the release waited
  until its deadline.

- validate miner work before claims and enforce signed Git deadlines ([f4c1ab3](https://github.com/yohimik/dispat/commit/f4c1ab3d68b4ae4969766825279104c2cd1ed2b7)) (by yohimik, OpenAI GPT-6)

- enforce miner admission, storage and declared output checks ([c56ee76](https://github.com/yohimik/dispat/commit/c56ee76ba5e37f52244e11ff6fd8dadcabdadb36)) (by yohimik, OpenAI GPT-6)

- verify the signed Linux image manifest before miner admission ([7a450ab](https://github.com/yohimik/dispat/commit/7a450ab835e445885f97e59cf0dfda9a6064ff48)) (by yohimik, OpenAI GPT-6)

- keep runtime and unit warnings out of captured exec output ([4b120b5](https://github.com/yohimik/dispat/commit/4b120b5e4de4dadf2aabe30f50e897261f3e0c15)) (by yohimik, OpenAI GPT-6)

- release idle miner capacity when offers retire ([a07cb4e](https://github.com/yohimik/dispat/commit/a07cb4e5f32fc7926280238c807d8ce289baa079)) (by yohimik, OpenAI GPT-6)

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.10): 1.11.0-rc.9 -> 1.11.0-rc.10
- [agent-guide](https://github.com/yohimik/dispat/releases/tag/specs/agent-guide/v1.11.0-rc.11): 1.11.0-rc.10 -> 1.11.0-rc.11

### Authors

- yohimik
- Claude Opus 5.5
- OpenAI GPT-6


## services/dispat/v1.11.0-rc.13 (2026-12-15)

### Fixes

- wait for the signed cancellation deadline before failover ([f2c83cd](https://github.com/yohimik/dispat/commit/f2c83cdd54ee7457084fdba37dcb4bf60248cdad)) (by yohimik)
  Resume a matching pickup deadline refusal at the original signed time.
  Preserve the old capacity charge and keep invalid evidence or persistence
  failures fatal. Cover delayed cancellation events in both execution modes.

- keep claimed assignments immutable during task execution ([61995c5](https://github.com/yohimik/dispat/commit/61995c5f638fd8ecce1fffd1ffc10b1497405c17)) (by yohimik)
  Pass rehomed exports directly to the execution frame while retaining the
  registered claim for cancellation and progress. Cover successful execution,
  sealed-run retirement, and cancellation with a deterministic regression.

- discard wildcard-corrected consumer propagation ([21d6916](https://github.com/yohimik/dispat/commit/21d691667fa6eeef7562bf5a4db6d786feda4b68)) (by yohimik)
  Discard incoming bump and channel contributions for a consumer's wildcard
  correction, including undelivered debt behind its release baseline. Preserve
  published train aggregates, source records and correction undo.

- reuse compressed objects for large worker results ([dce7741](https://github.com/yohimik/dispat/commit/dce7741f41ae5d343bbeb56807c3000195bf2a46)) (by yohimik)
  Prepare the bounded result pack before publication and index large packs so Git can reuse their compressed objects. Keep exact result identities, create-only publication, signed admission and finality, and leave small packs unindexed.

  Add failure and restart coverage plus an opt-in benchmark for small and opaque artifact payloads.

- complete partial writes to Git command input ([b37dcee](https://github.com/yohimik/dispat/commit/b37dceea55722528e86a11a4f6955519523fc5cb)) (by yohimik)

- retain finality recovery error causes ([95b4f5f](https://github.com/yohimik/dispat/commit/95b4f5fe2acf608f59a91888eb52e6f364c6539b)) (by yohimik)

- retain unresolved leases during cancellation ([dc561b4](https://github.com/yohimik/dispat/commit/dc561b433036388e1a643c625e86ec098b380b53)) (by yohimik)

- keep contact-loss successors waiting for capacity ([34fe3d1](https://github.com/yohimik/dispat/commit/34fe3d104dad401f658944d2d9e48a4fdb7bc0f0)) (by yohimik)

- preserve each denied task admission cause ([0a5246c](https://github.com/yohimik/dispat/commit/0a5246c6c2040ee32d713788f74e78652ca2600c)) (by yohimik)

- wake exact finality waiters from applied events ([f78c89f](https://github.com/yohimik/dispat/commit/f78c89fdda846775895936bc545207f391036f1a)) (by yohimik)

- promptly refresh verified stale claim epochs ([1d2a0a4](https://github.com/yohimik/dispat/commit/1d2a0a44a2387cdb6f80e2415f28f6aead23adfe)) (by yohimik)

- refresh signed frontier after stale claim refusal ([6e38717](https://github.com/yohimik/dispat/commit/6e38717bb5f7c35bf5bcd6ed88b94d81f9b2195c)) (by yohimik)

- reuse immutable mailbox objects ([34b0cd9](https://github.com/yohimik/dispat/commit/34b0cd94b03deaf771c987adf540fd3a5ba8346b)) (by yohimik)
  Memoize bounded immutable signed bytes and protocol-tree metadata while rechecking context, limits and the current signer on each hit. Preserve fresh mutable refs and raw canonical parent proofs, clone stored and returned payloads, and clear cache generations when the mailbox is forgotten.

  Cover cache identity, replacement refs, eviction, cancellation, signer changes, concurrent forget, and actual Git process counts. Adapt fault fixtures to raw commit readers while preserving early refusal and no-effect assertions.

- verify transport identities from raw Git objects ([40e1cc4](https://github.com/yohimik/dispat/commit/40e1cc4edc732575fa6515b565f4662cdcd3a98e)) (by yohimik)

- batch signed message object reads ([3ea813c](https://github.com/yohimik/dispat/commit/3ea813c22250b2ce6d0dce6645dda58aaa1107d7)) (by yohimik)
  Read the document and signature through one bounded Git object stream instead of four subprocesses. Preserve exact object identity, size and signature checks, fresh canonical refs, independent reader state, and clean process exit before accepting bytes.

- complete hybrid execution with pinned native policy ([c5e530c](https://github.com/yohimik/dispat/commit/c5e530c2312c6da1afa77f2804f1f7e2721654fa)) (by yohimik)
  Bind hybrid segments to the complete captured input envelope, reject escaping configuration references, enforce signed retry limits, and wake scheduler polls when authenticated results or local capacity arrive. Require choreographer command and configuration names while preserving retained runtime identities.

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.9): 1.11.0-rc.8 -> 1.11.0-rc.9
- [agent-guide](https://github.com/yohimik/dispat/releases/tag/specs/agent-guide/v1.11.0-rc.10): 1.11.0-rc.9 -> 1.11.0-rc.10

### Authors

- yohimik


## services/dispat/v1.11.0-rc.12 (2026-10-28)

### Features

- interpret distributed tasks independently on each node ([5552fc8](https://github.com/yohimik/dispat/commit/5552fc8bdd38265f74e797605976809bcb9cc41b)) (by yohimik)
  Derive plans and ready frames from signed pinned inputs before claiming work.
  Record unique timestamped pending and completed or failed branches, including
  successful tasks with no outputs. Bound total accepted attempts and require
  explicit retry safety after contact loss. Preserve held capacity until settlement.

### Fixes

- require chains for minimal topology ([9863f25](https://github.com/yohimik/dispat/commit/9863f25bc9357f90f224611248f5962072a43c6d)) (by yohimik, Codex)
  Join existing path components at free endpoints and reject branches while preserving links. Recompose between joins, require owner roster declarations before creating links, and report incomplete repairs. Keep star as the explicit entry-hub shape and require selection for newly discovered interactive suggestions.

  Update the specification, CLI help, topology documentation and regression coverage.

### Authors

- yohimik
- Codex


## services/dispat/v1.11.0-rc.11 (2026-10-27)

### Fixes

- resume interrupted signed ledger replay ([5784a09](https://github.com/yohimik/dispat/commit/5784a091c43dc2bca816e82ac49d32b0c7826775)) (by yohimik, Codex)
  Checkpoint each fully verified ledger event with its cached state so an interrupted suffix read resumes without replaying accepted events. Validate execution-start events before mutating indexes and preserve read-error causes.

### Authors

- yohimik
- Codex


## services/dispat/v1.11.0-rc.10 (2026-10-27)

### Fixes

- keep Git output errors alongside process failures ([552c794](https://github.com/yohimik/dispat/commit/552c794861ee7cbf1a3cb5b3c1110eb2b3982f99)) (by yohimik, Codex)
  Preserve bounded-writer and short-write errors when Git also exits unsuccessfully, so oversized result packs still report their transport limit. Keep the process failure in the error chain and cover both failures with a deterministic regression.

### Authors

- yohimik
- Codex


## services/dispat/v1.11.0-rc.9 (2026-10-27)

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

- size TinyGo stacks for hosted execution ([bebf7cb](https://github.com/yohimik/dispat/commit/bebf7cbd224aa3b2ee991350411de179bc5f9d7c)) (by yohimik, Codex)
  Give the Linux TinyGo binaries one MiB per goroutine for the Git subprocess call path and native signal frames. Keep release binaries, TinyGo unit tests and self-update fixtures on the same stack policy, and remove temporary debugger activation from the acceptance gate.

- reconcile signed progress at admission expiry ([2438606](https://github.com/yohimik/dispat/commit/2438606361581552c3d6cdfe272fe0a0c9d1ce72)) (by yohimik, Codex)
  Consume a signed claim or terminal that arrives as an observer's admission timer fires. Preserve strict failures for ambiguous persistence and unexplained task state, rearm an early timer against the signed deadline, and resolve a prepared-provider blocker through its causal proof.

- wake task observers after package settlement ([8d246c0](https://github.com/yohimik/dispat/commit/8d246c00b15ffbf2dd9f9cea059bc084a9ba42b0)) (by yohimik)
  Notify waiting successors after signed package settlement releases their predecessor edges, so admission expiry can finish without another unrelated transition.

- explain refused no-claim expiry ([c603d5d](https://github.com/yohimik/dispat/commit/c603d5d7f852e0ad73d74c5349f5fed2b33bb28b)) (by yohimik)
  Name the rejected broker, persistence, or signed-event invariant while preserving every no-claim guard and the strict admission deadline.

- await predecessor finality before admission expiry ([370cee0](https://github.com/yohimik/dispat/commit/370cee0cba6e702c408abc750655d237b9a7d403)) (by yohimik, Codex)
  Keep dependent tasks waiting after the signed admission deadline until their
  predecessors finish. Preserve broker expiry fences, compatible-node waits,
  and the distinction between a failed provider and an unclaimed task.

  Record signal names and raw child wait statuses in integration test logs so
  native process failures retain their cause without changing captured output.

- preserve recovery after socket and preparation failures ([7596360](https://github.com/yohimik/dispat/commit/7596360d874207d2391cb38283529444c709b71e)) (by yohimik, Codex)
  Catch SIGPIPE in the TinyGo Linux CLI so a closed return connection cannot
  kill a worker before it reconciles its receipt. Preserve the default signal
  behavior of executed task commands and run native socket regressions in the
  pinned compiler build gate.

  Wake task observers when preparation-state publication is unresolved or
  refused, retaining the exact transaction and ownership fences. Keep ordinary
  prepublication read failures retryable. Make concurrent Git fault ordinals
  efficient without changing which operation receives an injected failure.

- fence task history and retain claims on state failures ([adab238](https://github.com/yohimik/dispat/commit/adab238af798b0b0d30e8b7a6ec32f6edf40f354)) (by yohimik)
  Reject foreign canonical task tips before signing result, refusal or
  terminal events, and apply the same transition checks during cold replay.
  Check replay-state persistence before worker admission and new claims;
  retain accepted connections, exact proposals and capacity if a later write
  fails. Correct integration fixtures to assert signed node identities,
  unsettled ownership and command-specific Git faults.

- settle rejected outputs and bound recovery operations ([ce64251](https://github.com/yohimik/dispat/commit/ce6425153b95a4d731ff96dc208789a2814c2bb9)) (by yohimik)
  Record output admission separately from a worker Result so rejected files
  cannot release prepared dependencies or reappear during cold replay. Let
  inert tasks with no eligible placement reach signed deadline finality.

  Keep child commands from inheriting ownership locks, preserve exact pickup
  identity during recovery, and bound return-channel persistence requests.
  Treat disposable probe cleanup after a sealed release as a warning while
  retaining locks for uncertain claims and effects.

- preserve verified TLS state on worker return requests ([d52078b](https://github.com/yohimik/dispat/commit/d52078b6048817e4a2904a8a0c41975ffb1124a7)) (by yohimik, Codex)
  Restore omitted request TLS metadata from the server-accepted connection only after its handshake completes. Keep plaintext, spoofed HTTPS headers, and incomplete handshakes rejected.

  Supply the required return endpoint in the Linux cross-filesystem output fixture.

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

- coordinate changelog writes with input snapshots ([1c65a4a](https://github.com/yohimik/dispat/commit/1c65a4a4c8cded2e7b9961f368743a2c41f2016d)) (by yohimik, Codex)
  Prevent a prepared input snapshot from capturing the temporary file used by an
  atomic changelog replacement. Use a per-worktree cross-process lock around the
  write and tree capture, including initial baselines and declared output roots.

  Keep independent publication commands concurrent and retain ordinary user files
  in input validation. Interrupted writes and failed temporary-file cleanup retain the lock for
  explicit recovery instead of letting a later run adopt an orphaned file.

- admit completed native records across repository owners ([ace697e](https://github.com/yohimik/dispat/commit/ace697ea9f2c249264501bbf1b08e321b5d72d27)) (by yohimik, Codex)
  Preserve parallel publication when a relevant peer completes a nested native
  commit or link settlement. Validate its exact completed effects before
  advancing the snapshot, and wait for unfinished transitions without locks.

- preserve repository guard scope across release copies ([913aec8](https://github.com/yohimik/dispat/commit/913aec886c61a83b678a02d95d83525948d0c466)) (by yohimik, Codex)
  Select the planned repository input closure by package identity when the
  executor supplies a stage-visible release copy. This avoids checking an
  unrelated owner while its nested release commit is in progress, without
  weakening relevant repository drift checks. Unknown identities fail closed.

- keep mailbox cleanup from publishing tags ([6486c48](https://github.com/yohimik/dispat/commit/6486c48e88155d478cab7b0846d1bd89a9e0dae7)) (by yohimik, Codex)
  Disable follow-tags on leased coordination-ref deletion. A real Git
  regression confirms that create, update and cleanup preserve the
  orchestrator-only publication boundary with push.followTags enabled.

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

- keep the semver utility inside the published service module ([73d2d36](https://github.com/yohimik/dispat/commit/73d2d364ef5cc72a67756e05224ce15f63d78cbb)) (by yohimik, Codex)
  Keep the full SemVer parser beside its CLI so published ccme v1.0.0 remains a valid dependency. Preserve the existing release parser and move the lexical tests and benchmarks with the utility.

- build verification images from a published CLI release ([7aefa79](https://github.com/yohimik/dispat/commit/7aefa797ecab84ef74f2521182a746de6180d14d)) (by yohimik, Codex)
  Resolve and verify a published stable binary through the installer before
  pinning the verification image build. A Git tag without release assets
  no longer breaks CI. Keep production build stages pinned to their provider
  version and cover pending, unchanged and release-stage selection.

- recover published packages with durable receipts ([80ecde8](https://github.com/yohimik/dispat/commit/80ecde80937e618469fdd47b7e975a850fb9cf3e)) (by yohimik, Codex)
  Persist per-package publication evidence before dependent publication and
  optional recorders. Verify repeated artifact identity, preserve exported
  source targets, and reject conflicting or unverifiable records.

  Finalize release commits with atomic branch and immutable-tag pushes plus
  leased receipt deletion. Bind local retries to prepared targets, reconcile
  lost replies and remote advances, and keep optional aliases independent.

  Cover rejected writes, interrupted finalization, same-checkout retries,
  tag tampering, stale receipts and adoption mismatches with regressions.

- share chain windows and release author scans ([ccb6c9d](https://github.com/yohimik/dispat/commit/ccb6c9d15c717df1d077213b44213e0af399b43f)) (by yohimik, Codex)
  Verify the pending union has single-parent rank order before storing
  ancestry and windows as intervals. Scan the largest changed release prefix
  once and copy per-release author outputs, retaining general DAG fallback.

  Cover merged histories, prerelease freshness, invalid-message authors,
  word boundaries and independent result ownership with differential tests.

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

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.7): 1.11.0-rc.6 -> 1.11.0-rc.7

### Authors

- yohimik
- Codex
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.8 (2026-10-25)

### Fixes

- forget the packages memo with the discovery it was read from ([079f03f](https://github.com/yohimik/dispat/commit/079f03f1311b89f0f27a5e8bfbeac3366f5379e3)) (by yohimik, Claude Fable 5.1)
  forgetDiscovery reset the remembered workspace walk after compute
  rewrote the files it was read from, but not the packages memo built from
  the same walk, so the two answers of one App could disagree after a
  compute that wrote. Both are forgotten together now.

- list the control history as commits only once a window reads it ([298f31e](https://github.com/yohimik/dispat/commit/298f31e5cecfb4d4e230fe119f98fbc16b8a8afa)) (by yohimik, Claude Fable 5.1)
  615f9882 listed the control inventory as commits whenever its parent
  graph was indexed, so a run that reads checkpoints and no control window
  paid for a listing nothing read. The listing is now built on the first
  window read and shared by every window after it.

  BenchmarkControlCheckpointPersistentSnapshots and BenchmarkControlWindows,
  -benchmem -benchtime 20x -cpu 1, same machine:

                                       B/op      allocs/op
    169cf108 (before 615f9882)         463280    8032      checkpoints
    615f9882                           709040    8033      checkpoints
    this commit                        463280    8032      checkpoints
    169cf108 (before 615f9882)             64    12356637  windows
    615f9882                               64    6725402   windows
    this commit                            64    6725404   windows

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

- ask git for a repository's index path once per run ([11e01c7](https://github.com/yohimik/dispat/commit/11e01c7719ead344b0f152b1b2d9a5bd2be0c6a7)) (by yohimik, Claude Opus 5.5)
  Every snapshot capture ran `git rev-parse --git-path index` before
  copying the index, under the exclusive snapshot guard. Where a
  repository keeps its index does not move during a run (the folder, the
  git directory and the process environment are fixed), so the capture
  memory now keeps the answer per repository folder. A failed lookup is
  not kept and is asked again, and the index is still copied fresh on
  every capture: the copy is the input the snapshot is taken from, which
  is why the rest of the finding stays declined.

  Finding: "Every snapshot capture re-asks the index path and copies the
  whole index inside the exclusive guard" (snapshot.go:127), refuted 0/3
  on size and, for reusing the index, on equivalence; all three votes name
  the index-path cache as the part that changes no output.

  BenchmarkSnapshotCaptureUnchanged, a small repository, -benchtime=200x,
  darwin/arm64 (Apple M5), shared machine: git invocations and allocations
  are the stable figures, ns/op is indicative only. snapshot.go is
  unchanged from c7b14d32 at the before revision.

  | metric             | before (dda1be5f) | after (this commit) |
  |--------------------|-------------------|---------------------|
  | git-invocations/op | 3                 | 2                   |
  | allocs/op          | 304               | 213                 |
  | B/op               | 96624             | 75231               |
  | ns/op              | 81328612          | 37833511            |

  TestSnapshotAsksForTheIndexOncePerRepository pins the two processes of
  a repeated capture and fails on the previous code with three.

- append to the answered-work record instead of rewriting it ([3d7e075](https://github.com/yohimik/dispat/commit/3d7e0758fe42ceb18d97c94bd34b7a6b0199c590)) (by yohimik, Claude Opus 5.5)
  SeenSet.Record scanned every entry to prune, marshalled the whole map
  with sorted keys and replaced the file on every claim: O(S log S) time
  and O(S) bytes written per claim, S being the attempts accepted in the
  48-hour horizon. A claim now appends its record, and the records of the
  triples it pruned, over the file's closing brace in one positioned write;
  the file is rewritten through a temporary file and a rename only when it
  holds twice the live records, after a load, or when an append fails.
  Pruning pops an expiry heap instead of scanning the map.

  The file stays one JSON object from triple to time, so the current
  reader (and an older dispat) reads it: a repeated name keeps its last
  value, which is the newest time, and a pruned triple is appended with
  the zero time, which every horizon drops. That keeps a reload equal to
  the old rewritten file even when the wall clock is stepped back before
  a restart.

  Equivalence: IsSeen answers what the whole scan answered after every
  call. Times with a monotonic reading and times without one wait in
  separate heaps, because Before compares them by different clocks, and a
  cutoff without a monotonic reading filters the monotonic heap whole. A
  randomized comparison against the old algorithm (300 seeds x 400 records,
  clocks stepping back and forth, mixed monotonic and wall-only times, and
  reloads at random horizons) agreed on every IsSeen answer and every
  reloaded entry.

  Finding: "SeenSet.Record rewrites the whole answered-work record on
  every claim" (state.go:460).

  BenchmarkSeenSetRecord, 10000 answered attempts, -benchtime=2000x,
  darwin/arm64 (Apple M5), shared machine: allocations are the stable
  figure, ns/op is indicative only. The after column includes the one
  rewrite a loaded record pays on its first claim.

  | metric    | before (c7b14d32) | after (this commit) |
  |-----------|-------------------|---------------------|
  | allocs/op | 11028             | 38                  |
  | B/op      | 3783854           | 6244                |
  | ns/op     | 2793414           | 49721               |

  TestSeenSetRecordAppendsInPlace fails on the previous code (the file
  was replaced on every claim); TestSeenSetFileStaysWithinTwiceItsLiveRecords
  pins the file's size to twice the live records over a week of claims.
  TestSeenSetRecordPrunesWithoutRestart now checks the pruned triple
  through a reload instead of its absence from the raw file.

  The file crosses the process boundary, so two integration tests follow
  it. TestExecutionWorkerPrunesAnsweredWorkWhileServing reads the expired
  triple as forgotten (its last value is the zero time) rather than
  absent, and TestExecutionClaimWithoutDurableReplayRecordCannotPublish
  blocks the in-place append as well as the temporary file, since a
  claim no longer needs the temporary file to persist; the test plan
  rows say so.

- install a validated output set from the objects its validation read ([9ea4b7a](https://github.com/yohimik/dispat/commit/9ea4b7af9a8ef2f94855510bb7c2430e906ab706)) (by yohimik, Claude Opus 5.5)
  Validation walks the set's tree with one ls-tree and discarded each
  entry's object id; installation then ran a second ls-tree of the same
  immutable tree into a path->oid map, and built a third map of every
  entry path only to learn which declared roots an entry names. The
  validating walk now records the object of each entry, aligned with the
  manifest's entries, ValidateOutputs returns them, and the orchestrator's
  admission and the worker's input installation hand them to
  InstallOutputs. The roots check costs the roots instead of the entries.
  An install without validated objects (the sweep merge) lists the tree as
  before.

  Equivalence: a passing validation proves a one-to-one match between the
  tree's entry names and the manifest's paths, so the recorded ids equal
  the second listing's; the loops that write files or diagnostics still
  run over the manifest's slices, and every refusal keeps its place.

  Finding: "Install re-lists the output tree that validation just walked,
  and builds a third O(E) map" (install.go:147). Outside the group's files
  this touches manifest.go (ValidateOutputs) and taskoutputs.go (the
  worker's caller).

  BenchmarkAdmitOutputsFromAnotherNode, 1000-file sets, -benchtime=30x,
  darwin/arm64 (Apple M5), shared machine: git invocations and allocations
  are the stable figures, ns/op is indicative only.

  | metric             | before (e1a44c23) | after (this commit) |
  |--------------------|-------------------|---------------------|
  | git-invocations/op | 4                 | 3                   |
  | allocs/op          | 34137             | 32017               |
  | B/op               | 5356225           | 4748740             |
  | ns/op              | 254252692         | 279043119           |

  TestAdmittingAnotherNodesSetListsItsTreeOnce pins the three processes
  and fails on the previous code with four.

- keep only the name and totals of an admitted output set ([aa6bdcb](https://github.com/yohimik/dispat/commit/aa6bdcb7d1f6040a9eed923e24dc9aaa681c744f)) (by yohimik, Claude Opus 5.5)
  The run's record of admitted output sets kept each whole manifest,
  every entry of every package included, until the run ended. Nothing
  reads the entries after admission: validation and installation both
  run inside admitOutputs, and every later reader (input resolution,
  relays, local inputs, publication inputs, the task summary) uses only
  the task, package, digest, output tree and the two totals. The record
  now keeps exactly those, so it costs O(P) words instead of
  O(sum of entries) for the run's life.

  Finding: "Admitted output manifests are retained whole, entries
  included, for the life of the run" (admission.go:166).

  BenchmarkAdmitOutputsFromAnotherNode, 1000-file sets, -benchtime=30x,
  darwin/arm64 (Apple M5), shared machine: allocations and retained bytes
  are the stable figures, ns/op is indicative only. retained-B/op is the
  heap still held per admitted set after the admission returned, so a
  value near zero is within the measurement's noise.

  | metric             | before (c7b14d32) | after (this commit) |
  |--------------------|-------------------|---------------------|
  | retained-B/op      | 214635            | -4139 (~0)          |
  | git-invocations/op | 4                 | 4                   |
  | allocs/op          | 34137             | 34137               |
  | B/op               | 5309435           | 5356225             |
  | ns/op              | 330162739         | 254252692           |

- warn about unmatched initials entries in key order ([2cc1f24](https://github.com/yohimik/dispat/commit/2cc1f247fe358bd54c5a14e6211da102f4e66e07)) (by yohimik, Claude Opus 5.5)
  Review note (pre-existing): initialVersions and workspaceInitialVersions
  warned once per initials entry naming no package while ranging over the
  InitialVersions map, so with two or more such entries the order of the
  warning lines followed Go's randomised map iteration. The unmatched keys
  are now collected and sorted before they are reported. The entries that do
  match are applied as before, and nothing extra is done when every entry
  matches.

  TestUnmatchedInitialsWarnInKeyOrder (eight unmatched keys, single history
  and composed workspace) failed 6 of 6 subtests over three runs on the old
  code.

  BenchmarkPolyrepoInitialVersionIndexes (every entry matches, -benchtime
  200x, darwin/arm64; allocations are the stable figure on a shared machine):

  | size  | 76cc7dbe allocs/op | B/op    | this commit allocs/op | B/op    |
  |-------|--------------------|---------|-----------------------|---------|
  | 100   | 226                | 40673   | 226                   | 40682   |
  | 1000  | 2050               | 686254  | 2050                  | 686322  |
  | 10000 | 20196              | 5573188 | 20196                 | 5573223 |

- let compute read the workspace walk its invocation made ([41388d0](https://github.com/yohimik/dispat/commit/41388d0bcc31be696703d78f31041363fbb0299e)) (by yohimik, Claude Opus 5.5)
  Review suggestion on dda4dcbe: Compute still ran its own
  config.DiscoverWorkspacePackages walk, and its baseline reading walked
  again through a.packages(). Both are the unvalidated discovery a.discovery()
  already remembers per App, so Compute now reads that one walk. It keeps the
  same packages, declared edges and error ("package discovery failed"), and
  nothing in compute writes into the packages or the declared list; discovery
  logs nothing, so no log line changes.

  Once compute has written, the remembered walk no longer matches disk, so
  Compute forgets it (forgetDiscovery) after applying, the way
  alignDeclaredList keeps a.cfg in step. A later Compute or planOptions on
  the same App then walks the rewritten files, as each did on c7b14d32; the
  CLI exits after compute, so no command's output changes. The memoised
  packages() answer is left as it was, as c7b14d32 left it. Without the
  forget step the converging second runs of TestComputeWriteAppliesAndBacksUp,
  TestComputeWriteRewritesTheRootObject,
  TestComputeWriteKeepsEdgesWhereTheConsumerDeclaresThem and
  TestComputeWriteEditsASpaceObjectInPlace fail.

  BenchmarkComputePreview (fresh App per op, 200 untagged packages, preview
  only, -benchtime 20x, darwin/arm64). Allocations are the stable figure; the
  machine is shared with other agents, so ns/op is indicative only (two runs
  at each of the last two revisions are shown).

  | revision           | ns/op                  | B/op    | allocs/op |
  |--------------------|------------------------|---------|-----------|
  | c7b14d32 (base)    | 470060156              | 8098561 | 52197     |
  | 7dbfe26b (before)  | 35296962 / 139088235   | 4036767 | 30749     |
  | this commit        | 71133819 / 113595546   | 3083942 | 25019     |

  The base column also carries the per-package tag reads cd09e746 removed.
  TestComputeReadsTheDiscoveredWorkspace fails on 7dbfe26b: a package folder
  added after the invocation's walk is found by Compute's second walk.

- read each package's own tags when compute's inventory fails ([d23cc65](https://github.com/yohimik/dispat/commit/d23cc651955b12627c2fedf098e50148508a9998)) (by yohimik, Claude Opus 5.5)
  Review of cd09e746 found that a failed repository tag inventory was handed
  to every candidate of that repository. The warning "cannot read the release
  tags; no baseline suggested" then carried the unfiltered inventory command
  instead of the package's own `git tag --list ... <glob>`, and one malformed
  inventory record withheld every package's baseline where before only the
  packages whose glob reached it lost theirs.

  When the inventory read fails and the context is still live, each candidate
  now asks its own per-package listing, exactly the call compute made before
  the inventory. The answers, the error texts and the set of withheld
  packages are the old ones; the extra reads happen only on that error path,
  so the success path keeps its one inventory per repository.

  TestComputeWithholdsBaselinesWhenReleaseTagsCannotBeRead pinned the old
  per-package reading (2 tag listings). It now asserts 3 (one inventory, then
  one listing per package) and that each package's warning names its own
  glob. On cd09e746 it fails with 1 listing and the inventory command in both
  errors.

- order a task's output providers by rank, not by the whole plan ([77fb130](https://github.com/yohimik/dispat/commit/77fb130bb36738ab77725828c0cc061b5e96059a)) (by yohimik, Claude Opus 5.5)
  resolveOutputProviders filtered each task's provider closure by walking
  the whole plan order, so every Inputs call paid O(P) however small the
  closure, O(P^2) over a distributed run's tasks. The plan order's ranks are
  read once per dispatch, and each call sorts its own closure by them: the
  same providers in the same plan order, for O(|C| log |C|) per call. The
  per-name memo the finding proposed is not added: it removes only the two to
  four calls per task (a constant, as the complexity vote showed) at the cost
  of a mutex-guarded map shared by the dispatch goroutines.

  Finding: "Distributed run recomputes each task's transitive provider closure
  three times per task" (execution_dispatch.go:67), acted on as the complexity
  vote re-derived it: the term that did not belong was the plan-order scan.

  BenchmarkResolveOutputProviders (2,000 packages in chains of ten, every
  package asked once), -benchtime 20x, same machine (darwin/arm64, shared with
  other jobs: allocations are the stable figure, time is indicative; the
  added bytes are the rank index, built once per plan):

  | metric    | c7b14d32 (before) | this commit (after) |
  |-----------|-------------------|---------------------|
  | ns/op     | 71161690          | 4239190             |
  | allocs/op | 2400              | 2409                |
  | B/op      | 462937            | 571887              |

- bucket declared edges once when compute rewrites lists ([d50a7b5](https://github.com/yohimik/dispat/commit/d50a7b56bcd3fb0d04d57f27078663b17fbc41c4)) (by yohimik, Claude Opus 5.5)
  collectDepEdits rebuilt every touched dependency list by scanning the whole
  merged declaration list and building each entry's list key again, once per
  touched list: L x E key strings. One pass over the declarations now hands
  each entry to its own list's edit, if that list is touched, so each list's
  surviving entries come out in declared order as before and the edits, their
  order and the rendered lists are unchanged.

  Finding: "compute --write rebuilds every touched dependency list by
  rescanning all declared edges" (computedeps.go:384).

  BenchmarkCollectDepEditsPerPackageLists (300 packages, ten providers each in
  their own folder file, one removal per package), -benchtime 20x, same
  machine (darwin/arm64, shared with other jobs: allocations are the stable
  figure, time is indicative):

  | metric    | c7b14d32 (before) | this commit (after) |
  |-----------|-------------------|---------------------|
  | allocs/op | 935078            | 37511               |
  | B/op      | 133283165         | 3784767             |
  | ns/op     | 57866190          | 6967590             |

- read a changelog once per entry and scan it without splitting ([481133d](https://github.com/yohimik/dispat/commit/481133d9e96ac9ce0c923608586b6e53209eecb8)) (by yohimik, Claude Opus 5.5)
  The changelog step read each package's CHANGELOG.md twice, once through
  HasEntryFor to learn whether Record would skip and once inside Record, and
  each IsEntryPresent copied the file into a string and split it into a slice
  of every line. The step now asks FileWriter.RecordEntry, which is Record
  reporting whether it wrote, so the file is read once; HasEntryFor had no
  other caller and is gone. IsEntryPresent finds the marker at the head or
  after a newline in the bytes as read, which is the line-by-line answer
  (TestHasEntryMatchesTheLineByLineReading checks it, a newline in the tag
  included), and TestIsEntryPresentDoesNotCopyTheFile pins its allocation
  below 1 KiB on a 2 MB file (the old code allocates about 4.6 MB). The
  rewrite is assembled in one buffer sized for the file instead of a doubling
  builder copied into a byte slice. The skip decision, the W226 line, the
  "changelog written" line and the bytes written are unchanged.

  Finding: "`dispat changelog` reads and line-splits each CHANGELOG.md twice
  per package" (changelog.go:144). Outside the group's files:
  services/dispat/internal/changelog/changelog.go (RecordEntry,
  IsEntryPresent, the rewrite buffer).

  Benchmarks on a 2 MB changelog, -benchtime 50x, same machine (darwin/arm64,
  shared with other jobs: allocations and bytes are the stable figures, time
  is indicative):

  | benchmark / metric                          | c7b14d32 (before) | this commit (after) |
  |---------------------------------------------|-------------------|---------------------|
  | ChangelogStepSkip B/op                      | 13525851          | 2112640             |
  | ChangelogStepSkip allocs/op                 | 120               | 97                  |
  | ChangelogStepSkip ns/op                     | 5224854           | 136845              |
  | IsEntryPresentAbsent B/op                   | 4653174           | 16                  |
  | IsEntryPresentAbsent allocs/op              | 2                 | 1                   |
  | IsEntryPresentAbsent ns/op                  | 1949603           | 903193              |
  | RecordWritesAboveALargeChangelog B/op       | 13085042          | 6325892             |
  | RecordWritesAboveALargeChangelog allocs/op  | 132               | 125                 |
  | RecordWritesAboveALargeChangelog ns/op      | 6079542           | 6664843             |

- resolve --since from the inputs the plan was computed from ([6e9f96b](https://github.com/yohimik/dispat/commit/6e9f96b8fcc877f3f7f6a4f19ef5d5acf2fd5e63)) (by yohimik, Claude Opus 5.5)
  sincePackages assembled the planner inputs a second time to ask
  PackagesChangedSince which packages rev..HEAD addresses: another
  discovery, another `git remote get-url` per source repository in a composed
  workspace, and a second pass of the initials warnings. It now reads the
  inputs plan() kept (plannedOptions), assembling them only when no plan has
  been computed. PackagesChangedSince reads the same packages, edges, parser
  and histories, so the selection is unchanged; the duplicate uncoded
  "initials entry matches no discovered package" warning and the second set
  of workspace debug lines are no longer written.
  TestSincePackagesReadTheInputsThePlanUsed fails on the old code (the
  warning is written twice). The fixture moves to tagfixture_test.go.

  Finding: "--since re-runs discovery and polyrepo record resolution although
  plannedOptions already holds them" (selection.go:412).

  BenchmarkSincePackages (64 packages, --since HEAD~1 after planning),
  -benchtime 50x, same machine (darwin/arm64, shared with other jobs:
  allocations are the stable figure, time is indicative). The before column
  includes the second discovery walk the previous commit already removed:

  | metric    | c7b14d32 (before) | this commit (after) |
  |-----------|-------------------|---------------------|
  | allocs/op | 2245              | 328                 |
  | B/op      | 424163            | 97888               |
  | ns/op     | 13734824          | 9833641             |

- walk the workspace once per invocation ([3cf76ed](https://github.com/yohimik/dispat/commit/3cf76edc9a7a4ef2bfa52d92a9cab4b462a7cc8a)) (by yohimik, Claude Opus 5.5)
  Every command that asked for the packages and then planned walked the
  workspace twice: packages() discovered it for the step mask, the release
  records, exec and `dispat run`'s script guard, and planOptions discovered it
  again through config.DiscoverWorkspacePlan. `dispat run`'s guard walked it a
  third way, through config.DiscoverPackages directly. Discovery now runs once
  per App (DiscoverWorkspacePackages, the unvalidated walk); packages() and
  planOptions each judge the declared dependencies from it with the new
  config.ValidatePlanDependencies, so each keeps the answer and the error it
  had. A composed workspace's plan resolves record targets into copies, so the
  packages every other caller is handed stay as discovery found them.
  TestPlanOptionsReuseTheDiscoveredWorkspace fails on the old code (the second
  walk misses a folder removed in between).

  Findings: "Workspace discovery walk is performed twice per invocation on
  common command paths" (app.go:289) and "`dispat run`'s typo guard walks
  package discovery a second time" (run.go:237), with the design the
  equivalence vote set out: memoise the unvalidated walk, validate per caller,
  copy before resolveRepositoryRecords writes.

  BenchmarkDiscoveryPerInvocation (200 packages; packages() then planOptions
  on a fresh App), -benchtime 50x, same machine (darwin/arm64, shared with
  other jobs: allocations are the stable figure, time is indicative):

  | metric    | c7b14d32 (before) | this commit (after) |
  |-----------|-------------------|---------------------|
  | allocs/op | 11472             | 5739                |
  | B/op      | 1927712           | 969992              |
  | ns/op     | 3357046           | 1514480             |

- read compute's release tags from one inventory per repository ([d657896](https://github.com/yohimik/dispat/commit/d65789638e3eac4e2e6873e2000e02673a2d28fd)) (by yohimik, Claude Opus 5.5)
  compute's baseline half asked git for each candidate package's tags with
  its own `git tag --list --merged HEAD <glob>`, one process and one
  reachability walk per package. It now reads one inventory per repository
  through TagsForPackages, the reader the planner uses (§13.2), and applies
  each package's alias filter and stable-baseline choice to its share as
  before. TestBaselineReasonsReadOneInventoryPerRepository pins two git
  processes per repository and checks every package's list, order included,
  against its per-package `git tag --list`.

  Finding: "The compute command lists tags once per package with a
  reachability walk each" (computeinitials.go:269), and its duplicate
  "compute re-reads the whole tag inventory once per package".

  BenchmarkBaselineReasons (64 released packages, 2 tags each), -benchtime 20x,
  same machine (darwin/arm64, shared with other jobs: allocations and git
  processes are the stable figures, time is indicative):

  | metric            | c7b14d32 (before) | this commit (after) |
  |-------------------|-------------------|---------------------|
  | GitInvocations/op | 65                | 2                   |
  | allocs/op         | 8497              | 1752                |
  | B/op              | 1519506           | 214848              |
  | ns/op             | 220252012         | 33871404            |

- read the worker's root configuration once ([45dd714](https://github.com/yohimik/dispat/commit/45dd7146d6f5c45f81f221696a84e99e92cd50af)) (by yohimik, Claude Opus 5.5)
  Review blocker on 2e5d2d19 (dispatch.go:993): the read-once change
  covered the control path only. `dispat worker` still handed the path to
  runWorker, whose LoadNode read and parsed the file, $refs included, that
  the ascent had already parsed.

  LoadNode becomes LoadResolvedNode, which takes the ResolvedFile and
  decodes its tree, and runWorker takes the ResolvedFile. It is the same
  argument as for LoadResolvedControl: the same loader built the tree,
  nothing mutates it, and an explicit --config or a file the ascent could
  not parse carries no tree and is read at load, so the error is the same.
  LoadNode had no other caller; TestModeExampleConfigsAreValid loads the
  worker example through LoadResolvedNode with a path alone.
  TestWorkerReadsItsConfigurationOnce runs `dispat worker` under worker
  authority, which stops it right after the load, and counts the loader's
  file-read events: 1, where the previous commit reads 2 and fails.
  TestResolveAndLoadNodeReadsEachFileOnce pins 2 reads for a root file
  with one $ref fragment and checks the result equals a plain load.

  go run github.com/yohimik/dispat/tools/testreport bench <name> --
  ./internal/config -run '^$' -bench BenchmarkResolveAndLoadNode -benchmem
  -benchtime 200x -count 1, from services/dispat, Apple M5. The benchmark's
  helper follows the CLI's call sequence: ResolveConfigFile then LoadNode
  of the path at df074bec, ResolveConfigFile then LoadResolvedNode here.
  Files read and allocations are the stable figures; the machine is
  shared, so the timings are indicative only.

  | per resolve and load | df074bec (before) | this commit (after) |
  |---|---|---|
  | files read | 4 | 2 |
  | allocs/op | 686 | 518 |
  | B/op | 45,326 | 35,112 |
  | ns/op (indicative) | 88,120 | 52,743 |

- index a packages map only when it has entries and is asked ([5a05274](https://github.com/yohimik/dispat/commit/5a05274ade13273705a9edd7e40664d0706c8f5b)) (by yohimik, Claude Opus 5.5)
  Review suggestion on c18aa88b (discover.go): newDiscoveryMode indexed
  the root packages map for every discovery, ResolvedSpaceConfigs
  included, which never asks it about a package; every empty map got an
  index map of its own; and every package name was folded up front even
  when each map it met was empty or held its exact spelling.

  The root index is now built on the first package lookup, an empty map
  gets no index, the space-file index list is nil when no space file holds
  an entry, and a name is folded only when a map with entries misses its
  exact spelling. Every lookup returns what it did: a lookup in an empty
  map finds nothing, Fold is pure so folding later gives the same key, and
  nothing writes a packages map's keys during discovery, so an index built
  at the first lookup holds the keys one built at the start would.
  TestPackageEntriesFindIsFoldLookup now also asks an empty map.

  go run github.com/yohimik/dispat/tools/testreport bench <name> --
  ./internal/config -run '^$' -bench 'PackageLayers|ResolvedSpaceConfigs'
  -benchmem -benchtime 200x -count 1, from services/dispat, Apple M5. The
  machine is shared: allocations are the stable figure, timings and the
  small B/op differences of BenchmarkPackageLayers (temporary folder
  names) are indicative. The reference column is the BASE sources with
  discover_bench_test.go from df074bec copied in. With entries in every
  map the index is the time win of c18aa88b and stays.

  | allocs/op (B/op) | c7b14d32 + df074bec bench | df074bec (before) | this commit (after) |
  |---|---|---|---|
  | PackageLayersWithoutEntries, 100 | 221 (28,003) | 225 (28,180) | 221 (28,048) |
  | PackageLayersWithoutEntries, 500 | 621 (79,316) | 625 (79,519) | 621 (79,294) |
  | ResolvedSpaceConfigs, 100 | 104 (11,137) | 108 (16,106) | 104 (11,154) |
  | ResolvedSpaceConfigs, 500 | 104 (11,138) | 108 (52,302) | 104 (11,154) |
  | PackageLayers, 500 | 9,452 (1,041,765) | 9,465 (1,063,910) | 9,464 (1,070,008) |
  | ns/op PackageLayers, 500 | 2,780,171 | 537,439 | 526,567 |

- index package folders only when an output root is declared ([293abd7](https://github.com/yohimik/dispat/commit/293abd70751c6bc64b22bf59bbd7c78fd65354bd)) (by yohimik, Claude Opus 5.5)
  Review blocker on b977c803 (buildoutputs.go:306): the containment
  checks built the package-folder index before they knew any root existed,
  so a workspace declaring no buildOutputs, this repository among them,
  folded every package folder and sorted them for nothing: 904 allocations
  at 500 packages where the code before b977c803 made none. The sweep
  check did the same for runOutputs whose scripts list no root.

  checkBuildOutputRootsHoldNoPackage now returns before the index when
  there is no root, and checkRunOutputRoots returns when no script lists a
  root rather than only when the map is empty. Both are what the loops
  would have answered: with nothing to hold against the packages, neither
  can refuse. The run check now also skips the repository-root walk it
  used to make in that case, so it allocates less than before b977c803.
  The folder index and the overlap sort use slices.SortFunc, which needs
  no reflection swapper; the overlap order is total (folded spelling, then
  index) and the folder runs are read by minimum position, so neither
  answer depends on the sort algorithm. TestDiscoveryCheckAllocationBudget
  pins both checks at 0 allocations with no root declared; on the previous
  commit they measure 904 and 906 and fail.

  go run github.com/yohimik/dispat/tools/testreport bench <name> --
  ./internal/config -run '^$' -bench
  'Undeclared|CheckBuildOutputRoots|CheckRunOutputRoots' -benchmem
  -benchtime 200x -count 1, from services/dispat, Apple M5. The machine is
  shared, so allocations and bytes are the stable figures and the timings
  are indicative only. The reference column is the BASE sources with
  discover_bench_test.go from df074bec copied in.

  | allocs/op (B/op) | c7b14d32 + df074bec bench | df074bec (before) | this commit (after) |
  |---|---|---|---|
  | undeclared build, 100 pkgs | 0 (0) | 104 (5,984) | 0 (0) |
  | undeclared build, 500 pkgs | 0 (0) | 904 (53,984) | 0 (0) |
  | undeclared run, 100 pkgs | 2 (32) | 106 (6,016) | 0 (0) |
  | undeclared run, 500 pkgs | 2 (32) | 906 (54,016) | 0 (0) |
  | CheckBuildOutputRoots, 500 | - | 2,922 (282,409) | 2,916 (282,272) |
  | CheckRunOutputRoots, 500 | - | 2,420 (206,592) | 2,417 (206,496) |
  | ns/op undeclared build, 500 | 368 | 54,479 | 362 |

- read the root configuration once per command ([0dbc7e0](https://github.com/yohimik/dispat/commit/0dbc7e0bd8e983389b15c55acf3a9c9eca5a7b27)) (by yohimik, Claude Opus 5.5)
  Finding: the CLI resolved the configuration file with ResolveFile, whose
  ascent parses every file it classifies, and then loaded the chosen path
  with LoadControl, which read and parsed it again together with every
  file its $refs pull in (config.go:453).

  ResolveConfigFile now keeps the tree the ascent parsed, and
  LoadResolvedControl decodes it instead of reading the file. An explicit
  --config and a file the ascent could not parse carry no tree, so they
  are read at load exactly as before and a broken file fails with the
  same error. The decoded configuration is the same: the same loader,
  formats and $ref rules built the tree, and nothing mutates a tree once
  read. ResolveFile, Load and LoadControl keep their signatures. Only the
  loader's debug and trace events for that file are now written once.
  TestResolveAndLoadControlReadsEachFileOnce pins two file reads (four
  before) and compares the result with Load of the file;
  TestLoadResolvedControlReportsAnUnreadableFile pins the error.

  go run github.com/yohimik/dispat/tools/testreport bench <name> --
  ./internal/config -run '^$' -bench BenchmarkResolveAndLoadControl
  -benchmem -benchtime 200x -count 1, from services/dispat, Apple M5. The
  benchmark's helper follows the CLI's call sequence, so it calls
  ResolveFile and LoadControl before and the new pair after. The machine
  was under a load average near 28: files read and allocations are the
  stable figures, the timings are not comparable.

  | per resolve and load | a8be7908 (before) | this commit (after) |
  |---|---|---|
  | files read | 4 | 2 |
  | allocs/op | 686 | 518 |
  | B/op | 45,296 | 35,110 |
  | ns/op | 82,348 | 336,979 |

- index each packages map by folded key for package lookups ([6a84a03](https://github.com/yohimik/dispat/commit/6a84a03fb62eac6023f415d3ab3e22561fb48769)) (by yohimik, Claude Opus 5.5)
  Finding: packageLayers (discover.go:448) asked the root packages map,
  the space's map and every space file's map for each package through
  FoldLookup, which scans the whole map with EqualFold on every miss: O(P *
  K) comparisons per map, and every package misses the maps that do not
  hold its entry.

  Discovery now indexes each map once by the folded key, the root map
  when discovery starts and the space and space-file maps when the space
  is resolved, and folds the package name once per package. The exact key
  is still tried first. Loading refuses two keys of one map that fold
  together, and Fold matches EqualFold, so the index returns the one key
  the scan would: the entry is consumed, labelled and edited under the
  same spelling. TestPackageEntriesFindIsFoldLookup compares the index
  with models.FoldLookup over exact, re-capitalised and unicode spellings
  (final sigma, Kelvin sign, dotted I, micro sign) and missing names.

  The claim is time: the index adds one map per non-empty packages map,
  which the allocation column shows (+14 allocations, +29 KB at 500
  packages).

  go run github.com/yohimik/dispat/tools/testreport bench <name> --
  ./internal/config -run '^$' -bench BenchmarkPackageLayers -benchmem
  -benchtime 20x -count 1, from services/dispat, Apple M5. The machine is
  shared, so timings are indicative.

  | packages | a710f850 (before) | this commit (after) |
  |---|---|---|
  | 100 ns/op | 402,688 | 291,348 |
  | 100 allocs/op | 2,016 | 2,030 |
  | 100 B/op | 208,034 | 212,034 |
  | 500 ns/op | 4,196,677 | 968,958 |
  | 500 allocs/op | 9,450 | 9,464 |
  | 500 B/op | 1,041,108 | 1,070,320 |

- fold package folders once for the output containment checks ([d607cd6](https://github.com/yohimik/dispat/commit/d607cd6c23a419ec863ee504840a83899270ab94)) (by yohimik, Claude Opus 5.5)
  Finding: checkBuildOutputRootsHoldNoPackage (buildoutputs.go:308) folded
  every package's folder again for every declared build output root, and
  isFolderWithin built root+separator on every call: O(R * P) folds and
  concatenations, R = P under a root-level buildOutputs. checkRunOutputRoot
  repeated the per-package fold for every sweep root of every repository.

  The package folders are now folded once and sorted. The folders equal to
  a root and the folders under root+separator are each one contiguous run
  in byte order, found by binary search, and the refusal names the
  smallest package position among them, skipping the root's own package:
  the package the scan in order returned first. The sweep root checks
  share one index across every root. isFolderWithin compares without
  allocating. TestPackageFolderIndexIsEveryPackageAsked compares the index
  and isFolderWithin with the scan and predicate as written, over a root's
  lexical neighbours (dist-old, dist.d), repeated folders and case
  spellings; alloc_test.go pins both checks at 500 packages.

  go run github.com/yohimik/dispat/tools/testreport bench <name> --
  ./internal/config -run '^$' -bench
  'BenchmarkCheckBuildOutputRoots|BenchmarkCheckRunOutputRoots' -benchmem
  -benchtime 20x -count 1, from services/dispat, Apple M5. The machine is
  shared, so allocations are the stable figure and timings are
  indicative. The build-root column was taken at a710f850 and the sweep
  column with the sources of a710f850 (neither file changed in f83ed275).

  | benchmark | before | after (this commit) |
  |---|---|---|
  | CheckBuildOutputRoots 100 allocs/op | 20,116 | 520 |
  | CheckBuildOutputRoots 100 B/op | 834,398 | 53,160 |
  | CheckBuildOutputRoots 100 ns/op | 922,579 | 48,929 |
  | CheckBuildOutputRoots 500 allocs/op | 700,128 | 2,922 |
  | CheckBuildOutputRoots 500 B/op | 32,940,016 | 282,679 |
  | CheckBuildOutputRoots 500 ns/op | 26,610,248 | 273,425 |
  | CheckRunOutputRoots 100 allocs/op | 714 | 418 |
  | CheckRunOutputRoots 100 B/op | 49,568 | 39,552 |
  | CheckRunOutputRoots 100 ns/op | 52,925 | 20,240 |
  | CheckRunOutputRoots 500 allocs/op | 4,316 | 2,420 |
  | CheckRunOutputRoots 500 B/op | 283,808 | 206,863 |
  | CheckRunOutputRoots 500 ns/op | 180,631 | 105,990 |

- ask only the packages that could read an alias tag ([2870533](https://github.com/yohimik/dispat/commit/287053397ce86bb5e349a4fa113ac8505135c757)) (by yohimik, Claude Opus 5.5)
  Finding: the alias-tag readability check (config.go:2227) tried every
  package's release format against every rendered alias, O(P^2 * A)
  ParseVersion calls at about four allocations each, and recompiled the
  alias template on every render.

  Each distinct alias format is now compiled once, and the rendered tags
  are looked up in a gitx.ReleaseReaderIndex: packages keyed by the
  rendered literal-and-name run their format opens with, or closes with
  when the name follows the version, and a format that never spells the
  name answered by its first package. Those runs are byte-exact tests in
  every shape a tag is read in, so the index only skips packages whose
  parse would fail, and it reports the smallest package position that
  parses, which is the package the loop used to return first. The error
  text and the duplicate-alias loop are unchanged.

  TestReleaseReaderIndexIsEveryReaderTried compares the index with every
  reader tried in order over formats spelling the name in the lead, in
  the tail, in the middle and not at all; alloc_test.go pins the check at
  500 packages (2,011,317 allocations before, 6,526 now).

  go run github.com/yohimik/dispat/tools/testreport bench <name> --
  ./internal/config -run '^$' -bench BenchmarkCheckAliasTagsAreWriteOnly
  -benchmem -benchtime 20x -count 1, from services/dispat, Apple M5. The
  machine is shared, so allocations are the stable figure and timings
  are indicative.

  | packages | a710f850 (before) | this commit (after) |
  |---|---|---|
  | 100 allocs/op | 82,114 | 1,164 |
  | 100 B/op | 4,586,385 | 45,848 |
  | 100 ns/op | 2,419,515 | 37,258 |
  | 500 allocs/op | 2,011,351 | 6,526 |
  | 500 B/op | 112,553,836 | 272,976 |
  | 500 ns/op | 67,089,221 | 171,412 |

- stream the rev-list answer into a commit graph with one edge array ([400be3e](https://github.com/yohimik/dispat/commit/400be3ec0bec8c5a22981b75d7f6b95c788beffc)) (by yohimik, Claude Opus 5.5)
  Finding: "commitGraph construction allocates per commit and buffers the whole
  rev-list output" (services/dispat/internal/gitx/gitx.go:1308).

  commitDAG buffered `git rev-list --parents HEAD` in a growing bytes.Buffer,
  copied it into a string, and read it twice, allocating a field slice and a
  parent slice per commit. The answer now streams through gitStream.stdout into
  a builder that reads each line as it arrives: an id is indexed when it is
  first named, as a commit or as a parent, every edge goes into one array with
  a span per commit, and the ids that never had a line of their own (parents a
  shallow clone does not hold) leave the index at the end, so they still go to
  merge-base. The first line naming a commit with parents is still the one
  kept. Indices are no longer dense in line order, which no answer depends on.
  A differential run of 3,000 generated histories, lines shuffled, split into
  random writes, with duplicate root lines and absent parents, gave the same
  index membership and the same isAncestor answer and known flag for every
  pair as the previous two-pass reader. The git invocation and its trace line
  are unchanged; the trace still counts its output bytes.

  BenchmarkLoadCommitGraph, 50,000 commits fed in 64 KiB writes as a pipe
  delivers them, from the bytes git writes to the graph a handle keeps,
  -benchtime=50x -count=3, Apple M5, shared machine: allocations and bytes are
  the stable figures, timings indicative.

  | revision                  | ns/op           | B/op       | allocs/op |
  |---------------------------|-----------------|------------|-----------|
  | 514d4b7d (before)         | 10.15-11.11 ms  | 30,217,856 | 150,295   |
  | this commit (after)       | 5.65-5.73 ms    | 9,071,311  | 50,342    |

  TestAllocationBudget pins the load of 10,000 commits at 10,134 allocations;
  the previous reader makes 30,097 and fails it.

- read a push's porcelain answer once rather than once per ref ([ab4de6b](https://github.com/yohimik/dispat/commit/ab4de6b141bdba5a1ccd6fcaaf16b333ea9e8ddc)) (by yohimik, Claude Opus 5.5)
  Finding: "Porcelain push output is rescanned once per ref, quadratic in refs
  per push" (services/dispat/internal/gitx/transport.go:707).

  PushReleaseRefs and DeleteRemoteBranchesLease looked every ref up with
  findPushStatus, which scans the whole answer, so a push of R refs cost
  O(R^2) line scans; PushReleaseRefs has no batch cap. Both now read the answer
  once into a report by destination ref, keeping the first line of a ref
  mentioned twice exactly as the scan did, and look each ref up in it. The
  outcomes keep the caller's ref order and every error is raised at the same
  ref. pushLeased asks about one ref and keeps the scan. The single-rune flag
  test is the same test spelled without a rune slice. A differential run of
  300,000 generated answers (duplicate refs, multi-byte, invalid and two-rune
  flags) gave the report and the scan identical answers for every ref.

  BenchmarkPushStatusLookup, 1,000 refs in one answer, -benchtime=50x
  -count=3, Apple M5, shared machine: allocations and bytes are the stable
  figures, timings indicative.

  | revision                  | ns/op              | B/op   | allocs/op |
  |---------------------------|--------------------|--------|-----------|
  | 514d4b7d (before)         | 8,991,338-9,761,922 | 0     | 0         |
  | this commit (after)       | 36,162-41,377      | 98,432 | 6         |

  The report is O(R) transient memory, 98 KB for 1,000 refs, in exchange for
  O(R) rather than O(R^2) time. TestAllocationBudget pins its 6 allocations.

- parse the control gitlink history with a cursor and one copy per commit header ([e4471ea](https://github.com/yohimik/dispat/commit/e4471ea5fc47d23405c9c65417701db8b772a4bc)) (by yohimik, Claude Opus 5.5)
  Finding: "Control history parse materialises a field slice and a map bucket
  per commit" (services/dispat/internal/gitx/control_history.go:72).

  parseControlGitlinkHistory no longer splits the whole `git log -z` answer
  into a slice of every field: a cursor walks the NUL-separated fields in place
  and reads them in the same order with the same framing rules and the same
  errors. The kept header strings of a commit share one copy, the raw metadata
  is split without a slice, Files and the commit list are allocated once at
  their size, the two ids of a gitlink share one copy, and Gitlinks is nil for
  a commit without a transition. The planner's two readers (a range and a
  comma-ok lookup in plan/history.go) behave the same on a nil map. A
  differential run of 300,000 generated inputs, malformed ones included,
  against the previous parser gave identical commits and identical error texts.

  BenchmarkParseControlGitlinkHistory, 20,000 commits (12.7 MB input),
  -benchtime=50x -count=3, Apple M5, shared machine: allocations and bytes are
  the stable figures, timings indicative.

  | revision                  | ns/op           | B/op       | allocs/op |
  |---------------------------|-----------------|------------|-----------|
  | 514d4b7d (before)         | 15.03-15.08 ms  | 42,941,712 | 380,022   |
  | this commit (after)       | 14.24-16.27 ms  | 20,960,213 | 180,000   |

  Retained after the parse: 0.42x of the input, down from 0.54x.
  TestAllocationBudget pins 9 allocations per commit; the previous parser
  makes 19 and fails it.

- index only the exports a large merge folds ([7234870](https://github.com/yohimik/dispat/commit/72348701552cf83355861a45da8a0e392d250b28)) (by yohimik, Claude Opus 5.5)
  Review suggestion on the finding "MergeOutputs scans the release's
  output list once per merged name" (release/outputs.go:92). The index of
  7507185d held every output of the release and every export, so a merge
  of a few exports onto a long list built a map of the whole list, and
  BenchmarkMergeOutputs rose 31-48% in bytes over the scan it replaced.

  The index now holds the exports alone: each name's last export. One
  pass over the release overrides the first copy of each exported name,
  then the names it did not carry are appended where their first export
  stands, one at a time, so the list and its capacity are the scan's.
  Onto a release with no outputs, which is how dispat run hands a
  consumer its provider's list, the fold of the exports is the list. Time
  stays O(|outputs| + |exports|) and the transient memory is O(|exports|).

  outputScanLimit drops from 12 to 7, read from the new
  BenchmarkMergeOutputsCrossover (a 6-export point is added here): from
  8 exports the index is no slower onto 100 outputs and faster onto 1000,
  below that the scan is faster, and at 8 or fewer neither allocates.

  go test -bench -benchmem through testreport bench, Apple M5, shared
  machine at load 3.8, the two columns run back to back. Allocations and
  bytes are the stable figures, timings indicative. 33e4a6cb is that tree
  with this commit's benchmark file.

  BenchmarkMergeOutputs, -benchtime 20x:

  | case                 | 33e4a6cb                        | this commit                    |
  |----------------------|---------------------------------|--------------------------------|
  | chain-1-exports-5    | 1154 ns, 2896 B, 6 allocs       | 1542 ns, 2896 B, 6 allocs      |
  | chain-300-exports-5  | 6.57 ms, 41451022 B, 4828       | 6.34 ms, 41451362 B, 4832      |
  | chain-300-exports-20 | 47.75 ms, 245575023 B, 11252    | 40.10 ms, 205835612 B, 8883    |

  chain-1 runs the scan in both columns, so its time is noise.

  BenchmarkMergeOutputsCrossover, index rows, -benchtime 20000x:

  | case                  | 33e4a6cb               | this commit        | scan            |
  |-----------------------|------------------------|--------------------|-----------------|
  | outputs-100, 4        | 1425 ns, 3496 B, 3     | 681 ns, 0 B, 0     | 397 ns, 0 B     |
  | outputs-100, 8        | 1389 ns, 3496 B, 3     | 850 ns, 0 B, 0     | 868 ns, 0 B     |
  | outputs-100, 12       | 1408 ns, 3496 B, 3     | 1166 ns, 456 B, 3  | 1329 ns, 0 B    |
  | outputs-100, 24       | 1542 ns, 6568 B, 3     | 1830 ns, 936 B, 3  | 2769 ns, 0 B    |
  | outputs-1000, 4       | 12395 ns, 54608 B, 5   | 5757 ns, 0 B, 0    | 3567 ns, 0 B    |
  | outputs-1000, 8       | 12482 ns, 54608 B, 5   | 6168 ns, 0 B, 0    | 7903 ns, 0 B    |
  | outputs-1000, 12      | 12568 ns, 54608 B, 5   | 7523 ns, 456 B, 3  | 12487 ns, 0 B   |
  | outputs-1000, 24      | 12645 ns, 54608 B, 5   | 9508 ns, 936 B, 3  | 28977 ns, 0 B   |

  Tested alternatives, same machine: folding the exports into a list
  first and applying it (more bytes per merge), and marking merged names
  instead of deleting them (no measurable difference).

  TestMergeOutputsIndexHoldsOnlyTheExports pins that the index allocates
  the same onto 100 outputs as onto 10000 (it fails on 33e4a6cb: 3
  against 33). TestMergeOutputsIndexAnswersAsTheScanOnDrawnLists compares
  both ways on 200 drawn lists with names repeated in the release and in
  the exports, including a release with no outputs.

- let shouldSkip allocate only once a provider is dead ([54ca66d](https://github.com/yohimik/dispat/commit/54ca66dd4d75bca11641c0934194b26ac35741b7)) (by yohimik, Claude Opus 5.5)
  Follow-up to the review blocker on the admission path
  (release/stagerelation.go:312). Every admission concatenated the
  package's declared providers with its reached ones and made a dead-set
  map sized for the reached list, although nearly every admission finds
  nothing dead and reads neither. shouldSkip now walks the two lists in
  the same order without joining them and makes the map on the first
  dead provider. The answers are the same: same providers, same order,
  same first record-blocked, last bad and last blocking provider, and
  hasCauseOfItsOwn gets the same set whenever it is asked.

  BenchmarkAdmission, go test -bench -benchmem -benchtime 20000x through
  testreport bench, Apple M5, shared machine at load 2.4, the two columns
  run back to back. Allocations are the stable figure, timings
  indicative.

  | case                 | a735d8a0              | this commit       |
  |----------------------|-----------------------|-------------------|
  | gaps-1               | 84 ns, 16 B, 1        | 80 ns, 0 B, 0     |
  | gaps-3               | 94 ns, 48 B, 1        | 88 ns, 0 B, 0     |
  | gaps-8               | 161 ns, 128 B, 1      | 139 ns, 0 B, 0    |
  | gaps-8-after-a-death | 2368 ns, 10035 B, 4   | 1729 ns, 10 B, 0  |

  Against the base code (c7b14d32, 2194 ns, 10024 B, 4 allocs on every
  shape), every admission is now cheaper in time and memory, with or
  without a death. The 10 B after a death is the one-time listing of the
  consumer's closure amortised over the iterations.

  TestPublishOrderAdmitsWithoutAllocatingWhileEveryProviderLives pins
  zero allocations for an admission over live declared and reached
  providers; it fails on a735d8a0.

- ask the skip cascade nothing until a package is dead ([20dc389](https://github.com/yohimik/dispat/commit/20dc389d90deb33579cf1a9696faddaa68f34803)) (by yohimik, Claude Opus 5.5)
  Review blocker on the finding "reachedProviders retains the per-consumer
  closure for the whole run and shouldSkip rescans it on every task"
  (release/executor.go:470, stagerelation.go:312). The lazy closure of
  8c52d013 kept the memory win but made every admission walk each carrying
  gap's memoised list without deduplicating, so a consumer whose gaps
  overlap paid the sum of those lists on every task of every run, which
  is slower than the deduplicated list the base code read.

  The run now records, under mu, that a releasing package failed, was
  skipped or had its records blocked, at the six places a result becomes
  one of those. Until then resolveReachedProviders answers nil without
  looking at the graph, and the closure memo is no longer walked before
  the tasks run: a run without a failure never walks it. Once a package
  is dead, a consumer's closure is listed with Indirect, sorted exactly as
  before, and kept, so each later admission reads the same list the base
  code read. isAnyReachedDead, resolveCarriers and newCascadeReach are
  gone. shouldSkip passes over a live provider, so before any death the
  nil list answers what the full list did.

  BenchmarkAdmission, go test -bench -benchmem -benchtime 20000x through
  testreport bench, Apple M5, shared machine at load 3.6, the three
  columns run back to back. Allocations are the stable figure, timings
  indicative. c7b14d32 and 3fa3bb3d are those trees with this
  benchmark added (only its setup differs, to build each revision's run).

  | case                 | c7b14d32 (base)      | 3fa3bb3d            | this commit          |
  |----------------------|----------------------|---------------------|----------------------|
  | gaps-1               | 2287 ns, 10024 B, 4  | 1239 ns, 16 B, 1    | 54 ns, 16 B, 1       |
  | gaps-3               | 2150 ns, 10024 B, 4  | 3601 ns, 48 B, 1    | 69 ns, 48 B, 1       |
  | gaps-8               | 2157 ns, 10024 B, 4  | 10308 ns, 128 B, 1  | 121 ns, 128 B, 1     |
  | gaps-8-after-a-death | 2194 ns, 10024 B, 4  | 10603 ns, 128 B, 1  | 2366 ns, 10035 B, 4  |

  After a death the admission costs what the base code's did. The bytes
  are shouldSkip's own, which the next commit takes on.

  BenchmarkTaskGraph -benchtime 50x, same machine, 3fa3bb3d against this
  commit: the cascade memo is no longer walked while the graph is built.

  | case      | 3fa3bb3d                       | this commit                    |
  |-----------|--------------------------------|--------------------------------|
  | hub-100   | 0.26 ms, 455244 B, 1816 allocs | 0.26 ms, 433166 B, 1796 allocs |
  | hub-300   | 0.93 ms, 1615398 B, 5073 allocs | 0.86 ms, 1530120 B, 5048 allocs |
  | chain-300 | 0.50 ms, 613594 B, 2490 allocs | 0.52 ms, 591793 B, 2487 allocs |

  These are also the quiet-load timings for 8c52d013, whose message
  carries timings taken at load average 46.

  TestPublishOrderListsTheReachedClosureOnlyOnceAProviderDied now pins
  that nothing is walked or listed before a death (it fails on 3fa3bb3d,
  which walked every consumer's carriers up front) and records the death
  through settleFailure. TestPublishOrderSkipsAReachedConsumerBehindIncompleteRecords
  covers the record-blocked site through the executor. Removing the flag
  from settleFailure or markPublished makes these tests fail. The two
  panic sites stop the run, so the cascade never reads them; they set the
  flag all the same. TestPublishOrderCascadeAnswersAsTheFullClosure
  still compares against the closure listed up front on 60 random
  workspaces.

- list the skip cascade's reached closure only after a death ([4e7b346](https://github.com/yohimik/dispat/commit/4e7b34676bf782c98e75e8ecb9de86c247880ebc)) (by yohimik, Claude Opus 5.5)
  Finding "reachedProviders retains the per-consumer closure for the
  whole run" (release/executor.go:470). Before any task ran, every
  changed consumer's closure over the publication order was unioned,
  sorted and kept for the run: n * m names for n consumers behind one
  unreleased package over m providers, which after the pass-through
  nodes is the whole of what stays quadratic. shouldSkip passes over a
  provider that lives, so the closure only changes its answer once a
  provider in it failed, was skipped or had its records blocked. The
  memoised walk is now taken up front and only read afterwards; an
  admission asks whether anything it reaches is dead, and lists the
  closure, sorted exactly as before, only when something is, once per
  consumer, under the run's lock. The blocker, the W194 sentence and
  DISPAT_BLOCKED_BY are unchanged: TestPublishOrderCascadeAnswersAsTheFull
  Closure compares both answers over 60 drawn workspaces with mixed
  outcomes, and TestPublishOrderListsTheReachedClosureOnlyOnceAProvider
  Died pins that a run where everything lives lists nothing.

  BenchmarkTaskGraph (build the graph and consume it), go test -bench
  -benchmem -benchtime 50x through testreport bench, Apple M5. The machine
  was shared and loaded (load average 46 for the last column), so the
  allocations are the figure to read and the timings are indicative only.

  | case      | f055a944 (base code)  | c47a5b4c (pass-through) | this commit          |
  |-----------|-----------------------|-------------------------|----------------------|
  | hub-100   | 4.11 MB, 5543 allocs  | 1.58 MB, 3518 allocs    | 455.1 kB, 1816 allocs |
  | hub-300   | 32.50 MB, 19986 allocs | 12.52 MB, 11675 allocs | 1.62 MB, 5073 allocs |
  | chain-300 | 685.7 kB, 2789 allocs | 635.3 kB, 2492 allocs   | 614.0 kB, 2490 allocs |
  | time      | 5.56 / 54.0 / 0.99 ms | 0.73 / 4.94 / 0.49 ms   | 1.58 / 15.7 / 12.4 ms (loaded) |

- order through unreleased packages with pass-through nodes ([2fdd3bd](https://github.com/yohimik/dispat/commit/2fdd3bd156bb3eda05b8354bac94e2f35b226794)) (by yohimik, Claude Opus 5.5)
  Finding "Indirect orderings materialised as one task edge per
  (consumer, reached provider) pair" (release/stagerelation.go:132). The
  task graph stated one build edge and one publish edge from every changed
  provider a consumer reaches through packages this run does not release,
  so n consumers behind one unreleased hub over m providers cost 2nm
  scheduler edges, plus a memoised union and a sort per consumer for the
  build index. Each such package now gets a pass-through node per
  ordering, as the build readiness row of the cost table prices it: the
  node waits for the stage of every changed provider it carries the
  ordering from and for the nodes behind it, and its consumers wait for
  the node, one edge per dependency edge.

  The scheduler learns pass-through nodes: never handed out or counted,
  completed in place the moment their last dependency is. The hand-out
  order, which reaches the log and the event stream, is the literal
  graph's exactly. Done numbers every edge of a scheduler that has
  pass-through nodes and hands each readied node out at the number of the
  edge that readied it; the consumer edges are stated in the consumer's
  turn, where the literal edges stood, and the providers' tasks those
  edges registered early are registered at the same place, so the initial
  frontier keeps its insertion order. A graph without pass-through nodes
  keeps the old code path and pays nothing. TestTaskGraphHandsOutTheLiteral
  Order* drains the new graph and the literal one side by side under
  seven completion orders on diamonds, chains through non-building
  packages, the relation and publication fixtures, a hub with and without
  a publish group, and 60 random workspaces, and requires the same
  batches in the same order.

  go test -bench -benchmem through testreport bench, Apple M5, shared
  machine: allocations are the stable figure, timings indicative.

  BenchmarkTaskGraph (build the graph and consume it), -benchtime 50x:

  | case      | f055a944 (base code)            | this commit                   |
  |-----------|---------------------------------|-------------------------------|
  | hub-100   | 5.56 ms, 4.11 MB, 5543 allocs   | 0.73 ms, 1.58 MB, 3518 allocs |
  | hub-300   | 54.0 ms, 32.50 MB, 19986 allocs | 4.94 ms, 12.52 MB, 11675 allocs |
  | chain-300 | 0.99 ms, 685.7 kB, 2789 allocs  | 0.49 ms, 635.3 kB, 2492 allocs |

  BenchmarkTopoSort (the planner's scheduler use), -benchtime 500x:
  f055a944 466 us, 620377 B, 6074 allocs; this commit 375 us, 620376 B,
  6074 allocs.

  What remains of hub-300 is the per-consumer closure the skip cascade
  keeps (finding "reachedProviders retains the per-consumer closure").

- render the settled workspace listing once per closing phase ([7f82f4c](https://github.com/yohimik/dispat/commit/7f82f4c6966e3aa90e7d78c4856416205da6d0eb)) (by yohimik, Claude Opus 5.5)
  Finding "SettledEnv re-renders the whole workspace listing for every
  package that re-runs syncLock" (release/env.go:337). The listing names
  no package and the closing phase reads it over one settled run, yet
  every package's environment rebuilt it: 4P+1 concatenated strings, the
  key map and the owners JSON, P_sync times. SettledEnvs renders it once
  and each package's environment copies it, as a release run already
  does with WorkspaceEnv. The environment each syncLock script receives
  is unchanged byte for byte: its inputs are the plan and the results,
  which the closing loop never writes, and the listing's only diagnostic
  already went to a no-op logger.

  BenchmarkSettledEnv (300 published packages, every one re-running
  syncLock), go test -bench -benchmem -benchtime 50x through testreport
  bench, Apple M5, shared machine: allocations are the stable figure,
  timings indicative.

  | revision              | time/op  | bytes/op | allocs/op |
  |-----------------------|----------|----------|-----------|
  | f055a944 (base code)  | 48.0 ms  | 44.65 MB | 647116    |
  | this commit           | 1.30 ms  | 6.85 MB  | 16211     |

  Touches services/dispat/internal/app/include_sync.go, the one caller.

- index the outputs a large merge folds onto a release ([6c8867a](https://github.com/yohimik/dispat/commit/6c8867a548e2815aa1fd51e8f90b4e1e45a8c69e)) (by yohimik, Claude Opus 5.5)
  Finding "MergeOutputs scans the release's output list once per merged
  name" (release/outputs.go:92). Every incoming export scanned the
  release's whole list, so a merge cost |exports| x |outputs|, and dispat
  run, which merges each provider's accumulated list into its consumer,
  paid O(P^3 k^2) comparisons down a chain of P packages exporting k
  names. A merge of more than 12 exports now looks names up in an index
  built for that one call, holding the first position of each name and
  taking every name it appends, so the resulting list is element for
  element the scan's. A stage's own few exports keep the scan.

  BenchmarkMergeOutputs, go test -bench -benchmem -benchtime 5x through
  testreport bench, Apple M5, shared machine: allocations are the stable
  figure, timings indicative.

  | case                  | f055a944 (base code)         | this commit                  |
  |-----------------------|------------------------------|------------------------------|
  | chain-1-exports-5     | 900 ns, 2896 B, 6 allocs     | 3125 ns, 2896 B, 6 allocs    |
  | chain-300-exports-5   | 151.8 ms, 31.6 MB, 3704 allocs | 6.6 ms, 41.5 MB, 4830 allocs |
  | chain-300-exports-20  | 3373 ms, 165.7 MB, 4755 allocs | 47.9 ms, 245.5 MB, 11250 allocs |

  The added bytes are the per-call index, garbage once the call returns;
  the retained outputs are unchanged. The one-package case runs the same
  code as before, so its time difference is machine noise.

- answer a shallower walk from the deeper one kept for its source ([7b56ab6](https://github.com/yohimik/dispat/commit/7b56ab68760bd04931616d7683ac393a7a94281b)) (by yohimik, Claude Opus 5.5)
  Review suggestion on 0deb7525: a bounded single-source ask whose source
  has no unbounded walk kept was walked again for every new depth and kept
  once per depth, although a deeper bounded walk from the same source over
  the same kinds already held the answer as its prefix.

  The bounded walks now sit in a cache of their own, one per source and
  kinds: the deepest one asked. A shallower ask reads its prefix through
  withinDepth, which already serves the prefix of an unbounded walk. A
  deeper ask walks to its own depth and replaces the kept walk while the
  budget allows it, and otherwise the shallower one stays. The prefix is
  exact for the reason 0deb7525 relies on. walkLiteral is a FIFO
  breadth-first walk, so every level k target is listed before any level
  k+1 target, with the same origin and level whatever the cut. Cutting at
  d' >= d expands every level below d, so the targets up to level d are
  the same, in the same order. TestCachedWalkIsTheLiteralWalk still checks
  random asks over depths 1, 2, 3 and unbounded against walkLiteral.
  TestShallowerAskReadsTheDeeperBoundedWalk pins 2 targets walked for a
  depth-two ask followed by a depth-one ask. The parent walks 3.

  Same machine, -benchtime=5x, through testreport bench. walkTargets,
  allocations and bytes are the stable figures. Timings are indicative,
  because the machine is shared:

  | benchmark                 | metric         | aab12ddd   | this commit |
  |---------------------------|----------------|------------|-------------|
  | ComputeMixedDepthChain/1024 | walkTargets/op | 3,068    | 2,045       |
  |                           | allocs/op      | 75,280     | 74,248      |
  |                           | B/op           | 12,680,380 | 12,336,158  |
  |                           | ns/op          | 5,504,725  | 5,447,167   |
  | ComputeMixedDepthChain/4096 | walkTargets/op | 12,284   | 8,189       |
  |                           | allocs/op      | 300,205    | 296,078     |
  |                           | B/op           | 51,941,785 | 50,565,000  |
  |                           | ns/op          | 26,352,842 | 22,758,125  |
  | ComputeShallowChain/4096  | walkTargets/op | 4,095      | 4,095       |
  |                           | allocs/op      | 181,259    | 181,262     |

  The ShallowChain allocations grow by 1 at 1,024 packages and by 3 at
  4,096. That is the second map, made with the cache and grown beside the
  first.

- drop the attribution's rank sets once releases are attributed ([c684a01](https://github.com/yohimik/dispat/commit/c684a01db99a4fc4728fac697f75c11c8841ab3c)) (by yohimik, Claude Opus 5.5)
  Review suggestion on ca4dcba7: the composed attribution keeps one rank
  bitset per shared window (about C/8 bytes each), the control
  repository's rank set, the merge scratch and the per-commit author ids
  on the computation, and nothing reads them after collectReleaseAuthors.
  They stayed live through the provider updates, the owed boundaries and
  the plan's emission. collectReleaseAuthors now releases them when the
  last release is attributed. The authorCandidates comment now says it is
  the one commitSet written after it is built. TestReleaseAuthorsDropTheirScratch
  fails on the parent.

  At 50,000 commits and 93 windows that is about 0.6 MiB of rank sets and
  0.2 MiB of author ids freed early. Total bytes allocated cannot move, and
  did not. The sampled peak is indicative. The allocation deltas of 1 to 8
  are run-to-run noise: MergedHistory composed measured 134,473 at
  ca4dcba7 and 134,477 at 7bc931ff, which share this path.

  Same machine, -benchtime=3x, through testreport bench. Allocations and
  bytes are the stable figures. Timings and the sampled peak heap are
  indicative, because the machine is shared:

  | benchmark                      | metric       | 7bc931ff    | this commit |
  |--------------------------------|--------------|-------------|-------------|
  | ComputeRealHistory composed/50k| peakHeap_MiB | 53.01       | 46.72       |
  |                                | retained_MiB | 3.366       | 3.367       |
  |                                | allocs/op    | 363,661     | 363,669     |
  |                                | B/op         | 86,476,906  | 86,541,616  |
  |                                | ns/op        | 489,380,472 | 497,019,570 |
  | ComputeRealHistory composed/10k| peakHeap_MiB | 9.559       | 8.797       |
  |                                | allocs/op    | 78,611      | 78,612      |
  | ComputeMergedHistory composed  | peakHeap_MiB | 34.57       | 34.04       |
  |                                | allocs/op    | 134,477     | 134,481     |
  |                                | B/op         | 42,716,357  | 42,753,197  |

  ca4dcba7's MergedHistory composed BEFORE column was taken at 0548960b.
  Retaken at its parent, -benchtime=5x on the same machine, from a git
  archive of bc7c967e and in the worktree at ca4dcba7:

  | ComputeMergedHistory composed | bc7c967e   | ca4dcba7   |
  |-------------------------------|------------|------------|
  | allocs/op                     | 134,213    | 134,473    |
  | B/op                          | 42,632,742 | 42,676,312 |
  | peakHeap_MiB                  | 34.65      | 33.81      |
  | ns/op                         | 46,363,650 | 35,070,933 |

- keep only the link evidence subjects a boundary looks up ([889f8fd](https://github.com/yohimik/dispat/commit/889f8fd58e30b3e2832b614aa835e55bd911f491)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone, and the reviewer's equivalence
  blocker on 63476f57): linkEvidence.index kept the subject of every
  release tag of every package for the whole plan, although a boundary
  only looks up a package's stable and newest tag.

  The read is unchanged. Every tag's commit still goes to the one subject
  read per repository, so a commit the repository cannot log still stops
  the plan with the same error, and the debug line still counts every
  subject read. Only the subjects of the stable and newest tags are
  interned and kept. resolve looks a subject up under the repository name
  the index stored it under and a boundary tag's commit, and every such
  key is kept, so every lookup gets the answer it got before.
  TestLinkEvidenceRefusesAnUnloggableOlderRelease fails on 63476f57, where
  the older release's commit was not read.
  TestLinkEvidenceKeepsOnlyTheBoundarySubjects pins four revisions read and
  two subjects kept; it fails on the parent, which keeps four.

  Same machine, -benchtime=5x, through testreport bench. Revisions,
  allocations and bytes are the stable figures. Timings are indicative,
  because the machine is shared:

  | benchmark                         | metric          | 36a0ad9d  | this commit |
  |-----------------------------------|-----------------|-----------|-------------|
  | LinkEvidenceIndex (64 x 256 tags) | revisions/op    | 16,384    | 16,384      |
  |                                   | subjects kept*  | 16,384    | 64          |
  |                                   | allocs/op       | 33,127    | 361         |
  |                                   | B/op            | 7,254,288 | 3,342,552   |
  |                                   | ns/op           | 5,684,608 | 3,978,842   |

  * not a benchmark metric: one per indexed revision before, one per
  package here (stable and newest are the same tag in this workload), as
  TestLinkEvidenceKeepsOnlyTheBoundarySubjects pins on a smaller line.

- read link evidence subjects for every release tag again ([bb27084](https://github.com/yohimik/dispat/commit/bb270840cf30e1326afbb45eb09534df85fbf3f2)) (by yohimik, Claude Opus 5.5)
  63476f57 asked the subject read about the stable and newest tag of each
  package only. That is not the same work made cheaper. CommitSubjects is
  one `git log --no-walk` over every revision it is given, and each one has
  to resolve. A release tag whose commit the repository cannot log (a
  pruned or shallow object, or a tag that peels to a non-commit) used to
  stop the plan with "reading repository X release subjects". With the
  smaller read set it planned instead, and the debug line counted fewer
  revisions. CCME section 17.2 holds an optimised plan to the literal
  reading on every input, and that includes the inputs it refuses, so the
  read set goes back to every tag. The next commit keeps the saving that
  is equivalent: it retains only the subjects a boundary looks up.

  Reverts: 63476f574ee51f527216ab5be5a8754069dc844f

- attribute a composed window from its windows, not the union ([6d8e8ed](https://github.com/yohimik/dispat/commit/6d8e8ed2fe447f30314dbfac49cd9e0cb7b95b79)) (by yohimik, Claude Opus 5.5)
  Finding (contested on equivalence): in a composed workspace
  collectWindowAuthors visited every commit of the union for each window
  identity, O(identities x C), where the single-history path visits the
  window alone. The refuting vote showed why merging the package's
  windows is not enough: a source package's control-repository keys are
  decided by the control rule alone, so a fresh control window from an
  older published boundary holds commits the rule rejects, and the rule
  admits control commits no window holds.

  The attribution now visits a superset of what inWindow can admit: the
  commits of the shared windows the package was attached from, each
  window's ranks built once and shared by every package released at it,
  plus, for a package outside the control repository, every control
  commit of the union. Each candidate, in rank order, still has to pass
  the same test the union pass applied (the repository is reachable and
  inWindow admits the key), so the commits attributed, their order, the
  ancestry questions asked of control commits and the lists are those of
  the pass over the union. TestComposedAttributionVisitsTheWindowsNotTheUnion
  compares every package's lists with that pass on a merged history and
  on the vote's case, a source package whose provider lives in the
  control repository with a published control boundary older than its
  stable one; dropping the inWindow test fails it there. It also pins the
  commits examined below half of a union pass per package. The window and
  control rank sets and the merge scratch are computation fields
  (plan.go); mergedGit now reports its commits' authors.

  Same machine; AuthorScans, allocations and bytes are the stable
  figures, timings and the sampled peak heap indicative:

  | benchmark (-benchtime)              | metric         | bc7c967e    | this commit |
  |-------------------------------------|----------------|-------------|-------------|
  | ComputeRealHistory composed/50k (3x)| AuthorScans/op | 741,056     | 214,965     |
  |                                     | allocs/op      | 363,505     | 363,672     |
  |                                     | B/op           | 86,356,648  | 86,534,528  |
  |                                     | ns/op          | 518,890,153 | 503,022,597 |
  | ComputeMergedHistory composed (5x)  | ns/op          | 44,018,800* | 32,635,233  |
  |                                     | B/op           | 42,490,524* | 42,686,545  |

  * taken at 0548960b; the commits since change no composed path there.

  214,965 is what the same repository planned as one history examines
  (shape=bounded). The cost is a rank set per shared window, about 6 KiB
  each at 50,000 commits, held until the plan is computed.

- identify each commit's author once per plan ([0e726e0](https://github.com/yohimik/dispat/commit/0e726e083438338e9a13619e98521e5eaa888f3d)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): the window attribution built an
  Author per visited commit, folded its email into the dedup key and
  probed two string-keyed maps it allocated per window identity, so the
  same commit's author was folded and hashed again for every window that
  holds it.

  authorOf interns the folded key, the same Author.key, to a plan-wide id
  the first time a commit is attributed and keeps it by commit rank; each
  attribution then marks the ids it has listed in two generation-stamped
  arrays shared by every attribution of the plan, so starting one costs
  neither a clear nor an allocation. Two commits get one id exactly when
  their keys are equal, the Author listed is still the visited commit's
  own spelling, the visiting order is unchanged and containedInBaseline is
  still asked on every visit, so WindowAuthors and FreshWindowAuthors are
  the same lists. TestWindowAttributionFoldsEachCommitsAuthorOnce pins a
  second visit of a commit with a mixed-case address at zero allocations
  (Fold allocated on every visit before). The id table and the marks are
  new fields of the computation in plan.go.

  Same machine, -benchtime=3x; allocations and bytes are the stable
  figures, timings indicative (shared machine):

  | ComputeRealHistory/50k | metric    | 27298330    | this commit |
  |------------------------|-----------|-------------|-------------|
  | whole                  | allocs/op | 895,443     | 894,826     |
  |                        | B/op      | 195,200,277 | 195,232,285 |
  |                        | ns/op     | 749,790,222 | 703,598,736 |
  | bounded                | allocs/op | 259,830     | 259,217     |
  |                        | B/op      | 52,190,312  | 52,068,213  |
  |                        | ns/op     | 482,813,195 | 435,295,569 |
  | composed               | allocs/op | 364,118     | 363,505     |
  |                        | B/op      | 86,497,426  | 86,356,648  |
  |                        | ns/op     | 558,856,444 | 518,890,153 |

  AuthorScans/op is unchanged (192,366, 214,965 and 741,056): the visits
  are the same, each is cheaper. The composed scan of the whole union per
  identity is a separate finding.

- hand releases only the unit marks they name ([166747f](https://github.com/yohimik/dispat/commit/166747f5b29a48fdcd7f9b1d7ef71dcdeaf8a57f)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): finalise gave every release the
  computation's unitAuthors and unitCommits maps, which hold every valid
  unit of the union, so a returned plan kept every parsed message of the
  history alive (49 of 53 MiB at 50,000 commits) although its readers only
  look units up by keys a release already holds.

  After the versions and the window attribution, shareUnitMarks builds one
  pair of maps holding the units some release names in Units, Corrects or
  SuppressedNotes, copied from the computation's, and hands that pair to
  every release. AuthorsFor, UnitCommit, the digest and the changelog read
  the maps by those keys alone and never range them, so every answer is
  the same; the computation keeps its own maps for the fixed-group
  re-measure. TestReleasesKeepOnlyTheUnitsTheyName pins a three-commit
  history at one kept unit (the old maps held three).

  The parse results themselves are not held longer than needed: a one-unit
  message's Result is the same allocation as its unit, which the plan
  keeps, so releasing it earlier than resolve does would free nothing.

  Same machine, -benchtime=3x; retained heap, allocations and bytes are
  the stable figures, timings and the sampled peak heap indicative:

  | ComputeRealHistory/50k | metric       | de0d1ce2 | 63476f57-era* | this commit |
  |------------------------|--------------|----------|---------------|-------------|
  | whole                  | retained_MiB | 53.15    | 53.15         | 4.18        |
  | bounded                | retained_MiB | 12.69    | 12.69         | 3.50        |
  | composed               | retained_MiB | 12.34    | -             | 3.37        |

  * retained_MiB was 53.15 / 12.69 at every commit of this series before
  this one (measured at 22d2a15d, ab94449e and 59856de3).

- read link evidence subjects for the boundary tags only ([38077c5](https://github.com/yohimik/dispat/commit/38077c56b50be1bbd8f1efb5887ee450b413c6f2)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): linkEvidence.index passed the commit
  of every release tag of every package to one subject read per
  repository and kept every subject for the plan, although boundaries are
  asked only for a package's stable and newest tags.

  index now asks about those two tags' commits per package. A repository
  is read exactly when it was before, once whenever one of its packages
  has a tag, so LinkReads and the missing-reader error are unchanged, and
  every subject resolve looks up is still indexed. The only observable
  difference is the debug line's revision count, and that a broken commit
  behind a release tag no boundary uses no longer fails the read, which is
  the literal reading's answer. TestLinkEvidenceReadsOnlyTheBoundaryTags
  pins a four-tag line at two revisions in one read.

  Same machine, -benchtime=5x; revisions, allocations and bytes are the
  stable figures, timings indicative:

  | benchmark                         | metric       | de0d1ce2  | this commit |
  |-----------------------------------|--------------|-----------|-------------|
  | LinkEvidenceIndex (64 x 256 tags) | revisions/op | 16,384    | 64          |
  |                                   | allocs/op    | 33,125    | 153         |
  |                                   | B/op         | 7,252,204 | 27,208      |
  |                                   | ns/op        | 4,551,508 | 16,775      |

- index the fleet's link peers once per plan ([589f320](https://github.com/yohimik/dispat/commit/589f3207770e2dd3adac551fa1eb719892b3753c)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): linkRoute's breadth-first search
  called linkNeighbours for every repository it dequeued, and each call
  sorted every history name, scanned every history's links and sorted the
  result: O(Q^2 log Q) per route, and projectSince routes to every
  repository.

  The peers of every repository are now listed in one pass over the
  histories in name order, the first time a route is asked for, and kept
  on the computation (a new linkPeers field in plan.go): a history's own
  links in name order, and the name of every other history whose links
  name it, met in history order, each name kept in the spelling met first
  and the list ordered by folded name. That is what the scan found for
  each repository, so every route, and every diagnostic that names a hop,
  is unchanged; TestLinkPeersAreTheScanOfEveryHistory checks the index
  against the scan over 300 random fleets with one-sided links, case
  variants and self links. A route is then a search over the index.

  Same machine, -benchtime=5x; allocations and bytes are the stable
  figures, timings indicative:

  | benchmark                    | metric    | de0d1ce2   | this commit |
  |------------------------------|-----------|------------|-------------|
  | LinkRoute/repositories=16    | allocs/op | 780        | 323         |
  |                              | B/op      | 57,753     | 22,113      |
  |                              | ns/op     | 163,833    | 39,200      |
  | LinkRoute/repositories=64    | allocs/op | 12,756     | 3,255       |
  |                              | B/op      | 2,896,860  | 397,089     |
  |                              | ns/op     | 10,043,650 | 227,683     |

  The app's planLinks and config.Workspace.LinkRoute have the same shape
  and are outside this change.

- join each diagnostic's digest sort key once ([5c640db](https://github.com/yohimik/dispat/commit/5c640db278e325f969025714731995e2789acdd3)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): canonicalDiagnostics sorted with a
  comparator that joined the four key fields of both operands on every
  comparison, about 2 D log D short-lived strings per digest.

  Each diagnostic's key is joined once beside it and sort.Slice compares
  the stored keys: the same comparison results in the same sequence, so
  the same permutation and the same canonical document, ties and fields
  holding the separator included. TestCanonicalDiagnosticsSortByTheJoinedKey
  checks the order against the per-comparison definition over 300 random
  lists with duplicates and NUL-bearing fields, and pins 64 diagnostics at
  72 allocations (measured 69).

  Same machine, -benchtime=5x; allocations and bytes are the stable
  figures, timings indicative:

  | benchmark                         | metric    | de0d1ce2   | this commit |
  |-----------------------------------|-----------|------------|-------------|
  | CanonicalDiagnostics/5000         | allocs/op | 126,956    | 5,005       |
  |                                   | B/op      | 6,421,512  | 969,240     |
  |                                   | ns/op     | 4,155,183  | 787,667     |
  | CanonicalDiagnostics/50000        | allocs/op | 1,688,282  | 50,008      |
  |                                   | B/op      | 84,240,552 | 9,612,304   |
  |                                   | ns/op     | 56,636,808 | 11,412,733  |

- read a group member's direct contributions off its units ([740df4b](https://github.com/yohimik/dispat/commit/740df4b38649932e55d93eef5c276c9b25937a16)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): directBumps appended a
  groupContrib{key, bump} per admitted (unit, package) for every package,
  under exactly the guards that append the unit to rel.Units, although
  only the fixed-group aggregate (groupFresh) reads it and the same pairs
  are rel.Units' commits (unitCommits) and bumps.

  groupFresh now walks rel.Units, reading each unit's commit from
  unitCommits and its bump from the unit: the same (commit, bump) sequence
  in the same order, so the same ancestry questions are asked and the
  group's version is unchanged. The ownContribs map and the groupContrib
  type are gone (fixedgroup.go, plan.go). The fixed-group suites pass
  unchanged.

  Same machine, -benchtime=5x; allocations and bytes are the stable
  figures, timings indicative:

  | benchmark                         | metric    | 59856de3   | this commit |
  |-----------------------------------|-----------|------------|-------------|
  | ComputeGroup/fixed (200 members)  | allocs/op | 3,690      | 3,685       |
  |                                   | B/op      | 746,100    | 735,108     |
  | ComputeGroup/fixedSparse          | allocs/op | 2,075      | 2,071       |
  |                                   | B/op      | 628,947    | 619,041     |
  | ComputeMergedHistory single       | allocs/op | 78,012     | 77,489      |
  |                                   | B/op      | 17,498,083 | 17,411,212  |
  | ComputeMergedHistory composed     | allocs/op | 134,710    | 134,187     |

  The parent column was taken in this worktree with the change stashed;
  the base revision has no separate figure for ComputeGroup.

- resolve scope-sets without filtered copies of their terms ([32c1b16](https://github.com/yohimik/dispat/commit/32c1b169bc8f37f7a91cc2acf568abd22a79b93e)) (by yohimik, Claude Opus 5.5)
  Findings: scope-set resolution allocates per unit, one map and two
  slices of it needlessly (scope.go:64, contested on size alone), and the
  scope-set accessors and report strings allocate per unit (scope.go:51,
  refuted on size and on the equivalence of a single-pass sketch).

  ScopeSet.Includes and Excludes each copied the terms into a new slice,
  three times per resolution and once more in the files pre-pass
  (isScopeSetDerived in files.go). Resolution now reads the terms in two
  passes over the written set, inclusions and then exclusions, which is
  the order the copies gave: every inclusion is still expanded before any
  exclusion, so W134 lists the inclusions' empty globs first whatever
  order the terms were written in, the property the refuting vote showed a
  single pass would break. TestScopeSetExpandsInclusionsBeforeExclusions
  pins that order. reportScope builds its location text only when there
  is a diagnostic to carry it. The exclusion set stays a local the
  compiler keeps on the stack, so nothing else allocates.
  TestScopeSetResolutionAllocatesOnlyItsResult pins a three-term
  resolution at 2 allocations (the old code made 5).

  Same machine; allocations and bytes are the stable figures, timings and
  the sampled peak heap indicative:

  | benchmark (-benchtime)              | metric    | de0d1ce2    | ab94449e    | this commit |
  |-------------------------------------|-----------|-------------|-------------|-------------|
  | ComputeRealHistory whole/50k (3x)   | allocs/op | 1,321,552   | 1,029,763   | 895,773     |
  |                                     | B/op      | 228,552,176 | 203,435,200 | 194,858,202 |
  | ComputeRealHistory bounded/50k (3x) | allocs/op | 359,262     | 291,277     | 260,174     |
  |                                     | B/op      | 59,745,450  | 53,838,024  | 51,847,040  |
  | ComputeMergedHistory single (5x)    | allocs/op | 117,515     | 87,825      | 78,013      |
  | ComputeMergedHistory composed (5x)  | allocs/op | 174,211     | 144,520     | 134,715     |

- allocate a one-unit commit's unit records together ([2367e63](https://github.com/yohimik/dispat/commit/2367e63bf14691ee25473a9e05259bbdef72f85a)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): resolveCommit made three slices of
  len(units) per commit, scope-sets, bump axes and channel axes, and
  resolved the channel axis of every non-cancel unit although at depth 0
  with no scope footer that record is inert and every reader skips it.

  A one-unit commit, nearly every commit, now takes its three records from
  one allocation; others make the three slices as before. The channel axis
  is resolved only when its depth is set or a Propagate-Scope or
  Propagate-Channel-Scope footer is written, the cases where resolution
  can produce a live record or a diagnostic; otherwise the zero record,
  inert by depth 0, stands in. The readers in propagate.go and history.go
  test inert() before anything else, so the plan is unchanged.
  TestOneUnitCommitAllocatesItsRecordsOnce pins the one allocation (the
  old code made three).

  Same machine; allocations and bytes are the stable figures, timings and
  the sampled peak heap indicative:

  | benchmark (-benchtime)              | metric    | de0d1ce2    | 22d2a15d    | this commit |
  |-------------------------------------|-----------|-------------|-------------|-------------|
  | ComputeRealHistory whole/50k (3x)   | allocs/op | 1,321,552   | 1,129,757   | 1,029,763   |
  |                                     | B/op      | 228,552,176 | 203,834,029 | 203,435,200 |
  | ComputeRealHistory bounded/50k (3x) | allocs/op | 359,262     | 314,442     | 291,277     |
  |                                     | B/op      | 59,745,450  | 53,931,080  | 53,838,024  |
  | ComputeMergedHistory single (5x)    | allocs/op | 117,515     | 97,588      | 87,825      |
  | ComputeMergedHistory composed (5x)  | allocs/op | 174,211     | 154,288     | 144,520     |

- build a kind set once per configured kind list ([d70f8ab](https://github.com/yohimik/dispat/commit/d70f8aba238036666ca4737ead3e7a3f7e9a1593)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): unitPropagation and
  unitChannelPropagation each called kindSet(d.Kinds) for every unit,
  building a fresh map, although Directives.Kinds aliases the parser's one
  configured list, so every unit of a parser got an identical map and kept
  it in rec.propagations and rec.channelPropagations for the plan.

  sharedKindSet builds the set once per list, keyed by where the list
  lives and its length, and hands every unit the same read-only map. Every
  reader only looks kinds up or, in kindsCacheKey, lists them sorted, so
  walks, cache keys and the plan are unchanged; a nil list stays every
  kind and a present empty one stays none. TestSharedKindSetIsBuiltOncePerList
  pins a second unit's lookup at zero allocations. The memo is a new field
  of the computation in plan.go.

  Same machine; allocations, bytes and heap are the stable figures,
  timings indicative:

  | benchmark (-benchtime)          | metric       | de0d1ce2    | this commit |
  |---------------------------------|--------------|-------------|-------------|
  | ComputeRealHistory whole/50k (3x)   | allocs/op    | 1,321,552   | 1,129,757   |
  |                                 | B/op         | 228,552,176 | 203,834,029 |
  |                                 | peakHeap_MiB | 134.0       | 124.6       |
  | ComputeRealHistory bounded/50k (3x) | allocs/op    | 359,262     | 314,442     |
  |                                 | B/op         | 59,745,450  | 53,931,080  |
  |                                 | peakHeap_MiB | 33.11       | 27.48       |
  | ComputeMergedHistory single (5x)    | allocs/op    | 117,515     | 97,588      |
  |                                 | B/op         | 20,857,641  | 18,162,926  |
  | ComputeMergedHistory composed (5x)  | allocs/op    | 174,211     | 154,288     |
  |                                 | B/op         | 45,923,768  | 43,275,216  |

  The earlier commits of this series change the walks only, which these
  histories make few of: 91704a44's MergedHistory figures (116,108 and
  172,805 allocs/op) put this commit's share at about 18,500 allocations
  per plan there.

- order a release's contributions by counting providers ([1265348](https://github.com/yohimik/dispat/commit/1265348cc099c93b2cabb927925c902923be7edf)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): every release's Sources was
  sort.SliceStable'd by provider, O(Z log Z) comparisons and O(Z log^2 Z)
  swaps, and dedupeProviders then built a map and sorted the distinct
  providers again for DueTo.

  Contributions already in provider order, the common case of one
  provider, are kept as they are and only their distinct providers listed.
  Otherwise the contributions are counted per provider, the k distinct
  providers sorted once, and each contribution placed after those of the
  providers before it, in the order it was made: O(Z + k log k), and the
  sorted provider list is DueTo. That is the order a stable sort by
  provider gives, ties included; TestContributionsOrderAsAStableSortByProvider
  checks it against sort.SliceStable on 500 random lists and pins the
  one-provider case at one allocation. The propagation unit tests move to
  propagate_test.go beside it.

  Same machine, -benchtime=5x; allocations and bytes are the stable
  figures, timings indicative:

  | benchmark                    | metric    | de0d1ce2   | 15a3aa04   | this commit |
  |------------------------------|-----------|------------|------------|-------------|
  | ComputeDependencyGraph/256   | allocs/op | 7,145      | 7,114      | 6,858       |
  | ComputeDependencyGraph/4096  | B/op      | 23,448,048 | 21,974,227 | 21,875,992  |
  |                              | allocs/op | 109,499    | 109,412    | 105,317     |
  | ComputeMergedHistory/single  | allocs/op | 117,515    | -          | 116,108     |
  | ComputeMergedHistory/composed| allocs/op | 174,211    | -          | 172,805     |

  The MergedHistory column at de0d1ce2 includes the earlier walk commits'
  share of the difference; it was not taken at 15a3aa04.

- answer a one-source unit's reaching set without a map ([e799e67](https://github.com/yohimik/dispat/commit/e799e67193e15e967a86afe3833eb5e4d3b14416)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): for a unit over one package
  reachingSources built a map with one entry per walked target, every
  entry the same one-element list, which the target loop then looked up
  once per target.

  The answer is now a reachingSet: the one sorted source list for every
  target when the unit has a single source, the per-target map otherwise.
  Every target receives the same list it did, so admissions, Sources
  records and W208 are unchanged; the multi-source path is the same walk
  per source. TestOneSourceReachesEveryTargetWithoutAnIndex pins the
  one-source answer at one allocation, the source's name.

  Same machine, -benchtime=5x; allocations and bytes are the stable
  figures, timings indicative:

  | benchmark                   | metric    | de0d1ce2      | b18704ca   | this commit |
  |-----------------------------|-----------|---------------|------------|-------------|
  | ComputeDependencyGraph/4096 | B/op      | 23,448,048    | 22,367,833 | 21,974,227  |
  |                             | allocs/op | 109,499       | 109,430    | 109,412     |
  | ComputeChainTopology/4096   | B/op      | 1,698,456,033 | 40,338,465 | 38,699,353  |
  |                             | allocs/op | 4,609,883     | 254,966    | 246,774     |

- queue a literal walk's targets in its own output ([be76820](https://github.com/yohimik/dispat/commit/be76820de07a580ed695c5e0d16e4264f42f86da)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): walkLiteral kept an origin map and a
  second queue slice beside its output, five hashed map operations and
  two appends per discovered target, although every queued entry already
  carries its origin and the queue after the sources is exactly the
  output in output order.

  The walk now expands the sources and then reads its own output by index
  as the queue, crediting each target with the source of the entry it was
  reached from. The same targets are discovered in the same order with the
  same source and level, and the trace line names the same origin.
  TestLiteralWalkAllocatesItsOutputAndSeenSet pins a 63-target chain walk
  at 20 allocations (measured 16; the old code made 89).

  Same machine, -benchtime=5x; allocations and bytes are the stable
  figures, timings indicative:

  | benchmark                  | metric    | de0d1ce2      | 0deb7525   | this commit |
  |----------------------------|-----------|---------------|------------|-------------|
  | ComputeChainTopology/4096  | B/op      | 1,698,456,033 | 40,730,585 | 40,338,465  |
  |                            | allocs/op | 4,609,883     | 263,156    | 254,966     |
  | ComputeShallowChain/4096   | B/op      | 1,696,541,068 | 38,127,096 | 37,735,004  |
  |                            | allocs/op | 4,589,440     | 242,665    | 234,476     |
  | ComputeDependencyGraph/4096| B/op      | 23,448,048    | 23,448,024 | 22,367,833  |
  |                            | allocs/op | 109,499       | 109,499    | 109,430     |

  The walk cache commit before this one removed the quadratic walks, so
  what remains here is the constant on the walks still made.

- walk a bounded single-source ask to its own depth ([d5faf32](https://github.com/yohimik/dispat/commit/d5faf328f255e6f13c52087bab27d60160efbbfc)) (by yohimik, Claude Opus 5.5)
  Finding (contested on size alone): a depth-bounded request from one
  source computed and cached that source's unbounded reach and returned
  its prefix, so P units written '^' on a chain cost Theta(P^2) targets
  where the literal reading reaches P - 1 (appendix B.7a's cost
  workload). compose took the same route for each of its sources.

  A bounded ask now reads the prefix of the source's unbounded walk only
  when that walk is already kept; otherwise it walks to its own depth and
  keeps the result under the source, depth and kinds, charged to the same
  budget. A breadth-first walk cut off at depth d lists levels 0..d in the
  order the unbounded walk does, so every answer is the literal walk;
  TestCachedWalkIsTheLiteralWalk checks every route against walkLiteral
  and TestBoundedWalkWalksItsOwnDepth pins one walked target for a '^'
  ask on a chain. The spill flag, which only routed bounded asks after
  the budget was exceeded, is gone.

  Same machine, -benchtime=5x; allocations, bytes and walkTargets are the
  stable figures, timings indicative (the machine is shared):

  | benchmark                    | metric         | de0d1ce2      | this commit |
  |------------------------------|----------------|---------------|-------------|
  | ComputeShallowChain/1024     | walkTargets/op | 523,776       | 1,023       |
  |                              | B/op           | 203,698,360   | 9,412,268   |
  |                              | allocs/op      | 621,077       | 60,890      |
  |                              | peakHeap_MiB   | 52.06         | 6.32        |
  |                              | ns/op          | 73,985,983    | 5,902,892   |
  | ComputeShallowChain/4096     | walkTargets/op | 4,196,055     | 4,095       |
  |                              | B/op           | 1,696,541,068 | 38,127,096  |
  |                              | allocs/op      | 4,589,440     | 242,665     |
  |                              | peakHeap_MiB   | 361.3         | 26.62       |
  |                              | ns/op          | 569,861,675   | 15,864,750  |
  | ComputeChainTopology/1024    | B/op           | 204,299,246   | 10,008,918  |
  |                              | allocs/op      | 626,202       | 66,010      |
  |                              | peakHeap_MiB   | 54.10         | 6.96        |
  | ComputeChainTopology/4096    | B/op           | 1,698,456,033 | 40,730,585  |
  |                              | allocs/op      | 4,609,883     | 263,156     |
  |                              | peakHeap_MiB   | 344.9         | 25.44       |
  |                              | ns/op          | 569,956,708   | 17,302,542  |

  de0d1ce2 is the base revision 3d5129a1 with the benchmarks and the
  walkTargets counter added. BenchmarkComputeDependencyGraph is unchanged
  (109,499 allocs/op at 4096 before and after).

- read control windows off one listing of the control history ([615f988](https://github.com/yohimik/dispat/commit/615f9882d6786c92ec7d12ba63e16c2340cefb8d)) (by yohimik, Claude Opus 5.5)
  Finding (refuted on size, the fix small and safe): each control window
  re-walks the control graph and copies the remaining history as
  gitx.Commit values.

  The control inventory is listed as commits once, when its parent graph
  is indexed, and a control window is that listing with the boundary's
  ancestor closure left out, the same closure walk as before, which load
  reads in place as it reads a union walk's windows. No window copies the
  history any more; the whole-history control window, which every plan
  with control intent loads, was such a copy and is now the listing
  itself. Windows, their order and their keys are unchanged; the window
  tests read the same commits through a test helper that applies the
  exclusion.

  BenchmarkControlWindows (20,000 control commits, 64 windows; the loop
  now takes each window's size off its exclusion set where it took the
  copy's length), -benchtime=20x, same machine (timings indicative):

  | metric    | c7b14d32   | this commit |
  |-----------|------------|-------------|
  | B/op      | 12,357,469 | 6,726,218   |
  | allocs/op | 80,265     | 80,266      |
  | ns/op     | 8,729,992  | 5,810,906   |

  BenchmarkComputeFleetSnapshot repositories=16 is unchanged by this
  commit (13,361,364 B/op, 114,296 allocs/op): its control history is 256
  commits.

  The walk per boundary stays: CCME 13.11 accepts a walk per boundary,
  and the boundaries are few.

- read composed union windows in place and intern keys unbuilt ([169cf10](https://github.com/yohimik/dispat/commit/169cf1083bb44818607e7b40559e9c868c364df8)) (by yohimik, Claude Opus 5.5)
  Finding (refuted on size alone, the fix small and safe): composed
  pending windows are materialised as per-boundary commit copies and
  qualified-key strings.

  A window its repository's union walk read is now indexed straight off
  the walk, skipping what its boundary excludes, instead of being copied
  into a listing of its own first. A commit's qualified key is spelled
  into a buffer the window index reuses and looked up there; only a key
  no window has interned yet is built as a string. Most commits of a
  window are in another window of the same repository, so a window costs
  its key list and membership set and nothing per commit it shares. The
  keys, their order and every window are unchanged.
  TestOverlappingWindowsShareTheirKeys pins a second window over 400
  indexed commits at 13 allocations (the old code made 413).

  Same machine, shared with other agents: allocations, bytes and heap are
  the stable figures, timings indicative.

  BenchmarkComputeRealHistory, shape=composed, -benchtime=3x:

  | commits | metric       | c7b14d32    | previous commit | this commit |
  |---------|--------------|-------------|-----------------|-------------|
  | 10000   | allocs/op    | 205,276     | 166,390         | 97,757      |
  | 10000   | B/op         | 36,234,026  | 30,608,658      | 18,519,394  |
  | 10000   | peakHeap_MiB | 13.56       | 12.10           | 12.15       |
  | 50000   | allocs/op    | 1,083,257   | 885,977         | 463,567     |
  | 50000   | B/op         | 193,292,736 | 166,824,170     | 94,098,901  |
  | 50000   | peakHeap_MiB | 78.61       | 70.49           | 45.73       |
  | 50000   | retained_MiB | 12.43       | 12.34           | 12.34       |

  BenchmarkComputeMergedHistory composed=true and FleetSnapshot,
  -benchtime=20x:

  | case                        | metric    | c7b14d32    | this commit |
  |-----------------------------|-----------|-------------|-------------|
  | MergedHistory composed=true | allocs/op | 520,468     | 174,212     |
  | MergedHistory composed=true | B/op      | 105,900,652 | 45,937,552  |
  | FleetSnapshot repos=16      | allocs/op | 118,867     | 114,296     |

  The membership maps themselves stay: replacing them with rank sets
  changes the composed windows' type for every reader of windowRefs.

- answer the cancellation predicates from per-package masks ([a06a356](https://github.com/yohimik/dispat/commit/a06a3560666cc329b148e6c3074240ae227f21fb)) (by yohimik, Claude Opus 5.5)
  Finding: cancelledFor scans every cancel per query and asks containment
  first: an ancestry question on every query, then a scope lookup and a
  closure call per cancel until the first match.

  When every barrier's closure is its ancestor set in the marker index,
  collectCancels now indexes the cancels once: per package a mask of the
  cancels naming it, and per commit a row of the cancels whose barrier it
  is behind, transposed from the barriers' sets 64 by 64. A query is then
  two lookups and a word of bits per 64 cancels, the lowest set bit
  naming the cancel the loop would have flagged, and containment in the
  baseline is asked only of a commit some cancel reaches. Any barrier the
  index does not answer for keeps the loop for every query. The cancel
  set and its scopes are settled before collectCancels and unchanged
  after it (applyCorrections), so the index never goes stale; the flags,
  and with them W170, are those of the loop.
  TestCancelIndexNamesTheFirstCancelTheLoopNames compares the index with
  the loop for every commit and package over random DAGs with up to 150
  cancels.

  BenchmarkComputeCancelledHistory, -benchtime=20x, same machine, two
  runs each at the previous commit and at this one taken back to back at
  a load average near 7 (the c7b14d32 column was taken earlier under
  another load, and lacks the earlier commits' savings):

  | metric    | c7b14d32   | previous commit     | this commit         |
  |-----------|------------|---------------------|---------------------|
  | ns/op     | 22,362,671 | 8,804,165 8,424,004 | 8,440,727 8,069,450 |
  | B/op      | 45,762,708 | 20,919,525          | 20,961,295          |
  | allocs/op | 118,361    | 117,420             | 117,425             |

  The predicates were about 3% of a plan here; the index costs a word per
  commit per 64 cancels, 42 KB over this union.

- copy only what LocalGitx's commits do not already own ([6778841](https://github.com/yohimik/dispat/commit/6778841baf1dcb3d593f663985f1a02c4e4e11bb)) (by yohimik, Claude Opus 5.5)
  Findings: cloneHistoryCommit re-copies every commit field gitx already
  detached, and the control inventory served from the control index is
  cloned a second time into the window index.

  The canonical copy of a composed window's commit now copies what the
  Git implementation does not already own. LocalGitx's control history
  parser copies every field it keeps, so those commits are kept as
  parsed. Its log copies each commit out of git's output as one record,
  so a commit's text fields, the ones a plan keeps for its lifetime, are
  copied each into a string of its own, and its parents and paths are
  kept as listed: copying nothing at all measured 0.8 MiB more retained
  at 50,000 commits, because a kept message or author then kept its
  whole record. Any other implementation's commits are copied whole as
  before, and the repository and root names are copied once per window
  instead of once per commit. The values are byte-identical and nothing
  writes into a commit's parents or paths. TestLocalCommitsAreKeptAsListed
  pins the allocations of indexing a real repository's window at 7 per
  commit (measured 6.2; the old code made 10.2).

  Same machine, shared with other agents: allocations, bytes and heap are
  the stable figures, timings indicative.

  BenchmarkComputeRealHistory, shape=composed, -benchtime=3x:

  | commits | metric       | c7b14d32    | previous commit | this commit |
  |---------|--------------|-------------|-----------------|-------------|
  | 10000   | allocs/op    | 205,276     | 174,734         | 166,390     |
  | 10000   | B/op         | 36,234,026  | 31,033,600      | 30,608,658  |
  | 10000   | peakHeap_MiB | 13.56       | 13.70           | 12.10       |
  | 10000   | retained_MiB | 2.535       | 2.536           | 2.521       |
  | 50000   | allocs/op    | 1,083,257   | 932,450         | 885,977     |
  | 50000   | B/op         | 193,292,736 | 169,130,160     | 166,824,170 |
  | 50000   | peakHeap_MiB | 78.61       | 73.89           | 70.49       |
  | 50000   | retained_MiB | 12.43       | 12.43           | 12.34       |

  With fakes, which are copied whole, only the per-window names change
  (-benchtime=20x):

  | case                          | metric    | c7b14d32 | this commit |
  |-------------------------------|-----------|----------|-------------|
  | FleetSnapshot repos=4         | allocs/op | 32,912   | 31,386      |
  | FleetSnapshot repos=16        | allocs/op | 118,867  | 114,293     |
  | MergedHistory composed=true   | allocs/op | 520,468  | 510,223     |

- mark every provider's released commits in one marker pass ([b47475d](https://github.com/yohimik/dispat/commit/b47475d52fa8a8d873f3b1c0c11b6fce1b4be161)) (by yohimik, Claude Opus 5.5)
  Finding: lazily registered markers run one marker pass each. Measured,
  every single-marker pass of the real-history and merged-history
  benchmarks comes from releaseCommits, which marked one provider's
  in-union release commits per pass: 28 single-marker passes per plan at
  50,000 commits, 55 in the merged history, each a walk of the union and
  a C-word mask.

  The first delivery question now lists the released commits of every
  package that provides for another and marks them in one call, which
  mark() splits into batches of 512. A package asked about that provides
  for nobody is still listed, and marked, on its own. Which bit a marker
  takes decides nothing (ancestry.go), and the sets are the same, so
  every answer is unchanged; the markers retained for providers no
  question reaches are one C-bit set each, and only a budget past two
  thousand markers over a million commits would send a question to git,
  whose answer for a repository with trusted parents is the same.
  TestReleaseCommitsMarkEveryProviderInOnePass fails on the old code: the
  next provider's release was not indexed by the first question.

  Same machine, shared with other agents (load average 17 to 50):
  allocations and bytes are the stable figures, timings indicative.

  BenchmarkComputeMergedHistory, -benchtime=20x:

  | case           | metric       | c7b14d32    | previous commit | this commit |
  |----------------|--------------|-------------|-----------------|-------------|
  | composed=false | B/op         | 45,697,463  | 23,058,063      | 20,854,313  |
  | composed=false | allocs/op    | 118,455     | 117,527         | 117,512     |
  | composed=false | peakHeap_MiB | 37.85       | 16.41           | 12.66       |
  | composed=true  | B/op         | 105,900,652 | 105,859,979     | 103,675,752 |

  BenchmarkComputeRealHistory, -benchtime=3x:

  | shape/commits  | metric | c7b14d32    | this commit |
  |----------------|--------|-------------|-------------|
  | whole/10000    | B/op   | 49,066,925  | 46,771,565  |
  | whole/50000    | B/op   | 239,831,776 | 228,543,549 |
  | bounded/50000  | B/op   | 88,028,960  | 59,744,573  |
  | composed/50000 | B/op   | 193,292,736 | 169,130,160 |

  The bounded and composed columns include the earlier commits' savings
  (62,396,866 and 171,747,666 B/op before this one).

- answer a composed union's own tags behind it from the index ([fb7ba39](https://github.com/yohimik/dispat/commit/fb7ba3936776ad882614036732b1cac2e0a02d75)) (by yohimik, Claude Opus 5.5)
  Finding: the composed marker index never records boundaries behind the
  union, so the owed-window decision's question about a provider release
  in the union against a consumer baseline outside it went to git, whose
  first answer loads the whole commit DAG.

  indexRepositoryAncestry now records, as the single-history index does,
  every package's own stable and published release tag that the union
  does not hold as behind it. A tag is reachable from HEAD and a window
  is closed under descendants, so no commit of the union is an ancestor
  of such a tag, which is git's answer. Boundaries in other repositories
  are pins and tuples and stay unknown, and markedAncestor reads the
  record only for a question within one repository, so a question across
  repositories keeps its own path (the control repository's
  observation). TestComposedOwnTagsBehindTheUnionAskNoGit fails on the old
  code with one git question and asks none now.

  BenchmarkComputeRealHistory, shape=composed, -benchtime=3x, same machine
  (shared with other agents at a load average near 50: git calls, output
  bytes and allocations are the stable figures, timings are not):

  | commits | metric            | c7b14d32    | this commit |
  |---------|-------------------|-------------|-------------|
  | 10000   | gitcalls/op       | 11          | 10          |
  | 10000   | gitOutputBytes/op | 1,399,284   | 567,271     |
  | 10000   | B/op              | 36,234,026  | 31,290,205  |
  | 10000   | allocs/op         | 205,276     | 174,680     |
  | 50000   | gitcalls/op       | 11          | 10          |
  | 50000   | gitOutputBytes/op | 7,076,766   | 2,916,537   |
  | 50000   | B/op              | 193,292,736 | 171,747,666 |
  | 50000   | allocs/op         | 1,083,257   | 932,462     |
  | 50000   | peakHeap_MiB      | 78.61       | 67.68       |

  The composed shape's git output is now within 41 bytes of the bounded
  single-history shape's (2,916,496 bytes at 50,000 commits).

- transpose the marker pass 64 by 64 bits at a time ([528a1e5](https://github.com/yohimik/dispat/commit/528a1e509fd3c29ed5352e135270d7db9a441190)) (by yohimik, Claude Opus 5.5)
  Finding: the marker-pass transpose enumerates every set bit, one scalar
  step per (commit, marker) ancestor pair, which on a chain with nested
  markers is about C*m/2 steps against the pass's own C*ceil(m/64) words.

  The rows are now transposed into the markers' columns a 64-by-64 block
  at a time, six rounds of shifts and masks per block, a block with no bit
  set skipped, and each column's size taken by popcount. The sets are the
  same bits with the same sizes: TestTransposeBlockSwapsRowsAndColumns
  checks the block transpose bit by bit, and
  TestAncestryIndexAgreesWithAWalk checks every set against a walk,
  including a batch past one word.

  BenchmarkMarkerPass (new, 50,000-commit chain, markers spread along it;
  it runs unchanged at c7b14d32), -benchtime=20x -count=3, same machine.
  The machine was shared with other agents at a load average near 50, so
  the timings are indicative; the allocations are unchanged by design.

  | markers | metric    | c7b14d32 (3 runs)          | this commit (3 runs)      |
  |---------|-----------|----------------------------|---------------------------|
  | 72      | ns/op     | 5,299,817 8,157,590 8,217,831 | 1,213,308 5,579,508 6,002,644 |
  | 72      | allocs/op | 164                        | 164                       |
  | 512     | ns/op     | 59,203,044 75,949,367 63,612,167 | 4,082,946 17,729,885 25,005,771 |
  | 512     | allocs/op | 1,052                      | 1,052                     |

- rank union walks a word at a time and read owed windows as one ranked list ([0ba6c95](https://github.com/yohimik/dispat/commit/0ba6c950b55fe438240b7367d5971023e1ca656e)) (by yohimik, Claude Opus 5.5)
  Findings: legacy union windows are built by one closure call per rank
  per boundary (windows.go), and owed windows copy the whole union walk
  once per boundary before buildUnion discards all but the first-seen
  commits (owed.go readUnionLists, reported twice).

  A window is now the union minus its boundary's marker bits, built a
  word at a time (commitSetWithout), O(C/64) per window where a test per
  rank was O(C). The union is ranked from the windows by one helper,
  rankByWindows, which both paths share: the longest window first, then
  what each shorter one adds in walk order, ties in boundary order,
  visiting a word of commits at a time, and the walk itself when the
  longest window is all of it. The owed windows no longer materialise a
  []gitx.Commit per boundary: buildUnion gets the one ranked list and the
  statistics and the debug log take each window's length from its
  exclusion set. Ranks, the union's order and every window are unchanged:
  TestRankByWindowsIsBuildUnionsRanking compares the ranking with
  buildUnion over per-boundary listings, TestCommitSetWithoutIsTheComplement
  compares the windows with a rank-by-rank build, and
  TestMergedHistoryPlansAsReadOneByOne compares whole plans read through
  the union walk with plans read a window per boundary over a merged
  history whose windows are not nested and whose owed windows reach past
  the union.

  Same machine, shared with other agents: allocations are the stable
  figure, timings indicative only (the unchanged shapes moved as much).

  BenchmarkComputeMergedHistory, -benchtime=20x:

  | case           | metric       | c7b14d32    | this commit |
  |----------------|--------------|-------------|-------------|
  | composed=false | B/op         | 45,697,463  | 23,058,071  |
  | composed=false | allocs/op    | 118,455     | 117,523     |
  | composed=false | peakHeap_MiB | 37.85       | 14.86       |
  | composed=false | ns/op        | 15,869,383  | 18,678,267  |
  | composed=true  | B/op         | 105,900,652 | 105,821,280 |
  | composed=true  | allocs/op    | 520,468     | 519,582     |

  BenchmarkComputeRealHistory, -benchtime=3x:

  | shape/commits  | metric       | c7b14d32   | this commit |
  |----------------|--------------|------------|-------------|
  | bounded/10000  | B/op         | 16,607,741 | 12,642,018  |
  | bounded/10000  | peakHeap_MiB | 7.149      | 6.415       |
  | bounded/50000  | B/op         | 88,028,960 | 62,396,866  |
  | bounded/50000  | allocs/op    | 359,707    | 359,282     |
  | bounded/50000  | peakHeap_MiB | 44.98      | 33.21       |
  | whole/50000    | B/op         | 239,831,776| 239,780,736 |
  | composed/50000 | B/op         | 193,292,736| 193,313,602 |

  The composed shapes read their windows per repository (history.go) and
  are untouched here.

- list the owed pairs in one pass instead of a walk per provider ([fefd02d](https://github.com/yohimik/dispat/commit/fefd02d94d57cf6bc25c167f2968c17b5d2ec89a)) (by yohimik, Claude Opus 5.5)
  Finding: listOwedPairs runs one unbounded walk per released provider,
  Theta(sum |reach(P)|), quadratic on a dependency chain, for an answer of
  a few distinct baselines per provider.

  The pairs are now read off one pass over the plan order, consumers
  first. For each package the pass keeps the distinct baselines its walk
  meets, in the order the walk first meets them: the walk's queue is
  first-in first-out, so a baseline is first met one level below the
  least level a direct consumer's own walk meets it at, in the first such
  consumer, where that consumer's walk first meets it. The cost is
  O(P + E*B) for B distinct baselines, one list family per provider
  repository in a fleet. The pairs, their consumers and their order are
  unchanged; TestOwedPairsAreTheLiteralWalksPairs compares them with the
  literal walks on 3,000 random DAGs in one history and in fleets, and
  TestOwedPairsAreLinearOnAChain pins the listing at 2 allocations per
  package (measured 1,046 for 1,024 packages; the walks allocated
  563,294). The debug log's "pairs" now counts the distinct pairs.

  BenchmarkComputeChainTopology, -benchtime=3x, same machine (shared with
  other agents: allocations are the stable figure, timings indicative):

  | packages | metric       | c7b14d32      | this commit   |
  |----------|--------------|---------------|---------------|
  | 1024     | ns/op        | 92,965,611    | 72,041,347    |
  | 1024     | B/op         | 204,560,237   | 204,306,408   |
  | 1024     | allocs/op    | 632,365       | 626,212       |
  | 1024     | peakHeap_MiB | 49.02         | 51.72         |
  | 4096     | ns/op        | 1,377,247,625 | 555,683,569   |
  | 4096     | B/op         | 3,438,576,216 | 1,698,849,362 |
  | 4096     | allocs/op    | 8,937,420     | 4,609,913     |
  | 4096     | peakHeap_MiB | 387.3         | 361.9         |

  At 1,024 packages the units' own single-source walks, which the owed
  listing used to pre-fill the walk cache with, now compute the same
  unbounded walks, so the total barely moves there; that cost belongs to
  the propagation walks (propagate.go).

### Dependencies

- [config](https://github.com/yohimik/dispat/releases/tag/pkg/config/v1.1.0-rc.0): 1.0.2-rc.1 -> 1.1.0-rc.0
- [manifest](https://github.com/yohimik/dispat/releases/tag/pkg/manifest/v1.2.2-rc.2): 1.2.2-rc.1 -> 1.2.2-rc.2
- [scanner](https://github.com/yohimik/dispat/releases/tag/pkg/scanner/v1.2.2-rc.2): 1.2.2-rc.1 -> 1.2.2-rc.2
- [writer](https://github.com/yohimik/dispat/releases/tag/pkg/writer/v1.2.2-rc.2): 1.2.2-rc.1 -> 1.2.2-rc.2

### Authors

- yohimik
- Claude Fable 5.1


## services/dispat/v1.11.0-rc.7 (2026-10-24)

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

- name the agent guide the AI agent skill (agent work guide) ([07ed726](https://github.com/yohimik/dispat/commit/07ed726f4c2bd757c01f24477a859d8a7f5fc253)) (by yohimik, Claude Opus 5.5)
  The guide is the skill an AI agent follows to inspect, test, release and
  recover a dispat repository. Its title, the READMEs, CONTRIBUTING, the
  CLI reference page, the requirement matrix and `dispat --help` now give
  it that full name at their first mention, and the agent skill after it.

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.6): 1.11.0-rc.5 -> 1.11.0-rc.6

### Authors

- yohimik
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.6 (2026-09-25)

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

- name the linked peer whose beforeAll hook refused a release ([c79f732](https://github.com/yohimik/dispat/commit/c79f7326f1e2b5bea199a57f80e2b27f6426860d)) (by yohimik, Claude Opus 5.5)
  In a linked fleet every peer's run.beforeAll gates the release. When the
  entry's hook failed the run logged "beforeAll hook failed, refusing to
  release", but when a peer's hook failed the release exited 1 with no
  error line at all, leaving nothing in the log to say why. A peer's
  failure is now logged the same way, as an error that names the
  repository whose hook failed. Nothing is built or tagged, as before.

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

- refuse a changed-files listing that names a commit not asked about ([bd81c7a](https://github.com/yohimik/dispat/commit/bd81c7a2819ba0c847ced5e83c6eb7aac67fa15c)) (by yohimik, Claude Opus 5.5)
  A commit that names no package takes its packages from the files it
  changed, and dispat asks Git for those files of every such commit in one
  listing. A listing was accepted whenever it held as many records as
  commits were asked about, so a record naming some other commit left an
  asked commit with no files: it derived no package, W131 called it inert,
  and its fix never released. The listing is now refused as malformed, and
  status and release stop before planning, when a record names a commit
  that was not asked about, when a commit is listed twice, or when an asked
  commit has no record; the error names the commit.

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

- name an ambiguous release-lock destination E336 in one repository ([043ca59](https://github.com/yohimik/dispat/commit/043ca597f1b6f64fd9c427258e11016549a84fec)) (by yohimik, Claude Opus 5.5)
  A repository whose release remote pushes to more than one URL cannot hold a
  release lock that coordinates anything, and dispat refuses the release before
  any package work. A fleet named that refusal E336, as the release-lock page
  promises for any lock that cannot be taken, but a single repository logged it
  with no code. The single-repository refusal now carries E336 on its log line
  and in its error, like the fleet's, and the error still says that the lock
  needs exactly one push destination.

- count both paths of a moved file and every name unquoted in derived scopes ([f55b9f3](https://github.com/yohimik/dispat/commit/f55b9f3bba66b6962ba43f25b54a515042c3b5f4)) (by yohimik, Claude Opus 5.5)
  A unit with no scope-set addresses the packages owning the paths its commit
  changed (CCME §6.2). The list came from `git log --name-only` under the
  operator's rename detection, which names a moved file by its new path alone,
  so a file moved from one package to another released only the package it
  reached, against §6.2 and its vector 29. Git also quotes a path holding a
  letter outside ASCII or a tab, so such a file belonged to no package and a
  scopeless unit touching only it was inert (W131). The list is now read with
  rename detection off, which gives both paths of a move, and separated by NUL
  bytes, which gives every path as the repository records it; the root
  commit's paths are asked for outright rather than left to `log.showRoot`.
  The plan of a history without such commits is unchanged.

- write each release tag without first listing the package's tags ([3583297](https://github.com/yohimik/dispat/commit/3583297553c92780006d6df3b687232f770d578d)) (by yohimik, Claude Opus 5.5)
  Writing a release tag listed every tag of the package that HEAD reaches,
  sorted, with a reachability walk per tag, and only then wrote the tag: two
  git processes per releasing package, and a listing that grows with every
  release the package has made. The write is create-only, so it is itself the
  existence check. The tag is now written first, and only a refused write
  looks the name up, as the one exact ref HEAD reaches. The outcomes are the
  ones the listing gave: a tag at the release commit is skipped (W223), one
  HEAD reaches elsewhere is left alone (E221) with or without force, one HEAD
  cannot reach is rewritten under force and is the write's failure without,
  and a write refused with no tag of that name anywhere is reported as it is
  and not retried.

  The integration test of a failing post-publication tag listing now proves
  the listing is not made at all: the executor reads no tag inventory before
  its write.

  BenchmarkCreateReleaseTags (64 packages with 30 releases each, one new tag
  per package per iteration), Apple M5 Pro, darwin/arm64, go1.26.5,
  -benchtime 3x, through `testreport bench`, run back to back; columns
  e73d72ce -> this commit:

      gitcalls/tag   ns/tag            B/op              allocs/op
      2 -> 1         58.7 ms -> 8.2 ms  5.04 MB -> 1.37 MB  33,750 -> 8,457

- index the control history's parents once per plan ([e73d72c](https://github.com/yohimik/dispat/commit/e73d72ceaca9bfb086a46eec3215643938637b29)) (by yohimik, Claude Opus 5.5)
  A composed workspace reads the control repository's pending windows from
  the one control inventory, and every distinct control boundary rebuilt a
  map of the whole inventory's parents and walked the boundary's ancestors
  into another map. The parent graph is now indexed by position once, when
  the inventory is read, and each window's excluded commits are a bitset
  walked over it. Windows and plans are unchanged.

  BenchmarkControlWindows (a 20,000-commit control history, 64 distinct
  boundaries), Apple M5 Pro, darwin/arm64, go1.26.5, -benchtime 3x, through
  `testreport bench`, run back to back; columns 8b421058 -> this commit:

      ns/op               B/op                allocs/op
      143.0 ms -> 11.4 ms  368.8 MB -> 12.4 MB  73,536 -> 80,274

- read the owed windows in one history walk ([8b42105](https://github.com/yohimik/dispat/commit/8b421058f4fd67edabaca0c7c2b17dfa60c2c08f)) (by yohimik, Claude Opus 5.5)
  The owed windows of §13.3 were read one `git log <tag>..HEAD` per
  boundary, each a separate process listing mostly the same commits, in a
  single history and in each repository of a composed workspace. They are
  now read like the ordinary windows: one union walk over all of their
  boundaries, each window recovered from it by the marker pass of CCME
  §13.11 in the order git lists it. Once an owed window is the whole
  history no further one is read, since it holds them all. And in a single
  history, a consumer on a prerelease train no longer makes the planner load
  the whole commit graph to learn that a provider release outside the pending
  union is behind its baseline: the release is behind every boundary the
  union was read from, among them the consumer's own stable release, which
  its baseline reaches, and the marker index says so. Plans are unchanged.

  BenchmarkComputeRealHistory, Apple M5 Pro, darwin/arm64, go1.26.5,
  -benchtime 3x, through `testreport bench`, run back to back; columns
  43c8cbc9 -> this commit:

      shape/commits    gitcalls/op  gitOutputBytes/op     peakHeap_MiB   ns/op
      bounded/10000    26 -> 9      5,825,134 -> 567,230      18.5 -> 6.4    428 ms -> 144 ms
      bounded/50000    30 -> 9      36,948,138 -> 2,916,496   125.4 -> 35.2  1547 ms -> 439 ms
      composed/10000   27 -> 11     5,825,175 -> 1,399,284    14.9 -> 14.3   447 ms -> 223 ms
      composed/50000   31 -> 11     36,948,179 -> 7,076,766   81.3 -> 82.3   1620 ms -> 742 ms

- bound the single-source walk cache and list only distinct owed pairs ([f86878d](https://github.com/yohimik/dispat/commit/f86878d91a573b1ae70cf7e6d313801f2a222954)) (by yohimik, Claude Opus 5.5)
  CCME §13.11 bounds what the planner's graph caches retain, and only the
  cache of multi-source walks honoured it: the unbounded walk from every
  single package was kept whatever its size, which over a dependency chain
  is a quadratic number of targets. Both tiers are now charged to the one
  budget; a walk past it is still answered in full and not kept, and once
  the budget has turned one away a bounded walk is taken to its own depth
  rather than read as a prefix of an unbounded one. The owed windows of
  §13.3 listed every (provider, consumer) pair before keeping the first of
  each (provider, baseline); they now keep only those while listing. Plans
  are unchanged.

  BenchmarkComputeChainTopology, Apple M5 Pro, darwin/arm64, go1.26.5,
  -benchtime 3x, through `testreport bench`, run back to back; columns
  c592e39e -> this commit:

      packages   peakHeap_MiB    B/op                ns/op
      1024       117.6 -> 47.8   342 MB -> 205 MB    127 ms -> 95 ms
      4096       1742 -> 393.5   5458 MB -> 3439 MB  2087 ms -> 1579 ms

- attribute authors only for releases that have an entry to render ([c592e39](https://github.com/yohimik/dispat/commit/c592e39e225fd4f4bdb72a826d59c12a46d8e550)) (by yohimik, Claude Opus 5.5)
  Planning collected the window authors of every package, releasing or not,
  and each distinct window scanned the whole pending union to find its own
  commits. The attribution is read only by the release records, the preview
  and a step's aligned plan, and each of those renders a changed package that
  versions at all. The authors are now collected for those packages alone,
  after the versions and fixed-group rides are settled, and a single
  history's window is read from its own set of commits in history order
  rather than by testing every commit of the union. A held package is still
  changed and keeps its authors, because its preview shows its entry. The
  releases' authors are unchanged; a package with nothing to release, and a
  versioning none package, carry none.

  On this repository the plan is identical; the debug log loses the five
  "release authors collected" lines of the four none packages and the one
  unchanged package, and the remaining lines follow the fixed-group lines.

  BenchmarkComputeRealHistory, Apple M5 Pro, darwin/arm64, go1.26.5,
  -benchtime 3x, through `testreport bench`; columns 16966fea -> this commit:

      shape/commits   AuthorScans/op        ns/op
      whole/10000     630000 -> 37783       189 ms -> 195 ms
      whole/50000     3250000 -> 192366     919 ms -> 883 ms
      bounded/10000   133308 -> 35929       426 ms -> 455 ms
      bounded/50000   741056 -> 214965      1569 ms -> 2171 ms

  The timings moved with other work on the machine (load average near 11):
  run back to back in one session, bounded/10000 measured 601 and 636 ms
  before and 571 and 577 ms after. The scan counts are exact.

- stream the history read instead of buffering git's whole output ([16966fe](https://github.com/yohimik/dispat/commit/16966feab55ef6279937dd5fbd331ae70118d2ad)) (by yohimik, Claude Opus 5.5)
  The planner's history read collected git's whole output in one buffer,
  copied it into a string, split it into records and kept sub-slices of that
  string, so every commit a plan kept held the entire output alive with it
  for the whole run, and a read of several overlapping windows kept several.
  The read now parses git's output as it arrives, one record at a time in a
  buffer bounded by the largest record, and every field a commit keeps is a
  copy of its own. The changed files of a commit are dropped once its derived
  packages are known, since nothing after scope resolution reads them. Plans
  are unchanged.

  BenchmarkComputeRealHistory and BenchmarkParseCommits, Apple M5 Pro,
  darwin/arm64, go1.26.5, -benchtime 3x, through `testreport bench`; columns
  6e9766ba -> this commit (ParseCommits before: 62b3e8f4, whose parser
  6e9766ba left as it was):

      benchmark        B/op               peakHeap_MiB    retained_MiB   ns/op
      whole/10000      52.4 MB -> 49.2 MB   30.3 -> 30.5    11.0 -> 11.0   195 ms -> 189 ms
      whole/50000      252 MB -> 241 MB    149 -> 139     52.9 -> 53.2   895 ms -> 919 ms
      bounded/10000    53.6 MB -> 42.7 MB   19.2 -> 18.3    2.76 -> 2.59   456 ms -> 426 ms
      bounded/50000    351 MB -> 279 MB    126 -> 120     13.5 -> 12.7   1748 ms -> 1569 ms
      ParseCommits     39.7 MB -> 54.0 MB   n/a             20.3 -> 20.1   15.5 ms -> 15.4 ms

  The history now carries no paths, so a single read keeps nearly all of what
  it reads and retention moves little; the gain is the buffer and the record
  list no longer held at once, and the overlapping owed-window reads of the
  bounded shape. The in-memory parse, which only tests use, allocates more
  because it now copies what it keeps.

- read changed files only for the commits whose scope derives from them ([6e9766b](https://github.com/yohimik/dispat/commit/6e9766bac20a3d3cc11e40d207ba5d8887cab7d3)) (by yohimik, Claude Opus 5.5)
  Planning read every pending commit with the paths it changed, which makes
  git diff each of those commits against its parent. Only a unit that leaves
  its scope to the files (no scope-set, exclusions alone, or ".", in the
  header or a Propagate-Scope footer) ever looks at them. The history is now
  read without paths, and the paths of the commits that need them are read
  afterwards in one git process. That read uses git log over exactly those
  commits, so the lists are the ones the history read gave: a merge's changes
  against its first parent, and a renamed file under its new name alone. A
  package without a stable tag, such as every versioning none package, still
  makes the pending union the whole history, and plans are unchanged.

  On this repository `dispat status` diffs 362 commits instead of 1,451, and
  ten runs take 1.03 to 1.07 s instead of 1.54 to 1.68 s. Its JSON output at
  the default, debug and trace levels is identical apart from one new debug
  line naming the commits whose files were read.

  BenchmarkComputeRealHistory, Apple M5 Pro, darwin/arm64, go1.26.5,
  -benchtime 3x, through `testreport bench`; columns 62b3e8f4 -> this commit:

      shape/commits   commitsDiffed/op   ns/op                 gitcalls/op
      whole/10000     10000 -> 3216      193.9 ms -> 195.3 ms  3 -> 4
      whole/50000     50000 -> 16504     924.1 ms -> 894.5 ms  3 -> 4
      bounded/10000   33318 -> 677       688.6 ms -> 456.3 ms  25 -> 26
      bounded/50000   218841 -> 3803     3181 ms -> 1748 ms    29 -> 30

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

- treat author spellings that differ only by case as one author ([30ff0e9](https://github.com/yohimik/dispat/commit/30ff0e9b08d59ede570c49ea4df65be845a1e049)) (by yohimik, Claude Opus 5.5)
  Release records deduplicate and filter authors with the same Unicode fold
  every other name comparison in dispat uses, rather than with lowercasing.
  Two spellings of one identity are now one author exactly when they are equal
  ignoring case: a name or address with a final sigma, a micro sign or a long s
  no longer splits into two authors, and a dotted capital I is no longer merged
  with a plain i. An include or exclude pattern such as `*ς` reaches a name that
  ends in a capital sigma. The changelog section deduplicates through the
  planner's own function, so the two cannot disagree about who one person is.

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

- authenticate the image builds' release lookup and wait out a rate limit ([ef5a0a3](https://github.com/yohimik/dispat/commit/ef5a0a329cf2d0d96fbfda70e4a525502c6acf4a)) (by yohimik, Claude Opus 5.5)
  The four images' fetch stages ran install.sh anonymously, so every image
  build shared the runner address's small hourly quota, and install.sh read
  any refused lookup, a spent rate limit included, as "no release for TAG".
  The fetch stages now install curl and mount the build's GITHUB_TOKEN as the
  github_token secret, which the compose files declare from the environment and
  the docker space exports on every compose call (empty means anonymous, as
  before). install.sh and install.ps1 wait out a rate-limited 403 or 429 for up
  to three attempts, as retry-after or x-ratelimit-reset asks and at most a
  minute each, call a release missing only on a 404, and otherwise report the
  HTTP status with GitHub's own message.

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

- keep credentials out of worker refusals and redacted remotes ([2c6b18f](https://github.com/yohimik/dispat/commit/2c6b18ff0eb1b51d73cd72485a9790532054eaa2)) (by yohimik, Claude Opus 5.5)
  A run whose worker link reaches the release remote no longer writes that
  remote's name as it is configured. `commit.remote` may be a URL rather than
  a remote's name, and the refusal of a push URL no mailbox may be, like the
  debug line saying where a link reaches, printed it raw, token included.

  Redaction itself no longer lets a malformed URL through. A value with a
  scheme that Go cannot parse, such as a password holding a stray `%` or `#`,
  was returned unchanged; it now has everything up to its last `@` cut, and its
  query and fragment, as an endpoint already does.

  The coordinator's test-only ownership setter is gone; its tests use the gate
  a release hands the coordinator.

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

- accept a live pin equal to the control pin ([9b814d5](https://github.com/yohimik/dispat/commit/9b814d537e2d8cb5cb054414502f98bae2a250be)) (by yohimik, Claude Opus 5.5)
  A nested command in a composed workspace validates each source checkout
  against control HEAD and the live pins of the release around it. A checkout
  sitting exactly at the revision control pins was accepted only when two reads
  of the live pin agreed, so while the enclosing release kept publishing
  revisions the command read ten times and refused a correctly pinned checkout
  with E330. Such a checkout needs nothing from the run and is accepted on the
  first read again; a checkout past the control pin still needs a stable live
  pin that admits it.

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

- report every error the owed-consumer check meets ([7d0f45b](https://github.com/yohimik/dispat/commit/7d0f45bb05d90dfc556675ee19d3f219a82db6a2)) (by yohimik, Claude Opus 5.5)
  After a run publishes a provider, E201 checks that no consumer it still owes
  was left at or ahead of the provider's release. That check read any failure
  to resolve the provider's tag as a tag never written, and a failed ancestry
  comparison only as a warning, so a cancelled run or a Git error could skip it
  and exit 0 with a debt no later plan can find. Only a tag known to be absent
  is skipped now; every other failure is a critical naming the consumer and the
  provider.

  Before publication, a composed workspace compared the head a provider would be
  tagged at with the consumer's baseline by equality, while that baseline is a
  recorded pin or tuple which need not be behind the head. The check now asks
  whether the head is behind the baseline, as the check after publication does,
  so a provider tagged behind a consumer's pin is refused with E201 too, and a
  head that cannot be read or compared stops the release instead of admitting
  it.

- keep a fixed group's planned version across failed catch-ups ([f4aecdd](https://github.com/yohimik/dispat/commit/f4aecdd30e9935ec392f314df8737656b2c35160)) (by yohimik, Claude Opus 5.5)
  A shared-version group member that got ahead of a failed provider is owed that
  provider's release, and the group moves once to deliver it. When that
  catch-up then failed, or the member sat out a run that released the rest of
  the group, every later run counted the same debt again: the group moved to a
  new version each time, the members that had already published re-released
  with nothing new (W234), and the owed member landed one version later than it
  was planned at. The group's version already accounts for a debt its member
  still owes when the member is behind that version, so the member now catches
  up at the version it was planned at (G3) and nobody rides again. A member
  that holds the group's version itself still moves the group, since that
  version carries the commit but never the provider's release.

- catch up a prerelease consumer that overtook a provider's failed release ([19b47cc](https://github.com/yohimik/dispat/commit/19b47cc6657e6fcab71a0e61f22f76b8904bda3c)) (by yohimik, Claude Opus 5.5)
  A consumer that released a prerelease on a change of its own while its
  provider's publish failed kept the provider's old version for ever. Its train
  window still held the shared commit, and the planner read a commit its train
  carried as already delivered, so the consumer was never owed the provider's
  release: a provider-only run then published on the consumer's release commit
  without E201, and every later prerelease stayed on the old version with no
  W193. The train published the commit, not the provider's version, so such a
  consumer is now owed exactly as a stable one is: it releases its next
  prerelease after the provider, with the provider in its record, a
  provider-only run on its release commit is refused with E201, and a provider
  shipped alone later leaves a W193 catch-up. What the train published still
  counts toward its version, and a cancel of the consumer discards only the
  owed catch-up.

- let a worker lose a stale state-lock race under the TinyGo build ([cee16f5](https://github.com/yohimik/dispat/commit/cee16f5fa3ad84ef6f4810be868ebcf96cc43451)) (by yohimik, Claude Opus 5.5)
  Two workers taking over one stale worker.lock at once race on renaming it
  aside, and the loser's rename fails because the file is already gone. The
  takeover read that with os.IsNotExist, which in the TinyGo runtime does not
  look into the *os.LinkError a rename returns, so the TinyGo binary reported a
  raw rename error instead of settling the claim (a refusal naming the owner,
  or the folder when the winner never wrote). errors.Is(err, fs.ErrNotExist)
  reads the same answer in both runtimes. The TinyGo acceptance gate caught it
  in TestExecutionWorkerConcurrentStaleStateClaimHasOneOwner.

- say in the help that --require-release exits 3 ([d76e97c](https://github.com/yohimik/dispat/commit/d76e97c2231f620493bd275d1fdd8fb88917d84d)) (by yohimik, Claude Opus 5.5)
  The flag list said release and status exit 1 when the plan releases nothing;
  both exit 3, as their own descriptions and the documentation say, so a
  pipeline can tell "nothing to do" from a failure.

- leave a coordination branch alone when a stopping poll cut its fetch ([c3cbe21](https://github.com/yohimik/dispat/commit/c3cbe2114b8e63e177ec6b6086295c382067280d)) (by yohimik, Claude Opus 5.5)
  A worker or orchestrator stopped by a signal while a poll was fetching read
  the interrupted fetch as a branch nobody can fetch: it retried the branches
  one by one, quarantined each, and warned W244 that a coordination branch was
  left alone for the run. A fetch the stopping poll cut short says nothing about
  the branch, so the poll now returns the cancellation, quarantines nothing and
  reads the branch again next time. This also removes the spurious W244 that
  made TestExecutionTerminalMessageRacesWithdrawalLease fail about one run in
  five.

- say in the help that --config takes an absolute path ([d1b26de](https://github.com/yohimik/dispat/commit/d1b26de432ed6a6ff129f571fa7c2c31cd3d3fb5)) (by yohimik, Claude Opus 5.5)
  The flag has accepted an absolute path for a while, and the reference says
  so; the help still called it a name relative to --root.

- name a repository-local versioning group by its repository ([7204ab0](https://github.com/yohimik/dispat/commit/7204ab03a1ea3538f4dfa7300a8cf537851a1696)) (by yohimik, Claude Opus 5.5)
  A diagnostic about a versioning group local to one repository of a composed
  workspace printed the planner's internal identity, the repository and the
  group joined by a NUL, as in versioning group "web\x00platform". It now names
  the group as its author wrote it and the repository it belongs to, as in
  versioning group "platform" of repository "web"; a group of a single history
  reads exactly as before.

- mask a remote's password in two more places it was written ([5abae21](https://github.com/yohimik/dispat/commit/5abae2198cbb6e5c66c57b7d30cd89705e15dd97)) (by yohimik, Claude Opus 5.5)
  An HTTP request that its context or timeout ended reported its full URL,
  password included, in an error that reaches the log; it now reports the URL
  with the password masked, as net/http does. A remote written in the scp-like
  form with a password, user:password@host:path, is not a URL to Go's parser
  and passed through the redaction of git's arguments and of every remote a
  log line names; its user half is now replaced, while a bare account such as
  git@host:path and a refspec or a tag name that merely contains an @ stay as
  written. The documentation comment of the scp-form endpoint check sits on
  its function again.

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

- check the lock before the first worker probe ([4d8da55](https://github.com/yohimik/dispat/commit/4d8da551260cfb0e6a65247046fe95ea9502607f)) (by yohimik, Claude Opus 5.5)
  A distributed release planned under its locks and then probed every worker
  node before it asked the remote whether it still held those locks, so a run
  that lost its lock while it planned still pushed a probe branch to every
  mailbox. The coordinator now asks the run's ownership gate before the first
  probe: a lost lock refuses the run with E336 before any branch is offered.
  A sweep holds no lock, so its preflight asks nothing.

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

- retry a lock read before calling the lock lost ([8733c32](https://github.com/yohimik/dispat/commit/8733c32afcaf3d28c5b86e37a2d812a00b4daa57)) (by yohimik, Claude Opus 5.5)
  A distributed release asks the remote, before every assignment and every
  publication authorization, whether it still holds its release lock. One
  failed read counted as a lost lock, and a read that never answered held
  every later check of the run behind it. Each read is now bounded at fifteen
  seconds, and a failed read is read again, up to three reads one and then two
  seconds apart, with each retry logged at warn level. A remote that shows
  another lock object, or none, is still a loss at once. A remote that no read
  reached is a lock the run cannot show it owns: new effects stop exactly as
  they do for a loss, the lost line names the reason `unverified` instead of
  `lost`, and the lock, still the run's own, is given back. A cancelled lookup
  is not a loss.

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

- move a shared-version group as one when a member got ahead of its provider ([bfc8832](https://github.com/yohimik/dispat/commit/bfc883203fb5b9f29db9389b1e7a2a2ec4c7e8a5)) (by yohimik, Claude Opus 5.5)
  A member of a fixed versioning group that released on a change of its own
  while its provider's publish failed is still owed the provider's version, and
  the run that publishes the provider plans it again. The group measured its
  members' pending work against the commit of the tag holding the group's
  version, which is exactly where that owed contribution sits, so it treated the
  contribution as work the group had already versioned: the member caught up
  alone at the next patch while the rest of the group stayed on the old version
  until a later run rode them up. An owed contribution is no longer masked, so
  the whole group moves to the version the catch-up needs in one run.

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

### Dependencies

- [config](https://github.com/yohimik/dispat/releases/tag/pkg/config/v1.0.2-rc.1): 1.0.2-rc.0 -> 1.0.2-rc.1
- [writer](https://github.com/yohimik/dispat/releases/tag/pkg/writer/v1.2.2-rc.1): 1.2.2-rc.0 -> 1.2.2-rc.1
- [manifest](https://github.com/yohimik/dispat/releases/tag/pkg/manifest/v1.2.2-rc.1): 1.2.2-rc.0 -> 1.2.2-rc.1
- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.5): 1.11.0-rc.4 -> 1.11.0-rc.5
- [scanner](https://github.com/yohimik/dispat/releases/tag/pkg/scanner/v1.2.2-rc.1): 1.2.2-rc.0 -> 1.2.2-rc.1

### Authors

- yohimik
- Claude Opus 5.5


## services/dispat/v1.11.0-rc.5 (2026-09-23)

### Fixes

- isolate TinyGo fixtures from reporting-tool dependencies ([03ea15f](https://github.com/yohimik/dispat/commit/03ea15fdc0342d20e3dcf01a7fb9cde87b1bb513)) (by yohimik)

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

- [config](https://github.com/yohimik/dispat/releases/tag/pkg/config/v1.0.2-rc.0): 1.0.1 -> 1.0.2-rc.0
- [manifest](https://github.com/yohimik/dispat/releases/tag/pkg/manifest/v1.2.2-rc.0): 1.2.1 -> 1.2.2-rc.0
- [scanner](https://github.com/yohimik/dispat/releases/tag/pkg/scanner/v1.2.2-rc.0): 1.2.1 -> 1.2.2-rc.0
- [writer](https://github.com/yohimik/dispat/releases/tag/pkg/writer/v1.2.2-rc.0): 1.2.1 -> 1.2.2-rc.0

### Authors

- yohimik


## services/dispat/v1.11.0-rc.4 (2026-09-23)

### Features

- carry a sweep's declared outputs back to the orchestrator ([204ba42](https://github.com/yohimik/dispat/commit/204ba42f3b1a13bd3f50eabc7bfc8f55a699c3bb)) (by yohimik, Claude Opus 5.5)
  A sweep task that ran on another machine left what it wrote there.
  `runOutputs`, read from the entry configuration alone, now names the
  folders a script's tasks write, relative to the root of each package's
  repository. After a delegated task succeeds, the node captures those roots
  under the manifest and the transfer ceilings every output set is held to;
  a root the script did not write is admitted as empty, a deliberate
  difference from a build output root. The orchestrator verifies each set
  through the one validator and records it beside the sets already admitted.

  Every task of a sweep writes into one root, so the orchestrator merges
  instead of replacing: each file is staged and verified, then moved into
  place file by file, replacing the file of its own path and keeping every
  other file of the root. A set is installed all or nothing, and a move that
  fails puts back what it already moved. The merge waits until every task has
  answered: two tasks writing one path with different bytes fail the sweep
  with E227 naming the path and both tasks, and neither task's set is merged,
  so the root holds neither file. Identical bytes are merged once. A task
  placed on the orchestrator writes into the checkout directly and captures
  nothing.

- run script sweeps on worker nodes ([9d74ac8](https://github.com/yohimik/dispat/commit/9d74ac870487dbb6045990ee1a096c0127474230)) (by yohimik, Claude Opus 5.5)
  `dispat run` had no distributed path: a sweep ran every package's script
  in this checkout whatever `execution.workers` said. With worker links,
  from the file or from `--worker`, a sweep now runs the way a distributed
  release runs its task graph. The refusals come first and are a release's:
  a worker, or a process under worker authority, may not start one, and a
  lock bypass beside worker links is refused with E225. The plan is fixed
  and named, every link is probed, and each package's task goes through the
  coordinator with the new kind `run`, placed by the package's own `runOnly`
  as its build would be, the orchestrator last under `both`.

  A sweep task carries the script's commands and nothing around them, the
  computed environment with the static pairs unresolved, and the package's
  input closure; it installs nothing from other tasks. The node runs it
  with DISPAT_STAGE=run:<script> and returns its exports, which are merged
  onto the release so a consumer on another machine reads its providers'.

  A sweep takes no release lock: it records nothing and authorizes no effect,
  so its messages are bound to a generation drawn from its own run identity,
  and a release of the same repositories may run beside it. A distributed
  sweep ends with the summary a distributed release prints, one line per
  task with its node, its computation and its exports count. Without links
  nothing changes, except that a package whose `runOnly` pins its build to a
  worker is refused with E225 instead of being run on this machine.

- name a worker on the command line ([4de5d48](https://github.com/yohimik/dispat/commit/4de5d480c45ecb3e1fef20cb3edd389413f48401)) (by yohimik, Claude Opus 5.5)
  A pipeline that creates a worker machine a minute before the run cannot
  write it into the committed file. `--worker name=endpoint`, repeatable on
  release, run and status, adds one link to the entry configuration's
  `execution.workers` before anything is validated, so a link stated on the
  command line is held to every rule a configured one is: the node name, the
  credential-free endpoint, the folded uniqueness against the file's own
  links and the signing secret the file has to name. A refusal names the
  value the operator typed, never its endpoint.

  A malformed value is a usage error. Under worker authority, or on a node
  whose file says `role: worker`, the flag is refused with E226: a worker
  never dispatches to a pool. The links are no part of the plan digest.

- read and check the run outputs a configuration declares ([235bd00](https://github.com/yohimik/dispat/commit/235bd00006ea5008b3257b8b1719ca63a39f7040)) (by yohimik, Claude Opus 5.5)
  `runOutputs` is read from the root file and refused anywhere else as an
  unknown key. Every root is held where the file loads to the shape a build
  output root is held to, worded for a path relative to the repository root,
  and one script's list holds no root twice or one inside another. Once every
  package is known, a root that is or holds a package folder, or that overlaps
  a package's declared build output root, is refused at discovery, so `dispat
  status` reports it. In a composed workspace the entry's roots are resolved
  against the repository of every swept package. Every refusal carries E225.

  The path rules the two keys share are one function now; the build outputs'
  own refusals read exactly as before.

- report computed, admitted, published and recorded outcomes apart ([71eb3e7](https://github.com/yohimik/dispat/commit/71eb3e78dc7b11b1f72ddd18d931a5f3661157ff)) (by yohimik, Claude Opus 5)
  A completed task is not a released package, so a distributed run now prints one
  line per task in plan order with the four outcomes in four columns, the
  machine each frame ran on including this one, the providers it prepared without
  releasing them, the dependents it never attempted and the publications it
  cannot account for. A totals line counts each of them separately, and an
  execution metrics line states what the run cost without comparing it to
  anything.

- start no new effect after the lock is lost, and retain the one exclusion that has to survive ([93b4038](https://github.com/yohimik/dispat/commit/93b4038d02b4cf68b911bd17a3b5807cae8dd18e)) (by yohimik, Claude Opus 5)
  Ownership was verified before the plan was fixed and never again, so every
  assignment written afterwards was a new effect started on a check that was
  minutes old. It is asked again of the remote before each one, cached for a few
  seconds so a fan-out costs one query per owning repository, and a loss ends the
  attempts already in flight as an interrupt does. A run that authorized a
  publication it cannot account for now leaves that repository locked, with the
  order of recovery named instead of an instruction to delete a tag.

- hold capacity until acknowledged cancellation ([2875bf6](https://github.com/yohimik/dispat/commit/2875bf6d603bc947634951209403f9479d61a72f)) (by yohimik)
  A wait that elapsed says what the run stopped expecting and nothing about the
  machine at the other end, so a node slot now comes back only on a result, on
  an acknowledged withdrawal, or on a coordination ref this run revoked before
  anybody claimed it. An assignment that merely queued behind another run is
  revoked and placed again under an attempt of its own, so queue time is no
  longer charged as run time, and every assignment carries the deadline its node
  enforces on its own clock.

- withhold reauthorization while a publication outcome is unknown ([2875bf6](https://github.com/yohimik/dispat/commit/2875bf6d603bc947634951209403f9479d61a72f)) (by yohimik, Claude Opus 5)
  An authorized publisher that never reported is withdrawn and asked what it had
  got to. A node that stopped before its publish command began leaves an outcome
  the run knows; one that stopped inside it, or never answered, leaves one nobody
  here can establish, so the package fails at publish with no tag, no record and
  no second attempt under that authorization, and the repository it was
  publishing into is remembered as one whose exclusion has to survive the run.

- revalidate relevant inputs and lock ownership before authorizing a publication ([6c0b32a](https://github.com/yohimik/dispat/commit/6c0b32a81a057a1458c7ae3f2cc2650d54cff9d6)) (by yohimik, Claude Opus 5)
  A distributed run asks three things in the moment between a packages
  beforePublish hook and its publish command: whether it still holds the
  owning repositorys lock, whether the fleet is still the one the plan was
  computed over, and whether anything the artefact was built from moved
  after the build consumed it.

- publish from workers under orchestrator authorization ([b2db70c](https://github.com/yohimik/dispat/commit/b2db70cb96a8b1a074b0925f6fe62489ccecb4d2)) (by yohimik, Claude Opus 5)
  A publish stage of a space with no login script and an explicit runOnly
  worker value now runs on a node, behind the ready and go handshake: the
  node installs the packages own admitted outputs, runs the beforePublish
  hook and waits, and the run authorizes the command once, after it has
  revalidated what only it can revalidate.

- prepare unreleased providers without adding releases ([a2544c6](https://github.com/yohimik/dispat/commit/a2544c699272710d0e9b0aa7f43d53efd675ee97)) (by yohimik, Claude Opus 5)
  A consumer compiles against the folder its provider builds whether or not
  this run releases the provider, so a run that delegates builds now builds
  such a provider once, under the environment dispat run gives the same
  package, and admits its outputs through the path every other build output
  takes. Nothing about a release is invented for it: no version, no tag, no
  changelog, no record, no event and no plan entry.

- place each stage on the orchestrator or a worker as runOnly says ([779a2a9](https://github.com/yohimik/dispat/commit/779a2a93670f3ec4e9e4da725635efacfe13e414)) (by yohimik, Claude Opus 5)
  The orchestrator joins its own pool as a node of last resort: a build it
  takes captures, describes and admits its outputs through the path a
  worker's result travels, so a consumer cannot tell the two apart.

- let consumers build beside a provider and publish after it ([33ebac3](https://github.com/yohimik/dispat/commit/33ebac351b3b5c2f9d3fc147eeb427c70bc16388)) (by yohimik, Claude Opus 5)
  The provider relation resolves onto two questions rather than one flag:
  what a consumer's version and build stage waits for, and whether a
  provider that failed outranks a consumer reason of its own. A deploy-order
  provider states `none` and its consumers build beside it while their
  publications still follow.

- transport dependent build outputs between workers ([ef07597](https://github.com/yohimik/dispat/commit/ef07597002caba1ee824c59e2162a5ffcbe12206)) (by yohimik, Claude Opus 5)
  A node that finished a build captures its declared outputs into the same
  compare-and-swap push that reports the task, so the report and the bytes
  it describes travel together. The orchestrator admits the set against the
  roots the plan declares, installs it into its own checkout so that the
  stages which stay here still see the files, and names the admitted
  manifest to every consumer in the closure; when a consumer reads a
  different mailbox the object is relayed onto it as an immutable branch.
  A consuming node verifies the manifest it fetched against the digest it
  was assigned and installs every root of every input before its first
  command, so a prerequisite that cannot be retrieved and verified fails
  the task rather than becoming a build against whatever was there.

- bind declared build outputs to a verified manifest ([117911e](https://github.com/yohimik/dispat/commit/117911e16b5a55e9efafb7346b07effa1e8697ce)) (by yohimik, Claude Opus 5)
  Source synchronization alone does not make a provider's ignored dist
  folder available to a consumer on another machine, so a declared output
  set is captured into a tree of its own and described by a manifest bound
  to the run, the plan, the task attempt and the states the build
  consumed. One validator holds that description to every rule, so the
  orchestrator that admits a set and the node that consumes it cannot
  disagree about what a usable set is, and installation assembles the whole
  set before it replaces a declared root.

- let a task raise webhook events from its worker ([086db23](https://github.com/yohimik/dispat/commit/086db23f2d98d1f79218e1fdda7d358c1036c97b)) (by yohimik, Claude Opus 5)
  Reporting progress writes no release ref and starts no release, so a build
  script may raise its own events wherever the build was placed. Refusing the
  word under worker authority made moving a build to another machine a change
  in what a repository's receivers hear, which a placement decision may not be.

- name the node on every log line and webhook event of a distributed run ([52b1d78](https://github.com/yohimik/dispat/commit/52b1d780109535cfbbc46b96c12e3c16cedba91c)) (by yohimik, Claude Opus 5)
  A release spread over several machines is read from several logs at once, so
  every process taking part says who it is: the run logger is derived once,
  where the configuration is first known, and the dispatcher stamps the same
  two names on every event that leaves it. A line or event about another node
  names that node in a field of its own, which is what the orchestrator side of
  gates 6 and 7 now uses. A repository that states no execution object writes
  and delivers what it always did.

- let a standalone package live at the repository root ([95f7660](https://github.com/yohimik/dispat/commit/95f76602f44f40d41d8635e94eb5cdfb0e01c7a1)) (by yohimik, Claude Opus 5)
  A `packages` entry may name "." so a single-package repository declares its
  one package as the repository itself. The root configuration file is not
  merged in as that package's own folder layer, the invocation folder no
  longer infers it as a selection, and revertOnFail is refused on it.

- delegate build stages to workers from a prepared snapshot ([4223a57](https://github.com/yohimik/dispat/commit/4223a5745eb9d707887165d37ed9c08266a8b8a5)) (by yohimik, Claude Opus 5)
  Every build frame of a distributed run is executed on a worker node, from
  a commit whose parent is the planned head and whose tree is the working
  state as it stands. The version and syncLock frames stay here, bracketed
  by the guard that keeps their writes out of a snapshot somebody is taking.

- preflight every worker before dispatch ([9a3ebce](https://github.com/yohimik/dispat/commit/9a3ebcea17d33388330dc02bc16981ca7bd7348d)) (by yohimik, Claude Opus 5)
  A release that delegates work asks every configured node what it is once the
  plan is fixed and before the first hook: the protocol version, the platform,
  the capacity and the transfer ceilings have to admit the work this plan would
  place on the pool, and a node that cannot answer fails the run with nothing
  published and nothing tagged. The coordinator owns every ref the run creates
  and closes them before the locks go back.

- add the worker command and its signed git mailbox ([c1620b1](https://github.com/yohimik/dispat/commit/c1620b16d0341b2294b8836faa95fd3a6452ef87)) (by yohimik, Claude Opus 5)
  A serving node is started with `dispat worker`: it reads the work addressed
  to it from a git repository used as a mailbox, answers a probe with what it
  is, and refuses everything else with a stable reason and no echo of what it
  refused. One goroutine owns the poll, the memo, the object cache and the
  record of what has already been answered.

  Every message is authenticated by an HMAC over the kind of message and the
  exact document bytes. The kind has to be inside the code, because which
  message a document is comes from the name of the file it travels under:
  without it, anybody able to push to the mailbox could publish an authentic
  withdrawal as an authorization without ever holding the secret. Every message
  after the first also names the commit it answers, so an authentic message
  cannot be replayed at another position of its branch.

- derive an ownership generation from the held release locks ([187456f](https://github.com/yohimik/dispat/commit/187456fe59bbc3e4a3d4e1bd08a1bfc9cb07b75d)) (by yohimik, Claude Opus 5)
  Publication is authorized under the ownership the orchestrator still holds
  (CCME 28.6), so ownership has to be a question with a remote answer and a name
  of its own. IsHeld compares the tag object the run pushed with the one the
  remote advertises, the generation is a sha256 over the sorted locks, and the
  acquired locks are kept so both can be asked later.

- add compare-and-swap transport plumbing ([1c916c6](https://github.com/yohimik/dispat/commit/1c916c6322af2cbdde08db64c1b6511d327f6681)) (by yohimik, Claude Opus 5)
  A coordination branch moves by one leased push, so the remote decides who won
  and no reader has to trust a check it made a moment earlier. A rejection is
  told from a transport failure by the porcelain status flags rather than by
  git's wording. git prints those flags on standard output and still exits
  non-zero, so the leased pushes read a failed command's output through the
  streaming runner. Every other caller keeps the contract it was written
  against: a failed invocation returns nothing beside its error, which matters
  because rev-parse echoes an unknown argument on its way to failing.

- fix a plan digest over semantic input ([1a914e9](https://github.com/yohimik/dispat/commit/1a914e9be4b5362c4c716763d4266a03c2daa1e0)) (by yohimik, Claude Opus 5)
  The orchestrator of a distributed run has to name the plan it fixed so every
  node can tell which release it is taking part in (CCME 28.3), and the name has
  to follow what is released rather than where the release runs (17.2). The
  digest is a sha256 over a canonical document that serializes no map, and it is
  computed and reported only where workers are configured.

- refuse a release under worker authority or a lock bypass with workers ([731782c](https://github.com/yohimik/dispat/commit/731782c77d378eb41ed17051486aaee44bc0ebdf)) (by yohimik, Claude Opus 5)
  A release is started by an orchestrator, so the two states that are not one
  refuse before the first lock is pushed: a node whose configured role is worker,
  and a process executing somebody else's task, which is a marker the worker's
  task runner puts in the environment of every command it starts. The marker
  reaches a build script the way every other variable does, so the command line
  refuses the release and the commands that write a native release ref however
  deeply they are nested, and leaves the helpers a build legitimately runs alone.

  A run that delegates work is held to two further rules, and both are answered
  before anything is dispatched. The unsafe lock bypass exists for a repository
  with no remote to coordinate through, and a run reaching other machines is the
  opposite situation, so the configured switch, the environment switch and a peer
  that states one for itself each refuse the run rather than warn it, naming the
  repositories and the setting the warning would have named. The variable naming
  the signing secret has to hold something, and the refusal names the variable
  rather than reading it.

  Every refusal carries the numbered code dispat has always printed and, beside
  it, the machine-readable outcome class the specification requires, so a CI job
  can switch on the class without learning the numbers. The six classes and the
  codes this profile owns are declared together for that reason. Execution
  settings an imported or linked peer states are reported ignored once per run
  and are never read: any peer may be another run's entry, and a checkout that
  travels to another machine does not get to say what that machine may do.

- resolve build outputs and platforms through the ladder ([8385235](https://github.com/yohimik/dispat/commit/8385235bdb801f2f0818008ce855fdd42c049bc9)) (by yohimik, Claude Opus 5)
  The two keys have a line in all four field tables and fold through the same
  merge every space-shaped key does, so a package folder's own file outranks
  the space folder's file, which outranks the root file's space entry, and a
  stated list replaces the inherited one rather than adding to it. What a
  package ended up with lands on its resolved space, and `dispat status
  --log-level debug` names both lists on the package's resolved line when it
  has them, which is the one place a reader can check the ladder without
  starting a release.

  Every rule is one E225 refusal naming the key path. An entry has to be a
  relative slash-separated path inside the package folder, with no `..`, no
  `.git`, no backslash, no colon and no NUL, and no entry may be another
  entry's folder, because a root travels whole. A platform is os/arch and may
  not be stated twice.

  The last rule needs every package to be known: folders may nest, so two
  packages can come to claim one folder, and its contents would then be
  attributed to whichever build finished last. Discovery resolves every
  declared root against its own package folder and refuses an equal, a
  containing or a contained pair, naming both packages and both paths. The
  comparison folds case, because a checkout on a case-insensitive filesystem
  would merge the two.

  A root is installed by replacing the folder it names, so two more shapes are
  refused for what installing them would destroy: the package folder itself as a
  root, and a root that holds another package folder, whether or not that nested
  package declares anything.

- validate execution settings at load ([1a06f66](https://github.com/yohimik/dispat/commit/1a06f6664568c5738d0870f31a4360c6b6caa382)) (by yohimik, Claude Opus 5)
  The key has a line in the root object table alone, so a space, a package or a
  folder file refuses it as an unknown key: a checkout that travels to another
  machine must not be able to tell that machine what role it plays. Every rule
  it is held to is one E225 refusal naming the key path, before any lock, plan
  or command: the role vocabulary, a capacity below one, the node names, the
  credential-free mailbox addresses, the variable naming the signing secret,
  and the bounds a distributed run waits and transfers under. A refused address
  is named with its user half, query and fragment taken off, because those are
  the three places a credential would sit and the refusal is the one place the
  value would otherwise be written into a log.

  The settings are read from the entry configuration alone. An imported or
  linked peer may state its own object, because any peer may be another run
  entry, and it is validated with that file and never consulted. Nothing reads
  the settings yet.

- share a version prefix without sharing counter and channel ([3d65177](https://github.com/yohimik/dispat/commit/3d65177421bbbb31b329df714afb87935b9e1020)) (by yohimik, Claude Opus 5)
  A versioning group held its members to one prerelease counter and one
  channel, which is right when the version is a badge of the release itself
  and wrong when the group shares only a prefix: a retry after a partial
  publication burned a counter for members that had nothing to add, and
  ending one member's train ended everybody's.

  The two axes are now selectable per group, and the rule is one sentence: the
  group engages when a part of the version it shares moves. With a counter of
  its own each member continues from its own baseline, so a retry plans the
  failed run's versions for the legs that failed and nothing for the ones that
  published; with a channel of its own only the packages a directive names
  enter or leave a train, while a movement of the shared prefix still takes
  every member, each on its own line. Both axes default to the behaviour they
  replace, so no group's plan changes until it opts in.

### Fixes

- read back a created release whose notes are longer than an error message ([18dc54f](https://github.com/yohimik/dispat/commit/18dc54f9a4d6dae884611e89fae4bb6628924793)) (by yohimik, Claude Fable 5.1)
  GitHub created the candidate's release and echoed its 63,627 bytes of notes,
  and the client refused the answer as larger than the 64 KiB bound sized for
  an error message, failing a publication the server had already performed
  and leaving the release without its binaries. Reading one release, created
  or looked up, is now bounded at 1 MiB, above the 125,000 characters of notes
  GitHub accepts plus their escaping and the release's metadata.

- carry the exit status of a command that failed on a node into the run's message ([ff002eb](https://github.com/yohimik/dispat/commit/ff002eb7f97eb3a4955e0cb5eaa806b9a1e32345)) (by yohimik, Claude Fable 5.1)
  A node reported a failed frame with an exit field nobody filled, so the run
  said "exit 0" of every script that failed on a worker, and the operator had
  to open the node's log to learn the status. The node now reads the status
  off the command's error, through whatever wrapping the sequence added, and
  the run names it; a failure that was not a command's, an input, a deadline
  or a refusal, names none.

- show a sweep's run outputs and a named worker in the example files ([1de3ede](https://github.com/yohimik/dispat/commit/1de3edec4c32b54da09ff276cbb56ecd4713377e)) (by yohimik, Claude Opus 5.5)
  The main example pair declares a `test` script whose reports land under
  the repository's `coverage/`, and `runOutputs` naming that folder, with a
  comment saying what a distributed sweep does with it. The orchestrator
  example says that a pipeline can name a worker it created with `--worker`.

- admit a build's outputs under the attempt that produced them ([f096061](https://github.com/yohimik/dispat/commit/f096061da8068d2a68de196a141e5746772e15c5)) (by yohimik, Claude Opus 5.5)
  A task whose assignment queued unclaimed is revoked and placed again as
  its second or third attempt, and the node binds the outputs it captures to
  that attempt. The orchestrator held every admitted set to attempt 1, so the
  build that finally ran was refused as `output-identity` and its package
  failed although nothing about it was wrong; a prepared provider placed
  again failed its consumers the same way. The admission now expects the
  attempt that answered.

- attribute a unit's sources to a dependent within the unit's depth of it ([e461d7d](https://github.com/yohimik/dispat/commit/e461d7d9b7869b7f7d231ae21625e95382edafc1)) (by yohimik, Claude Fable 5.1)
  The bump axis credited the unit's whole source set to every dependent the
  walk reached, so a consumer two edges from one source and one from another
  was owed by both, and one that consumes only one of the packages a unit was
  written over was told it releases because of the other. §9.2 attributes
  from(d) = {P in sources : dist(P, d) <= depth}, §13.4a's reaching(u, D), and
  draws the owed set from it; a source the target does not depend on within the
  unit's depth owes it nothing, whatever delivered says of the pair. A consumer
  that ui had delivered a shared commit to was released again on core's
  account, two edges away.

  The reaching set is read off the cached per-source walks the composed walk is
  built from; a unit over one package reaches every target from it and pays
  nothing. owedSources takes the set in name order and answers a subset in that
  order. TestMultiScopeSourceOutsideTheManifestsStaysOutOfUpdates pinned the
  old attribution and now expects the provenance the specification states.

- say in the candidate notes how a proceeding consumer is caught up and where it is not ([e8ce18b](https://github.com/yohimik/dispat/commit/e8ce18b38833ca0e6ca425f58d40e56a0e94aeed)) (by yohimik, Claude Fable 5.1)
  The caption gains the card's catch-up paragraph, which fits its limit, and
  both gain the departure the specification's history entry names: an app that
  released past a failed library is caught up only when it is in the run where
  the library publishes, until owed windows and E201 land.

- capture build outputs as the build wrote them, whatever the checkout's attributes say ([9f649f8](https://github.com/yohimik/dispat/commit/9f649f88172d02fe4031b5be6bf5b9591e9c031f)) (by yohimik, Claude Fable 5.1)
  Build outputs were captured with `git add`, which applies the checkout's
  `.gitattributes` to whatever it stages: a `text` attribute rewrote every
  CRLF pair inside three libraries of a project that marks its whole tree as
  text, and the consumers installed corrupted binaries that the project's own
  integrity check refused. A build output is not source. The forced capture
  now hashes every file with no filter or conversion, records links and
  nested repositories as git would, and fills the temporary index by hand;
  the source snapshot keeps git's conversion, which is what a checkout of it
  expects.

- let a publishing node answer what it refused and read a withdrawal of an unread authorization ([80e9aab](https://github.com/yohimik/dispat/commit/80e9aabe6e290e488c43b18bda0430e0c03efc95)) (by yohimik, Claude Fable 5.1)
  A node that refused an authorization, a withdrawal or a stray message
  leased its failed result over the ready commit although the branch had
  moved past it, so the result could never be written and the run waited out
  its task deadline; for an authorization the run had written itself, such as
  one the node read after its expiry, the run then reported an outcome it
  could not establish and retained the release lock for a command that never
  started. The refusal is now reported on top of the message it refused.

  A withdrawal the run wrote on top of an authorization the node had not read
  yet was refused as a replay, because the node compared it with the ready
  commit it was waiting at. That is the ordinary shape of a run interrupted
  within one poll interval of authorizing. The authorization beneath the
  withdrawal is now read and verified, expired or not, and the withdrawal is
  acknowledged; the fence before the command reads a withdrawal that landed
  after the authorization the same way.

- qualify a tag commit without a branch that nothing can take ([729ef32](https://github.com/yohimik/dispat/commit/729ef327826c53c9163c8c309af241ae75b37456)) (by yohimik, Claude Opus 5)

- name the dead-pickup lookup apart from the field it fills ([773f9dc](https://github.com/yohimik/dispat/commit/773f9dceea8db2dd1aea4a95ca5b62bfd5fb4774)) (by yohimik, Claude Opus 5)
  A field on the task context and a method promoted onto it from the run
  shared one name, so which of the two a reader sees depended on the
  receiver they were looking at.

- write this change's comments and rows without em dashes ([e786124](https://github.com/yohimik/dispat/commit/e78612479c41366d56162b4061fddfb9834e8217)) (by yohimik)

- reconcile a proceeding consumer to what its providers published ([e598046](https://github.com/yohimik/dispat/commit/e598046519a7cd7488d82c9d14737ab2faebaf51)) (by yohimik, Claude Opus 5)
  A consumer that proceeds past a provider which died after its version
  stage had manifests naming a version nobody will ever publish. Its
  reconciliation is redone before its publish, against the providers that
  are still alive, and a consumer whose build already embedded the planned
  version is blocked with W194 rather than silently rebuilt. The blocking
  rule itself is read as the specification writes it: every admitted cause
  of the release, not any own reason.

- admit a provider's unit for a consumer until a release of the provider delivered it ([47c2cb2](https://github.com/yohimik/dispat/commit/47c2cb2e367496aa5d4ace1b63b32558f75bcd16)) (by yohimik, Claude Opus 5)
  The bump axis asked only whether the dependent had released past the
  commit, so a consumer that proceeded on a reason of its own while a
  provider failed or was held was never planned again: it kept the
  provider's previous version for ever and reported nothing. Admission now
  follows delivery, for the sources that still owe the dependent a version.

- describe the execution keys in the example configuration ([a38be82](https://github.com/yohimik/dispat/commit/a38be821ed3c3a0c7900cf4f450196c74ac5e5c5)) (by yohimik, Claude Opus 5)
  The orchestrator and worker examples were written while the profile was being
  built. Publication is delegated only by an explicit runOnly, a build under
  `both` may run on either machine, and the transfer window and the task
  deadline bound what the finished code bounds.

- re-read the branch when a withdrawal loses its lease ([8eeaad4](https://github.com/yohimik/dispat/commit/8eeaad4e8300fbe6acee01dbed6e24494fa218bb)) (by yohimik)
  Both parties advance one branch under expected-old checks, so a withdrawal
  written against the object the run last saw loses to a node that moved the
  branch meanwhile, and that is the ordinary case: a claim reaches the poller up
  to one poll interval after the node wrote it, and an interrupt inside that
  window was leased against the assignment and wrote nothing at all. The branch
  is asked where it is, once, and the withdrawal is written against that; an
  attempt already at its terminal message needs none.

- read the branch before calling a publication outcome unknown ([75d0d5b](https://github.com/yohimik/dispat/commit/75d0d5b26beb260360c87e7ec491ae66d82dc664)) (by yohimik)
  An authorization this run could not write was classed by the shape of the
  push failure, so a push that never left the machine was treated as one whose
  answer was lost: the package became an unknown outcome and its repository was
  left locked although no node could have been told anything. The branch is
  asked instead, which is what answers the question: a tip still carrying the
  ready commit carries no authorization, and only a branch that moved or cannot
  be read is the case the mark before the push exists for.

- write a withdrawal on a context the interrupt did not cancel ([349ddb2](https://github.com/yohimik/dispat/commit/349ddb2eb8887db2121c4f72056fc3da10091d70)) (by yohimik)
  The withdrawal of an in-flight attempt went out on the caller context, which
  for the commonest reason to withdraw one is already cancelled: an interrupted
  run wrote no cancellation at all, so the node kept building, its slot was held
  for nothing and a publisher was left with no answer to the one question that
  has to be answered before a lock goes back. Both the withdrawal and the wait
  for its acknowledgement are now bounded by the run cancel wait and detached.

- take over a stale node lock without taking a fresh one ([178bc01](https://github.com/yohimik/dispat/commit/178bc01e4f1d7db73ce9700b2110b2d7cb74c26c)) (by yohimik)
  Two processes that read the same stale worker state lock could interleave a
  remove and a create, so the second removed the first fresh claim and both
  believed they owned the folder, each holding half the record of what had been
  answered. The stale lock is renamed aside and what was renamed is examined: a
  live claim is put straight back and its owner reported, which is what the
  refusal always promised and what a plain remove could not deliver.

- keep the orchestrator own capacity and retry a raced capture ([22aa718](https://github.com/yohimik/dispat/commit/22aa718768c237f5856024e7fe998355500988dc)) (by yohimik, Claude Opus 5)
  Two conditions on the machine that owns the run. A frame placed here held a
  lease that could be leaked, so a local frame that ended in anything but a
  reported result took this node out of its own pool and with it every frame
  only this node may run. And the capture of a prepared input state stages the
  repository and then hashes it, so a changelog the recorder renames into place
  while another package is dispatched failed the capture and the innocent
  package with it.

- authenticate a cancellation and find a result below the tip ([d337838](https://github.com/yohimik/dispat/commit/d3378382c22f43b537989fd859082fba4939a832)) (by yohimik, Claude Opus 5)
  Two messages of a coordination branch were believed for the word in their
  commit tree rather than for their signature. An attempt whose result was
  buried under one foreign commit waited out the whole task deadline and took
  its node out of the pool, and a publisher acted on any tip that said cancel,
  so whoever could write into a mailbox could refuse every publication of every
  run. The chain under a tip is read for the step that answers the attempt, and
  a withdrawal is held to the rules an authorization is held to.

- keep a node polling past an unreadable branch and a long task ([4092628](https://github.com/yohimik/dispat/commit/40926281a93283389babe41c554306baa7fe06d1)) (by yohimik, Claude Opus 5)
  A serving node stopped seeing its work in three ways. One ref that lists and
  does not fetch failed the whole batched fetch and with it every other branch of
  that tick. A prepared input state or a relayed result in the node own namespace
  was read as work and reported as an assignment nobody could read. And the idle
  clock was a timer reset on progress, so a task that outlasted the timeout was
  followed by an immediate stop and a node that had just started could stop
  before it had served anything.

- give a result that carries build outputs the transfer window to report ([f0c9e95](https://github.com/yohimik/dispat/commit/f0c9e9594fc87dda325aa323a1a82de53bd23cca)) (by yohimik, Claude Fable 5.1)
  A finished task reported on a context bounded by the thirty seconds a small
  document needs, and a result carrying a build's outputs is the push of those
  outputs: a 1.7 GB install tree was killed mid-push on a real run and the task
  never reported. Such a result now travels under the configured
  transfer.timeout; a result carrying nothing keeps the short bound, so a node
  asked to stop is not held for the transfer window by a report with nothing
  to transfer.

- let a consumer with work of its own proceed under a none relation ([ae635e5](https://github.com/yohimik/dispat/commit/ae635e5a4fb5a1ce6cbf5a5b09e5bb5ee68f0142)) (by yohimik, Claude Fable 5.1)
  The repository owner's rule: a consumer with a change of its own proceeds
  past a provider that failed or was skipped. isBlocking was true unless
  stated under a none relation, which skipped such a consumer; it is now
  false unless stated there as under build, an explicit opt-in to the
  unconditional skip, and stays true under publish, where the consumer's build
  takes the provider's publish as its input and no work of the consumer's own
  can stand in for an input that never existed.

- read a coordination branch again when reading it failed ([c8fec92](https://github.com/yohimik/dispat/commit/c8fec924f1350e688e1fe2fefd54051182bcdc3f)) (by yohimik, Claude Opus 5)
  A poll remembers every branch whose objects it fetched, so that an
  unchanged branch is not read twice. The memo was recorded before the
  caller had made anything of those objects, so a local git failure while
  resolving the chain or reading the message counted as having dealt with
  the branch: a tip that never moved again was never offered a second
  time, and one failed read cost the whole task deadline on either side.
  Such a branch is now reconsidered, while a message this protocol refuses
  still is not, because reading it again reaches the same decision.

- materialize a task's repositories outside in ([7c0d2be](https://github.com/yohimik/dispat/commit/7c0d2be05b185e951e64da081d5ba07291e72879)) (by yohimik, Claude Opus 5)
  A composed workspace hands a node one worktree per repository of the
  package's input closure, and the closure named the repository that owns
  the package first. In a linked fleet the peer holding the entry's own
  checkout is not that repository, so the nested checkout was created
  first and the entry's worktree was then refused the folder the nested
  one had just made: every delegated build of a package a peer owns failed
  with E227. The order is the layout's now, shallowest path first.

- admit no output set from a publication ([12869b0](https://github.com/yohimik/dispat/commit/12869b0d2dd955bb7e2cc3b50d410e041cf02f40)) (by yohimik, Claude Opus 5)
  A publish task describes no outputs of its own, so running its result
  through the build admission asked a publisher for a set this run had
  already admitted from the build and refused the publication for not
  having one. An authorization is also never issued twice, and the second
  request is refused without a second withdrawal.

- report a preparation once it has an outcome ([f5348ed](https://github.com/yohimik/dispat/commit/f5348edf6cfecec8c5f2c60cabc6ddf99f34006d)) (by yohimik, Claude Opus 5)
  The line that opened a preparation said the provider had been built before
  its first command ran, and the record it leaves is a decision with two
  branches, which belongs in a function that returns from each of them.

- count only declared providers as a release reason ([7bec6e5](https://github.com/yohimik/dispat/commit/7bec6e525ad542ff4b1ccfd30079d6888435e641)) (by yohimik, Claude Opus 5)
  A provider reached through a package this run does not release hands
  the consumer no version to pick up, so its publication must not stand
  in for a declared provider that failed (SPEC 19.3, 19.5).

- order publications through packages that are not in the plan ([8b76917](https://github.com/yohimik/dispat/commit/8b769178295c6c9e0fdb3540317c1ca4743df619)) (by yohimik)
  The publish order was taken over the subgraph the plan induces, so a
  consumer and a provider it reaches only through a package with nothing
  to release were mutually unordered and the consumer could publish
  first, against a version nobody had published (SPEC 19.2).

- block a consumer behind a failed provider it reaches through an unreleasing package ([8b76917](https://github.com/yohimik/dispat/commit/8b769178295c6c9e0fdb3540317c1ca4743df619)) (by yohimik, Claude Opus 5)
  The skip cascade read the direct providers alone, so a provider that
  failed left the consumers behind an unreleasing package unblocked
  (SPEC 19.3). Both halves are one walk over the whole graph, and
  ordering without blocking would publish the consumer after a provider
  that failed.

- run a build placed on the orchestrator outside the snapshot guard ([5db2c43](https://github.com/yohimik/dispat/commit/5db2c4362673c5b4303e08445b1b95a98417ee0a)) (by yohimik, Claude Fable 5.1)
  A build frame the orchestrator kept held the shared side of the snapshot
  guard for as long as the build ran, so every dispatch that needed a fresh
  snapshot waited for the longest local build, and a waiting capture held
  every other reader off behind it. The orchestrator takes a build exactly
  when the workers are busy, which is when the next dispatch is about to be
  needed, so the run serialised where it was meant to overlap. The guard
  exists for frames that write the tracked files snapshots are made of; a
  build writes outputs no snapshot carries, and now holds its pool slot alone.

- carry no build outputs to a consumer across a none relation ([1f70e72](https://github.com/yohimik/dispat/commit/1f70e72dca49ff8dacccb70cffadc437a9b06a06)) (by yohimik, Claude Fable 5.1)
  A build task's inputs were the declared outputs of its whole provider
  closure. A provider whose relation is none declares that its consumers'
  builds read nothing it builds, and such a consumer may be building while the
  provider still is, so the closure now ends at that provider and at whatever
  lies behind it on that path. A provider another path still reaches stays an
  input.

- name the resolved relation in the comment that pointed at the old field ([43ea5ad](https://github.com/yohimik/dispat/commit/43ea5add342e9906bf35ca2bb4575a48b990e1af)) (by yohimik, Claude Opus 5)

- order builds through packages that do not build ([e49d3c6](https://github.com/yohimik/dispat/commit/e49d3c6d2a659b1f65334b37f9558fd23c9b2542)) (by yohimik, Claude Opus 5)
  Build order was taken over the subgraph the plan induces, so a provider
  reached only through a package with nothing to release was unordered
  against its consumer. It is now taken over the whole dependency graph and
  restricted to the packages that build, as the publish order is, and a
  `none` hop ends the constraint of every path through it.

- refuse an output link whose target climbs after it descended ([d4e49eb](https://github.com/yohimik/dispat/commit/d4e49ebd5dbae90cb1fe70004a9aa13b1b4f7496)) (by yohimik, Claude Fable 5.1)
  A link target was held to its root lexically, and `sub/../x` reads as `x`
  beside the link. When `sub` is itself a link to a folder higher up, the same
  target resolves above the root the set travelled in, so the lexical answer
  and the file system's differ. A target may now step up only before it steps
  into a name, which is the shape every tool that writes relative links
  produces, and the refusal is the existing link-escape one.

- refuse an output manifest larger than the run allows ([d4e2f18](https://github.com/yohimik/dispat/commit/d4e2f18a59a0a5673473d1933302621c7a46cd53)) (by yohimik, Claude Opus 5)
  A description a reader could not read looks exactly like a node that
  never answered, so the ceiling is applied where the manifest is written
  and the run is told which rule was broken instead of waiting out the task
  deadline. The label a refused frame carries names the two parts of a
  delegated stage that are not commands, so an operator reads what failed
  rather than that something did.

- wait for a starting worker to write its state lock before reading it as stale ([134bf12](https://github.com/yohimik/dispat/commit/134bf129b6af06c69edf0a0882a25606e0fd79df)) (by yohimik, Claude Fable 5.1)
  The lock file is created and then filled with the owning process id, which
  are two operations. A second worker arriving between them read the empty
  file as a lock nobody holds, removed it and claimed the folder, so two nodes
  could serve one state folder with half the record of answered work each. An
  empty lock is now polled for up to a second, and only one that stays empty,
  or that names no process, is replaced.

- read the fleet shape once for the groups and the union-find ([3259267](https://github.com/yohimik/dispat/commit/32592673148a78f4a57a505b83dfe94748fc5c9e)) (by yohimik, Claude Opus 5)
  Both were derived from the links separately, so the centre pass needed a
  guard against a pair the union-find had already joined and no black-box test
  could reach it. One reading of the pairs makes a group and a set the same
  thing.

- keep only the centre fallbacks a composed fleet can reach ([b23c441](https://github.com/yohimik/dispat/commit/b23c441998ecd2b834d89fbc0cc9b1deae78ffd5)) (by yohimik, Claude Opus 5)
  Measure a centre by eccentricity from the two ends of a longest route rather
  than by reading that route back, and drop the join fallback that would need
  two groups with links, which one entry can never compose. Both were branches
  no black-box test could reach.

- join linked groups at their centres in the minimal topology ([83e912f](https://github.com/yohimik/dispat/commit/83e912f5c88b3c1a5c7b53a71425c061c439b0dd)) (by yohimik, Claude Opus 5)
  Every completion of the fleet forest adds the same number of links, so the
  count cannot choose between two proposals. The longest route can, and section
  27.9 charges link evidence and settlement by it. Join each group at its
  centre, hanging every other centre off the centre of the group with the
  greatest radius.

- drop two guards the comparison cannot reach ([623c61b](https://github.com/yohimik/dispat/commit/623c61b0c2699fcce5e55c05c6dd2d23ec83c436)) (by yohimik)
  A release-tag format map is never empty where the records are read, and a
  commit id that is no commit is absent from the head's history for the same
  reason every other absent one is. Neither arm changed an answer, and an arm no
  run can reach is an arm no test can hold to anything.

- compare only the records a release could plan again ([fa4f298](https://github.com/yohimik/dispat/commit/fa4f298e876402346fb1d30461072a982f7d733d)) (by yohimik)
  A name with a release tag's shape and no version in it records no release,
  and the planner already reads neither a baseline nor a duplicate out of one,
  so the comparison skips it rather than refusing a checkout that lacks it.

- let the planner report a workspace it cannot discover ([fa4f298](https://github.com/yohimik/dispat/commit/fa4f298e876402346fb1d30461072a982f7d733d)) (by yohimik)
  The comparison was the first thing on the release path to ask for the
  workspace, so a configuration error arrived as a refusal to release instead
  of the discovery failure it is. It now settles which stores it would read
  before discovering anything, which also spares a run that records nowhere the
  walk, and leaves a discovery error to the planner that reports it.

- warn when commit.verify leaves the records uncompared ([fa4f298](https://github.com/yohimik/dispat/commit/fa4f298e876402346fb1d30461072a982f7d733d)) (by yohimik, Claude Opus 5)
  The setting excuses the read; it cannot make the run read as though the
  records had been compared, because a checkout missing one the remote holds
  can then publish that version a second time.

- create a release tag on the remote and never replace one ([0f3b14e](https://github.com/yohimik/dispat/commit/0f3b14ef7487f1c95943946aa665a34349fb6823)) (by yohimik, Claude Opus 5)
  A release tag travelled with the rest of the push under commit.force, so a
  tag the remote already carried was overwritten: a published record moved onto
  whatever commit the pushing clone had planned. Each record now travels leased
  against its own absence, which is one operation rather than a read and a
  write, and the remote decides. A name it already holds at this release's
  commit is the retry of a write whose answer was lost and is reported as
  already recorded; a name it holds elsewhere is left exactly where it is and
  reported as E221, beside the local tag case it has always been. Only an alias
  declared moving is still forced, which is what it is for.

- plan a release from the remote's records as read under the lock ([8638567](https://github.com/yohimik/dispat/commit/8638567c86475c6e2679e573f2beee2b7d89fdab)) (by yohimik, Claude Opus 5)
  The lock is taken before the plan, but the plan reads its release tags from
  the local clone, so a checkout made before another run recorded, or made with
  no tags at all, plans a version that is already published and publishes it a
  second time. Under the locks and before the plan is computed, the engine now
  compares the release records of every store this run writes to with the ones
  it is about to plan from: a record on a commit the planned head reaches that
  the checkout lacks is E196, the same name at another commit is E191, and a
  record off that history cannot change this plan. Nothing is repaired and
  nothing is fetched, in the single repository and in every participating
  repository of a composed workspace alike.

- say in the orchestrator example where a publish runs ([223eed8](https://github.com/yohimik/dispat/commit/223eed82b6b1c1154ecbf5c5791c98ee69919d1e)) (by yohimik, Claude Fable 5.1)
  A space that logs in publishes on the node a release was started on, so the
  login and the credentials it uses never leave that machine and nothing about
  them reaches a mailbox. The example claimed the login ran on the worker that
  published. It now states the rule, and that a publish runs on a worker only
  where a package asks for it.

- show every way of running a release in a full example file ([b959f45](https://github.com/yohimik/dispat/commit/b959f45b8610eaa3a1f88f8688f0abefe65097d3)) (by yohimik, Claude Fable 5.1)
  The annotated example pair describes one repository released on one machine,
  and the ways of running a release that cannot share a file with it had no
  example to copy. Each now has one that loads as written: a control repository
  over several source repositories, one peer of a linked fleet, a node that
  delegates its builds and publishes to worker nodes, and a worker node. A test
  loads each under the loader its command uses, so an example cannot drift away
  from the configuration language.

  The main pair gains the keys it never showed: the build outputs and platforms
  a package declares, the update check, the changelog's entry spacing,
  dependency links and commit references, the release commit's force, the
  GitHub recorder's allPackages, a webhook's method, and the parser's quiet
  flag and trailer lists. The YAML and JSON files still load to one
  configuration.

- offer queued work again and tell an input state from a message ([c31f16d](https://github.com/yohimik/dispat/commit/c31f16d41e975777ac0d6fa2666c485b1b8decc1)) (by yohimik, Claude Opus 5)
  A node that was full left the assignment where it was and remembered the
  branch as seen, so the work waited for a push nobody was going to make.
  The branch is forgotten instead, and a commit carrying nothing of the
  protocol is the prepared input state it is rather than a rejected message.

- index ancestry, scope globs and propagation walks once per plan ([c68d8bd](https://github.com/yohimik/dispat/commit/c68d8bdefbc59159449c12198453ae7dbdb2c365)) (by yohimik)
  Planning asked the same questions again for every commit, every unit and
  every package, and each of them now has an index. Ancestry among the
  union's commits is one marker pass, a bit per boundary, so a cancel
  barrier or a correction target costs a bit test rather than a walk of
  the history. A glob term is resolved once per pattern and ownership
  class, and a glob ending in a star reads a contiguous run of the folded
  names. File ownership probes the prefixes of a path instead of comparing
  it against every package. A propagation walk is computed once per source
  set and edge kinds, and a bounded walk is a prefix of the unbounded one.
  The repository inputs of a release are closed over the condensed
  components of the dependency and version-group graph. A unit's
  propagation scope is resolved once for both axes.

  The pending windows are read as a single union walk where the Git
  implementation offers it, and every window is recovered from it by
  ancestry. Three fault tests are re-aimed at the calls that still happen,
  because ancestry inside a window is now read off the parent lists the
  window already carries, and only a commit behind the baseline still puts
  the question to the repository graph.

- graduate a train entered by the channel-entry patch ([c68d8bd](https://github.com/yohimik/dispat/commit/c68d8bdefbc59159449c12198453ae7dbdb2c365)) (by yohimik, Claude Fable 5.1)
  A train entered by that patch carries no bump of its own, so graduation
  computed the stable baseline itself, below the core the train was
  published under, and the run aborted with E185. The same patch that let
  the train in lets it out, at the core it carried. A train a whole minor
  above its stable baseline is still not what one patch explains.

- read every pending window in one history walk ([7f21e0c](https://github.com/yohimik/dispat/commit/7f21e0cdf8308bd9a6d794d771c57c79088676ad)) (by yohimik, Claude Fable 5.1)
  A plan needs one window per distinct baseline. Read one at a time, the
  messages and changed paths of the commits those windows share are read
  and parsed once per window, and the windows are nested or overlapping
  views of one history. CommitsSinceAny is the optional capability that
  reads their union in a single walk, bounded by the merge bases of the
  boundaries, and declines a boundary the head does not descend from
  rather than answering an unrecoverable listing.

  Ancestry is indexed with it. The commit graph now gives every commit a
  dense index and keeps a boundary's ancestor set as a bitset, so the
  questions planning asks thousands of times cost a bit test rather than a
  walk of the ancestry each time.

  The alias formats of a workspace are indexed by the literal text they
  open with, so an unparsed tag is tried against the aliases that could
  have written it rather than against every package's.

- match globs in linear time ([f7b90a1](https://github.com/yohimik/dispat/commit/f7b90a1b2e57bb88817be2474032ef35a082022a)) (by yohimik, Claude Fable 5.1)
  The two-pointer walk restarted one byte after its last star, so a
  pattern such as a star followed by a long run cost the product of the
  pattern and the subject. Since a star is the only metacharacter, the
  pattern is its literal segments: a prefix test, a suffix test, and the
  leftmost occurrence of each segment between them, found by
  Knuth-Morris-Pratt so the bound holds on hostile input too. That is the
  linear cost 18.3 asks for.

- bring a releasing laggard to the prefix under its own counter ([b2b5b14](https://github.com/yohimik/dispat/commit/b2b5b14fceb8f553c6099106c0d294da8a30e3d7)) (by yohimik)
  The floor lifts a member's target to the part the group shares, except for
  one member: a member on stable takes no floor while the group's line is a
  prerelease, because it must not be the first to publish that core as stable.
  That member's own release therefore stayed on its old line, a whole shared
  minor below the rest of the group, which is the invariant a versioning group
  exists for. The alignment pass now brings it to the prefix instead, on the
  line's channel and at its own counter, the same way a laggard with nothing
  pending joins.

  Two functions the new code replaced are gone with it: the group rule's floor
  accessor, superseded by the per-member one, and nextPrerelease, whose one
  caller now names the target core itself.

- write the pin rule's comment without em dashes ([bdf7e47](https://github.com/yohimik/dispat/commit/bdf7e47e239601e1d0ed4aff06640bdebabb7d1d)) (by yohimik, Claude Opus 5)

- keep a member's own pin from breaking a moving group ([d13ccd2](https://github.com/yohimik/dispat/commit/d13ccd2a9b33aee59dc47b0ff3304db247e021bb)) (by yohimik, Claude Opus 5)
  A pin naming a version inside the prefix the group is leaving is the one the
  group deliberately did not take: fixedGroupPin leaves such a pin to the
  member, because it asks for nothing of the group's. Versioning that member
  by its own computation therefore applied the pin and left it on the old
  prefix while every other member moved, which is the one thing a versioning
  group exists to prevent. A pinned member now takes the group's version
  whatever the channel axis says, exactly as it always has where the channel
  is shared.

- describe the versioning-group file by the rule it now carries ([cdfbaf8](https://github.com/yohimik/dispat/commit/cdfbaf8274a130c84630838950ee432a1b99343b)) (by yohimik, Claude Opus 5)
  The file's own narrative still said a group engages when the shared prefix
  moves and that assignment is the same either way, which is the default and
  no longer the whole rule. It now names the two further axes, points at the
  value object that owns the decision, and says what an assigned member takes
  when its channel is its own.

- show the versioning object in the annotated example configs ([e1b83ab](https://github.com/yohimik/dispat/commit/e1b83ab6e4235ae18e5992c2fb20f05345385c84)) (by yohimik)
  The annotated configs are where an operator reads what a key accepts, and
  `versionGroups` accepted only the scalar there. Both now carry a second group
  stating all three axes.

- preview no entry for a package that never releases ([b41ea23](https://github.com/yohimik/dispat/commit/b41ea23e3e0dedd2ffce21820e2e7ccbb9a134a7)) (by yohimik)
  A changed `versioning: none` package was previewed as `## name@0.0.0
  (stable)`, a header built from the placeholder it carries in the plan and a
  body of notes no changelog will ever receive. It reads as a release that is
  about to happen. The preview now takes the early-out the plan graph already
  takes for the same package.

- keep a never-released provider out of the replacer's fan-out ([5a0f007](https://github.com/yohimik/dispat/commit/5a0f0075653b5985785594d1f2af3ee2345e17b4)) (by yohimik)
  The manifest-derived fan-out expanded a rule over every workspace package a
  manifest named, a `versioning: none` one included. Such a package has no
  version, and the 0.0.0 it carries in the plan is a placeholder, so a pattern
  rendered over it rewrote a real pinned coordinate down to that placeholder
  and then reported a catch-up (W197) from a provider that is never released.
  The parsing strategy and `autowriter --set-local` already refuse it; this is
  the third place that has to.

  The same function read a provider's version from one answer and its channel
  from another, so a held provider's withheld prerelease raised W203 against a
  consumer picking up the provider's published stable version. Both now come
  from the version the rules actually render.

- record the version a withheld provider actually carries ([f34f1fd](https://github.com/yohimik/dispat/commit/f34f1fd75d6ade8b5b93e6c4c68a81ebdb9989a4)) (by yohimik, Claude Opus 5)
  A provider's entry in a consumer's Updates named the version the provider
  computed rather than the one it ends the run with. For a held provider those
  differ: the plan reports the withheld version so an operator can see what
  lifting the hold would release, and no tag ever carries it. The consumer's
  changelog dependency line, its GitHub release body, DISPAT_UPDATED_* and
  DISPAT_DEPENDENCIES all named it, with a tag link that leads nowhere, while
  native auto-versioning wrote the published version into the same run's
  manifests. One release cannot have two answers.

  A provider that is not releasing now carries its published version, which
  collapses the entry onto the catch-up shape the record already knows how to
  reconstruct a From for.

- floor a versioning group member at its group's line ([5f6712c](https://github.com/yohimik/dispat/commit/5f6712c6576d5c3d8438b390d2ea662cf4b659fc)) (by yohimik, Claude Opus 5)
  A member's own window need not carry the work that set its group's core. A
  rider carries none of it, and a leg that failed after its neighbours
  published carries only part of it, so the member's own computation lands
  below a position the group already holds: a half-finished graduation retried
  E185 instead of finishing the train, and a rider versioned on its own hit
  E195 on a core the group had already reached.

  The group now hands each member the core of its line before the member is
  versioned, and the computation is raised to it before the guards read the
  result. Both guards keep their meaning, because the floor never reaches past
  the line: a tag nothing in the group explains still fails, and so does a
  channel switch that would go backwards.

- read a versioning group's channel from its movers only ([fb94226](https://github.com/yohimik/dispat/commit/fb942263a10ad07191c967fbe5d019aae74ad4e1)) (by yohimik, Claude Opus 5)
  A member resting where its own tags put it proposed that channel to its
  group's aggregate, so a sparse member that never joined a train graduated
  the whole group, and a rider left behind by a failed graduation dragged the
  group back onto the train it had already left. A channel is derived from a
  baseline (§11.1) and a proposal is a directive, so only a member that is
  itself moving between channels now contributes one.

### Authors

- yohimik
- Claude Fable 5.1


## services/dispat/v1.11.0-rc.3 (2026-09-20)

### Features

- polyrepo saga orchestration and choreography ([97b1f03](https://github.com/yohimik/dispat/commit/97b1f032b14c140fc2b3bb5b4870c0bc383cbb37)) (by yohimik)

### Fixes

- let the TinyGo acceptance gate name the one test it leaves out ([026f8ad](https://github.com/yohimik/dispat/commit/026f8ad3748b61499e438deee6430e80f37bfc3c)) (by yohimik, Claude Fable 5.1)
  The gate refuses any skipped test case, and
  TestGoInstallBuildUsesTheGoToolchainForUpdates skips under a prebuilt TinyGo
  run: it builds a dispat of its own with `go install` and never touches the
  binary being accepted. Both arrived together, and the suite hanging on an
  interrupt test hid the conflict until that was fixed; then the CLI build
  failed with nothing but "false" after all 3126 tests had passed.

  The gate now leaves that test out by name with -skip, so the rule stays
  absolute for every other test, and when it does refuse a run it prints which
  tests failed or skipped.

- catch the CLI's go.mod up to the released pkg modules ([c97a432](https://github.com/yohimik/dispat/commit/c97a432311eacff09a576a1485b3e0277e566cf2)) (by yohimik, Claude Fable 5.1)
  The partial release published scanner and writer 1.2.1, which require
  pkg/manifest v1.2.1, while the CLI still required v1.2.0. Inside the link
  bracket the build runs with -mod=readonly, so every CLI build on main stopped
  at "updates to go.mod needed". The CLI now requires config 1.0.1 and manifest,
  scanner and writer 1.2.1, the versions that run released, reconciled with
  `dispat autoversion` and tidied. models stays at its published rc.0: its next
  version is only planned, and the release writes it.

- never reconcile a declaration that names a versioning none package ([d282cfc](https://github.com/yohimik/dispat/commit/d282cfc4553dcbcf1d65c6d6a4d06e54406053f8)) (by yohimik)
  A versioning "none" package is never released, so it has no version to write.
  The configured edge into one is refused at load, but a manifest can still name
  the package, and auto-versioning "caught it up" to the 0.0.0 placeholder the
  plan carries: a go.mod requiring a published v1.0.0 left the version stage
  requiring v0.0.0, with a W197 for a catch-up that never happened.
  `dispat autowriter --set-local` derived the same range. Both now leave the
  declaration as written; --link-local still links the folder.

- announce with one crier command named by the channel ([8a956d7](https://github.com/yohimik/dispat/commit/8a956d7196bae8b4e4cef5a78c26ece156c93601)) (by yohimik)
  The announce script is `crier publish --config
  "announce/$DISPAT_CHANNEL/crier.yaml"` behind the ANNOUNCE switch, and nothing
  builds data first: both configurations read the stage's environment. A
  release candidate still reads only the version. A stable release reads the
  release-notes groups dispat generated, one entry per line, so notes.py is
  gone; its card prints each group as written and its caption carries a group
  only while it is short, which keeps the worst case inside every platform's
  limit. The stable release link now names the released version.

  The cli-released and cli-version step outputs move to the postPublish hook, so
  they never wait on a social network.

- end an HTTP request when its context does ([5f9c7a6](https://github.com/yohimik/dispat/commit/5f9c7a6c3e6612b6ff52fe613b8bce6164b1a1ad)) (by yohimik)
  Every HTTP call now goes through httpx.Do, which returns when the request's
  context ends or the client's Timeout elapses even if the transport notices
  neither. The TinyGo build's HTTP client reads the response on the calling
  goroutine and consults no context and no timeout, so a server that accepted a
  request and never answered held a tiny binary for good, and an interrupt could
  not free it.

  That is what TestStandaloneGitHubInterruptDrainsTheInFlightRequest met: against
  dispat-tiny-linux-* it sat for 51 minutes on both architectures until go test's
  60 minute alarm, which took the Build and Native ARM64 export jobs from about
  20 minutes to over an hour. Built with the same fork release, the test now
  passes in 0.01s.

- announce from the dispat config instead of a shell script ([9b4cf64](https://github.com/yohimik/dispat/commit/9b4cf6485e1effb1cd7d99b0cf29de4273b37b04)) (by yohimik)
  Replace announce.sh with a short `dispat if` chain in the package's announce
  script: nothing is posted outside the announce stage or without ANNOUNCE, and
  the channel picks its crier configuration.

  A release candidate now announces only what a person wrote, with every link
  to that candidate and no generated notes. The words live in rc/notes.yaml,
  which rc/crier.yaml pulls in as its caption with a $ref, and are repeated on
  the card; the only value taken from the release is the version. Discord
  receives the links and the lede and leaves the long paragraphs to the
  attached pictures, which keeps the caption inside its 2000 character limit.

  A stable release keeps the notes dispat generated. notes.py replaces notes.sh
  and prints the same document in half the code.

  publish.yaml holds only the three destinations, all enabled; each channel
  writes its caption beside the reference. The release workflow gates the ping
  and the announcement on one ANNOUNCE switch, pings both configurations
  without flags, and puts the verified crier on PATH.

- give RC and stable announcements their own crier configurations ([13cf8af](https://github.com/yohimik/dispat/commit/13cf8afb6becf678fc4ef7de06d84115c0ffe3ef)) (by yohimik)
  Add rc/crier.yaml and stable/crier.yaml. Both take their whole publish
  section from the shared publish.yaml, so the two channels cross-post to the
  same destinations, and each owns its card and its music. announce.sh selects
  the configuration from the channel notes.sh reads off the version, and the
  release gate pings both.

  Keep a channel's fixed text in two committed files, announcement.md and
  links.md, with the version written as ${DISPAT_NEW_VERSION}. The RC links name
  this exact candidate. Captions print the links, the notes and the changelog;
  the RC card repeats the same notes and prints the links on its cover.

- restore the full-suite release gate ([85fb4e8](https://github.com/yohimik/dispat/commit/85fb4e8dae0c649398ff24633893767cbd58dd9b)) (by yohimik)
  Cover release recovery, locking, topology, configuration, manifest and installation edge cases. Reject nonregular manifest files before opening them, report unavailable Git during release startup, and correct the coverage gate assertion.

  Validated all 17 package test jobs, 1,315 integration tests with and without race detection, coverage freshness checks, and repository checks. Integration coverage: 23,826/25,073 statements (95.03%); combined coverage: 97.3%.

- derive linked releases from repository topology ([35664e1](https://github.com/yohimik/dispat/commit/35664e1685e703c347233421f9faefdba8b1622a)) (by yohimik)
  Remove saga selectors and infer linked ownership from repository identity.
  Let compute choose minimal or star links while preserving existing edges.
  Reject cycles, invalid identities and incompatible topology, exclude disabled
  peers, and resolve link paths relative to the owning repository.

  Include integration regressions for topology, repair failures and exclusions.

- separate RC and stable release announcements ([de8b1f9](https://github.com/yohimik/dispat/commit/de8b1f98785fb5f9cdb030b5cf3ce271d8b6bcf4)) (by yohimik)
  Move the shared publisher and media into services/dispat/announce. Select
  channel-specific copy, introduce the saga RC announcement, and pin install
  commands to the announced version. Update release and replay workflows,
  Docker contexts, and offline announcement checks for the new layout.

### Dependencies

- [config](https://github.com/yohimik/dispat/releases/tag/pkg/config/v1.0.1): 1.0.0 -> 1.0.1
- [manifest](https://github.com/yohimik/dispat/releases/tag/pkg/manifest/v1.2.1): 1.2.0 -> 1.2.1
- [scanner](https://github.com/yohimik/dispat/releases/tag/pkg/scanner/v1.2.1): 1.2.0 -> 1.2.1
- [writer](https://github.com/yohimik/dispat/releases/tag/pkg/writer/v1.2.1): 1.2.0 -> 1.2.1
- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.3): 1.11.0-rc.2 -> 1.11.0-rc.3

### Authors

- yohimik
- Claude Fable 5.1


## services/dispat/v1.11.0-rc.0 (2026-09-15)

### Features

- release composed repositories with guarded source records ([3b751b5](https://github.com/yohimik/dispat/commit/3b751b58e27beea1d9ea0c6f6aac45d887aa9775)) (by yohimik, Codex (gpt-5.6-sol))
  Plan from each repository history and preserve the accepted source heads.
  Acquire ordered fleet locks, guard publication inputs, record and push in the
  owning repository, and share exact native pins with nested workspace commands.
  Keep optional control checkpoints and source-local policies explicit.

- share verified source pins with concurrent nested commands ([074d1dc](https://github.com/yohimik/dispat/commit/074d1dc069a48fd9e4a4826ba2cffad0a275ed48)) (by yohimik, Codex (gpt-5.6-sol))
  Bind temporary per-run pin coordination to the exact workspace and source
  identities. Publish atomic owner records, bound file reads, preserve full
  commit exports, and remove transient coordination at run completion.

- coordinate repository publication and critical source records ([26f4a16](https://github.com/yohimik/dispat/commit/26f4a162f880fe2a025e38ad0c5c8c7ed499eb40)) (by yohimik, Codex (gpt-5.6-sol))
  Order publications sharing a repository without blocking independent
  repositories or converting sibling order into dependency failure edges.
  Preserve published results and block consumer closure after required record
  failures. Carry workspace ownership to nested commands and diagnostic codes
  to failed-package observers.

- guard repository mutations and release tag snapshots ([52075ac](https://github.com/yohimik/dispat/commit/52075ace92c3e2506551c9a7084d0755bf9f28ae)) (by yohimik, Codex (gpt-5.6-sol))
  Serialize native Git mutations by common Git directory and compare exact
  package tag refs before publication. Share compiled prefix dispatch between
  tag inventory and snapshot readers without retaining command buffers.

- plan releases across repository-owned Git histories ([685b6cf](https://github.com/yohimik/dispat/commit/685b6cf1ee7548d74e287a74b7cba5e6a2dc3b27)) (by yohimik, Codex (gpt-5.6-sol))
  Read source tags and commit windows under the control gitlink snapshot.
  Keep scope, corrections and ancestry repository-local while propagating
  through the combined graph. Require explicit boundaries when normal
  release checkpoints do not prove prior consumption, and causal control
  intent when incomparable source directives conflict.

  Share canonical commit payloads, persistent gitlink snapshots and distinct
  window memberships; retain existing single-repository diagnostics.

- compose repository configurations under a control root ([db6208d](https://github.com/yohimik/dispat/commit/db6208d976e1c92b3bddc3060f3cb8a4845d1059)) (by yohimik, Codex (gpt-5.6-sol))
  Load explicit source configs or central package definitions with repository
  ownership, local defaults, external dependencies and nested script context.
  Route selectors and config computation through the composed workspace and
  resolve source record destinations independently from the control environment.

  Index initial versions and repository aliases once per operation, bound tag
  query workers, and validate overlapping package scopes with sorted directory
  prefixes. Cover config precedence, ownership, imported scripts and writeback.

  Verify the isolated staged milestone across app, config, CLI, Git, changelog
  and model suites; benchmark the new indexes through 10,000 packages.
  Multi-history release planning and recording follow in subsequent commits.

- validate optional external dependency providers ([d5c2ea1](https://github.com/yohimik/dispat/commit/d5c2ea1f85f463adfdd5626902e27381f8018220)) (by yohimik, Codex (gpt-5.6-sol))
  Accept the polyrepo configuration surface and keep absent external providers
  out of the active graph while validating consumers and dependency kinds.
  Exercise absent and included providers and malformed dependency kinds.

### Fixes

- preserve repository ownership throughout composed releases ([683ab0e](https://github.com/yohimik/dispat/commit/683ab0ead51d3df4a7b27b655bb978a31a4bebee)) (by yohimik, Codex (gpt-5.6-sol))
  Keep folder inputs, parser diagnostics and nested-step tag masks local to
  their declaring repository. Honor direct channel intent, stop user hooks
  on interruption, order boundary errors and free temporary planning indexes.

- retain compact repository input closures ([7ced500](https://github.com/yohimik/dispat/commit/7ced5004126d95ae3748047b73873315994e8d2a)) (by yohimik, Codex (gpt-5.6-sol))
  Carry owner, provider, shared-group and applicable control history into
  publication validation as interned immutable bitsets. Share sparse provider
  lists during planning and discard temporary name lists before the returned
  plan retains its ancestry callback.

- reject stale workspace pin readers ([bb54e30](https://github.com/yohimik/dispat/commit/bb54e30c151a64b631eefdf456f47382c0719d0f)) (by yohimik, Codex (gpt-5.6-sol))
  Fail when a cached reader loses its coordinator or the directory is replaced.
  Cover malformed, oversized, symlinked and non-regular coordination files while
  preserving an absent owner pin inside a valid run.

- retain source pins from composition through planning ([55d4308](https://github.com/yohimik/dispat/commit/55d43080a1f14d4f226046f2726e51a1a9249333)) (by yohimik, Codex (gpt-5.6-sol))
  Compare source HEAD with the captured control revision and resolve live pins
  under the source Git mutation lock. Reject control identity collisions before
  building repository ownership, including every case variant.

- reject packages owned by unlisted nested repositories ([7213ef0](https://github.com/yohimik/dispat/commit/7213ef0ee1ba9ef9ae86be2f8f763f39400420b9)) (by yohimik, Codex (gpt-5.6-sol))
  Memoize existing Git-root ancestry during workspace discovery so package
  and source paths cannot silently use a different repository history.
  Preserve the existing requirement that configured source folders exist.

- preserve config provenance and exact repository ownership ([4c14f03](https://github.com/yohimik/dispat/commit/4c14f0380cf1a71dd4ea59cd21e89b610fdade0e)) (by yohimik, Codex (gpt-5.6-sol))
  Resolve imported paths from each declaring reference file, canonicalize
  checkout ownership, and retain the logical gitlink path for history and
  recording. Validate exact repository identities and report structured
  composition diagnostics. Accept only exact owner-qualified commit exports
  when a nested command reuses its enclosing workspace.

- index shared tag inventories without retaining raw buffers ([d9304c7](https://github.com/yohimik/dispat/commit/d9304c746e3026df315619f6dd288e4f2fe92422)) (by yohimik, Codex (gpt-5.6-sol))
  Parse each ref once and dispatch matching package formats through a prefix
  index. Preserve tag ordering, peeling, malformed records and custom format
  overlap while detaching retained fields from the raw inventory allocation.

- preserve absent external providers during config computation ([1745be8](https://github.com/yohimik/dispat/commit/1745be8f3d575e757b6f94957b2729bb36756e5e)) (by yohimik, Codex (gpt-6-astra))
  Keep optional providers outside the workspace when rewriting dependency
  lists, without hiding missing consumers or stale edges to present providers.
  Retain external annotations through kind corrections and dependency additions.

  Cover JSON and YAML root, space and package declarations, repeated computation,
  and the existing TOML manual-edit fallback. Regressions fail before the fix.

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.11.0-rc.0): 1.10.0 -> 1.11.0-rc.0

### Authors

- yohimik
- Codex (gpt-5.6-sol)


## services/dispat/v1.10.0 (2026-09-09)

### Features

- diagnose messages ([1bb3b39](https://github.com/yohimik/dispat/commit/1bb3b397e4749461c1102869a56b1ceb600636ae)) (by yohimik)

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.10.0): 1.9.0 -> 1.10.0

### Authors

- yohimik


## services/dispat/v1.9.0 (2026-09-09)

### Features

- validate source commits ([4c22611](https://github.com/yohimik/dispat/commit/4c22611dc02c6a88e39fae48f9b3184cdb3ae2fe)) (by yohimik)

### Fixes

- distinguish command arguments ([8402051](https://github.com/yohimik/dispat/commit/8402051e3842fec1ab3604d31d396c051778da1b)) (by yohimik)

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.9.0): 1.8.0 -> 1.9.0

### Authors

- yohimik


## services/dispat/v1.8.2 (2026-09-06)

### Fixes

- pin release references ([8ac4766](https://github.com/yohimik/dispat/commit/8ac47666e4de3213f06727c7dda88cd520c39fa5)) (by yohimik)
  Pin help to the installed CLI's documentation snapshot. Keep agent guides on
  the CLI major/minor line with independent patches and same-line update advice.
  Correct CCME algorithm cost bounds and unsafe optimization guidance.

### Authors

- yohimik


## services/dispat/v1.8.1 (2026-09-06)

### Fixes

- link agent and reference guides ([a90fcb7](https://github.com/yohimik/dispat/commit/a90fcb723b53345857fabb1dd127f61b602f1f57)) (by yohimik)
  Add common agent guidance and configuration/API links to root help.
  Correct the release lock ordering described by --require-release help.

- update TinyGo toolchain ([4bb91d6](https://github.com/yohimik/dispat/commit/4bb91d6506173f05946013b809e6bc8ccacdd0ca)) (by yohimik)

### Authors

- yohimik


## services/dispat/v1.8.0 (2026-09-05)

### Features

- support Aqua manifests ([18f3e2c](https://github.com/yohimik/dispat/commit/18f3e2c2891ad3959a02535f6b6d942a5c0fd326)) (by yohimik)

### Fixes

- retain parser type identities ([f17f6ef](https://github.com/yohimik/dispat/commit/f17f6ef0d490abb150bf456ebb57a266ddcaece9)) (by yohimik)

- preserve bootstrap workspace ([48c55c6](https://github.com/yohimik/dispat/commit/48c55c6e1e38a48dd5f4fa9a9e4c202709553ee3)) (by yohimik)

- share baseline commit windows ([d7ca8be](https://github.com/yohimik/dispat/commit/d7ca8befd185f7da3ea3fddd240de340f53c6f3f)) (by yohimik)

- share release tag inventory ([7c5d5da](https://github.com/yohimik/dispat/commit/7c5d5da7990a780506da962d3ac3100f1497462c)) (by yohimik)

- announce in one command ([c8b8123](https://github.com/yohimik/dispat/commit/c8b812398136a6d5709b74d259f5925fc3af6558)) (by yohimik)

- post photo announcements ([26d2223](https://github.com/yohimik/dispat/commit/26d222364f2a8459b9b84fb2575b3726db54574b)) (by yohimik)

- retain distinct authors ([d949e3d](https://github.com/yohimik/dispat/commit/d949e3de59e4b2e5264461e1cf7c934719aa0650)) (by yohimik)

- share commit windows ([06e5890](https://github.com/yohimik/dispat/commit/06e5890b9c0b4a2928e8bfaf41d5a9832640a54c)) (by yohimik)

- keep locks TinyGo compatible ([42ab519](https://github.com/yohimik/dispat/commit/42ab5198483896c4ef48a289f5c687bddf7b4756)) (by yohimik)

- harden install checks and logs ([23cf03d](https://github.com/yohimik/dispat/commit/23cf03d3d5524459fdf1b8d912778482d16fc7c1)) (by yohimik)

- protect release ownership ([c4e6c62](https://github.com/yohimik/dispat/commit/c4e6c6299967d1fd8a2e33aa14d8fb44584df9e6)) (by yohimik)

- bound release HTTP work ([b743446](https://github.com/yohimik/dispat/commit/b7434468680a2468539f4821ffff305ba4ca6c6b)) (by yohimik)

### Dependencies

- [ccme](https://github.com/yohimik/dispat/releases/tag/pkg/ccme/v2.0.0): 1.0.0 -> 2.0.0
- [manifest](https://github.com/yohimik/dispat/releases/tag/pkg/manifest/v1.2.0): 1.1.1 -> 1.2.0
- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.8.0): 1.7.0 -> 1.8.0
- [scanner](https://github.com/yohimik/dispat/releases/tag/pkg/scanner/v1.2.0): 1.1.1 -> 1.2.0
- [writer](https://github.com/yohimik/dispat/releases/tag/pkg/writer/v1.2.0): 1.1.1 -> 1.2.0

### Authors

- yohimik


## services/dispat/v1.7.2 (2026-09-03)

### Fixes

- the release announces itself and ships its experiments ([e1ac8c5](https://github.com/yohimik/dispat/commit/e1ac8c514e68679a1ad9d881386fcaa443e8e054)) (by yohimik)
  The release experiments run inside the release, as the docs package's
  beforeBuild hook against the image the run has just published, and the
  site's new release experiments page is built from what they recorded;
  the records land in coverage/experiments and never under the harness.
  tools/testreport reads the cells into the report and renders the job
  summary, replacing summary.py. Every finding of the harness review is
  fixed: the masked exit codes, the vacuous gating assert, the observer
  that fetched into the clone under test, the shim's marker and log, the
  proxy's deny rule and chunked uploads, the pinned fixture dates.

  The release announces itself on Instagram and LinkedIn with crier, from
  the announce folder at the root: a paginated card, the anthem clip, the
  stories and the LinkedIn reel with an album fallback, with a ping job
  ahead of the release and a replay workflow beside it.

  scripts/install-tools.sh pins crier and the TinyGo fork in one place;
  the tiny toolchain stage, the spike and the darwin script install
  through it, and a shellcheck gate sweeps every script.

### Authors

- yohimik


## services/dispat/v1.7.1 (2026-09-02)

### Fixes

- the tiny binaries build on the fork at 0.43.0-net.1 ([cf86355](https://github.com/yohimik/dispat/commit/cf86355d56962502c266d531d78dbe1c6004ec66)) (by yohimik, Claude Fable 5.1)
  The two dispat-tiny-linux binaries the release attaches move to the
  TinyGo fork's 0.43.0-net.1, net.4's content rebased on upstream 0.42.0,
  with the checksums the release Dockerfile verifies the toolchain
  against. The spike's base image follows upstream to 0.42.0 and its
  verdict is re-read there: a host netdev exists now and the tcp, http
  and dns layers pass, but crypto/tls is still the offload stub that puts
  plaintext on the wire, so the answer stays no and the fork stays the
  only toolchain that speaks TLS. The unit-test stage runs one package at
  a time under a bound, and internals/tinygo.md records all of it.

  The README's projects section gains crier, a single-package repository
  released through an eighteen-candidate rc train and one graduation, and
  the landing page reads it from there.

### Authors

- yohimik
- Claude Fable 5.1


## services/dispat/v1.7.0 (2026-09-02)

### Features

- install from a private github repository ([d198be3](https://github.com/yohimik/dispat/commit/d198be39909b61cb183ecdc74bd5057c6614b5b1)) (by yohimik, Claude Fable 5)
  A token now authenticates the whole install path rather than only the
  release listing: dispat install and dispat self-update fetch a private
  repository's assets from the asset API endpoint, install.sh, install.ps1
  and the GitHub action do the same, and a release carrying several files
  installs the one named after the repository without --asset.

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

- install scripts reach a private repository ([036d897](https://github.com/yohimik/dispat/commit/036d89711c420958068bd5b41749e347bc1cb053)) (by yohimik, Claude Fable 5)
  The bootstrap scripts authenticated the releases API and then fetched
  the binary from the public download URL with no headers, which for a
  private repository is a sign-in page served under a 200: the install
  failed on its checksum with nothing saying why.

  Both scripts now read the asset's own REST endpoint out of the release
  and, when a token was given, download from there with the octet-stream
  Accept and the bearer credential. The credential must not reach the
  object storage that endpoint redirects to, and each downloader is
  handled on its terms: curl drops Authorization across a change of host
  by itself, wget is stopped at the redirect and the location refetched
  bare, and PowerShell, which forwards the header on 5.1, is stopped the
  same way. busybox wget can do neither, so a token sent through it is
  refused rather than leaked. Without a token nothing changes.

  install.sh is now executed against a fake API, once per downloader, so
  the endpoint choice and the credential's boundary are proven rather than
  read; install.ps1 has no interpreter in the test image and is held to
  the same shape by a textual cross-check.

- download release assets with the listing's token ([8368390](https://github.com/yohimik/dispat/commit/836839032048b5056b00ab8bfec6f06f31622a40)) (by yohimik, Claude Fable 5)
  A repository the listing needed a token for serves its assets only
  through the asset API endpoint — the public download URL answers with a
  sign-in page. When the source carries a token, install and self-update
  now fetch the asset from its API endpoint with the same credential;
  without one, nothing changes.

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

- fall back to the public URL, and read wget's answer ([f5b4760](https://github.com/yohimik/dispat/commit/f5b4760ae4211a46863d41735a366e3ba7d8bce7)) (by yohimik, Claude Fable 5)
  Three ways the authenticated download was wrong.

  An asset endpoint that refuses ended the install. A token that reads a
  repository's listing and not its assets is a real shape, and before the
  endpoint existed that install simply worked, so all three downloaders
  now try the public URL once more with no credential; the size and the
  digest still decide what lands, and when both addresses fail the refusal
  names the status the endpoint gave.

  install.sh threw away wget's exit status, so a refusal that wrote no
  file read as success. The status is kept and decides, except when a
  Location came back, which is the one answer an exit code cannot
  distinguish from a 404. The busybox probe is now the option's own exit
  code rather than a search of help text nobody promised.

  Both awk walks started at the top of the release, so a release titled
  after its own asset made the url walk print the author's account URL.
  They start at the assets array instead.

  install.ps1 caught an exception Windows PowerShell 5.1 never raises: it
  returns the refused redirect rather than throwing. The response is now
  asked for and inspected, with the 7.x exception path kept beside it.

- recognise every alias tag, whoever wrote it ([9248d6d](https://github.com/yohimik/dispat/commit/9248d6d54b42537116ee73a0da18f794fbde009e)) (by yohimik, Claude Fable 5)
  Two ways a moving alias still poisoned a baseline.

  The filter only knew the listing package's own aliases, but an alias
  belongs to whoever writes it and lands in whichever listing its shape
  matches: one package's "v1" sits in another's "v{version}" listing
  looking exactly like a release nobody can parse, and that package's
  baseline collapsed to its initials from the first alias onwards. The
  filter is now built from every package's formats, compiled once.

  The matcher assumed the version class was digits and dots regardless of
  the format, so an alias spelling a plain {version} did not recognise its
  own prerelease renders and poisoned its own package. It now reads the
  class off the format as the release-tag matcher does, walks the reduced
  shapes a prerelease-spelling format renders, and requires the text it
  captured for {version} to be a version: without that, anything the class
  allows would pass and a genuinely malformed tag would go out with it.

- record the release commit ([d3299f9](https://github.com/yohimik/dispat/commit/d3299f9673ba568a68fcf7f857507a43a46a70b1)) (by yohimik, Claude Fable 5)
  The GitHub release is created after the push, and after a mid-release
  recovery HEAD is the merge by then, so the "commit" line in its body and
  its target_commitish named the merge rather than the release the record
  is about.

  The recovery already reads the release commit before merging, since the
  merge message names it. It now hands that back, and the finalize phase
  prefers it over HEAD when stamping the releasers. A run with no recovery
  sets nothing and reads HEAD exactly as before.

- merge what landed during a release instead of rebasing ([5b74cd5](https://github.com/yohimik/dispat/commit/5b74cd5d08f60b0ad8a0bf7dda13a8a3d8aaa00e)) (by yohimik, Claude Fable 5)
  The recovery from a push somebody pushed under replayed the release
  commit on top of what arrived, which rewrote it: the tags had to be
  moved onto the replacement, a release pinned to a commit its own scripts
  made could not be recovered at all, and the commits that arrived ended
  up inside the window the release closed, so nothing ever released them.

  It now merges instead. Nothing the run made is rewritten, so the release
  commit keeps its identity and its tags keep naming it: the tagged tree
  still carries the changelog entries and version rewrites the release
  recorded, which is what anything resolving the tag reads. Only the
  branch tip changes, into a merge whose first parent is the release
  commit and whose second is what arrived.

  That leaves the arriving commits outside the tag's ancestry, which is
  where they belong: the next run plans them and releases them with
  records of their own. The merge commit is a chore(release), so the scope
  nonPackageScopes exempts keeps it from naming a package, and it carries
  the release commit and its tags in its body so the join can be audited.

  The merge is made from the branch rather than onto the fetched tip.
  Either parent order reads the same to the planner, which finds an
  exempted scope on the merge either way, but this one is a single command
  that a single command undoes: a conflict aborts back to exactly the tree
  the run had, rather than mid-merge or on a detached HEAD.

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

- recover a release push somebody pushed under ([91551ef](https://github.com/yohimik/dispat/commit/91551efe4b27f3d8381b57e8a55ec1d2fef8350c)) (by yohimik, Claude Fable 5)
  The behind-remote guard closes before the plan is computed, so a commit
  pushed while the run is working reaches the finalize push as a
  rejection. The packages have already published by then, and the run
  ended with the release commit and its tags nowhere but the local clone,
  which nothing goes back for.

  The push now tells a branch that moved apart from a remote nobody could
  reach, and the first is recovered: the branch is pulled, the release
  commit replayed on top of what landed, the tags moved onto the replayed
  commit and the push retried. The tags therefore only ever reach the
  remote on the commit that reached it too. W242 reports the recovery,
  because the release went out on a tree that is not the one it was
  planned against.

  A replay that conflicts, and a release whose tag is pinned to a commit
  its own scripts made, are both refused with an error naming that commits
  landed during the release: the rebase is undone, no tag is pushed, and
  the lock is given back as on every other way out.

  The commit.verify guard scenario asserted the old failure and now
  asserts the recovery: what that guard protects is the plan, not the
  push.

- say what the release token now unlocks ([a754978](https://github.com/yohimik/dispat/commit/a7549788fb95f4c76856fe3107a0b9ac8aee1fc9)) (by yohimik, Claude Fable 5)
  The token stopped being only a rate-limit lever when the asset download
  started using it, but the godoc on Source.Token, the comment behind the
  GITHUB_TOKEN fallback and the download's own commentary all still said
  so. They now say that a public repository needs no token and a private
  one needs it for both the listing and the asset.

  The download also had no record of the choice it makes. It now logs the
  asset, the address it went to and whether the request was authenticated,
  at debug level and never the credential itself, so a failed private
  install can be told apart from a public one that went the usual way.

- enumerate release pages on PowerShell 7.6 ([c5ebc04](https://github.com/yohimik/dispat/commit/c5ebc0436209d048797163609a642a31273183cd)) (by yohimik, Claude Fable 5)
  Invoke-RestMethod stopped enumerating JSON arrays, so a page arrived as
  one Object[] and the tag filter became member enumeration over every
  tag — where a shorter tag from another package made Substring throw.
  Seen as a hard failure in every Windows 'Set up dispat' action step.

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.7.0): 1.6.0 -> 1.7.0

### Authors

- yohimik
- Claude Fable 5


## services/dispat/v1.6.0 (2026-08-31)

### Features

- dispat for runs a script once per item ([2aa6053](https://github.com/yohimik/dispat/commit/2aa60534c97080afd303c944339bbface82123cd)) (by yohimik, Claude Fable 5)
  The third shell helper, beside if and exec. A POSIX `for x in ...; do
  ...; done` copied into a configured script is the one construct that
  breaks the moment `shell` names something else, and a loop is what a
  script reaches for the instant it has more than one thing to do.

  The list comes from exactly one source: positional items, which need no
  configuration at all; -p, -s or -g, which iterate over the packages the
  terms name, over the spaces themselves, or over the versioning groups
  themselves; or --changed, --unchanged and a bare --since, which iterate
  over the window every sweeping command covers and over its complement.
  Under a window source the same three selection flags stop being the
  source and become the narrowing they are everywhere else, exactly as
  they compose for `dispat if --changed`.

  Every iteration exports DISPAT_ITEM, DISPAT_INDEX and DISPAT_TOTAL,
  appended last so nothing an item or an enclosing run carries can shadow
  them, plus the release environment's own names for what the item is:
  DISPAT_PACKAGE, DISPAT_SPACE, DISPAT_DIR and DISPAT_GROUP. A script
  therefore moves between a release stage and a loop unchanged.

  Like `dispat if`, the command conditionally requires configuration: a
  literal list reads nothing and starts no update check, and every source
  that asks about the monorepo defers to the configured phase, where the
  loop body also picks up the configured shell -- which is the whole point
  of the command.

- the release environment names the versioning group ([a06b54f](https://github.com/yohimik/dispat/commit/a06b54fcbb338428c13a913a21081e5f7cbc44c6)) (by yohimik, Claude Fable 5)
  DISPAT_GROUP is the package's third address, beside its name and its
  space: a script that has to know which packages move together with this
  release could not derive it from the other two, since a group may span
  spaces and a space may version independently. It is rendered from the
  package's own group -- a declared versionGroups entry, or the space's
  name where a space versions as one -- and left unset rather than empty
  for an independently versioned package, the same unset-not-empty
  convention DISPAT_COUNTER keeps.

- the step environment carries each update's tag ([ed151aa](https://github.com/yohimik/dispat/commit/ed151aa3812eaca304f224f93146864ac82573a3)) (by yohimik, Claude Fable 5)
  A nested step command that aligns its updates to the run rebuilt them
  from the environment without their tags, and the renderer rightly
  declines an auto dependency link it cannot spell, so an aligned record
  rendered plain lines where the run's own record linked them. The
  listing now writes DISPAT_UPDATED_<KEY>_TAG beside the name and the
  versions, the step reader carries it back, and absence stays legal: a
  parent run predating the variable leaves the tag empty and the decline
  applies as before. Tags alone are never drift, because a tag mismatch
  is not a movement mismatch and either side of the alignment rendered
  its tags through the same formats.

### Fixes

- the loop speaks at the level if does ([a710926](https://github.com/yohimik/dispat/commit/a710926db91b69bc2159fade9867d73435576fdf)) (by yohimik, Claude Fable 5)
  The shell helpers are glue, and if says everything at debug: a chosen
  branch, an empty result, nothing at info. for's summary and its empty
  list said the same kinds of things one level louder, so a quiet pipeline
  gained lines its scripts did not write. Both drop to debug; the
  --require-items refusal stays an error, because a refusal is not
  narration.

- every source package of a unit reaches DueTo ([c7bfcb5](https://github.com/yohimik/dispat/commit/c7bfcb57978e41752f703c187a38b49ef3c5cf44)) (by yohimik, Claude Fable 5)
  A unit written over several packages propagated its bump correctly but
  credited only the package the traversal happened to arrive from: the
  walk visits a target once, and the first source out of the queue was
  the one recorded. A consumer of all of them was told it releases
  because of one, and the miscredit was not cosmetic. A catch-up record
  reaches a provider that is not releasing only through the attribution,
  so the dependencies section listed one movement and silently dropped
  the rest, and a release explained by a releasing source was labelled a
  catch-up whenever the credited source happened to be the one already
  shipped. Section 9.2 attributes the whole source set, prov[d] |=
  sources, and the plan now records one contribution per source package.

### Dependencies

- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.6.0): 1.5.0 -> 1.6.0

### Authors

- yohimik
- Claude Fable 5


## services/dispat/v1.5.0 (2026-08-31)

### Features

- sections, links and refs on release records ([b14b1f3](https://github.com/yohimik/dispat/commit/b14b1f3ae83f1963a76c80eea8d8de9c4ddb3992)) (by yohimik, Claude Fable 5)
  An entry could say four things it had no way to say. It can now.

  `sections` states the whole render order of an entry, the built-ins and
  sections of its own together, and a custom section claims commit types out of
  the bump-keyed grouping. A section may declare the bump its types carry, which
  merges into the parser's one type table, so declaring the section that renders
  `add` is what makes an `add` commit release at all. Breaking always wins the
  grouping: letting `add(x)!:` sit under "Added" would hide the one thing a
  reader scans an entry for. A built-in the list omits is appended after the
  listed ones rather than dropped, because a section removed in silence takes
  released work out of the record with it. The bump belongs to the root file,
  since the parser is built once for the repository, and a folder's own config
  file is refused with the reason rather than left with a section nothing reaches.

  `dependencyLink` links a dependency line to the release the provider moved to,
  and `commitRefs` names the commit behind each entry line. Both take a URL
  template or `auto`, which derives github.com's own URLs from the package's
  owner and repo, and both fall back to the plain text rather than to a link that
  leads nowhere: a record is published and permanent, and there is no later run
  in which a broken link comes out right. The provider's tag is rendered by the
  plan through the provider's own tagFormat, and a unit the planner has no sha
  for is left unreferenced and reported once per release under W240.

  `noChangesText` replaces the sentence an entry with nothing to group carries.
  It falls back to the built-in sentences when it expands to nothing, because an
  entry that renders empty reads as a broken write.

  The renderer moves into sections.go with one change of shape that is a fix
  rather than an option: a commit body is indented two spaces under its bullet,
  so the paragraphs after the first stay inside the list item instead of ending
  it, and every section now closes on exactly one newline whether or not its last
  line carried a body.

- unknown config keys hint at self-update ([947c3e5](https://github.com/yohimik/dispat/commit/947c3e56af8d37274bb8231ee8cc52b84cb46229)) (by yohimik, Claude Fable 5)
  A key the loader has no field for is usually a typo, and pkg/config already
  says so. The cause it cannot know about is a configuration written for a newer
  dispat than the one reading it: the key is real, in a schema this binary
  predates, and the file is right while the binary is behind. An operator who
  reads only "unknown key" spends the next minutes hunting a spelling mistake
  that is not there.

  Every place dispat surfaces a config load failure, the root file and a folder's
  own package or space file alike, now appends the other explanation and names
  the command that answers it, `dispat self-update --check`. The hint is dispat's
  rather than the library's, because pkg/config knows nothing about dispat's
  releases or how one updates, and it wraps rather than replaces, so errors.Is
  and errors.As still reach what the loader reported.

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

- the dependencies section stays a tight list ([de93ba8](https://github.com/yohimik/dispat/commit/de93ba8a80c9543bb55475119e42e681232bc6ab)) (by yohimik, Claude Fable 5)
  The loose joining the sections gained for their bullet-and-body items had
  reached the dependencies list, and a multi-provider entry rendered with a
  blank line between movements. The section is a table: its lines never carry
  bodies, and every changelog written so far renders them as one block, so the
  tight joining is restored there alone. The command pages state the exception.

- entry spacing and adopted changelog preambles ([7e71494](https://github.com/yohimik/dispat/commit/7e714946cc4c09b0d3d899610fe54b7260b823e6)) (by yohimik, Claude Fable 5)
  Two things the changelog writer got wrong, both of them about bytes it did not
  write.

  The seam between one entry and the next was whatever the entry above it
  happened to end with, so a release whose last section was a dependencies list
  spaced differently from one that ended on a bullet with a body, and a file
  recorded the shape of each release rather than one rule. The writer now closes
  an entry on exactly one newline and writes exactly `changelog.entrySpacing`
  blank lines below it, two by default. Only the seam is written: the entries
  underneath keep the spacing and the line endings they were published with.

  Adoption was the sharper one. A file that does not open with the title dispat
  renders was prepended to, which published a second H1 over the file's own and
  pushed YAML front matter off the head of the file, where it stops being front
  matter at all. Everything above the first entry heading is now the file's
  preamble: it stays at the top, the new entry goes in below it, and dispat's own
  title is never written into a file that already has one. A byte-order mark is
  carried through at the very head and cut before the title match and the
  entry-exists check, and a title terminated with CRLF is matched line by line,
  because a title the strip fails to see is a title written twice.

### Dependencies

- [config](https://github.com/yohimik/dispat/releases/tag/pkg/config/v1.0.0): 0.0.0 -> 1.0.0
- [models](https://github.com/yohimik/dispat/releases/tag/pkg/models/v1.5.0): 1.4.0 -> 1.5.0

### Authors

- yohimik
- Claude Fable 5


## services/dispat/v1.4.0 (2026-08-30)

### Features

- minified linux binaries ride the release
A release now carries dispat-tiny-linux-amd64 and
dispat-tiny-linux-arm64 beside the six it always has: the same source
and the same version stamp, built by the TinyGo fork at 0.42.0-net.4,
at roughly 60% of the bytes. They are additive downloads under names
of their own, so dispat-<os>-<arch>, which self-update and install.sh
resolve, is untouched.

The toolchain arrives as its release tarball by URL and against the
digest that release published, not through dispat install: a build of
dispat that needs a working dispat to start is a bootstrap cycle. The
checksum is the part install would have done, kept. Debian rather
than alpine, because the fork ships a glibc-linked LLVM and musl does
not run it; what comes out is static either way.

A TinyGo binary carries no Go build info, so the tiny pair is proven
by running it rather than by reading it back, which the smoke loop
now does for all four linux binaries. The spike stays the deep gate,
and internals/tinygo.md carries what those binaries can do.
- the loaded configuration says what it holds
The post-load debug line said which file was read and which folder
became the root, which answers "did it read the file I meant" and
nothing after it. A configuration that read as almost nothing — a $ref
resolving to an empty fragment, a spaces object under a key nobody
meant — still looks like a run that simply found no work.

So the line now counts what the loader made of the file: the package
entries it names, the scripts it binds and the webhooks it notifies,
across every level of the root file that may declare one. In-folder
files are deliberately not counted; they are read later, and a number
that grew afterwards would describe a configuration nobody had yet.
- first-party config decoder
The config language is a table now: one entry per key a file may write,
saying what writing it does. A key with no entry is a key the model has
no field for, so the unknown-key refusal every typo lands in is
structural rather than a setting somebody remembered to turn on.

What this replaces is a reflected decoder told its exceptions through
hooks that fire on a Go type and cannot see the key that produced it.
The hazard was never hypothetical: the conversion lifting a scalar into
a list splits it on commas, which is right for a list of script names
and wrong for a shell command, and the two were kept apart only by the
order the hooks were composed in. They are different setters here, so
the order that used to matter cannot exist.

Nothing calls it yet. fields_test.go reads the models' own json tags and
refuses any disagreement with the tables in either direction, and
decode_parity_test.go runs a corpus through both decoders and fails on
any difference the migration did not declare.
- the command that installs a tool is called install
The word says what the command leaves behind rather than how it gets
there: `dispat install <repo>` puts a verified release asset on PATH,
and download was the mechanism, not the outcome. The flags, the
behavior and the machinery are unchanged; the command word, the
package (internal/install), the error prefixes and the report texts
follow the new name, and every doc page moves with it.

`install` permanently shadows a run script of the same name, as every
command word does; a script called install stays reachable as `dispat
run install` and from flow sequences, which the example configs use it
in.
- download installs a tool from any github release
dispat download <repo> is self-update pointed at somebody else's
repository: the same listing walk, the same streamed download checked
against the published size and checksum, the same two renames that keep
what they replace. It needs no config file and no git repository.

The repository is named however it is at hand, and a host that is not
github.com derives a GitHub Enterprise endpoint. --asset says which of
the release's files is the binary, as a name or a glob, with {os},
{arch}, {version}, {tag} and {name} expanded; nothing is guessed, since
the wrong guess is installed globally and run. --bin-dir and --as say
where it goes and what it is called, defaulting to the ladder install.sh
climbs. --pipe hands the verified file to a command in that folder
instead, which is how an archive is unpacked and a release's own install
script is run.

The destination is hashed against the release's digest, so the command
is idempotent: --check gates on it and --force installs over it.
--rollback restores what the last download replaced. GITHUB_TOKEN is
sent to github.com alone, because the endpoint comes from an argument.

### Fixes

- a record line is read after it is decoded
A record line written as an object went through `return line,
decodeObject(item, at, entryLineFields(&line))`, which leaves the order
of copying line and running the call to the compiler. gc runs the call
first and returns the filled line; TinyGo copies line first and returns
it empty, so every object-form footer, header and fileTitle decoded to
nothing and the load failed with "line is required". Found by the
0.42.0-net.2 validation run; no assertion can catch it under gc, so the
sequencing comment is the guard.

### Dependencies

- models: 1.3.0 -> 1.4.0

## services/dispat/v1.3.1 (2026-08-28)

### Fixes

- catch-up records span the provider's movement
A catch-up picks up a provider that published in an earlier run, so by the
time its records are written the provider's own before-and-after have
collapsed onto the published version — and the changelog entry, the GitHub
release body and the DISPAT_UPDATED_* variables all said "1.3.0 -> 1.3.0",
a movement line with no movement, which is what the docs leg of the 1.3.0
release shipped. From is now what the package's previous release shipped
against, reconstructed off the provider's tags at the package's own
baseline, the same way a graduation spans its train; the step commands
inherit the span through the plan they recompute.

A ride catching up documents the movement it rode for by the same
reconstruction: its provider is not releasing and nothing propagated, so
the record loops found nothing at all, and the ride's entry stayed silent
about the one thing it existed to ship — where the same ride in a
single-run release names the provider's movement. An own-cause release's
manifest-only pickup stays out of the record, as it always has.

## services/dispat/v1.3.0 (2026-08-28)

### Features

- changelogs and github releases authors


### Dependencies

- models: 1.2.0 -> 1.3.0

## services/dispat/v1.2.0 (2026-08-27)

### Features

- external webhooks


### Dependencies

- models: 1.1.0 -> 1.2.0

## services/dispat/v1.1.1 (2026-08-26)

### Fixes

- window-only run selections without the script no-op


## services/dispat/v1.1.0 (2026-08-20)

### Features

- self-update prints changelog


### Dependencies

- models: 1.0.0 -> 1.1.0

## services/dispat/v1.0.2 (2026-08-19)

### Dependencies

- manifest: 1.1.0 -> 1.1.1
- scanner: 1.1.0 -> 1.1.1
- writer: 1.1.0 -> 1.1.1

## services/dispat/v1.0.1 (2026-08-19)

### Fixes

- manifest libraries updated providing unity, unreal, godot, o3de and defold manifests supported


### Dependencies

- manifest: 1.0.0 -> 1.1.0
- scanner: 1.0.0 -> 1.1.0
- writer: 1.0.0 -> 1.1.0

## services/dispat/v1.0.0 (2026-08-16)

### Breaking Changes

- commit to the 1.0 interfaces

- rename autosubstute to autoreplacer

- restore the 1.0 rc train

- replace the channel sigil with percent


### Features

- the release engine is ready for the stable line

- finalize the workspace for 1.0.0

- the installers explain PATH permanence and shadowing

- debug shows git mutations, trace shows starting scripts

- the run start and the lock answer at info

- warn a github step running before the run's tag

- step commands align to the run's environment

- release polyglot monorepos from conventional commits

- report the lock holder and age in the refusal

- trace scope, propagation and group derivation

- surface .dispatexclude exclusions at debug

- reconcile missing assets on an existing github release

- retry transient github lookups with backoff

- wire multi path spaces downstream

- accept a list of space paths

- report and guard none packages

- exclude none packages from the release plan

- reject releasable deps on none packages

- add versioning none mode

- expand the changed window before narrowing

- wire if changed and file conditions

- add changed selection lookup

- add resolved conditions

- exit 3 when --require-release finds nothing to release

- preview the changelog or github body

- choose the channels lines and records reach

- let a $ref name several files

- suppress the reverted changelog entries

- mark and render the corrected entries

- apply the Edits and Deletes corrections

- gate local links and dependency ranges from the scanner

- one location grammar for exec's subject, script source and folder

- load .env files

- write through a $ref in compute

- resolve $ref in config files

- trace what each script actually ran

- array of scripts, require release

- forward arguments after -- to run and exec scripts

- trace and debug logging for git, config and the plan

- add the autosubstitute command

- autowriter derives edits from the workspace

- change scope ignore rules

- root and space level flags

- space dependencies

- unsafeDisableLock config field

- lock the release command

- alias tags

- force tag writes and pushes

- consumer-keyed dependencies

- version component env vars

- if and exec shell helpers

- commit --tag-name

- allowBranch and behind-remote release guards

- self-update from the latest stable release

- autoreplace rewrites manifests across the selection

- select packages by versioning group

- release and status narrow to the package selection

- a package src path that narrows change detection

- per-command help, a platform in the version, and quiet parser diagnostics

- a github step command, and releases that skip themselves on a re-run

- prerelease opt-out for changelog and github records

- reconcile Docker image tags at the version stage

- fixedMajor and fixedMajorMinor versioning modes

- space packages entries and the space folder config layer

- space file model and .dispatignore over config names

- reconcile with replace rules

- select the autoversion strategy

- declare manifest names per package

- add the replacer command

- select packages with --package and --space

- expose the scanner and writer as commands

- resolve scripts per package across three levels

- changelog, commit and autoversion commands

- build release binaries in dispat flow

- run consumers

- package add

- per-package overrides, version groups, dispatignore

- preview all packages

- shared manifest module, package readmes

- compute auto version

- run since

- export

- preview, init, test, config


### Fixes

- exercise propagation out of the group driver

- exercise a group ride release

- exercise the release pipeline across every package

- the skip cascade reads the fresh changeset, not the train

- a graduation documents the train's provider movement

- config edits prepare every file before writing any

- self-update no longer claims an empty install path

- a record entry is never empty

- a catch-up on a train is still a catch-up

- status counts the fresh changeset, not the train

- a ride with train history still says no changes

- nested dependencies update again x3

- nested dependencies update againx2

- the reason names what forces the release

- a spent blast and a distant origin leave the records

- nested dependencies update again

- nested dependencies update

- dependencies update

- a wired record states the run's provider movements

- the module's go directive matches the workspace

- the installers walk the release listing past page one

- carry the license in every module

- the release commit names only what it records

- an explicit DISPAT_UPDATE_CHECK=1 waits for the answer

- warn when a commit.include path is missing

- refuse ambiguous initials under case-colliding names

- refuse an unselectable if --changed --consumers

- published log names the deferred tag

- pre-config errors respect the log flags

- scale the github upload timeout to the asset

- write changelogs through an atomic replace

- report a correction that reached nothing

- count references followed, not keys walked, when bounding an edit

- name the sparse member that decides a group's major

- run the login in the space folder

- keep alias tags out of the release commit subject

- sync manifests and changelogs for every updated provider

- log every W diagnostic at warn level

- 1.0.0 release blockers

- never abort a run after a release is out

- resolve the known groups once per invocation

- scope the group pin and channel conflicts to a moving group

- keep W222 for rules that actually reached a file

- step over an unreadable folder in a replace rule's walk

- run syncLock without a reconciling strategy

- load ancestry dag once, parallel tag reads

- scheduler fifo, script cancellation, launch determinism

- autoversion and compute correctness

- round 2 blockers

- ccme and models API freeze

- graceful shutdown, ancestry cache, scheduler guard

- 1.0.0 blockers

- badges

- git check


### Dependencies

- ccme: 1.0.0-rc.10 -> 1.0.0
- manifest: 1.0.0-rc.10 -> 1.0.0
- models: 1.0.0-rc.19 -> 1.0.0
- scanner: 1.0.0-rc.10 -> 1.0.0
- writer: 1.0.0-rc.10 -> 1.0.0

## services/dispat/v1.0.0-rc.19 (2026-08-16)

### Features

- the release engine is ready for the stable line


### Dependencies

- ccme: 1.0.0-rc.9 -> 1.0.0-rc.10
- manifest: 1.0.0-rc.9 -> 1.0.0-rc.10
- models: 1.0.0-rc.18 -> 1.0.0-rc.19
- scanner: 1.0.0-rc.9 -> 1.0.0-rc.10
- writer: 1.0.0-rc.9 -> 1.0.0-rc.10

## services/dispat/v1.0.0-rc.18 (2026-08-16)

### Dependencies

- models: 1.0.0-rc.17 -> 1.0.0-rc.18

## services/dispat/v1.0.0-rc.17 (2026-08-16)

### Fixes

- exercise propagation out of the group driver


### Dependencies

- models: 1.0.0-rc.16 -> 1.0.0-rc.17

## services/dispat/v1.0.0-rc.16 (2026-08-16)

### Dependencies

- writer: 1.0.0-rc.8 -> 1.0.0-rc.9
- manifest: 1.0.0-rc.8 -> 1.0.0-rc.9
- models: 1.0.0-rc.15 -> 1.0.0-rc.16
- scanner: 1.0.0-rc.8 -> 1.0.0-rc.9

## services/dispat/v1.0.0-rc.15 (2026-08-16)

### Dependencies

- ccme: 1.0.0-rc.8 -> 1.0.0-rc.9
- models: 1.0.0-rc.14 -> 1.0.0-rc.15

## services/dispat/v1.0.0-rc.14 (2026-08-16)

### Dependencies

- models: 1.0.0-rc.13 -> 1.0.0-rc.14

## services/dispat/v1.0.0-rc.13 (2026-08-16)

### Fixes

- exercise a group ride release


### Dependencies

- models: 1.0.0-rc.12 -> 1.0.0-rc.13

## services/dispat/v1.0.0-rc.12 (2026-08-16)

### Fixes

- exercise the release pipeline across every package


### Dependencies

- ccme: 1.0.0-rc.6 -> 1.0.0-rc.7
- manifest: 1.0.0-rc.6 -> 1.0.0-rc.7
- models: 1.0.0-rc.11 -> 1.0.0-rc.12
- scanner: 1.0.0-rc.6 -> 1.0.0-rc.7
- writer: 1.0.0-rc.6 -> 1.0.0-rc.7

## services/dispat/v1.0.0-rc.11 (2026-08-16)

### Features

- the installers explain PATH permanence and shadowing

- debug shows git mutations, trace shows starting scripts


### Fixes

- the skip cascade reads the fresh changeset, not the train

- a graduation documents the train's provider movement

- config edits prepare every file before writing any

- self-update no longer claims an empty install path

- a record entry is never empty

- a catch-up on a train is still a catch-up

- status counts the fresh changeset, not the train

- a ride with train history still says no changes


### Dependencies

- models: 1.0.0-rc.10 -> 1.0.0-rc.11

## services/dispat/v1.0.0-rc.10 (2026-08-16)

### Fixes

- nested dependencies update again x3


### Dependencies

- models: 1.0.0-rc.9 -> 1.0.0-rc.10

## services/dispat/v1.0.0-rc.9 (2026-08-16)

### Fixes

- nested dependencies update againx2


### Dependencies

- ccme: 1.0.0-rc.5 -> 1.0.0-rc.6
- manifest: 1.0.0-rc.5 -> 1.0.0-rc.6
- models: 1.0.0-rc.8 -> 1.0.0-rc.9
- scanner: 1.0.0-rc.5 -> 1.0.0-rc.6
- writer: 1.0.0-rc.5 -> 1.0.0-rc.6

## services/dispat/v1.0.0-rc.8 (2026-08-16)

### Fixes

- the reason names what forces the release

- a spent blast and a distant origin leave the records


### Dependencies

- writer: 1.0.0-rc.4 -> 1.0.0-rc.5
- manifest: 1.0.0-rc.4 -> 1.0.0-rc.5
- models: 1.0.0-rc.7 -> 1.0.0-rc.8
- scanner: 1.0.0-rc.4 -> 1.0.0-rc.5

## services/dispat/v1.0.0-rc.7 (2026-08-16)

### Dependencies

- ccme: 1.0.0-rc.4 -> 1.0.0-rc.5
- manifest: 1.0.0-rc.3 -> 1.0.0-rc.4
- models: 1.0.0-rc.6 -> 1.0.0-rc.7
- scanner: 1.0.0-rc.3 -> 1.0.0-rc.4
- writer: 1.0.0-rc.3 -> 1.0.0-rc.4

## services/dispat/v1.0.0-rc.6 (2026-08-16)

### Fixes

- nested dependencies update again

- nested dependencies update


### Dependencies

- ccme: 1.0.0-rc.3 -> 1.0.0-rc.4
- manifest: 1.0.0-rc.2 -> 1.0.0-rc.3
- models: 1.0.0-rc.5 -> 1.0.0-rc.6
- scanner: 1.0.0-rc.2 -> 1.0.0-rc.3
- writer: 1.0.0-rc.2 -> 1.0.0-rc.3

## services/dispat/v1.0.0-rc.5 (2026-08-16)

### Fixes

- dependencies update

- a wired record states the run's provider movements


### Dependencies

- ccme: 1.0.0-rc.2 -> 1.0.0-rc.3
- manifest: 1.0.0-rc.1 -> 1.0.0-rc.2
- models: 1.0.0-rc.4 -> 1.0.0-rc.5
- scanner: 1.0.0-rc.1 -> 1.0.0-rc.2
- writer: 1.0.0-rc.1 -> 1.0.0-rc.2

## services/dispat/v1.0.0-rc.4 (2026-08-16)

### Breaking Changes

- commit to the 1.0 interfaces


### Features

- the run start and the lock answer at info

- warn a github step running before the run's tag

- step commands align to the run's environment

- release polyglot monorepos from conventional commits


### Fixes

- the module's go directive matches the workspace

- the installers walk the release listing past page one

- carry the license in every module

- the release commit names only what it records

- an explicit DISPAT_UPDATE_CHECK=1 waits for the answer


### Dependencies

- ccme: 1.0.0-rc.1 -> 1.0.0-rc.2
- manifest: 1.0.0-rc.0 -> 1.0.0-rc.1
- models: 1.0.0-rc.1 -> 1.0.0-rc.4
- scanner: 1.0.0-rc.0 -> 1.0.0-rc.1
- writer: 1.0.0-rc.0 -> 1.0.0-rc.1

## services/dispat/v1.0.0-rc.3 (2026-08-09)

### Fixes

- load ancestry dag once, parallel tag reads


## services/dispat/v1.0.0-rc.2 (2026-08-09)

### Breaking Changes

- replace the channel sigil with percent


## services/dispat/v1.0.0-rc.1 (2026-08-09)

### Features

- changelog, commit and autoversion commands


## services/dispat/v1.0.0-rc.0 (2026-08-09)

### Breaking Changes

- initial release

