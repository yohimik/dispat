import BondedStatus from './_status.mdx';

# Serve on a jury

A juror bonds stake, claims seats on disputed bonded jobs, re-executes the task and votes for the digest it got. A
seat that votes with the final verdict earns one juror fee. A seat that stays silent or votes against it loses part of
its lock. Bonded mode is only as safe as its juror pool is large, honest and online.

<BondedStatus />

## Configure a juror

A juror runs `dispat miner` with `juror: true`. It needs the Sonic settings and a gas allowance, and Docker to
re-execute tasks. It can mine as well.

```yaml title="Juror dispat.yaml"
miner:
  name: juror-1
  identityKeyEnv: MINER_SEED
  juror: true
  isolation:
    runtime: docker
    network: disabled
  sonic:
    chainId: 14601 # Sonic testnet
    rpcEnv: SONIC_RPC_URL
    signerEnv: JUROR_SONIC_KEY
    marketplace: "<marketplace address>"
  economics:
    maximumGasPerAttempt: "0.5 S"
```

The juror fetches each disputed job's source from the repository URL in its offer and pulls its pinned image, so the
machine needs read access to public Git hosts and the image registry. The task itself runs without network.

## Bond stake

Check the marketplace with `dispat miner verify-deployment`, deposit native S into the stake vault, then move part of
your free stake into a juror bond. A bond is zero or at least 1.1 S.

```sh
dispat miner verify-deployment
dispat miner stake deposit '110 S'
dispat miner juror bond '110 S'
dispat miner juror status --reward '100 S'
```

`juror bond` sets the bond to the amount given; it does not add to it. A rise takes back any part of an earlier cut
that is still releasing, then free stake. `juror status` shows the tickets the bond buys for a job of that reward,
your open cases and seats, the turnout of past juries, and a releasing bond with its release time.

Each job reads your bond as it stood before the block the job was created in. A bond you add after a job exists gives
you no tickets for it. A cut, by a lower `juror bond` or by `dispat miner juror unbond`, does not return stake at once:
the amount becomes a releasing bond. It stops counting for jobs created from the next block, but seats of jobs created
before the cut can still lock it for 15 days and 6 hours, the longest a bonded job can run. After that, `dispat miner
juror release` returns it to free stake, except what claimed seats still lock and what open jobs' reservations need: a
release never takes the pool's lockable bond below what open bonded jobs reserve, and returns only what is above
it. When the reservations hold all of it, the release waits and is refused before signing with `juror release of
<amount> waits: open bonded jobs reserve all of the pool's lockable juror bond, and a release never takes the pool
below their reservations; it goes once one of them ends`. Every job reserved after your cut was covered by bond nobody
was releasing, so only a job nobody ended can hold it, and anyone can end such a job. Slashes take the releasing bond
first.

To take stake out: cut the bond, wait for the release time, run `dispat miner juror release`, then
`dispat miner stake request-withdraw <amount>`. The stake unbonds for 21 days, and `dispat miner stake withdraw` pays it
out. Fees you earn are credited in the stake vault and paid out by the same `stake withdraw`, without waiting.

## Tickets and seats

For each case, your wallet holds one ticket per seat lock of that bond. A seat lock is eleven juror fees, and a juror
fee is 5 % of the job's reward and at least 0.1 S.

| Job reward | Juror fee | Seat lock | Tickets from a 110 S bond |
| ---: | ---: | ---: | ---: |
| 2 S | 0.1 S | 1.1 S | 100 |
| 10 S | 0.5 S | 5.5 S | 20 |
| 100 S | 5 S | 55 S | 2 |
| 1,000 S | 50 S | 550 S | 0 |

A bond below a job's seat lock cannot sit on it. Seats follow bond however you split it across wallets, apart from the
remainder each wallet loses to rounding.

Keep your bond at least three fees above a whole number of seat locks. A claim locks the seat lock, or all of your
unlocked bond when less is unlocked, and is refused below three fees, the absence charge. Once a seat on a smaller case
has locked part of a ticket's bond, the rest of that ticket can claim only if three fees of it are still unlocked.
`juror bond` and `juror status` warn when the bond's remainder over whole seat locks of the `--reward` job is below
that floor, ending `keep at least the claim floor above a multiple of the seat lock`.

The duty loop checks for new cases every 30 seconds; on its first start it looks 4,096 blocks back. It records the seed
of every case it holds a ticket for, seated or not, since a round whose seed nobody records within a day lapses. While
a round's one-hour claim window is open, it computes your ticket keys from the round's seed and claims your lowest ones, up to the number of seats, five or eleven. It scans at
most 4,096 of a wallet's tickets per round. Each claim locks one seat lock from the unlocked part of your bond, or all
of the unlocked part when less is free, and is refused when less than three fees is unlocked. A seat loses at most
what it locked. The lowest claimed keys in the whole pool sit; a lower claim by anyone evicts the highest seated one,
and the evicted seat's lock is released. Once the claim window ends the loop seats the jury, or unseats a round with
too few claims, so claims do not hold bond longer than the hour. Missing a claim window costs nothing: you simply do
not sit.

