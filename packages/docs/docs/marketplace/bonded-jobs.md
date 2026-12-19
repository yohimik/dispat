import BondedStatus from './_status.mdx';

# How a bonded job runs

A bonded job pays two or three matching miners only after a challenge window has passed, or after a jury has upheld
their result. Every step after posting can be taken by anyone, so no job waits on the client, a miner or the jury
staying online. This page follows one job from posting to settlement. The figures in the examples use a 100 S job,
two miners and the default stake multiple of 9.

<BondedStatus />

## Posting

The first node offers a paid task as a bonded job when the project sets `openMarket: true` with
`visibility: public`. It refuses to post one unless:

- `verification.requiredMatches` is 2 or 3 and `maximumMiners` equals it, so every miner admitted is part of the
  quorum;
- each job pays at least 2 S, the contract's floor for bonded jobs; a sharded task needs 2 S per partition;
- the task declares its outputs;
- the offer names the source by its exact commit and the Docker image by its digest, and the commands and image
  appear in the committed configuration of that commit;
- the juror pool passes the [pool check](./clients.md#the-pool-check) for this reward;
- `rewards.maximumPerRun` covers the reward and one challenge bond per job.

Jurors fetch that commit from the project's repository URL and pull that image, so both must be readable by anyone
who may sit on the jury. The offer also fixes `SOURCE_DATE_EPOCH` to the source commit's time, a 15-minute disclosure window, the stake multiple
and the challenge window. Reputation does not gate a bonded job: its minimum miner score is zero.

## Commit, lock and reveal

Miners claim and the client confirms them as in pinned mode. A confirmed miner runs the task within the job's
timeout, at most one day. Before committing, the dispat miner runs the task a second time under another time zone,
locale, path and CPU share, and reports a failure instead of committing when the two digests differ.

Committing locks stake. The contract takes `stakeMultiple` times the share the miner's commitment rank can earn from
its free stake and refuses the commitment when the free stake is short. Rank follows the order in which valid
commitments were included. At 100 S the miners share 65 S after the 35 % commission:

| Rank | Share | Lock at multiple 9 |
| --- | ---: | ---: |
| First of two | 35.75 S | 321.75 S |
| Second of two | 29.25 S | 263.25 S |

Admission closes when the client seals the job, the first miner reveals, every slot has committed, or the forced
disclosure window before expiry opens. From then each committed miner has the disclosure window to reveal its digest.

## The challenge window

When a quorum has revealed the same digest and every other committed miner has revealed or let its window pass,
anyone calls `accept`. A bonded job then becomes **challengeable**: the digest is recorded as the job's result, no
money moves, and the challenge window starts. It lasts `bonded.challengeWindow`, 1 hour by default, between 1 hour and
72 hours.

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

A committed miner that never reveals holds up the job. Once the disclosure window has passed, at least one miner has
revealed, every revealed digest is the same and a committed miner stayed silent, anyone can end the job with
`timeoutAssignment`, `escalate` or `expire`:

- the sponsors are refunded in full at once;
- each silent miner pays one juror fee and its part of the shares the disclosers would have earned into the job's
  pot, at most its whole lock, gets the rest of its lock back and loses two reputation points;
- the job becomes **silenced**: the disclosers stay locked and their digest can be challenged for one challenge window
  like a paid result, also by the silent miner.

If nobody challenges, `finalize` pays each discloser its share from the pot and burns the fees. If a jury convicts the
disclosers' digest, they are slashed as convicted miners and each silent miner gets its part of the shares back,
losing only the fee. At 100 S a silent second miner pays 40.75 S: 35.75 S held for the first miner and 5 S burned.

When the silence rule does not apply, because nobody revealed or the revealed digests differ, a committed miner that
is timed out after its window pays one juror fee from its lock, which is burned, and gets the rest back.

## Disagreeing miners go to the jury

When the revealed digests differ and no quorum agrees, anyone calls `escalate`, or `expire` after the job's expiry.
The job is **disputed** and a jury opens without a paid digest. A strict majority of seats for one digest rules for it;
`NO_INPUTS` rules for nothing.

- With a majority, the miners that revealed that digest are paid their rank shares, unfilled shares return to the
  sponsors, and every miner that revealed another digest loses its whole lock.
- Without one, the verdict is neutral: the sponsors are refunded, and the miners that revealed share the fees of the
  first-round seats that voted.

The dispat first node escalates itself when its miners disagree.

## The jury

A challenge or an escalation opens a case. Seats go to stake tickets that were fixed before the job existed.

1. **Seed.** The seed is the hash of the block five blocks after the case opened. Anyone calls `draw` once that block
   exists. A seed block more than 256 blocks old cannot be read; `draw` then schedules a new seed block, at most three
   per round, after which the round is unseated.
2. **Tickets.** A juror holds one ticket per seat lock of the smaller of its bond before the job's creation block and
   its current bond. A seat lock is 11 juror fees: 55 S at 100 S. Each ticket has a key derived from the seed, the
   job, the round, the juror and the ticket number.
3. **Claims.** For one hour after the draw, jurors claim tickets. Each claim locks one seat lock of the juror's bond.
   The five lowest claimed keys sit; a lower claim evicts the highest seated one and releases its lock. The client,
   the challenger and every wallet that reserved or held a slot on the job cannot claim. Other sponsors can.
4. **Seating.** After the claims anyone calls `seatJury`. With fewer claims than seats the round is unseated.
5. **Votes.** Seated jurors re-execute the announced offer and commit a digest, or `NO_INPUTS` when they cannot obtain
   inputs that hash to the job's recipe. The commit window lasts the job's timeout plus one hour, at most 25 hours;
   the reveal window one hour. A wallet with several seats votes once for all of them.
6. **Ruling.** After the reveals anyone calls `rule`. A challenge convicts only on a strict majority of seats for one
   digest that is neither the paid digest nor `NO_INPUTS`. Every other outcome upholds the paid digest. An escalation
   rules for a digest on a strict majority and is otherwise neutral.

An unseated first round on a challenge leaves the paid digest in force and returns the challenger's bond whole. On an
escalation it is neutral and charges no miner.

## The appeal

For one day after the first ruling, anyone except a first-round juror can appeal by sending eleven juror fees. The
appeal seats eleven jurors by the same procedure, with tickets counted at the same block, and the appellant cannot
sit. Its ruling is final. There is one appeal per case. If nobody appeals, anyone calls `close` after the day.

The appellant is repaid first from the pot when the appeal changes the verdict or cannot be seated, and an unseated
appeal leaves the first ruling in force. An appeal that changes nothing pays its jurors from the appeal bond. The dispat
miner appeals a first-round conviction of a digest its own double run produced.

## Settlement and slashing

Once the verdict is final anyone calls `resolve`.

| Party | Outcome | Amount |
| --- | --- | --- |
| Miners paid for a digest the jury convicts | Slashed; the sponsors are refunded without commission | The whole lock |
| Miners on the losing side of an escalation with a majority | Slashed | The whole lock |
| Miners that revealed in a neutral escalation | Charged | The fees of the first-round seats that voted, split between them |
| A silent committer | Charged at the silence rule | One fee and its part of the disclosers' shares, at most its lock |
| A juror that voted the paid digest under a conviction | Slashed | The whole seat lock, 11 fees |
| A juror that stayed silent or voted against the final verdict in any other way | Slashed | 3 fees |
| A juror whose vote agrees with the final verdict | Paid | 1 fee per seat |
| A challenger whose challenge convicts | Repaid with a bounty | The bond and at most one more bond; the bond alone when the challenger is the client or a sponsor |
| A challenger whose first round is unseated | Repaid | The whole bond |
| A challenger upheld by a strict majority voting the paid digest or `NO_INPUTS` | Loses the bond | The bond pays the jurors |
| A challenger upheld without such a majority | Partly repaid | The bond less the fees paid |

Under an upheld challenge `NO_INPUTS` agrees with the verdict; in a neutral escalation every revealed vote does.

Slashed stake, fees and bonds go into the job's pot in the stake vault. The pot pays, in this order, the held shares
of a silenced job, the appellant's bond when it is due, one fee per agreeing seat, and the challenger's bond and
bounty. A payment never exceeds what the pot holds. The rest is burned: sent to `0x000000000000000000000000000000000000dEaD`.
Nothing from the pot goes to the treasury; the treasury earns only the 35 % commission on a payout.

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
    │                 │                                      │
    │ three seeds     │ fewer claims                         │ appeal: one round of eleven
    │ missed          │ than seats                           ▼
    ▼                 ▼                                    Seeding ... ──rule──► Final
 unseated          unseated
```

## Deadlines and who may act

| Step | Starts | Lasts | Who acts | Then |
| --- | --- | --- | --- | --- |
| Reservation | A miner's `claim` | 5 minutes | The client confirms | The reservation lapses |
| Execution | `confirm` | The job's timeout, at most 1 day | The miner commits | Anyone times the miner out |
| Disclosure | Admission closes | 15 minutes as dispat offers it (the contract allows 10 minutes to 1 day) | The miner reveals | Anyone applies the silence rule or times it out |
| Acceptance | A quorum revealed | Until the job's expiry | Anyone calls `accept` | Anyone calls `expire` |
| Challenge window | `accept`, or the silence rule | `bonded.challengeWindow`, 1 to 72 hours | Anyone but the job's miners challenges | Anyone calls `finalize` |
| Seed | A case or appeal opens | 5 blocks, readable for 256 blocks, three tries | Anyone calls `draw` | The round is unseated |
| Claims | `draw` | 1 hour | Jurors claim tickets | Anyone calls `seatJury` |
| Vote commit | End of claims | The job's timeout plus 1 hour, at most 25 hours | Seated jurors commit | Missing votes count as absent |
| Vote reveal | End of commits | 1 hour | Seated jurors reveal | Anyone calls `rule` |
| Appeal window | The first ruling | 1 day | Anyone but a first-round juror appeals | Anyone calls `close` |
| Settlement | The final verdict | No limit | Anyone calls `resolve` | |
| Expiry | Posting | At most 7 days | | Anyone calls `expire` |
| Unbonding | A withdrawal request | 21 days | The owner withdraws | |

Every exit is open to anyone. The first node, `dispat marketplace duty`, each miner's duty loop and each juror's duty
loop try the next step every 30 seconds for the jobs and cases they take part in. By hand, `dispat miner case next
<jobId>` or `dispat marketplace case next <jobId>` sends whichever step is due.
