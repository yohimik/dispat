# The marketplace command

Use `dispat marketplace` in a project to quote Sonic rewards, inspect jobs and manage the escrow the project signer
funds. For the bonded open market it also measures the juror pool, takes single steps of a bonded job, and runs the
client's duty loop. [Running tasks on miners](../configuration/mining.md) configures the project, and
[Post bonded jobs](../marketplace/clients.md) explains the bonded actions.

```
dispat marketplace <action> [arguments] [--reward <amount>]
```

The actions read the project's `execution.decentralized` settings and sign with its `sonic.signerEnv`. Write amounts
with their unit, for example `'10 S'`.

## Quote, inspect and fund

| Action | What it does |
| --- | --- |
| `estimate [amount [matches]]` | Print the commission and the ranked payments of one successful job, before gas. The amount defaults to `rewards.perTask` and the match count to `verification.requiredMatches`, or one. It runs outside a repository too. |
| `jobs [jobId]` | List the recent marketplace jobs, or show one. |
| `balance [wallet]` | Show an account's escrow credit and scores. The default wallet is the signer's. |
| `fund <jobId> <amount>` | Contribute to a job's escrow, within `rewards.maximumPerRun`. |
| `refund <jobId>` | Credit the signer's contribution back after the job was cancelled or expired, ending an elapsed open job first. |
| `withdraw [recipient]` | Transfer the signer's escrow credit. |

## Juror pool

`dispat marketplace pool [jobId] [--reward <amount>]` measures the juror pool that would judge a job. Without a job
ID it measures a job created now with this reward, `rewards.perTask` when not given and 2 S without either; with one it
measures that job at its creation block, at its reward and without its client. It prints the same figures as
[`dispat miner pool`](./miner.md#juror-pool), applies the [pool check](../marketplace/clients.md#the-pool-check) with
`bonded.allowShallowPool`, and exits `1` when the check refuses the pool. Run it before enabling `openMarket`.

## Bonded job steps

`dispat marketplace case <action> <jobId>` takes one step of a bonded job or of its case with the project signer. The
actions are those of [`dispat miner case`](./miner.md#bonded-job-steps) except `claim-seat` and `vote`, which belong to
jurors: `status`, `next`, `challenge`, `escalate`, `finalize`, `expire`, `draw`, `seat`, `rule`, `appeal`, `close` and
`resolve`.

A project's `challenge` is refused unless both what `rewards.maximumPerRun` has left for the job's run and the signer's
wallet cover the challenge bond and an appeal bond: sixteen juror fees, 80 S for a 100 S job.

## The client duty

`dispat marketplace duty` keeps every job the project signer opened moving until it is final, and runs until it is
stopped. Every 30 seconds it draws the seed of a case on those jobs within the blockhash horizon, seats, rules, closes
and resolves it, finalizes a payout after its window, and refunds the escrow an ended job leaves. When a dispat run
challenged a payout because its own re-execution differed, and the first round upholds the paid digest, the duty
appeals. A challenge sent by hand with `case challenge` is not appealed for you. Its state is the signer's journal, so
a restart resumes every job.

A dispat run does not appeal. Keep `dispat marketplace duty` running while challenged or disputed jobs of the project
are open.

## Exit status

The command exits `0` when the action succeeded, and `1` with the reason when it was refused, the arguments were
malformed, or the project has no `sonic` or `rewards` settings. A build in which bonded mode is not enabled refuses `pool`, `case`
and `duty` before reading the chain.
