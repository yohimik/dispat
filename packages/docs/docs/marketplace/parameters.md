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
| Miner lock | Stake multiple times the share of the miner's commitment rank | | Contract: `DispatMarketplace.stakeFor` |
| Challenge window | 1 hour | 1 hour to 3 days | Contract: `MINIMUM_CHALLENGE_SECONDS`, `MAXIMUM_CHALLENGE_SECONDS`; client: `bonded.challengeWindow` |
| Disclosure window | 15 minutes | 10 minutes to 1 day | Contract: `DispatMarketplace`; client: fixed |
| Acceptance margin | 1 minute | | Contract: `ACCEPTANCE_SECONDS` |
| Reservation | 5 minutes | | Contract: `RESERVATION_SECONDS` |
| Task timeout | The task's mining timeout | At most 1 day | Contract: `MAXIMUM_TIMEOUT_SECONDS` |
| Job lifetime | Set by the first node | At most 7 days | Contract: `MAXIMUM_LIFETIME_SECONDS` |
| Juror fee `f` | 5 % of the gross reward | At least 0.1 S | Contract: `JUROR_FEE_BPS`, `MINIMUM_JUROR_FEE_WEI` |
| Challenge bond | 5 `f` | | Contract: `DispatMarketplace.challenge` |
| Bounty | At most one more bond, from what the pot holds; none for the client or a sponsor | | Contract: `DispatMarketplace.resolve` |
| Silence charge | `f` and the silent miner's part of the disclosers' shares | At most its lock | Contract: `DispatBondedSettlement.endSilence` |
| Silent timeout charge | `f`, burned | At most its lock | Contract: `DispatMarketplace` |
| Neutral escalation charge | `f` per first-round seat that voted, split between the miners that revealed | At most each lock | Contract: `DispatBondedSettlement.chargeMiners` |
| Input announcement | One location string | 1 byte to 16 KiB | Contract: `DispatMarketplace.announceInputs` |

## Jury

| Parameter | Value or default | Bounds | Where |
| --- | --- | --- | --- |
| Jury size | 5 seats | | Contract: `DispatJury.JURY_SIZE` |
| Appeal size | 11 seats, one appeal per case | | Contract: `DispatJury.APPEAL_SIZE` |
| Seed block | 5 blocks after the round opens | Read within 256 blocks, at most 3 seed blocks per round | Contract: `DRAW_DELAY_BLOCKS`, `MAXIMUM_DRAWS` |
| Claim window | 1 hour | | Contract: `CLAIM_SECONDS` |
| Vote commit window | The job's timeout plus 1 hour | At most 25 hours | Contract: `MAXIMUM_VOTING_SECONDS` |
| Vote reveal window | 1 hour | | Contract: `REVEAL_SECONDS` |
| Appeal window | 1 day | | Contract: `APPEAL_SECONDS` |
| Seat lock | 11 `f` | | Contract: `JUROR_LOCK_MULTIPLE` |
| Juror pay | `f` per seat agreeing with the final verdict | From what the pot holds | Contract: `DispatJury.settleJurors` |
| Slash for confirming a convicted digest | 11 `f` | | Contract: `JUROR_LOCK_MULTIPLE` |
| Slash for absence or another wrong vote | 3 `f` | | Contract: `ABSENCE_MULTIPLE` |
| Appeal bond | 11 `f` | | Contract: `DispatJury.appeal` |
| `NO_INPUTS` | `keccak256("dispat.jury.no-inputs")` | | Contract: `DispatJury.NO_INPUTS` |

## Stake

| Parameter | Value or default | Bounds | Where |
| --- | --- | --- | --- |
| Unbonding delay | 21 days | Longer than the longest bonded job, about 13.3 days; the contract fails to compile otherwise | Contract: `DispatStake.UNBONDING_SECONDS` |
| Juror bond | | 0 or at least 1.1 S, never below the seats it locks | Contract: `DispatStake.MINIMUM_JUROR_BOND` |
| Tickets | Bond before the job's creation block, at most the current bond, divided by the seat lock | | Contract: `DispatJury.claimSeat` |
| Burned stake | Sent to `0x000000000000000000000000000000000000dEaD` | | Contract: `DispatStake.burnPot` |

## Client and miner software

| Parameter | Value or default | Bounds | Where |
| --- | --- | --- | --- |
| Open market | Off | Needs `visibility: public` | Project: `openMarket` |
| Challenge probability | `max(0.2, 2/(1+stakeMultiple))` | Above `1.2/(1+stakeMultiple)`, at most 1 | Project: `bonded.challengeProbability` |
| Run budget | | Covers each task's reward and one challenge bond per job | Project: `rewards.maximumPerRun` |
| Pool size | 64 dependable tickets outside the job's parties | 32 with the override | Project: `bonded.allowShallowPool`; miner: `economics.allowShallowJuryPool` |
| Dependable bond | Bonded 3 days before the job's creation block, at it, and now | | Client and miner, fixed |
| Other bond | At most 1/4 of the dependable tickets | | Client and miner, fixed |
| Largest wallet | At most 1/10 of the dependable tickets | | Client and miner, fixed |
| Turnout | At least 9/10 of seats voted over the last 64 seated rounds | Passes with a warning before any jury sat | Client and miner, fixed |
| Free stake before a claim | The lock of the first rank | | Miner, fixed |
| Wallet reserve | 11 `f` per open bonded job, the new one included | | Miner, fixed |
| Double run | `TZ=Pacific/Kiritimati`, `LANG` and `LC_ALL` `tr_TR.UTF-8`, another path, half the CPU from `200%` | | Miner, fixed |
| `SOURCE_DATE_EPOCH` | The source commit's time | | Project, fixed |
| Jury duty | `juror: true` | | Miner: `juror` |
| `NO_INPUTS` vote | 10 minutes before the commit window closes, when re-execution keeps failing | | Juror, fixed |
| Ticket scan | 4,096 tickets per wallet and round | | Juror, fixed |
| Duty loop | Every 30 seconds | | Miner and juror, fixed |

## Deploy the contracts

Deploy in this order:

1. `DispatJury`.
2. The `DispatBondedSettlement` library.
3. `DispatMarketplace(treasury, jury)`, with the library linked.

The marketplace's constructor creates its escrow, reputation and stake contracts and attaches the jury to them. A jury
attaches once: a second marketplace that names the same jury fails to deploy, so a deployed pair always points at each
other. Configure the marketplace's address as `sonic.marketplace` on every node; dispat reads the stake and jury
addresses from it. The repository publishes no deployed address, and the treasury you name receives the commission.
