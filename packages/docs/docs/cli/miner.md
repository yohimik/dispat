# The miner command

Use `dispat miner` on a miner's machine. With no action it serves: it polls the configured Git repositories for signed
tasks, and when `miner.sonic` and `miner.economics` are set it also moves its bonded jobs to their end and, with
`juror: true`, serves on juries. The actions below inspect the miner's Sonic account, manage its stake and juror bond,
and run single steps of a bonded job. [Running tasks on miners](../configuration/mining.md) sets a miner up, and
[Mine bonded jobs](../marketplace/miners.md) and [Serve on a jury](../marketplace/jurors.md) explain the bonded
actions.

```
dispat miner [action] [arguments] [--reward <amount>]
```

Every action reads the miner configuration from the current directory, like any other command, and signs with the
key named by the miner's `signerEnv`. Write amounts with their unit, for example `'10 S'`.

## Inspect and withdraw

| Action | What it does |
| --- | --- |
| `jobs [jobId]`, `status [jobId]` | List the recent Sonic marketplace jobs, or show one. |
| `reputation [wallet]`, `earnings [wallet]` | Show an account's escrow credit, miner score, completed tasks and client score. The default wallet is the signer's. |
| `withdraw [recipient]` | Transfer the signer's escrow credit. The default recipient is `payoutWallet` when it is set. |

## Stake

The bonded open market keeps miners' and jurors' stake in a vault beside the escrow. These actions need a build in
which bonded mode is enabled.

| Action | What it does |
| --- | --- |
| `stake deposit <amount>` | Send S from the wallet into free stake. |
| `stake request-withdraw <amount>` | Move free stake into unbonding. It can be withdrawn 21 days later; a later request restarts the delay for the whole amount unbonding. Locked stake and the juror bond are not free stake. |
| `stake withdraw [recipient]` | Pay out matured unbonding stake and every credit the vault holds for the signer: juror fees, bounties and returned bonds. |
| `stake status [wallet]` | Show free, locked and unbonding stake, credits, the juror bond, the part of it seats lock, the unbonding delay and when unbonding stake matures. |

Escrow credit and vault credit are separate: `withdraw` moves the first and `stake withdraw` the second.

## Juror bond

| Action | What it does |
| --- | --- |
| `juror bond <amount>` | Set the juror bond to this amount, moving the difference from or to free stake. A bond is at least 1.1 S, and never below what claimed seats lock. Jobs created from the next block on count it. |
| `juror unbond` | Return the whole juror bond to free stake. |
| `juror status [--reward <amount>]` | Show the bond, the tickets it buys at the seat lock of a job of this reward (2 S when not given), the open cases from the seeds of the last 4,096 blocks and the journaled votes, the seats held, and the turnout of past juries. |

## Juror pool

`dispat miner pool [jobId] [--reward <amount>]` measures the juror pool that would judge a job. Without a job ID it
measures a job created now with this reward, 2 S when not given; with one it measures that job at its creation block,
at its reward and without its client. It prints the seat lock, the dependable and other tickets, the creation and
three-day-old blocks it read, the largest wallet's tickets, the wallets, and the seats past juries held and voted. It
applies the [pool check](../marketplace/clients.md#the-pool-check) with `economics.allowShallowJuryPool`, prints the
verdict, and exits `1` when the check refuses the pool.

## Bonded job steps

`dispat miner case <action> <jobId>` takes one step of a bonded job or of its case. Each step first reads the job and
refuses, with the reason, a step the contract would refuse, so a refusal costs no gas.

| Action | What it does |
| --- | --- |
| `status` | Show the job, the paid digest, the challenge window's end, and the case's phase, round, seed block, seats, fee, verdict and deadlines, with the step that is due. |
| `next` | Send whichever permissionless step is due now, as the duty loops do, or report that none is. |
| `challenge` | Bond five juror fees against the paid digest inside the challenge window. |
| `escalate` | Send an open job whose revealed digests disagree to the jury. |
| `finalize` | Pay an unchallenged result after its window. |
| `expire` | End a job past its expiry. |
| `draw` | Record the round's seed once its block exists, or schedule a new seed block past the 256-block horizon. |
| `claim-seat` | Claim the signer's lowest tickets in the current round, at most the jury's size. |
| `seat` | Seat the claimed jury after the claim window. |
| `vote <digest>` or `vote no-inputs` | Commit a vote while the commit window is open. The salt is journaled first. |
| `vote` | Reveal the journaled vote once the commit window has closed. |
| `rule` | Rule a round after its reveal window. |
| `appeal` | Bond eleven juror fees against the first ruling, within a day of it. A first-round juror cannot appeal. |
| `close` | Make an unappealed first ruling final after the appeal day. |
| `resolve` | Pay out the final verdict. |

A digest is 32 bytes of hex. A juror's duty loop votes with the digest of its own re-execution; vote by hand only to
recover a seat the loop could not serve.

A miner signer's bonds are limited per job to one challenge and one appeal.

## Exit status

The command exits `0` when the action succeeded, and `1` with the reason when it was refused, the arguments were
malformed, or the configuration lacks `miner.sonic`. A build in which bonded mode is not enabled refuses `stake`,
`juror`, `pool` and `case` before reading the chain.
