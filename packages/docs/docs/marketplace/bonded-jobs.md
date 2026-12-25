import BondedStatus from './_status.mdx';
import {DemoScene} from '@site/src/components/DemoScene';

# How a bonded job runs

A bonded job pays two or three matching miners only after a challenge window has passed, or after a jury has upheld
their result. Every step after posting can be taken by anyone, so no job waits on the client, a miner or the jury
staying online. This page follows one job from posting to settlement. The figures in the examples use a 100 S job,
two miners and the default stake multiple of 9.

<BondedStatus />

The animation below follows one such job through a challenge that the jury rejects.

<DemoScene name="bonded" />

## Posting

The first node offers a paid task as a bonded job when the project sets `openMarket: true` with
`visibility: public`. It refuses to post one unless:

- `verification.requiredMatches` is 2 or 3 and `maximumMiners` equals it, so every miner admitted is part of the
  quorum;
- each job pays at least 2 S, the contract's floor for bonded jobs; a sharded task needs 2 S per partition;
- the task declares its outputs;
- the offer names the source by its exact commit and the Docker image by its digest, and the commands and image
  appear in the committed configuration of that commit;
- with three miners, `bonded.stakeMultiple` is at least 5;
- the marketplace passes [`verify-deployment`](../cli/marketplace.md#verify-the-deployment);
- the juror pool has room for the job's reservation, below, and passes the [pool check](./clients.md#the-pool-check)
  for this reward;
- what `rewards.maximumPerRun` has left for the run, and the signer's wallet, cover the reward and sixteen juror fees
  per job: a challenge bond and an appeal bond.

Jurors fetch that commit from the project's repository URL and pull that image, so both must be readable by anyone
who may sit on the jury. The offer also fixes `SOURCE_DATE_EPOCH` to the source commit's time, a 15-minute disclosure window, the stake multiple
and the challenge window. Reputation does not gate a bonded job: its minimum miner score is zero.

When the job is fully funded, the contract reserves 16 seat locks of juror bond for it: the five seats of the first
round and the eleven of an appeal, 176 juror fees or 8.8 times the reward, 880 S at 100 S. It refuses the funding with
`ShallowPool` unless both the juror bond that stood before the job's creation block, outside the client's own, and the
bond held now cover every open job's reservation and this one. Neither counts bond whose owner is releasing it, so bond
being released never backs a new job. The reservation is released when the job ends or its funding is withdrawn. It
counts bond, not wallets: a single wallet holding 16 seat locks passes it and can decide both rounds; see [Risks and
assumptions](./risks.md#one-wallet-can-decide-both-rounds).

## Commit, lock and reveal

Miners claim and the client confirms them as in pinned mode. A confirmed miner runs the task within the job's
timeout, at most one day. Before committing, the dispat miner runs the task a second time under another time zone,
locale, path and CPU share, and reports a failure instead of committing when the two digests differ.

Committing locks stake. The contract takes `stakeMultiple` times the share the miner's commitment rank can earn from
its free stake and refuses the commitment when the free stake is short. It admits a miner to a bonded slot only when
its free stake covers at least the lock of the last rank. Rank follows the order in which valid commitments were
included. At 100 S the miners share 65 S after the 35 % commission:

| Rank | Share | Lock at multiple 9 |
| --- | ---: | ---: |
| First of two | 35.75 S | 321.75 S |
| Second of two | 29.25 S | 263.25 S |

Admission closes when the client seals the job, the first miner reveals, every slot has committed, or the forced
disclosure window before expiry opens. From then each committed miner has the disclosure window to reveal its digest.

## The challenge window

When a quorum has revealed the same digest and every other committed miner has revealed or let its window pass,
anyone calls `accept`. The first node calls it at once. A miner waits 30 seconds after it first finds the quorum
ready, and 15 more for each matching miner ahead of it, and calls it only if the job is still open. A restarted
miner does not call `accept` for a bonded job; the job's expiry holds the result instead. A bonded job then becomes
**challengeable**: the digest is recorded as the job's result, no money moves, and the challenge window starts. It
lasts `bonded.challengeWindow`, 1 hour by default, between 1 hour and 72 hours.

During the window anyone except the job's miners can challenge the result by sending exactly five juror fees, the
first jury's pay. A juror fee is 5 % of the job's reward and at least 0.1 S: 5 S and a 25 S bond at 100 S. The first
node re-executes a sample of payouts and challenges a mismatch; see [Post bonded jobs](./clients.md).

After the window anyone calls `finalize`. The escrow pays the commission to the treasury and the rank shares to the
miners, and their locks return to their free stake. The first node and every miner's duty loop call it.

## Delivery after payment

A miner keeps its sealed outcome until a payment for its digest is final, from `finalize` or from a jury's verdict, and
publishes it only then. A conviction therefore refunds the client without any delivered work. The first node waits
for the window inside the run and installs the first delivery whose artifacts hash to the paid digest. If the result
is challenged meanwhile, the task fails in that run; the jury continues without it, and the miners deliver once a
verdict pays their digest.

## A silent committer

A committed miner that never reveals holds up the job. Once every slot of the job has committed, the disclosure
window has passed, at least one miner has revealed, every revealed digest is the same and a committed miner stayed
silent, anyone can end the job with
`timeoutAssignment`, `escalate` or `expire`:

- the sponsors are refunded in full at once;
- each silent miner pays into the job's pot one juror fee and its part of the shares the disclosers would have
  earned, grossed up by the 35 % commission those shares would have carried, at most its whole lock; it gets the rest
  of its lock back and loses two reputation points;
- the job becomes **silenced**: the disclosers stay locked and their digest can be challenged for one challenge window
  like a paid result. Besides anyone outside the job, a silent miner this rule charged may challenge it.

If nobody challenges, `finalize` pays each discloser its share from the pot, credits the treasury the commission on
those shares and burns the fees. If a jury convicts the disclosers' digest, they are slashed as convicted miners and
each silent miner the rule charged gets back what it paid beyond the fee. A committer timed out earlier, with the
charge below, takes no part in either.

When the first of two miners discloses and the second stays silent, the second pays 60 S at 100 S: 35.75 S held for
the first miner, 19.25 S for the treasury and 5 S burned. At 10 S it pays 6 S: 3.575 S, 1.925 S and 0.5 S. Charging the
commission means a client's own silent wallet cannot buy a result without it. A three-miner job needs a stake
multiple of at least 5, so that the last rank's lock covers this charge.

When the silence rule does not apply, because nobody revealed or the revealed digests differ, a committed miner that
is timed out after its window pays one juror fee from its lock, which is burned, and gets the rest back. It pays this
fee only when every slot of the job committed: a committer whose partner never came had no quorum to deny.

## Disagreeing miners go to the jury

When the revealed digests differ and no quorum agrees, anyone calls `escalate`, or `expire` after the job's expiry.
The job is **disputed** and a jury opens without a paid digest. A strict majority of seats for one digest rules for it;
`NO_INPUTS` rules for nothing.

- With a majority, the miners that revealed that digest are paid their rank shares, unfilled shares return to the
  sponsors, and every miner that revealed another digest loses its whole lock.
- Without one, the verdict is neutral: the sponsors are refunded, and the miners that revealed share one fee for
  each seat the first round seated, whatever the seat voted. The seats that revealed a digest are paid from it and
  the rest is burned.

The dispat first node escalates itself when its miners disagree.

## The jury

A challenge or an escalation opens a case. Seats go to stake tickets that were fixed before the job existed.

1. **Seed.** The seed is the hash of the block five blocks after the round opened. Anyone calls `draw` once that
   block exists. A seed block more than 256 blocks old cannot be read, and a hash can read as zero; `draw` then
   schedules a new seed block five blocks ahead, as often as needed, and the `SeedRescheduled` event counts how often.
   Each round has one day from its opening to record a seed; for a first round that opened late, the day runs from
   the job's expiry plus its challenge window at the latest. A round with no seed by then lapses.
2. **Tickets.** A juror holds one ticket per seat lock of the smaller of its bond before the job's creation block and
   what seats can lock now: its current bond and any cut of it that is still releasing. A seat lock is 11 juror fees: 55 S at 100 S. Each ticket has a key derived from the seed, the
   job, the round, the juror and the ticket number.
3. **Claims.** For one hour after the draw, jurors claim tickets. Each claim locks one seat lock of the juror's bond,
   or all of its free bond when less is free; a claim is refused when less than three fees, the absence charge, is
   free. The five lowest claimed keys sit; a lower claim evicts the highest seated one and releases its lock. The
   client, the challenger and every wallet that reserved or held a slot on the job cannot claim. Other sponsors can.
4. **Seating.** After the claims anyone calls `seatJury`, and a seated juror's first commit seats the jury too. With
   fewer claims than seats the round is unseated. The vote windows run from the end of the claims, so a late call
   takes no time from the jurors.
5. **Votes.** Seated jurors re-execute the announced offer and commit a digest, or `NO_INPUTS` when they cannot obtain
   inputs that hash to the job's recipe. The commit window lasts the job's timeout plus one hour, at most 25 hours;
   the reveal window one hour. A wallet with several seats votes once for all of them.
6. **Ruling.** After the reveals anyone calls `rule`. A challenge convicts only on a strict majority of seats for one
   digest that is neither the paid digest nor `NO_INPUTS`. Every other outcome upholds the paid digest. An escalation
   rules for a digest on a strict majority and is otherwise neutral.

An unseated first round on a challenge leaves the paid digest in force and returns the challenger's bond whole. On an
escalation it is neutral and charges no miner.

A lapsed round, one whose seed nobody recorded within its day, ends the case as if nobody had judged it, and whoever
opened the round pays for that. A lapsed challenge leaves the paid digest in force and loses its bond, which is
burned. A lapsed escalation ends neutral. A lapsed appeal leaves the first ruling in force, and the appeal bond is not
repaid. Recording the seed is the duty of every ticket holder and every party; see
[Risks and assumptions](./risks.md#the-seed-block).

## The appeal

Until one day after the first round's reveal window closed, anyone except a first-round juror can appeal by sending
eleven juror fees. The deadline does not move with the time the round is ruled. The appeal seats eleven jurors by the
same procedure, with tickets counted at the same block. The appellant cannot sit, and neither can a ticket that sat in
the first round; a first-round juror's other tickets can. There is one appeal per case. If nobody appeals, anyone calls
`close` after the deadline.

An appeal changes the first ruling only by a strict majority of its seats for one digest. Without one, the first ruling
stays in force, whatever the case, the appeal's seats are paid from the appeal bond like a lost appeal's, and the
miners are not charged for the appeal. The appellant is repaid in full, after the seats, when the appeal changes the
verdict or cannot be seated, and an unseated appeal leaves the first ruling in force. An appeal that confirms the
ruling, or ends without a majority, pays its jurors from the appeal bond, and a lapsed appeal's bond is not repaid.
The dispat miner appeals a first-round conviction of a digest its own double run produced, and
`dispat marketplace duty` appeals a first ruling that upholds a digest the project challenged.

## Settlement and slashing

Once the verdict is final anyone calls `resolve`.

| Party | Outcome | Amount |
| --- | --- | --- |
| Miners paid for a digest the jury convicts | Slashed; the sponsors are refunded without commission | The whole lock |
| Miners on the losing side of an escalation with a majority | Slashed | The whole lock |
| Miners that revealed in a neutral escalation | Charged | One fee per seat the first round seated, split between them |
| A silent committer | Charged at the silence rule | One fee and its part of the disclosers' shares grossed up by the commission, at most its lock |
| A challenger whose challenge convicts | Repaid with a bounty | The bond and at most one more bond; the bond alone when the challenger is the client or a sponsor |
| A challenger whose first round is unseated | Repaid | The whole bond |
| A challenger upheld by a strict majority voting the paid digest or `NO_INPUTS`, or whose round lapsed | Loses the bond | The bond pays the jurors or is burned |
| A challenger upheld without such a majority | Partly repaid | The bond less the fees paid to first-round seats |

Every jury seat, in both rounds, is settled by the deciding round: the appeal when it reached a strict majority,
otherwise the first round. The seats of an appeal without one settle in the "No majority" column. A majority is a
strict majority of that round's seats for one digest; `NO_INPUTS` never wins one. Each seat gets its lock back except
what the table takes, and never loses more than its claim locked:

| The seat's vote | Majority for the paid digest | Majority for another digest | No majority |
| --- | --- | --- | --- |
| The majority's digest | Lock back and 1 fee | Lock back and 1 fee | |
| The paid digest | | Loses the whole lock, 11 fees | Lock back and 1 fee |
| Another digest | Loses 3 fees | Loses 3 fees | Lock back and 1 fee |
| `NO_INPUTS` | Lock back, no fee | Loses 3 fees | Lock back, no fee |
| No vote revealed | Loses 3 fees | Loses 3 fees | Loses 3 fees |

An escalation has no paid digest: a majority pays its voters and takes 3 fees from every other seat, and without one
every seat that revealed a digest other than `NO_INPUTS` is paid. A wallet with several seats is settled once per seat.
`dispat marketplace case status <jobId>` prints each seat's outcome once the case is final, as a `jury seat` line
with its round, vote and outcome. `decidingRound` is true on the seats of the round whose majority stands: after an
appeal without a strict majority that is the first round, whose seats are settled by the first ruling, while the
appeal's seats are settled in the "No majority" column.

Slashed stake, fees and bonds go into the job's pot in the stake vault. The pot pays, in this order, the held shares
of a silenced job and the commission on them, one fee per paid seat, the appeal's seats first, the appellant's bond
in full when it is due, and the challenger's bond and bounty. A payment never exceeds what the pot holds; every seat
locks at least three fees, which keeps the pot able to repay a right appellant. The rest is burned: sent to
`0x000000000000000000000000000000000000dEaD`. From the pot the treasury receives only the commission on a silenced
job's held shares; otherwise it earns the 35 % commission on a payout.

## States

```
 openJob ─► Open ──accept──────────► Challengeable ──finalize──► Accepted (quorum paid)
             │                         │
             │                         │ challenge
             │                         ▼
             ├──escalate or expire──► Disputed ──resolve──► Accepted  (a digest is paid)
             │   (reveals disagree)    ▲                    Cancelled (sponsors refunded)
             │                         │ challenge          Expired   (a silenced job)
             ├──silence rule────────► Silenced ──finalize──► Expired  (disclosers paid from the pot)
             │
             ├──expire, no quorum───► Expired   (sponsors refunded, locks released)
             └──cancel, no miner────► Cancelled
```

Inside **Disputed**, each round of the jury moves through these phases:

```
 Seeding ──draw──► Claiming ──seatJury──► Voting ──rule──► Ruled ──close──► Final
    │                 │        or a commit                   │
    │ no seed         │ fewer claims                         │ appeal: one round of eleven
    │ in a day        │ than seats                           ▼
    ▼                 ▼                                    Seeding ... ──rule──► Final
 lapsed            unseated
```

A `draw` before the seed block is mined is refused; one past the 256-block horizon schedules a new seed block; one
after the round's day lapses the round.

## Deadlines and who may act

| Step | Starts | Lasts | Who acts | Then |
| --- | --- | --- | --- | --- |
| Reservation | A miner's `claim` | 5 minutes | The client confirms | The reservation lapses |
| Execution | `confirm` | The job's timeout, at most 1 day | The miner commits | Anyone times the miner out |
| Disclosure | Admission closes | 15 minutes as dispat offers it (the contract allows 10 minutes to 1 day) | The miner reveals | Anyone applies the silence rule or times it out |
| Acceptance | A quorum revealed | Until the job's expiry | Anyone calls `accept` | Anyone calls `expire` |
| Challenge window | `accept`, or the silence rule | `bonded.challengeWindow`, 1 to 72 hours | Anyone but the job's miners challenges | Anyone calls `finalize` |
| Seed | A case or appeal opens | 5 blocks, readable for 256 blocks, rescheduled without limit; 1 day to record a seed | Anyone calls `draw` | The round lapses |
| Claims | `draw` | 1 hour | Jurors claim tickets | Anyone calls `seatJury`, or a seated juror commits |
| Vote commit | End of claims | The job's timeout plus 1 hour, at most 25 hours | Seated jurors commit | Missing votes count as absent |
| Vote reveal | End of commits | 1 hour | Seated jurors reveal | Anyone calls `rule` |
| Appeal window | End of the first round's reveals | 1 day | Anyone but a first-round juror appeals | Anyone calls `close` |
| Settlement | The final verdict | No limit | Anyone calls `resolve` | |
| Expiry | Posting | At most 7 days | | Anyone calls `expire` |
| Unbonding | A withdrawal request | 21 days | The owner withdraws | |

A bonded job can open or continue a case for at most 15 days and 6 hours after it is created: 7 days of lifetime, a
3-day challenge window, two rounds of at most 1 day for the seed, 1 hour of claims, 25 hours of commits and 1 hour of
reveals, and the appeal day. Stake unbonds for 21 days and a cut juror bond stays lockable for those 15 days and
6 hours, so no stake a job can still charge leaves the vault first.

Every exit is open to anyone. The first node, `dispat marketplace duty`, each miner's duty loop and each juror's duty
loop try the next step every 30 seconds for the jobs and cases they take part in, including the `draw` that records,
reschedules or lapses a seed. A juror's loop draws every case it holds a ticket for, seated or not. By hand,
`dispat miner case next <jobId>` or `dispat marketplace case next <jobId>` sends whichever step is due; it reports the
step as `draw`, `reschedule` or `lapse` for a seed.
