import BondedStatus from './_status.mdx';

# Post bonded jobs

A project on the open market pays miners it has not pinned. In exchange it waits for a challenge window before
installing each result, re-executes a sample of payouts itself, and depends on a juror pool it does not control.
Start with [Running tasks on miners](../configuration/mining.md) and an unpaid task; this page adds what bonded mode
changes.

<BondedStatus />

## Configure the project

```yaml title="Project dispat.yaml"
runtime:
  type: docker
  image: node:24-alpine

execution:
  timeouts:
    admission: 5m
    task: 30m
  decentralized:
    enabled: true
    tasks: true
    visibility: public
    openMarket: true
    identityKeyEnv: PROJECT_SEED
    artifactsRepository: https://example.org/team/artifacts.git
    artifactsVisibility: public
    verification:
      mode: quorum
      requiredMatches: 2
      maximumMiners: 2
    bonded:
      stakeMultiple: 9
      challengeWindow: 1h
      challengeProbability: "0.2"
    rewards:
      perTask: "10 S"
      maximumPerRun: "50 S"
      maximumGasPerRun: "2 S"
      maximumCommission: "35%"
    sonic:
      chainId: 14601 # Sonic testnet
      rpcEnv: SONIC_RPC_URL
      signerEnv: PROJECT_SONIC_KEY
      marketplace: "<marketplace address>"

scripts:
  verify: node --test

mining:
  scripts:
    verify:
      placement: miner
      timeout: 10m
```

Run `dispat compute docker --write` so the image is pinned by digest, and commit the configuration: a bonded offer
names the exact source commit, and its commands and image must appear in that commit. The repository and the image
must be readable by anyone, because jurors fetch them. Miners you do not know need write access to the artifacts
repository's `dispat-mining/` branches, so give them a separate artifacts repository rather than the project's.

