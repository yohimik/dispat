import DistributionModesStatus from '../_distribution-modes-status.mdx';

# `execution`

Use `execution` to configure a node for distributed releases: its identity, task capacity, and worker links.
For setup and a walkthrough, start with [distributed execution](../distributed-execution.md). This page
is the option reference.

```yaml
execution:
  concurrency: 2
  maxAttempts: 1
  retryAfterUncertainAttempt: false
  overlapPublications: false
  name: orchestrator
  endpoint: git@github.com:acme/project.git
  secretEnv: DISPAT_EXECUTION_SECRET
  choreographers:
    - name: build-a
    - name: build-b
      lateJoin: true
      identityPublicKey: <base64url-ed25519-public-key>
  timeouts:
    preflight: 60s
    admission: 10m
    task: 1h
    cancel: 60s
    decision: 10m
  transfer:
    maxFiles: 20000
    maxBytes: 2GiB
    maxManifestBytes: 8MiB
    maxPackBytes: 4GiB
    timeout: 30m
```

With the key absent, or with `choreographers` absent or empty, a release plans and executes on one
machine.

Distributed nodes currently require Linux or macOS for the persistent shared node-slot authority. Windows
distributed execution is refused before task effects. Local execution without worker links and without
explicit shared node capacity remains available.

`--distribution-mode=compilation` is the default for `release`, `run` and `status`. It compiles one task
descriptor per executable logical task before work starts. With `interpretation`, each admitted node independently
derives the same plan and graph from the pinned input, verifies their digests, then proposes locally ready work.
In a graph with no first-node-only task, such as any sweep, each node also derives every task's source state from
the pinned snapshots, and the first node refuses a claim whose derived inputs differ (`E227`). Every node must run a
dispat that implements coordination protocol 5. See
[input identity in interpretation](../distributed-execution.md#input-identity-in-interpretation). The first node validates each exact proposal and alone advances canonical task, ledger and release refs. A worker
must confirm its own signed pending branch before command effects. In `hybrid`, nodes pick up compiled nonpush
commands, while the first node evaluates native preparation, publication and recording policy after their exact
prerequisites settle. The signed graph binds each task’s segment and pinned operation policy. Dependencies can
cross between the segments in either direction; there is no global phase barrier. The mode is an invocation
choice; there is no static node role field.
When remote workers participate, `release` and `run` require `--return-endpoint=https://host:port`.
`--return-listen=host:port` can set a different local bind address. Status accepts the mode but starts no listener.

<DistributionModesStatus />

## Root only, and read from the entry configuration alone

Each machine reads `execution` from its startup configuration. Two rules keep that authority local:

**It exists in the root file only.** A space, a package, a package's own folder file and a space configuration file
reject it as an unknown key. A checkout that travels to another machine must not be able to replace that machine's
execution authority.

**It is read from the configuration the run was started with.** An imported configuration and a linked peer may
carry an `execution` object of their own, because any peer may be another run's entry, and it is never consulted.
dispat writes one debug line per repository whose own object it ignored. On a worker node, the configuration inside
a transported checkout is never read for authority either.

## Keys

| Key           | Type                        | Default           | Description                                                                                          |
|---------------|-----------------------------|-------------------|------------------------------------------------------------------------------------------------------|
| `concurrency` | int                         | `1`               | How many claimed command tasks this node runs at once, across runs. Must be at least 1.              |
| `maxAttempts` | int | `1` | Maximum accepted pickups per delegated logical task in every mode, counting the first, from 1 through 64. |
| `retryAfterUncertainAttempt` | boolean | `false` | Assert that delegated commands can safely repeat after an attempt whose external effects are uncertain. |
| `overlapPublications` | boolean | `false` | Let the publication commands of one repository run at once on the orchestrator, while hooks and records stay serial. |
| `name`        | string                      | none              | This node's identity when it serves tasks. Required by `dispat choreographer`.                               |
| `endpoint`    | string                      | the release remote | The repository this node reads work from and writes its own pickup branches to when it serves tasks. Without it, `dispat choreographer` uses the release remote of the checkout it runs in. |
| `secretEnv`   | string                      | none              | The name of the environment variable holding the shared signing secret. Required with `choreographers`, and required by `dispat choreographer`. |
| `identityKeyEnv` | string | none | On a late worker, names the environment variable holding its base64url Ed25519 private seed. |
| `choreographers` | array of `{name, endpoint, lateJoin, identityPublicKey}` | empty | Preauthorized peer nodes. `lateJoin: true` requires a pinned independent public key and permits admission after tasks start. |
| `timeouts`    | object                      | see below         | The bounded waits of a distributed run, in seconds.                                                   |
| `transfer`    | object                      | see below         | What one task's declared build artifacts may weigh, and how long moving them may take.                  |
| `decentralized` | object | none | Placement of eligible tasks on miners. It cannot be combined with `choreographers`; see [miners and Sonic](./mining.md). |

### `concurrency`

The number of claimed command tasks this node runs at once, counted across every run that reaches it. It is this
node's capacity and not the run's budget: the root [`concurrency`](./README.md#top-level-options) budget bounds how
many builds and publishes the run has in flight across every machine, and it is never multiplied by the number of
workers.

On an orchestrator, this also limits the local node in the task pool. Stages pinned with `runOnly: orchestrator` wait
for that capacity. The orchestrator's own sign, version and lock-file stages, and each publication with its
`beforePublish` hook, also take one of these slots while they run. With the default of `1`, a long `beforePublish` hook
holds back the version stages of other packages until it ends; with `2` they run beside it. The value must be at
least `1`; here, `0` does not mean the number of CPUs.

### `retryAfterUncertainAttempt`

This is an explicit assertion by the first node that every delegated command in the run is safe to execute again
after an earlier pickup whose external effects are uncertain. The default is `false`. In every mode,
`maxAttempts` independently bounds sequential pickups after a settled failed Result; a value greater than one
does not imply this safety assertion. When enabled, the signed
bootstrap and logical task graph bind the choice; an admitted worker cannot change it. After uncertain contact
loss, a task can move to another authorized worker only after the first node has signed its Cancel, waited the
bounded reply grace and recorded contact loss. The old physical pickup remains charged until its exact signed
finality. A late old result cannot
replace the first verified winner. Do not enable this for a publish or build script that can make an unverified,
non-idempotent external change.

### `overlapPublications`

With `overlapPublications: true`, a distributed release of one repository may run the publish commands of several
packages at the same time on the orchestrator. Without it, each package's publication, from its `beforePublish` hook
to its release record, finishes before the next package's starts.

```yaml
execution:
  concurrency: 4
  overlapPublications: true
  secretEnv: DISPAT_EXECUTION_SECRET
  choreographers:
    - name: build-a
```

What still runs one at a time within the repository:

- installing a package's admitted build artifacts before its publication;
- the space login, `beforePublish` and `postPublish` hooks;
- each release record: the receipt or tag, the changelog file, the GitHub release.

None of these runs while any publish command of the repository runs. Each publish command starts only after its own
check that the run still holds the release lock and that its build inputs are unchanged. While a record or a check
after a command waits to run, no further package starts its publication; a package that has already passed its own
check still starts its command.

How many commands run at once is bounded by the publish budget, the second value of the root
[`concurrency`](./README.md#top-level-options), and by this node's own `concurrency`. With the default node
capacity of `1` nothing overlaps. Each package keeps its publish slot until its release record is written, so with
a publish budget of 2 a third package starts only after an earlier package's command and record have both ended.
A package whose publication first installs artifacts (it declares `buildArtifacts`)
or runs a `beforePublish` hook holds the repository alone until its check is done, so it starts only while no
publish command runs. Two such packages never publish at once, and a repository in which every package has artifacts
or a hook gains nothing from the setting. Only packages with neither overlap one another.

When it is on, a publish command must write only inside its own package folder and its temporary space. dispat cannot
enforce that. After a command that ran beside others, and once every command that ran beside it has ended, dispat
checks again that the files the package was built from, its changelogs and other record files included, are unchanged,
so a change made after this package's command ended is found too. In the folder of a package whose command overlapped
it, what that command wrote while it ran is that command's own. Any other change is `E234`: the package is published
and recorded, and the run fails. A later publication built from the changed file is withheld. A change one command
makes inside another overlapping package's folder, from that package's check before its command to the end of its
command, cannot be told apart from that package's own and is not detected once that command has started; made before
the command starts, it can end up in what that command publishes. A publish that ends without running its command,
because it failed or was stopped after its check, has no such allowance: any change in its folder is reported, apart
from the restoration of that folder. What a command does inside its own folder while it runs, such as a tarball a pack
step writes and removes, disturbs no other package's check. If dispat cannot read the folder once the command has
ended, it compares that folder strictly from then on, the command's own changes included. The version edit that
`autoVersion` or `autoSign` makes in the folder of a member of the same version group, and the restoration of a failed
or skipped package's folder, state what they write before they write it, so the check takes their writes for theirs
and reports nothing. A file that a hook or script of that version stage writes there states nothing, and the check
reports it as `E234`.

If the run finds its [release lock](../reference/releasing/release-lock.md) gone while publish commands run, it
starts no new publication and reports `E336`. A command that has already ended is still recorded. When the run stops,
a command still running stops with it, as a lone publish command does with the setting off. Its outcome is unknown,
so it is reported with `E228` and not recorded. The lock is gone and cannot hold other runs back from that version:
check the destination for every version reported with `E228` before you release again, from any machine. See
[lock checks during the run](../distributed-execution.md#lock-checks-during-the-run).

It is off by default because it changes what a publish command may assume: with it off, no other publish command of
the repository runs beside it. Turn it on only when every publish command of the repository, including the ones a
tool runs for you, keeps to its own package folder.

The key is read on the orchestrator. A choreographer takes the orchestrator's value from the signed run, and an
older dispat that does not know the key refuses the run before any effect. It has no effect on a release without
choreographers, which runs its publications without a lane, or on a fleet, whose repositories keep each package's
publication and records together.

### `maxAttempts`

In every distribution mode, this is the total number of accepted physical pickups allowed for one delegated logical task.
Omission means one, including the initial pickup; `2` permits at most one successor. The value must be from 1
through 64. A settled failed Result, after its required package hooks have settled, can lead to a sequential
successor while attempts remain. A timeout or lost contact also needs `retryAfterUncertainAttempt: true` and
signed Cancel and reply-grace evidence. Neither setting repeats first-node publication or other native effects.
The resolved count is signed into the run bootstrap and task graph. Replaying the same exact proposal keeps its
pickup identity and consumes no new attempt. A new accepted pickup has a new persisted identity.

### `name`

This node's identity when it serves tasks, written from letters, digits, dots, underscores and hyphens, with no two
dots in a row. The name is written into the coordination branches addressed to the node, so a name git would refuse
in a ref is refused when the file loads.

A worker's `name` has to be the `name` of the orchestrator's link to it. It names an execution endpoint and never a
repository peer: a node name and a repository identity are separate vocabularies and are free to differ.

### `endpoint`

This is the credential-free Git URL of the repository holding the run's coordination refs and pinned Git inputs.
Only the orchestrator advances canonical coordination and release refs. A worker reads exact inputs, creates its
own pending/output/failed branches and returns claims and results through the authenticated non-Git channel.
By default, the coordination repository is the repository
being released; a worker link can name a separate one. dispat accepts an
`https`, `ssh`, or `file` URL, an absolute path, and the scp-like `[user@]host:path` form.

It refuses `http` and `git`, which authenticate nobody; a query or a fragment, which a mailbox address has no use
for; a leading `-`, which git reads as an option; the `transport::address` form, which names a helper program to
run; and user information, except a bare ssh account such as `git@host`, because the configuration file is
committed. A refused endpoint is redacted in the message.

An absolute path to a bare repository on the same machine is read and written in place, without the
`receive-pack` and `upload-pack` processes `git push`, `git fetch` and `git ls-remote` start for a path. The leases,
the atomic batches and the outcomes are the ones a push reports. Put the repository on a local file system of the
machine every node of the run runs on, and name it by the same path on every node: nodes in containers mount it at the
same path in each. The reads in place rely on file times, sizes and identities that a network file system client may
cache, so for a mailbox on NFS, SMB or a cluster file system use a `file://`, `ssh` or `https` endpoint instead.

- **Listings.** An exact listing reads the repository's ref files and `packed-refs` without starting a process, in
  git's order: the loose ref files first, then `packed-refs` for the refs not found loose. Each ref is read as it
  stood at one moment during the listing, as `git for-each-ref` reads it; the listing is not one snapshot of all refs.
  A `packed-refs` file changed less than two seconds before its last parse is parsed again, and a lost lease is only
  reported after a fresh parse. A repository that keeps its refs in a reftable or shares them through a `commondir`
  file, a ref that is a symbolic ref, a symbolic link or a file that holds no plain object id, a ref name with a
  character outside ASCII, and a `packed-refs` file over 32 MiB are read with `git for-each-ref` instead. A pattern
  listing reads the same files. A pattern with a `*` whose matches include a tag object is listed by `git for-each-ref`,
  which peels it.
- **Writes.** A write copies into the repository every object the new branch tips reach that the refs it read do not, as
  loose objects, checks each against its name, and moves the refs in one `git update-ref` transaction. An object the
  repository already holds loose is read back whole and has its time renewed, as git renews an object it is asked to
  write again, so a pruning that expires objects by age keeps it. A loose file that does not hold its object, such as
  the empty file a power loss can leave, and an object held only in a pack send the write to `git push`. A ref value
  counts as a reason to leave objects out only when the repository holds that commit and can read it. The transaction
  also verifies every other ref the copy stopped at; when one of them moved, nothing moves and the write goes to
  `git push`. A commit this process copied in the last hour, with all it reaches, also counts as held while this side
  holds it and the repository still holds it as the loose file the copy wrote, as git prunes no unreferenced loose
  object younger than `gc.pruneExpire`. A collection can drop unreferenced objects from a pack at once, as
  `git repack -ad` does. So when the repository's packs differ from those of the last copy, a pack gone or a pack
  added, or the modification time of its pack folder differs, these commits no longer count, and a debug line says
  so. Two cases stay outside this: a collection that drops objects while a copy is running, and two collections
  between two copies, one that packs history and one that drops that pack, when the repository's packs are the same
  before and after them (none, or a pack a ref kept that comes back under the same name) and the pack folder's time,
  as this process reads it, has not moved. When the repository states `gc.pruneExpire`, or borrows objects from another
  repository through `objects/info/alternates` or through `GIT_ALTERNATE_OBJECT_DIRECTORIES` in the environment its git
  processes receive, only the refs count. A message this process just wrote (a ledger transaction's records, among the
  last 1024 objects and 4 MiB it wrote) is copied from the bytes it wrote rather than read back from its store, while
  the object's loose file is still there with the size it was written with: an object the store lost, or whose file was
  cut short, is read from the store as `git push` reads it, found missing or corrupt, and the write fails. One
  difference from `git push` remains: a loose file damaged without changing its size is not read, so the copy succeeds
  where `git push` would refuse; every object copied still has to hash to its own name.
- **Fetches.** A fetch copies the same way into the checkout, then sets the transport refs in one transaction that
  states the value each was read at and verifies every other ref the copy stopped at. When one of them moved, the
  fetch goes to `git fetch`. A node's own cache is the exception for a loose file that does not hold its object: the
  fetch writes the object again under its name, also when another object of the copy sends the fetch to `git fetch`.
  When a `git fetch` into a node's cache fails over such a file, the file is removed and the fetch is run again while
  each run names one, keeping its pack and with `--refetch` from git 2.36 on; an object it removed that is still
  missing then fails the fetch (see [dispat choreographer](../cli/choreographer.md)).

An operation goes through `git push`, `git fetch` or `git ls-remote` instead in these cases, and a debug line says why,
with the operation and the reason, the first time for each operation and reason. Later operations for the same reason
log it at trace. A warning says it the first time a process meets the reason for that mailbox when the reason is a hook
or a `core.hooksPath` only git can expand; a `receive.*`, `transfer.*`, `uploadpack.hideRefs`, `fetch.fsckObjects`,
`protocol.allow`, `protocol.file.allow`, `url.<base>.insteadOf` or `url.<base>.pushInsteadOf` setting; a store setting
such as the `core.sharedRepository` that `git init --shared` writes, or `GIT_CONFIG`; an unpack limit stated low enough
that git keeps every transfer as a pack; `GIT_ALLOW_PROTOCOL`; linked worktrees; a shallow mailbox; or a mailbox found
to belong to another user after it was opened. What is found when the path is first opened, such as a repository that is
not bare or belongs to another user, or `GIT_NAMESPACE` set when the process starts, is a warning too, given by the line
below that says how the mailbox is reached. Every other reason gets the debug line only: a copy over the limits or of
objects it leaves to git, a git version outside the ranges below, and a shallow checkout. A git newer than 2.56 is also
named in a warning, once per store, as the list says.

- The repository is not bare, has a working tree or belongs to another user, or `GIT_NAMESPACE` is set.
- The checkout rewrites the path with `url.<base>.insteadOf` or `url.<base>.pushInsteadOf`, with any of the values of
  a setting stated more than once.
- `GIT_ALLOW_PROTOCOL` is set, or the checkout's configuration sets `protocol.allow` or `protocol.file.allow`: git
  then decides whether it may reach a path.
- The repository hides refs (`uploadpack.hideRefs`, `transfer.hideRefs`), or a pattern uses a glob other than `*`.
- For a write:
  - the repository has a receive hook, a `reference-transaction` hook, a `receive.*` or `transfer.*` setting that
    refuses or changes a push, a `core.hooksPath` only git can expand, linked worktrees or a shallow history. A
    transaction in place states a `verify` line for each ref it relies on, and git hands the `reference-transaction`
    hook each such line as `<old> <zero> <ref>`, which the hook cannot tell from a delete and which a push never sends;
  - the checkout has a `pre-push` hook;
  - the write is atomic and `receive.advertiseAtomic` is false;
  - a delete names the branch the repository's `HEAD` names and `receive.denyDeleteCurrent` does not allow it, or the
    repository keeps its refs in a reftable, where only git reads which branch `HEAD` names;
  - git is older than 2.30.
- For a fetch: either side is shallow, the checkout sets `fetch.fsckObjects` or `transfer.fsckObjects`, the checkout
  has a `reference-transaction` hook (in its hooks folder or its `core.hooksPath`, a global one included), for the same
  reason as a write, or the repository does not hold a requested branch.
- The objects to copy are more than 1024 or more than 8 MiB, one of them is over 16 MiB, or the copy reads more than
  32 MiB with the parents' trees it compares against. Or a configuration states an unpack limit for the receiving
  side (`receive.unpackLimit` for a write, `fetch.unpackLimit` for a fetch, else `transfer.unpackLimit`) and the
  objects are as many as that limit, which git would keep as a pack. They hold a submodule entry, a symbolic link, a
  tag, or a file mode other than `100644` or `100755`. Or the two sides hash objects differently.
- The receiving store decides how git writes objects: it sets `core.sharedRepository`, `core.compression`,
  `core.looseCompression`, `core.fsync`, `core.fsyncMethod`, `core.fsyncObjectFiles` or `core.createObject`, uses an
  extension dispat does not know, or `GIT_CONFIG` is set. git is older than 2.31 or newer than 2.56, whose default
  syncing of loose objects is not verified. A git newer than 2.56 is named in a warning, once per store, because
  every write then costs a git process.

A process says once how it reaches a mailbox named by its path. At `--log-level debug` it logs `the coordination remote
is a local repository: its refs and objects are read and written there directly`. That line is at info when an earlier
judgement gave a reason, such as for a mailbox created after the process started. When it cannot read the path in place,
it warns `the coordination remote is reached through the git transport` with the `reason`. A path git cannot open is
judged again each minute, and the same reason then gives a trace line. A judgement cut short because the operation that
asked for it ended is a debug line. At `--log-level debug`, each write in place logs `a coordination remote was written
in place` with its `refs` and `verdict`. An operation that goes through git instead logs `a coordination remote
operation goes through the git transport` with its `operation` and `reason`, at the level the paragraph before the list
gives: its warnings show at the default level, and its debug and trace lines only at theirs.
A worker logs `the mailbox is local: idle polls check for a change without a process` at debug when it starts watching
the ref files and `the mailbox is not stamped: polls keep their own rhythm` with the `reason` when it stops or cannot.
That line is a warning only when the mailbox is read in place and its branches cannot be watched: `refs/heads` is or
holds a symbolic link, or holds 1024 entries or more. For a mailbox reached through the Git transport it is a debug
line. Each of these lines comes once at its level, and at trace when the watch enters the same state again, unless the
mailbox was watched for ten minutes or more in between. A mailbox named by a URL always uses the Git transport.
A process says so once, with `the coordination remote is reached through
the git transport` and the reason `it is not an absolute path`, and of the other lines here the mailbox gets only the
last. At info, the `worker started` line names how the worker reaches its mailbox in `mailboxAccess`: `in place` or
`git transport`. To rule the in-place path out, name the mailbox by its `file://` URL in every link and node
configuration of the run.

Whether the path is a bare repository this process can open is judged once per handle. A path git cannot open yet is
judged again after a minute, and its operations use the Git transport until then, so create the mailbox before the nodes
start. Ownership, `GIT_NAMESPACE`, the checkout's address rewrites, its protocol policy and where its `pre-push` hook is
are checked at every operation. The settings behind them are read again when a configuration file changes, and at least
once a minute.

Objects copied in place stay loose until the repository's own maintenance packs them. With no unpack limit stated, git
keeps a transfer of 100 objects or more as a pack and syncs it to disk. A copy of that many objects therefore syncs
every object file it wrote or found, and their folders, before the refs move. A smaller copy is not synced, as git does
not sync loose objects by default. A write that is refused or loses its lease leaves the objects it copied as
unreferenced loose objects, which `git gc` removes once they are older than `gc.pruneExpire`, two weeks by default.
`receive-pack` drops them at once, from its quarantine. Every copied object is hashed again in process with SHA-1 or
SHA-256. git's own SHA-1 also detects the known collision attack and refuses an object built for it; the copy here does
not. A write does not run `git gc --auto` the way `receive-pack` does; once a run closed branches, dispat runs `git
maintenance run --auto` in the repository unless `receive.autogc` is false. After a fetch in place it runs the same
command in the checkout, as `git fetch` does, and warns `automatic maintenance of this checkout failed after a fetch
from a local coordination remote` with the checkout in `dir` when it fails. Each repository gets it at most once a
minute. A `file://` URL of the same repository always uses the Git transport. The two spellings are different endpoints:
every link and node of one run states the same one.

A worker that states no `endpoint` resolves the coordination repository from the checkout it is started in: the push URL of its release
remote, `commit.remote` or `origin`, which is what an orchestrator's link with no `endpoint` reaches. The resolution is
strict. `dispat choreographer` is refused with `E225` when the folder `--root` names is not a Git repository, when the remote
is not configured or pushes to more than one URL, and when its push URL breaks a rule above, a credential in it above
all; each refusal names both remedies, stating `endpoint`, or starting the worker in a checkout of the repository the
orchestrator's link names.

### `secretEnv`

Name the environment variable that holds the shared signing secret. dispat signs every coordination message with it.
Store only the variable name in the configuration, just as you would for a webhook's `secretEnv`.

It is required with a non-empty `choreographers` list, and required by `dispat choreographer`. Whether the variable is actually
set is a question for the run: a release that would dispatch with the variable unset or empty is refused with
`E225`, and so is a `dispat choreographer` that cannot authenticate what it reads.

The secret is shared and symmetric: every node holding it can sign any message. See
[the security section](../distributed-execution.md#security-what-distributed-execution-exposes-and-how-to-contain-it)
before one secret spans machines of different trust levels.

### `identityKeyEnv`

For a worker authorized with `lateJoin: true`, name the environment variable holding its canonical unpadded
base64url Ed25519 private seed (32 bytes before encoding). The matching public key is pinned on the
orchestrator's `choreographers` entry. The seed value stays in the worker's secret store and is never written to
configuration, Git coordination objects or logs. A shared `secretEnv` value or matching node name alone cannot
authenticate a late join or add capacity. An initially required worker can omit this key and uses strict signed
preflight; such a keyless worker cannot later register new capacity through the join route.

### `choreographers`

The execution links of one run: each entry is a node `name`, optionally the `endpoint` it reads, and optionally
`lateJoin: true`. The list is the run's preauthorized membership policy. An entry without `lateJoin: true` must
answer preflight before any task effect. A late entry must pin its own canonical base64url Ed25519
`identityPublicKey`; the serving node reads the matching 32-byte private seed from the environment variable named
by `execution.identityKeyEnv`. A late worker may be absent then, but must pass identity-signed admission,
capability and capacity checks before receiving an executable claim. A run may start with only the orchestrator
admitted when every listed worker permits late joining.
The name is required and unique after case folding, and an endpoint a link states follows the rules above.

A link with no `endpoint` reaches the repository being released: the remote the release takes its lock on, which is
`commit.remote` or `origin`, at the push URL Git resolves for it, and in a composed workspace the entry repository's
remote. That push URL is held to the rules of an endpoint when a run that dispatches starts, before any lock: one that
carries a credential, a query or a fragment, or is not a Git remote a node could reach, is refused with `E225`, naming
the link and the remote and redacting the URL. Keep the credential in a credential helper or in `http.extraheader`
rather than in the URL. A release checks the push URL again at the destination its lock was taken on, and one debug
line per such link names the remote it reaches.

A link that states an `endpoint` names a coordination repository for this run. All links in one run must resolve
to the same exact canonical Git endpoint; a different endpoint is refused before locks or task effects. It is a
list of objects rather than a map so node names keep the case the file wrote them in. The orchestrator makes exact
predecessor result objects available to the consumer node and alone advances canonical task, ledger and release refs.

An empty or absent list preserves local execution, and a present but empty list means what an absent one means.

#### Links named on the command line

`--choreographer name` or `--choreographer name=endpoint`, repeatable on `dispat release`, `dispat run` and `dispat status`, adds one
required-at-start link to this list for one invocation, after the ones the file states. Configure `lateJoin: true`
in `execution.choreographers` for a node that may arrive after tasks begin. A name alone reaches the repository being
released, as a configured link with no `endpoint` does. The flag exists for the machine a pipeline creates a minute
before the run, which a committed file cannot know about:

```sh
dispat release --choreographer ci-worker-1
```

A file that states only `secretEnv` and the waits is enough for it. The link is added before the file is validated, so
it is held to every rule of this page: the name, an endpoint when it states one, a name no configured link folds to,
and the `secretEnv` the file has to name, each refused with `E225` and a message naming the flag and the node name it
was given, with any credential in the endpoint redacted. A value that is neither a node name alone nor `name=endpoint`
with both halves stated is a usage error, and it is never echoed. A process running under a task's authority
refuses the flag with `E226`; a task cannot expand the run's node set. The links are no
part of the plan digest, and `dispat status --choreographer` prints that digest, resolves no remote and reaches no node.

### `timeouts`

Write each value with a unit, such as `60s`, `10m` or `1h30m`: whole numbers of hours, minutes and seconds without a
sign, a fraction or a smaller unit, so `0.5m`, `+10m` and `2000ms` are refused. A plain number is still read as
seconds, but it is deprecated and the run warns `Unitless execution limits are deprecated`. `0s`, `0` or an absent
key keeps the default. A value above 31536000 seconds (one year) is
refused when the configuration loads, for example `execution.timeouts.task must be <= 31536000 seconds, got
40000000`; `admission` has the shorter limit below. Earlier releases accepted larger values, so a configuration
that set one stops loading after the upgrade until you lower it.

| Key         | Default | Bounds                                                                                                     |
|-------------|---------|-------------------------------------------------------------------------------------------------------------|
| `preflight` | `60`    | one worker's answer to the probe sent after planning and before any dispatch                                 |
| `admission` | `600`   | seconds after successful global hooks and signed execution-start, up to 604800 (seven days), before a ready, unclaimed task can expire. An eligible node keeps the task waiting while it has an accepted attempt without exact finality or for one admission window after the latest of its first admission, the orchestrator starting or restarting, task readiness, signed run-budget release, and its latest newly accepted Claim, Result or acknowledgement. A preauthorized worker may still join while the run is active. |
| `task`      | `3600`  | one claimed task. The signed task carries the deadline and the node enforces it too. It also bounds how long a task waits for one of the `execution.concurrency` slots; a wait that ends there stops the run, which still [records every package that published](../reference/releasing/recovery.md#recover-an-interrupted-run) |
| `cancel`    | `60`    | the wait for a withdrawn task to acknowledge. Capacity is held until it does                                 |
| `decision`  | `600`   | how long the orchestrator may go on failing to store a decision on a task's claim, continuation claim or result, counted from the first failure. When none is stored in that time, the run stops; see [a decision that stays unstored](../distributed-execution.md#a-decision-that-stays-unstored) |

When eligible nodes keep a task waiting past the admission deadline, the first node warns once per task per process
lifetime. The warning lists those nodes and the time since each one's latest accepted activity or first admission.
After a restart, the first node can warn again for a task that is still waiting. For any node whose earlier activity
time is unavailable, the warning gives the time since restart as a lower bound.

Raise `preflight` when the nodes are started by the same pipeline as the release: it has to cover the time a machine
takes to exist and answer.

### `transfer`

These settings limit the size of one task's build artifacts and the time allowed to transfer them. dispat checks the
limits both when capturing artifacts and when installing them on another node. Write the byte limits with a unit, such as
`8MiB` or `2GiB` (`B`, `KB`, `MB`, `GB`, `TB`, `KiB`, `MiB`, `GiB` or `TiB`), as a positive whole number without a
sign, and `timeout` as a duration such as `30m`; a plain number is read as bytes or seconds, is deprecated and warns.
`maxFiles` is a count without a unit. The value `0` or an absent key keeps the default.

| Key                | Default      | Bounds                                                                                     |
|--------------------|--------------|---------------------------------------------------------------------------------------------|
| `maxFiles`         | `20000`      | the number of files one task's artifacts may hold                                             |
| `maxBytes`         | `2147483648` | their total size in bytes (2 GiB)                                                           |
| `maxManifestBytes` | `8388608`    | the largest protocol document one task may produce, in bytes (8 MiB)                        |
| `maxPackBytes`     | `4294967296` | the Git pack returned for one result, including metadata (4 GiB)                            |
| `timeout`          | `1800`       | one transfer, in seconds, up to 31536000 (one year)                                         |

`maxManifestBytes` limits every coordination document, including compiled task templates. Setting it too low can prevent
ordinary tasks from running.

`maxPackBytes` is separate from `maxBytes`: Git pack framing and metadata add bytes beyond the artifact files.
The worker and first node enforce the same signed pack ceiling on the return channel.

Exact transport commit reads also have fixed parser limits: 64 KiB per header line and 16 MiB for the complete
header section. Exceeding either limit refuses the object with a transport-limit error before dependent effects;
it never accepts a truncated parent chain. Commit message bodies are streamed and do not count toward these limits.

`timeout` covers fetching and installing task inputs, and returning a result with build artifacts. Allow enough time for
the largest artifact set your packages produce. A result with no artifacts uses a fixed 30-second reporting limit.

A worker states its own ceilings. A run whose ceilings are higher than a node's is refused at preflight with `E225`,
rather than having a node silently truncate what it was asked to move.

## What a distributed run refuses

Every refusal below carries `E225` and the `execution-configuration` category, and none of them lets a command run.
The refusals of the object's own values happen when the configuration loads, and the refusals of a run that would
dispatch (a lock bypass, `commit.verify`, the signing secret, the release remote a link reaches) happen when it starts,
before any lock. The two that depend on the plan, a stage pinned to `choreographer` with no worker links and a
`buildPlatforms` no node satisfies, happen once the plan is fixed, which for a release is after it has taken its locks,
and still before any hook, stage or record; a release then gives its locks back. A node that fails preflight is
refused at the same point:

- a `concurrency` below 1, a negative timeout or ceiling, or a timeout above its limit;
- a `name` or a worker `name` that is not a node name, or two links whose names fold together;
- an `endpoint` git could not safely be pointed at, including the release remote's push URL that a link with no
  endpoint would reach;
- a link named with `--choreographer` that breaks any rule a configured link is held to;
- `choreographers` with no `secretEnv`, or a `secretEnv` naming a variable that is unset or empty in the environment of a
  run that would dispatch;
- `choreographers` beside any release-lock bypass: `unsafeDisableLock`, a per-repository bypass, or
  `DISPAT_UNSAFE_DISABLE_LOCK`;
- `choreographers` on a release where any participating repository sets `commit.verify: false`, because such a release
  reads its lock back before task activation and publication (a sweep, which takes no lock, is not refused for it);
- a package whose build is pinned to `choreographer` while the run has no worker links, once the plan is fixed;
- a package whose `buildPlatforms` no configured worker satisfies, once the nodes have answered;
- two packages whose `buildArtifacts` claim one folder, or a declared root holding another package's folder, which
  `dispat status` reports as well;
- a `runArtifacts` root that is or holds a package folder, or overlaps a package's `buildArtifacts` root, which
  `dispat status` reports as well.

## The ladder keys beside it

Three related keys configure individual packages. They follow the usual override order (root, space, space folder
file, package, package folder file), and each value replaces the inherited value in full:

| Key              | Documented in                                                                                                 |
|------------------|----------------------------------------------------------------------------------------------------------------|
| `buildArtifacts`   | [Space options](./spaces.md#space-options) and [package options](./packages.md#package-options)                  |
| `buildPlatforms` | [Space options](./spaces.md#space-options) and [package options](./packages.md#package-options)                  |
| `runOnly`        | [Space options](./spaces.md#space-options), [package options](./packages.md#package-options) and [where a stage runs](../distributed-execution.md#where-a-stage-runs) |

One key is neither: `runArtifacts`, the folders a `dispat run` sweep of a script writes, which a sweep executed on the
pool carries back and merges into this checkout. It is root-only and read from the entry configuration alone, as this
object is. See [running scripts on workers](../distributed-execution.md#running-scripts-on-workers).

## See also

- [Distributed execution](../distributed-execution.md) for the arrangement, the transport and the recovery, and
  [the coordination repository](../distributed-execution.md#the-coordination-repository) for what travels through the repository
  being released and how to protect its release refs.
- [The worker command](../cli/choreographer.md) for the node that reads this object and serves tasks.
- Annotated example files:
  [`dispat.example.orchestrator.yaml`](https://github.com/yohimik/dispat/blob/main/services/dispat/dispat.example.orchestrator.yaml)
  and
  [`dispat.example.choreographer.yaml`](https://github.com/yohimik/dispat/blob/main/services/dispat/dispat.example.choreographer.yaml).
- [Configuration file reference](./README.md) for every other top-level key.
- [models](../go/models.md) for the Go shapes of this object.
