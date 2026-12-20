# Dispat Solidity package (`sol`)

`sol` ports Dispat's normalized forward-release computation to Solidity for
[Sonic's EVM](https://docs.soniclabs.com/sonic/build-on-sonic). It also represents repository history as an
append-only local blockchain ledger, coordinates work across execution nodes, and escrows sponsored open-source
build rewards. A GitHub Actions runner can act as the first worker and the exclusive publisher. The existing Go CLI remains available.

The implementation follows the planning rules in
[CCME at `7bee84063815ad0e0018cfb9fccb5214ab3b1612`](https://github.com/yohimik/dispat/blob/7bee84063815ad0e0018cfb9fccb5214ab3b1612/specs/ccme-spec/SPEC.md).
That snapshot declares version `3.1.0-rc.12`. This is a bounded Solidity implementation of the normalized planning
and coordination rules, not a claim of complete CCME conformance. The boundaries below are part of its API.

## Build and test

The root Dispat configuration registers this directory as the independently versioned `sol` package. Its private
npm package, `@dispat/sol`, supplies the local toolchain and is a member of the root pnpm workspace. Run
`corepack enable` once, so `pnpm` is the version the root `package.json` pins:

```sh
cd contracts/sonic
pnpm install --frozen-lockfile --filter @dispat/sol
pnpm run build
pnpm test
pnpm run test:gas
pnpm run demo
```

The workspace lockfile, `pnpm-lock.yaml` at the repository root, pins the
[Foundry Forge](https://github.com/foundry-rs/foundry) executable to 1.7.1. No global Foundry
installation or `forge-std` checkout is required. The first build downloads the pinned native Solidity 0.8.28
compiler through Foundry's compiler manager. Later builds can use the local compiler cache.

Compilation enables the optimizer and IR pipeline and targets the Paris EVM. Tests execute locally in Forge and
require no RPC endpoint, wallet, private key, faucet funds, or deployment. `pnpm run format:check` checks Solidity
formatting; `pnpm run format` applies it. `pnpm run forge <arguments>` forwards arbitrary Forge arguments. The local
launcher executes the pinned platform binary directly so compiler and test failures return a nonzero exit status;
Foundry 1.7.1's npm wrapper does not preserve that status.

Use Node.js 20 or newer. An existing compatible Forge installation can also run `forge build` and `forge test`
directly from this directory with the same `foundry.toml` settings.

From the repository root, with a CLI built from this checkout:

```sh
dispat run tests --package sol --since all
dispat run build --package sol --since all
dispat run vet --package sol --since all
dispat run test:checks --package sol --since all
```

`test:checks` connects this package to the existing RC checks lane and runs formatting, the full Solidity suite, and
the local ledger demo. Package scripts install the pinned dependencies with lifecycle scripts disabled. The local Forge launcher preserves
the native executable's exit status, including failed tests. Package releases use `contracts/sonic/v{version}` tags,
update the package manifest, and record source through the existing Dispat release flow. The workspace lockfile does
not record the package's version, so a release leaves it unchanged. Releases do not deploy contracts or publish an npm
package.

## Components

| Contract or library | Responsibility |
| --- | --- |
| `DispatPlanner` | Pure release computation from a normalized snapshot, or a prepared history projection. |
| `DispatLedger` | Authorized, append-only commit DAG, normalized units, immutable release records, and hash-linked ledger events. |
| `DispatFederation` | Selects single, specified, or discovered repository histories and projects cross-repository boundaries. |
| `DispatExecution` | Pins a plan and task graph, accepts node claims and results, and retains uncertain work for reconciliation. |
| `DispatRewards` | Pools sponsor funds for open-source command tasks, pays accepted external builders, and refunds unused rewards. |
| `DispatMarketplace`, `DispatVerification` | Admit independent miners, commit results and verify matching disclosures in commitment order. |
| `DispatEscrow`, `DispatTreasury` | Hold native S, account for ranked payments and refunds, and control commission withdrawals. |
| `DispatReputation`, `DispatMiners`, `DispatProjects` | Maintain independent miner and client histories for the marketplace. |
| `DispatTaskGraph` | Validates command → publish → record prerequisites and provider ordering across the full package graph. |
| `CCMEHistory` | Ancestry, baseline selection, fresh/train windows, source delivery, corrections, and cancellation. |
| `CCMEChannels`, `CCMEVersion`, `CCMEGraph` | Channel precedence, version arithmetic, bounded propagation, and full-graph ordering. |

## A local blockchain as history

Deploy `DispatPlanner`, then `DispatLedger(planner, packages, edges)` on a local EVM. `pnpm run demo` executes this
lifecycle in Forge's local simulation; it uses neither an RPC endpoint nor transaction broadcasting.

The ledger's owner appends an entire commit with `appendCommit(id, parents, units)`. Commits and units receive stable
append-order indices. Parent bits identify earlier commits; branches and merges remain a DAG. The most recently
appended commit is the selected HEAD. `projectSnapshot()` projects only its reachable ancestry, remaps indices, and returns
the newest-first unit stream the planner consumes. `projectSnapshotAt(commitIndex)` selects another HEAD using the current
release inventory; it does not rewind Ethereum state to an earlier block.

Units supplied to `appendCommit` are in ascending, one-based order within the commit. Their `commitIndex` is the new
commit's index. `correctionTargets` uses permanent ledger unit indices; the ledger remaps them when producing a
snapshot. A commit's content cannot be amended by appending units later.

`appendRelease(packageIndex, commitIndex, version)` records an externally established publication. An identical receipt
is idempotent. The same package/version cannot point at another commit. No method deletes commits or release records.
Every mutation extends a hash chain containing the chain ID, ledger address, sequence, prior hash, record kind, and
payload hash. Ledger events expose those commitments. The owner supplies the facts; these hashes do not prove that a
Git server or external registry contains them.

`compute()` reads the ledger and returns a plan. Planning is read-only. Release receipts must be appended only after
the corresponding publication is known to have succeeded. A provider and consumer recorded on the same source commit
still require the external ordering/reconciliation discipline of CCME §19.3; a Git-style tag alone cannot establish
which external upload happened first.

## Normalized planner input

`CCMETypes.Snapshot` contains packages, commits, tags, resolved units, and dependency edges. Call `DispatPlanner.compute`
directly for one complete reachable history. `computePrepared` accepts the history facts produced by a multi-history
adapter; those facts are trusted numerical inputs rather than independently authenticated proofs.

The input contract is explicit:

- Package names are unique and sorted bytewise. Scope and provenance masks use this order.
- Commit IDs are nonzero, unique opaque `bytes32` values. Parents refer to lower indices, commits follow the
  normalizer's canonical topological order, and the final commit is HEAD. Every supplied commit must reach that HEAD.
  Commit dates do not determine ancestry or directive precedence.
- Units are ordered by descending commit index, then descending one-based unit index. Scope selection, type-to-bump
  mapping, footer parsing, and `inherit` on the bump axis have already been resolved. Direct scopes remain separate
  from bump and channel propagation scopes; zero target masks exclude every target. Depth zero disables an axis;
  `65535` traverses every reachable level within the package bound.
- Version fields use `uint64`. Stable has channel zero and counter zero. A prerelease channel is a left-aligned,
  zero-padded ASCII `bytes32`, with a numeric counter. Tags with another valid SemVer prerelease shape cannot be
  represented and must be rejected by the normalizer. Build metadata is stripped before normalization.
- Supply each package's initial stable version explicitly, normally `0.1.0`, and explicitly enable the default
  `preserveMajorZero` policy. Solidity's zero values do not insert configuration defaults.
- Corrections identify resolved unit indices and preserve whether scope was inherited or wildcard targets were used.
  Corrections apply before cancellation; published source work continues to support consumer catch-up.
- `propagates` and `ordersPublish` select the two edge sets. The union must be acyclic. Scope filters do not prune
  traversal; propagation does not restart at an intermediate consumer.

The kernel separates fresh admission from the train aggregate, derives delivery from provider records actually reached
by consumer release boundaries, resolves channels before bumps, reports held would-be versions, and computes publication
order over the whole graph before removing unchanged packages. Returned diagnostics use numeric CCME warning codes;
errors use `CCMEError` or an input/graph-specific custom error. Package-level diagnostics use unit index `65535`.

## History and execution modes

History selection and execution are independent axes.

| History mode | Selection |
| --- | --- |
| Single | Only the entry repository. |
| Specified | An explicit repository set, including the entry. |
| Discovered | The connected fleet reached from the entry through reciprocal peer links. |

The federation adapter consumes normalized repository inventories and explicit cross-repository boundary evidence.
Repository identities qualify history; identical commit IDs in different repositories are not the same revision.
Missing relevant boundaries and unresolved conflicting directives fail instead of being ordered by timestamps.
This is a blockchain adaptation of history selection, not a Git checkout/discovery client.

`DispatFederation.Input` carries each repository's identity, native snapshot, reciprocal peer mask, and inventory-wide
bump/channel target masks, plus cross-repository edges. `Boundary` rows bind a consumer's exact current baseline or
stable version to a qualified source commit. `Observation` rows identify the foreign history visible at a consumer's
cancellation commit. `MISSING_COMMIT_INDEX` explicitly means that no foreign revision was incorporated. These supplied facts are
trusted; a missing relevant row fails closed. Native direct scopes and correction targets stay repository-local.
Global directives from a control repository are not implemented.

Native wildcard corrections discard pending incoming bump and channel contributions per target without deleting the
provider's record or a published prerelease train contribution. A live wildcard whose scope also receives pending
foreign contributions fails with `InvalidInput("correction.foreignWildcard", unitIndex)`: this adapter does not
establish the cross-repository causal reach needed to apply that correction. Delivered foreign work, voided
corrections, and Single mode do not trigger this restriction. Cancellation observations do not supply a general
foreign-correction proof.

`compute` returns the selected repository mask and maps global package/unit indices back to their repository-local
identities. `prepare` returns the same merged snapshot and history facts for `DispatExecution.startPrepared`. The
tests exercise all nine combinations using these actual projections and complete command, publication, and recording
settlement. Discovered mode currently requires the selected reciprocal component to be a tree.

| Execution mode | Task acquisition |
| --- | --- |
| Compilation | All descriptors are stored up front; nodes claim a compiled ready task. |
| Interpretation | Nodes derive descriptors from the pinned input and submit them; the contract checks the committed descriptor and readiness. |
| Hybrid | Command descriptors are compiled; first-only publication and recording descriptors are supplied after their prerequisites settle. |

`DispatExecution.start` recomputes and pins the semantic plan. `startPrepared` accepts the same prepared history used
for federated computation and includes those facts in the input hash. All modes commit to the complete task graph and
produce the same semantic plan hash for identical inputs. They are distinct claim paths, not aliases for compilation.

Each planned package has one or more command tasks, exactly one publication task, and exactly one record task.
Commands precede publication; recording directly follows publication. The validator preserves provider command and
record prerequisites through unchanged intermediate packages. This implementation uses build readiness `build` and
requires a no-op publication descriptor for a package without an external artifact. Other build-readiness policies
and arbitrary CCME flow-stage semantics are not implemented by this validator.

Nodes register their command capacity and must be admitted to a run. Capacity applies across runs. Only the deploying
orchestrator can start runs, accept results, record, retry failed commands, cancel, or reconcile uncertain
outcomes. Publication also belongs to the orchestrator unless a run pins the GitHub-only publication policy below.
Repository lock identities must be the canonical actual participant set supplied by that orchestrator.
Within this coordinator, a repository belongs to at most one unfinished run. Independent coordinator contracts do
not share these locks.

An executor proposes its output digest; the orchestrator verifies it off-chain before accepting it. Attempt numbers
fence stale results. A failed command can be retried up to the configured bound. Unknown results retain the repository
lock and command capacity until the executor has stopped and the orchestrator records explicit reconciliation.
Publication is never automatically retried. Cancellation stops new work but permits recording a known successful
publication. `finish` refuses to release locks while a known successful publication is unrecorded.

## GitHub first, sponsored builders, optional GitHub-only publishing

Deploy `DispatRewards(execution)` alongside the coordinator. Workers, including the GitHub runner, register capacity
with `registerCapacity` and appear in `Start.nodes`. The orchestrator starts a run with `startWithPolicy(request,
policy)` or `startPreparedWithPolicy(request, history, policy)`:

```solidity
DispatExecution.RunPolicy memory policy = DispatExecution.RunPolicy({
    githubNode: githubRunner,
    githubPriorityUntil: uint64(block.timestamp + 5 minutes),
    githubPublishOnly: true,
    openSourceMetadataHash: keccak256(abi.encode(repositoryId, sourceRevision, licenseDigest))
});
uint256 runId = execution.startWithPolicy(request, policy);
```

`githubNode` identifies the project's first, normally free GitHub Actions worker. Until `githubPriorityUntil`, only
that node may claim commands. At the deadline, other admitted workers can claim commands that remain pending;
existing claims keep their executor and attempt. A zero deadline allows immediate fallback. The contract does not
start runners, stop running builds, or automatically retry a failed attempt. Failed commands still require
`retryCommand`; unknown attempts require reconciliation before retrying.

With `githubPublishOnly: true`, only the GitHub node can claim `Publish` tasks, including when another worker built
the artifact. `Record` tasks and all result acceptance remain with the orchestrator. With the option disabled,
publication retains the original orchestrator authority. The policy is pinned atomically at run creation and cannot
change later. `getRunPolicy` and `RunPolicyPinned` expose it without changing the semantic plan or graph hashes.
The original `start` and `startPrepared` methods retain their original behavior with an empty policy.

Sponsors fund command tasks with native S using `rewards.fund{value: amount}(runId, taskIndex)` before their first
claim. Funding is additive: multiple sponsors and repeat contributions increase the same reward pool. A nonzero
`openSourceMetadataHash` is required; it commits to the orchestrator's evidence of the repository identity, exact
revision, and open-source license. Workers should check the pool and pinned policy before accepting paid work.
There is no promised income for an unfunded task and no reward minting or implicit charge to a maintainer.

After the orchestrator accepts a successful command, anyone can call `settle(runId, taskIndex)`. A successful
external worker receives the pooled amount as withdrawal credit, attributed to the final accepted executor. If the
GitHub worker succeeds, sponsors can reclaim their contributions instead. A failed GitHub build followed by a
successful external retry pays the external worker. Publication and record tasks never earn a build reward.

Sponsors call `refund(runId, taskIndex)` to reclaim their own contributions after a successful GitHub build, or
after the run finishes with the command unsuccessful or unclaimed. A successful external builder's reward remains
payable even when its run is cancelled or finished. Claimed, proposed, or unknown commands cannot be refunded
until `refundableAfter(runId, taskIndex)`: 30 days (`REFUND_DELAY_SECONDS`) after the first funding, sponsors can
reclaim its own contribution of a pool the orchestrator has not resolved, so a lost orchestrator key does not
lock it. Each such refund lowers the pool (`getReward(runId, taskIndex).amount`); what remains stays payable to an
external success the orchestrator accepts later, and an accepted external success cannot be refunded. Workers
should finish paid work well before the delay ends, because sponsors may leave after it.
Builders and sponsors withdraw their credited balance with `withdraw(payable(recipient))`. Settlement and refunds
are recorded before native-token transfers; a failed withdrawal preserves the credit. There is no administrator
withdrawal of escrowed funds.

The GitHub worker's zero build reward is an accounting policy. Standard GitHub-hosted runners are free for public
repositories, while private repositories, larger runners, storage, and caches have their own billing rules; consult
[GitHub Actions billing](https://docs.github.com/en/billing/concepts/product-billing/github-actions). Sonic transaction
gas still needs funding.

Runner identity, GitHub hosting, source availability, and license eligibility are supplied by the orchestrator; the
contract does not authenticate GitHub OIDC tokens or webhooks. An off-chain adapter must establish those facts and
verify build outputs before acceptance. Keep Git push and registry publication credentials on the GitHub runner and
enforce repository/registry permissions there: on-chain task authorization alone cannot prevent a machine with its
own credentials from writing to an external service. This package supplies the contract side of that workflow;
GitHub workflow wiring and remote worker transport are separate integrations.

## Sonic marketplace

Deploy the `DispatBondedSettlement` library first, then a `DispatJury`, then `DispatMarketplace(treasury, jury)`
linked to that library, all from one account: the marketplace creates its own escrow, reputation and stake
contracts, and the jury attaches to it once. Deployment and verification are described in [Deploy and verify the bonded market](#deploy-and-verify-the-bonded-market).
Its client is the wallet opening the job. The existing `DispatExecution` and `DispatRewards` APIs keep their separate sponsored-build policy.
The Go first node retains Git and release authority. It checks the signed evidence before accepting a result.
Contracts store commitments and wallet addresses. Keep repository URLs, scripts, logs, artifacts and secrets
off-chain. Treat the public commitments, amounts and timing as observable.

1. Call `openJob(spec)` with a `MarketTypes.JobSpec`. The ID is
   `keccak256(abi.encode(block.chainid, address(this), msg.sender, spec))`. The recipe commits to the Go work
   descriptor with an empty job ID. The policy commits to the offer terms. The first attempt is 1. Only a
   cancelled or expired partition can advance to its next attempt, up to 64. Use `openJobs` and `acceptJobs`
   for atomic batches of up to 32. Batch creation requires full funding.
2. Set the gross reward to zero or at least 32 wei. Sponsors can complete a partial deposit through
   `escrow.fund(jobId)`. Claims require full funding. A reservation lasts at most five minutes and occupies no
   execution slot. The client checks the Git identity and wallet proof before `confirm(jobId, miner)`. This
   starts the binding deadline, at most one day (`MAXIMUM_TIMEOUT_SECONDS`). The absolute expiry is at most seven
   days ahead (`MAXIMUM_LIFETIME_SECONDS`), so a value in milliseconds is refused. A timely `reportFailure`
   records the hash of the miner's signed failure evidence and keeps its slot. The client verifies the evidence
   off-chain and calls `excuseFailure(jobId, miner)`: the miner leaves without payment or penalty. A failure
   the client does not excuse times out at the assignment deadline and costs the same two points as a missed
   deadline. While no miner holds a confirmed slot, any sponsor, the client included, can take its deposit
   back with `withdrawFunding(jobId)`; confirmation requires the pool to be fully funded again. A contribution
   larger than the missing amount deposits the remainder and credits the excess to the sender.
3. Each miner sends `commitResult` with the value returned by `computeCommitment(jobId, miner, digest, salt)`.
   Use a fresh private salt. Supported policies require one of one, two of two, two of three or three of three
   matches. A third miner can resolve a disagreement the client records before disclosure. The client can `seal` once all active
   miners have committed and the minimum count is met. Disclosure also opens at the maximum commitment count
   or two minutes before expiry. The first disclosure closes admission. `isDisclosable(jobId)` tells a miner
   that it can reveal; it does not need to wait for the client.
4. Miners `reveal` before the final minute. Once admission has closed, each committed miner has one minute
   (`DISCLOSURE_SECONDS`) to disclose; after that it can be timed out. Anyone, a paid miner included, calls
   `accept` with the matching digest when `isAcceptable(jobId, digest)` is true: a quorum has disclosed it and every other
   active miner has disclosed or reached its deadline. A silent miner therefore delays a matching quorum by
   at most that minute, and only the silent miner is penalized. A disclosed result that the quorum outvotes
   costs its miner two points. The escrow credits 35% of the gross reward to the immutable treasury
   and splits the remaining 65% among matches. One miner receives the entire pool, two receive 55% and 45%,
   and three receive 40%, 35% and 25%. The first match receives integer rounding residue. Commission fractions
   carry across partitions of the same client, run and task. Ranking uses transaction inclusion order for valid
   commitments. Network latency can affect it.
5. The client can `cancel` before active work. Anyone can call `expire` after the absolute deadline: it pays a
   disclosed quorum exactly as `accept` would and otherwise cancels the job, after which each sponsor calls
   `escrow.refund(jobId)` for their own credit. Within seven days of settlement (`DISPUTE_SECONDS`) the client
   can `dispute(jobId, miner, evidenceHash)` a paid miner whose delivered artifacts do not match the paid
   digest: the dispute moves no money, costs that miner two points and is counted in
   `reputation.clientActivity(client).disputes`, so miners can refuse clients that dispute often. `dispute`
   reverts with `NotReady` on a bonded job: its client challenges the digest inside the challenge window instead. Use `escrow.withdraw(recipient)` to transfer credits.
   The optional `DispatTreasury` wrapper supports two-step changes of its owner. Only the configured treasury
   receives this marketplace's commission. An independent deployment can name a different treasury.

Both reputation scores start at zero. A settled job earns one point per whole S of its gross reward, at most
three per logical task (`SCORE_UNIT_WEI`, `MAXIMUM_TASK_POINTS`); a job paying less than 1 S, an unpaid one
included, earns nothing and is not counted as a completed task. Both sides earn at most five points per
counterparty per UTC day. One peer caps the score at 20, two to four at 50 and five or more at 100. A missed
confirmed deadline, an unexcused failure report, a commitment not disclosed in its window, an outvoted
disclosure and a client's dispute each cost the miner two points, floored at zero; a disagreement the reveals
refute costs the client two points. Expiry alone cannot prove a process has stopped. Reconcile physical
execution separately before reusing its capacity.

In two of three, the client confirms at most two miners until it calls `recordDisagreement(jobId)`, which is
possible only while both have committed and admission is open. If the first two committers then reveal the
same digest, the claim was false: only they are paid, at the pair split, and the client loses two points, so a
wallet of the client's own admitted that way recovers nothing. Neither the client nor a sponsor of the job can
hold a slot.

Trust model. By default the Go client pays only miners the project pinned by key. With `openMarket` it posts paid
work for unpinned miners as bonded jobs: each miner locks stake for its slot, the payout waits for a challenge
window, and a challenge goes to a jury seated by ticket from bonded jurors, whose ruling moves the stakes and
bonds. This assumes that no single operator holds a large share of the juror pool and that someone with the
public inputs re-executes and challenges within the window; see the mining configuration in the docs
(`packages/docs/docs/configuration/mining.md`) for the bonded mode, its limits and its commands. Pinned jobs
keep the rules below: a matching quorum is paid whatever it delivered, a dispute returns no money, and an
honest minority or the client can lose points when a colluding quorum wins. What the contracts enforce: escrow conservation and pull payments; payment of a disclosed
quorum by anyone, and at expiry, with the commission; that a revealed result was committed before any
disclosure and is bound to its miner and job; penalties for missed deadlines, unexcused failures, undisclosed
commitments, outvoted results and refuted disagreements; that the client and a job's sponsors are not its
miners; points only for paid work, so a score of 100 costs about 35 S of commission plus gas over four days
with five counterparties, against about 5 S of gas before. What they cannot enforce: that two addresses
belong to different people, so one operator with several funded wallets can still fill a quorum or supply
the deciding third result in a genuine disagreement and recover a share; that a matching quorum ran the
command or produced correct artifacts, which the contract never sees (the Go client refuses output-less
tasks outside pinned miners and checks delivered artifacts against the paid digest, and a client's dispute
costs a miner points but moves no money); that parties who trust each other do not settle off-chain and
cancel, which avoids the commission. The Go first node mines release stages, whose outputs it publishes, only
on miners pinned by key or under a quorum of at least two matching results. A sponsor of someone else's job trusts that client's choice of miners
and can leave only while no miner holds a slot. The marketplace has no pause, upgrade or owner; commission
and treasury are immutable, so a fix means a new deployment with a fresh reputation history. Check the
treasury address before funding: an address that cannot call `escrow.withdraw` keeps its commission credit for
ever. For `DispatRewards`, check `rewards.execution()` and its `orchestrator()` before funding.

### Deploy and verify the bonded market

The bonded market is the `DispatBondedSettlement` library, linked into the marketplace, and five contracts:
`DispatJury`, `DispatMarketplace`, and the `DispatStake`, `DispatEscrow` and `DispatReputation` contracts the
marketplace creates in its constructor. Deploy them with the script, from one account:

```sh
DISPAT_TREASURY=0x... node scripts/forge.mjs script script/DeployBondedMarket.s.sol:DeployBondedMarket \
  --rpc-url <url> --broadcast
```

Forge deploys the library first, then the script deploys the jury and the marketplace. The jury accepts only a
marketplace deployed in a transaction of its own deployer, so nobody can attach it between the two
transactions. The stake vault accepts only a jury whose runtime code hash equals `JURY_CODE_HASH`, the hash of
this package's `DispatJury` (a test keeps the two equal), so a marketplace deployed with any other jury
contract fails to deploy. The script then checks the wiring and emits `BondedMarketDeployed` with every address
and runtime code hash; it reverts with `WiringMismatch` when anything differs.

Before staking or bonding, check a deployment yourself:

1. Build this package at the release you trust and compare the marketplace's runtime code with the build,
   with the library address substituted for its link placeholder.
2. Compare the library's runtime code with the build. A deployed library carries its own address in its first
   bytes, so compare it with that address substituted.
3. Read `marketplace.stake()`, `marketplace.jury()` and `marketplace.escrow()`. Check that
   `stake.marketplace()` and `jury.marketplace()` name the marketplace, `stake.jury()` names the jury,
   `jury.stake()` names the vault, and `escrow.treasury()` is the treasury you expect.
4. Check that the jury's code hash equals `stake.JURY_CODE_HASH()`. The vault already refused any other jury,
   but the check needs no trust in the vault's code.

Recording a case's seed with `draw` is the duty of every juror holding tickets for the job and of every party.
A seed block that lapses, or whose hash reads as zero, only schedules another (`SeedRescheduled` counts them);
a round with no recorded seed a day after it opened lapses: a challenge leaves the paid digest in force and
loses its bond, an escalation ends neutral, an appeal leaves the first ruling and loses its bond. A party that
alone watches can let seed blocks lapse until one suits it; that helps only when no honest ticket holder is
watching, in which case no honest ticket is claimed either. Block history beyond 256 blocks (EIP-2935) would
remove this and is not used.

The vault obeys only its creating marketplace and that jury; neither has an owner, a pause or an upgrade. A
contract whose code does not match the build is not this market, whatever it calls itself.

### Go client and local verification

The standard Go CLI reads the configured chain ID, marketplace address and RPC environment variable. Use a
trusted endpoint. Signing requires an explicit signer environment variable and a positive gas cap. Concurrent
shards queue on the signer journal. If a submission is uncertain, repeat the same operation with the same
arguments to reconcile the original transaction. Keep the owner-only journal under the user configuration
directory at `dispat/sonic`. Recent job discovery retains up to 128 IDs and starts with up to 2,048 blocks.
Look up older jobs directly by ID.

```sh
dispat marketplace estimate '10 S' 2
dispat marketplace jobs
dispat marketplace jobs "$JOB_ID"
dispat marketplace balance "$WALLET"
dispat miner reputation "$WALLET"
dispat miner earnings "$WALLET"
```

`dispat marketplace fund "$JOB_ID" '1 S'` sends a contribution. `dispat marketplace refund "$JOB_ID"` credits
the sponsor after cancellation or expiry and can first finalize an elapsed deadline. `dispat marketplace
withdraw` and `dispat miner withdraw` transfer the configured project or miner signer's available credit.
The first node journals each job it opens and cancels or expires and refunds it when the job fails; a later
run with the same signer refunds the expired jobs an earlier run left funded. A miner journals its salt and
digest before `commitResult` and reveals journaled commitments after a restart. These commands spend gas. Windows supports read-only
queries. The TinyGo build requires the standard Go binary for Sonic operations.

After `pnpm run build` in this directory, regenerate the client ABI subset from the repository root with the
matching go-ethereum v1.16.7 generator. The optional test starts a disposable loopback Anvil process with
fresh test identities and checks settlement through the generated Go bindings.

```sh
go install github.com/ethereum/go-ethereum/cmd/abigen@v1.16.7
sh services/dispat/internal/sonic/bindings/generate.sh
DISPAT_TEST_ANVIL="$(command -v anvil)" go test -count=1 -run TestLocalEVM ./services/dispat/internal/sonic
```

Set `DISPAT_TEST_MINER_DOCKER=1` on that invocation to run a second paid job with two isolated
Docker workers and disposable source and result repositories. The test checks the artifact, treasury
credit, miner histories and isolation from the signers and host Docker socket. It uses a pinned Alpine
image and only the local test chain.

## Supported boundary and limits

The Solidity code does not parse commit messages, authenticate external Git history, run shells, transfer build
artifacts, rewrite manifests, or contact registries. It supplies on-chain computation and coordination for an
off-chain normalizer and executor. It does not implement the CCME external VCS adapter, explicit rollback protocol,
shared-version groups, range-aware suppression, configurable governance limits, or every textual diagnostic.
The exact-version major-jump limit is fixed at the specification default of one. The owner/orchestrator is a real
authority boundary; this is not a permissionless publication or consensus protocol.

A planner snapshot is bounded to 64 packages, 256 commits, 256 units, 512 tags, and 512 edges. An execution graph has
at most 256 tasks and 64 admitted nodes, with 1–64 command attempts. Federation accepts at most 16 repository
identities and 64 inventory packages; its selected totals must fit the planner bounds. It accepts at most 2,048
baseline/stable boundary rows and 4,096 cancellation observations. These are rejection limits, not throughput or
gas guarantees. Worst-case inputs can exceed a node's call/transaction gas budget. Do not truncate old history to fit:
that can erase release debt. Archival checkpoints would need a separately specified proof-preserving format.

Tests execute locally, including fuzzed history immutability and version properties. Public Sonic deployment,
network-load behavior, external executor integration, and a complete Appendix B conformance campaign are separate
work. Sonic's documented network settings are [mainnet chain 146 and testnet chain 14601](https://docs.soniclabs.com/sonic/build-on-sonic/getting-started);
this package never chooses a network or reads a private key automatically.

## License

This package's source is GPL-3.0-or-later, following the CCME specification-derived source policy in the repository's
root `LICENSE`. The full GPL version 3 text is included in [LICENSE](LICENSE).
