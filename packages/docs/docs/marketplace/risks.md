import BondedStatus from './_status.mdx';

# Risks and assumptions

Bonded mode is as safe as its juror pool is large, honest and online. No contract parameter enforces that. The
contracts enforce the money flows: locks, refunds, slashes and burns. Whether the jury that decides a case tells the
truth depends on who bonded and who shows up.

The figures on this page come from the project's independent economics review of the bonded contracts of this release
candidate, for a 100 S job, two miners, stake multiple 9, challenge probability 0.2, juries of five with an appeal of
eleven and a large pool. An independent security review of the same contracts found no loss, double payment or stuck
state. Both reviews said yes to shipping bonded mode enabled and labelled experimental, with the limits this page
states. The figures describe the review's model, not guarantees, and they change with every parameter.

<BondedStatus />

## The assumptions

Bonded mode protects clients and honest miners only while all of these hold:

1. Hostile jurors hold less than about one third of the tickets that claim. Without decoys a cartel breaks even at
   47 % to 50 % of them, 40 % if work were delivered before payment; with paid decoys at about one third.
2. Open bonded rewards stay within the pool's capacity: at most the juror bond nobody is releasing divided by 8.8. A
   job beyond it is refused when it is funded.
3. Nobody blocks that capacity. Anyone can fill it with funded jobs of its own for the interest on escrow it gets
   back, and then bonded jobs are refused; pinned mode is the fallback.
4. No wallet holds 16 seat locks for a job's reward. One wallet that does decides both rounds.
5. Every seat has at least three fees at risk. Parking is free: a juror can tie up its own bond in seats at no cost,
   but a claim locks at least three fees, and a miner that wins its appeal is repaid in full.
6. Six of the eleven appeal seats re-execute and vote the paid digest when a first-round conviction is false;
   otherwise the conviction stands. Miners set `miner.sourceMirror`, because a client can withhold its repository.
7. Every juror ends the claim window of each case it claimed. A round that cannot seat holds its claimants' bond for
   the claim hour.
8. Jurors stay bonded without pay for standing by. Fees pay them under 1 % a year unless more than 0.01 % of jobs
   reach a jury; no standing fee exists.
9. Honest dependable bond is at least 32 times the rewards one counterparty can have judged in 40 days, 79 times if
   work were delivered before payment. dispat holds delivery until payment.
10. Seated jurors re-execute the task. Nothing forces them to.
11. The client samples above `1.2/(1+stakeMultiple)` of its payouts, is online during the challenge window, and keeps
    `dispat marketplace duty` running for a day after any challenge on its jobs.
12. Miners and the client can each fund an appeal, eleven juror fees, before the appeal window closes, one day after
    the first round's reveals.
13. Someone honest records each jury round's seed within 256 blocks of its seed block. Reschedules are unlimited; a
    round with no seed within its day lapses.
14. The task gives the same digest later and elsewhere, on any conforming runner at any time.
15. The inputs are public and addressed by content: the source by its commit and the image by its digest.
16. A juror fee, 5 % of the reward, covers one re-execution.

