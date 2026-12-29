# The miner command

Use `dispat miner` on a miner's machine. With no action it serves: it polls the configured Git repositories for signed
tasks, and when `miner.sonic` and `miner.economics` are set it also moves its bonded jobs to their end and, with
`juror: true`, serves on juries. The actions below inspect the miner's Sonic account, manage its stake and juror bond,
and run single steps of a bonded job. [Running tasks on miners](../configuration/mining.md) sets a miner up, and
[Mine bonded jobs](../marketplace/miners.md) and [Serve on a jury](../marketplace/jurors.md) explain the bonded
actions.

```
dispat miner [action] [arguments] [--reward <amount>] [--network <name>]
```

Every action reads the miner configuration from the current directory, like any other command, and signs with the
key named by the miner's `signerEnv`. Write amounts with their unit, for example `'10 S'`.

## Choose the network

`--network <name>` uses that entry of `miner.sonic.networks` instead of `miner.sonic.network`, for serving and for
every action: `dispat miner --network testnet` serves on the testnet with the testnet entry's endpoint and key. The
command logs `Sonic network` with the name, `chainId` and `marketplace` it uses, and warns
`--network overrides the configured sonic.network` when the flag replaced the configured one. With a flat
`miner.sonic`, or none, the flag is refused with `--network "testnet": no named networks are configured in
miner.sonic`; a name no entry has is refused with the configured names. See
[Choose the Sonic network](../configuration/mining.md#choose-the-sonic-network).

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
| `stake status [wallet]` | Show free, locked and unbonding stake, credits, the juror bond, the part of it seats lock, the releasing bond, the unbonding delay, when unbonding stake matures and when the releasing bond can be released. |

Escrow credit and vault credit are separate: `withdraw` moves the first and `stake withdraw` the second.

## Juror bond

| Action | What it does |
| --- | --- |
| `juror bond <amount> [--reward <amount>]` | Set the juror bond to this amount. A bond is zero or at least 1.1 S. A rise takes back the releasing bond first, then free stake. A cut becomes releasing bond. Jobs created from the next block on count the new bond. A malformed `--reward` is refused before anything is signed. It warns when the bond's remainder over whole seat locks of a job of this reward, 2 S when not given, is below the three-fee claim floor. |
| `juror unbond` | Cut the whole juror bond: it becomes releasing bond. |
| `juror release` | Return the releasing bond to free stake once its release time has passed, except what claimed seats still lock and what keeps the pool's lockable bond above the open jobs' reservations. When those hold all of it, it is refused before signing with `juror release of <amount> waits: open bonded jobs reserve all of the pool's lockable juror bond, and a release never takes the pool below their reservations; it goes once one of them ends`. |
| `juror status [--reward <amount>]` | Show the bond, the tickets it buys at the seat lock of a job of this reward (2 S when not given), the open cases from the seeds of the last 4,096 blocks and the journaled votes, the seats held, the turnout of past juries, and the releasing bond with its release time. It warns like `juror bond` when the bond's remainder over whole seat locks is below the claim floor. |

A cut juror bond stops counting for new jobs at once, but seats of jobs created before the cut can still lock it for 15
days and 6 hours. `juror bond` and `juror unbond` print the releasing amount and its `releaseAt`.

## Verify the deployment

`dispat miner verify-deployment` checks the configured marketplace against the contracts this build was made for and
prints one line per check, 26 in all. It compares the runtime code of the marketplace, the stake vault, the jury, the
escrow, the reputation contract and the settlement library with this build's, with the immutable and link ranges
zeroed; checks each immutable and each wiring read, both ways, against the deployment's own addresses; and checks the
treasury, the vault's pin of the jury's code hash, the commission and the jury's `NO_INPUTS` vote. Nothing it compares
against is read from the deployment. A failed check prints what is wrong, and the command exits `1` with `the bonded
market's deployment fails <n> of 26 checks (<names>): do not stake into it or post bonded jobs on it`. The miner runs
the same check before a stake deposit, a juror bond rise and taking a bonded job, and refuses them on a deployment that
fails it.

A build that carries dispat's treasury wallet prints `the deployment pays this build's treasury wallet` when the
deployment pays it, and warns once, without refusing, when it pays another treasury. A build without one prints
neither; see [Verify before you stake](../marketplace/parameters.md#verify-before-you-stake).

The pinned jury hash holds for the contracts package's standard build: a jury built otherwise is refused by the vault
and fails this check. Deploy with the package's script from one plain account, and send nothing else from that account
until the script has finished; see [Deploy the contracts](../marketplace/parameters.md#deploy-the-contracts).

## Juror pool

`dispat miner pool [jobId] [--reward <amount>]` measures the juror pool that would judge a job. Without a job ID it
measures a job created now with this reward, 2 S when not given; with one it measures that job at its creation block,
at its reward and without its client. It prints the seat lock, the dependable and other tickets, the creation and
three-day-old blocks it read, the largest wallet's tickets, the wallets, and the seats past juries held and voted. It
applies the [pool check](../marketplace/clients.md#the-pool-check) with `economics.allowShallowJuryPool`, prints the
verdict, and exits `1` when the check refuses the pool. For a job not yet created it first measures the capacity the
chain checks when the job is funded: bond held before the next block outside the client, and bond held now, neither
counting bond being released, less what open bonded jobs reserve, for the job's 16 seat locks; it names `ShallowPool`
when that capacity is exhausted.

## Bonded job steps

`dispat miner case <action> <jobId>` takes one step of a bonded job or of its case. The command reads the job
and gives the reason when it refuses a step the contract would refuse. It signs no transaction and spends no
gas for that step. The same invocation may still recover an earlier transaction.

| Action | What it does |
| --- | --- |
| `status` | Show the job, the paid digest, the challenge window's end, and the case's phase, round, seed block, seats, fee, verdict and deadlines, with the step that is due. Once the case is final it adds one line per jury seat with its round, juror, vote and outcome. |
| `next` | Send whichever permissionless step is due now, as the duty loops do, or report that none is. A seed step is reported as `draw`, `reschedule` or `lapse`. |
| `challenge [digest]` | Bond five juror fees against the paid digest, or a silenced job's digest, inside the challenge window. The digest is the one your own run produced. |
| `escalate` | Send an open job whose revealed digests disagree to the jury. |
| `finalize` | Pay an unchallenged result after its window. |
| `expire` | End a job past its expiry. |
| `draw` | Record the round's seed once its block exists, schedule a new seed block past the 256-block horizon, or lapse the round when its day to record a seed has passed. |
| `claim-seat` | Claim the signer's lowest tickets in the current round, at most the jury's size. |
| `seat` | Seat the claimed jury after the claim window; a seated juror's first vote seats it too. |
| `vote <digest>` or `vote no-inputs` | Commit a vote while the commit window is open. The salt is journaled first. |
| `vote` | Reveal the journaled vote once the commit window has closed. |
| `rule` | Rule a round after its reveal window. |
| `appeal` | Bond eleven juror fees against the first ruling, until one day after the first round's reveals ended. A first-round juror cannot appeal. |
| `close` | Make an unappealed first ruling final after the appeal window. |
| `resolve` | Pay out the final verdict. |

A digest is 32 bytes of hex. A juror's duty loop votes with the digest of its own re-execution; vote by hand only to
recover a seat the loop could not serve.

A miner signer's bonds are limited per job to one challenge and one appeal.

## Exit status

The command exits `0` when the action succeeded, and `1` with the reason when it was refused, the arguments were
malformed, the configuration lacks `miner.sonic`, or `--network` names no configured network. `verify-deployment` exits `1` when a check fails. A build in
which bonded mode is not enabled refuses `stake`, `juror`, `pool`, `case` and `verify-deployment` before reading the
chain.
