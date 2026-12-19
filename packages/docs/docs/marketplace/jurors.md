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

Deposit native S into the stake vault, then move part of your free stake into a juror bond. A bond is zero or at least
1.1 S, and it can never drop below what your claimed seats lock. A change moves stake between free and bonded at once.

```sh
dispat miner stake deposit '110 S'
dispat miner juror bond '110 S'
dispat miner juror status --reward '100 S'
```

`juror bond` sets the bond to the amount given; it does not add to it. `juror status` shows the tickets the bond buys
for a job of that reward, your open cases and seats, and the turnout of past juries.

Each job reads your bond as it stood before the block the job was created in, and never more than you bond now. A
bond you add after a job exists gives you no tickets for it, and a bond you remove takes your tickets away. To take
stake out, lower the bond or run `dispat miner juror unbond`, then `dispat miner stake request-withdraw <amount>`: the
stake unbonds for 21 days, and `dispat miner stake withdraw` pays it out. Fees you earn are credited in the stake vault
and paid out by the same `stake withdraw`, without waiting.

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

The duty loop checks for new cases every 30 seconds. While a round's one-hour claim window is open, it computes your
ticket keys from the round's seed and claims your lowest ones, up to the number of seats, five or eleven. It scans at
most 4,096 of a wallet's tickets per round. Each claim locks one seat lock from the unlocked part of your bond. The
lowest claimed keys in the whole pool sit; a lower claim by anyone evicts the highest seated one, and the evicted seat's
lock is released. Missing a claim window costs nothing: you simply do not sit.

You cannot claim a seat on a job whose client or challenger you are, or on which you reserved or held a miner slot. An
appellant cannot sit on its own appeal.

## Re-execute and vote

A seated juror needs inputs. The client, a sponsor or a miner of the job announces its offer on chain, and the dispat
first node and miners do so themselves. The juror accepts an announced offer only when it hashes to the job's recipe
and policy. It then fetches the source at the offer's exact commit, verifies the image manifest, runs the commands in
Docker with the miner's limits and the job's timeout, and commits the digest of the result. A failing command has a
digest too, and it differs from every success.

It votes `NO_INPUTS` when no announced offer hashes to the recipe, or when re-execution keeps failing until ten
minutes before the commit window closes. Under a challenge, `NO_INPUTS` counts with the paid digest. In a neutral
escalation it agrees with the verdict, and against an escalation's majority it loses three fees.

The vote is committed during the commit window, which lasts the job's timeout plus one hour and at most 25 hours, and
revealed during the following hour. The duty loop journals the vote and reveals it after a restart. A wallet with
several seats votes once for all of them.

When the loop could not serve a seat, `dispat miner case claim-seat <jobId>` claims your tickets, `dispat miner case
vote <jobId> <digest>` or `vote <jobId> no-inputs` commits a vote, and `dispat miner case vote <jobId>` reveals the
journaled vote after the commit window.

## What a seat locks, and for how long

A claimed seat locks eleven fees of your bond until the case is resolved: the claim hour, the commit window, the
reveal hour, the appeal day, and when someone appeals, the appeal's own seed, claims, votes and reveals. For a job with a
one-day timeout that is a little over three days. An evicted claim or an unseated round releases its lock
at once.

| Your seat | Outcome |
| --- | --- |
| Voted with the final verdict | Paid one fee; the lock returns |
| `NO_INPUTS` under an upheld challenge, or any revealed vote in a neutral escalation | Paid one fee; the lock returns |
| Voted the paid digest when the jury convicted it | Loses the whole lock, eleven fees |
| Did not reveal, or voted against the final verdict in any other way | Loses three fees; the rest returns |

A first-round seat is judged by the final verdict, so an appeal that reverses the first ruling can turn a paid vote
into a slashed one. Fees are paid from the job's pot and never exceed what it holds.

## Earnings against cost

A juror earns a fee only on disputed jobs, and only for a seat it holds and votes. The fee is 5 % of the reward and
must cover one re-execution: a task that costs more to run than its fee loses money for every working juror. The
project's economics check found that challenges stay rare when miners are honest and clients sample, so income from
fees is small and depends on how often others cheat or challenge.

The capital cost is the bond, which unbonds for 21 days, and the seat locks while cases run. The risk is three fees per
seat for each case you are seated on and miss, and eleven for confirming a wrong digest without re-executing.

## Turnout

Clients and miners count how many seats past juries voted. They refuse a bonded job when fewer than nine tenths of the
seats of the last 64 seated rounds they have seen revealed a vote. A pool whose jurors do not show up therefore gets no
work. Keep the juror's machine online, with Docker running and gas in the signer wallet.
