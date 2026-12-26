import BondedStatus from './_status.mdx';

# Mine bonded jobs

A miner on the open market can take paid work from projects that never pinned it. It pays for that access with
stake: each result it commits locks a multiple of what it can earn, and a jury can take the lock if the result is
wrong. Start with [Running tasks on miners](../configuration/mining.md); this page adds what bonded jobs change.

<BondedStatus />

## Configure the miner

```yaml title="Miner dispat.yaml"
miner:
  name: builder
  identityKeyEnv: MINER_SEED
  repositories:
    allowPublic: true
    include:
      - url: https://example.org/team/source.git
        projectKey: "<project public key>"
        artifactsRepository: https://example.org/team/artifacts.git
  concurrency: 2
  isolation:
    runtime: docker
    network: disabled
  sonic:
    chainId: 14601 # Sonic testnet
    rpcEnv: SONIC_RPC_URL
    signerEnv: MINER_SONIC_KEY
    marketplace: "<marketplace address>"
  economics:
    maximumGasPerAttempt: "0.5 S"
```

`repositories.allowPublic: true` lets the miner take public work, which every bonded job is. The miner still lists
each repository it accepts. `dispat miner` serves bonded jobs only when `miner.sonic` and `miner.economics` are set:
those two start the duty loop that moves its bonded jobs to their end.

Keep `dispat miner` running while any bonded job of yours is open. A job can stay open for its lifetime of up to seven
days plus its challenge window, and a disputed one for up to two jury rounds and an appeal day after that: at most 15
days and 6 hours from its creation.

## Stake before you claim

Check the marketplace first: `dispat miner verify-deployment` compares the runtime code of every contract of the
deployment, and how they name each other, with the contracts this build was made for, and exits `1` on a mismatch. A
deposit, a juror bond rise and taking a bonded job are refused on a deployment that fails it.

Before it claims a job, the miner compares the signed offer with the job on chain, and it refuses an offer that writes
the job ID other than the chain does: `0x` and 64 lower-case hexadecimal digits. A juror digests the chain's form, so a
result committed under another spelling could never match the jury's. The refusal begins `offer names Sonic job` and
names the value, and the miner skips the offer with the warning `miner assignment skipped or interrupted`.

Deposit native S into the marketplace's stake vault. Committing to a bonded job locks `stakeMultiple` times the share
your commitment rank can earn. The contract admits you to a bonded slot only when your free stake covers at least the
lock of the last rank, and refuses a commitment it cannot lock. Before it claims a job, the miner checks that its free
stake covers the lock of the first rank, the largest one, and before it commits, the lock of the rank it would take,
since other jobs may have locked stake meanwhile. A three-miner job needs a stake multiple of at least 5.

| Job | Rank shares | Locks at multiple 9 |
| --- | --- | --- |
| 100 S, two miners | 35.75 S, 29.25 S | 321.75 S, 263.25 S |
| 100 S, three miners | 26 S, 22.75 S, 16.25 S | 234 S, 204.75 S, 146.25 S |
| 10 S, two miners | 3.575 S, 2.925 S | 32.175 S, 26.325 S |

```sh
dispat miner verify-deployment
dispat miner stake deposit '400 S'
dispat miner stake status
dispat miner pool --reward '100 S'
```

A lock returns to your free stake when the job is paid, expires without a result, or a verdict clears you. Stake you
want to take out goes through unbonding: `dispat miner stake request-withdraw '100 S'` moves free stake into unbonding
for 21 days, and a later request restarts the delay for the whole amount being unbonded. Locked stake cannot be
requested until its job ends. After the delay, `dispat miner stake withdraw` pays it out with any credits the vault
holds for you, such as a returned appeal bond.

## Keep an appeal bond in the wallet

An appeal costs eleven juror fees, sent from the wallet rather than taken from stake. Before claiming, the miner
checks that its wallet holds one appeal bond for this job and for every bonded job it still holds stake in, and
refuses the job otherwise. At 100 S an appeal bond is 55 S; at 10 S it is 5.5 S. The refusal reads `a bonded miner
keeps an appeal bond per open bonded job in its wallet, <amount> for <n> jobs with this one; it holds <balance>`.
When the chain cannot be read for one of the jobs it holds, the miner refuses the new job with that read's error
rather than count less than the whole reserve; a job the chain no longer knows is left out. Either refusal skips
the offer with the warning `miner assignment skipped or interrupted`.

