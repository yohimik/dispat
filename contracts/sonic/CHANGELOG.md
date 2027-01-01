# Changelog

## contracts/sonic/v1.0.0-rc.1 (2027-01-01)

### Fixes

- prepare native V1 deployment from an ordinary account ([6e2b865](https://github.com/yohimik/dispat/commit/6e2b86528934e2a7fc5f4623edc3d1a455f4ebde)) (by yohimik, GPT-6.2 Sol)
  Check the exact sender before recording both creations and verify the three linked libraries, typed terms and component wiring.

- isolate native V1 contracts in their own Foundry project ([376087f](https://github.com/yohimik/dispat/commit/376087f656d41740c3a8d6dfea7a7de8bd722c34)) (by yohimik, GPT-6)
  Keep the released contracts and deployment artifacts intact. Build the
  native V1 marketplace, escrow, stake, jury and linked libraries together
  with their own deployment script, compiler settings and pin checks.

### Authors

- yohimik
- GPT-6.2 Sol


## contracts/sonic/v1.0.0-rc.0 (2026-12-21)

### Breaking Changes

- remove the history ledger from the Solidity package ([5de511e](https://github.com/yohimik/dispat/commit/5de511ebe80cb6c14100bfc43a3e239791db9884)) (by yohimik, Claude Opus 5.5)
  DispatLedger stored an owner-fed commit DAG and release receipts and
  handed its projection to DispatPlanner. Nothing else used it: no contract
  imports it, the Go client has no binding for it, no docs page, spec
  section or CI gate refers to it, and the planner, federation, execution
  and marketplace contracts take their inputs without it. Its hashes never
  proved that a Git server or registry held those facts, and it was capped
  for life at 256 commits.

  The contract, its LocalLedger demo script, its 11 tests and the `demo`
  package script go. The README no longer describes the package as a
  history ledger, and test:checks runs formatting and the suite.

  Every remaining contract's runtime and creation code is byte-identical
  to the previous build (bytecode_hash none; the ledger was a leaf), so
  the bonded market's pinned jury code hash and the Go bindings do not
  change. The suite runs 301 tests in 22 suites, all passing.

- keep a sponsored pool payable after an early refund ([a95e4d3](https://github.com/yohimik/dispat/commit/a95e4d386a552e97d70c720703a353654c83615d)) (by yohimik, Claude Opus 5.5)
  The refund escape of efe8595c marked the whole pool refundable on the
  first refund. A 1 wei co-sponsor leaving after the delay while the
  worker's result was only proposed therefore locked the pool for good
  once the orchestrator accepted that result: settle refused the
  refundable pool and refund refused the accepted external success, so
  the other sponsor's deposit stayed escrowed and the worker unpaid.

  A refund now lowers the pool by the sponsor's contribution. Only a
  GitHub success or a finished run without the command make the pool
  refundable for everyone; after the delay alone the rest stays funded
  and settle pays it to a later accepted external executor. A fuzzed
  sequence of funding by three sponsors, refunds, proposal, acceptance,
  settlement, cancellation and time ends with every deposited wei paid to
  the worker or refunded to its sponsor and nothing escrowed.

  Breaking against contracts/sonic v0.1.0-rc.0: getReward().amount now
  reports the remaining pool instead of everything ever funded, and a
  sponsor and the executor can both be credited from one pool. The train
  already moves with efe8595c; this commit keeps the marker because it
  changes the released interface's meaning on its own.

- let sponsors refund a reward the orchestrator never resolves ([efe8595](https://github.com/yohimik/dispat/commit/efe8595c188fe421c06dafc1d26a00ddb3af1e1e)) (by yohimik, Claude Opus 5.5)
  DispatRewards, released in contracts/sonic v0.1.0-rc.0, moved a sponsor's
  money only after an orchestrator transaction: a refund needed a finished
  run or a GitHub success, and finish is orchestrator-only. A lost or
  abandoned orchestrator key locked every funded pool for good; the
  economics models found 364 of 970 and 728 of 1,636 funded states that
  need such a transaction.

  The first funding of a pool now pins refundableAfter, 30 days ahead
  (REFUND_DELAY_SECONDS). From then on each sponsor can reclaim its own
  contribution of a pool the orchestrator has not resolved. An accepted
  external success stays payable: settle is open to anyone, so the refund
  path still refuses it.

  This changes the released refund rule. A result the orchestrator accepts
  after a sponsor refunded is no longer payable to its executor, so the
  change is marked breaking for the package.

### Features

- seat juries by the lowest claimed tickets frozen at job creation ([fb6c719](https://github.com/yohimik/dispat/commit/fb6c719abdaa728d1ae6c1904acf523788150f5c)) (by yohimik, Claude Opus 5.5)
  The e3 re-verification of R2 found that bond holding no usable ticket
  diluted the ticket threshold and starved the jury, that upholding votes
  split between the paid digest and NO_INPUTS refunded the client, and
  that an appeal re-read bonds after the first ruling.

  - No threshold: the lowest claimed keys sit, and a round is unseated
    only when fewer tickets than seats were claimed. The unclaimed-ticket
    absence report is gone; a seated juror that does not vote still pays
    three fees.
  - Tickets for every round of a job count bonds as they stood before the
    block the job was created in, never more than the juror still bonds.
  - A challenge convicts only on a strict majority of seats for one digest
    other than the paid one; anything else upholds it. The bond is lost
    when a majority upheld, and otherwise comes back less the fees paid.
    Voting a convicted paid digest costs the seat lock, NO_INPUTS under a
    conviction three fees. An escalation keeps its neutral outcome.
  - A right appellant is repaid first from the pot. Stake unbonding is
    checked at compile time to outlast the longest bonded job.

- seat bonded juries by frozen stake tickets ([97a75bc](https://github.com/yohimik/dispat/commit/97a75bc1f2025f5594e29b26948b74dd08aeb763)) (by yohimik, Claude Opus 5.5)
  The e3 economics check found that the jury could be re-rolled after its
  seed was known, that an unseatable jury gave the client free work, and
  that a silent committer or a dust job priced griefing too low.

  - Jury: a juror bonds stake; a case reads each bond as it stood before
    the block it opened in. Each seat lock of bond is a ticket keyed by
    the seed; winning tickets are claimed and the lowest keys sit, so a
    wallet may hold several seats. A withheld winning ticket is an
    absence anyone can report. The live stake tree and pool cap are gone.
  - An unseated challenge leaves the paid digest in force and returns the
    bond; an unseated escalation is neutral and charges nobody; an
    unseated appeal keeps the first ruling and returns its bond.
  - A seat locks 11 fees; it loses them all for upholding a paid digest
    the verdict rejects, 3 fees for absence or another vote. NO_INPUTS
    upholds a challenged digest.
  - A silent committer at the disclosure deadline pays one fee, burned,
    and the disclosers' rank shares; the job then expires at once. Bonded
    jobs carry a disclosure window of 10 minutes to 1 day and need 2 S.
  - Only the client, a sponsor or a miner announces inputs, while the job
    is challengeable or disputed, at most 16 KiB. A challenger that funded
    the job gets no bounty. A neutral escalation charges only the fees of
    seats that revealed. The jury is deployed first and attaches once.

- let anyone point bonded jurors to a job's inputs ([8162748](https://github.com/yohimik/dispat/commit/8162748e0b7fd4e7517c450277433ab9d2cb6d92)) (by yohimik, Claude Opus 5.5)
  A juror re-executes a bonded job, so it must fetch the signed offer and
  the inputs. The new announceInputs call emits an untrusted location for a
  bonded job; a juror accepts only an offer whose hash is the job recipe.
  Pinned jobs refuse the call.

- add a bonded open market with staked miners and a jury ([15ed7e0](https://github.com/yohimik/dispat/commit/15ed7e05904cb21c3f348cdc4c9632ea39dafa53)) (by yohimik, Claude Opus 5.5)
  On the open market a matching quorum was paid for any digest and a
  dispute moved no money. Bonded jobs put stake behind both sides.
  DispatStake holds miners' and jurors' stake with a 21-day unbonding
  delay and a stake-weighted juror pool of at most 1,024 jurors, which a
  newcomer joins when full only with more stake than the smallest juror.
  DispatJury draws five jurors from a block hash fixed after the case
  opened, has them commit and reveal the digest they re-executed, rules
  on a strict majority, and allows one appeal to eleven fresh jurors;
  absent or incoherent jurors lose three fees of stake.

  A bonded job needs two agreeing runs and no third slot. A commit locks
  stakeMultiple (3 to 19) times the miner's rank share. A disclosed
  quorum is paid only after its challenge window, by anyone's finalize;
  a challenge bonds the jury's fees, disagreeing reveals escalate, and
  resolve slashes only miners a jury majority contradicts, pays jurors,
  returns a right appellant's bond and the challenger's bond with a
  bounty of at most the bond, and burns the rest. No majority refunds
  the sponsors and slashes nobody but absent jurors. Escrow settles a
  partial escalation by rank shares and refunds the rest pro rata.

  Foundry: 216 tests, including an invariant over 25,794 random bonded
  jobs (stake and escrow vaults, empty pots, value in equals vaults plus
  burned plus withdrawn). The exact payoff model keeps a garbage quorum
  and a false challenge unprofitable up to a juror cartel of 0.50 and 0.42
  of stake at the defaults. Marketplace runtime 21,777 bytes, initcode
  44,677 bytes. The Go client keeps refusing openMarket until it drives
  this mode.

- coordinate Sonic transactions with generated Go Ethereum bindings ([f51690a](https://github.com/yohimik/dispat/commit/f51690a484083bf5ddfe22921621512b2b94a6fd)) (by yohimik, OpenAI GPT-6)

- add parallel Sonic jobs, ranked rewards and reputation ([60221a1](https://github.com/yohimik/dispat/commit/60221a19cba55db2b905a2cc6b68ad1ccffc9aa0)) (by yohimik, OpenAI GPT-6)

### Fixes

- hold the standard build's jury to the pinned code hash ([ceaa1c5](https://github.com/yohimik/dispat/commit/ceaa1c5aef8c7121fc25af9b904a36665bf38578)) (by yohimik, Claude Opus 5.5)
  With via-IR, DispatJury's runtime code can depend on which files one
  compiler run holds: the first K1 floor gave 13,432 bytes for the whole
  src folder and 13,788 bytes for five files of it. The vault accepts only
  the pinned jury, so a deployment from a build whose jury differs is
  refused, and tests compiled with fewer files fail in setUp.

  scripts/check-jury-pin.mjs reads a build's jury artifact and fails
  unless its keccak256 equals DispatStake.JURY_CODE_HASH and the hash
  generate.sh wrote into the bindings. The chain-contracts stage of
  Dockerfile.gotest now runs the package's standard build (all sources,
  scripts and tests in one run) into a folder of its own and checks it,
  after the existing src-only build and the suite. The README's deploy
  section says the pin holds for the standard build.

  Measured here: the checker passes on the whole src and the src plus
  script builds of this tree and fails on the five-file build of the first
  floor form. The whole-project build does not finish in this VM's
  time limit, and Docker was not run: the first CI run is this step's
  real test.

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

- test partial seats, the reservation checks and the payout order ([9b26e0b](https://github.com/yohimik/dispat/commit/9b26e0b0ec3b133ef695bbfbac89f13ec642e374)) (by yohimik, Claude Opus 5.5)
  The ported walk never produced a partial seat lock or a release the
  vault's cap held back, the design note's payer table was argued, not
  enumerated, and the R5 mutation pass left mutants alive.
  test/BondedR5Gaps.t.sol drives each case directly.

  A seat that claimed less than the seat lock is unlocked, evicted,
  unseated and charged by what it locked: absence, a losing vote and a
  vote for a convicted paid digest each lose at most that, every other
  seat is still paid its fee, and the shortfall against a full seat comes
  out of the burn alone. A claim one wei below an eighth of the seat lock
  is refused and one exactly at it is taken. A job nobody ended past its
  longest life holds a leaving juror's release back, the cap releases
  what is spare, and the call that ends the job frees the rest.

  The reservation must be covered by the bond counted at the creation
  block and by the bond held now, both for every open job; only the
  marketplace releases and only the escrow reports funding; a job that
  never reserved releases nothing. A hung appeal keeps the first round's
  upholding count and the challenger's refund.

  A fuzz test (1,024 runs) covers every vote kind on seats locked between
  the floor and the full lock, for challenged, escalated and silenced
  jobs, with no appeal or one that changes, confirms, hangs or is not
  seated. It asserts that the pot ends empty, that what it held plus
  every slash equals every credit plus the burn, and that in the order of
  DispatBondedSettlement.resolve no payee is paid while an earlier one is
  short, and none beyond what the rules name. It does not assert that
  every payee is paid in full: a right appellant can be short when the
  seats that convicted locked little (reported, not asserted here).

- tell deployers and stakers to verify every contract's code ([5b78080](https://github.com/yohimik/dispat/commit/5b78080d52595203262ab34254e916427cca69f4)) (by yohimik, Claude Opus 5.5)
  The README said the deployment check needs no trust in the vault's code,
  while it read the jury's pin from that vault and compared no contract the
  marketplace's constructor creates. It now explains why each contract's
  code must be compared, gives verify-deployment and the script's check as
  the commands, shows a failure, and asks deployers to use one plain account
  with nothing in between, since a call in between loses the jury.

- refuse a deployment whose vault, escrow or reputation code differs ([d3896cf](https://github.com/yohimik/dispat/commit/d3896cf753e0f5d65c7fc629a3d7b32384024382)) (by yohimik, Claude Opus 5.5)
  The deploy script's check compared addresses and the jury's hash with the
  vault's own pin, so a marketplace with the build's runtime code whose
  constructor made a vault with a sweep passed it. check now deploys a fresh
  market of this build in the simulation, substitutes the checked market's
  addresses into each fresh runtime code and requires every contract's code,
  the library's included, to equal the result byte for byte. The package test
  reproduces the re-check's deployment and expects WiringMismatch("stake
  code").

- port the final bonded re-checks as R5 regressions ([8f8d444](https://github.com/yohimik/dispat/commit/8f8d444fb298ac166bee71aef8a275aa6228558e)) (by yohimik, Claude Opus 5.5)
  The final security re-check (FinalAttack, FinalChecks, FinalDeploy,
  FinalWalk) and the economics re-check (e4) ran their traces outside the
  package. Their tests now live in contracts/sonic/test and state the
  outcome after R5: decoys that used to exhaust the pool are refused at
  creation with the reviewers' pools, the admitted job is judged in both
  rounds, a client's escalation pays the honest miner, and a failure
  reporter cannot challenge a silenced job. Traces BondedR5.t.sol already
  holds with the same pools are not repeated.

  BondedFinalDeploy states what the chain can tell about a deployment: a
  rogue vault behind the build's marketplace passes every on-chain reading
  and only its code compared with the build, which verify-deployment does
  off chain, tells it apart. It does not call the deploy script's check.

  BondedFinalWalk keeps the reviewer's eight walks of 2,600 steps with
  value, lock and termination checks, adds the reservation invariants
  (per-job reservation over its reserved life, the sum, the lockable bond,
  case locks within the reservation, seat locks between floor and lock),
  directs a third of the jobs to a conviction and a seated appeal, raises
  the leave and release rate, and asserts all three happened. Each step
  runs in its own call frame, so a walk costs under the default gas limit.

  BondedEcon adds R5-2 (no deposit, no reservation), R5-4 (a hung appeal
  is paid from its lost bond only, by the no-majority row), the six of
  eleven rule and the ticket-level appeal exclusion with a six-ticket
  wallet. Package suite: 330 tests in 23 suites before, 365 in 28 after.

- reserve new bonded jobs only against bond nobody is releasing ([50bcd1c](https://github.com/yohimik/dispat/commit/50bcd1c17cde8ea77a7d8f34ecd65e2536035bc9)) (by yohimik, Claude Opus 5.5)
  DispatJury.admit compared the reservations with the lockable bond, which
  counts bond whose owner asked to leave. When slashes after a job's
  creation block shrank the bond that stays, a job funded later could lean
  on the leaving bond, seat past the juror's release time and hold its
  release back through the vault's cap.

  admit now requires the bond held now, outside releasing bond, to cover
  every reservation, beside the creation-block count, which never included
  it. A juror that asked to leave is then released at JUROR_RELEASE_SECONDS
  unless a job nobody ended still holds a reservation; the vault's cap stays
  as the safety net, and the walk asserts it binds only on such a job.

  Regressions in test/BondedR5.t.sol: a forty-day roll of funded jobs, a job
  created after the request without tickets or backing from the leaving
  bond, one created before it that seats and slashes it, and the slash case
  that failed before this change.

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

- give the bonded market's deploy order as the script runs it ([25af34d](https://github.com/yohimik/dispat/commit/25af34d36a907ee2aa8692b39e3706c3803afcea)) (by yohimik, Claude Opus 5.5)
  The marketplace section said to deploy the jury first, while the deploy
  script and the README's own deployment section deploy the settlement
  library first. Both now give the script's order: library, jury, then
  the marketplace, from one account. The dispute step now says that
  dispute reverts on a bonded job, whose client challenges instead.

- assert the bonded behaviours the mutation pass found unchecked ([0c84d7c](https://github.com/yohimik/dispat/commit/0c84d7ce9f53a7b82eb6219ff4eef6351816b610)) (by yohimik, Claude Opus 5.5)
  A mutation pass over the merged bonded contracts (136 mutants of the
  jury, stake vault, settlement library, marketplace and escrow) left 27
  alive against the package suite. BondedGaps kills 21 of them with
  behaviour assertions: a lapsed appeal keeps the first ruling's payouts
  and seat table, tickets follow the bond still lockable, a seat lock
  blocks the same bond in another case, an appeal needs all eleven seats,
  the appeal window ignores a late ruling, the creation gate reads bonds
  before the block and subtracts the client's bond as it stood then, a
  neutral escalation charges the disclosers the revealed seats' fees, a
  sponsor gets no bounty, an unseated challenge returns the bond, silence
  respects the forced deadline, disagreeing disclosers go to the jury,
  an all-silent job silences nothing, the disclosure window is at most a
  day, expiry escalates a disagreement and only the vault pays the escrow.

  It also shows a documented limit: one wallet holding the whole gate
  decides the first round alone and no appeal can be seated.

  The six survivors are equivalent at validated specs.

- state the bonded open market in the contracts' trust model ([c705978](https://github.com/yohimik/dispat/commit/c7059788d65679d408cc15fc6ab0c9ee7add1b70)) (by yohimik, Claude Opus 5.5)
  The trust-model paragraph still said the open market is refused until a
  bonded mode exists. The client now posts open-market work as bonded
  jobs: pinned miners stay the default, and the paragraph names the two
  assumptions the bonded mode rests on and points to the mining docs.

- check interleaved bonded jobs in the invariant suite ([b83d24f](https://github.com/yohimik/dispat/commit/b83d24f5052b65bc1da4bf654b355beef0065a53)) (by yohimik, Claude Opus 5.5)
  The old handler ran each job inside one call, so nothing interleaved.
  BondedWalker takes single calls over several open jobs and cases that
  share jurors and stake; the twelve seeded walks and a fuzzed invariant
  (48 runs x 200 calls) check conservation, per-account sums, locks backed
  by live jobs and seats, and that an ended job never settles again. After
  each run every job ends by permissionless calls and both vaults empty.

- replay the bonded review traces as regressions ([3dcf98c](https://github.com/yohimik/dispat/commit/3dcf98ceb68d67655ce10bc9818234ae238fcc3c)) (by yohimik, Claude Opus 5.5)
  The post-verification's attack and check traces and the economics
  re-check's three traces now run in the package suite. Each attack trace
  asserts that it reverts or fails to profit: lapsed seeds, empty or
  shallow pools, cut bonds, the absent-juror slash, first-round jurors on
  the appeal, the silent wallet's commission, a rogue jury, an open
  attach, the lone committer's fee and a late seatJury. New tests cover
  seed deadlines, late expiry, the creation gate, the release delay, the
  three-miner multiple and the silenced-job events.

- add a deploy script that checks the bonded market's wiring ([8d97cad](https://github.com/yohimik/dispat/commit/8d97cad3e58ac7cc8cc074cedb97780db7e023be)) (by yohimik, Claude Opus 5.5)
  The marketplace needs a linked library and a jury deployed first by the
  same account, and nothing checked the result. DeployBondedMarket deploys
  in that order, refuses a deployment whose jury, vault, escrow, treasury
  or library differ (WiringMismatch) and emits every address and runtime
  code hash. The README says how to verify a deployment before staking and
  what happens when nobody records a case's seed.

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

- hold a silent partner's pay to the discloser for the window ([68a9aab](https://github.com/yohimik/dispat/commit/68a9aab2caada4f06e934b210776a2bf75b4bc21)) (by yohimik, Claude Opus 5.5)
  e3 found that a discloser with a wrong digest was paid its rank share
  from the lock of a partner that stayed silent, since no jury ever looked
  at that digest. At the disclosure deadline the sponsors are still
  refunded at once and the silent committer still pays its fee and share,
  but the job becomes Silenced: the share is held in the pot and the
  disclosers stay locked for the challenge window, during which their
  digest can be challenged like a paid one, also by the silent committer.
  A conviction slashes the disclosers and returns the silent committer's
  share; an upheld digest or an unchallenged window pays the disclosers
  through resolve or a permissionless finalize. Disclosers that disagree
  among themselves go to the jury through escalate instead.

- lock eleven juror fees so lazy jurors lose ([e2b3e0b](https://github.com/yohimik/dispat/commit/e2b3e0bd6582a151aba136f94b7ecb0e7b9a60ea)) (by yohimik, Claude Opus 5.5)
  A juror that copies the paid digest without re-running the task earns
  (1 - g) f - g m f, an honest one f - c, where g is the share of its cases
  against garbage. With m = 3 laziness paid once nine in ten cases were
  mistaken challenges at a 2 % re-run cost; m = 11 lowers that bound to
  g > c / (12 f), at most 1/12 for any job whose fee covers the re-run.
  The juror and miner payoffs of the cartel model are unchanged.

- charge a silent bonded committer and only commission what is paid ([4797d44](https://github.com/yohimik/dispat/commit/4797d44665d2543cb29703b4ce3a400b6d330d84)) (by yohimik, Claude Opus 5.5)
  With maximumMiners equal to matches, one committed miner that never
  disclosed denied a bonded job for the price of gas. Its timeout now
  slashes one juror fee from its lock and burns it, so no party gains;
  the rest of the lock is released. The job then ends at expiry with the
  sponsors refunded in full and the disclosing miner unlocked and not
  charged; admission has closed by then, so the slot is not refilled.

  A partial escalation payout charged commission on the whole gross. The
  treasury now takes commission only on the shares actually paid, and the
  unfilled shares return to the sponsors with the commission they would
  have carried: with 10 S and one of two miners confirmed, 3.575 S go to
  the miner, 1.925 S to the treasury and 4.5 S back to the sponsor.

  Foundry: 217 tests including the griefing trace; the bonded invariant
  still holds over 128,000 random calls. Marketplace runtime 22,141 bytes.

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

- settle a matching quorum without waiting for a silent miner ([c74a408](https://github.com/yohimik/dispat/commit/c74a4089814824149d4ef3ae8b092fb8c80b1242)) (by yohimik, Claude Opus 5.5)
  A committed miner that never disclosed kept accept closed until the last
  minute before expiry, so one cheap identity deferred or voided an honest
  quorum's payment. Admission now records when it closed; from then on a
  committed miner has one disclosure window of 60 seconds, after which it
  can be timed out and accept proceeds. isAcceptable and isDisclosable let
  clients and miners act as soon as the contract allows. A disclosed result
  the quorum outvotes costs its miner the two timeout points.

  reportFailure was a free exit from a held slot: any nonzero hash ended
  the assignment without a penalty. The slot is now held until the client,
  which can decrypt the signed failure evidence, calls excuseFailure; an
  unexcused failure times out at its deadline like a missed one.

  The task timeout is capped at one day and the expiry at seven days ahead,
  so a silent miner cannot pin escrow for decades and a millisecond expiry
  is refused. Sponsors, the client included, can withdraw their deposit
  while no miner holds a confirmed slot, and confirm requires full funding.
  A top-up larger than the missing amount deposits the remainder and
  credits the excess instead of reverting behind a 1 wei front-run.

  Foundry: 197 tests pass, including the reviewer traces turned into
  regression tests. DispatMarketplace runtime is 13,107 bytes.

- distinguish timely command failures from missed deadlines ([852deb7](https://github.com/yohimik/dispat/commit/852deb77af7a472df58c5db3c8045ec0379a7b46)) (by yohimik, OpenAI GPT-6)

### Authors

- yohimik
- Claude Opus 5.5
- OpenAI GPT-6


## contracts/sonic/v0.1.0-rc.0 (2026-12-15)

### Features

- add GitHub-first builds and sponsored worker rewards ([3593717](https://github.com/yohimik/dispat/commit/3593717c015fbb7bce851c2242a0a1c2e53820f7)) (by yohimik)
  Pin GitHub worker priority and optional exclusive publication per run while
  preserving existing execution modes and orchestrator result verification.

  Pool native-token sponsorship for open-source command tasks. Pay the final
  accepted external executor, refund contributors after GitHub success or
  finished unsuccessful work, and preserve escrow during unknown outcomes.

  Validate GitHub policy, retry and refund accounting, replay protection, and
  withdrawal failures and reentrancy. All 160 Solidity tests and two launcher
  tests pass, together with formatting, build, and the local ledger demo.

- add Sonic CCME planning, ledger and execution package ([c219881](https://github.com/yohimik/dispat/commit/c21988137fba5365dfa72c420bfa7d7e1cd745c5)) (by yohimik)

### Authors

- yohimik
