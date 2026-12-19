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
    resultRepository: https://example.org/team/results.git
    resultVisibility: public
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
must be readable by anyone, because jurors fetch them. Miners you do not know need write access to the result
repository's `dispat-mining/` branches, so give them a separate result repository rather than the project's.

Before you enable `openMarket`, run `dispat marketplace pool` to see whether the juror pool passes the
[pool check](#the-pool-check) for `rewards.perTask`.

Configuration loading refuses `openMarket: true` without `visibility: public`, without a `verification` block whose
`requiredMatches` is 2 or 3 and whose `maximumMiners` equals it, or with a `bonded` value outside its bounds. A
`bonded` block without `openMarket: true` is refused too.

| Key under `decentralized` | Default | Bounds | What it does |
| --- | --- | --- | --- |
| `openMarket` | `false` | | Pays miners the project has not pinned, as bonded jobs. Needs `visibility: public`. |
| `bonded.stakeMultiple` | `9` | 3 to 19 | How many times its own share each committing miner locks. |
| `bonded.challengeWindow` | `1h` | `1h` to `72h` | How long a payout can be challenged before anyone may finalize it. The run waits this long for each bonded task. |
| `bonded.challengeProbability` | `max(0.2, 2/(1+stakeMultiple))` | above `1.2/(1+stakeMultiple)`, at most 1 | The share of payouts the first node re-executes. |
| `bonded.allowShallowPool` | `false` | | Lowers the pool check's 64 dependable tickets to 32; its other rules still apply. |

The contract also enforces a 2 S minimum per job, a 10-minute to 1-day disclosure window (dispat offers 15 minutes)
and the stake multiple and challenge window bounds above.

## Budget for challenges

A challenge bonds five juror fees, and the first node charges its challenges to the run budget like rewards. A juror
fee is 5 % of a job's reward and at least 0.1 S.

- To post, `rewards.maximumPerRun` must cover the task's reward and one challenge bond for each of its jobs: 12.5 S for
  a 10 S job, 125 S for a 100 S job.
- To challenge, both what the run budget has left and the signer's wallet must cover the challenge bond and an appeal
  bond, sixteen fees in all: 8 S for a 10 S job, 80 S for a 100 S job. Without them the challenge is refused with the
  amounts it needs, and the payout stays unchallenged.

Size the budget and the wallet for the second rule: a run that can post a job but cannot challenge it has lost its
sampling.

## What sampling costs

The first node re-executes a paid digest with probability `challengeProbability`, on its own Docker runtime with the
default miner limits. Each sample is one more run of the task. When the digest matches, nothing more happens. When it
differs, the first node announces the offer on chain, journals its own digest, bonds five fees and challenges, and
the task fails in that run. As the job's client it gets its bond back when the jury convicts, without a bounty. When
the jury upholds the paid digest by a strict majority, the bond pays the jurors. A sample that cannot run leaves the
payout unchallenged and logs a warning.

Returned bonds and bounties are credited in the stake vault, not the escrow, so `dispat marketplace withdraw` does not
move them. `dispat miner stake withdraw` does, run with a miner configuration whose signer is the project's.

The floor exists because a cheating quorum loses `stakeMultiple` times its share when caught, so cheating pays while
the chance of being caught is below about `1/(1+stakeMultiple)`. A quorum wallet that front-runs the client's
challenge recovers one bond of its slash, which raises the floor to about `1.2/(1+stakeMultiple)`. Configuration
loading refuses a probability at or below it.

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

A ticket is **dependable** when its bond stood three days before the creation block, at the creation block, and still
stands now. Three days exceed the longest challenge window. The rest of the snapshot is bond that arrived shortly
before the job or has left since, and may return only to claim a seat. The check refuses the job unless:

- the pool holds at least 64 dependable tickets;
- the other tickets are at most a quarter of the dependable ones;
- no wallet holds more than a tenth of the dependable tickets;
- the juries it has seen sit had at least nine tenths of their seats reveal a vote, over the last 64 seated rounds.
  When no jury has sat yet the check passes with a warning that the pool's online share is assumed, not measured.

At 100 S a seat lock is 55 S, so 64 dependable tickets take 3,520 S of juror bond. `bonded.allowShallowPool: true`
lowers only the first rule, to 32 dependable tickets, and logs a warning; the other rules still apply. An unseatable
jury leaves whatever digest was paid in force, and a small pool lets a small cartel hold many seats.
`dispat marketplace pool` runs the check for `rewards.perTask`, and `dispat marketplace pool <jobId>` for a posted job.

The check cannot see who owns a wallet: one operator with many wallets passes the tenth rule. It cannot see whether
jurors re-execute or whether they will be online for this job, and bond a cartel placed more than three days ahead
counts as dependable. Turnout counts seats that revealed a vote among seats seated; winning tickets that were never
claimed are not recorded on chain.

## A bonded task in a run

1. The first node checks the pool and opens the job.
2. Miners commit with stake locked, then reveal. A matching quorum is accepted and the window starts.
3. The first node samples the payout and challenges a mismatch.
4. It waits for the window, then finalizes the payout itself if no miner has, and installs the first delivery whose
   artifacts hash to the paid digest.
5. If the miners disagree, it announces the offer and sends the job to the jury; the task fails in that run.

A challenged or escalated job outlives the run. The miners' and jurors' duty loops take it to its end, and the
sponsors' money is refunded by a conviction, a neutral verdict or the silence rule without the first node.

## Keep the client duty running

A run does not appeal. When the first round upholds a payout your run challenged, only
[`dispat marketplace duty`](../cli/marketplace.md#the-client-duty) appeals it, within the one-day appeal window. Run it
on the project's signer while challenged or disputed jobs are open:

```sh
dispat marketplace duty
```

It also draws, seats, rules, closes and resolves the cases on your jobs, finalizes payouts and refunds the escrow of
ended jobs. `dispat marketplace case status <jobId>` shows one job and the step that is due.
