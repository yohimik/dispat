# The choreographer command

Run `dispat choreographer` on a peer node that can execute build, test and other eligible prepublication stages.
In compilation it reads the signed compiled graph; in interpretation it independently derives the same plan and
graph from pinned input, verifies both digests, then discovers ready tasks; in hybrid it reads the signed compiled
graph and picks up compiled commands, while the orchestrator decides first-only effects. It executes only after its authenticated claim is
accepted and its pending Git branch's exact remote OID is confirmed. It writes its own output or failed branch. The orchestrator also
executes ordinary work and alone advances canonical task, ledger and release refs, publishes artifacts and writes
release records. Hybrid and interpretation are experimental in 1.11 and compilation is the supported mode; see
[choosing a mode](../distributed-execution.md#choosing-a-mode).

```
dispat choreographer [--state-dir <dir>] [--idle-timeout <seconds>]
```

Read [distributed execution](../distributed-execution.md) for what an orchestrator and a worker are, and
[the `execution` object](../configuration/execution.md) for the keys below.

## What it needs

Configure the node in the file's `execution` object. Set `name` and `secretEnv`; `endpoint` can be omitted when the
worker runs in a checkout with a suitable release remote:

| Setting                | Why it is needed                                                                     |
|------------------------|--------------------------------------------------------------------------------------|
| `execution.name`       | required: it is how this node recognises the work addressed to it                    |
| `execution.secretEnv`  | required: it names the environment variable holding the secret every message is signed with |
| `execution.identityKeyEnv` | for a late worker, names the environment variable holding its independent base64url Ed25519 private seed |
| `execution.endpoint`   | the repository this node reads pinned Git inputs and coordination state from; without it, the release remote of the checkout it runs in |

A worker started in a checkout of the repository being released needs no `execution.endpoint`: it reads its work from
that checkout's release remote, `commit.remote` or `origin`, at the push URL Git resolves for it, which is where an
orchestrator's link with no endpoint sends the work. The folder is `--root`, the current folder by default. A folder
that is not a Git repository, a remote that is not configured or pushes to more than one URL, and a push URL that
carries a credential or is otherwise no endpoint are refused with `E225`, naming both remedies: state
`execution.endpoint`, or start the worker in a checkout of that repository.

`execution.concurrency` (default `1`) is how many claimed command tasks this node takes on at once, counted across
every run that reaches it. `execution.transfer` is what this node accepts as one task's build artifacts; a run whose
own ceilings are higher than a node's is refused before it dispatches anything.

```yaml title="dispat.choreographer.yaml"
execution:
  name: build-a
  endpoint: git@github.com:acme/project.git
  secretEnv: DISPAT_EXECUTION_SECRET
  concurrency: 2

logFormat: json
```

For a late worker, also set `execution.identityKeyEnv: DISPAT_WORKER_JOIN_SEED` and provide that environment
variable from its secret store. It holds the canonical unpadded base64url encoding of a 32-byte Ed25519 private
seed; the orchestrator pins the matching `choreographers[].identityPublicKey`. The private seed never goes in the
configuration or logs. The shared message secret alone cannot authorize a late join.

A worker configuration does not need a separate release policy. The signed graph binds task identity, exact
inputs and, in every mode, each executable task's command-template digest. An interpretation peer recomputes the
templates and verifies them, and in a graph with no first-node-only task it derives each task's source state from the
run's pinned snapshots and sends a digest of its derived inputs with each claim; in hybrid the graph carries no command bytes for first-only tasks, which only the
orchestrator runs. An interpretation peer starts deriving the plan as soon as it has answered the run's probe, from the
run bootstrap it verified there, and uses that plan only after it has verified the graph. The worker verifies the graph
and each eligible task before claiming. When `execution.endpoint` is set,
the worker can start outside a Git checkout. The orchestrator advertises its HTTPS return URL and exact
TLS leaf SHA-256 in signed per-run bootstrap data; the peer needs no independent return URL setting.
The worker sends signed claim and result requests through that authenticated non-Git channel. It reads Git objects
and creates only its own `dispat-pending-*`, `dispat-output-*` (compilation and hybrid), `dispat-completed-*`
(interpretation), and `dispat-failed-*` refs. An interpretation pickup name includes its creation time and a
persisted random identity, so two pickups in the same clock tick remain distinct; time does not authorize a claim.
Configure Git host rules
to deny its credential writes to canonical task and ledger refs, release branches, tags and the lock tag.

Set the signing secret and any credentials or variables the assigned commands need. Environment values are expanded
on the worker, using its own environment:

```sh
export DISPAT_EXECUTION_SECRET="$(cat /run/secrets/dispat-execution)"
export NPM_TOKEN="$(cat /run/secrets/npm)"
dispat choreographer --config dispat.choreographer.yaml
```

## Flags

### `--state-dir`

Set the directory used for the object cache, task checkouts, and completed-task records. The default is
`dispat/worker` under the user cache directory.

Each node gets `<state-dir>/<node name>/`, containing `cache/`, `seen.json`, `worker.lock`, `worker.lock.os`, the
task checkouts in `tasks/`, one record per accepted pickup in `pickups/`, and in interpretation mode `interpretation/`.
The state can be recreated, so a container may start with an empty volume; it will need to fetch the objects again.
A loose object file in `cache/` that does not hold the whole object its name states, such as one a power loss cut
short, is written again when the node writes a fetch that brings the object in place, as it does from a mailbox named
by its path. The warning is `a loose object file in this node's cache did not hold its object; the object is written
again`, with the object's id.

Git writes the fetch instead for a mailbox named by a URL, a store whose settings or platform leave its objects to
git, or a fetch handed to `git fetch`. The node runs that fetch as git runs any other: git unpacks a small fetch into
loose files and keeps a large one as a pack. Git reads a loose file of the cache during the fetch when the file holds a
commit or tree the fetch brings, or any object the fetch brings when git keeps the pack. When git then fails naming a
loose file that does not hold its object, the node removes the file and warns `a loose object file in this node's cache
did not hold its object; it is removed and the fetch is run again`, with the object's id.

The node then runs the fetch again with `fetch.unpackLimit=1`, so git keeps the pack and reads each object it sends
that the cache holds, a blob too. It adds `--refetch` from git 2.36 on, so objects below the commits the cache holds
are sent again too. This value replaces any `fetch.unpackLimit` stated for the cache, in its configuration or in the
node's environment, for these runs only. It needs git 2.31 or later; an older git ignores it. Git names one file per
run, so the node runs the fetch again while each run names a file it removes, at most 8 times. If an object it removed
is still not readable after that, the fetch fails with an error naming the cache, the object and the file. One failed
run is repaired for at most 8 named objects; over that, nothing is removed and the fetch fails as git's does. A name
that is a folder or a symbolic link, a file in a linked fan-out folder, and a file that could not be read are kept,
and the fetch fails as git's does.

When a fetch fails before every object it removed is back, later fetches run with `--refetch` until they are. A
refetch that succeeds without such an object shows that the refs it fetched do not need it. If no ref the cache holds
reaches the object either, the node stops refetching for it and warns once, naming the object and the refs of the fetch
that removed it. A later fetch whose tip needs the object brings it or fails. While a ref the cache holds still reaches
the object, the node warns once and goes on refetching. With a git older than 2.36, each later fetch fails naming such
an object until it is back.

Three cases are not repaired. Removing `cache/` recovers from each:

- A damaged object the cache holds that a small fetch git writes brings again, when git does not read it, such as a
  blob. Git unpacks the fetch and keeps the file. The fetch succeeds, and a later read of that object fails.
- A damaged object below a commit the cache already holds that no fetch reads, such as a blob there. The fetch
  succeeds, and a later read of that object fails.
- An object the node writes through a git command, such as a blob it hashes with `git hash-object`, whoever writes the
  rest of the store. Git keeps the damaged file, and a later read of that object fails.

**Interpretation checkouts.** In `interpretation` mode the node plans each run again from a private checkout of the
pinned inputs, under `<state-dir>/<node name>/interpretation/`. It removes the checkout when the run retires. On
startup, after reading its held node slots, it removes every checkout an earlier process left for a run that holds no
slot. A checkout it cannot remove is reported as a warning.

**Held node slots.** On startup, before it takes work, the worker reads the slots its node state still holds and
releases each one whose task's signed outcome is in its run's ledger, or whose claim the run can no longer accept. A
slot it cannot release yet is watched while the node serves and released once the run signs that outcome or that
refusal, without another restart; a node with `--idle-timeout` still stops on time. The slot of a task the earlier
process had claimed and not finished reporting stays held; see [a node keeps capacity after a killed
run](../distributed-execution.md#a-node-keeps-capacity-after-a-killed-run).

**Task checkouts.** Each task runs in its own checkout under `<state-dir>/<node name>/tasks/`. The worker makes it
while the task's claim is confirmed, and removes it after the task's result is sent. A checkout whose command could
not be proved stopped is kept; the next start that holds no node slot removes the whole `tasks/` folder. A checkout
the worker cannot remove is reported with `W244`. Git's records of removed checkouts are pruned at the first removal
in each process and again after a removal that failed. During a hand-off a slot holds two checkouts for a moment, the
finished task's and the next one's, so size the folder for two checkouts per slot.

Where git could run a program of the node while it makes the checkout, the worker makes it after the claim is confirmed
instead. It logs `task checkout is materialized once the claim is confirmed` at info, with the reason in `reason`, and
at debug while the reason stays the same. The reasons are an executable hook in the cache's hooks folder or in
`core.hooksPath`, a `hook.*` setting, a `filter.<name>.smudge` or `filter.<name>.process` setting such as the ones `git
lfs install` writes, `core.fsmonitor` set to anything but a false value, a relative `core.hooksPath`, and an
`includeIf.<condition>.path` setting whose condition is not `hasconfig:`, such as one on `gitdir` or `onbranch`. When
git cannot read the configuration that tells, the worker makes the checkout after the claim is confirmed too and warns
`the programs git could run in a checkout could not be read; the task checkout is materialized once the claim is
confirmed` with the error, once while the same error lasts, then at debug. The task runs the same either way; only its
start waits for the checkout.

**Cache cleanup.** On startup, the worker removes coordination branches left in the cache by an earlier process.
Git's automatic maintenance is disabled there. After one idle minute with no claimed or running tasks, the worker
compacts the cache and removes objects unreachable from open coordination branches. It does this once per idle
period and never while a task is running.

**Ref locks.** Git can leave a ref's `.lock` file behind when it is stopped while it holds that lock, and then refuses
every later write of the ref. When the worker stops a fetch, on a signal or at a deadline, it removes the locks that
fetch left: only those of the refs the fetch was updating, and only ones made after it started, give or take one
second for file systems that keep whole-second times. A signalled worker whose drain fetches those branches again
therefore still exits with `0`. Locks another ended process left in the cache, such as a worker killed in the middle
of a fetch, a ref removal or a compaction, are removed once they are ten seconds old: on startup, by the first fetch
they block, and before each idle compaction. They include `packed-refs.lock` and the `packed-refs.new` a rewrite of
the packed refs killed midway leaves, which fail every ref removal and every compaction while they stay;
`packed-refs.new` is removed only while no younger `packed-refs.lock` shows a running git writing it. Until a lock is
old enough, a fetch it blocks fails: the poll's fetch is logged as the error `the mailbox could not be served` and
made again on the next poll, while a failed fetch of a task's inputs fails that task. A worker started within ten
seconds of the kill waits, once and for at most ten seconds, before it removes the coordination branches the earlier
process left again. The worker logs each abandoned lock it removes at info, `ref locks an ended process left in this
node's cache were removed`, with the ref names, and a lock removed after a fetch it stopped at debug. When the
leftover branches still cannot be removed, or the idle compaction fails, it warns. All of this applies to a cache that
keeps its refs as files, the format the worker creates a new cache in whatever git's default. A cache already in the
reftable format is reopened as it is and keeps working, but its locks are not recovered; delete the cache folder and
the worker creates it again in the files format.

**Interrupted state writes.** If a crash truncates `seen.json`, the next worker recovers complete claims, drops any
partial last entry, and rewrites the file on its first claim. Older dispat versions refuse that truncated file until
it has been rewritten.

**One process per node.** Two workers cannot share a node name and state directory. `worker.lock` records the serving
process ID and is removed on shutdown. A restarted worker can recover a stale lock, including one with its own reused
process ID, as commonly happens in containers. On Linux and macOS the worker holds an operating-system lock on
`worker.lock.os` while it runs, so a clean start claims the folder at once. Taking over a stale lock still settles
for one second, because an older dispat starting at the same moment takes no operating-system lock.
On a filesystem without that lock, such as NFS without a lock daemon, the worker logs one warning and claims the
folder through `worker.lock` alone, settling for one second as on a takeover.
The worker checks its own state lock before every claim and stops if another process has taken it.

### `--idle-timeout`

Stop the process after this many seconds with nothing claimed and nothing in flight, counted from the node's last
activity. `0`, the default, serves until the process is signalled. A task that outlives the window does not count as
idleness, so a long build never ends its own node. A task whose result could not be reported does not keep the node
busy: its slot stays held for the next start and the node still stops, then exits with code `1` (see
[exit behaviour](#exit-behaviour-and-signals)).

This is how a node started for one release ends by itself: a CI job or a Kubernetes Job runs
`dispat choreographer --idle-timeout 900` and finishes some minutes after the release does.

### Global flags

`--config`, `--root`, `--log-level`, `--log-format`, `--env-file` and the rest of the
[global flags](./README.md#global-flags) work as they do everywhere. `--log-level trace` is what shows every poll
tick and every ref inspected.

## Exit behaviour and signals

| Situation                                          | Exit code                                                                |
|----------------------------------------------------|--------------------------------------------------------------------------|
| `SIGINT` or `SIGTERM`                              | `0`, after the tasks already claimed have finished                        |
| `--idle-timeout` elapsed                           | `0`                                                                       |
| a task's result could not be reported while serving | `1`, once the node stops on `--idle-timeout` or a signal                 |
| a run the node joined has no orchestrator left to sign its leave | `1`, once the node stops on `--idle-timeout` or a signal, with `worker could not settle its signed membership drain` |
| a required setting is missing, or the secret is unset or empty | non-zero, reported as `E225`                                   |
| no `execution.endpoint`, and no release remote a mailbox can be found in `--root` | non-zero, reported as `E225`                |
| the state folder is already held by another process | non-zero, reported as `E225`                                             |
| another process's id appears in `worker.lock` while serving | non-zero, reported as `E225`, after the tasks already claimed have finished |

On a signal, the worker stops accepting new tasks and waits for claimed tasks to finish. It does not withdraw other
work unless instructed to do so. Set the supervisor's shutdown grace period to at least `execution.timeouts.task` if
long-running tasks need time to finish.

Every line the process writes carries `role=worker` and `node=<this node's name>`, so one log of a distributed
release can be read per machine.

A poll that fails is logged as the error `the mailbox could not be served` and made again on the next poll. While the
failure keeps its cause, such as a claim the orchestrator leaves unsettled or an orchestrator that no longer answers,
the repeats are debug lines, and the error is logged again once a minute with the repeats left out since the last one
in `suppressedRepeats`. The node keeps the last eight causes apart, so causes that take turns are each quieted the
same way. A poll or a feed wake that succeeds and the node's stop end every cause, and a ninth cause ends the one that
failed least recently. When a cause ends, one warning `the mailbox could not be served again for the same cause` counts its repeats
not yet counted. Two failures have the same cause when their errors differ in object ids only: another task, HTTP
status, address or number is another cause, logged at once.

## What a worker will not do

Under a task's authority, dispat refuses the commands that start a release or write a release ref: `release` and the
bare invocation, `commit`, `github`, `changelog`, `autoversion`, `compute` and `choreographer` itself. They report `E226`.
Everything a build script legitimately calls stays available, including `exec`, `if`, `for`, `install`, `scanner`,
`writer`, `replacer`, `autowriter` and `trigger`, so a stage script behaves the same wherever it was placed.

This command serves tasks and does not initiate a release. While it executes a task it has that task's authority;
the static configuration has no node-role key.

## Examples

A long-running service, started once and left serving:

```sh
dispat choreographer --config dispat.choreographer.yaml --state-dir /var/lib/dispat/worker
```

For a long-running Docker worker, use `--init` so the container reaps subprocesses
started by Git and by package commands. Give the worker a writable state volume
and use an image with the tools its assigned commands need:

```sh
docker run --rm --init \
  -e DISPAT_EXECUTION_SECRET \
  -v "$PWD:/workspace:ro" \
  -v dispat-worker-state:/var/lib/dispat/worker \
  -w /workspace \
  yohimik/dispat-alpine:1 \
  dispat choreographer --config dispat.choreographer.yaml --state-dir /var/lib/dispat/worker
```

A CI job that serves one release and ends:

```yaml
jobs:
  worker:
    runs-on: ubuntu-latest
    steps:
      - uses: yohimik/dispat@v1
      - run: dispat choreographer --config dispat.choreographer.yaml --idle-timeout 900
        env:
          DISPAT_EXECUTION_SECRET: ${{ secrets.DISPAT_EXECUTION_SECRET }}
```

## See also

- [Distributed execution](../distributed-execution.md) for the whole arrangement, the security section and the
  recovery of a run that lost a node.
- [The `execution` object](../configuration/execution.md) for every key this command reads.
- [Worker nodes on Kubernetes](../examples/kubernetes-workers.md) for a pool that exists for the length of one
  release.
- [dispat in CI](../reference/ci.md#worker-nodes-in-a-pipeline) for the worker job beside the release job.
