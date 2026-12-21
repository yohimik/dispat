# The marketplace command

Use `dispat marketplace` in a project to quote Sonic rewards, inspect jobs and manage the escrow the project signer
funds. For the bonded open market it also measures the juror pool, takes single steps of a bonded job, and runs the
client's duty loop. [Running tasks on miners](../configuration/mining.md) configures the project, and
[Post bonded jobs](../marketplace/clients.md) explains the bonded actions.

```
dispat marketplace <action> [arguments] [--reward <amount>] [--network <name>]
```

The actions read the project's `execution.decentralized` settings and sign with its `sonic.signerEnv`. Write amounts
with their unit, for example `'10 S'`.

## Choose the network

`--network <name>` uses that entry of `execution.decentralized.sonic.networks` instead of its `network`, for every
action: `dispat marketplace balance --network testnet` reads the testnet wallet with the testnet entry's endpoint and
key. The command logs `Sonic network` with the name, `chainId` and `marketplace` it uses, and warns
`--network overrides the configured sonic.network` when the flag replaced the configured one. With a flat or absent
`sonic` block the flag is refused with `--network "testnet": no named networks are configured in
execution.decentralized.sonic`, `estimate` outside a repository included; a name no entry has is refused with the
configured names. See [Choose the Sonic network](../configuration/mining.md#choose-the-sonic-network).

## Quote, inspect and fund

| Action | What it does |
| --- | --- |
| `estimate [amount [matches]]` | Print the commission and the ranked payments of one successful job, before gas, and the trust mode. The amount defaults to `rewards.perTask` and the match count to `verification.requiredMatches`, or one. With `openMarket: true` the trust mode is `bonded open market`, and for two or three matches it adds each rank's stake lock and the charge that rank pays when it alone stays silent. It runs outside a repository too. |
| `jobs [jobId]` | List the recent marketplace jobs, or show one. |
| `balance [wallet]` | Show an account's escrow credit and scores. The default wallet is the signer's. |
| `fund <jobId> <amount>` | Contribute to a job's escrow, within `rewards.maximumPerRun`. |
| `refund <jobId>` | Credit the signer's contribution back after the job was cancelled, expired or silenced, ending an elapsed open job first. |
| `withdraw [recipient]` | Transfer the signer's escrow credit. |

## Stake

A project holds no stake, but a challenge's returned bond, a bounty and a repaid appeal bond are credited to the
project signer in the stake vault, not in the escrow.

| Action | What it does |
| --- | --- |
| `stake withdraw [recipient]` | Pay out the signer's credits in the stake vault. |
| `stake status [wallet]` | Show an account's stake and credits in the vault, as [`dispat miner stake status`](./miner.md#stake) does. |

## Verify the deployment

`dispat marketplace verify-deployment` runs the 26 checks of
[`dispat miner verify-deployment`](./miner.md#verify-the-deployment) with the project's settings and exits `1` when one
fails, naming the failed checks. The first node does not post bonded jobs on a deployment that fails it. A build that
carries dispat's treasury wallet also says whether the deployment pays it, as the miner command does, and every
marketplace command that connects to the marketplace warns once when it pays another treasury. `estimate` connects to
nothing and never warns.

## Juror pool

`dispat marketplace pool [jobId] [--reward <amount>]` measures the juror pool that would judge a job. Without a job
ID it measures a job created now with this reward, `rewards.perTask` when not given and 2 S without either; with one it
measures that job at its creation block, at its reward and without its client. It prints the same figures as
[`dispat miner pool`](./miner.md#juror-pool), measures the capacity the chain checks at funding first for a job not
yet created and names `ShallowPool` when it is exhausted, applies the
[pool check](../marketplace/clients.md#the-pool-check) with
`bonded.allowShallowPool`, and exits `1` when the check refuses the pool. Run it before enabling `openMarket`.

## Bonded job steps

`dispat marketplace case <action> <jobId>` takes one step of a bonded job or of its case with the project signer. The
actions are those of [`dispat miner case`](./miner.md#bonded-job-steps) except `claim-seat` and `vote`, which belong to
jurors: `status`, `next`, `challenge`, `escalate`, `finalize`, `expire`, `draw`, `seat`, `rule`, `appeal`, `close` and
`resolve`.

A project's `challenge [digest]` is refused unless both what `rewards.maximumPerRun` has left for the job's run and
the signer's wallet cover the challenge bond and an appeal bond: sixteen juror fees, 80 S for a 100 S job. The
challenge is journaled with the digest your own run produced, or none, so that `dispat marketplace duty` appeals a
first ruling that upholds the paid digest.

## The client duty

`dispat marketplace duty` keeps every job the project signer opened moving until it is final, and runs until it is
stopped. Every 30 seconds it records the seed of a case on those jobs, schedules a new seed block past the blockhash
horizon or lapses a round whose day has passed, seats, rules, closes and resolves the case, finalizes a payout after
its window, and refunds the escrow an ended job leaves. When the project challenged a payout, by a dispat run or with
`case challenge`, and the first round upholds the paid digest, the duty appeals. Its state is the signer's journal, so
a restart resumes every job. A silenced job's deposit comes back on the duty's next pass, while the disclosers' pay
waits for the challenge window; `refund` takes the deposit back at once.

A dispat run does not appeal. Keep `dispat marketplace duty` running while challenged or disputed jobs of the project
are open, and for a day after any challenge on them, whoever challenged. A run that ends while its bonded jobs still
need the duty warns, for each job, until when.

## Exit status

The command exits `0` when the action succeeded, and `1` with the reason when it was refused, the arguments were
malformed, the project has no `sonic` or `rewards` settings, or `--network` names no configured network. `verify-deployment` exits `1` when a check fails. A
build in which bonded mode is not enabled refuses `stake`, `pool`, `case`, `duty` and `verify-deployment` before
reading the chain.