The loop claims only when a re-execution of the job, queued after the runs already waiting, can finish before the
commit window closes. Otherwise it claims nothing for that round and logs `no jury seat claimed: re-executing this job
after the runs already queued would not finish before the commit deadline`.

You cannot claim a seat on a job whose client or challenger you are, or on which you reserved or held a miner slot.
The appellant cannot sit on the appeal, and neither can a ticket that sat in the first round; your other tickets can.

## Re-execute and vote

A seated juror needs inputs. The client, a sponsor or a miner of the job announces its offer on chain, and the dispat
first node and miners do so themselves. The juror accepts an announced offer only when it hashes to the job's recipe
and policy. It then fetches the source at the offer's exact commit from the project's repository, or else from the
source mirrors the miners announced, newest first and at most eight, accepting only that exact commit from the job's
ref. It verifies the image manifest, runs the commands in Docker with the miner's limits and the job's timeout, and
commits the digest of the result. Images are not mirrored. A failing command has a digest too, and it differs from
every success.

Re-executions run beside the duty loop, `miner.juryReexecutions` at a time, one by default, so a long run never delays
a seed, a claim, a vote, a ruling or an appeal of the loop.

It votes `NO_INPUTS` when no announced offer hashes to the recipe, or when re-execution, with every announced mirror
tried, keeps failing until ten minutes before the commit window closes. Under a challenge, `NO_INPUTS` counts with the
paid digest. It never earns a fee: it gets the lock back unless a majority voted a digest other than the paid one, and
then loses three fees.

The vote is committed during the commit window, which starts when the claims end, lasts the job's timeout plus one
hour and at most 25 hours, and revealed during the following hour. Your first commit seats the jury if nobody has. The
duty loop journals the vote and reveals it after a restart, even when it was stopped before it saw its commit
confirmed. A wallet with several seats votes once for all of them. dispat computes the sealed vote on your machine
from the vote and a fresh random salt, so your RPC endpoint learns neither until the reveal, and cannot make you sign
a commitment you could not reveal.

When the loop could not serve a seat, `dispat miner case claim-seat <jobId>` claims your tickets, `dispat miner case
vote <jobId> <digest>` or `vote <jobId> no-inputs` commits a vote, and `dispat miner case vote <jobId>` reveals the
journaled vote after the commit window.

## What a seat locks, and for how long

A claimed seat locks eleven fees of your bond, or what was unlocked down to three fees, until the case is resolved:
the claim hour, the commit window, the
reveal hour, the appeal window up to one day after the reveals, and when someone appeals, the appeal's own seed, claims,
votes and reveals. For a job with a one-day timeout that is about 2 days and 3 hours without an appeal and up to about 4
days and 6 hours with one, until someone calls `resolve`. An evicted claim or an unseated round releases its lock at
once.

Seats of both rounds are settled by the deciding round, the appeal when it reached a strict majority and otherwise
the first round; the seats of an appeal without one settle as "no majority". A majority is a strict majority of its
seats for one digest; `NO_INPUTS` never wins one. A seat never loses more than it locked.

| Your seat | Outcome |
| --- | --- |
| Voted the majority's digest | Paid one fee; the lock returns |
| Revealed a digest when no majority formed | Paid one fee; the lock returns |
| `NO_INPUTS`, with no majority for a digest other than the paid one | The lock returns, no fee |
| Voted the paid digest when a majority voted another | Loses its whole lock, eleven fees for a full seat |
| Voted another losing digest, `NO_INPUTS` against a majority for another digest, or did not reveal | Loses three fees; the rest returns |

An appeal that reverses the first ruling can therefore turn a first-round seat's paid vote into a slashed one. Fees
are paid from the job's pot and never exceed what it holds. `dispat miner case status <jobId>` prints every seat's
outcome once the case is final, and the [seat table](./bonded-jobs.md#settlement-and-slashing) gives each case.

## Earnings against cost

A juror earns a fee only on disputed jobs, and only for a seat it holds and votes. The fee is 5 % of the reward and
must cover one re-execution: a task that costs more to run than its fee loses money for every working juror. The
project's economics review found that challenges stay rare when miners are honest and clients sample, so income from
fees is small and depends on how often others cheat or challenge: under 1 % a year on the bond the reservations use
unless more than 0.01 % of jobs reach a jury. Jurors are not paid for standing by, and no standing fee exists, while
every open bonded job reserves 16 seat locks of the pool's bond.

The capital cost is the bond, which stays lockable for 15 days and 6 hours after a cut and then unbonds for 21 days,
and the seat locks while cases run. The risk is three fees per seat for each case you are seated on and miss, and
the seat's whole lock, eleven fees for a full seat, for confirming a wrong digest without re-executing.

## Turnout

Clients and miners count how many seats past juries voted. They refuse a bonded job when fewer than nine tenths of the
seats of the last 64 seated rounds they have seen revealed a vote; rounds still voting are left out. A pool whose
jurors do not show up therefore gets no work. Keep the juror's machine online, with Docker running and gas in the signer wallet.