The sections below give the figures behind each assumption, and [what the contracts leave to the
client](#what-the-contracts-leave-to-the-client) and [what the reviews did not verify](#what-the-reviews-did-not-verify)
close the page.

## The juror pool decides

A cartel profits once it holds enough of the tickets that claim. The table gives the cartel's break-even share of the
tickets, by the share of honest tickets whose owners are online to claim them. The cartel always claims and chooses
every vote and appeal; honest seats re-execute and vote the true digest. "Garbage" is a quorum paid for a wrong result;
"false challenge" is a challenger convicting a correct one, with the miners' work withheld until payment, as dispat
does, or kept by the client because it was delivered before payment. The last column gives the share of honest tickets
claimed below which a cartel with one third of the tickets profits.

| Case | Who appeals | 100 % | 90 % | 70 % | 50 % | One third profits below |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Garbage | Both sides | 0.500 | 0.474 | 0.412 | 0.334 | 49.9 % |
| Garbage | The client does not | 0.409 | 0.384 | 0.326 | 0.257 | 72.3 % |
| Garbage | Nobody | 0.490 | 0.464 | 0.402 | 0.324 | 52.1 % |
| Garbage | The client only | 0.586 | 0.560 | 0.498 | 0.414 | 35.3 % |
| False challenge, work withheld | Both sides | 0.497 | 0.471 | 0.409 | 0.331 | 50.6 % |
| False challenge, work withheld | The miners do not | 0.392 | 0.367 | 0.311 | 0.244 | 77.5 % |
| False challenge, work withheld | The miners only | 0.514 | 0.487 | 0.425 | 0.346 | 47.3 % |
| False challenge, work kept | Both sides | 0.415 | 0.390 | 0.332 | 0.262 | 70.4 % |
| False challenge, work kept | The miners do not | 0.267 | 0.247 | 0.203 | 0.154 | Every share |
| False challenge, work kept | The miners only | 0.445 | 0.419 | 0.359 | 0.286 | 62.4 % |

The same model gives a cartel with one third of the tickets this expected value per 100 S job, by the share of honest
tickets claimed:

| Case | 100 % | 90 % | 70 % | 50 % | 40 % |
| --- | ---: | ---: | ---: | ---: | ---: |
| Garbage, both sides appeal | -54.20 S | -48.55 S | -30.85 S | -0.16 S | +21.27 S |
| Garbage, the client does not appeal | -28.72 S | -20.04 S | +3.10 S | +33.44 S | +49.14 S |
| Garbage, nobody appeals | -36.05 S | -31.19 S | -17.86 S | +2.50 S | +16.21 S |
| False challenge, work withheld, both sides appeal | -16.67 S | -16.07 S | -14.58 S | +1.25 S | +24.53 S |
| False challenge, work withheld, the miners do not appeal | -6.17 S | -3.75 S | +2.75 S | +17.19 S | +31.73 S |
| False challenge, work kept, both sides appeal | -16.67 S | -16.07 S | +0.75 S | +51.25 S | +89.26 S |
| False challenge, work kept, the miners do not appeal | +14.81 S | +20.88 S | +45.93 S | +92.19 S | +117.74 S |
| False challenge, work kept, nobody appeals | +14.81 S | +20.88 S | +37.41 S | +62.50 S | +79.39 S |

A one-third cartel profits from a false challenge once fewer than 50.6 % of honest tickets are claimed, and from
garbage below 49.9 %, when both sides appeal. Without the miners' appeal a false challenge pays below 77.5 %, and at
every level of honest participation if the work were delivered before payment. The dispat miner therefore holds its
work until its digest is paid, appeals a conviction of its own reproduced result automatically and keeps an appeal bond
for every open bonded job.

The tables count every seat's charges in full. A seat locks at least three fees, so it can always pay the absence
charge; the review found that floor within 0.007 of the tables above. Only a seat that locked less than a full seat
lock and votes a convicted paid digest loses less than eleven fees: it loses what it locked.

The chain records how many seated seats voted, not how many honest tickets were claimed. The pool check measures the
first; the share of honest tickets claimed, at least 70 % in the figures above, is assumed.

A round with fewer claims than seats is unseated, and an unseated challenge leaves the paid digest in force. A pool too
small to seat a jury therefore protects whatever was paid, garbage included.

## Paid decoys lower the threshold to about one third

A cartel that already holds tickets can open cases of its own, decoys, whose seats lock the bond of honest wallets for
their windows, so fewer honest tickets can claim on the case it wants to win. Each seated decoy round costs it one fee
per seat. With honest bond held in wallets of exactly one seat lock, the review's model gives, for the three-fee claim
floor of this release:

| Hostile seat risks | Break-even without decoys, both sides appeal: withheld / kept / garbage | Appellant short | Cost to disable all honest tickets, per window | Break-even with decoys: withheld / kept / garbage |
| --- | --- | ---: | ---: | --- |
| 3 fees | 0.496 / 0.408 / 0.499 | 0 | 7.84 % of the honest bond | 0.33 / 0.18 / 0.35 |

"Withheld" and "kept" are false challenges with the work withheld until payment or delivered before it. The decoy
figures assume unlimited target jobs, free parking and full turnout: a bound in the attacker's favour, not a forecast.
Honest wallets with spare bond beyond a whole number of seat locks raise them; the attacker chooses the target's
reward, and with it the seat lock, so a pool of equal wallets is "exactly one lock" for some reward.

## The pool's capacity

When a bonded job is fully funded, the contract reserves 16 seat locks of juror bond for it, the five seats of the
first round and the eleven of an appeal: 176 juror fees, 8.8 times its reward. It refuses the funding with
`ShallowPool` unless both the bond held before the job's creation block outside its client and the bond held now cover
every open job's reservation and this one; neither counts bond whose owner is releasing it. Open bonded rewards are
therefore at most the juror bond nobody is releasing divided by 8.8:

| Juror bond nobody is releasing | Open bonded rewards at once | Rewards a day, each job reserved 2 hours | 6 hours | 24 hours | 73 hours | 168 hours | 366 hours |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 S | 114 S | 1,364 S | 455 S | 114 S | 37 S | 16 S | 7.5 S |
| 10,000 S | 1,136 S | 13,636 S | 4,545 S | 1,136 S | 374 S | 162 S | 75 S |
| 100,000 S | 11,364 S | 136,364 S | 45,455 S | 11,364 S | 3,736 S | 1,623 S | 745 S |

A job holds its reservation from full funding until `finalize`, `resolve`, `expire` or `cancel` ends it, or until its
funding is withdrawn. Nobody is obliged to call them, so the dispat duty loops do. A challenged job holds it for at
least 27 hours, and a job nobody mines for its whole lifetime. The client's own juror bond does not count for its own
jobs.

The first node measures the capacity before it posts a job and refuses it before signing; a funding the chain
refuses is explained the same way. The refusal begins `the juror pool's capacity is exhausted (ShallowPool)`, gives
the amounts, and ends `Wait until open bonded jobs end, lower the reward, or post the work as pinned jobs`.

## Anyone can block bonded jobs

Anyone can fill that capacity with fully funded bonded jobs of its own, at least 2 S each, and keep other clients'
bonded jobs refused until those jobs end: at their 7-day expiry when nobody mines them, with no step anyone else can
take earlier, or at once when it cancels them. Its escrow comes back in full, so no funds are at risk. It costs the
interest on the pool's bond divided by 8.8, about 0.013 S an hour per 10,000 S of pool at 10 % a year, and two
transactions a week. The contracts cannot price it higher without taxing honest jobs. While bonded jobs are refused
this way, post the work to pinned miners.

## One wallet can decide both rounds

The capacity counts bond, not wallets. One wallet holding 16 seat locks for a job's reward passes it, takes all five
first-round seats and, with its other eleven tickets, the whole appeal: it decides both rounds. Only the tickets that
sat in the first round are barred from the appeal, not their wallets. The [pool check](./clients.md#the-pool-check)
refuses a pool in which one wallet holds more than a tenth of the dependable tickets, but it cannot see who owns a
wallet, and a juror that splits its bond over many wallets passes it.

Barring tickets rather than wallets makes the appeal's threshold independent of how honest bond is split. For a false
challenge with the work withheld, both sides appealing and 64 honest tickets, the review's model gives this break-even
share of seats, by the share of honest tickets claimed:

| Honest bond held in | Wallets barred: 100 % | 90 % | 70 % | Tickets barred, as built: 100 % | 90 % | 70 % |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| One-ticket wallets | 0.496 | 0.471 | 0.413 | 0.496 | 0.471 | 0.413 |
| 32 wallets of 2 tickets | 0.488 | 0.462 | 0.402 | 0.500 | 0.471 | 0.413 |
| 16 wallets of 4 tickets | 0.467 | 0.439 | 0.379 | 0.500 | 0.471 | 0.413 |
| 11 wallets of 6 tickets | 0.443 | 0.418 | 0.360 | 0.500 | 0.471 | 0.413 |

## Parking is free, but every seat risks three fees

A juror can tie up its own bond in seats at no cost: its own job, two of its own miners that disagree, an
escalation, and its own wallets in all five seats voting without a majority. The neutral escalation's charge on its
miners comes back to those seats. Locked bond keeps its tickets, so such a wallet can still claim elsewhere with what
is left free.

A claim locks the seat lock, or all of the wallet's free bond when less is free, and is refused when less than three
fees, the absence charge, is free. Every seat therefore has at least three fees at risk: a hostile seat that is
absent or votes on the losing side loses three fees, and one that votes a convicted paid digest loses what it locked.
Three losing hostile seats lose 45 S at 100 S, as full seats do. A miner that wins its appeal against such seats is
repaid its eleven fees in full.

## A first-round conviction stands unless the appeal overturns it

An appeal changes the first ruling only by a strict majority of its eleven seats for one digest. A false conviction
therefore stands unless six of the eleven appeal seats re-execute and vote the paid digest. A seat that cannot fetch
the inputs votes `NO_INPUTS`, which is no vote for a digest, so a client that hosts the source and withholds it from
the appeal hangs it and the conviction stands; the rows above where the miners do not appeal then apply, 0.392 with
the work withheld. With `miner.sourceMirror` set, the dispat miner pushes each committed bonded job's source to a
repository of its own and announces it when the job is disputed and when it appeals, and jurors try the project's
repository and then every announced mirror. Set it on every miner that takes bonded work.

Honest seats that do not complete their vote have the same effect. The review's model gives this break-even share of
seats, both sides appealing, by the share of seated honest jurors that complete their vote:

| Votes completed | Garbage | False challenge, work withheld | False challenge, work kept |
| ---: | ---: | ---: | ---: |
| 100 % | 0.500 | 0.497 | 0.415 |
| 95 % | 0.494 | 0.495 | 0.411 |
| 90 % | 0.481 | 0.488 | 0.404 |
| 80 % | 0.445 | 0.467 | 0.380 |

A juror whose node is busy is such a seat. The dispat juror runs its re-executions beside its duty loop,
`miner.juryReexecutions` at a time, and claims no seat whose run could not finish before the commit window closes.

## A round that cannot seat holds its claims for an hour

A claim locks bond when it is made. A round with fewer claims than seats is unseated only when someone calls
`seatJury` after the claim hour, and until then its claims hold their wallets' bond at no charge. A decoy that cannot
seat can hold up to four first-round claims, or ten appeal claims, for that hour. The dispat juror's duty loop seats
or unseats every case it holds a ticket for once the claim window ends.

## Jurors are not paid for standing by

A juror earns a fee only when a case seats it, and on the honest path almost no job reaches a jury. Fees pay under
1 % a year on the bond the reservations use unless more than 0.01 % of jobs reach a jury: 0.75 % a year when 0.01 % of
2-hour jobs do, in a full pool. No standing fee pays for the capacity the reservations take, so the pool is kept by
parties that need the market, at 8.8 S of bond per S of open rewards.

## How much one counterparty can have judged

Bond bought to dominate a pool is tied up about 40 days: three days to become dependable, the job, the release delay
and 21 days of unbonding. Buying it pays only when the rewards it can have judged in that time are large against the
honest bond. The review's bound is honest dependable bond of at least 32 times the rewards one counterparty can have
judged in 40 days, and 79 times if work were delivered before payment; dispat holds delivery until payment. The dispat
miner applies it per client: it refuses a bonded job when the client's bonded jobs it took within 40 days, this one
included, exceed the pool's dependable bond divided by `miner.economics.clientExposureMultiple`, 32 by default. See
[Mine bonded jobs](./miners.md#limit-what-one-client-can-cost-you).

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
without a fee, so voting it without running earns nothing; the figures above come from the review before that change
and were not recomputed. Nothing in the contracts detects which jurors ran the task.

## The client must sample, appeal and stay online

A garbage quorum loses `stakeMultiple` times its share when caught and keeps the reward otherwise. The first node
re-executes a share of payouts and challenges a mismatch. Configuration loading refuses a probability at or below
`1.2/(1+stakeMultiple)`. In the economics check, a client that samples 5 % of payouts lets a garbage quorum gain about
32.5 S per 100 S job, and one that never samples pays the full 65 S for garbage.

The challenge must land inside the window. The dispat first node waits in the run for the window, so stopping the run
early stops the sampling. The first node posts a bonded job only when the run budget and the wallet hold the reward
and sixteen juror fees, a challenge bond and an appeal bond. An upheld first ruling is appealed only by
`dispat marketplace duty`, which must be running before the appeal window closes: keep it running for a day after any
challenge on your jobs, whoever challenged. A run that ends while its bonded jobs still need the duty warns until
when. Without the client's appeal, a one-third cartel makes garbage pay once fewer than about 90 % of the honest
seats re-execute, even when every honest ticket is claimed.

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

The contract's capacity counts bond, not wallets or tickets: bond in wallets below one seat lock passes it and holds no
ticket, and one wallet holding 16 seat locks passes it too.

The [pool check](./clients.md#the-pool-check) is stricter. The first node runs it before it posts a job, and a miner
before it takes one, at the job's own seat lock and with the pool as it stood at the job's creation block. For a job
not yet posted it first measures what the contract measures at funding: the bond held before the creation block outside
the client and the bond held now, neither counting bond being released, less what open jobs reserve. It then refuses
jobs on a pool with fewer than 64 dependable tickets for the reward (bond that stood three days before the job, at its
creation and now), with other bond above a quarter of that, with a wallet above a tenth of it, or whose recent juries
had fewer than nine tenths of their seats vote. Juries still voting are left out of that count.

It cannot see who owns the wallets. One operator with eleven wallets passes the tenth rule, and the pool's honest share
is not something any on-chain measure reveals. Bond placed more than three days ahead counts as dependable, so a
patient cartel passes. It cannot see whether jurors re-execute. It measures turnout only from juries it has seen, in
seats that voted rather than tickets that won; before the first jury sits it passes with a warning.

## Silence and exits

A committed miner that stays silent pays one fee and its partner's share grossed up by the commission, 60 S for the
second rank at 100 S. A conviction takes its whole lock, 263.25 S. A miner that sees a mismatching reveal can therefore
leave more cheaply by staying silent than by revealing a wrong digest, and it earns nothing. Because the charge
includes the commission, a client cannot buy a result without commission through a silent wallet of its own. A wrong
discloser is paid only if nobody, including a silent miner the rule charged, challenges its digest during the
window.

## No owner and no upgrade

The marketplace, jury and stake contracts have no owner, pause or upgrade. A fix needs a new deployment, and stake in
the old one stays under the old rules until it is withdrawn. Check a deployment with `verify-deployment` before you
stake into it.

## What the contracts leave to the client

The contracts enforce the money flows of every step but leave these protections to the client software. The dispat
client applies them; another client may not, and a miner or juror running one gives up the protection:

- the pool check and the capacity measure before a job is posted or taken, and the miner's caps and exposure rule per
  client; the client applies no exposure rule to the miners of its jobs;
- the reserves: a client posts a job only with a challenge bond and an appeal bond set aside for it, and a miner keeps
  an appeal bond per open bonded job;
- challenging a sampled mismatch inside the challenge window, and appealing a false first ruling inside the appeal
  day, by the miner's duty loop and by `dispat marketplace duty`;
- announcing the inputs, and the miner's source mirror, when a job is disputed and when its miner appeals;
- the duties beside re-execution: recording seeds, claiming, seating, voting, ruling, closing and resolving every 30
  seconds while re-executions run beside them.

## What the reviews did not verify

The reviews read and tested the contracts of this release candidate on a local chain. Nothing ran on a public
network. They did not verify Sonic's block time, transaction ordering, mempool visibility or `blockhash` behaviour,
and the economics review did not read the client: the protections in the previous section are requirements it set,
which the client's own tests check.
