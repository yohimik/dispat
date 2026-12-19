import BondedStatus from './_status.mdx';

# Risks and assumptions

Bonded mode is as safe as its juror pool is large, honest and online. No contract parameter enforces that. The
contracts enforce the money flows: locks, refunds, slashes and burns. Whether the jury that decides a case tells the
truth depends on who bonded and who shows up.

The figures on this page come from the project's independent economics check of the bonded contracts, for a 100 S
job, two miners, stake multiple 9, juries of five with an appeal of eleven and a large pool. That model ran on the
rules before the last contract revision, which changed what a `NO_INPUTS` seat and a seat without a majority are
paid. The figures predate that change, and a final independent re-check is pending. They describe that model, not
guarantees, and they change with every parameter.

<BondedStatus />

## The assumptions

Bonded mode protects clients and honest miners only while all of these hold:

1. An honest, online majority holds the juror tickets for the job's reward.
2. Seated jurors re-execute the task. Nothing forces them to.
3. The client samples above `1.2/(1+stakeMultiple)` of its payouts and is online during the challenge window.
4. Miners and the client can each fund an appeal, eleven juror fees, before the appeal window closes, one day after
   the first round's reveals.
5. Someone honest records each jury round's seed within its day.
6. The task gives the same digest on any conforming runner at any time.
7. The inputs are public and addressed by content: the source by its commit and the image by its digest.
8. A juror fee, 5 % of the reward, covers one re-execution.

## The juror pool decides

A cartel profits once it holds enough of the claimed tickets. The table gives the cartel's break-even share of the
tickets, by the share of honest tickets whose owners are online to claim them. The cartel always claims. "Garbage" is
a quorum paid for a wrong result; "false challenge" is a challenger convicting a correct one. "With appeal" means both
sides appeal; "without" means only the cartel does.

| Honest tickets claimed | Garbage, with appeal | Garbage, without | False challenge, with appeal | False challenge, without |
| ---: | ---: | ---: | ---: | ---: |
| 100 % | 0.499 | 0.490 | 0.424 | 0.267 |
| 90 % | 0.473 | 0.464 | 0.398 | 0.247 |
| 70 % | 0.411 | 0.402 | 0.340 | 0.203 |
| 50 % | 0.333 | 0.324 | 0.269 | 0.154 |

The same model gives a cartel with one third of the tickets this expected value per 100 S job:

| Honest tickets claimed | 100 % | 90 % | 70 % | 50 % | 40 % |
| --- | ---: | ---: | ---: | ---: | ---: |
| Garbage, with appeal | -57.3 S | -51.3 S | -32.5 S | +0.3 S | +22.6 S |
| False challenge, with appeal | -20.9 S | -18.8 S | -3.7 S | +51.3 S | +89.3 S |
| False challenge, miners do not appeal | +14.8 S | +20.9 S | +37.4 S | +62.5 S | +79.4 S |

A one-third cartel profits from a false challenge once fewer than 67.9 % of honest tickets are claimed, and from
garbage below 50.1 %. Without the miners' appeal a false challenge pays at every level of honest participation. The
dispat miner therefore appeals a conviction of its own reproduced result automatically and keeps an appeal bond for
every open bonded job.

The chain records how many seated seats voted, not how many honest tickets were claimed. The pool check measures the
first; the share of honest tickets claimed, at least 70 % in the figures above, is assumed.

A round with fewer claims than seats is unseated, and an unseated challenge leaves the paid digest in force. A pool too
small to seat a jury therefore protects whatever was paid, garbage included.

## Dominating a pool costs capital, not money

Seats follow bond. To hold a share `s` of the tickets against an honest ticket-bearing bond `H`, a cartel needs
`s/(1-s) × H` of bond: half of `H` for a third of the tickets, as much as `H` for half. That bond is not spent. A cut
bond stays lockable for 15 days and 6 hours and then unbonds for 21 days, but it is not lost. Bonded mode is therefore
as safe as the pool is large against the capital someone is willing to park for about five weeks.

Juries count bonds as they stood before the job was created, so nobody can bond in reaction to a job, a challenge or a
ruling. The job's creator chooses the creation block, though, and a friend can bond one block before it; the pool
check does not count such bond as dependable, but the jury seats it. A cartel that bonds early, before the jobs it
wants to judge, is not prevented.

## Jurors are assumed to re-execute

A juror that confirms the paid digest without running the task saves the cost of a run. A conviction needs a strict
majority of seats voting the true digest, so a lazy, `NO_INPUTS` or silent honest seat counts for a garbage quorum.
With each honest seat re-executing with a given probability, the model finds that garbage stands this often against
an honest pool:

| Share of seats that re-execute | 90 % | 80 % | 70 % | 60 % |
| --- | ---: | ---: | ---: | ---: |
| One round | 0.9 % | 5.8 % | 16.3 % | 31.7 % |
| Both sides appeal | 0.03 % | 1.2 % | 7.8 % | 24.7 % |

A one-third cartel makes garbage pay once fewer than about 75 % of the honest seats re-execute when every honest
ticket is claimed, 78 % at 90 % claimed and 86 % at 70 %. Since the last revision a `NO_INPUTS` seat gets its lock back
without a fee, so voting it without running earns nothing; the figures above predate that change. Nothing in the
contracts detects which jurors ran the task.