Before you enable `openMarket`, run `dispat marketplace verify-deployment` to check the marketplace you configured,
and `dispat marketplace pool` to see whether the juror pool passes the [pool check](#the-pool-check) for
`rewards.perTask`.

Configuration loading refuses `openMarket: true` without `visibility: public`, without a `verification` block whose
`requiredMatches` is 2 or 3 and whose `maximumMiners` equals it, with a `bonded` value outside its bounds, or with
`requiredMatches: 3` and a `bonded.stakeMultiple` below 5. A `bonded` block without `openMarket: true` is refused too.

| Key under `decentralized` | Default | Bounds | What it does |
| --- | --- | --- | --- |
| `openMarket` | `false` | | Pays miners the project has not pinned, as bonded jobs. Needs `visibility: public`. |
| `bonded.stakeMultiple` | `9` | 3 to 19 | How many times its own share each committing miner locks. Three matches need at least 5. |
| `bonded.challengeWindow` | `1h` | `1h` to `72h` | How long a payout can be challenged before anyone may finalize it. The run waits this long for each bonded task. |
| `bonded.challengeProbability` | `max(0.2, 2/(1+stakeMultiple))` | above `1.2/(1+stakeMultiple)`, at most 1 | The share of payouts the first node re-executes. |
| `bonded.allowShallowPool` | `false` | | Lowers the pool check's 64 dependable tickets to 32; its other rules still apply. |

The contract also enforces a 2 S minimum per job, a 10-minute to 1-day disclosure window (dispat offers 15 minutes),
the stake multiple and challenge window bounds above, and the juror pool's capacity: a fully funded bonded job reserves
16 seat locks of juror bond until it ends, and the contract refuses the funding with `ShallowPool` unless bond from
before the job's creation block, outside the client's own, and bond held now, neither counting bond being released,
cover every open job's reservation and this one.

## Budget for challenges

A challenge bonds five juror fees, and an appeal of a ruling that upholds the paid digest eleven more. The first node
charges both to the run budget like rewards. A juror fee is 5 % of a job's reward and at least 0.1 S.

- Per task: `rewards.maximumPerRun` must cover the task's rewards and sixteen juror fees for each of its jobs, or the
  first node refuses the task.
- Posting: the first node posts a bonded job only when what the run budget has left and the signer's wallet both hold
  its reward and those sixteen fees: 18 S for a 10 S job, 180 S for a 100 S job. Otherwise it refuses the job with the
  amounts.
- Challenging: both must still hold the challenge bond and an appeal bond, 8 S for a 10 S job and 80 S for a 100 S
  job. Without them the challenge is refused with the amounts it needs.

Every job a run posts can therefore be challenged and appealed once from the money set aside for it.

## What sampling costs

The first node re-executes a paid digest with probability `challengeProbability`, on its own Docker runtime with the
default miner limits. Each sample is one more run of the task. When the digest matches, nothing more happens. When it
differs, the first node announces the offer on chain, journals its own digest, bonds five fees and challenges, and
the task fails in that run. As the job's client it gets its bond back when the jury convicts, without a bounty. When
the first round upholds the paid digest, [`dispat marketplace duty`](#keep-the-client-duty-running) appeals within the
appeal day. When the final ruling upholds it by a strict majority, the bond pays the jurors. A sample that cannot run
leaves the payout unchallenged and logs a warning.

Returned bonds and bounties are credited in the stake vault, not the escrow, so `dispat marketplace withdraw` does not
move them. `dispat marketplace stake status` shows them and `dispat marketplace stake withdraw` pays them out to the
project signer, or to the recipient it names.

The floor exists because a cheating quorum loses `stakeMultiple` times its share when caught, so cheating pays while
the chance of being caught is below about `1/(1+stakeMultiple)`. A quorum wallet that front-runs the client's
challenge recovers one bond of its slash, which raises the floor to about `1.2/(1+stakeMultiple)`. Configuration
loading refuses a probability at or below it. A probability below `2/(1+stakeMultiple)` is accepted with a warning
when the run starts: `it is above the refusal floor, but a garbage quorum then breaks even with about 0.38 of the
jury's seats instead of 0.5`.

| `stakeMultiple` | Refused at or below | Default |
| ---: | ---: | ---: |
| 3 | 0.3 | 0.5 |
| 9 | 0.12 | 0.2 |
| 19 | 0.06 | 0.2 |

A client that samples less than its configuration says, or is offline during the window, removes the risk that makes
cheating unprofitable; see [Risks and assumptions](./risks.md).

## The pool check

A jury seats from bonds as they stood before the job's creation block, and the pool check reads the pool the same
way: at the next block for a job the first node is about to post, and at the job's creation block for a miner
inspecting a posted one. It counts tickets for the job's reward, each wallet's bond divided by the seat lock of 11
juror fees, outside the job's parties: the client, and the miner when the miner checks.

For a job not yet posted it first measures what the contract measures when the job is funded, and names it: the bond
held before the next block outside the client, and the bond held now, neither counting bond being released, less what
open bonded jobs already reserve, must cover the job's 16 seat locks, or the chain would refuse the funding with
`ShallowPool`. That capacity counts bond, not wallets. Its refusal begins `the juror pool's capacity is exhausted
(ShallowPool)`, gives the amounts and ends `Wait until open bonded jobs end, lower the reward, or post the work as
pinned jobs`. The stricter rules below follow.

A ticket is **dependable** when its bond stood three days before the creation block, at the creation block, and still
stands now. Three days exceed the longest challenge window. The rest of the snapshot is bond that arrived shortly
before the job or has left since, and may return only to claim a seat. The check refuses the job unless:

- the pool holds at least 64 dependable tickets;
- the other tickets are at most a quarter of the dependable ones;
- no wallet holds more than a tenth of the dependable tickets;
- the juries it has seen sit had at least nine tenths of their seats reveal a vote, over the last 64 seated rounds;
  rounds whose reveals have not ended are left out. When no jury has sat yet the check passes with a warning that the
  pool's online share is assumed, not measured.

At 100 S a seat lock is 55 S, so each open 100 S job reserves 880 S of juror bond, and 64 dependable tickets take 3,520
S. `bonded.allowShallowPool: true` lowers only the first rule, to 32 dependable tickets, and logs a warning; the other
rules still apply. An unseatable jury leaves whatever digest was paid in force, and a small pool lets a small cartel
hold many seats. The tenth rule also leaves every appeal seatable: an appeal bars only the appellant and the tickets
that sat in the first round, so a pool the check admits keeps at least 24 other dependable tickets for the appeal's
eleven seats. A juror that splits its bond over many wallets can still decide both rounds; see [Risks and
assumptions](./risks.md#one-wallet-can-decide-both-rounds).
`dispat marketplace pool` runs the check for `rewards.perTask`, and `dispat marketplace pool <jobId>` for a posted job.

The check cannot see who owns a wallet: one operator with many wallets passes the tenth rule. It cannot see whether
jurors re-execute or whether they will be online for this job, and bond a cartel placed more than three days ahead
counts as dependable. Turnout counts seats that revealed a vote among seats seated; winning tickets that were never
claimed are not recorded on chain.

## A bonded task in a run

1. The first node checks the deployment, the pool and its budget and wallet reserve, then opens the job.
2. Miners commit with stake locked, then reveal. A matching quorum is accepted and the window starts.
3. The first node samples the payout and challenges a mismatch.
4. It waits for the window, then finalizes the payout itself if no miner has, and installs the first delivery whose
   artifacts hash to the paid digest.
5. If the miners disagree, it announces the offer and sends the job to the jury; the task fails in that run.

A challenged or escalated job outlives the run. The miners' and jurors' duty loops take it to its end, and the
sponsors' money is refunded by a conviction, a neutral verdict or the silence rule without the first node.

## Keep the client duty running

A run does not appeal. When the first round upholds a payout your project challenged, by a run or by hand with
`dispat marketplace case challenge <jobId> [digest]`, only [`dispat marketplace duty`](../cli/marketplace.md#the-client-duty)
appeals it, within the one-day appeal window. Run it on the project's signer while challenged or disputed jobs are
open, and for a day after any challenge on your jobs, whoever challenged:

```sh
dispat marketplace duty
```

It also records, reschedules or lapses the seed of each case on your jobs, seats, rules, closes and resolves them,
finalizes payouts and refunds the escrow of ended jobs. A run that ends while its bonded jobs still need the duty
warns for each one: keep the duty running from the project with the same signer until the time the warning names, a
day longer once anyone challenges the job, and then until `dispat marketplace case status <jobId>` shows the job
final. Recording the seed is every party's duty: a round whose seed
nobody records within a day lapses, and a lapsed challenge loses its bond.

The silence rule cancels a job's escrow at once, and the duty takes the deposit back on its next pass, also when the
silent miner's challenge has already made the job disputed; the disclosers' pay waits for the challenge window.
`dispat marketplace refund <jobId>` takes the deposit back right away.

When a pass cannot read one of the jobs the signer opened, the duty logs `opened Sonic job not read` with the job
and the error, leaves that job until the next pass, 30 seconds later, and goes on with the others. A warning that
repeats for a job means the chain endpoint does not answer for it: fix the endpoint before the job's challenge or
appeal window closes, or take the due step by hand with `dispat marketplace case next <jobId>`.
`dispat marketplace case status <jobId>` shows one job and the step that is due.
