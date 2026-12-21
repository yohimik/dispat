import BondedStatus from './_status.mdx';

# Pinned and bonded miners

A project can pay miners through the Sonic marketplace in two ways. In **pinned mode** it pays only miners whose keys
it pinned. In **bonded mode** it pays miners it has never met, and money stands behind every result: miners lock
stake, anyone can challenge a payout, and a jury of staked jurors decides.

Pinned mode is the default and needs no stake. Bonded mode is opt-in with `openMarket: true`.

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
| Smallest reward | 32 wei | 2 S per job |
| Payout | As soon as a quorum has disclosed | After the challenge window, 1 hour by default, or after a jury |
| Delivery | After payment | After `finalize` or a jury's verdict pays the digest |
| A wrong result | A dispute costs the miner two points; no money moves | A jury can slash the paid miners' locks and refund the sponsors |
| A silent miner | Times out and loses two points | Pays one juror fee and the disclosers' shares, grossed up by the commission, from its lock |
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
