import BondedStatus from './_status.mdx';

# Risks and assumptions

Bonded mode is as safe as its juror pool is large, honest and online. No contract parameter enforces that. The
contracts enforce the money flows: locks, refunds, slashes and burns. Whether the jury that decides a case tells the
truth depends on who bonded and who shows up.

The figures on this page were measured with the project's own economics models for a 100 S job, two miners, stake
multiple 9, a client sampling 20 % of payouts and juries of five with an appeal of eleven. They describe those models,
not guarantees, and they change with every parameter.

<BondedStatus />

## The assumptions

Bonded mode protects clients and honest miners only while all of these hold:

1. An honest, online majority holds the juror tickets for the job's reward.
2. Seated jurors re-execute the task. Nothing forces them to.
3. The client samples above `1.2/(1+stakeMultiple)` of its payouts and is online during the challenge window.
4. Miners can fund an appeal, eleven juror fees, within a day.
5. The task gives the same digest on any conforming runner at any time.
6. The inputs are public and addressed by content: the source by its commit and the image by its digest.
7. A juror fee, 5 % of the reward, covers one re-execution.

## The juror pool decides

A cartel profits once it holds enough of the claimed tickets. The table gives the cartel's break-even share of the
tickets, by the share of honest tickets whose owners are online to claim them. The cartel always claims. "Garbage" is
a quorum paid for a wrong result; "false challenge" is a challenger convicting a correct one.

| Honest tickets claimed | Garbage, with appeal | Garbage, nobody appeals | False challenge, with appeal | False challenge, nobody appeals |
| ---: | ---: | ---: | ---: | ---: |
| 100 % | 0.522 | 0.525 | 0.497 | 0.519 |
| 90 % | 0.496 | 0.499 | 0.471 | 0.493 |
| 70 % | 0.433 | 0.436 | 0.409 | 0.430 |
| 50 % | 0.353 | 0.356 | 0.331 | 0.351 |

The same model gives a cartel with one third of the tickets this expected value per 100 S job, with the appeal:

| Honest tickets claimed | 100 % | 90 % | 70 % | 50 % | 40 % |
| --- | ---: | ---: | ---: | ---: | ---: |
| Garbage | -65.1 S | -61.8 S | -44.4 S | -9.8 S | +14.8 S |
| False challenge | -23.5 S | -22.7 S | -18.2 S | +1.3 S | +24.5 S |

A one-third cartel loses money while at least 70 % of honest tickets are claimed, and profits from a false challenge
once about half are not. The independent check of an earlier revision found that a false challenge pays at every
participation level when only the cartel appeals; the dispat miner therefore appeals a conviction of its own
reproduced result automatically.

A round with fewer claims than seats is unseated, and an unseated challenge leaves the paid digest in force. A pool too
small to seat a jury therefore protects whatever was paid, garbage included.

## Dominating a pool costs capital, not money

Seats follow bond. To hold a share `s` of the tickets against an honest ticket-bearing bond `H`, a cartel needs
`s/(1-s) × H` of bond: half of `H` for a third of the tickets, as much as `H` for half. That bond is not spent. It stays
in the vault and leaves after 21 days of unbonding. Bonded mode is therefore as safe as the pool is large against the
capital someone is willing to park for three weeks.

Juries count bonds as they stood before the job was created, so nobody can bond in reaction to a job, a challenge or a
ruling. A cartel that bonds early, before the jobs it wants to judge, is not prevented.

## Jurors are assumed to re-execute

A juror that confirms the paid digest without running the task saves the cost of a run. Confirming a digest the jury
convicts costs eleven fees; any other wrong or missing vote costs three. The independent economics check found that
working is a juror's best reply only when more than about 41 % of the other seated jurors work, for a re-run costing
0.4 fees; 39 % when the re-run costs 0.1 fees, 48 % when it costs 2. A pool where everyone confirms without running, or
votes `NO_INPUTS`, is also stable: under a challenge both uphold the paid digest. Nothing in the contracts detects
which jurors ran the task.

## The client must sample and stay online

A garbage quorum loses `stakeMultiple` times its share when caught and keeps the reward otherwise. The first node
re-executes a share of payouts and challenges a mismatch. Configuration loading refuses a probability at or below
`1.2/(1+stakeMultiple)`. In the economics check, a client that samples 5 % of payouts lets a garbage quorum gain about
32.5 S per 100 S job, and one that never samples pays the full 65 S for garbage.

The challenge must land inside the window. The dispat first node waits in the run for the window, so stopping the run
early stops the sampling. A challenge needs sixteen juror fees in the run budget and the wallet, and an upheld first
ruling is appealed only by `dispat marketplace duty`, which must be running during the appeal day.

## Miners must be able to fund an appeal

A conviction of an honest quorum is undone only by an appeal, which costs eleven juror fees within one day of the
first ruling. The dispat miner keeps one appeal bond per open bonded job in its wallet and refuses new jobs without it.
A miner that runs another client, or empties that wallet, gives a false challenge its best case.

## Tasks must be reproducible

Jurors run the task later and on other machines. A task whose digest depends on the date, the CPU or the kernel can
match on both miners and give five jurors another digest. That is a strict majority against the paid digest: at 100 S
both honest miners lose their locks, 585 S together, and the sponsors are refunded. It needs no cartel, and it can
happen by accident, for example with a build that embeds the day's date and a jury that runs after midnight.

The dispat miner's double run catches dependence on the time zone, locale, path and CPU share, and dispat sets
`SOURCE_DATE_EPOCH` to the source commit's time. It cannot catch dependence on the date: the second run happens
minutes after the first. The miner carries this risk.

## A second wallet takes the bounty

A challenger that is the job's client or a sponsor gets its bond back on a conviction without the bounty. A wallet
that funded nothing receives the bond and at most one more bond, 25 S at 100 S. The rule stops the client from
collecting a bounty under its own address. It does not stop the client from challenging through another wallet.

## The seed block

A jury's seed is the hash of a block mined five blocks after the case opened. The producer of that block can choose
between publishing it and letting a different block take its place, which re-rolls one draw. This bias is not removed.
Transaction ordering, mempool visibility and block hashes on Sonic were not verified for this release.

## What the pool check sees

The [pool check](./clients.md#the-pool-check) reads the pool as it stood at the job's creation block. It refuses
jobs on a pool with fewer than 64 dependable tickets for the reward (bond that stood three days before the job, at its
creation and now), with other bond above a quarter of that, with a wallet above a tenth of it, or whose recent juries
had fewer than nine tenths of their seats vote.

It cannot see who owns the wallets. One operator with eleven wallets passes the tenth rule, and the pool's honest share
is not something any on-chain measure reveals. Bond placed more than three days ahead counts as dependable, so a
patient cartel passes. It cannot see whether jurors re-execute. It measures turnout only from juries it has seen, in
seats that voted rather than tickets that won; before the first jury sits it passes with a warning.

## Silence and exits

A committed miner that stays silent pays one fee and its partner's share, 40.75 S for the second rank at 100 S. A
conviction takes its whole lock, 263.25 S. A miner that sees a mismatching reveal can therefore leave more cheaply by
staying silent than by revealing a wrong digest, and it earns nothing. A wrong discloser is paid only if nobody,
including the silent miner, challenges its digest during the window.

## No owner and no upgrade

The marketplace, jury and stake contracts have no owner, pause or upgrade. A fix needs a new deployment, and stake in
the old one stays under the old rules until it is withdrawn.
