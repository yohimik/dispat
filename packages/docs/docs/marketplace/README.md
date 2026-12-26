import BondedStatus from './_status.mdx';

# Pinned and bonded miners

A project can pay miners through the Sonic marketplace in two ways. In **pinned mode** it pays only miners whose keys
it pinned. In **bonded mode** it pays miners it has never met, and money stands behind every result: miners lock
stake, anyone can challenge a payout, and a jury of staked jurors decides.

Pinned mode is the default and needs no stake. Bonded mode is opt-in with `openMarket: true`. Pinned miners can also
work for free, with no wallet and no chain: see [Use it for free](#use-it-for-free).

<BondedStatus />

## Pinned mode

The project lists each miner's public key in `minerKeys` and keeps `visibility: private`. Only those miners can be
paid. A disclosed quorum is paid as soon as the contract allows, and the first node installs the first delivery whose
artifacts hash to the paid digest. A miner that delivers nothing or another result can be disputed, which costs it
reputation points but moves no money.

You trust the pinned operators. Nothing on chain checks what they ran. Use it for your own machines, a team's
machines, or operators you have an agreement with. [Running tasks on miners](../configuration/mining.md) sets it up.

## Bonded mode

The project offers a public task with `openMarket: true`. Any miner with enough free stake can take it. Each miner
that commits a result locks a multiple of the share it can earn. Two or three miners must agree. Their payout then
waits for a challenge window, during which anyone can challenge it by bonding the jury's fees. The first node
re-executes a sample of payouts itself and challenges a mismatch. A jury drawn from staked jurors re-executes the task
and votes. A conviction slashes the miners that were paid for the wrong digest and refunds the sponsors; an upheld
payout goes ahead. Miners deliver their artifacts only after their digest is paid.

You trust that hostile jurors hold less than about one third of the juror tickets that claim, that honest jurors are
online and re-execute, and that the task gives the same digest on any machine at any time. The juror pool also limits
how much bonded work can be open: each open job reserves juror bond of 8.8 times its reward. [Risks and
assumptions](./risks.md) states every assumption with the numbers measured for it.

## Compare the two

| | Pinned mode | Bonded mode |
| --- | --- | --- |
| Turned on by | `minerKeys` with `visibility: private` (the default) | `openMarket: true` with `visibility: public` |
| Who can mine | The miners whose keys the project pinned | Any miner with free stake for the lock |
| Who you trust | The pinned operators | Jurors holding more than about two thirds of the tickets that claim being honest and online, and a reproducible task |
| Stake | None | Miners lock 3 to 19 times their share (9 by default, at least 5 with three miners); jurors bond 11 fees per seat |
| Quorum | 1 of 1, 2 of 2, 2 of 3 or 3 of 3 matching results | 2 of 2 or 3 of 3 matching results |
| Smallest reward | 32 wei, or nothing for [free work](#use-it-for-free) | 2 S per job |
| Payout | As soon as a quorum has disclosed | After the challenge window, 1 hour by default, or after a jury |
| Delivery | After payment | After `finalize` or a jury's verdict pays the digest |
| A wrong result | A dispute costs the miner two points; no money moves | A jury can slash the paid miners' locks and refund the sponsors |
| A silent miner | Times out and loses two points; in [free work](#use-it-for-free) its seat goes to the next miner and it loses nothing | Pays one juror fee and the disclosers' shares, grossed up by the commission, from its lock |
| Inputs | Private repositories allowed | Public source at an exact commit and an image pinned by digest |
| What can go wrong | A pinned operator returns bad work and you lose the reward | A cartel holding about half of the claimed jury tickets, about one third with paid decoys and less when honest jurors stay away, can convict honest miners or protect bad work; anyone can fill the pool's capacity and keep bonded jobs refused; a task that is not reproducible convicts honest miners |

## Which should I use

Use pinned mode unless you need miners you do not know.

Use bonded mode only when all of these hold:

- the task's inputs are public and the task gives the same digest on any machine at any time;
- each job pays at least 2 S;
- the marketplace you configure passes `dispat marketplace verify-deployment`;
- a juror pool passes the [pool check](./clients.md#the-pool-check) for that reward and has room for the job's
  reservation;
- the run can wait for the challenge window, and the first node can re-execute a sample of the payouts.

Read next:

- [How a bonded job runs](./bonded-jobs.md): every step, deadline and outcome.
- [Post bonded jobs](./clients.md), [mine bonded jobs](./miners.md) and [serve on a jury](./jurors.md).
- [Risks and assumptions](./risks.md) and the [parameter reference](./parameters.md).

## Use it for free

A project can hand tasks to miners it pinned and pay nothing. Leave out the `sonic` block and every reward. The
project and its miners then exchange signed offers and sealed results through Git alone: nobody needs a wallet, an RPC
endpoint or a balance, and nothing is sent to the chain. Each node needs only its Ed25519 identity seed and access to
the Git repositories.

```yaml title="Project dispat.yaml"
execution:
  timeouts:
    admission: 5m
    task: 30m
  decentralized:
    enabled: true
    tasks: true
    visibility: private
    minReputation: 0
    identityKeyEnv: PROJECT_SEED
    minerKeys:
      alpha: "<miner public key>"
      beta: "<miner public key>"
    artifactsRepository: git@example.org:team/artifacts.git
    artifactsVisibility: private
    verification:
      requiredMatches: 2
      maximumMiners: 2
```

```yaml title="Miner dispat.yaml"
miner:
  name: alpha
  identityKeyEnv: MINER_SEED
  repositories:
    include:
      - url: git@example.org:team/source.git
        projectKey: "<project public key>"
        artifactsRepository: git@example.org:team/artifacts.git
        allowUnpaid: true
  isolation:
    runtime: docker
    network: disabled
```

The rest of the setup is the one in [Running tasks on miners](../configuration/mining.md). Free work takes these shapes:

- One miner, or a quorum of 2 of 2, 2 of 3 or 3 of 3 pinned miners. The first node opens every result itself and
  installs it only when `requiredMatches` results have the same digest. When the first two of a 2 of 3 differ, it
  admits a third. When an admitted miner misses its assignment's deadline, reports a failure or returns a result the
  first node cannot use, its seat goes to the next pinned miner that proposed, while the quorum has a seat left. The
  miner that left earns nothing. A 1 of 1, 2 of 2 or 3 of 3 has no seat left, so such a miner fails the task. The
  error names the miner by the start of its key, the assignment and the deadline that passed, and counts the results
  the first node observed in time. The first node must see a result in Git before the assignment's deadline. A
  result pushed shortly before the cutoff can miss the quorum if the first node is paused or its Git connection
  stalls.
- `visibility: private` with the miners pinned in `minerKeys`. Work for miners nobody pinned, and any reward, needs a
  `sonic` block, and then every step of every job is a transaction.
- `minReputation: 0` for new miners. A free task is scored in the project's own Git history, which starts at zero
  and never transfers to Sonic. With the default of 1, the first node skips a new miner's proposal and logs
  `skipped a miner proposal below the reputation floor` at debug, then `every miner proposal was below the reputation
  floor` at warn. The run ends with `miners proposed, but no proposal met the reputation floor of minReputation 1
  before the admission deadline`.

Both sides log the task as free when it is taken: the first node's `assigned miner` line and the miner's `miner started
task` line carry `"free":true` (`free=true` in the console format). At debug level each also says that it sends no
transaction.

A project with a `sonic` block opens a Sonic job for every task, free ones too. Each step is then a transaction, and
the project and its miners pay gas for it. Run free work from a configuration without the block.

A miner that also serves paid projects has its own `sonic` block and `economics`. It still reads the chain when it
starts, and its 30 s duty cycle reads it for the paid jobs it journaled. A free task adds no request, and the miner
sends no transaction for it.

A free quorum needs dispat 1.11 or later on the first node and on every miner. A one-miner task works across
versions. An older miner refuses a free quorum's offer with the warning `paid or public job requires Sonic` and
proposes nothing. The run then ends with `miner admission: no miner claimed the task before the admission deadline`
when every miner is older, or with `miner admission: only 1 of 2 required miners claimed task` when one of two is.

### Opt in or out as a miner

A miner refuses free work unless the repository entry sets `allowUnpaid: true`. `economics.allowUnpaid: true` allows it
for every repository entry that does not set its own value. The refusal is logged as `miner does not accept unpaid assignments`. `minimumReward` and
`minimumRewardPerHour` apply to paid work only: they do not refuse a free task the miner allowed. An explicit
`economics.minimumProjectReputation` above 0 refuses free work over Git, which has no public score.

### What free work gives up

Free work has no payout and no stake, so nothing that rests on money applies to it:

- No miner locks stake, no payout waits for a challenge window, the first node samples nothing, and no jury
  re-executes the task. A wrong result costs its miner nothing, neither stake nor points.
- One miner's result is installed as it is: you trust the pinned operator, as in pinned mode. A quorum catches a
  miner whose artifacts differ from the others', but miners that agree on a wrong result are installed. Keys do not
  prove distinct owners: one operator holding two pinned keys fills a quorum of two.
- A miner killed during a task keeps no journal. Its assignment passes its deadline, the first node fails the task,
  and the next run hands it out again.

Nothing limits how many free offers a project posts. A miner runs only offers that the project key it lists has
signed, at most `concurrency` at a time and within `maxTryDuration`, in Docker with no network. No other rate limit
or quota applies.

A TinyGo build cannot serve as a miner or install a job's artifacts. As a first node it can hand out a free task that
declares no outputs.

## Try a job on a testnet

Run one job on Sonic's testnet with the configuration you use on mainnet, and nothing on mainnet is touched.

1. Name both networks in the project's `execution.decentralized.sonic` and in the miner's `miner.sonic`, keeping
   `network: mainnet` so that every command without the flag stays on mainnet. Give the testnet its own endpoint and
   key variables:

   ```yaml
   sonic:
     network: mainnet
     networks:
       mainnet:
         chainId: 146
         rpcEnv: SONIC_RPC
         signerEnv: PROJECT_SONIC_KEY
         marketplace: "<mainnet marketplace address>"
       testnet:
         chainId: 14601
         rpcEnv: SONIC_TESTNET_RPC
         signerEnv: PROJECT_SONIC_TESTNET_KEY
         marketplace: "<testnet marketplace address>"
   ```

   The miner writes the same entries with its own key variables, and no `miner.signerEnv`.
2. Create a testnet wallet for the project and one for the miner, fund them with test S from Sonic's testnet faucet,
   and export the keys and the endpoint, for example `SONIC_TESTNET_RPC=https://rpc.testnet.soniclabs.com`. Check the
   project wallet with `dispat marketplace balance --network testnet`.
3. On the miner, serve the testnet:

   ```sh
   dispat miner --network testnet
   ```

4. In the project, run the task on the testnet:

   ```sh
   dispat run verify --network testnet
   ```

Both commands log `Sonic network` with `"network":"testnet"` and `"chainId":14601`, and warn
`--network overrides the configured sonic.network`. The job is opened, paid and scored on the testnet with the testnet
keys. Mainnet's endpoint and keys are not read, and the Sonic journal keeps the testnet's records under chain 14601.
When you redeploy the testnet contracts, update `marketplace` in the testnet entry: the new marketplace starts with a
fresh duty cursor and exposure ledger, and the same keys are refused there until the old marketplace's open jobs and
jury cases have finished or timed out.
For bonded jobs run `dispat marketplace duty --network testnet` beside the run. `--network` is a flag of the command
it is given to: a `dispat` that a script of the run starts uses the configured `network` unless the script passes
`--network` itself. [Choose the Sonic
network](../configuration/mining.md#choose-the-sonic-network) lists every rule and refusal.
