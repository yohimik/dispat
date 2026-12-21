import BondedStatus from './_status.mdx';

# Bonded parameters

Every number bonded mode uses, with its default, its bounds and where it lives. A contract constant changes only with
a new deployment. A client setting is read from the project's or the miner's configuration. `f` is the job's juror fee.

<BondedStatus />

## Jobs and payouts

| Parameter | Value or default | Bounds | Where |
| --- | --- | --- | --- |
| Commission | 35 % of the gross reward, on the part paid out | | Contract: `DispatEscrow.COMMISSION_BPS` |
| Rank shares of the net reward | 55 % and 45 % for two miners; 40 %, 35 % and 25 % for three | | Contract: `DispatEscrow` |
| Quorum | 2 of 2 or 3 of 3 | `matches` equals `maximumMiners`, 2 or 3 | Contract: `DispatMarketplace`; client: `verification` |
| Smallest bonded reward | 2 S per job | | Contract: `DispatMarketplace` |
| Stake multiple | 9 | 3 to 19 | Contract: `MINIMUM_STAKE_MULTIPLE`, `MAXIMUM_STAKE_MULTIPLE`; client: `bonded.stakeMultiple` |
| Stake multiple with three miners | | At least 5 | Contract: `MINIMUM_TRIO_STAKE_MULTIPLE`; client: configuration loading |
| Miner lock | Stake multiple times the share of the miner's commitment rank | | Contract: `DispatMarketplace.stakeFor` |
| Free stake to take a slot | The lock of the last rank | | Contract: `DispatMarketplace` admission |
| Juror bond reservation | 16 seat locks, 176 `f` or 8.8 times the reward, from full funding until the job ends | Refused with `ShallowPool` unless bond before the creation block outside the client's, and bond held now, cover every open reservation and this one; releasing bond counts for neither | Contract: `DispatJury.POOL_SEATS`, `DispatJury.admit` |
| Challenge window | 1 hour | 1 hour to 3 days | Contract: `MINIMUM_CHALLENGE_SECONDS`, `MAXIMUM_CHALLENGE_SECONDS`; client: `bonded.challengeWindow` |
| Disclosure window | 15 minutes | 10 minutes to 1 day | Contract: `DispatMarketplace`; client: fixed |
| Acceptance margin | 1 minute | | Contract: `ACCEPTANCE_SECONDS` |
| Reservation | 5 minutes | | Contract: `RESERVATION_SECONDS` |
| Task timeout | The task's mining timeout | At most 1 day | Contract: `MAXIMUM_TIMEOUT_SECONDS` |
| Job lifetime | Set by the first node | At most 7 days | Contract: `MAXIMUM_LIFETIME_SECONDS` |
| Juror fee `f` | 5 % of the gross reward | At least 0.1 S | Contract: `JUROR_FEE_BPS`, `MINIMUM_JUROR_FEE_WEI` |
| Challenge bond | 5 `f` | | Contract: `DispatMarketplace.challenge` |
| Bounty | At most one more bond, from what the pot holds; none for the client or a sponsor | | Contract: `DispatMarketplace.resolve` |
| Silence charge | `f` and the silent miner's part of the disclosers' shares, grossed up by the commission | At most its lock | Contract: `DispatBondedSettlement.endSilence` |
| Silent timeout charge | `f`, burned, only when every slot committed | At most its lock | Contract: `DispatMarketplace` |
| Neutral escalation charge | `f` per seat the first round seated, split between the miners that revealed | At most each lock | Contract: `DispatBondedSettlement.chargeMiners` |
| Input announcement | One location string | 1 byte to 16 KiB | Contract: `DispatMarketplace.announceInputs` |

## Jury