## The client must sample, appeal and stay online

A garbage quorum loses `stakeMultiple` times its share when caught and keeps the reward otherwise. The first node
re-executes a share of payouts and challenges a mismatch. Configuration loading refuses a probability at or below
`1.2/(1+stakeMultiple)`. In the economics check, a client that samples 5 % of payouts lets a garbage quorum gain about
32.5 S per 100 S job, and one that never samples pays the full 65 S for garbage.

The challenge must land inside the window. The dispat first node waits in the run for the window, so stopping the run
early stops the sampling. The first node posts a bonded job only when the run budget and the wallet hold the reward
and sixteen juror fees, a challenge bond and an appeal bond. An upheld first ruling is appealed only by
`dispat marketplace duty`, which must be running before the appeal window closes. Without the client's appeal, a
one-third cartel makes garbage pay once fewer than about 90 % of the honest seats re-execute, even when every honest
ticket is claimed.

## Miners must be able to fund an appeal

A conviction of an honest quorum is undone only by an appeal, which costs eleven juror fees before the appeal window
closes. The dispat miner keeps one appeal bond per open bonded job in its wallet and refuses new jobs without it. A
miner that runs another client, or empties that wallet, gives a false challenge its best case.

## Tasks must be reproducible

Jurors run the task later and on other machines. A task whose digest depends on the date, the CPU or the kernel can
match on both miners and give five jurors another digest. That is a strict majority against the paid digest: at 100 S
both honest miners lose their locks, 585 S together, and the sponsors are refunded. It needs no cartel, and it can
happen by accident, for example with a build that embeds the day's date and a jury that runs after midnight.

The dispat miner's double run catches dependence on the time zone, locale, path and CPU share, and dispat sets
`SOURCE_DATE_EPOCH` to the source commit's time. It cannot catch dependence on the date: the second run happens
minutes after the first. The miner carries this risk; cap the stake multiple and reward you accept from a client you
do not know.

## A second wallet takes the bounty

A challenger that is the job's client or a sponsor gets its bond back on a conviction without the bounty. A wallet
that funded nothing receives the bond and at most one more bond, 25 S at 100 S. The rule stops the client from
collecting a bounty under its own address. It does not stop the client from challenging through another wallet.

## The seed block

A jury's seed is the hash of a block mined five blocks after the round opened. The producer of that block can choose
between publishing it and letting a different block take its place, which re-rolls one draw. This bias is not removed.

A seed block whose hash can no longer be read, because it is more than 256 blocks old, or reads as zero, is not a
failed draw: `draw` schedules another, as often as needed, and the `SeedRescheduled` event counts how often. Each round
has one day to record a seed. A round with none lapses, and whoever opened it pays: a challenge leaves the paid digest
in force and its bond is burned, an escalation ends neutral, and an appeal leaves the first ruling in force without
repaying its bond. Staying away therefore cannot void a case.

One residual remains. A party that alone watches a case can let seed blocks lapse until one gives a seed it likes, and
then record that one. It works only while no honest ticket holder or other party records a seed first, so recording
the seed is the duty of every ticket holder and every party. The dispat duty loops of the client, the miners and every
juror holding a ticket for the case do it every 30 seconds. Reading block hashes beyond 256 blocks from the chain's
block history (EIP-2935) would remove this residual; the contracts do not use it yet.

Transaction ordering, mempool visibility and block hashes on Sonic were not verified for this release.

## What the pool check sees

The contract refuses a bonded job with `ShallowPool` unless the bond that stood before its creation block, outside the
client's own, covers 16 seat locks. That gate counts bond, not wallets: one wallet holding all of it passes, yet first-round jurors
cannot sit on the appeal, so that wallet could not seat one. The client and miner software warn when one wallet holds
so much.

The [pool check](./clients.md#the-pool-check) is stricter and reads the pool as it stood at the job's creation block.
It refuses jobs on a pool with fewer than 64 dependable tickets for the reward (bond that stood three days before the
job, at its creation and now), with other bond above a quarter of that, with a wallet above a tenth of it, or whose
recent juries had fewer than nine tenths of their seats vote.

It cannot see who owns the wallets. One operator with eleven wallets passes the tenth rule, and the pool's honest share
is not something any on-chain measure reveals. Bond placed more than three days ahead counts as dependable, so a
patient cartel passes. It cannot see whether jurors re-execute. It measures turnout only from juries it has seen, in
seats that voted rather than tickets that won; before the first jury sits it passes with a warning.

## Silence and exits

A committed miner that stays silent pays one fee and its partner's share grossed up by the commission, 60 S for the
second rank at 100 S. A conviction takes its whole lock, 263.25 S. A miner that sees a mismatching reveal can therefore
leave more cheaply by staying silent than by revealing a wrong digest, and it earns nothing. Because the charge
includes the commission, a client cannot buy a result without commission through a silent wallet of its own. A wrong
discloser is paid only if nobody, including the silent miner, challenges its digest during the window.

## No owner and no upgrade

The marketplace, jury and stake contracts have no owner, pause or upgrade. A fix needs a new deployment, and stake in
the old one stays under the old rules until it is withdrawn. Check a deployment with `verify-deployment` before you
stake into it.
