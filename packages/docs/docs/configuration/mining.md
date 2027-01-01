import BondedStatus from '../marketplace/_status.mdx';
import {DemoScene} from '@site/src/components/DemoScene';

# Running tasks on miners

A first node can ask another machine to run an independent package script against a committed Git revision.
Both machines run dispat. They exchange signed Git evidence without a hosted job API. The first node still
owns preparation, verification, release records, publication and tags.

Start with an unpaid task in a private repository. Use a disposable checkout, a dedicated miner account and
a restricted artifacts repository. A miner runs code from the project. Review that code before granting access.
Unpaid work for pinned miners needs no wallet and no chain, also with a quorum of miners; see [Use it for
free](../marketplace/README.md#use-it-for-free).

## Prepare the project

Give each node its own Ed25519 key. Put the 32-byte seed in the environment variable named by
`identityKeyEnv` and exchange the corresponding **public** keys over a trusted channel. Encode both as
unpadded base64url. Replace the illustrative key values below. Keep the seeds outside Git.

```yaml title="Project dispat.yaml"
runtime:
  type: docker
  image: node:24-alpine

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
      builder: "<miner public key>"
    artifactsRepository: git@example.org:team/artifacts.git
    artifactsVisibility: private
    scheduling:
      maxConcurrentMiners: 4
      maxConcurrentAssignments: 4

spaces:
  libraries:
    path: packages

scripts:
  verify: node --test

mining:
  scripts:
    verify:
      placement: miner
      timeout: 10m
      reward: "0 S"
```

Run `dispat compute docker --write`, review the diff and commit the configuration. The project needs a
clean tracked checkout and an `origin` that miners can fetch at the exact commit. Use a self-contained
[Docker image](runtime.md) with the required tools and dependencies. A miner has no network during the task.

## Prepare the miner

```yaml title="Miner dispat.yaml"
miner:
  name: builder
  identityKeyEnv: MINER_SEED
  repositories:
    include:
      - url: git@example.org:team/source.git
        projectKey: "<project public key>"
        artifactsRepository: git@example.org:team/artifacts.git
        allowUnpaid: true
  concurrency: 2
  maxTryDuration: 15m
  resources:
    cpu: 400%
    memory: 8GiB
    storage: 16GiB
  isolation:
    runtime: docker
    network: disabled
    cpu: 200%
    memory: 4GiB
```

The source URL must match the project's origin. Use HTTPS, SSH or the Git SSH form above. Configure the
local Git credential helper or SSH agent on the miner. Never embed credentials in URLs. Start
`dispat miner` from the directory containing the miner configuration, then run
`dispat run verify --since all` in the project.

The miner checks read access, materializes the pinned source without its Git directory, validates Docker
and creates and removes a signed probe in the artifacts repository **before claiming**. If both configurations
omit `artifactsRepository`, the project repository must allow the probe and artifact writes. The first node must
have read access to the artifacts repository. Protect the canonical branches and tags on the Git server.
Reserve `refs/heads/dispat-mining/` for the protocol. Limit miner writes to probes, pending proposals,
encrypted claims and encrypted outcomes. Verify the actual repository visibility before choosing
`artifactsVisibility`. It is an operator declaration.

One logical CPU is `100%`. Write CPU and memory as positive whole numbers with their unit, such as `200%` and
`4GiB`, without a sign. Dispat sets no CPU ceiling: Docker refuses a task that asks for more CPUs than the
machine has. Aggregate CPU and memory determine how many concurrent slots fit on the miner.
The miner reserves space for Git metadata and divides the remaining storage budget equally between
slots. The default total is `8GiB`. The miner checks before admission, during work and after each command.
A fast writer can exceed the limit between checks. Use filesystem quotas for a hard limit and separately
bound Docker’s image store. Checkouts must contain only regular files and directories.

Both nodes verify the Linux image manifest for the target architecture. The project signs the index,
platform and selected digest. A miner checks the manifest independently before claiming a task and
reuses that verification for the same immutable reference.

A miner serves only offers for its own platform: Linux on the architecture of its dispat binary. An offer carries
the platform of the first node that posted it, so an arm64 first node's tasks go only to arm64 miners. The miner
skips any other offer and logs `miner assignment skipped or interrupted` with the reason `offer is for <p> and this
miner executes only <q>: an offer carries its first node's platform`. To serve both architectures, run a miner on
each.

A shorter repository-specific `maxTryDuration` further limits admission. A skipped offer carries no
penalty. The deadline binds after confirmation. The example admits a new operator with a score of
zero. Git-only work records signed project-local history under `dispat-mining/history/`. One operator can
earn at most five points a day and twenty points from one project. This score never transfers to Sonic.

## Choose where work runs

Set `mining` on a package or use `mining.scripts` for named run scripts and `mining.stages` for eligible
release commands. Enable `execution.decentralized.releases` for release work. Use `runOnly: orchestrator`
for signing or any task requiring trusted credentials. Set `participate: false` under `decentralized` to
send eligible work to miners by default. Existing distribution modes are separate from placement.
Keep `execution.choreographers` and active decentralized placement in separate configurations. Both
protocols currently claim from the task inventory, so combining them fails validation.

Use `runArtifacts` for repository-relative folders produced by a named run script. Use `buildArtifacts` for
package-relative build artifacts and custom release stages that produce outputs. A verified result must
contain a file under each declared root. Console logs do not participate in the hash.

Release mining (`releases: true`) installs what miners return into a release that the first node then
publishes, so it requires `visibility: private` with miners pinned in `minerKeys`, or a verification quorum
with `requiredMatches` of at least 2. Configuration loading refuses any other release mining, and the first
node refuses a mined release stage on a public pool with fewer than two matching results.

A task without declared outputs runs only on miners pinned in `minerKeys` with `visibility: private`, and so
does every sharded task, because shards cannot declare outputs. Its digest is a function of the public offer
and the command's status: a miner can commit the matching digest without running anything, and replicas agree
on a constant. The first node refuses such a task on a public or reputation-gated pool. Declare the files a
task produces so that its digest depends on work only a miner that ran it can know.

For a script which already knows how to partition its inputs, set `shards: {count: 4}` on the script's
mining rule. Each partition receives a zero-based `DISPAT_SHARD_INDEX`, `DISPAT_SHARD_COUNT`,
`DISPAT_TASK_ID` and `DISPAT_ASSIGNMENT_ID`. Each runs the full command list. Do not shard commands
that write a common output directory. The task budget must divide exactly into whole-wei partition rewards
of at least 32 wei each; otherwise the run refuses the task. `1 S` divides among 2, 4, 5 or 8 partitions,
not among 3.

For a non-bonded mined release stage, if the command or a hook using the stage’s Docker image is a script
group, the stage’s before and post hooks that use that image run with the command in the same miner
task. For paid work, this is one paid task per partition. The miner’s sandbox has no network. When the
stage is sharded, these hooks run once per partition.
Hooks on a different runtime run on the first node. If the command and the hooks using the stage’s image
contain no group, only the command is mined and the hooks run on the first node.

With `placement: preferMiner` and `scheduling.fallback: local`, an unpaid Git task can fall back to
the configured local runtime when no miner is approved for it, a quorum task too: the first node runs it
once on its own machine, which the project trusts more than any miner. Proposals all below `minReputation`
count as unclaimed. A confirmed task, a quorum that only part of its miners claimed, a shard or a task
with uncertain approval never falls back. With `placement: miner`, a missed admission deadline fails the task.
A verified command failure on unpaid Git work is retryable within `execution.maxAttempts`.

A versioned offer carries the planned package, workspace, release notes and provider-update variables.
The first node captures them once. The miner, each replica, a compatible juror and an eligible local
fallback use those values. The planned provider entries stay the same even if a provider later fails or
is skipped. Update your miners before relying on versioned offers. See the
[environment reference](../reference/environment.md#workspace-data) for the script variables.
Scripts on bonded jobs do not receive these listings yet.

## Route linked packages

For a linked fleet, list the approved origins on the first node under `execution.decentralized.repositories`.
Use the owning repository names from the workspace. Each repository uses its own origin for artifacts
unless it declares a separate artifacts repository.

```yaml
execution:
  decentralized:
    repositories:
      frontend:
        url: https://example.org/team/frontend.git
        visibility: public
      backend:
        url: git@example.org:team/backend.git
        visibility: private
        artifactsRepository: git@example.org:team/artifacts.git
        artifactsVisibility: private
```

Use explicitly approved repositories even with `allowPublic: true`. Public work needs Sonic, isolated
Docker execution and inputs safe for every reader of the source repository. The offer contains command
text. Never include secrets in it. The current miner path requires the complete provider graph to fit in one
authorized Git tree. Public commands and image names must occur in the committed configuration of that
tree. Configured package environments, forwarded command arguments, inherited artifact values and cross-repository
inputs are refused. Keep tasks that require a private library or its artifacts on authorized nodes.

## Choose who may be paid

Paid work runs in one of two [trust modes](../marketplace/README.md). In pinned mode, the default, only miners the
project pins in `minerKeys` with `visibility: private` are paid. In bonded mode, `openMarket: true` with
`visibility: public`, any miner with enough stake can be paid, after a challenge window, and a staked jury rules on
disputes. Configuration loading refuses a public project with a positive `rewards.perTask` unless `openMarket` is set,
and the first node refuses a paid task on a public pool outside bonded mode.

In this version, Dispat refuses a bonded release stage with a script group in its command or hooks before opening or funding a job, so use an ordered array or choose a non-bonded placement.

<BondedStatus />

Pinned mode needs no stake because you trust the operators you pinned. Without bonds a matching quorum is paid
whatever it delivered, a dispute returns no money, and every committed miner has a 60-second window to disclose after
admission closes. Bonded mode replaces those rules for its jobs; [How a bonded job runs](../marketplace/bonded-jobs.md)
describes them, and [Risks and assumptions](../marketplace/risks.md) states what they rely on.

| Key | Default | Bounds | Meaning |
| --- | --- | --- | --- |
| `decentralized.openMarket` | `false` | Needs `visibility: public` and `verification.requiredMatches` of 2 or 3 equal to `maximumMiners` | Pay miners the project has not pinned, as bonded jobs. |
| `decentralized.bonded.stakeMultiple` | `9` | 3 to 19 | How many times its share each committing miner locks. With `requiredMatches: 3` it must be at least 5. |
| `decentralized.bonded.challengeWindow` | `1h` | `1h` to `72h` | How long each payout can be challenged; the run waits for it. |
| `decentralized.bonded.challengeProbability` | `max(0.2, 2/(1+stakeMultiple))` | Above `1.2/(1+stakeMultiple)`, at most 1 | Share of payouts the first node re-executes and challenges on a mismatch. |
| `decentralized.bonded.allowShallowPool` | `false` | Lowers only the 64 dependable tickets, to 32 | Post bonded jobs on a juror pool that fails the [pool check](../marketplace/clients.md#the-pool-check). |
| `miner.juror` | `false` | Needs `miner.sonic` and `miner.economics` | Serve on juries for bonded jobs; see [Serve on a jury](../marketplace/jurors.md). |
| `miner.economics.allowShallowJuryPool` | `false` | Lowers only the 64 dependable tickets, to 32 | Accept bonded jobs on a juror pool that fails the pool check. |
| `miner.juryReexecutions` | `1` | At least 1 | How many juror re-executions run at once, beside the duty loop. A seat whose re-execution could not finish before the commit window closes is not claimed. |
| `miner.sourceMirror` | None | An HTTPS Git URL without credentials | A repository the miner owns. It pushes each committed bonded job's source there under `refs/dispat/sources/<jobId>` and announces it as `dispat-source:<url>` when the job is disputed and when it appeals; jurors try every announced mirror, at most 8, and accept only the offer's commit. Images are not mirrored. See [Mine bonded jobs](../marketplace/miners.md#challenges-and-appeals). |
| `miner.economics.maximumBondedReward` | Any | A positive amount | Refuse bonded jobs with a larger reward. |
| `miner.economics.maximumStakeMultiple` | Any | 3 to 19 | Refuse bonded jobs that lock more times the miner's share. |
| `miner.economics.clientExposureMultiple` | `32` | At least 1 | Refuse a bonded job when the client's bonded jobs taken within 40 days, with this one, hold more rewards than the juror pool's dependable bond divided by this; the miner journals them. See [Mine bonded jobs](../marketplace/miners.md#limit-what-one-client-can-cost-you). |

A `bonded` block without `openMarket: true` is refused. See [Post bonded jobs](../marketplace/clients.md) and
[Mine bonded jobs](../marketplace/miners.md).

## Estimate a Sonic job

```sh
dispat marketplace estimate "100 S" 2
```

Without a match count the estimate uses the configured `requiredMatches`, or one, which is what a project
without a `verification` block runs. For a successful 100 S job a marketplace built from this repository's
contract source credits 35 S to its treasury. The repository publishes no deployed marketplace address:
the address you configure decides which treasury receives the commission. The remaining 65 S goes
to the matching miners in order of their first valid commitments. A release build that carries dispat's treasury
wallet warns once, and goes on, when the configured marketplace pays another treasury; see
[Verify before you stake](../marketplace/parameters.md#verify-before-you-stake).

| Matches | First | Second | Third |
| --- | ---: | ---: | ---: |
| 1 | 65 S | | |
| 2 | 35.75 S | 29.25 S | |
| 3 | 26 S | 22.75 S | 16.25 S |

The first matching miner receives any remainder. Transaction inclusion latency affects commitment order.
Estimates exclude gas and assume a matching result. The contract carries sub-wei commission fractions
between partitions of one task, so a partition can pay its miners 1 wei less than the estimate. A rejected result earns nothing. The miner checks
its lowest possible matching payout against its limits after allowing for gas.

The estimate needs no project, so it also runs outside a repository. Inside one, the amount defaults to
`rewards.perTask`. In a project with `openMarket: true` it reports the trust mode `bonded open market` and, for two or
three matches, each rank's stake lock and the charge that rank pays when it alone stays silent.

Configure the root project's `execution.decentralized.sonic` and the miner's `miner.sonic` with the same
`chainId`, `marketplace` contract address and `rpcEnv` variable name, written flat or as
[named networks](#choose-the-sonic-network). Use separate local `signerEnv` keys. For paid jobs specify `rewards.perTask`, `maximumPerRun`, `maximumGasPerRun` and
`maximumCommission: "35%"` under the project's rewards. The first node reads the commission the configured
escrow charges and refuses a marketplace above `maximumCommission`. `maximumPerRun` counts gross deposits of
one invocation; a refunded job does not return budget to that run. The miner needs
`economics.maximumGasPerAttempt`. Review the contract address, spending limits and signer before
enabling the marketplace. The standard Go build includes the Sonic client.

The rest of this section describes pinned jobs. Set `verification: {mode: quorum, requiredMatches: 2,
maximumMiners: 3}` in the root decentralized policy to ask for a third result on disagreement. Signed results stay encrypted while miners commit.
Before payment a miner sends the first node only the digest of its result; the first node compares digests
and settles as soon as the contract allows: a matching quorum has revealed and every other confirmed miner
has revealed or let its one-minute disclosure window pass. Payment does not wait for the first node: a paid
miner settles a disclosed quorum itself, and expiry pays it too. The first node settles first. A miner waits 30
seconds after it first finds the quorum ready to settle, and 15 more seconds for each matching miner that committed
before it, and settles only if the job is still unpaid. A miner that cannot read its place waits as long as the
last one, 60 seconds. Within 20 seconds of the job's expiry every miner settles at once. Each side reads the job
just before it sends, so normally the job gets one settlement transaction. When two land in one block, the second
reverts, and the side that sent it finds the job paid with its digest and counts that as success. A miner that
settles because the first node did not logs it at info. Each paid miner then releases its encrypted
artifacts, and the first node installs the first delivery whose artifacts hash to the paid digest. A paid
miner that delivers nothing or a different result within ten minutes is disputed on chain: it loses two
points, and the client's dispute count rises. A miner refuses a client whose disputes exceed 10% of its paid
tasks. A
silent miner delays payment by at most that minute and alone loses points. A miner reveals as soon as
the contract allows it, without waiting for the first node, and journals its salt and its sealed outcome
before committing, so a restarted miner still reveals, and its duty loop, which runs when `miner.sonic` and
`miner.economics` are set, settles the job by the same rule, counting from its first check after the restart,
and delivers the outcome once the contract has paid its digest. It never settles a quorum its own reveal is not
part of, and logs that once at info when it lasts past a minute. A confirmed miner that
publishes no outcome before its deadline is timed out and replaced while admission is still open.

The animation below shows a pinned job of 100 S whose first two miners disagree, so the first node admits a third.

<DemoScene name="pinned" />

A failing command reported on time keeps the miner's slot until the first node checks the signed outcome
against the reported evidence and excuses it: then it earns nothing and costs nothing. A report the first
node does not excuse costs the same two points as a missed deadline. After a failure, an unclaimed offer
or any other error, the first node cancels the job and refunds its deposit to escrow credit when no miner
holds a slot; otherwise the deposit waits for the job to expire. The next run with the same signer expires
and refunds the jobs an earlier run left funded once their deadline has passed. Use
`dispat marketplace withdraw` to transfer the project signer's credit.

A Sonic task timeout is at most one day and the job's expiry at most seven days ahead; the contract refuses
longer jobs, and the first node refuses them before signing. The first node sets the expiry to the rounds
of timeout plus admission time and five more minutes. A miner stops its command 30 seconds before its
on-chain commit deadline to leave time for the commit transaction, so use a timeout of more than 30
seconds.

Miner and client scores on Sonic start at zero. The default minimum miner score is one. A pool with
`minReputation: 0` admits newcomers to every job of that pool, paid ones included. A settled task earns one
point per whole S of its reward, at most three, with at most five points a day from the same counterparty;
unpaid work and jobs under 1 S earn nothing. Confirmed missed deadlines, unexcused failure reports,
commitments not revealed in their window, results outvoted by the quorum and disputes cost two points.
Points therefore cost the commission on real payments: a self-dealing operator pays about 35 S to reach 100.
The first node admits proposals in order of the miners' on-chain scores, and records a disagreement on chain
before it admits a third miner; a disagreement the reveals refute costs the project two points. Wallets do
not prove distinct owners: an operator with several funded wallets can still fill a quorum.

By default a miner also requires the client's score to reach a tier that depends on the task's whole
reward: 1 below 10 S, 10 from 10 S, 30 from 100 S and 60 from 1000 S. Change the thresholds with
`economics.standardRewardFrom`, `mediumRewardFrom` and `highRewardFrom`. The tier follows the reward the
client declares for the task, so a project can avoid it by splitting work into smaller tasks. The tiers do not apply
to a project the miner names by its URL and `projectKey`, nor to bonded jobs, where stake and the jury answer for each
side. A miner’s explicit `economics.minimumProjectReputation` replaces the tiers: the miner then requires that score
from every client, named projects and bonded jobs included, and it applies even to unpaid Sonic work. `0` serves a new
project that has no paid history yet. Git-only projects have no public score. Use a separate miner configuration
with an explicit repository and no positive client floor to accept that work. Higher scores require distinct
counterparties. Reputation does not establish that a task is safe. Keep the isolation controls in place for every
price tier.

A miner's sealed artifacts carry at most 128 KiB of console output, 8 MiB of declared output files and 1,024 files;
see [Limits on a miner's sealed artifacts](./runtime.md#limits-on-a-miners-sealed-artifacts). Longer console output is cut with a
marker, which does not change which results match. The limits are fixed: the first node must accept exactly
what a miner sends.

## Choose the Sonic network

A `sonic` block, at `execution.decentralized.sonic` for the project and at `miner.sonic` for a miner, states one
network in the flat form or several by name. The flat form is one network:

```yaml
sonic:
  chainId: 146
  rpcEnv: SONIC_RPC
  signerEnv: SONIC_KEY
  marketplace: "<marketplace address>"
```

The named form lists the networks under `networks` and names the one every command uses under `network`:

```yaml
sonic:
  network: mainnet
  networks:
    mainnet:
      chainId: 146
      rpcEnv: SONIC_RPC
      signerEnv: SONIC_KEY
      marketplace: "<mainnet marketplace address>"
    testnet:
      chainId: 14601
      rpcEnv: SONIC_TESTNET_RPC
      signerEnv: SONIC_TESTNET_KEY
      marketplace: "<testnet marketplace address>"
```

`--network <name>` on `dispat run`, `dispat release`, `dispat miner` and `dispat marketplace` uses another entry for
that invocation. dispat has no built-in networks or chain IDs: the configuration states every value. The values above
are examples: Sonic's mainnet has chain ID 146 and the RPC endpoint `https://rpc.soniclabs.com`, its testnet chain ID
14601 and `https://rpc.testnet.soniclabs.com`, at the time of writing. Check them in Sonic's documentation.

The selected entry alone supplies the chain ID, the marketplace, the RPC endpoint and the signer. A command on the
testnet above reads `SONIC_TESTNET_RPC` and `SONIC_TESTNET_KEY` and nothing else, and refuses to sign anything until
the endpoint answers for chain 14601. The names are local labels: they enter nothing that is signed, hashed or sent,
so a named entry runs exactly as the same values written flat.

Configuration loading checks every entry as it checks a flat block, and refuses:

| What is written | Message |
| --- | --- |
| A flat key beside `networks` | `sonic: chainId, rpcEnv, signerEnv and marketplace cannot be combined with networks; state them in each networks entry` |
| `network` without `networks` | `sonic.network "mainnet" needs sonic.networks to name it` |
| `networks` without `network` | `sonic.networks needs sonic.network to name the entry used without --network` |
| A name other than words of lowercase letters and digits joined by single hyphens, such as `Main`, `-`, `a-` or `a--b` | `sonic.networks name "Main" must be lowercase letters and digits, in words joined by single hyphens` |
| A `network` that names no entry | `sonic.network "testnet" is not an entry of sonic.networks (configured: mainnet)` |
| Two entries with one `chainId` and `marketplace` | `sonic.networks "a" and "b" name the same chainId and marketplace` |
| Two entries with one `chainId` and `signerEnv` | `sonic.networks "a" and "b" name the same chainId and signerEnv; a key signs for one marketplace per chain` |
| `execution.decentralized.sonic` and `miner.sonic`, as the invocation resolves them, with one `chainId` and signer (`miner.signerEnv` where set) and different marketplaces | `execution.decentralized.sonic and miner.sonic name the same chainId and signerEnv with different marketplaces; a key signs for one marketplace per chain` |
| An invalid entry | the flat block's message after `sonic.networks["testnet"]: ` |
| `miner.signerEnv` beside a miner's `networks` | `miner: signerEnv cannot be combined with sonic.networks; state signerEnv in each sonic.networks entry, the key that entry signs with` |

A signer's journal holds the jobs of one marketplace per chain (see below), so two entries on one chain need two
keys. One key on two chains, such as a testnet and a mainnet, is allowed.

`--network` applies to every named `sonic` block of the file, so a file whose project and miner blocks both name
networks needs the entry in both. It is refused where it cannot select anything:

| Invocation | Message |
| --- | --- |
| A name no entry has | `--network "devnet" is not an entry of miner.sonic.networks (configured: mainnet, testnet)` |
| The command's block is flat or absent | `--network "testnet": no named networks are configured in miner.sonic` |
| An empty name | `--network needs the name of a sonic.networks entry` |

`dispat miner` reads `miner.sonic`; `dispat marketplace`, `dispat run` and `dispat release` read
`execution.decentralized.sonic`, so a project without the marketplace refuses the flag too. Other commands refuse it
as a flag they do not take.

Each `dispat miner` and `dispat marketplace` command, and a run or release that can open marketplace jobs, logs once
at info `Sonic network` with the block, the network's name, `chainId` and `marketplace`. When `--network` replaces the
configured network it warns `--network overrides the configured sonic.network`. Neither the RPC endpoint nor the
signer is logged.

The Sonic journal keeps each chain's records apart by chain ID, and each marketplace's juror duty state and miner
exposure ledger apart by its address. A signer's per-job records on one chain belong to one marketplace. While that
marketplace still has job records or unfinished jury cases in the journal, another marketplace on the same chain with
the same signer is refused with one line such as `the Sonic journal <folder> holds 2 job records (<file>, <file>) and
0 unfinished jury cases of marketplace <address> for signer <wallet> on chain 14601, and this command uses marketplace
<address>: let them finish or time out with that marketplace, or sign with another key`. The line names up to three
of the record files. `dispat miner`, `dispat marketplace duty`, and a run or release that opens marketplace jobs check
the journal when they start, so the refusal ends the command with a non-zero exit status before anything is signed;
the check only reads, so a run whose tasks all stay local leaves the journal as it found it. Only job records
(`.opened`, `.reveal`, `.bonded`, `.vote`) hold the journal; the temporary file of a write that a killed process left
behind does not.

Only a write binds the journal or moves the binding: a record, a duty state or an exposure ledger is written under a
lock file per chain and signer, `<chainId>-<signer>.lock` in the journal folder, after the binding is read again, so
two processes, or a long-running miner and a command started later, never write records of two marketplaces into one
journal. A write that cannot open or take the lock writes nothing and fails with `the Sonic journal lock <path> was
not taken: <cause>`. A listing or a state read creates no folder, lock file or binding and leaves the binding where it
is: it reads this marketplace's own records, duty state and exposure ledger, or is refused while another marketplace
holds the journal. It takes the lock where the lock file exists, and reads without it only where that file cannot be
opened in a journal folder that refuses every write. The lock is held only while the files are read or written,
never while a transaction waits.

When the contracts are redeployed on the same chain, the new marketplace starts with a fresh duty cursor and exposure
ledger once the old one's open jobs and cases have finished or timed out; going back to the old marketplace finds its
own duty state and exposure ledger as they were. A duty state or exposure ledger written by an earlier build belongs
to the marketplace the journal is bound to or, where there is no binding yet, to the first marketplace that writes;
a read before that write already sees it. A journal written before this release has no binding: the first marketplace
that writes to it adopts it, its per-job records included. When you upgrade, let each signer's open jobs finish with
their marketplace before you point that signer at another marketplace on the same chain. While such a journal holds
job records, the start-up check passes and logs one warning with the chain ID and the signer: `the Sonic journal
<dir> holds <N> job records written before it was bound to a marketplace; the first marketplace that writes to it
takes them: finish those jobs with their marketplace first`.

The pool check and the turnout count read the juror pool's and the jury's events from the marketplace's creation
block on, and keep their place in the journal after every 256 blocks, so a read cut short by a deadline, a rate limit
or a restart resumes where it stopped. They read up to the chain's head but keep their place only up to 64 blocks
behind it, so the events of the latest blocks are read again on every check: an event an endpoint served late, or a
block the chain replaced, is never skipped for good. They find the creation block by reading the marketplace's code
at past blocks. An endpoint that does not serve past state leaves it unknown: the first read then starts at block 0,
logs the warning `The Sonic endpoint does not serve the marketplace's code at past blocks, so its creation block is
unknown`, and moves up to the creation block as soon as an endpoint answers.

### Timing for the selected deployment

`execution.timeouts.admission` bounds the first node's wait for miners. `execution.timeouts.task` supplies the
default timeout for an assigned task. A named project script can set `mining.scripts.<name>.timeout`. For bonded jobs,
`execution.decentralized.bonded.challengeWindow` sets the challenge window within the marketplace's supported
range. The default is one hour. The normal Sonic profile limits execution to one day and job lifetime to seven days.

The selected profile supplies the client intervals. The released Sonic defaults are two seconds between job
checks, thirty seconds for duty and final bonded settlement, and one second between transaction receipt checks.
Incremental juror pool and turnout scans reread the most recent 64 blocks before advancing their saved position.
A fresh legacy jury-duty scan looks back 4,096 blocks, stopping at genesis, and later scans resume at the
saved position. The search for case input announcements looks back from the first round's draw block, even on appeal.
For an active job or jury round, dispat uses the assignment and round deadlines read from the marketplace.

Existing `sonic` configurations keep these defaults. The backend-neutral `chain` spelling with `backend: sonic`
selects the same settings. Both spellings take the network and connection keys shown here, and a configuration
uses one spelling for each role. The internal address book supplies confirmation, seed and polling parameters
when a verified profile is configured by the backend. The YAML connection settings do not override those values.

## Inspect failures

- If no miner picks up an offer, compare the exact repository URLs, pinned public keys, platform,
  image digest, time limit and unpaid-work policy. Check artifacts repository write access on the miner.
- If replicas disagree, inspect the prepared source, image, target architecture and declared outputs.
  Logs can differ without changing the artifact digest.
- Use `dispat miner status`, `dispat miner reputation`, `dispat miner earnings` and
  `dispat marketplace jobs` to inspect Sonic state. A withdrawal is a signed financial transaction.
- A Sonic read or transaction the node refused ends with the node's answer, such as the contract's revert reason,
  for example `Sonic transaction rejected during estimation. Check funding and contract state: ` followed by it. A
  failure to reach the endpoint is reported without its text, which can carry the endpoint's address and
  credentials. A transaction the endpoint gave no answer for while it was prepared ends with `Sonic transaction not
  signed: the endpoint gave no answer while it was prepared`; nothing was signed.
- For a bonded job, `dispat marketplace case status <jobId>` or `dispat miner case status <jobId>` shows the job, its
  challenge window, its case and the step that is due. See [the miner command](../cli/miner.md) and
  [the marketplace command](../cli/marketplace.md).
- Preserve the transaction journal and signed refs after an interrupted submission. The client settles a
  journaled transaction by itself, as [Recover a stuck transaction](#recover-a-stuck-transaction) describes.
  Financial expiry cannot establish that a process has stopped. Confirm container cleanup before reusing its
  capacity.

To credit unused escrow after cancellation or expiry, use `dispat marketplace refund <jobId>` with
the sponsor's credentials. Review the network, account and gas allowance first. The command can submit
a transaction. `dispat marketplace fund <jobId> "10 S"` likewise spends funds. Standard builds on
Linux and macOS support signing. Windows builds support reads, and TinyGo builds omit Sonic access.
A TinyGo build also refuses to serve as a miner or to install a job's artifacts: TinyGo's `os` has
no `Root` to keep the storage scan and the artifact writes inside the workspace.

### Recover a stuck transaction

Before broadcasting, the client stores the signed transaction in `<chainId>-<signer>.pending` in the journal
folder. A later operation using the same signer and journal checks the signer's on-chain nonce, then looks for
receipts and, if needed, looks up the signed transactions by hash. Earlier signed candidates at the same nonce
are kept beside the pending file as `.pending.replaced-<hash>`.

- **A receipt is available.** The client returns the matching transaction hash and reports a revert if the
  receipt shows failure. It may keep a successful transaction from an earlier operation in a separate settled
  record. A matching request can consume that record and return the earlier hash without submitting again.
  The record can expire after 24 hours, be evicted when the journal fills, or be removed when the client sees a
  later successful transaction on the same job. A stake deposit has no job ID, so a matching deposit within the
  retention period can return the earlier hash. Check that hash and the stake balance before sending funds again.
- **A receipt identifies which candidate used the nonce.** The client clears losing candidates from the pending
  journal and logs the mined hash alongside the dropped hashes. If the mined candidate was for another
  operation, the client reports that this operation's losing transaction cannot be mined at that nonce.
- **The endpoint reports a higher nonce and cannot find any of the candidates.** The client removes the pending
  journal and warns that the nonce was used. A matching request receives `Sonic transaction dropped during
  recovery` without submitting a new transaction. The error says the endpoint could not verify whether the earlier
  transaction took effect. An endpoint that prunes transaction history can give this answer after the operation
  succeeded. Check the transaction history and current contract state before asking for the operation again.
- **The endpoint cannot find the current candidate and reports the nonce still available.** Retrying the
  current operation can resend the same signed bytes. A different operation can be signed at the same nonce.
  Only one of the candidates can execute on the canonical chain at that nonce, and an earlier candidate can
  still win. A miner keeps both earlier and newer reveal records and uses the one that matches the
  commitment on chain.
- **The client detects that the candidate's fee is too low.** It can replace the candidate at the same nonce
  and logs both hashes. A legacy replacement raises the gas price. A dynamic-fee replacement raises both the
  total fee cap and the priority fee cap. The bump must be at least one tenth. It uses the original
  transaction's budget even when another job triggers recovery, and must fit both the original and the current
  gas limits. For older journals without the companion record, the client uses a unique matching reservation
  and the current gas limit. If the original transaction had no budget, the client warns with the original
  hash and can still bump within the transaction gas limit without charging a budget. A low priority fee can
  keep a transaction waiting even when its total fee cap is high. The replacement can still wait for
  inclusion if fees change.

Each budget scope reserves the highest gas ceiling and the highest payment value it authorized at the pending
nonce. A cheaper replacement keeps those reservations because an earlier transaction can still be mined.

If the command reports `Sonic transaction <hash> is unresolved` or names a different pending transaction, keep
the whole signer journal directory, including hidden `.spending-<pending filename>.<transaction hash>`
companions and `<pending filename>.<scope hash>.budget` files. Record the hashes, check the signer's nonce and each receipt
through a trusted endpoint that retains transaction history, and check the operation's effect on the account
or job. An unresolved hash can mean the endpoint could not answer or the transaction is still waiting. Once the
endpoint responds reliably, retry the same operation with the same journal if it still needs reconciliation.
If recovery reports that the replacement cannot fit within the gas limits, the existing signed candidates
remain eligible. Check the fee and budget before retrying.

If the client reports an invalid journal, stop all processes using that signer and preserve the whole directory
before investigating the signer, chain ID, and nonce. Removing only the pending file can cause the client to
discard its replaced files on the next operation.

The client accepts a matching receipt when it sees one. Receipt monitoring ends when the client resolves the
operation and clears the pending journal. A chain reorganization can remove that receipt or change which
same-nonce candidate executes. Verify canonical state before repeating an operation that moves funds.
Use one machine and one journal per signer. Separate journals track nonce selection, requests, and spending
independently.
