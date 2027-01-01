# Changelog

## specs/ccme-spec/v3.1.0-rc.20 (2027-01-01)

### Fixes

- specify script group selection and settlement ([fa58da9](https://github.com/yohimik/dispat/commit/fa58da90322e5db008b5f7545c9f830b4664c1b2)) (by yohimik, GPT-6.2 Sol)
  Specify named and inline groups, member resolution, result selection, live local writes and the release stage drain boundary. Model the accepted rules and refusal cases.

### Authors

- yohimik
- GPT-6.2 Sol


## specs/ccme-spec/v3.1.0-rc.19 (2027-01-01)

### Fixes

- define named stage groups ([f39def2](https://github.com/yohimik/dispat/commit/f39def25b285eeac21cbefec13bfdfca66967c52)) (by yohimik, Claude Opus 5.5)
  A flow can now name a group of stages that may run at once, with one
  placement for all of them, as in checks: {group: [unit, integration],
  before: build}. Section 13.11 states the entry's shape, the key rules
  and when a declaration is refused: fewer than two distinct members, an
  unknown member, a hook, the record or another group as member, a field
  other than group, before and after, or a key that collides with a
  built-in, reserved, hook or stage name. The group defines no stage and
  its key names no vertex, so a parallel constraint naming it fails
  condition 1.

  A before or after of a stage or of a group can name a group, and the
  name then stands for every remaining member: ship: {after: checks}
  places ship after unit and after integration. After the ordinary
  entries resolve, absent built-ins drop from the members and targets,
  each group key in a before or after is replaced by the group's
  remaining members, the group's expanded before and after are copied to
  each remaining member, and one parallel assertion is added for each
  pair of remaining members. A group with no member left states nothing,
  like an absent built-in, and a name that is neither a stage nor a group
  fails condition 1. A group naming itself or a member naming its own
  group goes to the existing check of condition 1. A member that keeps its
  own placement, a stage in two groups and a preparing stage as member are
  accepted; the existing cycle and incomparability checks decide the
  resulting graph. C_p counts the names read and generated, the new Cg_p
  counts the declarations read, and MATH.md adds the expansion's time and
  storage rows. No requirement keyword is added.

  verify-math.wls checks the expansion count, absent built-ins, sole
  members, whole-declaration replacement, the shape rules and the graph
  verdicts for own placements, overlapping groups and preparing members.
  A negative control asserting only adjacent pairs misses a pair and
  breaks the count. Further checks cover groups as targets: a group
  before another and the other after it give the same four edges, empty
  and unknown targets, self-reference, cycles and ordered pairs. A
  negative control expanding a target to its first member only misses
  two of the four edges.

- narrow the owner-lane results to what their proofs show ([72e33fc](https://github.com/yohimik/dispat/commit/72e33fca414437036e606f6b9323c85b71868a3c)) (by yohimik, Claude Opus 5.5)
  FINDINGS.md now separates a request for recording capacity from its
  grant. A record requests a token when its predecessors finish and holds it
  from grant through completion; grants are immediate when every antichain of
  records fits, and otherwise a free schedule may defer admission. The
  existence of the optimum, Lemma 0 and the serial comparison are argued
  under that model, and the serial result no longer claims that every grant
  order is harmless.

  I1 now claims only that the duration-based Bcap equals k while the free
  optimum is k squared, instead of every term of clause 1, and no longer says
  that k - 1 tokens would make execution wait: for every capacity up to k the
  optimum stays k squared and the ratio equals the capacity. I3 states that a
  run that never finishes costs infinity, gives the clairvoyant optimum as
  exactly 2k - 1, and builds the randomised rank argument from supported
  histories only. I4 states that its exact times assume every permitted
  record starts without delay. Remark B2(iii) puts the control's time
  strictly between 2 Bcap and the upper bound, with equality only between
  the two upper bounds.

  RELATED-WORK.md cites the layered construction of Kumar, Marathe,
  Parthasarathy and Srinivasan, Theorems 4.1 and 4.2 of Azar and Epstein,
  and Jaffe's bound for typed task systems.

  verify-inapproximability.wls gains 27 finite checks, each paired with a
  control that must fail: request and grant timing, deferred and blocking
  grants, serial execution without delay, token accounting and grant offsets
  on the I1 layers, the offline optimum, infinite cost and uniform ranks of
  I3, the prompt-start assumption of I4, the strict comparison of Remark
  B2(iii) and arithmetic boundaries of the cited results.

- define a fenced external attempt ([b00b9ad](https://github.com/yohimik/dispat/commit/b00b9adf6342e8a4f65f1841eb733420437ff874)) (by yohimik, Claude Opus 5.5)
  The specification required prior external attempts to be settled or
  fenced without saying what fences one. The terminology table now
  defines it from §28.4: an earlier attempt of an external effect is
  fenced once it is confirmed that it cannot commit at the destination,
  for example because it was verified never sent or because the
  destination itself rejects it, as a create-only immutable key holding
  a different object does. A missing response, a momentary absence,
  process death, a changed generation or a revoked unclaimed task is not
  such confirmation, as §§19.4, 28.4 and 28.6 already say; without it
  only settlement or destination deduplication applies. Fences on CCME's
  own coordination and execution remain a separate sense. No requirement
  is added; §19.4 and the related-work entry on fencing point to the
  definition.

  verify-math.wls models the definition: a stale attempt already sent
  and arriving after its successor's write is refused by a create-only
  key holding a different object and by a destination token check; a
  create-only key that is still absent accepts it, and an attempt never
  sent is safe; a negative control shows that a destination that checks
  nothing accepts it.

- cite the distributed-systems results behind recovery ([7df235c](https://github.com/yohimik/dispat/commit/7df235c6278b01ddc259712fec1caeadefff032e)) (by yohimik, Claude Opus 5.5)
  RELATED-WORK.md gains a section relating the observer, clock and
  recovery statements to established results: state machine replication
  for observer-history replay, the shifting technique of Lundelius and
  Lynch for the physical-clock limitation, failure detectors and
  consensus impossibility for timeouts, the uncertain-outcome problem
  with idempotence and deduplication for recovery, and leases and
  fencing tokens for non-expiring release locks. Primary sources not read
  are marked bibliography only; quoted passages from Kleppmann's lecture
  notes, blog post, book chapter and CACM article, and the cited page of
  Lynch's 2025 retrospective, were read.

  MATH.md §§9, 10 and 12 and the physical-clock limitation in THEORIES.md
  each gain one sentence naming the standard argument and what is
  specific to dispat.

- move the remaining mathematics into MATH.md ([40921e6](https://github.com/yohimik/dispat/commit/40921e6b7dddb39d5caa66a7c9133e1e1cd501ff)) (by yohimik, Claude Opus 5.5)
  PROOFS.md becomes MATH.md, with numbered paragraphs that the
  specification and its companions cite as MATH.md §N. The potential
  argument and counterexample behind G6, the phase cost table, window
  storage, the marker pass proofs, the storage ledger and lower bounds,
  the configured stage graph lemma and its sufficiency proof, the
  polyrepository traversal bounds, the linked peer topology theorems and
  the readiness cost move there. SPEC.md keeps every rule, definition,
  condition, guarantee and vector, with a pointer where a rule relies on
  a moved result; requirement lines change only in their pointers.

  verify.sh now requires MATH.md, FINDINGS.md, THEORIES.md and
  RELATED-WORK.md as regular files linked from SPEC.md, and test.sh
  covers a missing, symlinked or unlinked companion and checks that each
  refused file fails for that reason.

- state where the dispat theorem's guarantees stop ([1d604ef](https://github.com/yohimik/dispat/commit/1d604efb807b0df5dfd077d0585ecdab6d69b1d5)) (by yohimik, Claude Opus 5.5)
  FINDINGS.md gains the owner-lane inapproximability theorem, stated
  alongside the positive clauses of the dispat theorem: no constant factor
  against Bcap, none in polynomial time unless P = NP, none online with
  hidden durations, and an unbounded factor for the named lane disciplines,
  each with unboundedly many owners and records of different owners run
  concurrently. Without concurrent records the serial order is exact. It
  adds Lemma 0, the chain-of-bottlenecks bound, a sharper clause 3, the
  boundary table and open questions.

  RELATED-WORK.md maps the clauses to known results with verified
  references; PROOFS.md points to where the guarantees stop. The new
  verify-inapproximability.wls checks small cases, and README.md names it.

- split the mathematics of §13.11 into four companion documents ([bf89dbb](https://github.com/yohimik/dispat/commit/bf89dbb923cb679825b75f74b02ec3cee884c735)) (by yohimik, Claude Opus 5.5)
  SPEC.md keeps the program specification. In §13.11 it keeps the cost
  and representation rules through "Planning bounds, inputs and
  outputs", the configured-stage model through "Records and capacity",
  and the closing obligations, with a pointer to the new documents.

  PROOFS.md holds dispat theory, the cyclic and undirected extensions,
  the dispat theorem, the recovery results, the dispat algorithm and the
  discovery and completion-time results. FINDINGS.md holds the further
  results with proofs, THEORIES.md the related theory models and
  RELATED-WORK.md the related established work. The text moved verbatim;
  only cross-references between the documents changed. No section
  number, rule or diagnostic changes.

### Authors

- yohimik
- Claude Opus 5.5


## specs/ccme-spec/v3.1.0-rc.18 (2026-12-29)

### Fixes

- name both positions for a choreographer build ([77104c0](https://github.com/yohimik/dispat/commit/77104c0960d4ca41e129cef20e9d0a3329f9b228)) (by yohimik, GPT-6)
  Use the build and publish pair in section 28.2. The scalar expands to
  both positions and refuses choreographer publication, as vector 13
  already requires. Check the three scalars and nine pairs in the model.

- count a fresh dependency that determines a stale refusal ([5455908](https://github.com/yohimik/dispat/commit/5455908bb8266921c4c54f0f4c856e76a6aa22d1)) (by yohimik, GPT-6)
  A signed dependency can determine a pending proposal's stale refusal without
  another refusal record. Count that decision when its event became durable
  after the wait began, and check the boundary against vector 67.

### Authors

- yohimik
- GPT-6


## specs/ccme-spec/v3.1.0-rc.17 (2026-12-28)

### Fixes

- permit retiring a reconciled stopped checkout ([af16985](https://github.com/yohimik/dispat/commit/af169859012e84b6ccf685cfa145d464f7a28c89)) (by yohimik, GPT-6)
  A stopped release can retain its locator and locks after the operator
  settles its effects. Require proof for the complete old generation,
  return each exact owned lock, and retire the locator last.

  Check both native outcomes across interrupted writes and recovery
  retries, including independent pickup and capacity lease dispositions.

- bound the stall of a decision the first node cannot store ([ed2647a](https://github.com/yohimik/dispat/commit/ed2647aaa8c749df33d729d4aeec6eb97f4bd7c1)) (by yohimik, GPT-6)
  A first node that cannot store a decision can keep the run waiting after
  the requester has stopped sending. Bound that wait from the first
  failed store for the task and decision kind while the run admits claims.

  Vector 67 and the Mathics checks distinguish a fresh matching store
  from a reply, an older receipt and a store of another decision kind.
  They cover retries, overlapping deadlines, silence and stopping
  admission.

- require a true run-on sink predicate ([e6a8370](https://github.com/yohimik/dispat/commit/e6a83700624e0f2f01740bd9885e4e20dd740e73)) (by yohimik, GPT-6)
  Treat an undecided sink predicate as a failure to prove finality.
  Checking only for false could leave an undecided sink marked final.

- qualify run-on termination ([b1429ea](https://github.com/yohimik/dispat/commit/b1429eaca714641b590e33e1d4396eb20b816f28)) (by yohimik, GPT-6)
  State the progress assumptions for eventual run-on termination next
  to the claim. Document the finite model's independent fault bounds
  and the repeated-loss control without placing a restart limit on
  the protocol.

- batch the run-on model checks ([de1ba7c](https://github.com/yohimik/dispat/commit/de1ba7c327039125b8535c5e772e8a4238f4ecf6)) (by yohimik, GPT-6)
  The run-on check suite exceeded its aggregate 180-second target.
  Guard each breadth-first level and each consecutive safety and timing
  batch with the original 180-second ceiling. Check the ordered partition
  and retain all 35 assertions and their negative controls.

- permit run-on claims for same-node successors ([a856805](https://github.com/yohimik/dispat/commit/a856805d72451fd11192c64863d296f7cd2b17d5)) (by yohimik, GPT-6)
  A compiled node waits for acceptance of its predecessor's Result even
  when it can start a dependent command safely. Add the signed run-on
  claim, enabled by default through execution.runOn.

  The pending ref carries the provisional binding. The first node requires
  the exact predecessor Result and any required output admission before
  accepting the successor. A void records cancellation evidence only from
  an existing pending ref.

  Vector 66 covers the dependent peer, cancellation and restart. The
  model checks finite interleavings with the stated fault bound, the
  disabled setting and the capture deadline for the full hand-off saving.

- bound silent-node eligibility and correct vector 41 ([e23dced](https://github.com/yohimik/dispat/commit/e23dced819ea8f04f7d8614d3541f5c59f333244)) (by yohimik, GPT-6)
  A silent admitted node could keep a ready task queued indefinitely.
  Count one admission window from the latest of first admission, first-node
  start, task readiness, signed run-budget release and durable Claim,
  Result or acknowledgement activity. Exact replays, refusals and later
  membership revisions leave the bound and the run budget unchanged.

  Vector 41 uses all five anchors and checks a claim after late admission.
  Expiry writes the ordinary no-claim terminal. The design history and
  model cover the restart condition and show how renewal on nonprogress
  would keep a task queued.

- read a repeated settlement of a task once ([ababb92](https://github.com/yohimik/dispat/commit/ababb92e3241186afb8656f7e83a97ec845bea89)) (by yohimik, Claude Opus 5.5)
  Section 28.4 did not say whether a ledger may hold two settlement
  records of one task, or how a reader replays one. A first node whose
  settlement write landed while applying it to memory failed could write
  it again, and a reader applying both settled the outcome twice.

  An implementation must keep at most one pickup settlement per pickup
  and one package-outcome settlement per outcome to settle: before it
  retries a settlement whose write may have landed, the first node reads
  the ledger and applies the record it finds. A reader treats a second
  settlement identical but for sequence, parent and record identity as
  already applied, releasing no capacity and discharging no edge again,
  and refuses one that differs under io-integrity, stopping its replay
  there; a first node then latches the fault and decides nothing more.
  Vector 65 and a model are new.

- refuse unfetchable fleet records before publication ([20a7c80](https://github.com/yohimik/dispat/commit/20a7c80416d911d7b23e0301eec1fa076e06eb27)) (by yohimik, Claude Opus 5.5)
  A control repository that pushes checkpoints over a source that keeps
  its release records local, or a parent that pushes a fleet link to a
  peer revision the peer never pushes, published the package and then
  failed with E335. Both are known from the settings and the plan.

  An implementation must check, once the plan is known and before any
  hook, build or publish command, every checkpoint and fleet link the run
  would push, and refuse with the new polyrepository-scoped E340, nothing
  published, tagged or pushed and its locks given back, where the source
  pushes neither its commit nor its tags, or the peer does not push its
  branch or names no branch to verify against. One refusal names, for
  each problem, the repository, the setting to change, the repository
  that would push the pointer and the package. E335 keeps its meaning of
  a failure after publication. Vectors 30 and 35 and a model are new.

- leave a node continuing its own chain out of the share ([2bc8798](https://github.com/yohimik/dispat/commit/2bc879897e3689da3a62338e1836474bc1edf652)) (by yohimik, Claude Opus 5.5)
  The share of section 28.3 counted a node without room whenever a claim
  was admitted to it after the choosing node's claim before its last. A
  node that runs a chain through continuations is admitted such a claim
  with every task, so it kept the head of the order in every share while
  each of its continuations named the next task of its chain. In the
  measured chains cell the other node therefore ran short builds first
  and the 4-build chain late.

  A node is now also held up whose latest admitted claim is of a package
  task of the claim's attempt, without its package settlement at the
  tip, whose settlement would make ready exactly one claimable task the
  node may run, where the larger of its remaining charge and that task's
  weight leaves no room for the first task. The consequences name the
  new case and the one refusal a feed behind a settlement that carries
  no continuation can cost. Vector 61 keeps its cases and gains one that
  tells the two rules apart.

  The design history records the cause, how the rule narrows the
  2026-12-21 exception, and the simulation over the mode cells and 300
  generated graphs. The model's share block gains a continuing flag over
  its static configurations, and a new block plays the six cells under
  both rules: the old rule reproduces the measured chains order, the new
  one ends 106 ms sooner and changes no other cell.

- allow the inert task refs while preflight is pending ([b97a1ca](https://github.com/yohimik/dispat/commit/b97a1cabac8996f92e3135eeaa3dc9d1f9a8f076)) (by yohimik, Claude Opus 5.5)
  Section 28.4 had the first node create the inert task branches before the
  first package frame, which dispat read as after preflight. The branches and
  the fixed-size dispatch and index refs carry no frame and need nothing the
  probe replies carry, so section 28.2 now lets the first node create them
  while preflight is pending, and keeps the signed roster, the graph root, the
  initialization-complete event and every participation notice after a passed
  preflight.

  Section 28.4 says that a run refused before its ledger exists has accepted
  no claim: once every push of its inert refs has ended, the first node
  deletes the ones it created at their exact OIDs and reports any whose push
  may still land. A create of the ledger and the graph root that the mailbox
  refused counts as no ledger only once an exact read shows both absent; an
  ambiguous one keeps the refs for exact recovery. Vector 64 states the
  refused preflight, the refused ledger create and the passed preflight, with
  two nodes, as the tests run them.

  The optional WolframScript checks gain an enumeration of one start with two
  nodes, run as a separate block in Mathics3 10.0.1. The order before the rule,
  modelled as dispat ran it, and the order with it hold every property, eight
  broken orders are rejected, and the one crash state the rule adds leaves an
  inert admission, from which the next run starts. The check and the design
  history name what it does not model, the next run among them.

- let a busy node hold one claim ahead of its running task ([e104442](https://github.com/yohimik/dispat/commit/e104442aea4aeb0c728dcf8b25098aa60e794827)) (by yohimik, Claude Opus 5.5)
  In compilation a node whose capacity is all held by running commands may
  propose one claim more, decided and persisted as any claim, and start its
  command as soon as the running command ends. Its lease intent takes over
  the running attempt's lease weight before that command ends; the ledger
  counts the claim apart until the next release of another claim of the
  node carries it, so charges stay within capacity and the run budget is
  checked as for any claim. The bootstrap signs it in a field earlier
  readers ignore. Vector 63 and a model block with controls are new.

- make mathics verification limits configurable ([bf77cc4](https://github.com/yohimik/dispat/commit/bf77cc41e6d9c206796391fafc80d0cd0e93cbbe)) (by yohimik, GPT-6)
  Read DISPAT_MATHICS_TIMEOUT_SECONDS as a positive decimal integer.
  Preserve the existing limits when the override is absent and report a
  width enumeration timeout as $TimedOut.

- release claim search scratch bindings ([2406514](https://github.com/yohimik/dispat/commit/2406514b2804414add6f51eece663851e38a8e2e)) (by yohimik, GPT-6)
  Mathics retains assigned Module values after the claim search releases
  its working data. Scope the scratch values to each call and release the
  raw successor layer as soon as the visited-set update consumes it.
  The search still expands the same states in the same order.

- bound trusted folder writer timeline batches ([66802ef](https://github.com/yohimik/dispat/commit/66802ef6ca235d90174a15ea0931233e8e90911b)) (by yohimik, GPT-6)
  Check the ordered partition and evaluate each batch under the existing
  180-second ceiling. Keep the generated timelines local to each check and
  report incomplete batches through the existing counted assertions.

- partition the claim admission search by frontier ([359ef5c](https://github.com/yohimik/dispat/commit/359ef5cc7c2a5a6bcee94d840a07e6a878f0267d)) (by yohimik, GPT-6)
  Bound consecutive batches and each visited-set update separately. Keep the
  breadth-first expansion order, counts, and first rejection witness. Report
  search results after evaluation so Mathics Check receives no progress output.

- evaluate devdependency cycle cases individually ([cc98069](https://github.com/yohimik/dispat/commit/cc98069d058737ec57aaa91756c1a8f0fcc2aef0)) (by yohimik, GPT-6)
  Evaluate the two- and three-package cases explicitly in timed batches.
  Keep the counterexample when a case fails.

- partition the long finite mathematical checks ([3824179](https://github.com/yohimik/dispat/commit/38241797d44d7d847d3f73ad6f9a2ee73fc55ac9)) (by yohimik, GPT-6)
  Time each partition independently. Share identical release settlements
  and reject impossible owner schedules before placing their records.

- check overlap in the shared bottleneck bound ([ea27810](https://github.com/yohimik/dispat/commit/ea27810a4b15b9d741e57a389c6b7d82b3b22acf)) (by yohimik, GPT-6)
  Add an overlapping schedule that meets each lower bound and refutes
  the sum of the two bounds as an alternative to their maximum.

- count only completed mathematical checks ([621e824](https://github.com/yohimik/dispat/commit/621e824fede5c1d13f975761638c5a3a8727080a)) (by yohimik, GPT-6)
  Count each assertion through the same guard, including the full-depth
  claim admission comparison. Fail when the source count is unavailable.

- decide the symbolic checks by sign certificates ([35ca10b](https://github.com/yohimik/dispat/commit/35ca10b84c0bbf42611ec4196097d3337d3e4f04)) (by yohimik, Claude Opus 5.5)
  Twelve checks used FullSimplify with assumptions or Reduce, which Mathics
  cannot decide. Each now proves the same claim for every real value in its
  domain by cases over nonnegative parameters, decided with Together and
  Expand, with an exact grid of the claim as written beside it.

- count the mathematical checks and raise Mathics's limit ([9662f9d](https://github.com/yohimik/dispat/commit/9662f9dc50c11b66a93b6cafee93a5192b9dded7)) (by yohimik, Claude Opus 5.5)
  Mathics abandons a whole statement past $IterationLimit, which it counts
  per statement over every read of a non-literal variable, and prints
  nothing else, so a check could neither pass nor fail. The limit is now
  raised at the top of verify-math.wls. Every pass is counted, a failure is
  reported and the run goes on, and the run ends green only when the passes
  equal the checks counted in the file's own text.

- report a roster member no fleet link reaches as W334 ([89859a2](https://github.com/yohimik/dispat/commit/89859a28668b3625a3f6a7ebf1931d76b4bf4f46)) (by yohimik, Claude Opus 5.5)
  A linked composition walks the fleet links from the entry, and a roster
  member no link reaches from there took no part in the run without a
  word: a release started on the unlinked side of a one-sided link could
  release a provider and never reach its consumer. Section 27.11 now lists
  a third recoverable finding, W334: a roster member that some composed
  repository names and that no fleet link from the entry reaches, unless
  it is excluded through repositoryOverrides or a link finding already
  names it. It is reported once per member and the run continues. The
  section 16 registry has the row, conformance vector 34 covers the
  one-sided link from both ends, and a dated design-history entry records
  the change.

  verify-math.wls models fleets as link graphs and checks the unreached
  set on five fleets (star, chain, one-sided link, excluded peer, a peer
  two rosters name, and a peer a link finding names) and on all 64
  two-sided link graphs over four repositories with full rosters: the 38
  connected ones report none from any entry, the 26 others report some
  from every entry. Both checks pass in Mathics as a separate block.

- accept a bare ssh account in a fleet link URL ([93d7edc](https://github.com/yohimik/dispat/commit/93d7edcbb963913024cfea56a9bb849173564be9)) (by yohimik, Claude Opus 5.5)
  Section 27.11 refused every fleet link URL carrying user information,
  because .gitmodules is committed and pushed. That also refused
  ssh://git@host/path and git@host:path, the usual ssh remotes, whose user
  part names the account that logs in and holds no secret.

  The rule now refuses what could be a credential: any password, any user
  part of an http or https URL or of another scheme but ssh, a value that
  states a scheme but cannot be parsed, and an scp-form value with a
  password. A bare ssh account, a value with no user information and a
  local path are accepted, and the refusal does not repeat the password.
  Conformance vector 24 states both halves.

  verify-math.wls models the rule as a predicate over the whole table of
  34 URL shapes, checks it against the twelve cases the implementation
  pins, and shows the earlier reading refuses the bare account.

- name the default link topology chain ([b931db7](https://github.com/yohimik/dispat/commit/b931db738ff244fd278d281718f9c45f2660ebcf)) (by yohimik, Claude Opus 5.5)
  Section 27.11 and its conformance vectors called the default topology of
  compute "minimal". The shape it requires is a chain, a spanning path over
  the known fleet; "minimal" named a property that star shares as well, so
  it did not say which shape a fleet gets. The topology is now `chain`,
  and a dated design-history entry records the rename. What the topology
  requires is unchanged.

### Authors

- yohimik
- GPT-6
- Claude Opus 5.5


## specs/ccme-spec/v3.1.0-rc.16 (2026-12-22)

### Fixes

- hold every finalization of a receipt to one condition ([e486ffd](https://github.com/yohimik/dispat/commit/e486ffd9a6950104bbcd04e6ee586959289ede18)) (by yohimik, Claude Opus 5.6)
  The retry alternative of the receipt settlement in section 19.4 now reads as
  conditions and a result, and its conditions apply to durable finalization
  evidence as well as to a prepared finalization. A finalization is verified
  against the current head, the term the other items use, and an unbound local
  tag at a later commit is named as such.

- word each settlement alternative so it reads alone ([3e8f6aa](https://github.com/yohimik/dispat/commit/3e8f6aa29db84fa7522a233d82a1c3c7d97192b0)) (by yohimik, Claude Opus 5.6)
  Item 1 of the receipt settlement in section 19.4 listed retained states that
  also described a finalization it lets finish. Every listed state is now true
  only where the receipt is kept, a finalization counts as existing whether or
  not it is valid, and one that ignores an exported commit binds nothing.

  The text also says that a finalization whose retry fails starts no further
  publication. No verdict changes.

- give a tagged receipt one verdict in every state ([9b17f74](https://github.com/yohimik/dispat/commit/9b17f743ceb502dcebc57ebd46dd6fb396a96fcf)) (by yohimik, Claude Opus 5.6)
  The first settlement case of section 19.4 left it open what a prepared
  finalization binds, and ordered the removal of a receipt also where the
  checkout holds a finalization that contradicts the tag. Release-commit mode
  now has three cases that exclude each other: a finished tag, a finalization
  that binds the tag's target, and everything else, which keeps the receipt and
  starts no further publication.

  The text also says that a failed removal is settled by the next run, that the
  stopped run's later records may be missing, and that the fourth case covers
  any other receipt.

- settle a receipt beside its finished release tag ([2728092](https://github.com/yohimik/dispat/commit/2728092d20e5d4c842c3c5691ff727b9752c7832)) (by yohimik, Claude Opus 5.6)
  Section 19.4 stated the removal of such a receipt only for tag-only mode and
  was silent for release-commit mode. Its first case now removes the receipt
  when the local and remote peeled targets both equal its tag target, and says
  that any other tag keeps it unless a prepared finalization binds it.

### Authors

- yohimik
- Claude Opus 5.6


## specs/ccme-spec/v3.1.0-rc.15 (2026-12-22)

### Fixes

- state the completion-time objective over histories ([d34702c](https://github.com/yohimik/dispat/commit/d34702cf5db0aebebd5af8f1e542476f2eac6adc)) (by yohimik, Claude Opus 5.5)
  Section 13.11 now states the expected completion-time objective as one
  integral of the completion time over complete execution histories. That
  form holds for discrete, deterministic, continuous and mixed laws, so no
  joint density is needed. omega means one complete execution throughout.

  The joint law of discovery and execution time stays as an equivalent
  summary, the image of the measure on histories, and the density form as
  its special case. The premises, the finite strategy set and the minimum
  outside the expectation are unchanged.

  The section also says that the objective is a classical expectation and
  that writing it over histories does not make it a quantum path integral.

  No joint law of different strategies is needed. Where one probability
  space carries every completion time, the least expectation is at least the
  expected minimum.

  verify-math.wls gains six checks of example laws and one arithmetic
  illustration. All seven pass in Mathics 9.0.0, run as a separate block;
  Wolfram was not run.

### Authors

- yohimik
- Claude Opus 5.5


## specs/ccme-spec/v3.1.0-rc.14 (2026-12-21)

### Features

- leave a node held up by a longer task out of the share ([f635ccd](https://github.com/yohimik/dispat/commit/f635ccd13289b89d43961db0d07080dfa346c45a)) (by yohimik, Claude Opus 5.5)
  Section 28.3 now says which nodes the share of a continuation is taken
  among: the nodes that may run the tasks less a draining node and a node
  held up, one whose admitted claims not yet final leave less of its
  capacity than the first task in the order needs and to which no claim
  was admitted after the claim the continuation's node held before the
  finished task's. The continuation's node always counts.

  The share among every node kept the head of the order for a node busy
  with a long task, and the measured skew cell started its second long
  build 3.3-3.7 s late. Leaving out every node without room made two
  nodes finishing in turn name one task behind a lagging feed; counting
  from the claim before the finished task's does not.

  Vector 61 gains the held-up case. The model's new block checks the
  entry over 2,400 configurations and simulates two one-slot nodes whose
  simultaneous choices see one claim behind: nodes in turn never meet, the
  second long task starts at step 2, the run ends at step 10. Controls
  fail: a node not counting itself, the share among every node (step 6,
  end 12), and leaving out every node without room or counting from the
  last claim (three meetings). Design history records the rejected rule.

- an invalid continuation never costs its Result ([2a64625](https://github.com/yohimik/dispat/commit/2a64625fa386d6300dee15977bde90705d39835f)) (by yohimik, Claude Opus 5.5)
  §28.3 now states what the engine does with a continuation that is not a
  valid continuation of the Result it accompanies (another node's, one that
  names the finished task itself, or one that binds its input identity): the
  first node accepts the Result as without a continuation and writes no
  claim; it refuses the continuation through the ledger where the proposal
  is otherwise the node's valid proposal, and otherwise answers it as a
  first node that does not decide continuations. Vector 61 shows both.

  It also permits what the engine's receipt lookup already does: a node
  MAY settle its continuation as refused where the ledger shows that the
  claim binding it proposed can no longer be admitted (a derived stale
  refusal, with no event written).

  Checked against acceptResultDecliningContinuation and LookupReceipt;
  tests: TestContinuationEntryAcceptsTheResultAndDeclinesAnInvalidContinuation,
  TestContinuationAnsweredAsUndecidedReachesTheNodeAsNotDecided. Not
  modelled: the pair model has no second sender of a continuation.

- let packages that share one folder hold it together ([aa49de9](https://github.com/yohimik/dispat/commit/aa49de9a4552dcb33f8c033489f455d7a52bec2d)) (by yohimik, Claude Opus 5.5)
  Section 28.6 had no rule for two packages with the same folder: "the
  deepest folder that holds it" ties, and "lying strictly within" leaves
  neither out. The engine's ResolveHeldFolders gives both packages the same
  held folder. The text now says so: packages whose folders are one and the
  same folder hold it together, and a path in it belongs to each of them, so
  it is compared wherever one of them is relevant. Vector 19h gains the
  case and states its premise that neither package provides for the other.
  A folder time line with two packages of one folder is not modelled.

- settle an unanswered Result from the ledger ([9249f98](https://github.com/yohimik/dispat/commit/9249f9850088e90db358c4eed68e910a371a0123)) (by yohimik, Claude Opus 5.5)
  Section 28.3 states three engine changes that have landed. A node that
  gets no answer for its Result, as when the first node stops during the
  answer hold, MAY settle it by the signed ledger: the acceptance and the
  decision of its attempt that names it are its receipt, and its
  continuation is settled by the claim or refusal that binds it, or treated
  as not admitted once the ledger holds the whole package settlement
  transaction without a claim, shows that none follows, or the run is
  sealed.

  The share rule now counts only tasks a node can claim as made ready, so a
  release build's settlement, which readies only its first-only
  publication, still carries the node's share; the first node admits the
  single claimable readied task or the node's share in every case, which
  closes a node's feed lag. A descriptive sentence says what a node names.
  The lease hand-over names "takes part in no other hand-over" among its
  conditions. Vector 61 gains the release-build and one-claimable cases;
  vector 62 drops its engine-pending marker and gains a node restarted
  during the hold and a first node that stops before it answers.

  DESIGN-HISTORY records why, the hand-over as built and the slot ledger
  version that makes earlier releases refuse a hand-over (implementation
  matter, not in the specification). The settlement block of the model
  gains settling from the ledger over the pair model with every outcome
  (213 states) and an enumeration of the share rule with first-only and
  virtual tasks (256 configurations), with five negative controls.
  Requirement EXE-90 states the built hand-over, ledger settlement and
  share rule and maps 19 more tests.

- settle a Result in two transactions with a continuation ([f4508bc](https://github.com/yohimik/dispat/commit/f4508bc3bdc23fb407d252a7a8e05fd470cc7248)) (by yohimik, Claude Opus 5.5)
  Several consecutive ledger transitions may share one atomic leased push,
  each its own signed event, visible all or nothing, decided by one listing
  when the outcome is unknown and left pending after a lost reply. A final
  Result is settled in two: its acceptance and terminal, then, once its
  outputs are installed and admitted, its package settlement, the
  preparations it makes ready and at most one continuation claim. One
  transaction was rejected: the settlement's content is known only after
  the outputs are installed, which needs the acceptance durable first.

  A continuation proposal may accompany the Result, decided after earlier
  proposals at the second transaction's tip with only its events exempt
  from the stale test; its capacity is read there, a hold that ends first
  refuses it durably, and the claim names the package settlement so a
  replaying reader accepts it. The proposal leaves its input identity
  unbound under a signed continuation marker, because the terminal and the
  preparation it derives from do not exist when it is sent: the first node
  binds it in the claim, a reader re-derives the inputs digest for a claim
  that names its transaction, and the node verifies it with the prepared
  input. An ordinary proposal must bind its identity, and neither form is
  admitted as the other. A refusal's signed reason is informative, an
  unknown second push answers the continuation as unsettled, and its
  intent may take over the finishing task's lease, the shared weight
  counted once, so a node with every slot in use can send one. Readers
  decode strictly, so a later event field needs a new protocol version.

  The engine built against this text found it short in five places. A
  continuation is refused as busy also where an earlier undecided proposal
  of another task needs node capacity or run budget that admitting it would
  leave short, so it never takes what an earlier proposal reached first; it
  may not name a task with a virtual predecessor, whose inputs digest no
  reader derives, nor one whose input identity is the pinned source
  snapshot set, which a continuation leaves unbound; the claim rule names a
  task offered to another node; and the node, whose feed reader never reads
  other nodes' claim documents, settles its continuation only by a claim
  that names a package settlement transaction it has read. A first node may
  hold a node's feed read while a due preparation is unwritten; the
  execution start makes the tasks without predecessors ready for that hold,
  so a node does not propose one before its preparation.

  Vectors 56 and 60 to 62. The WolframScript model runs pair, chain, join,
  fairness, share and capacity models, the input identity with every form
  a node may send (651 states in the pair model), the node's slots across
  a hand-over and the arrival order of a continuation against an earlier
  proposal (1800 configurations, six schedules each), with twenty-two
  negative controls; the join model is checked in five parts of one
  exploration, each well under the per-check limit. Virtual predecessors
  and pinned input identities are not modelled. Requirement rows EXE-89
  and EXE-90 are mapped to the engine's unit and integration tests and
  marked critical.

- bind a runtime-bearing frame only under protocol 5 ([550c43f](https://github.com/yohimik/dispat/commit/550c43f298ae7bd7a3cc4cf92a69c85a92c5fb74)) (by yohimik, Claude Opus 5.5)
  Section 28.3 now states the version gate the engine enforces: protocol 5
  is the first whose readers run a frame's runtime; a frame naming an
  image or a build definition is bound only under a protocol 5 or later
  bootstrap, which earlier readers refuse before any effect, and an
  assignment offered under an earlier protocol refuses it and releases its
  slot. A frame whose runtimes are all the host binds under any protocol.
  Vector 57 says the same.

- keep a moved zero train moved for every member ([162c7e4](https://github.com/yohimik/dispat/commit/162c7e4f6822b4e24bd55af8303a7f509bd9aaf3)) (by yohimik, Claude Opus 5.5)
  After a depth-1 group at major zero under preserveMajorZero moved to
  the next minor, a rider's next fix fell back below its prerelease
  (E195) and the graduation below it (E185). While the group's train has
  moved the minor, the line now keeps it (#155a); the move is computed
  from the engaged members' highest stable baseline, and a member resting
  on stable is not pulled in. Section 11.4 defines the first prerelease
  tags and the surviving breaking unit; W171 and W170 are one rule across
  10.5, 13.4a and 13.5a; 19.3 says the given-up set is not minimal; 28.3,
  28.6 and 28.11 wording. The WolframScript gains the lost dev-edge
  conjuncts, a second step for the group, and replay-backed source cases.

- settle cancels on every release and the pickup order ([2c7f3f1](https://github.com/yohimik/dispat/commit/2c7f3f1794f7f94f9d099c77627693e1a7b634c9)) (by yohimik, Claude Opus 5.5)
  discharged asks every release tag, by ancestry, whether it shipped a
  unit before a cancel, so a stable release never revives a cancelled
  unit as a contribution; W171 reports what a cancel on a train kept, and
  13.5a, 10.1, 10.3 and vector 45 agree. Section 19.3 orders the pickups
  given up by dependent, then provider, reads "the order" as the run's
  fixed edges, takes back what closes no cycle, and allows counting a
  speculative frame's wait; records chained in advance follow the task
  graph. 28.3, 28.6 and 28.11 are made precise, E233 gets a row, and the
  WolframScript gains a cancel replay, the source side and the train
  gaps checker C found.

- move every prerelease train on a breaking change ([63785b8](https://github.com/yohimik/dispat/commit/63785b808fdcb9a638443bf04f0c407c92a6cfac)) (by yohimik, Claude Opus 5.5)
  A package never released stable kept the target initialVersion whatever
  arrived, and a depth-1 group at major zero under preserveMajorZero did
  not engage on a breaking unit. Section 11.4 now moves a train once a
  breaking unit arrives after its first prerelease, to the next minor
  under preserveMajorZero and to 1.0.0 without it, and lists exactly where
  a breaking unit moves nothing; section 13.9a engages the group so every
  member moves (#155, #156). The WolframScript checks both with
  falsifications; the engine conforms as an implementation without
  preserveMajorZero.

- state external executors and a frame's runtime ([f4b0fff](https://github.com/yohimik/dispat/commit/f4b0fff8456863a538a79b6611247cb73c9a729b)) (by yohimik, Claude Opus 5.5)
  Section 28.1 confines "no second worker product" to its own nodes and
  admits external executors through another transport, never beside
  choreographers. Section 28.11 states the optional profile as far as it
  is settled: authority, the signed offer over one committed tree, signed
  Git-ref evidence, pinned identities and deadlines, result verification
  and the local fallback; settlement, rewards and reputation stay outside
  the specification. The planning envelope fixes the runtime of every
  command-bearing part of a frame, a mutable tag resolved once by the
  orchestrator, as part of the frame's identity; vectors 57 and 58.

- keep a cancel in effect past the prerelease cut with it ([83b53c7](https://github.com/yohimik/dispat/commit/83b53c795c2414ea9bcf0f34190eaadabd9451d7)) (by yohimik, Claude Opus 5.5)
  discharged(P, C) now holds for a commit a prerelease of the train
  contains only where that prerelease was not cut with the commit already
  cancelled for P, and section 10.3 says a discarded unit stays discarded
  while it is in the pending window (#52a). Section 10.5, #52 and W171 now
  agree with sections 10.3, 13.4a and 13.5a that a cancel does not discard
  units a published prerelease carries. The WolframScript prerelease
  block checks the cancel against a train, with the literal Wfresh reading
  as its falsification, and pins the major-zero reading of 12.5 and 12.6.

- break 19.3 dev cycles, state signed edges and command window ([679ab5f](https://github.com/yohimik/dispat/commit/679ab5fb892fdc43f612ce9a0fc9a099063a95df)) (by yohimik)
  Section 19.3 now says that a provider on a cycle with its dependent that no
  edge of the publication or propagation order puts first supplies it no
  picked-up version and is not waited for; section 9.4 names the exception,
  13.1 and 13.11 say what remains, and vector 99d states the case. The
  normative WolframScript reading gained the vector and a conjunct pinning
  a pickup whatever brought its provider into the plan (checker C X4).

  Section 28 says that the signed graph carries each package's direct
  providers over every kind and its picked-up providers, and that the
  outcome waits are signed task edges (checker C X3). Section 28.6 states
  the command window as the engine keeps it: from the command's start, on
  the capture of its revalidation, a write before the start ending up in
  the artefact, and no window for a publication that leaves without its
  command (checker C X2, checker A N2 and N3). The folder block gained the
  revalidation as an event, such publications and foreign reverts after a
  registration closes: 1655 time lines exact, five new falsifications.

- look up claims and refusals first, admit signed, settle once ([3377410](https://github.com/yohimik/dispat/commit/3377410e244718a548a624f2b06c7452e7c0989a)) (by yohimik, Claude Opus 5.5)
  Checker A's round-7 findings on section 28.3, checked against the engine:

  3.3: the decision looked a proposal up among written refusals only, then
  judged the bound position, so an admitted proposal delivered again after a
  lost receipt (its own claim being a dependency event) read as one to refuse
  as stale, a signed refusal that proves it unaccepted. The engine answers
  with the receipt; the text now looks the identity up among claims and
  written refusals first, and the MUST applies to any other proposal.
  3.4: a written refusal is answered only once its event is durable, as the
  engine does and as a claim is. 3.2: the reader also requires that no
  earlier refusal event binds the claim's proposal (engine replay now
  checks it). 3.5: one reading of settlement: the first dependency event after
  the bound position admits the proposal when it is its own claim and
  otherwise overtakes it; "overtakes" replaces the third meaning of "fence"
  (C X11), and the older settlement sentences point to it. 3.8: a decline of
  a proposal that passes validation with no dependency event can starve two
  nodes (A: 8 rounds, none admitted); the engine never declines one, and the
  MAY is now a MUST in a run that signs the rule. 3.9: a join refusal is no
  dependency, like a claim refusal. C X11: the proposal ID is in the list of
  proposal fields and names one proposal; one reused with other fields gets no
  signed answer; a position's object identifier covers the record's
  signature; the unchanged-claim sentence names the node. Vector 56 gains the
  receipt, reuse, durable-refusal, join-refusal, reader and settlement cases,
  vector 55 is unchanged, and DESIGN-HISTORY records the reasons and the
  engine corrections.

- state which contributions survive a failure in 19.3 ([d451c72](https://github.com/yohimik/dispat/commit/d451c725e41786d1980934af2cfc9e6979fcb4bf)) (by yohimik, Claude Opus 5.5)
  The owner ruled on SPEC 19.3 (ruling A). A contribution is no cause of the
  dependent's own when its source failed or was blocked, or when every path
  by which it reaches the dependent over propagation.kinds passes a failed
  or blocked package the dependent depends on over publish.blockingKinds; a
  failed optional dependency cuts nothing and leaves the dependent its
  baseline. The prose lists the causes (fresh bump, exact Release-As, a
  channel change not propagated from a dead package, the version of a live
  direct provider it picks up, a surviving contribution), and run() defines
  ownCauses and blocks a package with none left where a blocking dependency
  died or a cause was lost.

  Vector 79 states its plan, feat(core)^^, and both runs: docs-site publishes
  naming ui's baseline, its version frame waits, and the resume releases ui
  and @acme/theme only. Vectors 70 and 80h and rows 91 and 100 say why; 13.11
  separates the closure from the path question. DESIGN-HISTORY records the
  problem, the three options, why A, and the engine change. This corrects an
  ambiguous rule under which vector 79 and row 100 already held, hence fix.

- refuse a claim as stale only when what it depends on changed ([73b0bcd](https://github.com/yohimik/dispat/commit/73b0bcdb60ccf71fa63da7a3a31220e1f1b6b100)) (by yohimik, Claude Opus 5.5)
  Section 28.3 refused every proposal whose expected ledger epoch was not the
  current head. Measured on the dispat engine with two one-slot nodes and
  sixteen independent tasks, that cost 2.25 to 2.44 proposals per accepted
  claim, all extra ones stale refusals of a task the same node then claimed;
  a 64-package sweep needed about 2.6 and a 512-package one 2.4.

  A claim's dependencies are now named: every signed event that names its
  task, every membership event that names its node, and every run-level event.
  The orchestrator may admit a proposal bound to an earlier position of the
  run that no dependency event follows; it validates it against the current
  state, charges capacity and budget one admission at a time and
  compare-and-swaps on the current head. A refusal at a later position is
  written to the ledger, a position from before the orchestrator's last start
  is refused, and the rule must be signed in the bootstrap so that a reader
  that does not implement it refuses the run before effects. Vector 56 is
  added, with a DESIGN-HISTORY entry naming the rejected alternatives. Vector 54's
  sentence that compilation and hybrid keep the earlier protocol now allows
  for a bootstrap that signs the dependency-scoped admission.

  verify-math.wls gains a finite model of the rule with nine broken variants,
  one of them the rule inverted. It was not run in Wolfram (no engine here);
  a Python mirror counts the same states (A new 39284, A old 78391, B new
  8883, B old 17274, C new 13778, C old 23053, every broken rule rejected),
  and Mathics 10.0.1 ran the block at reduced depth with the Python counts.
  verify.sh passes.

- let interpretation take input identity from pinned snapshots ([e61f493](https://github.com/yohimik/dispat/commit/e61f493f187d61e4b3c419620d01419b605b5ffd)) (by yohimik, Claude Opus 5.5)
  Section 28.3 now states that in interpretation, when the fixed graph has no
  native-writer task, each task's prepared input identity is the pinned
  source snapshot set of its input closure in the signed bootstrap, derived
  by every node from the envelope, with no separate preparation event; the
  claim proposal binds the digest of the node's independently derived
  complete bindings, and the orchestrator refuses a differing digest with an
  exact signed refusal before any claim is persisted. A graph with a native
  writer keeps the signed preparation event. Vector 55 covers the rule, its
  refusal under io-integrity and the native-writer case. The 28.9 mapping is
  unchanged (io-integrity already covers the refusal).

  A dated DESIGN-HISTORY entry records the rule and, as 28.1 requires, what
  this release candidate implements per mode, including that deferred
  canonical task references are designed and not implemented. Vector 54 and
  the deferred-reference text are not added.

  No quantitative statement of 13.11 changes, so verify-math.wls is
  untouched; it was not executed here (no Wolfram engine in this VM).
  verify.sh passes.

- overlap an owner's publish commands between exclusive records ([8f5e690](https://github.com/yohimik/dispat/commit/8f5e6900010c2d59f4a6557d2af7dd54f3e23ba5)) (by yohimik, Claude Opus 5.5)
  Section 28.6 serialized publication and recording within one owner, and the
  dispat engine implemented that as a chain of whole publish tasks. What has
  to stay serial is narrower: every write to the shared checkout that belongs
  to publication (admitted output sets, publication hooks, native records)
  and the record transactions. An implementation may now let the publication
  commands of one owner overlap within the publish budget, where each command
  runs between its own revalidation and its end with no such write in
  between, and where a revalidation after the command reports a changed
  relevant input outside the overlapping packages' folders as an io-integrity
  failure of a recorded publication. Fleets keep the section 27.2
  serialization.

  Section 28.3's lane sentence says an overlapping command is not a relevant
  writer of another package of its owner. Section 13.11 states the owner term
  as sum(x_i + r_i) + max(max(p_i), sum(p_i) / m_p) and the overlap floor
  max(p_i) + sum(r_i); Records and capacity says why re-taking the lane for a
  record forms no wait cycle. Vector 19 is rewritten and 19a added.

  The design's draft lane checks modelled records overlapping commands, which
  is not the reader-writer lane; the WolframScript additions instead
  enumerate every schedule the lane premises admit (1-2 publications,
  preparations in {0,1}, durations in {1,2}; 136 owners, 20816 schedules in
  the Python mirror, 0 failures; 1672 owners and 85.7 million schedules with
  three publications, 0 failures). verify-math.wls was NOT executed here
  (wolframscript is not installed); the owner must run
  wolframscript -file specs/ccme-spec/verify-math.wls.
  No existing check was changed.

- read a blocking provider's planned version in a version frame ([56b97d3](https://github.com/yohimik/dispat/commit/56b97d32f314e12116fc6265fc50ada3b7722daf)) (by yohimik, Claude Opus 5.5)
  Section 19.2a made every version frame that consumes a changed provider
  version wait for that provider's record, so under `build` and `none` every
  such consumer ran with the `publish` relation in duration. The frame may
  now read the provider's planned version before the provider's outcome is
  known where the provider's failure blocks the consumer under section 19.3
  anyway: the provider's relation is blocking, or every cause of the
  consumer is a contribution the provider owes it. Such a consumer whose
  provider fails is blocked with W194 and nothing it prepared or built over
  the planned version is published, so no rebuild is needed and vector 80b
  is unchanged. A consumer with a cause of its own still waits, unless an
  implementation rebuilds it through a task its compiled graph already
  holds.

  Section 13.11 states what the waiting frame costs, the one-provider
  saving min(b_1, p_0), and the work and span bound of the optional
  rebuild, with the witness where a rebuild ends later than waiting. The
  realisability paragraph names speculative frames as the ones that add no
  outcome edge. Vector 80f pins one edge with and without a cause of the
  consumer's own and under `publish`.

  verify-math.wls gains checks that build the waiting and speculative
  release graphs from their precedence premises: failure-free spans with
  the star and chain forms, the engine rule (speculation only where a
  failure blocks, so no rework and failures only remove publications), the
  rebuild bound and witness, the Min[b1, p0] saving by Reduce, and the
  timing fixtures' measured inputs on the six and wide graphs. The
  WolframScript file was not executed here (wolframscript is not
  installed); run `wolframscript -file specs/ccme-spec/verify-math.wls`.
  A Python mirror with the same bounds passed: 548 failure-free, 33,296
  engine-rule and 33,296 rework cases, no failure.

### Fixes

- record the continuation rule and four rule fixes in history ([a207efe](https://github.com/yohimik/dispat/commit/a207efe2f4321ea092947e9344d950c5d45bb533)) (by yohimik, Claude Opus 5.5)
  The feat that made an invalid continuation never cost its Result
  changed SPEC.md without a design-history entry. It now has one, dated
  2026-12-20 beside the other hand-off entries, with the correction that
  narrowed its refusal to a continuation naming the finished task.

  Four fix commits changed a rule of SPEC.md without the history: the
  speculative frame's bound on shared folders (19.2a, vector 80i), the
  order in which a continuation is decided, what readers check of a
  continuation's claim and which documents earlier readers decode
  strictly, and the held feed read's bound and page. Each extends the
  entry of the rule it corrected. The other fixes of that list only
  reworded or restated rules already recorded.

- name the finality that releases a pickup's lease ([678b773](https://github.com/yohimik/dispat/commit/678b77373e5b4ca99f053e51f9f42d300e56cd95)) (by yohimik, Claude Opus 5.5)
  Section 28.4 retains a pickup's physical lease until exact signed finality
  or Ack evidence settles it, without saying which event that finality is.
  It now says: the terminal or retry-ready event of the pickup's attempt,
  whichever receipt it names, a Result of its node or not, and the node
  keeps the lease where the ledger accepted from the pickup an effect other
  than the one that event names, which only a faulty first node writes.
  Section 28.3 says what follows for a node whose Result the first node did
  not answer and the ledger never accepted: it stops submitting it and that
  event releases the lease; a seal alone decides nothing, since the run is
  sealed only after that event. This makes explicit what exact signed
  finality already meant, which the engine now follows; DESIGN-HISTORY
  records why.

- state what the share counts and where its guarantee ends ([4ec1b09](https://github.com/yohimik/dispat/commit/4ec1b0978c00e9c120d174fc60c04fbe68169b53)) (by yohimik, Claude Opus 5.5)
  The share rule ended with a guarantee that is false beyond two one-slot
  nodes: with a third node, or a node of several slots, two nodes that
  finish tasks in turn can both be sent to one task, and a node of two
  slots can keep the head for a node running an older task. The rule also
  left its terms to reading: which claim it counts from, what a claim not
  yet final is, which nodes take part and in which order.

  The text now names the claim counted from (the latest admitted to the
  continuation's node before the finished task's claim, and what holds
  where there is none), ties the held capacity to the charge that the
  capacity rule releases, names the nodes (the signed executors of the
  first task, a listed executor that never joined included, and the
  continuation's node) and the share's order, and states the guarantee as
  a consequence for one-slot nodes with its limit: one refusal, never a
  second claim. Vector 61 separates the rule from one that never leaves
  a node out. The model's share block says it checks one node's choice,
  and the design history says what it does not model.

- count a held read's bound from when the first node sees it ([e30b3da](https://github.com/yohimik/dispat/commit/e30b3dad8b9244c941ba10a66f30e8fee4fc410f)) (by yohimik, Claude Opus 5.5)
  The held feed read's bound was counted from the moment the feed holds an
  event after the read's position; dispat counts it from when the first
  node handling the read finds that event, and answers with the events
  after the position up to a page's limit rather than every one.

- say what readers check and what a node does unsettled ([658ea1f](https://github.com/yohimik/dispat/commit/658ea1f8bd46bc441d7ef40d5f40e0cd839d952b)) (by yohimik, Claude Opus 5.5)
  A reader was said to check that a continuation's claim is the last event
  of its package settlement transaction; readers check that it names a
  package settlement, that only preparations lie between the two and that
  no dependency of its own lies between its bound position and the
  settlement. The rest, the transaction's one push included, is not in the
  ledger and rests on the trust a node places in the first node, as the
  text now says, with what a faulty first node could do with it.

  The text now says what a node that reads the ledger for its Result does
  at the head (submits again) and at the seal (does not settle it there),
  that a lease granted to a continuation whose identity the node finds
  wrong is released at the finality of the attempt it reports, and which
  documents earlier readers decode strictly and which leniently.

- derive a continuation's refusal only at a ledger head ([e86ba56](https://github.com/yohimik/dispat/commit/e86ba5676bb959c999a8c5d7619ddf889349e3b6)) (by yohimik, Claude Opus 5.5)
  A node may settle a continuation as refused where the ledger shows that
  its claim can no longer be admitted, but the text did not say where the
  ledger is read. A feed page can end inside a package settlement
  transaction, after the preparation of the continuation's task and before
  its claim; the rule would then refuse a continuation the next page shows
  claimed, leaving a claim without a runner until the pickup deadline. The
  engine derives the refusal only at a head. The text now says so, and
  "the claim binding it proposed" reads "the claim its continuation
  proposed". The pair model checks the rule at heads (it fires in none of
  the 12 states where the first node may still admit) with a negative
  control (it fires on all 8 prefixes that end just before a claim).

- say which continuations the first node refuses and when ([c11e1fa](https://github.com/yohimik/dispat/commit/c11e1fa61223527f5fef6741856389f3b6be95c3)) (by yohimik, Claude Opus 5.5)
  Section 28.3 said the first node refuses through the ledger a continuation
  that is "otherwise this node's valid proposal", but it refuses so only one
  that names the finished task and is otherwise this node's valid
  continuation, as vector 61 says; any other one it cannot validate as this
  node's continuation of the Result, a task the run does not have included,
  is answered as by a first node that does not decide continuations. That
  refusal is signed stale and derived from the ledger, since the Result's
  acceptance and terminal follow the bound position. A valid continuation
  that the ordinary claim rule does not admit is refused at the package
  settlement transaction's tip. A continuation is considered only with the
  accepted Result it accompanied.

  The continuation was said to be decided "only after" every earlier
  ordinary proposal; the first node decides it at the tip while such
  proposals may be undecided, as though after them: it never takes what
  they need, and the share is computed with their tasks still unclaimed.
  Vectors 61 and 62 say "decided" where a refusal signed stale writes no
  event, and vector 61 gains the unknown task and the refused Result.

- reconcile §28.3 with three hand-off engine corrections ([73af3a5](https://github.com/yohimik/dispat/commit/73af3a5d8f7098be9b89160f8be525be6b4e4b87)) (by yohimik, Claude Opus 5.5)
  - Readers check that a continuation's claim is the last event of a package
    settlement transaction and names its first event; which Result the
    continuation accompanied is not in the ledger, so only the node that
    sent it checks that the named settlement is its finished task's
    (isContinuationBindingValidLocked; the node's frontier check). Vector
    61 says so where A settles its continuation.
  - A node settling an unanswered Result from the ledger reads after the
    acceptance until it finds the attempt's decision, the ledger's head or
    the run's seal; DESIGN-HISTORY records the one-page read it replaces.
  - On a verification mismatch the node confirms its pending ref only to
    report the failed attempt; nothing of the task runs.
  - Vector 61: the continuation refused as busy behind two earlier
    proposals is written after T2 and MAY be signed as stale, as the
    engine signs it and the test accepts.

- say why an unproven polyrepo tag is no E333, and its cost ([219206c](https://github.com/yohimik/dispat/commit/219206c65c4bc7a646d4a01fa6d3b052caa02d72)) (by yohimik, Claude Opus 5.5)
  Section 13.4a leaves a release tag out where section 27.6 proves no
  revision of C's repository for it, while 27.6 otherwise fails with E333.
  The text now says why: such a tag is evidence that a release shipped C,
  not a boundary the plan applies (cancel.go releaseTagCommits leaves it
  out too). It also states the limit checker B named: a release that did
  ship C without a checkpoint or explicit tuple reads as not having shipped
  it, so a later cancel discards C as a source and may leave P a baseline
  its window does not explain (E195); recording the revision avoids it.

- restrict the folder mutants' equivalence to one package ([780f746](https://github.com/yohimik/dispat/commit/780f746180133c7c2dde1b2a96172ffb7e5afe6a)) (by yohimik, Claude Opus 5.5)
  The Z14 comment in verify-math.wls said four folderCheckRun mutants are
  "equivalent to folderSpec under the text". That holds only for a folder
  held by one package whose registered writers and command run one after
  another; with a shared folder each mutant differs from folderSpec (checker
  B's counterexamples), so shared folders are now listed as unmodelled for
  all four, and the argument is called an argument, not a proof. Comment
  only: no check changed.

  Section 19.2a says "contains" where a folder holds another package's
  folder (the held folder is now its own term), and row 99f names the build
  wait it means: a's build waiting for b's under b's build relation.

- take given-up versions back in one 19.2 order ([46451f0](https://github.com/yohimik/dispat/commit/46451f08d8022c888ae959105551ca5e5840f147)) (by yohimik, Claude Opus 5.5)
  Section 19.3 said versions given up are taken back "in the same order"
  after naming two orders (the passes, and 19.2's order within each). The
  engine (restoreDeferredPickups walks the waits once) and the model take
  back in one 19.2 order of dependents and, for one dependent, of their
  providers, the two passes taken together; the readings publish different
  ranges in 16 of 33,344 two- and three-package cases. The text now names
  that order.

  The model pins checker B's own-mixed three-package case (given up:
  2 <- 1 and 3 <- 1) and gains devPassTakeBack, a take-back in the order of
  the passes, as its falsification (it keeps 1 <- 2 and 3 <- 1 given up).
  All four dev-cycle checks re-run and pass; the three-package check ran in
  four parts of 128 cases (10, 21, 30, 47 s) to stay within the call limit.

- name the leniently read documents and bound the held read ([14072f4](https://github.com/yohimik/dispat/commit/14072f4bc9c17ef3332dac0cbcb85e3817e8d857)) (by yohimik, Claude Opus 5.5)
  Section 28.3's rule that a later field needs a new coordination protocol
  version named only what ledger and feed readers decode strictly. Earlier
  readers decode the bootstrap, assignments and their frames, notices and
  acknowledgements without refusing unknown fields (the engine comment in
  choreography_distribution_policy.go); the text now says so, which is why
  a frame's runtime is bound under protocol 5.

  The held feed read now holds only a read that asks to wait for new
  events, for at most the documented bound counted from the moment the feed
  holds an event after the read's position, and answers every event after
  it, hiding none (choreography_return_wait.go: 150 ms, wait requests only).
  Vector 56's held read is conditional on the preparations being written in
  the bound. Protocol 4 is named where the pinned identity is bound.

- state how a node settles a continuation from the ledger ([fb0aa56](https://github.com/yohimik/dispat/commit/fb0aa562fe55b43b3c6d9441593ee22b9f7fbba3)) (by yohimik, Claude Opus 5.5)
  Section 28.3 now names what the engine does where the text was vague or
  wrong. The ledger shows that no package settlement follows a Result's
  terminal where that terminal carries its package's outcome or its task
  has no package (the frontier's own criterion). A node reads the claim at
  a ledger head at least as new as the one that showed the settlement, so a
  page cut inside the transaction releases nothing it claims. A mismatched
  granted continuation is reported as an attempt failed before its inputs
  under io-integrity, the retry rule deciding. A hold that ends while the
  claiming transaction is pending ends unsettled, not refused.

  Vector 62 allows both recoveries: a recovered first node answers the
  resubmission, or recovery closes the run; either way at most one
  acceptance, terminal, settlement and claim, and no command twice.
  DESIGN-HISTORY corrects "every Result whose acceptance is durable can be
  settled" (true only for the two-transaction path) and names the liveness
  gap of the singly written fallback. Two model labels say what their
  controls show (c17 lease count, c19 acceptance alone); re-run, both pass.

- claim only what the share rule keeps from other nodes ([7dce7c3](https://github.com/yohimik/dispat/commit/7dce7c365c6f1a28194d388353e8dce53f6a2b7a)) (by yohimik, Claude Opus 5.5)
  Section 28.3 said a continuation's share "never takes an idle node's
  share". The one claimable task a settlement makes ready may be another
  node's share at the tip; it is admitted because no node could propose it
  before the transaction that settles the continuation's own Result. The
  text now claims only what holds: the share alternative never takes a task
  the share assigns to another node and not to the continuation's node.

  The model's share check restated the naming rule. It is replaced by a
  property over the two-node fork the block defined and never used (first
  nine levels, 375 states, 40 admitted continuations; a continuation naming
  any ready task breaks it), with the 40 enumerated cases where the single
  readied task is the other node's share counted. The one-node fork and its
  part of the fairness check are dropped; settleShare's comment says why it
  equals settleShareOf for the models' nodes and tasks.

- count earlier proposals together in the busy rule ([b3028c6](https://github.com/yohimik/dispat/commit/b3028c69b29af5e9256f8bb9d81bb99f4892e026)) (by yohimik, Claude Opus 5.5)
  Section 28.3 wrote the busy rule per proposal: two earlier undecided
  proposals that each leave room for a continuation, but not together, let
  the continuation in and one of them lose its claim. The engine sums them
  (earlierClaimArrivalsLocked); the text now says the undecided earlier
  proposals "together need" the capacity, and that the arrival order holds
  for ordinary proposals only: of two continuations for one task, at most
  the one whose package settlement transaction is written first is claimed.

  The model gains an enumeration with two earlier proposals (80
  configurations, 30 schedules): it passes with the summed rule and its
  negative control, the rule read per proposal, fails in 13 configurations.
  Vector 61 gains the two-proposal case; DESIGN-HISTORY records both.

- say where a polyrepo tag is read and check the dev-cycle give-ups ([63bbadf](https://github.com/yohimik/dispat/commit/63bbadf00c7b7f53c7e5bb8820140d0efbcaa9c1)) (by yohimik, Claude Opus 5.5)
  Section 13.4a's shippedBy read every release tag by ancestry without
  saying in which history; the engine reads a polyrepo package's tag in the
  unit's repository, at its own commit where that repository owns the
  package and otherwise at the revision its checkpoint proves there. The
  section says so, says that a group member reads its own tags alone, and
  vector 29 of section 27.10 states the control-repository case.

  The section 19.3 WolframScript checks had no version stage and no build
  wait, so #99e and #99f were pinned by engine unit tests alone. A model of
  the give-ups now plans both, the first pass and the manifest-order case,
  and runs 576 two-package and 512 three-package cases for the two
  properties the text states (Mathics PASS, 33 s and 127 s). Ordering by
  provider, one pass or no take-back misplans; no take-back also fails
  both. The normative-reading comment says what conjunct 21 alone pins.

- say that a command's folder leaves out the packages nested in it ([5d78ed3](https://github.com/yohimik/dispat/commit/5d78ed370e34f3fd375de835d1059e82777e960e)) (by yohimik, Claude Opus 5.5)
  Section 28.6 gave a changed path to the package with the deepest folder
  that holds it, but its sentences on a running command's window spoke only
  of the command's folder, and the engine kept and took that folder whole,
  nested packages included (verification pass 4, F4-KEEP-1): a nested
  package versioned while the outer command ran was built without its
  version edit, or published before E234 reported it. Section 28.6 now says
  once that the folder a package's writers write, keep or take is the one
  it holds, without the folders of the packages nested in it; section
  28.3's capture sentence names it, and section 19.2a's case for a nested
  speculative stage no longer leans on the outer window. Vector 19h states
  the nested case, both orders, a root host and three levels.

  The WolframScript folder checks had one folder. A new check enumerates a
  host, a nested frame, a capture and a foreign write (525 time lines,
  Mathics PASS); keeping or taking the host's whole folder, or reading its
  own path live, fails. The block now says why checker C's four folder
  survivors (Z14) are equivalent to the rule under the text.

- decide the poset width without graph builtins ([8110777](https://github.com/yohimik/dispat/commit/811077701ca07daea285034f4847fe07115a479c)) (by yohimik, Claude Opus 5.5)
  TransitiveClosureGraph and EdgeQ do not exist in Mathics, so the width
  was 1 for every graph there: the reverse-labelled width check passed
  vacuously and the bounded-width span check failed. The reachability
  closure is now computed by the file itself; both checks pass in Mathics
  over 75 DAGs and 3,282 schedules. The header names the symbolic checks
  that need Wolfram proper.

- give up only the dev-cycle pickups whose waits close a cycle ([04b10ab](https://github.com/yohimik/dispat/commit/04b10ab7906e63be37e44b1d720ef1cd50983ba0)) (by yohimik, Claude Opus 5.5)
  Section 19.3 now gives a picked-up version up only where a wait it causes
  lies on a cycle with the run's order that the order does not close by a
  path of its own, greedily in the plan's order, and a dependent that gives
  one up keeps the provider's pre-run version whenever the provider
  publishes, as sections 9.4 and 19.5 and the reconciliation comment now
  say. #99a and vector 100a state the E233 refusal of the builds, and the
  section 15 citations name rows, not vectors.

  The folder block's close admits the registered content only for a path
  written after the read, and a build reading during a command reads the
  revalidation's capture; a two-foreign-write family of 878 time lines and
  two falsifications are added. Section 28.3 names the reused-ID answer
  after lock loss and compares content in its stored form; section 28.6
  states the deepest-holder rule for commit.include paths and ahead
  preparation. A new check pins section 11.4: a breaking change arriving
  mid-train moves the whole train and resets its counter.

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

- scope the proposer's proposal-ID rule to its task ([b3eb8d8](https://github.com/yohimik/dispat/commit/b3eb8d85d59356f25581ca9314a3d07b5110856d)) (by yohimik, Claude Opus 5.5)
  Checker C (round 9, the N8 remainder): section 28.3 said that a node gives a
  proposal ID to no other proposal at all, while the orchestrator's lookup, a
  ledger reader, vector 56 and the claim block of verify-math.wls compare IDs
  only among the claims and refusals of the proposal's task. An ID reused for
  another task was therefore against the text yet neither refused nor rejected.

  The engine decides which reading is right: a node's proposal ID is
  sha256(kind, run, task, attempt, bound state) (returnProposalID), the broker
  and the receipt index look a proposal up on its task's branch, and the replay
  verifier checks reuse per task. IDs are meaningful per task, so the
  proposer's sentence now says "no other proposal of that task" and that IDs
  are compared only among a task's claims and refusals; the engine's IDs are
  distinct across tasks anyway. DESIGN-HISTORY records the change. verify.sh
  passes; the block needs no change.

- state the signed graph's reach and a blocked task's skip ([13fc0d6](https://github.com/yohimik/dispat/commit/13fc0d6a6916692efd40b89d6e2ba113ef9da8f2)) (by yohimik, Claude Opus 5.5)
  Section 28 now says that the signed graph carries the edges of every
  workspace package section 19.3's walks can cross, released or not (vector
  104), so every node decides a block over the full graph as the first
  node's executor does, and that a task the shared policy blocks before any
  claim settles its package as blocked with W194, not failed.

  The two equivalences among the optional WolframScript checks of section
  13.11 are written with And, Or and Not instead of Equivalent, which means
  the same in Wolfram and which Mathics's FullSimplify leaves unevaluated.
  The design history records both.

- exercise MUST admit, forgotten claims and decrease guard in claim block ([6ebd0fd](https://github.com/yohimik/dispat/commit/6ebd0fd589fe2920f8fefbe9918e074c09d0f0e4)) (by yohimik, Claude Opus 5.5)
  Checker C (round 8): the new MUST-admit property was exercised by no variant,
  and a rule that declines in writing every proposal bound to an earlier
  position passed the whole search with it switched off (N3); a restart that
  rebuilds refusals but forgets claims was rejected by one schedule and only at
  B's last level (N4); four variants had one rejecting property in the search
  (X12); the reader did not test proposal-ID reuse (N8). Checker B: removing the
  capacity-decrease guard was seen only at C's committed depth. Checker A: name
  what the variants that reach no safety property break, and the crash windows.

  Added: variants decline-earlier and restart-forgets-claims (24 in all); a
  property that a written refusal names a reason validation on the current
  state gives (with MUST admit, two search paths for decline-earlier); a
  property that no proposal is refused in writing twice (a second search path
  for restart-forgets-refusals); a restart allowed once any proposal is decided
  (restart-forgets-claims rejected at depth 4 in B, A and C, restart-floor at A
  5); a reader test for proposal-ID reuse with a reader case (ids per proposal);
  schedules for a capacity decrease below the node's claims (the guard, now one
  function the search and the schedules share), for a crash after a durable
  refusal event and before its answer, and for an admitted proposal and a
  written refusal delivered again after a restart (30 in all). The comment
  names the eleven variants that reach a safety or permanence property, the
  real consequence of the others (a wrong signed answer, a lease held, lost
  progress) or that they are conventional, why four stay single-property in
  the search, why the canonical scan is the text's list, the depth margins,
  that the reader's ID, position and refusal tests are observable only in the
  reader cases, the crash windows and the one restart.

  Measured: Python mirror B 34,394, A 90,053, C 38,482 states (expanded 8,209,
  19,589, 6,542) and the twelve asserted outcome counts; every variant rejected
  by at least two schedules, again with each rejecting property off, and by the
  search. Mathics 9.0.0 in the owner's VM (block verbatim but for the depth
  constant and the iteration-limit preamble): at reduction 3 every count,
  schedule count and search result of all 24 variants equals the mirror's
  (twelve slices; the two variants the decrease schedule adds to re-run after
  it); at reduction 2 the true rule's counts equal the mirror's (A, then B and
  C); with the decrease guard removed the block fails at that schedule.

- make claim MUST admit hold the lock, name proposal-ID reuse for readers ([3f61ceb](https://github.com/yohimik/dispat/commit/3f61ceb7e004d7e56f61e558cb7bb2a43679aa28)) (by yohimik, Claude Opus 5.5)
  Checker A (round 8): after lock loss the orchestrator "accepts no new claim"
  (section 28.6), yet section 28.3 said a signed run MUST admit a proposal
  that passes validation, and holding the lock is not in that validation. The
  MUST now binds an orchestrator that holds the run's lock; after the loss it
  makes no new decision and answers only proposals it decided before, as the
  engine does (pinned in the lock-loss test).

  Checker C (round 8, N8): a ledger reader also rejects a claim under a
  proposal ID that an earlier claim or refusal event of its task binds with
  another digest, and the lookup's reuse rule is scoped to the task, as the
  engine checks it. Vector 56 states both. DESIGN-HISTORY records the lock
  condition, the reader test and the model's new properties and variants. The
  two section 28.3 paragraphs and vector 56 were reflowed.

- model trusted folder writes and pin the picked-up provider's plan ([1247563](https://github.com/yohimik/dispat/commit/12475634e9fb0e9774d98dca0dd735e23d3fae9e)) (by yohimik, Claude Opus 5.5)
  A new Wolfram block models what a revalidation may report in another
  package's folder: a command, a group member's frame and a restoration in
  turn, the read and one foreign write anywhere, a check at every moment.
  On 856 time lines the registration rule of SPEC 28.3 and the command
  window of 28.6 report exactly the foreign writes that persist; captures
  around the frame, a command's folder read as at its start, and the
  folder left out after the command each misreport a pinned time line.

  The normative 19.3 check gains two conjuncts: a picked-up version is a
  planned provider's, and the plan comes from the owed pairs, not from
  reachability.

- recognise trusted folder writes by registration, not captures ([46d94a8](https://github.com/yohimik/dispat/commit/46d94a8a952fd101c61554210cb401151d47bbb5)) (by yohimik, Claude Opus 5.5)
  SPEC 28.3 recognised the run's own writes of a package folder from two
  captures around the writer, so a foreign write landing while a
  restoration or a group member's frame ran was taken for the writer's,
  and a check between the writer's write and its closing capture reported
  the legitimate write. A restoration and a frame's native step now
  register each path and the content they will leave before they write; a
  path counts as theirs only while it holds that content, or, while the
  registration is open, what was expected before it. Anything else is
  foreign whenever it landed. A frame's scripts register nothing.

  A publication command is a script, so 28.6 attributes to it what changes
  in its folder from its revalidation to its end, and says plainly that a
  write landing there meanwhile is not detected. A revalidation takes the
  paths the command changed, or all of them where its build read the
  folder later, for the command's, and expects what it left afterwards;
  the check after a command compares overlapping publications' folders by
  the same rule instead of leaving them out, and compares record files,
  since no record lands between a command's two revalidations.

  Vectors 19f and 19g gain a foreign write during the writer; 19f says its
  build consumes no version of ui, as 80b's does not. A publication that
  leaves without a command frees its recording capacity and the lane too.
  DESIGN-HISTORY records the round and the engine changes it asks for.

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

- model receipts, reader identity tests and capacity in the claim block ([8bde8a0](https://github.com/yohimik/dispat/commit/8bde8a033df6f33be4633d788abefb37af553f21)) (by yohimik, Claude Opus 5.5)
  Checkers A, B and C on the round-3 claim block: the block never decided an
  admitted proposal again (hiding A 3.3); two lookup mutants, keyed by task
  and node or made after the stale test, passed every schedule (C X12); the
  reader's position test could not be observed (B M3); dropping the
  node-capacity check with its property passed the search (B M4c); and five
  variants had one rejecting property in the search.

  The rule's lookup now covers claims and written refusals; admitted
  proposals are delivered again in the search and must get their receipt; no
  other proposal may get a found answer; where no dependency event follows, a
  proposal a refreshed one would be admitted for must be admitted (the text's
  new MUST, a second search property for refusal-is-dependency and
  restart-floor); the reader also rejects a claim of a refused proposal; no
  state may exceed a node's admitted capacity or the budget, apart from the
  decisions, and a capacity decrease no longer falls below the node's claims
  (C's modelling liberty, 6 states of C's last level). Six reader cases
  observe each of the reader's tests. Six schedules were added (an admitted
  proposal again, with and without a restart; a written refusal again after
  its node's membership event; a node's refreshed proposal after its
  refusal, with and without a restart; a second restart-floor case), and
  three variants (lookup-refusals-only, lookup-by-task-and-node,
  lookup-after-stale), 22 in all, each rejected by two schedules with no
  exception, again with each rejecting property switched off, and by the
  search; the comment states the search margins and matches the code.
  claimCount no longer uses Flatten.

  Measured: Python mirror B 28,338, A 74,804, C 37,200 states and the twelve
  asserted outcome counts (admitted again 10,681); every variant rejected by
  the search. Mathics 9.0.0 in the owner's VM (block verbatim but for the depth
  constant and a raised $IterationLimit): at reduction 3, in eight slices, and
  at reduction 2 for the true rule, every count, schedule count and search
  result equals the mirror's; the FAIL branches for a missing second path, a
  variant search timeout, a message in a run, a main rule failing only the
  search, the reader position test removed and B's M4c each exit 1.

- pin the picked-up version with depth and split the span checks ([c595efd](https://github.com/yohimik/dispat/commit/c595efd093bde3b8205d76d44a8edefe32397d1b)) (by yohimik, Claude Opus 5.5)
  The 19.3 model gains a set of owed pairs, so a propagation depth can be
  stated, and the normative check pins the picked-up version at three
  packages with depth (SPEC 19.3's example) and over an optional edge at
  four; the comment no longer claims the cause changes nothing below four
  packages. The edge-kind loop and the model comparison say they test
  consistency, which checks pin the readings, and why the loop stays at
  three packages.

  The span-lane check is split in six parts, each well within the time
  bound under Mathics, and the enumeration tests the gating and an
  unrecorded slot before it places records. New parts: spans that open
  before the commands, where the bar on spans decides, and a publication
  withheld after its revalidation, whose span ends where it leaves. Two
  \[Equivalent] operators become Equivalent, which Mathics parses.

- end a span that runs no command and trust the run's folder writers ([4d05a3b](https://github.com/yohimik/dispat/commit/4d05a3b9bc27449b84a4dc6210a2a970de0c2ec2)) (by yohimik, Claude Opus 5.5)
  A publication withheld by its revalidation, failed, cancelled or stopped
  before its command never ended its span by the letter of 13.11 and 28.6,
  so every revalidation it overlapped waited for ever and the owner's lane
  stopped. Its span now ends where it leaves its shared hold, freeing its
  slot where it holds one, as the engine's publish task already does. The
  span's start agrees with the lane's downgrade after a preparing write.
  28.6 states what the two revalidations compare (the build's read, then
  the first revalidation's), why record files are left out, and that a
  running command's folder is read as it was when the command started.

  28.3 and 28.6 state the engine's trusted writers of a package folder:
  the publication command, the restoration of a failed or blocked
  package's folder, and a group member's sign or version frame. Vectors
  19f and 19g show the last two. A group member's frame write during an
  overlapped command is no longer reported in some schedules and not in
  others: it is the member's own in every revalidation (vector 19e). The
  engine's revalidation after an overlapped command does not apply this
  yet.

  Vector 19e's start was wrong: under the lane C starts at 4 and the three
  end at 6 under either slot discipline. Records and capacity loses three
  slips. DESIGN-HISTORY: "6 with or without the order" holds in the lane
  and, without the lane, only with the slot held to the record; the
  benchmark's excess falls with the budget, so it is no fixed cost; a new
  entry records the round.

- state the picked-up version and the channel change in 19.3 ([5abd732](https://github.com/yohimik/dispat/commit/5abd732eb6e4d4df0aba24d50a445a7208bfd332)) (by yohimik, Claude Opus 5.5)
  The owner keeps the version a package picks up from a live direct
  provider as a cause of its own. SPEC 19.3 now says what that version is
  (a direct provider's new version, over any edge kind, that the manifests
  take up, released in this run or owed as a catch-up) and that it counts
  whatever brought the provider into the plan, with the depth example the
  checkers found: theme -> ui -> core, the default depth 0, feat(core)^^
  and feat(ui) in one run, core fails, and theme proceeds on ui's new
  version. run() defines pickedUp and channelSource. A channel change is
  carried by its unit, not by the packages between, so only its source's
  failure loses it; the text now says so. 19.2a drops its wording from
  before the ruling.

  DESIGN-HISTORY: the claim that the picked-up version changes nothing
  below four packages held only without depth, and is corrected; the
  second run of vector 79 also releases @acme/theme; the reason for ruling
  A is the role of publish.blockingKinds, not a version that would not
  exist.

- carry refusal permanence in the claim model's rule and assert its counts ([7643b40](https://github.com/yohimik/dispat/commit/7643b40a7d96346a6de5962ea6e9cda21ee96ea0)) (by yohimik, Claude Opus 5.5)
  Checker C found that the claim block's decision function admitted a proposal
  already refused in writing, the schedule runner's replay branch supplying the
  expected answer, so a restart that forgets written refusals passed every
  schedule and the search. The rule now does the engine's identity lookup
  before judging, written proposals are delivered again in the search, and the
  harness has no replay branch of its own; four variants were added
  (restart-forgets-refusals, restart-forgets-node-marks, restart-floor,
  no-node-capacity), nineteen in all.

  Other changes from the review: the preparation signed at the decision is in
  the ledger the properties read, so it needs no exemption; the reader checks
  that the bound position is one before the claim, with an explicit range
  instead of Take with an empty span; a restart follows a written refusal as
  well as a stale one; configuration C admits node 1 with no capacity, so a
  node-capacity refusal is written from depth 2 (1,234 times, against 8 at the
  last level before) and refusal-is-dependency is reached by the search at
  depth 4; nine schedules were added (node capacity, a drain and a membership
  event before a restart, a written refusal across a restart, a foreign
  position as the ledger grows, a preparation at the decision, run stopping
  after an admission, a proposal bound before the restart head). Every variant
  is rejected by two schedules (restart-floor by its one case), again by the
  schedules with each property that rejected it switched off, and by the
  search. The state and outcome counts are asserted; a depth reduction is
  printed and one that leaves a run no depth fails; the PASS line no longer
  splices a Sequence into If; results are computed in statements that print
  nothing, clear of the Mathics Check-after-Print defect, and no local copied
  from another variable is changed in part.

  Measured: the Python mirror counts B 28,338, A 74,804, C 37,206 states
  (7,513, 17,926 and 6,471 expanded) and the eleven outcome counts the block
  asserts, and rejects every variant in the search. Mathics 9.0.0 in the
  owner's VM, run on the block verbatim except for the depth constant and a
  raised $IterationLimit: at reduction 3 the schedules pass, B 399, A 704,
  C 125 states and the outcome counts equal the mirror's, and each variant has
  the mirror's schedule count and search result (five slices of 84 to 101 s);
  at reduction 2 the true rule gives B 1,857, A 3,856, C 987 and all eleven
  outcome counts equal to the mirror's. A reduction of 6, a broken main rule
  and a count mismatch each print FAIL and exit 1.

- name what keeps a claim refusal final and require the restart rebuild ([65f1eea](https://github.com/yohimik/dispat/commit/65f1eea1c05c9185ad2e35d753818d9bf2ca82ae)) (by yohimik, Claude Opus 5.5)
  Checker C's round-6 review of section 28.3 found the dependency-scoped claim
  rule's text inconsistent in seven places (W1 to W7); each was checked against
  the engine before the text changed.

  W1: the restart fallback (an orchestrator that does not rebuild its marks
  refuses as stale every proposal bound before its first write) contradicted
  vector 56's unconditional restart case and the written decline of a proposal
  no dependency follows, and its floor, which included the restart head, kept a
  quiet run from moving. The engine always rebuilds by replay, so the rebuild is
  now required (MUST) and the fallback is gone; the model's restart-floor
  variant shows that a floor below the head is rejected as well.

  W2: "a claim refusal changes no state" is replaced by what it changes: nothing
  another proposal's validation reads; a pinned-identity refusal only removes
  its node from the admission-deadline count (the engine's finallyRefused is
  read only by no-claim expiry). The pinned paragraph's "refused at most once"
  was not what the engine does: a proposal the node had sent before the refusal
  is decided on its own. Vector 55 says so.

  W3: the identity that keeps a written refusal final is named: the proposal ID
  and the digest of its exact fields, which the refusal event binds; the
  decision looks it up first, and the restart rebuilds that index with the
  marks (the engine's refused map, rebuilt in ledger replay, consulted by
  LookupReceipt before the judge).

  W4: the two stale refusals without an event of their own are explained: a
  preparation signed at the decision is written before the answer and is the
  dependency; a position is the object identifier of a signed record, which no
  proposer can compute before it is signed, so a non-position never becomes one.

  W5: the ambiguous-reply and new-lease sentences now name the same three
  settlements (receipt, refusal, fence), the dependency event being a fence,
  and the node's settlement sentence is scoped to a signed run, with the fence
  of an unsigned run stated. W6: the reader sentence and vector 56 now give the
  same test (a position of the same ledger before the claim, no dependency
  between, replay validation). W7: the feed list names the queue fence apart
  from the claim refusal, and the unrelated-join sentence is conditional on an
  unsigned run. DESIGN-HISTORY records the rebuild, the identity and the cost
  of a written decline.

- check the ruled reading of 19.3 in Wolfram ([93af064](https://github.com/yohimik/dispat/commit/93af064b1d05fa2ca5a1976801e64bd9630c5cba)) (by yohimik, Claude Opus 5.5)
  Name "kinds" as the normative reading of SPEC 19.3, add the version a
  package picks up from a live direct provider to it, and keep "run" and
  "path" as non-normative comparisons. A new check confirms the normative
  reading on vectors 70 and 79 as the workspace states them, rows 91 and 100,
  and the four-package case where the picked-up version decides; the vector
  check drops its "not a confirmation of vector 79" label now that the
  vector states its plan. Below four packages the added cause changes no
  outcome, so the edge-kind loop and the model comparison stand.

- model spans that open before the command and pin run()'s filling ([ac8fdb3](https://github.com/yohimik/dispat/commit/ac8fdb3d433516693be056b062d8c920bb63ebd0)) (by yohimik, Claude Opus 5.5)
  The gated lane model of round 3 had no gap between a span's start and
  its command and no slot held while waiting, so it could not see the
  deadlock of the round-3 sentence. It is replaced: a span opens at or
  before its command, the order bars new spans (28.6) or, as the
  falsification, commands (the round-3 sentence), and the budget slot is
  held over the command or from the span to the record (the engine). It
  checks that 1, 2, 1 at budget 2 ends at 6 with spans opening at the
  command under either slot release, at 5 where all three spans open at 0
  and the slot covers only the command (the waiting publication's command
  is admitted), that barring commands then admits no schedule within the
  serial horizon 7, and vector 19c's 5 and 7 under the engine's slot. The
  clause and inequality that decided nothing are gone, and the comment
  says that touching spans do not overlap.

  The publish check compared two spans of one edge list; it now compares
  the speculative graph with the publish wait against the relation
  table's closed form b0 + p0 + b1 + p1, which can fail. The "run" reading
  no longer claims to be run() literally: its comment says how it fills
  the undefined ownCauses (a contribution counts only from a source that
  neither failed nor was blocked, along a path avoiding the bad set), and
  checker C's two smallest cases now pin that filling.

  Mirror (scratch, checker C's translation extended): 26 checks pass, 77
  must-fail mutants fail (among them barring commands, no slot, the two
  other fillings of ownCauses, build's saving under publish), the span
  lane agrees with an independent timed model on 32 owners. The new code
  copies no part of one local into another and uses only constructs
  already in the file. WolframScript was not run.

- tidy the round-3 wording the checkers flagged ([de319e5](https://github.com/yohimik/dispat/commit/de319e5b59b57dfc8b02c45ca071d83c7fafcc73)) (by yohimik, Claude Opus 5.5)
  - 19.2a gives the reason for the second direction of vector 80i: where
    a consumer's folder holds or shares another package's, restoring it
    after a block would reach that package's files.
  - Vector 80h's title no longer says "a speculative consumer", and it
    states that both edges are of a blocking kind, which outcome (1)
    needs under run()'s reading.
  - The pinned-identity refusal cited 28.4 for a rule that is in 28.3's
    admission paragraph; it now points there, and says the refusal is
    written as a ledger refusal event like every refusal that is not
    stale, which is what lets a restarted first node read it back.
  - The glossary's "lacks a record" now matches the registry ("an
    incomplete record").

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

- make the claim check test what section 28.3 now says ([abff8fb](https://github.com/yohimik/dispat/commit/abff8fbe63ddb6afea7a37199c1aa68ae8c55468)) (by yohimik, Claude Opus 5.5)
  The independent checks found that the claim block's properties could not
  tell several wrong rules from the right one: a claim event that does not
  move its task's mark, run stopping that is not run-level, and a written
  refusal that is no event all survived every run, and two variants were
  rejected only because the model gave a mismatch no answer. It also never
  refused a position of no ledger of this run, node capacity never bound,
  configuration C had no refusal at all, and B never claimed its second task.

  The block now keeps the ledger as a list of events, and its properties use
  one canonical reading of the dependency list, independent of the rule
  under test: a proposal the text says must be refused as stale is; a
  decline of any other one is written; a written refusal is an event; every
  admitted claim is accepted by the reader rule; the node's feed rule never
  settles an admitted proposal as refused; with the earlier refinement,
  permanence, safety and old-rule checks. Twelve scripted schedules cover the
  cases of vector 56, including the head-bound refusal delivered again,
  another node's refusal of the task, a foreign position and a restart that
  rebuilds the marks. Configurations: B, a chain whose successor needs
  preparation (depth 6, 28,338 states); A, budget 1 (depth 6, 74,477); C,
  capacities 2 and 1 with a capacity decrease, budget 2 (depth 5, 36,452).
  Each outcome the checks rely on is asserted to occur. Fifteen broken
  variants are each rejected by a schedule, and all but one by the search
  (refusal-is-dependency needs 179,631 states to be reached there). The old
  start mode is gone: a run's rule never changes between processes. The
  frontier is built with one Flatten instead of a quadratic Join, and
  claimDepthReduction at the top of the block lowers every depth for an
  interpreter run.

  Not run in Wolfram (no engine here). The Python mirror
  ($HOME/scratch/c3b/r2/claim_model.py) passes with the counts above and
  rejects every variant; Mathics 10.0.1 ran the block with a depth reduction
  of 3 and matched the mirror's counts (B 399, A 704, C 127 states; 18
  later-head admissions, 12, 6 and 28 stale refusals by membership, run and
  position, 2 restarts). verify.sh passes.

- state the claim rule's refusals, dependencies and restart exactly ([1a91ea7](https://github.com/yohimik/dispat/commit/1a91ea7ff83c75f933fbdd51f6edad767494d243)) (by yohimik, Claude Opus 5.5)
  Two independent checks of today's dependency-scoped claim admission rule
  (section 28.3) found the text weaker than the engine and the check:

  - A proposal bound to the current head and refused for capacity, budget,
    readiness or stopping needed no event, yet after an unrelated event it
    became a proposal bound to an earlier position that nothing it depends
    on followed, and could be admitted. Every refusal that is not stale is
    now written, whatever position the proposal is bound to, and so is a
    decline of a proposal no dependency event follows; a stale refusal
    needs no event because its dependency event stays after the position.
  - The MUST sentence parsed so that a position followed by a dependency
    event was one the orchestrator could identify. It now names two
    conditions: a position that is not one of the run's ledger, and a
    position that a dependency event follows.
  - "A position it wrote or read since it last started" had three readings.
    The positions are a function of the signed ledger, which a restarted
    orchestrator replays: it rebuilds them and decides as before, and one
    that does not must refuse every proposal bound before its first write
    after the restart. No restart event is added.
  - The dependency list now classes every event kind of the 28.4 feed: an
    event names a task, the membership or the run; a settled package
    outcome names the task that settled it; a claim refusal is not a
    dependency, since it changes no state and would otherwise make another
    node's proposal for the same task stale. The list decides staleness and
    what a reader accepts; safety rests on validation at the current state.
  - The membership epoch a proposal binds is its own node's; the reader
    accepts a claim in addition to the replayed validation; a node settles
    a proposal by its receipt or signed refusal reply (final), a refusal
    event binding it, or the first dependency event after its position that
    is not its own claim, and run stopping settles every one still open;
    the refusal of a run is named under execution-configuration and a later
    reader refuses to read or reconcile it; 28.4's unrelated-join sentence
    says what a signed run does; vector 55's refusal is written; vector 56
    gains the head-bound replay, another node's refusal and the restart.

  The DESIGN-HISTORY entry gives the real reason refusals are written and
  replaces the stated floor rationale, and its status now says that it
  supersedes the protocol statement of the pinned-input entry of the same
  date.

- model 19.3's run() and the revalidation order in Wolfram ([09cc219](https://github.com/yohimik/dispat/commit/09cc219be837a0492b6747e4bfdf6d37afd14e78)) (by yohimik, Claude Opus 5.5)
  The edge-kind model's "kinds" reading was described as 19.3's run(),
  but it also blocks a package whose only source failed over an optional
  edge, which run() alone does not (checker C: 76 of 1,048 cases differ).
  The comment now says what each reading is, run() is added literally as
  a third reading, and the rule is checked sound and exact under all three
  (244 provider pairs each, 3 packages; the independent model finds the
  same at 4 packages, 28,468 each, which the loop does not run for time).
  The model's choice that a failed source's contribution is lost is now
  pinned (one optional edge from a changed package that fails: run() keeps
  the consumer, kinds and path block it), and the check of vectors 70 and
  79's shapes says it records the readings and does not confirm vector 79.
  A new loop checks that releaseSettle and releaseKindSettle block the
  same packages where every edge is blocking and every package releases
  (1,644 cases over the three readings).

  The lane model gains 28.6's revalidation order (spans from revalidation
  to command end, no command starting and no record running while a
  revalidation waits): commands 1, 2, 1 at budget 2 end at 5 without it
  and 6 with it, 6 also when the budget slot is held through the record as
  in the engine, and vector 19c's 5 and 7 are unchanged. Also checked: the
  comment's limit of O' (three unit publications at budget 2 end at 5
  against 9/2) and that under publish speculation saves nothing.

  Mirror (scratch): checker C's translation extended, 26 checks pass, 72
  must-fail mutants fail (among them run() blocking with an empty bad set,
  a failed source still counting, no gating, gating at the command's own
  end), the gated lane agrees with an independent model on 16 owners and
  the edge-kind settle on 3,144 instances. WolframScript was not run.

- say what W194 skips and when a refused node stops counting ([eb2d531](https://github.com/yohimik/dispat/commit/eb2d531a303be9b89bbc216e1c6ed45b5c8d747b)) (by yohimik, Claude Opus 5.5)
  W194's two definitions said "not attempted", but a speculative consumer
  has run its version frame and build before it is blocked; only its
  publication is not attempted. They also cited 19.3 for the incomplete
  record, which 19.4 (publication receipts) defines. Both now say "its
  publication not attempted" and cite 19.4.

  The pinned-identity refusal made a node ineligible by reference only;
  28.4's eligibility rule now names it, and 28.3 says that a task whose
  claim the first node had already accepted for that node keeps it. The
  engine now implements the rule (e165ab20: the first node stops counting
  a node it refused this way, also after replaying the refusal), so
  DESIGN-HISTORY no longer calls it an open change.

- keep speculative writes out of a nested package's artefact ([9915de2](https://github.com/yohimik/dispat/commit/9915de2bc9886eb8836d5e299f0feea2f016e3aa)) (by yohimik, Claude Opus 5.5)
  Checker C found that vector 80i's shape is not covered for the artefact:
  cli's folder lies inside docs's, docs's publication command packs its
  folder, and a speculative manifest write of cli is neither ordered
  against that command (a version frame takes no owner lane and is no
  publication write) nor detected (the revalidation after a command does
  not look inside the publishing package's own folder). 19.2a bounded only
  the record. Its MUST NOT now covers the published artefact too, and a
  stage whose folder is shared with, holds or lies inside another
  package's waits for its provider's record, which is what the engine does
  (packageFolders.IsShared: repository root, shared folder, holder or
  holdee; pinned by the speculation test rows "inside/holding another
  package's folder"). Vector 80i states both directions.

  Also, from both checkers:
  - the rebuild permission applies in runs where the consumer proceeds,
    not where it ends blocked;
  - vector 80h no longer presupposes a reading of 19.3: whether core's
    failure alone blocks cli depends on how 19.3 counts base's
    contribution through core, and both outcomes hold either way (cli's
    only source failed; an incomplete record blocks consumers by 19.4);
  - DESIGN-HISTORY described the engine's speculation two ways; it now
    says the engine counts a version picked up from the provider as owed
    by it, as in vector 79's shape.

- define overlap by spans and state what the revalidation order costs ([c280492](https://github.com/yohimik/dispat/commit/c280492837de9aaa348bdedab12413d30f54f5b9)) (by yohimik, Claude Opus 5.5)
  Checker A found two gaps in the round-2 order of 28.6. A command that
  ran when a publication revalidated, but ended before that publication's
  command started, did not "overlap its command", so its folder was not
  excluded and its own write was reported (order sd ra wd ed kd sa ea ka
  cd ca). The engine already counts it: a publication holds the lane
  shared from its revalidation to the end of its command and records
  overlap between those spans (TestOwnerLaneCountsACommandRunningAtA
  RevalidationAsOverlapping). 28.6 now defines overlap that way, and the
  revalidation waits for every publication that overlapped it, so the
  order above is not admitted and the write is never reported.

  The order also costs: no command starts while a revalidation waits, so
  under a budget below the publication count a freed slot is not refilled
  until the overlapping group has ended. An exhaustive model (one owner,
  three publications, commands 1 to 3, records 1, budgets 2 and 3) finds
  the least end higher in 15 of 54 owners; commands 1, 2, 1 with a budget
  of 2 end at 6, not 5. 13.11 and vector 19e now say so, and that O and
  O' stay lower bounds. The engine shows no cost (fix-d's benchmark: 7.10
  to 7.34 units before, 7.03 to 7.23 after) because its publish task holds
  the budget slot until the record ends; with that premise the model ends
  at 6 either way. DESIGN-HISTORY records both.

  13.11's lane now contains the revalidation step (exclusive, ahead of
  records and preparations, no shared hold granted while it waits, yielding
  to other waiting revalidations before the record), and its wait-cycle
  sentence covers it. 28.6 also says which writes are not ordered against
  a command (a version frame's write, a restoration, a stage writing the
  shared checkout), that a revalidation reports them only where they
  change relevant inputs and then fails closed, and that publications the
  change does not affect still run, as the engine does (a critical on a
  published package stops nothing). Vector 19e says why C's folder is a
  relevant input of A (version group, not a provider) and follows 19d.

- check the stated numbers and both readings of 19.3 in Wolfram ([cca412e](https://github.com/yohimik/dispat/commit/cca412e93be283e4c3cdb08810e4de8368ce8d48)) (by yohimik, Claude Opus 5.5)
  The round-2 checks found stated numbers with no Wolfram check and a
  speculation model that could not express a non-blocking edge.

  Added, each with a Python mirror and falsifications that fail:
  - the two Reduce identities again by exact enumeration on the integer
    grid 0..4, which decides them (both sides are positively homogeneous
    and piecewise linear with unit coefficients), since neither Mathics
    nor the VM can run Reduce;
  - section 13.11's greedy example with a two-pool list scheduler (one
    build slot, two publication slots): 4 waiting, 5 speculative in
    package order, and a speculative schedule of 4;
  - 19.3 with edge kinds, sources and packages outside the plan, in the
    two readings the open question on its prose leaves (the bad set of
    run(), and every failed or blocked package, the engine's): the
    19.2a rule is sound and exact under both (244 provider pairs each),
    and vectors 70 and 79's shapes give the stated outcomes;
  - vector 19c's recording capacities for three publications (1 gives 9,
    which is Wunit, and 2 gives 7);
  - the ten-publication owner term 19, attained.

  The lane loop now asserts O' as the least makespan, which holds for at
  most two publications (case argument in the comment; for three it can be
  exceeded, 5 against 9/2). The comment no longer cites "vectors 70 and
  91", which mixed two numbering series, and the summary counts cases.

  Mirror (scratch, outside the repository): checker C's translation,
  extended: 22 checks pass, 63 must-fail mutants all fail, among them O'
  replaced by O (passes under >=, fails under ==), speculation on every
  blocking edge, the letter reading on vector 79, capacity 1 claimed at
  8; the edge-kind translation agrees with an independent model on 2,096
  settle instances. WolframScript was not run.

- define a native writer by placement and give a refused claim an end ([3825545](https://github.com/yohimik/dispat/commit/3825545b5affa115f87ca1ec39ff3effa0f2e10f)) (by yohimik, Claude Opus 5.5)
  The corrected 28.3 defined a native-writer task as "any task the first
  node runs in its own checkout, a first-only or local-authority task".
  The first phrase depends on which node claims a task, the condition "the
  fixed graph contains no native-writer task" has to be a property of the
  graph, and "local-authority task" appears nowhere else. The engine's
  test is by signed placement: a task is a native writer when it is
  first-only (version, sign, syncLock, beforeAll, any stage placed on the
  first node), a publication or a record. The text now says that.

  The protocol requirement existed only in vector 54, which said every
  interpretation bootstrap names the version, while DESIGN-HISTORY tied it
  to graphs without a native writer. The engine signs protocol 4 for every
  interpretation run (ChoreographyBootstrapProtocol); 28.3's body now
  states it, vector 54 drops "predates" and "keep the earlier version",
  and DESIGN-HISTORY says the same.

  A refused pinned-identity claim left the task ready with no end. The
  engine quarantines the refused node, which proposes nothing more in that
  run; the rule now says so, and that a task every admitted eligible node
  was refused reaches the no-claim failure after the admission deadline.
  By reading, the engine does not yet: its no-claim expiry requires that
  no compatible admitted node remain, and a quarantined node is still
  admitted, so such a task waits. DESIGN-HISTORY records that as an open
  engine change; the 28.9 io-integrity row points to this outcome.

- order the overlapped revalidation before the owner's next write ([46296fa](https://github.com/yohimik/dispat/commit/46296fa7ea482a15a9f5dbbe1c71d9d0dc4f986d)) (by yohimik, Claude Opus 5.5)
  Checkers A and C found three problems in the corrected 28.6 and 28.3.

  28.3's stray-write clause said a later "publication or record" whose
  inputs the write changed "is withheld by that effect's own check as
  above", but the check above is the superseded-native-state check, which
  the same sentence says does not fire, and vector 19a records both
  overlapping publications although their records follow the write. The
  engine withholds only a later publication of another package, by its
  revalidation before the command (the integration test withholds app,
  records ui and docs); no record is checked again. 28.3, 28.6 and 19a now
  say exactly that.

  28.6 fixed only the earliest moment of the revalidation after an
  overlapped command. A sibling's record or hook, or a command that starts
  after this one ended (A's case: sa sb ea sc wc eb pa ec), could then be
  reported as a failure of a publication whose command saw nothing wrong.
  The rule now runs the revalidation once every overlapping command has
  ended and before the owner's next publication write or command, its own
  record included, all waiting revalidations first; vector 19e states the
  three-command case. The engine starts no new command while the
  revalidation waits (writer preference), but a sibling's waiting record
  can take the lane first (verification pass 2, F-LANE-1). work/fix-d
  (b9806067) changes that: waiting revalidations get the lane before any
  record or preparation, and no command starts during a check.

  Also: the default now starts a publication at its revalidation where it
  has no preparing write, so two such publications are serial by default;
  "this guarantees" is limited to the writes the first condition covers;
  the writes that belong to publication are listed in full, the
  reconciliation to published providers included, and a version frame's
  manifest writes are said not to be among them (the engine's version
  frame takes no owner lane), which 19.5 now matches; the io-integrity row
  names its exceptions; vector 19c states the recording reservation for
  the budget-3 case (capacity 2 gives 7, 3 gives 5, 1 gives 9 in the
  exact model); vector 19d says which sentence is the requirement.

- let the speculation rule defer to 19.3 on which causes count ([c34ca06](https://github.com/yohimik/dispat/commit/c34ca06c4e85f5782ac255d534b34f401106df11)) (by yohimik, Claude Opus 5.5)
  The corrected 19.2a sentence added a gloss: "a contribution that reaches
  C only through a failed or blocked package is no cause of its own, as
  vectors 70 and 91 read 19.3". Over an edge outside publish.blockingKinds
  it decides a case that 19.3's own run() decides the other way: in vector
  79's shape with the plan from feat(core)^^, the gloss leaves docs-site
  no cause when ui fails, 19.3's run() lets it publish. The engine reads it
  the gloss's way (scratch test: docs-site speculates on ui and is skipped
  when ui fails; with a change of its own it publishes). Vector 79 does not
  state its plan, so this belongs to the open question on 19.3's prose.
  The rule now says "in a run in which P is the only package that fails,
  19.3 blocks C" and leaves the counting of causes to 19.3. A model with
  edge kinds, sources and packages outside the plan finds that rule equal
  to soundness under both readings (28,468 provider pairs each, up to 4
  packages) and blocking monotone in the failed set, so the rule stays
  right whichever way the owner rules. The citation, which mixed vector
  70 of Appendix B with row 91 of the edge-case table, is gone.

  "Exactly", "no wider condition is sound" and "in every other case, the
  stage waits" now say "without a rebuild", which the next permission
  grants; the rebuild runs in every run in which P fails or is blocked,
  and not where P publishes. "Then every cause of C is a contribution that
  P owes it, or one owed by a package that P's failure blocks" and "only
  where P's failure also blocks the others" were false for 10 of 188 of
  the rule's own pairs (vector 80h's shape among them) and are removed;
  "blocked" now says "blocked, or has itself failed".

  Vector 80g gains the rebuild exception of 80f (2) and says that its
  second case changes no span. Vector 80h is written consumer first, as
  80c, 80f and 80g are. W194's definition and the glossary's "Blocked"
  now cover a blocked provider and an incomplete record, as the engine
  reports them (the skip reason names the incomplete record, code W194).
  DESIGN-HISTORY records the vector 79 reading and that isBlocking also
  blocks case (2) of vector 80f, the same departure.

- make the speculation and owner lane checks test the corrected rules ([a33c787](https://github.com/yohimik/dispat/commit/a33c787e23e516a09287d7541be5185cecada635)) (by yohimik, Claude Opus 5.5)
  Two independent checkers translated today's Wolfram additions by hand.
  All eleven held, but the check "speculation only where a failure
  blocks" still passed with the speculation rule inverted or with every
  consumer speculating: each of its clauses was true by construction, and
  its 19.3 model blocked a consumer on any failed provider, with a fixed
  "own" flag in place of the consumer's causes.

  releaseSettle now blocks a consumer only when it has no cause of its
  own and every provider failed or was blocked, as vectors 70 and 91 read
  19.3, and releaseSpeculates applies 19.2a as corrected: a frame
  speculates where the provider's failure alone blocks the consumer. The
  engine check gains the clause checker C proposed, that a consumer which
  proceeds past a failed or blocked provider waited for its record, in
  place of the clause that restated the model. New checks: two providers
  (vector 80g); the saving under none, Min[b1, b0 + p0], with the instance
  where Min[b1, p0] is wrong; the owner term O' with preparing writes in
  the lane loop; a budget of 2 for three publications (vector 19c: no
  schedule by 6, one at 7); the floor's recording-capacity premise; two
  prepared publications that gain nothing (8 = O' > O = 6).

  The model spans of the timing checks and the distributed-six check are
  labelled as model values, with the source of every input; the record
  duration 2/25 is labelled as the design's assumption. The twelve working
  variables that leaked into the global namespace are Module locals, and
  the four enumerating checks pass their result to requireTrue, which
  prints a counterexample on failure as the baseline loop does.

  Mirror: checker C's hand translation, extended (scratch, outside the
  repository): all 16 checks pass, 548, 33296 and 33296 release instances
  and 136 owners as before, zero disagreements with the independent
  models; all 52 mutants fail, among them the inverted rule, every
  consumer speculating, "no bump of its own", O' + 1, O' counting every
  publication, the recording capacity ignored and Min[b1, p0] under none.
  Its lexical and structural readers find balanced brackets, no unknown
  symbol and no arity error. WolframScript was not run: the owner runs it.

- define the native writer of pinned input identity and its refusal ([7b963c3](https://github.com/yohimik/dispat/commit/7b963c379b74143372c7b76bc7cb92c1f0ad7b60)) (by yohimik, Claude Opus 5.5)
  28.3's pinned input identity applied "when the fixed graph contains no
  native-writer task" without saying what counts as one; read with the
  earlier sentence about native preparation that writes shared manifests,
  a version frame or a record might not count, and with them the rule
  would never apply to a release. The engine counts every task the first
  node runs in its own checkout (first-only or local authority), whether
  or not it writes, so every release has one; the text now says that.

  The claim digest sentence bound the digest on every interpretation
  proposal, while the engine binds it only for a pinned-identity task and
  treats a digest on a prepared-input task as an error; it now says so,
  names the refusal's class (io-integrity, which vector 55 alone stated)
  and that the task stays ready for another node, because no claim is
  persisted. A peer under the pinned identity now also reads the immutable
  pinned snapshot, as the prepared case already said.

  Vector 54 fills the gap before 55, which a Markdown renderer showed as
  54: a choreographer that predates the protocol version carrying the
  pinned identity refuses the bootstrap before effects and the preflight
  fails under execution-configuration, as the engine's E225 does. Vector
  55 states the digest, the unclaimed task and the native-writer example.
  DESIGN-HISTORY's status line no longer says that no node executes the
  first-only frames it also says the first node runs.

- say what overlapping publication commands keep serial and detect ([90f134c](https://github.com/yohimik/dispat/commit/90f134c7d0cc16a15621842fb492fc15c64a52b3)) (by yohimik, Claude Opus 5.5)
  Today's 28.6 sentence no longer said that one owner's publications are
  serial when an implementation does not overlap them, although 13.11
  relies on it; said a command "runs between its own revalidation and the
  end of its command", which is circular; spoke of "this guarantee"
  without naming one; and did not say when the revalidation after the
  command runs, so vector 19a held only in some timings. A clean-room
  model found 18 of 234 event orders in which a revalidation taken right
  after the package's own command misses a stray write that a
  still-running command makes later.

  28.6 now states the default (one publication completes before the next
  one's first write), the two conditions under which commands may overlap,
  what each guarantees, and that the revalidation runs once no command
  that overlapped it is still running. That is what the engine does: it
  revalidates after taking the lane exclusively again, and a scratch test
  in which a's command ends, b's command then writes and ends, records the
  order "end a, write by b, end b, recheck b, recheck a" and the E234
  critical on a. It also says that the reported publication counts as
  published under 19.3, that a later effect reading the changed input is
  withheld by its own check (the integration test withholds app), that a
  command's stray write is no native preparation in 28.3's sense, and that
  28.6's condition is the normative one, the lane of 13.11 one protocol
  that meets it. Vector 19 states the default; 19a its outcome; 19b the
  late write; 19d the exclusive preparation with a failing case.

  DESIGN-HISTORY no longer calls the old chain stronger than 28.6 (28.6
  then serialized publication and recording), no longer says the
  revalidation reads nothing, names the assumed record duration behind the
  0.87 to 0.45 s prediction, and records the measurement with and without
  preparing writes. Distributed six, compilation, concurrency 4, consumer
  publication span (publish started to published), this VM:

    setting            off            on
    no buildOutputs    0.757 (3 runs) 0.563 (3 runs), commands overlap
    buildOutputs       0.805 (3 runs) 0.707 (4 runs), no command overlaps

- state the owner lane bounds that overlapping commands leave true ([7939f69](https://github.com/yohimik/dispat/commit/7939f69127a47236c7016df6921a7e09023b8c53)) (by yohimik, Claude Opus 5.5)
  Today's 13.11 change gave clause 1 the owner term O with overlapping
  publication commands, but four unchanged passages still bounded an owner
  by sum(p_i + r_i): B0, "each owner's sum", the ten-package example and
  the distributed lower bound. With overlap that is false: two
  publications with commands and records of 1 and a budget of 2 end at 3,
  not 4. They now use O, or say that the publications are serialized
  whole, and the ten-package example adds the overlapped value 19.

  O is a lower bound that the lane of "Records and capacity" does not
  attain when publications have preparing writes: there the later
  preparation would fall inside the earlier shared span, so two
  publications with preparing writes never overlap. Clause 1 now states
  that with its proof and the stronger term O' = sum(x_i + r_i) +
  max(max p_i, sum p_i / m_p, sum of p_i over prepared publications),
  which equals the serial sum when every publication prepares. An
  exhaustive model of 492 owners (1 to 3 publications, budgets 1 to n)
  never finds a schedule below O'; O' + 1 and O' under 28.6's weaker
  condition (preparations before any command) are both falsified, the
  second at 6 < 8, which is why O alone is stated without the downgrade.

  The overlap floor max(p_i) + sum(r_i) now names its recording-capacity
  premise; with a capacity of 1 the model ends at 4, not 3. "Records and
  capacity" says it serializes records and preparing writes, says which
  condition is normative (28.6) and which protocol its argument assumes,
  and Wunit counts the preparing writes a record unit holds its capacity
  through. Vector 19c gives the budget and recording-capacity cases.

- let a version frame speculate only where its provider's failure blocks ([78d3220](https://github.com/yohimik/dispat/commit/78d3220df88dde8aca5527ddfd9ad5da2c8a8aa4)) (by yohimik, Claude Opus 5.5)
  The 19.2a rule of today let a consumer's version frame read a provider's
  planned version where "the provider's relation is blocking, or every cause
  of the consumer is a contribution the provider owes it". The first case is
  not defined anywhere in the specification. Read as a blocking edge kind it
  lets the frame of vector 80f (2) speculate, and the next sentence then
  blocks a consumer that 19.3 and vectors 80b, 80d and 80f say proceeds. Two
  independent clean-room checks found it; the second case alone was sound in
  every instance they enumerated.

  The rule now states the condition operationally: in a run in which the
  provider alone fails, the consumer has no cause of its own. An exhaustive
  model (1 to 4 packages, every edge kind, cause and failure set; 47,096
  provider pairs) finds that condition equal to soundness in every
  instance, so no wider condition exists; it kills the literal first case,
  the inverted rule, every-consumer speculation and "no bump of its own"
  (two providers). The rule now also says that under publish the frame
  waits, which is what vector 80f (3) asserts; limits the W194 sentence to
  consumers speculative under it; requires the optional rebuild to reach
  the consumers of a rebuilt consumer; and states the shared-folder bound
  for an implementation that can take writes back. Vector 80f's last
  sentence no longer reads as if blocking case (2) with a rebuild conformed.
  Vectors 80g (two providers), 80h (provider blocked, record incomplete) and
  80i (shared folder) are added.

  19.2a's preface said manifest reconciliation "waits for nothing" and
  19.5 let reconciliation be computed up front and corrected; both now
  point to the rule, and 19.5 says that correcting a manifest does not
  correct what was built over it.

  13.11 now gives the saving for none, min(b1, b0 + p0), says that build's
  min(b1, p0) needs that relation, names the relation of the rebuild
  example and states that under budgets a greedy schedule can lengthen
  (three packages, 4 waiting and 5 speculative).

  The engine already follows the corrected rule: scratch tests show a
  consumer with its own cause waits and proceeds past a failed provider, a
  consumer owed by two providers waits on both and proceeds, and the vector
  70 shape blocks theme. It also speculates on an isBlocking provider,
  which its own 19.3 departure of 2026-10-25 makes sound; DESIGN-HISTORY now
  says so, and that the 1.68 to 1.45 s measurement removed the frame's work
  and so estimates from above.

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

### Authors

- yohimik
- Claude Opus 5.5


## specs/ccme-spec/v3.1.0-rc.13 (2026-12-16)

### Fixes

- clarify wildcard suppression of undelivered target work ([21d6916](https://github.com/yohimik/dispat/commit/21d691667fa6eeef7562bf5a4db6d786feda4b68)) (by yohimik)
  Include owed contributions outside the consumer's fresh window in the
  corrected stream and retain correction precedence and voiding rules.

- refine owed-work recovery and planning cost claims ([7bee840](https://github.com/yohimik/dispat/commit/7bee84063815ad0e0018cfb9fccb5214ab3b1612)) (by yohimik)
  Qualify version stability and retry premises, account for ancestry and cache
  work, and preserve the current scheduling and logical-node proofs.

- define single-initiator startup and shared logical children ([ff03c3d](https://github.com/yohimik/dispat/commit/ff03c3d35b95d4f4c448d5422a5619eb6d5ae00c)) (by yohimik)
  Adopt the exact independently reviewed informative startup and logical-child creation theorems. Preserve required pair admission, shared-resource accounting and reconciliation of uncertain creation outcomes.

- define paired logical-node activity and mutual monitoring ([04b1203](https://github.com/yohimik/dispat/commit/04b120316861d7398aba698b7e2224c8372a96a8)) (by yohimik)
  Adopt the exact independently reviewed refinement of required membership and aggregate activity. Preserve the distinction between actual inactivity, delayed failure knowledge and conditional availability without changing runtime behavior.

- define two-checker representation for logical nodes ([8b96b85](https://github.com/yohimik/dispat/commit/8b96b85450576a1b81cd3c90f136a2d211438c06)) (by yohimik)
  Adopt the exact independently reviewed math amendment for concurrent checking realizations, conditional transition preservation, availability and progress premises. Preserve the distinction between informative representation and runtime conformance.

- clarify ideal clocks and persistent services ([a1e0eb9](https://github.com/yohimik/dispat/commit/a1e0eb9174fea5cae4b2e969608049c0b16874a5)) (by yohimik)
  Adopt the exact specification amendment authored and reviewed in math commit 8f3a3c52cfa860748faca1df7ed18023400450f4. Preserve its conditional clock, energy, determinism and persistent-service premises without changing runtime guarantees.

- distinguish missing and violated measurement premises ([62ebc17](https://github.com/yohimik/dispat/commit/62ebc177a0f2c020672332cbfee2f3aaedc56a37)) (by yohimik)

- qualify cross-host clock calculations ([dca50a8](https://github.com/yohimik/dispat/commit/dca50a8782550b33d8bcc3e31f4650b4e91e0e59)) (by yohimik)

- bind experiment formulas to recorded inputs ([b215153](https://github.com/yohimik/dispat/commit/b2151539c12899f08500de75839c46139141db94)) (by yohimik)
  Define an additive measurement profile separating graph and resource evidence, timed operations, enclosing windows, formula results and applicability. Preserve legacy observed-overlap ratios and distinguish configured capacity from usable one-pool slots, outer LLVM requests from Ninja jobs, and cross-host durations from comparable timestamp coordinates.

  Require retained per-trial evidence and explicit missing values. Extend specification consistency and disposable lifecycle fixtures to include the measurement contract.

- bind exact selected hybrid policy inputs ([fad9f4b](https://github.com/yohimik/dispat/commit/fad9f4b7b91a2db4649498cd815e529f0c3ef068)) (by yohimik)

- correct delivery and convergence proof premises ([f0a7b21](https://github.com/yohimik/dispat/commit/f0a7b21c934790ebb070f7d0344d7d69c90c7585)) (by yohimik)

- complete hybrid ownership and attempt contracts ([8fefce0](https://github.com/yohimik/dispat/commit/8fefce043f60b2f2dcc1ed4ea71266a12b36ffe4)) (by yohimik)

### Authors

- yohimik


## specs/ccme-spec/v3.1.0-rc.12 (2026-10-28)

### Fixes

- qualify entropy from varying hardware timing ([01f0801](https://github.com/yohimik/dispat/commit/01f080134d25161abd8a99e55605b58be4903f49)) (by yohimik, Codex)
  Explain why changing timing alone does not prove recorded randomness and
  derive a conditional symbol bound from explicit density and quantization
  premises. Preserve the distinction between mathematical and hardware evidence.

- state the premises for clock-derived entropy ([36ec4aa](https://github.com/yohimik/dispat/commit/36ec4aac53fd1ed602da56ab548cfe33b46ef195)) (by yohimik, Codex)
  Separate clock uncertainty from random noise and prove the finite conditional
  min-entropy bound under explicit source assumptions. Preserve capture and
  admission requirements and qualify the cited prior art.

- qualify recorded state and replay costs ([76decb0](https://github.com/yohimik/dispat/commit/76decb0fa75c73ca9f8cbf30b5b6163debe96fbe)) (by yohimik, Codex)
  Distinguish task activation from recorded state and state the information,
  transition and persistence premises for reconstruction and capture costs.
  Preserve artifact admission and authority requirements.

### Authors

- yohimik
- Codex


## specs/ccme-spec/v3.1.0-rc.11 (2026-10-28)

### Fixes

- distinguish tasks from artifact assemblies ([9bc1612](https://github.com/yohimik/dispat/commit/9bc16129b981ed26ac95f5d962988977ce03e810)) (by yohimik, Codex)
  Define tasks and artifacts as distinct theory entities, including captured task
  state, and derive node assemblies with explicit resource and authority premises.
  Permit a candidate gate to perform its own checks before admission without
  authorizing downstream use. Preserve all runtime contracts and prior premises.

- define productive finite-task streams ([9c644bb](https://github.com/yohimik/dispat/commit/9c644bb6490073fd85fffe770dcad70b8d2217f7)) (by yohimik, Codex)
  Define task, artifact and node boundaries and conditional finite-prefix
  progress with checked external inputs, finite service and explicit cessation
  premises. Exclude Zeno activity across modeled execution events and keep
  consumer admission after the complete two-node artifact gate.

- define task artifacts and checked continuation ([5ee9072](https://github.com/yohimik/dispat/commit/5ee907236bb74d58b819d2beaec7b3718bd74e0c)) (by yohimik, Codex)
  Define process and thread activations, and gate each consumed artifact on
  durable two-node verification while preserving final completion obligations.

- unify process and thread task scaling ([8c91be8](https://github.com/yohimik/dispat/commit/8c91be82afb3f83fb70e1f7c4d2ab8b7ede4d1a5)) (by yohimik, Codex)
  State schedule equivalence under preserved costs and resources, distinguish
  hardware scaling from execution containers, and scope optimality claims.

- clarify two-node durable completion handoff ([2ef3865](https://github.com/yohimik/dispat/commit/2ef3865a177d6d50da89a7e6db09ea1b25dc055b)) (by yohimik, Codex)
  Require writer persistence and reader readback with all checks before the
  acknowledged handoff. Bound the two-node availability policy to that interval
  and account for subsequent provisioning by one surviving node. Preserve
  settlement, storage, verification and release-authority premises.

### Authors

- yohimik
- Codex
- Codex


## specs/ccme-spec/v3.1.0-rc.10 (2026-10-28)

### Fixes

- prove symmetric graph encoding and tree composition ([583d938](https://github.com/yohimik/dispat/commit/583d93819f476f6a49093d098d50c4baaed34388)) (by yohimik, Codex)
  Specify the canonical bidirectional encoding and translate properties through its inverse. Prove tree construction from stars or leaf attachments and require closure before transferring a property from pieces to every tree.

- prove parallel verification and bounded reward termination ([5175c23](https://github.com/yohimik/dispat/commit/5175c234fab7a4d77a379437bed97188e4778d90)) (by yohimik, Codex)
  Scope solve-once verification to a shared candidate and a charged fork-join schedule. Prove bounded integer-potential tick termination and distinguish a stopped state from a Nash equilibrium and completed work.

- distinguish crash cessation from settled termination ([a11bba0](https://github.com/yohimik/dispat/commit/a11bba079fb8334fdb12fc7d94ae9e3b335ccc19)) (by yohimik, Codex)
  Separate planned departure and unexpected failure from computation outcomes.
  Prove the closed-system empty-actor condition by transition induction and
  preserve recoverable obligations, effect fencing and authority. Explain
  restart and silence counterexamples with failure-detector references.

- prove bounded worker generation and termination ([11ad3e5](https://github.com/yohimik/dispat/commit/11ad3e5fe170a659151d2661f4b349dc6aa6448d)) (by yohimik, Codex)
  Separate worker creation from semantic tasks and prove finiteness by rank
  induction. Require finite activation lifecycles, settled communication and
  closed admission for completion; distinguish one required executor from
  continuous processor activity. Cite Dijkstra and Scholten and preserve
  pinned CCME graphs and effect-recovery authority.

- define discovery execution path maximum ([4808cb6](https://github.com/yohimik/dispat/commit/4808cb65862e98b3172c36096ba57446b0881a37)) (by yohimik, Codex)
  Define T=max(D+E) over complete dependency paths in an admissible timed DAG. Prove the equality by topological induction, charge resource orders and delays, and retain the outer minimum when selecting an optimal candidate plan.

- prove diminishing average cost of reuse ([14af6c2](https://github.com/yohimik/dispat/commit/14af6c27b57247b13a14d2a67eb540b708d225de)) (by yohimik, Codex)
  Show that fixed valid preparation and constant recurring cost make each additional reuse lower the average by C/[N(N+1)]. Prove positivity, decreasing gains and the zero limit while preserving invalidation, cost accounting and release authority premises.

### Authors

- yohimik
- Codex


## specs/ccme-spec/v3.1.0-rc.9 (2026-10-28)

### Fixes

- cite compilation trade-off foundations ([22b07b2](https://github.com/yohimik/dispat/commit/22b07b2c5883d756a1be8c7417cc82ec8630fa6f)) (by yohimik, Codex)
  Connect reuse cost accounting to amortized analysis, partial evaluation and ski-rental models. State the conditions under which compiled runs approach execution-dominated cost, with all recurring overhead charged.

  Validate the references and algebra independently, run CCME checks and release fixtures, and verify the symbolic identities and exact rational examples.

- prove compilation reuse break-even ([357d096](https://github.com/yohimik/dispat/commit/357d096f7ca665f2593b52c537c2cbe06a091e4e)) (by yohimik, Codex)
  Account for setup and per-use discovery, validation and execution costs.
  State conditional reuse thresholds and measure complete same-task costs
  without claiming a universally fastest mode or optimal compiled graph.

- state two-phase task completion bound ([15b9dbe](https://github.com/yohimik/dispat/commit/15b9dbe48925f1026456dd9b3922487428bdc135)) (by yohimik, Codex)
  Define discovery join time from actual acquisition completion times and
  charge post-join execution and dispatch wait. Preserve positive-latency,
  overlap, shared-resource and worst-case accounting premises.

- account for discovery and compiled-plan acquisition ([bc06423](https://github.com/yohimik/dispat/commit/bc06423e66225a1ad8d9c9eef4cbc0ce51567a39)) (by yohimik, Codex)
  Prove the sufficient-information requirement and scope positive discovery
  latency and representation-access bounds. Distinguish semantic discovery,
  compiled acquisition, incremental loading and retained-state reuse.

- require chains for minimal topology ([9863f25](https://github.com/yohimik/dispat/commit/9863f25bc9357f90f224611248f5962072a43c6d)) (by yohimik, Codex)
  Join existing path components at free endpoints and reject branches while preserving links. Recompose between joins, require owner roster declarations before creating links, and report incomplete repairs. Keep star as the explicit entry-hub shape and require selection for newly discovered interactive suggestions.

  Update the specification, CLI help, topology documentation and regression coverage.

- document classical minimum-edge induction proof ([6724d7e](https://github.com/yohimik/dispat/commit/6724d7e72982adedbfe4a98e9c864c00aba2f865)) (by yohimik, Codex)
  Prove the n-1 lower bound for connected undirected graphs by strong induction
  and characterize equality by trees. Relate the established result to fleet links.

- clarify distributed clock limits and event histories ([c663b41](https://github.com/yohimik/dispat/commit/c663b41cb111008e1e07ef46acb760e9f9687c15)) (by yohimik, Codex)
  State the finite-transcript limitation for exact physical clock offsets under
  unknown delays, and prove deterministic replay from a fenced observer history.
  Separate acceptance order, source causality, timing uncertainty and effect evidence.

- define same-task device and compiler optimality ([92d369f](https://github.com/yohimik/dispat/commit/92d369f05021a974473a96724c45fc0e15605a31)) (by yohimik, Codex)
  Formalize joint designs under a resource budget, prove finite minimum-time attainment and Pareto selection, and state the evidence required for same-task experiments and broader optimality claims.

- clarify word-operation scaling and useful capacity ([7fe4b40](https://github.com/yohimik/dispat/commit/7fe4b40a54706094534ecac73a23d69130eec3aa)) (by yohimik, Codex)
  Apply work and span bounds to fixed word-operation DAGs. Distinguish sequential dependencies, word width and operation slots, and define ideal saturation separately from physical resource costs.

- clarify minimum critical path across execution DAGs ([f1bc701](https://github.com/yohimik/dispat/commit/f1bc701ee3d27ade6d16f7c6aaf27151959fd788)) (by yohimik, Codex)
  State the minimum-over-DAGs, maximum-over-paths formulation while retaining every task, hard prerequisite and slot constraint. Keep release intent fixed and preserve normal plan validation.

- prove optimal scheduling for undirected conflicts ([6123812](https://github.com/yohimik/dispat/commit/6123812d7c0828931148f16a5b1bb87e6dd002be)) (by yohimik, Codex)
  Distinguish bidirectional relations from hard prerequisites. Prove an attained minimum makespan by finite order and slot enumeration, with a canonical tie rule, explicit input assumptions and separately charged planning costs.

- extend theorem to cyclic release intent ([8f5a6e3](https://github.com/yohimik/dispat/commit/8f5a6e3689913ee4d5d93c95690652b6dcc2faad)) (by yohimik, Codex)
  Prove finite cyclic intent determinacy and least repository closure, then state the enabledness, input and capacity premises for executing every task once. Preserve hard-cycle refusal and publication recovery guarantees.

- define timestamped interpretation pickups and bounded attempts ([5552fc8](https://github.com/yohimik/dispat/commit/5552fc8bdd38265f74e797605976809bcb9cc41b)) (by yohimik, Codex)

### Authors

- yohimik
- Codex


## specs/ccme-spec/v3.1.0-rc.8 (2026-10-27)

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

### Fixes

- scope graph complexity and verification bounds ([adab238](https://github.com/yohimik/dispat/commit/adab238af798b0b0d30e8b7a6ec32f6edf40f354)) (by yohimik, Codex)
  Integrate the reviewed constructive computation, unknown-graph scheduling
  and non-strict solve/check cost arguments without changing the pinned-run
  or external-effect retry contracts.

- clarify mode equivalence and execution settlement ([ce64251](https://github.com/yohimik/dispat/commit/ce6425153b95a4d731ff96dc208789a2814c2bb9)) (by yohimik, Codex)
  Integrate the reviewed weighted-duration and interpretation/hybrid proofs.
  Clarify output admission, missing placement and the signed repeat-safe
  exception without treating lost contact as proof that an attempt stopped.

- align pickup authority and failover conformance rules ([c6c9f57](https://github.com/yohimik/dispat/commit/c6c9f57cc4636b522c5bb477d6abacf9176eacd5)) (by yohimik, Codex)
  Reserve canonical task, ledger and native release refs for the first node,
  while workers create only their own immutable pending and outcome refs.
  Require confirmation of the exact remote pending object before commands or
  hooks start. Distinguish default retry refusal from explicitly repeat-safe
  failover with spare capacity and the old attempt still charged.

  Update the conformance vectors and worker documentation to agree with the
  implemented pickup protocol. Preserve the reviewed mathematical statements.

### Authors

- yohimik
- Codex


## specs/ccme-spec/v3.1.0-rc.7 (2026-10-26)

### Features

- define all distribution modes before implementation ([ee55295](https://github.com/yohimik/dispat/commit/ee5529516cdc03ec54732c90e9bc134882148836)) (by yohimik, Codex)
  Specify compilation, interpretation and mixed execution over the same pinned
  semantic plan and task graph. Reserve Git pushes and release effects for the
  first node while defining independent interpretation, exact claim admission,
  recovery and cross-partition outcome gates.

  State conditional scheduling, scaling and equilibrium bounds without claiming
  a unique algorithm or a universal planner time or memory minimum. Separate the
  published specification from the engine modes still awaiting implementation.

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

### Fixes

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

- recover published packages with durable receipts ([80ecde8](https://github.com/yohimik/dispat/commit/80ecde80937e618469fdd47b7e975a850fb9cf3e)) (by yohimik, Codex)
  Persist per-package publication evidence before dependent publication and
  optional recorders. Verify repeated artifact identity, preserve exported
  source targets, and reject conflicting or unverifiable records.

  Finalize release commits with atomic branch and immutable-tag pushes plus
  leased receipt deletion. Bind local retries to prepared targets, reconcile
  lost replies and remote advances, and keep optional aliases independent.

  Cover rejected writes, interrupted finalization, same-checkout retries,
  tag tampering, stale receipts and adoption mismatches with regressions.

- close ancestry and recovery proof gaps ([1460e93](https://github.com/yohimik/dispat/commit/1460e93f219255a4e475947501b3306e72f80a3e)) (by yohimik, Codex)
  Correct the pending-union ancestry relation and charge induced adjacency,
  zero-marker traversal and queries about targets outside the union.

  Limit replay guarantees to fixed publication identities and conditional
  forward-plan convergence. Account for extra catch-up releases and exclude
  post-record stages without independent durable replay contracts.

  Show that the list-scheduling factor is sharp for arbitrary priorities
  and that the work/span lower bound need not be attained with finite slots.
  Keep the exact global minimum scoped to execution of a fixed task DAG.

- scope the global execution minimum to a compiled task DAG ([006df5a](https://github.com/yohimik/dispat/commit/006df5ae7fd9e3b3836238e9517097d120632e73)) (by yohimik, Codex)
  State that the exact minimum compares precedence-feasible executions of
  one fixed task graph with fixed durations and enough compatible capacity
  for immediate dispatch. Keep finite-slot approximation bounds and the
  separate planning, bookkeeping and recovery cost accounts explicit.

- compare planner and execution bounds across methods ([ee5dde1](https://github.com/yohimik/dispat/commit/ee5dde1be47e403d5f789a7b608ba17d5cb07a51)) (by yohimik, Codex)
  Prove growing task-time gaps for sequential execution, level barriers and
  duration-oblivious static placement under the stated identical-slot model.
  Compare event counters with full dependency rescans and heap ordering with
  least-ready scans, keeping actual scheduler sorting costs separate.

  Derive the expected list-scheduling bound from its pointwise guarantee for
  any workload distribution with finite expected optimum. State where other
  schedulers match the bound and where an unimplemented chain-rank planner
  fast path could improve window and author processing.

- distinguish planner and execution optimality proofs ([0e49579](https://github.com/yohimik/dispat/commit/0e4957971754ff8bc523588b2ef48f5f5f5cb7ea)) (by yohimik, Codex)
  Prove that immediate dispatch is the only universally exact online start
  policy under unlimited compatible capacity and independently unknown task
  durations. Separate that result from asymptotic optimality with an online
  schedule that deliberately delays work while staying within twice the span.

  State the full planner's input, output and comparison-model lower bounds,
  the task compiler's explicit graph costs, and a restricted readiness problem
  whose auxiliary memory has a matching bit lower bound. Record the linear
  history family where materialized windows and repeated author scans use
  more memory and work than needed.

  Compose semantic planning, task dependencies and durable replay for
  correctness without inferring a global time or auxiliary-memory optimum.

- prove compiled-plan bounds and model configured stages ([20e694f](https://github.com/yohimik/dispat/commit/20e694f26002eea76b9aa11c89573c8fcb6172ca)) (by yohimik, Claude Opus 5.5, Codex)
  Define configured stage graphs, required precedence, publication and record
  edges, and their acyclicity and order-reduction proofs. Keep one semantic
  plan for fixed inputs with no fixed upper bound on tasks, edges or workers.

  Prove the work-span list-scheduling bound with a schedule-dependent chain
  and the disjoint-stage-budget bound. Prove the unique earliest-start vector
  under sufficient compatible capacity and the vertical and horizontal
  scaling laws for chains and independent tasks. Account separately for node,
  stage, record-unit and owner capacity, and derive the scaling knee.
  Separate graph input, auxiliary scheduler state, placement and priority
  costs, and durable recovery. Give counterexamples to executor uniqueness
  and explain which asymptotic minima the stated models actually establish.

  Prove necessary saga-style forward recovery from irreversible effects and
  crash-history indistinguishability. State the crash-readiness contract,
  outcome-settlement requirements, and limits on conditional progress.

  Align build-readiness formulas, configured-stage conformance and the design
  history with those premises. Preserve the specification version markers.

### Authors

- yohimik
- Codex
- Claude Opus 5.5


## specs/ccme-spec/v3.1.0-rc.6 (2026-10-25)

### Fixes

- state the dispat algorithm as the theorem's executor ([477c928](https://github.com/yohimik/dispat/commit/477c928212d10867f969b57ca637c6b5a3d21bc2)) (by yohimik, Claude Fable 5.1)
  Section 13.11 now states the dispat algorithm beside the dispat theorem:
  a distributed, saga-style executor of a compiled plan whose tasks,
  dependencies and unrecoverable set are known before the first task
  starts, with only durations learned by running. Its six steps are fixing
  the inputs under the locks, compiling the plan and its task graph,
  work-conserving execution with a deterministic order among ready tasks,
  durable records as a saga, resumption by recomputation with adoption,
  and joining a moved branch, each with its cost from the table.

  It is minimal in time in two senses: no execution beats the theorem's
  bound, and no algorithm that learns durations by running tasks can
  guarantee a better factor than the one step 3 attains, shown by the
  adversary that starts the one long task last. It is minimal in memory
  in the ledger's sense: what it retains is the graph, its counters, one
  lease per in-flight task, an output set while a consumer needs it, and
  one record per completed unrecoverable task, each of which the theorem
  shows necessary. Tasks discovered during execution and destinations
  whose irreversibility is not declared are outside the premise.

- state the dispat theorem over compiled plans with unrecoverable tasks ([c7b14d3](https://github.com/yohimik/dispat/commit/c7b14d320d53580a00d7ba04612e52b180f9e961)) (by yohimik, Claude Fable 5.1)
  The theorem's object is now the compiled plan: a finite set of tasks
  with known dependencies and durations, an acyclic precedence relation,
  and a subset of tasks with potential unrecovery, whose effect no later
  action restores. A release plan of section 13 compiles to exactly one
  such plan, with its publications, records and withdrawals in that
  subset; a command sweep and a configured stage compile to one as well.
  The saga clause distinguishes the two kinds of task: a record is
  mandatory for an unrecoverable task, because losing it is the double
  publication, and economical for a recoverable one, whose loss costs its
  own duration again and no more.

- state the dispat theorem on the one fastest release plan ([94591bd](https://github.com/yohimik/dispat/commit/94591bd98b06cf84fd42a17d094f9e57964bc103)) (by yohimik, Claude Fable 5.1)
  Section 13.11 said in passing what any execution of a plan can achieve.
  Those statements are now one named theorem, the dispat theorem. For a
  fixed history, configuration and inventory there is one release plan,
  and no execution of it finishes before the longer of its longest
  precedence chain and its total work divided by the usable slots; a
  placement that never idles a usable slot while a task is ready stays
  within Graham's factor of that bound when slots are interchangeable and
  transfers cost nothing.

  Only a saga reaches the bound across a failure, proved by contradiction:
  an execution that keeps the bound records each completed task durably
  the instant it completes, blocks the consumers of a failure and resumes
  by recomputing from the records. Each other way of executing a release
  ends in a named anomaly (the double publication, the orphan record, the
  unrecorded publication, the dangling record, the stale plan, destination
  lag), and each repeats paid work, never converges or needs a further
  release to repair. The publication-to-record window is the one no record
  closes, and 19.4's reconciliation is the saga's answer to it. A branch
  that moves mid-release is covered the same way: the only execution that
  keeps the bound joins, recording on the planned commit and merging what
  arrived on top; a rebase, an overwrite, a refused push, a replan or a
  rewritten release commit each end in one of those anomalies. These are
  the rules 19.1, 19.3, 19.4 and 17.2 already state. The build readiness
  and distributed placement passages cite the theorem instead of restating
  it, and 19.2a points at it. The theorem is informative and explicitly
  not a conformance obligation.

### Authors

- yohimik
- Claude Fable 5.1


## specs/ccme-spec/v3.1.0-rc.5 (2026-09-25)

### Fixes

- add the prerelease-train form of vector 80d ([2132a8a](https://github.com/yohimik/dispat/commit/2132a8a490013314dda553be92d2bb67e8dc79cd)) (by yohimik, Claude Opus 5.5)
  Vector 80d covered only a consumer that proceeds past a failed provider on its
  stable line. Vector 80e states the same run sequence for a consumer that
  proceeds onto a prerelease train: the commit stays in its train window but
  leaves its fresh window, the train published the commit and not the
  provider's version, so the provider still owes the consumer, E201 and the
  later catch-up apply unchanged, and the bump keeps counting toward the train.
  It names the failure an implementation reading a train-carried contribution
  as delivered produces.

- record the repository as dispat's default mailbox ([61321d4](https://github.com/yohimik/dispat/commit/61321d4e4bcbf0090995764d7c85d9ac575896fd)) (by yohimik, Claude Opus 5.5)
  Section 28.4 leaves it to an implementation to state whether its mailbox
  already holds the repository's objects. The design history now records that
  the dispat engine uses the repository's own remote by default: a worker link
  with no endpoint reaches the push URL of the remote the release is locked on,
  checked against the endpoint rules of section 28.2, and an endpoint remains
  an override. With the repository as the mailbox, the host's branch and tag
  rules are what keep transport credentials away from release refs. The entry
  also records the run identity in the lock, ownership verified before the
  first probe, bounded lock reads, and the lock read before every publication.
  The example of section 28.2 now shows the project's own repository and a
  link that states no endpoint; nothing normative changes.

- describe per-repository serialisation without file locks ([54d64cb](https://github.com/yohimik/dispat/commit/54d64cb3a331d6c75b3550c32f01b4395cbb2743)) (by yohimik, Claude Opus 5.5)
  The polyrepository profile no longer describes per-worktree mutation locks.
  An implementation serialises its own native Git transactions per repository
  within one process and claims no exclusion against other processes; the
  fleet lock coordinates participating runs, and the fixed-input checks still
  detect relevant changes at their validation points without making
  publication atomic with arbitrary writers. An operation that serialises more
  than one repository, like one that holds more than one fleet lock, takes
  them in one stable total order and releases them in reverse, and hooks,
  including those that bracket a fleet-link settlement, run outside those
  transactions.

- restore delivery by ancestry and withdraw the provider receipt ([1f941a6](https://github.com/yohimik/dispat/commit/1f941a6585848417a6963edcf8ca67ade4cb9751)) (by yohimik, Claude Opus 5.5)
  Delivery is read from tags and ancestry again (§13.4a): a source has delivered
  a commit to a target when a release of the source carries the commit and the
  target's baseline reaches that release. The provider receipt of 3.1.0-rc.4,
  which had every consumer release tag name the provider tags it observed, is
  withdrawn, and a tag that carries one is an ordinary release tag whose message
  is not read. The owed windows of §13.3 keep a consumer's debt visible after its
  provider released in a run the consumer sat out, and E201 (§19.3) keeps the one
  state ancestry cannot order, two releases on one commit, from arising unseen.
  The §13.3 admission table, vector 90 and the catch-up text of §13.7a return to
  that rule; vector 90a is withdrawn because vector 80d covers its case. The
  design history records the withdrawal and the implementation of both halves.

- keep a linked peer's version groups repository-local ([77d7fa8](https://github.com/yohimik/dispat/commit/77d7fa8d3f606451c123d2c2b39091aecc273ca7)) (by yohimik, Claude Opus 5.5)
  §27.11 made the active peers of a linked fleet share one case-insensitive
  version-group namespace, joining same-named groups across repositories
  and failing composition when their policies differed. That contradicts
  §27.3, under which every space and version group of an imported
  configuration is local to its repository, and §27.11's own rule that each
  peer is such a root. The linked peer topology applies the
  repository-local spaces and version groups of §27.3 unchanged, and an
  unqualified group selector still selects the matching group of every
  peer.

### Authors

- yohimik
- Claude Opus 5.5


## specs/ccme-spec/v3.1.0-rc.4 (2026-09-23)

### Fixes

- harden fleet release recovery and shared version policies ([dbf10c7](https://github.com/yohimik/dispat/commit/dbf10c73478d0bb9f298d4b1ec19cd6c8b177005)) (by yohimik)

### Authors

- yohimik


## specs/ccme-spec/v3.1.0-rc.3 (2026-09-23)

### Features

- let a command sweep run on workers without a release lock ([d124d42](https://github.com/yohimik/dispat/commit/d124d429a08e1c6272c07114d25487d027fc9e7b)) (by yohimik, Claude Fable 5.1)
  Section 28.2 lets the invocation state execution links under the same
  validation and refusals as the configuration; section 28.3 lets read-only
  planning with links fix the digest and probe, never assign; section 28.4
  lists the run kind; the new section 28.10 defines command sweeps: no
  record, no lock, a generation drawn from a fresh run identity, the task
  frame, the sweep output roots with their merge rules, and vectors 31 to 34.

- record distributed execution as implemented ([b83e259](https://github.com/yohimik/dispat/commit/b83e2595f189e8f12d19973b5cfa1b257533af58)) (by yohimik, Claude Fable 5.1)
  Section 28 stops being an unimplemented profile: dispat implements it, and
  the rules its implementation showed to be missing are stated (local
  execution captured like a worker's, unclaimed work outside capacity, an
  unreadable tip not counted as seen, outermost-first materialization, the
  phase a cancelled attempt stopped in, revocation limited to unadmitted
  branches, the summary shape of a prepared provider). No speedup is claimed.

- name what a consumer's build waits for in its provider ([8212d9e](https://github.com/yohimik/dispat/commit/8212d9e95ee42e7c524f6d7c3d43ebc31c3d3295)) (by yohimik, Claude Fable 5.1)
  §19.2a gives every edge between two packages that build a declared build
  readiness relation, none, build or publish, ordered by what the consumer's
  build waits for. Publication order and blocking are untouched under all
  three, the relation is execution policy and never plan input, build order is
  taken over the whole graph through packages that do not build, and under §28
  a none edge carries no output into the consumer's build task. §13.11 states
  the run durations the three values lead to and that no duration is promised:
  under budgets a weaker relation can lengthen a greedy schedule. Vectors 80b
  and 80c pin one edge under the three relations and the order through a
  package that does not build.

### Fixes

- record the first end-to-end use of command sweeps on a machine the pipeline created ([0ced8c2](https://github.com/yohimik/dispat/commit/0ced8c28752606bcbcd4cc2886781ea96037a8ea)) (by yohimik, Claude Fable 5.1)

- record the reference engine's command sweeps and their two departures ([89d3bb3](https://github.com/yohimik/dispat/commit/89d3bb37f6b054575fe9aff8ddadc0ca872eb9c6)) (by yohimik, Claude Fable 5.1)
  The design history states what the engine does for a sweep on workers, from
  the generation drawn from the run identity to the merge of sweep outputs, and
  keeps two departures: a task placed on the orchestrator is not captured, so
  its conflict with a delegated task goes undetected, and a node predating the
  run kind is not refused at preflight. The README's section 28 bullet gains
  the sweep clause.

- record what the reaching-rule conformance row found in the reference engine ([a58bde3](https://github.com/yohimik/dispat/commit/a58bde384e5dae3e76641b6aaaa3fe097fd32825)) (by yohimik, Claude Fable 5.1)
  The row written for the reaching set found the engine attributing a unit's
  whole source set to every dependent its walk reached; the design history
  says so, that the engine was corrected in the same candidate, and that the
  row stays as its fence.

- answer the report review of the delivery rule, the windows and the cost table ([a5ea5fe](https://github.com/yohimik/dispat/commit/a5ea5fef019745c78a09894c977990f9cb8f16e3)) (by yohimik, Claude Fable 5.1)
  Owed windows are stated per reachable pair with the formula the prose now
  matches; section 9.2 and section 13.7b agree on one reaching and owed set;
  a package whose every cause is owed by a failed provider is not attempted;
  an applicable exact Release-As is a cause of its own; owing is admission in
  every respect but delivery; the stable branch takes a graduation's version
  from section 11.5; the cost table's bound, anomaly order, window count and
  cause test are stated as they are; vectors 80d, 82b1 and 80c and the
  rendering, the fragment and the measurement entry's date and commit are
  corrected.

- record the LLVM measurement of the execution profile ([e383de0](https://github.com/yohimik/dispat/commit/e383de0e0426e003d681b818ec0b78b10d2b6550)) (by yohimik, Claude Fable 5.1)
  The 2026-09-22 entry replaces its "discarded" clause with the matrix pair
  measured today in the shape §28.7 asks for: fixture, nodes, both wall times
  with the per-package times, bytes, warm sources and cold outputs, the product
  comparison, what the pair shows and its caveats, the discarded attempts with
  their causes, and the transport defect they exposed. No speedup of the
  profile or of the engine is claimed beyond what the pairs measured.

- record which parts of the delivery rule the engine implements ([a7bce48](https://github.com/yohimik/dispat/commit/a7bce48e68c47a3292c588f0a6564ffd5839a0d6)) (by yohimik, Claude Fable 5.1)
  The delivery entry states that dispat implements the delivery admission and
  the reconciliation of a proceeding consumer, that owed windows and E201 are
  not yet implemented, and that a consumer sitting out the run in which its
  provider releases the owed commit is therefore still stranded there, as its
  release notes list.

- keep an owed contribution visible and refuse a release that would strand it ([51d96af](https://github.com/yohimik/dispat/commit/51d96afeb9695495b5c92c118e2f35789644e49e)) (by yohimik, Claude Fable 5.1)
  Section 13.3 gains owed windows, so a provider publishing a commit in a run
  its consumer sat out leaves that commit visible to the next plan; section
  19.3 gains E201, which refuses releasing a provider at the baseline commit
  of a consumer it still owes unless that consumer publishes after it in the
  same run, because two tags on one commit have no order and no later plan can
  compute the debt. Section 13.4a states the limitation and the fleet position.

- record the first same-hardware measurement of the execution profile ([b6928a6](https://github.com/yohimik/dispat/commit/b6928a6f79f44d18738075b75f6afcc32571bfaf)) (by yohimik, Claude Fable 5.1)
  The 2026-09-22 entry replaces "no comparison has been made" with the kernel
  farm pairs measured today (one node alone against the same node plus one
  slower worker, same recipe), states their caveats, records the two discarded
  LLVM attempts with their causes, and claims no speedup of the profile.

- state what remains pending now that distributed execution is implemented ([b439e2c](https://github.com/yohimik/dispat/commit/b439e2cdedc0acfd336859663d58f62328220379)) (by yohimik, Claude Fable 5.1)
  The status line named a protocol implementation as pending after both the
  polyrepository and the distributed execution profiles were implemented; it
  now names the adapter and rollback protocols. The 2026-09-21 entry points
  at the record of the implementation, the category departure is narrowed
  to the sites that still lack it, and the placement rules and the two field
  observations of the implementation are recorded.

- let delivery discharge a propagated contribution ([87a1be3](https://github.com/yohimik/dispat/commit/87a1be342a4bfe49d20f181aa233d5765dd76f91)) (by yohimik, Claude Fable 5.1)
  A contribution propagated to a consumer is admitted until a release of the
  provider that carries it is an ancestor of the consumer's baseline, not
  merely while the consumer has not released past the commit: a consumer that
  proceeded on its own past a failed or held provider is otherwise never
  planned again and stays on the old version with no diagnostic.

- allow either realisation of the whole-graph build order ([7918d1b](https://github.com/yohimik/dispat/commit/7918d1b88c1299c5d0d51fc1811fdf18195af28c)) (by yohimik, Claude Fable 5.1)
  §19.2a named a pass-through node per package that does not build as the way
  to keep the build order at O(P + E). A memoised index of the nearest building
  packages each package reaches without a none edge costs the same and leaves a
  scheduler's task set free of nodes that run nothing, so the sentence and the
  §13.11 row now name both and rule out only a search per pair.

- say what is a release record and what centre joining reduces to ([d1e0fc1](https://github.com/yohimik/dispat/commit/d1e0fc110bcd0a82f3e05a7c551b88dedb909c6b)) (by yohimik, Claude Fable 5.1)
  The comparison under the lock reads only what parses as a release tag of a
  workspace package, refuses an unreadable inventory as incomplete history, and
  is skipped for a repository that owns no package and under a setting that
  forgoes reads of the store, which the engine reports. Centre joining is stated
  in the form an engine can observe: the entry's group plus unlinked identities,
  with the composed member nearest a centre as the fallback, and vector 30 now
  describes that shape.

- plan from the store's release records as read under the lock ([8f0f7be](https://github.com/yohimik/dispat/commit/8f0f7be5621c623148b47df0f62b75d5b8f6b52e)) (by yohimik, Claude Fable 5.1)
  A run that can write plans from the authoritative store's release records,
  not from whatever its checkout happened to fetch. After it holds every lock
  and before it fixes its planning input, the engine compares each
  participating store's release records with the ones it is about to plan from:
  a stored record on a commit reachable from the planned head that the input
  lacks is E196, the same package and version at another commit is E191, and
  neither is repaired by planning the package as unreleased or by a silent
  refresh. A release tag is created and never replaced; an identical existing
  tag is the retry of an uncertain write. The Git mapping of the VCS protocol
  says how the built-in driver restores the lock's snapshot condition.

  For distributed execution the text adds what a Git-only transport and remote
  publishers need: recording a publication authorized before a lock was lost
  still proceeds, the run's coordination refs are the evidence an operator
  settles before removing a retained lock, an assignment may carry a deadline
  the worker enforces and an authorization a validity bound, the cost rows and
  the limits of what placement can buy join the complexity section, the minimal
  topology joins groups at their centres to keep the longest route short, and
  the plan function is written in words where its letters collided with the
  package and incidence symbols.

- name coordination branches dispat-worker-<id>-<workinfo> ([859a6bb](https://github.com/yohimik/dispat/commit/859a6bb592fb30dea8b2092d5b526b7f96bd45b3)) (by yohimik, Claude Opus 5)
  The distributed execution profile addresses a coordination branch to the
  node that must find it: the name carries the execution link's node name
  and a diagnostic date and kind beside the random suffix. It is an
  untrusted routing hint that lets a node list only the branches addressed
  to it, while the authenticated manifest stays the authority on node, run,
  task and attempt.

  The section's remaining corrections state what a Git-only transport
  requires. Both parties may advance an attempt's branch, each update under
  the expected previous object ID and attempt ownership. A consumer may
  fetch a ref that advertises a checkpoint and resolve the exact object ID
  locally. Authorization to publish is an explicit single-use step, issued
  after the package's beforePublish hook has completed on the executing
  node, so the revalidation of 27.2 still brackets the publish command when
  that hook runs on a worker. An attempt that was never authorized to
  perform an external effect is fenced by revoking its coordination ref,
  and lock release need not await its acknowledgement. A command
  environment travels as secret references and resolves on the executing
  node. The ownership generation is defined for the Git release-lock
  convention. The six diagnostic categories carry stable identifiers. Every
  reconciliation of a shared manifest or lockfile is an explicit task under
  the orchestrator, and each build binds the prepared state it consumed.
  Hooks that bracket a delegated stage run with it; run-level, recording
  and failure hooks run under the orchestrator. Vectors that assume remote
  publishers, execution-only edges, rollback or cross-run reuse state that
  condition, and an inapplicable vector is neither satisfied nor violated.

### Authors

- yohimik
- Claude Fable 5.1


## specs/ccme-spec/v3.1.0-rc.2 (2026-09-21)

### Features

- define distributed execution and verified output reuse ([80b4d8c](https://github.com/yohimik/dispat/commit/80b4d8c101ce4437ce762284e85f7f2a5125997a)) (by yohimik)
  Specify orchestrator and worker authority, complete locking before planning, task transport, output admission, publication fencing and native recovery. Integrate the optional profile across all three history modes and clarify existing planning bounds and conformance cases. Distributed execution remains an unimplemented specification contract.

- define shared-version groups and their sharing axes ([da64d0f](https://github.com/yohimik/dispat/commit/da64d0f05422d3ba647a22e1f1b3a32b3fff4a10)) (by yohimik, Claude Opus 5)
  The specification used "version group" and "shared-version group" in §13.1,
  §13.11 and §27 without ever defining one, and said nothing about a group
  sitting on a prerelease train, which is where every question a group raises
  becomes hard: whose counter is it, whose channel is it, and what does a retry
  owe.

  §13.9a answers them, normative for an engine that offers groups and
  explicitly optional otherwise. It defines membership, the group baseline and
  line, the three sharing axes and the one combination that has no meaning, the
  engagement table, the member target floor that lets a rider compute a version
  its own window does not explain, the rule that a channel proposal is a
  directive rather than a resting position, assignment under each channel axis,
  and alignment. It states the guarantees honestly: §13.7c holds per member
  under an independent counter, and under a shared one a retry advances the
  counter, so G3 there covers the core.

  §2 gains the two terms, §11.4, §11.5, §13.1 and §13.9 point at the floor,
  §14 lists the key, §15.8 collects the edge cases and Appendix B.12 carries
  the vectors, matching the engine's own tests one to one.

### Fixes

- state where a withheld floor is made up for ([b2b5b14](https://github.com/yohimik/dispat/commit/b2b5b14fceb8f553c6099106c0d294da8a30e3d7)) (by yohimik)
  §13.9a's alignment rule said a releasing laggard under an independent counter
  is raised by the floor, which is not the whole answer: the member the floor
  declines to lift is brought to the prefix by alignment. §15.8 and B.12 gain
  the case.

- correct the hand-edited-tag vector of B.12 ([bdf7e47](https://github.com/yohimik/dispat/commit/bdf7e47e239601e1d0ed4aff06640bdebabb7d1d)) (by yohimik)
  Vector 143 put the hand-edited tag on the member that was also the group's
  own baseline, which is not the case it meant to describe: the guard then
  fires against the group's computation and, being repository-scoped, aborts
  the run before any member is assigned. The vector now states a member below
  the group's baseline and above its line, which is what produces the E185 it
  claims, and names the other outcome rather than leaving it to be discovered.

- describe three history modes without a publishing repository ([c9b34f1](https://github.com/yohimik/dispat/commit/c9b34f1335dc0a78efdb1f8f4ecbdd090120aea4)) (by yohimik, Claude Fable 5.1)
  §27 now opens with the three modes an engine runs in: a single history,
  specified histories, and histories discovered through a topology. The
  control repository is only the name of the repository holding the entry
  configuration of the second mode. It is not where releases come from:
  packages publish from their own paths, a checkpoint is optional evidence,
  a source may release on its own in the first mode, and the profile does not
  fix where the engine is invoked. Vector 28 of §27.10 pins the standalone
  source release.

  Wording that implied otherwise is gone: the checkpoint "after each source
  release", the "control run", the "central hub topology", and the last three
  "saga" phrasings of §27.11.

  No release plan changes.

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

### Authors

- yohimik
- Claude Opus 5


## specs/ccme-spec/v3.1.0-rc.1 (2026-09-20)

### Fixes

- verify the heading the specification has ([2068769](https://github.com/yohimik/dispat/commit/206876905db716a7e48415c28d640560e61b1300)) (by yohimik, Claude Fable 5.1)
  verify.sh required "### 27.11 Choreographed saga", which the specification
  renamed to "Linked peer topology", so the release failed at the beforeVersion
  hook after other packages had already published. test.sh only ever verified a
  hand-written stand-in for SPEC.md and could not notice; it now runs the
  verifier against the real document first.

- describe linked release ownership without saga selectors ([35664e1](https://github.com/yohimik/dispat/commit/35664e1685e703c347233421f9faefdba8b1622a)) (by yohimik)

- clarify fleet locking and partial release recovery ([2f591b0](https://github.com/yohimik/dispat/commit/2f591b0139339d13f20c4718056d14be6e0dea98)) (by yohimik)

### Authors

- yohimik
- Claude Fable 5.1


## specs/ccme-spec/v3.1.0-rc.0 (2026-09-15)

### Features

- define polyrepository Git planning ([7e38ae1](https://github.com/yohimik/dispat/commit/7e38ae131734159acb7011a835219f765c46a983)) (by yohimik)
  Add the optional profile for repository identities, fixed histories, consumer
  boundaries, source records, fleet locks and bounded planning indexes.

### Authors

- yohimik


## specs/ccme-spec/v3.0.2 (2026-09-09)

### Fixes

- clarify commit validation ([4c22611](https://github.com/yohimik/dispat/commit/4c22611dc02c6a88e39fae48f9b3184cdb3ae2fe)) (by yohimik)

### Authors

- yohimik


## specs/ccme-spec/v3.0.1 (2026-09-06)

No changes: a version set by Release-As.


## specs/ccme-spec/v3.0.0 (2026-09-06)

No changes: a version set by Release-As.


## specs/ccme-spec/v2.0.0 (2026-09-05)

### Breaking Changes

- separate the specification ([1c96acd](https://github.com/yohimik/dispat/commit/1c96acda11e7e5efefe32a7dcb410a841c76fc02)) (by yohimik)

### Fixes

- use native version replacement ([417fdd5](https://github.com/yohimik/dispat/commit/417fdd5467b279216fcdb8008c6de2a5def797bc)) (by yohimik)

- stamp before building ([6b29eb6](https://github.com/yohimik/dispat/commit/6b29eb6dde09adb4dcaa822f403ec7a912581706)) (by yohimik)

### Authors

- yohimik