| Parameter | Value or default | Bounds | Where |
| --- | --- | --- | --- |
| Jury size | 5 seats | | Contract: `DispatJury.JURY_SIZE` |
| Appeal size | 11 seats, one appeal per case | | Contract: `DispatJury.APPEAL_SIZE` |
| Seed block | 5 blocks after the round opens | Read within 256 blocks; a later or zero hash schedules another, without limit | Contract: `DRAW_DELAY_BLOCKS` |
| Seed deadline | 1 day from the round's opening | A round with no seed by then lapses | Contract: `SEED_SECONDS` |
| Claim window | 1 hour | | Contract: `CLAIM_SECONDS` |
| Vote commit window | The job's timeout plus 1 hour | At most 25 hours | Contract: `MAXIMUM_VOTING_SECONDS` |
| Vote reveal window | 1 hour | | Contract: `REVEAL_SECONDS` |
| Appeal window | 1 day | From the end of the first round's reveals | Contract: `APPEAL_SECONDS` |
| Seat lock | 11 `f` | | Contract: `JUROR_LOCK_MULTIPLE` |
| Claim floor | 3 `f` (the absence charge) | A claim locks the seat lock, or all free bond when less is free; refused below this | Contract: `ABSENCE_MULTIPLE`, `DispatJury.claimSeat` |
| Appeal seats | Not the appellant, and no ticket that sat in the first round | The wallet's other tickets may sit | Contract: `DispatJury.claimSeat` |
| Juror pay | `f` per seat that voted the deciding round's majority, or that revealed a digest when no majority formed; none for `NO_INPUTS` | From what the pot holds, before a repaid appellant | Contract: `DispatJury.settleJurors` |
| Slash for voting the paid digest against a majority for another | The seat's whole lock, 11 `f` for a full seat | | Contract: `JUROR_LOCK_MULTIPLE` |
| Slash for absence or another wrong vote | 3 `f` | | Contract: `ABSENCE_MULTIPLE`; the [seat table](./bonded-jobs.md#settlement-and-slashing) |
| Appeal bond | 11 `f` | Repaid in full when the appeal changes the verdict or cannot be seated; an appeal without a strict majority leaves the first ruling in force and pays its seats | Contract: `DispatJury.appeal`, `DispatJury.rule` |
| `NO_INPUTS` | `keccak256("dispat.jury.no-inputs")` | | Contract: `DispatJury.NO_INPUTS` |

## Stake

| Parameter | Value or default | Bounds | Where |
| --- | --- | --- | --- |
| Unbonding delay | 21 days | Longer than the longest bonded job, 15 days 6 hours; the contract fails to compile otherwise | Contract: `DispatStake.UNBONDING_SECONDS`, `LONGEST_BONDED_SECONDS` |
| Juror bond | | 0 or at least 1.1 S | Contract: `DispatStake.MINIMUM_JUROR_BOND` |
| Juror bond release | A cut stays lockable by seats for 15 days 6 hours, then `releaseJurorBond` frees it | A later rise takes the releasing bond back first; a release never takes the pool's lockable bond below the reservations | Contract: `DispatStake.JUROR_RELEASE_SECONDS`, `DispatStake.releaseJurorBond` |
| Tickets | Bond before the job's creation block, at most the current and releasing bond, divided by the seat lock | | Contract: `DispatJury.claimSeat` |
| Jury code hash | The vault accepts only a jury with this runtime code hash | | Contract: `DispatStake.JURY_CODE_HASH` |
| Burned stake | Sent to `0x000000000000000000000000000000000000dEaD` | | Contract: `DispatStake.burnPot` |

## Client and miner software

| Parameter | Value or default | Bounds | Where |
| --- | --- | --- | --- |
| Open market | Off | Needs `visibility: public` | Project: `openMarket` |
| Challenge probability | `max(0.2, 2/(1+stakeMultiple))` | Above `1.2/(1+stakeMultiple)`, at most 1 | Project: `bonded.challengeProbability` |
| Run budget | | Covers each task's reward and 16 `f` per job, a challenge bond and an appeal bond | Project: `rewards.maximumPerRun` |
| Posting reserve | Reward and 16 `f` per job, in what the run budget has left and in the wallet | | Client, fixed |
| Deployment check | Before a deposit, a bond rise, posting and taking a bonded job | A passed check is kept per chain, marketplace address and build | Client and miner, fixed |
| Pool capacity | What `DispatJury.admit` measures at funding, less what open jobs reserve, for 16 seat locks; checked first and named | | Client, fixed |
| Pool size | 64 dependable tickets outside the job's parties | 32 with the override | Project: `bonded.allowShallowPool`; miner: `economics.allowShallowJuryPool` |
| Dependable bond | Bonded 3 days before the job's creation block, at it, and now | | Client and miner, fixed |
| Other bond | At most 1/4 of the dependable tickets | | Client and miner, fixed |
| Largest wallet | At most 1/10 of the dependable tickets | | Client and miner, fixed |
| Turnout | At least 9/10 of seats voted over the last 64 seated rounds whose reveals ended | Passes with a warning before any jury sat | Client and miner, fixed |
| Free stake before a claim | The lock of the first rank | | Miner, fixed |
| Free stake before a commit | The lock of the rank the commitment takes | | Miner, fixed |
| Wallet reserve | 11 `f` per open bonded job, the new one included | | Miner, fixed |
| Largest bonded reward | Any | | Miner: `economics.maximumBondedReward` |
| Largest stake multiple | Any | 3 to 19 | Miner: `economics.maximumStakeMultiple` |
| Client exposure | The client's bonded rewards within 40 days at most the dependable bond divided by 32 | At least 1 | Miner: `economics.clientExposureMultiple` |
| Source mirror | None | An HTTPS Git URL; jurors try at most 8 announced mirrors | Miner: `sourceMirror` |
| Juror re-executions at once | 1 | At least 1 | Miner: `juryReexecutions` |
| Double run | `TZ=Pacific/Kiritimati`, `LANG` and `LC_ALL` `tr_TR.UTF-8`, another path, half the CPU from `200%` | | Miner, fixed |
| `SOURCE_DATE_EPOCH` | The source commit's time | | Project, fixed |
| Jury duty | `juror: true` | | Miner: `juror` |
| `NO_INPUTS` vote | 10 minutes before the commit window closes, when re-execution keeps failing | | Juror, fixed |
| Ticket scan | 4,096 tickets per wallet and round | | Juror, fixed |
| Duty loop | Every 30 seconds | | Miner, juror and `dispat marketplace duty`, fixed |

## Deploy the contracts

Deploy from one plain account, not a contract wallet, a relayer or a bundler, in this order, and send nothing else
from that account until the script has finished:

1. The `DispatBondedSettlement` library.
2. `DispatJury`.
3. `DispatMarketplace(treasury, jury)`, with the library linked.

The marketplace's constructor creates its escrow, reputation and stake contracts and attaches the jury to them. The
jury attaches once, and only to a marketplace deployed in a transaction of the jury's own deployer, so nobody can take
it between the two deployments. The stake vault accepts only a jury whose runtime code hash is `JURY_CODE_HASH`, so a
marketplace built with another jury fails to deploy. The pinned hash holds for the contracts package's standard
build: a jury built otherwise is refused by the vault and fails `verify-deployment`. The script
`contracts/sonic/script/DeployBondedMarket.s.sol` deploys in this order and reverts when the wiring or a contract's
code differs from this build; the contracts package README describes it under "Deploy and verify the bonded market".
The repository publishes no deployed address, and the treasury you name receives the commission.

## Verify before you stake

Configure the marketplace's address as `sonic.marketplace` on every node; dispat reads the stake and jury addresses
from it. Then check the deployment against the contracts this build of dispat was made for:

```sh
dispat miner verify-deployment
dispat marketplace verify-deployment
```

Each prints one line per check, 26 in all. They compare the runtime code of the marketplace, the stake vault, the
jury, the escrow, the reputation contract and the settlement library with this build's, with the immutable and link
ranges zeroed; check each immutable and each wiring read, both ways, against the deployment's own addresses; and
check the treasury, the vault's pin of the jury's code hash, the commission and the jury's `NO_INPUTS` vote. A failed
check prints what is wrong. The command exits `1` with `the bonded market's deployment fails <n> of 26 checks
(<names>): do not stake into it or post bonded jobs on it`. dispat runs the same check before a stake deposit, a juror
bond rise, posting a bonded job and taking one, and refuses all of them on a deployment that fails it.

A release build of dispat may carry dispat's own treasury wallet. Every command that connects to a marketplace then
reads the escrow's treasury once and, when it is another address, logs one warning per process and marketplace, with
the fields `marketplace` and `chainId`:

```text
this marketplace pays its commission to <address>, not to this build's treasury <address>: it is not the marketplace this build was released for
```

The command goes on: an independent or private deployment is a legitimate one, and the warning changes neither the
exit status nor any refusal. `verify-deployment` prints `the deployment pays this build's treasury wallet` after the
checks when the treasuries match. A treasury that cannot be read is logged at debug level, and that process does not read it again for the warning;
`verify-deployment` still reads it and compares it. A build
without a treasury wallet, such as a local build or a fork's, reads nothing and warns nothing. A binary whose stamp
is not an address, which only a hand-made build can carry, warns once `this build's treasury wallet "<value>" is not a
nonzero 0x-prefixed address of 40 hexadecimal digits: the binary was built with a malformed DISPAT_TREASURY` and goes
on; `verify-deployment` then ends as its checks say. The warning is not a
security check: it tells a user of a released build that the commission goes elsewhere, and a rebuilt binary says
whatever its builder set. `dispat --version --log-level debug` names the wallet a binary carries, or `none`:

```sh
dispat --version --log-level debug
```