The miner also runs the [pool check](./clients.md#the-pool-check) a client runs, with the client and itself as parties,
at the job's creation block and the job's own seat lock. `economics.allowShallowJuryPool: true` lowers its 64
dependable tickets to 32.

## Limit what one client can cost you

A client that wants your stake can buy into the juror pool and challenge your results. Buying a share of the pool pays
only when the rewards it can have judged are large against the honest bond, so the miner bounds what it takes from one
client. Before it claims a bonded job, it adds the rewards of the client's bonded jobs it committed to within the last
40 days, or still holds stake in, and of those it is about to take, and refuses the job when the sum exceeds the pool's
dependable bond at the job's seat lock divided by `economics.clientExposureMultiple`, 32 by default. The refusal begins
`bonded jobs from client <wallet> would hold <amount> of rewards within 40 days with this job of <amount>`. The miner
journals these jobs with its signer, so a restart keeps counting them. The bound comes from [Risks and
assumptions](./risks.md#how-much-one-counterparty-can-have-judged): 32 times holds while work is delivered only after
payment, as dispat does; lower it only for clients you know.

Two caps bound one job: `economics.maximumBondedReward` refuses a larger reward, and `economics.maximumStakeMultiple`,
3 to 19, refuses a job that locks more times your share. Both are off by default.

```yaml title="Miner dispat.yaml"
miner:
  economics:
    maximumGasPerAttempt: "0.5 S"
    maximumBondedReward: "100 S"
    maximumStakeMultiple: 9
    clientExposureMultiple: 32
```

## The double run

A juror runs your task later and on another machine. Before it commits, the dispat miner runs a bonded task a second
time: from a fresh checkout under another path, with `TZ=Pacific/Kiritimati`, `LANG` and `LC_ALL` set to
`tr_TR.UTF-8`, and half the CPU share when the task may use at least `200%`. If the digests differ it reports a failure
instead of committing. Every run of a bonded task receives `SOURCE_DATE_EPOCH` set to the source commit's time.

The second run happens minutes after the first. It cannot detect a task whose output depends on the date, or one that
changes behaviour at a later time. Such a task matches on both runs, and five jurors who run it the next day can agree
on another digest and convict you. You carry that risk: take bonded work only from tasks you have reason to believe
are reproducible.

## Reveal, payout and delivery

The miner journals its salt before committing and reveals as soon as the contract allows, after a restart too. Once
admission closes it has the job's disclosure window, 15 minutes as dispat offers it, to reveal.

Once a quorum has revealed, the first node calls `accept`. Your miner waits 30 seconds, and 15 more for each matching
miner that committed before it, and then calls `accept` itself if the job is still open. So a first node that went
offline delays the challenge window by 30 seconds when your miner is the first matching miner, and by up to about a
minute when it is the last. After a restart the wait counts from the miner's first check, and a bonded job is left to
its expiry, which holds the result as `accept` would.

After a quorum reveals, the payout waits for the challenge window. The duty loop calls `finalize` once the window has
passed, then publishes your sealed artifacts to the project's artifacts repository. It never publishes before your digest
is paid, so a client cannot keep work it then has refunded.

## Challenges and appeals

When a challenge opens a case, the duty loop announces the job's offer on chain so jurors can re-execute it, records
the round's seed, and moves the case on like anyone may.

A client that hosts the source can withhold it from the jury, and jurors that cannot fetch it vote `NO_INPUTS`, which
leaves a first-round conviction in force. Set `miner.sourceMirror` to an HTTPS Git repository you own and can push to
without a prompt. After committing to a bonded job the miner pushes the job's source commit there under
`refs/dispat/sources/<jobId>`, and when the job is disputed, and again when it appeals, it announces the mirror as
`dispat-source:<url>` beside the offer. Jurors try the project's repository first, then every announced mirror, at most
eight, and accept only the offer's exact commit. Images are not mirrored: pull them from a registry anyone can read. A
miner that cannot push still serves the job and logs a warning that the jury may have no inputs to clear its result.

```yaml title="Miner dispat.yaml"
miner:
  sourceMirror: https://example.org/miner/sources.git
```

When the first round of a challenge convicts the paid digest you committed, the duty loop appeals before the appeal
window closes, one day after the first round's reveals, bonding the eleven fees from your wallet. It does not appeal
the ruling of an escalation. Without an appeal by the honest side, a cartel with a third of the claimed tickets can
make a false challenge pay; see [Risks and assumptions](./risks.md).

The appeal bond comes back first from the pot when the appeal changes the verdict or cannot be seated. An appeal that
confirms the conviction pays its jurors from the bond.

## What silence costs

A committed miner that does not reveal within its window triggers the silence rule. It pays one juror fee and its part
of the shares the disclosing miners would have earned, grossed up by the 35 % commission, at most its whole lock, and
loses two reputation points. At 100 S a silent second miner pays 60 S: 35.75 S goes to the first miner and 19.25 S to
the treasury if the first miner's digest stands, and 5 S is burned. `dispat marketplace estimate` prints each rank's
lock and silent charge for a bonded project.

That is cheaper than a conviction, which takes the whole lock (263.25 S for the second rank at 100 S), but it earns
nothing. If you stayed silent and the digest the others disclosed differs from your own run's, the duty loop
challenges it inside the window; a conviction returns what you paid beyond the fee. Only a silent miner that had
committed can challenge a silenced job; no other miner of the job can.

When nobody revealed, or the revealed digests differ, a committed miner timed out after its window pays one fee,
burned, and only when every slot of the job committed.

A network failure that keeps you from revealing in time costs the same as staying silent on purpose.

## When the duty loop cannot read the chain

The duty loop makes a pass every 30 seconds. When a read from the chain fails, it logs a warning with the job and the
error, leaves that job until the next pass and goes on with the others:

| Warning | What the pass did not do |
| --- | --- |
| `job of a journaled commitment not read` | Look at a job you committed to and did not disclose, to challenge a silenced job's differing digest |
| `challenge window of a silenced job not read` | Challenge a silenced job's differing digest, because the end of its window is unknown |
| `case of a disputed bonded job this miner was paid for not read` | Appeal a first-round conviction of the digest you committed |

The next pass tries again. A warning that repeats for a job means the chain endpoint does not answer for it: fix the
endpoint before the challenge window or the one-day appeal window closes, or take the step by hand with
`dispat miner case challenge <jobId> <digest>` or `dispat miner case appeal <jobId>`.

## Inspect and step a job by hand

`dispat miner case status <jobId>` shows a bonded job, its case and the step that is due. `dispat miner case next
<jobId>` sends that step. The other [case actions](../cli/miner.md#bonded-job-steps) send one named step and refuse,
with the reason, a step the contract would refuse.
