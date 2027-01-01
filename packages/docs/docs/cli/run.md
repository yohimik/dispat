import {DemoScene} from '@site/src/components/DemoScene';
import DistributionModesStatus from '../_distribution-modes-status.mdx';

# The run command

Run `dispat run <script>` to execute a declared [script or group](../configuration/spaces.md#scripts-and-dispat-run) in each
changed package that provides it. Packages run in dependency order by default. Pass
[`--ignore-order`](#ignore-order) to let them run independently. The command does not release packages or create tags.

Script lookup starts at the package, then checks its space, then the top-level configuration. A package can therefore
override a shared script with its own command.

A package without that script is skipped. A name that is not declared anywhere exits `1`. If the script exists but
none of the selected packages has it, the result depends on the selection:

- An explicit selection (`--package`, `--space`, `--group`, or your current package or space folder) exits `1`.
- A selection based only on changed packages succeeds as a no-op and logs that no covered package has the script.

## Run a script group

Pass the group’s name as the script, for example `dispat run checks`. The usual `--package`, `--space`, `--group` and `--since` selectors apply. `--group` selects packages by versioning group. Use the normal package selection, including when it selects no packages. In a nonempty selection, each declared member must be available in at least one selected package before dispatch. If `core` declares only `unit` and `web` declares only `lint`, selecting both for `checks: { group: [unit, lint] }` runs `unit` in `core` and `lint` in `web`. A package that declares neither member is skipped. If a member is absent from every selected package in a nonempty selection, Dispat reports the ordinary unknown-script error, even if a package outside the selection declares it. This also applies to a changed-only selection. Group members can overlap when slots are available. Every selected member runs and each stops at its own first failed command.

Under the default `all` rule, the group passes after every member passes and fails on the first failure. Subsequent work becomes eligible when the group has settled and its other prerequisites permit. With one slot, an eligible successor and a queued group member each keep their ordinary place in the schedule. The group never stops or skips one of its members. Local members use the working directory an ordinary script would use. Settlement fixes only the result. Late members continue writing there, and subsequent work can see those edits. A path into that directory still points to a live file whose contents can change after settlement. Dispat applies no group file merge or conflict check to local writes. A failure reported after settlement is a warning. The invocation waits for members to finish and exits with the settled sweep result.

## How the selection works

Selection happens in three steps, in this order:

1. **A window** decides which packages are on the table, defaulting to the changed packages and every changed package
   of a [`versioning: none` space](../reference/releasing/versioning.md#packages-that-never-release-none). Pass
   `--since <rev>` to select the packages the commits in `rev..HEAD` address, using `HEAD~1` for the last commit,
   `origin/main` for a branch, a release tag, or `all` for every package. Selection follows the planner's
   [scope semantics](../reference/commits.md#scope-sets), so a commit's written scopes are authoritative and only
   scopeless units fall back to the files they changed. A window that covers only packages outside the script's reach
   completes as a no-op, so a sweep such as `dispat run build --since HEAD~1` stays green when a commit touches only
   packages without the script.
   In [polyrepository mode](../control-repository.md#source-history-mode), a control-repository revision is
   projected through its gitlinks. dispat evaluates each source repository from that pinned revision to its current
   head and counts the source commits once; the pointer move is not a second change.
2. **The filter** picks from that window using `--package`, `--space`, `--group`, or your current folder, as described
   in [Choosing the packages](#choosing-the-packages). It only ever narrows, so `dispat run build -p core` runs core
   when core changed and nothing at all when it did not. Pass `--since all -p core` to run a script regardless of
   changes, which lets you try a script under its exact stage input while an unchanged package carries its baseline as
   both the old and the new version.
3. **`--consumers`** then expands the result with every package that transitively depends on a selected one, so
   downstream packages re-run with a change the window alone would not reach. A consumer pulled in brings its own
   consumers, and this expansion is deliberately not filtered back out because asking for a package's consumers means
   asking for packages you did not name. The added packages run whether or not they changed. By default they
   wait for their selected providers and follow the ordinary `--on-error` policy.

The animation below runs `dispat run tests --since HEAD~1 --consumers` after a fix to `utils`.

<DemoScene name="run" />

Run `dispat <script>` as a shorthand whenever `<script>` is not a command name. Both spellings take the same flags and
narrow to the same folders.

## Which command do I want

| You want to                                        | Use                          |
|----------------------------------------------------|------------------------------|
| run a script in every changed package, in order (`--since all` for every package) | [`dispat run <script>`](./run.md) |
| run one declared script, once, right here           | [`dispat exec <script>`](./exec.md) |
| choose between shell commands based on a condition  | [`dispat if <cond>`](./if.md) |
| run one shell command per item of a list            | [`dispat for <item>...`](./for.md) |

`dispat run` knows about your monorepo. It computes a plan, finds which packages changed, and runs the script in each
of them. Use `--since all` to widen the sweep to every package, changed or not. `dispat exec` ignores
the dependency graph. It looks up one script by name and runs it.

With a build budget above one, when more packages are ready than there are free slots, the package with the longest
chain of covered consumers behind it starts first, counted in packages. Packages whose chains are of equal length start
in the order they became ready, and a package that needs several slots is never overtaken by one that became ready
after it. A long chain does not wait to run alone at the end while other slots stand idle. With a budget of one,
packages start in the order they became ready. A run whose tasks go to choreographers is ordered by the nodes instead.
The step commands `dispat changelog`, `autoversion`, `autowriter` and `autoreplacer` always start packages in the
order they became ready, so what they list as each package finishes keeps its order.

[`dispat for`](./for.md) sits between the two. Like `dispat run` it can visit every changed package, but it runs the
shell text you typed rather than a script each package declares, one item at a time, in the folder you invoked it
from, with the item described by `DISPAT_*` variables. Use `dispat run` when each package says what the work is; use
`dispat for` when the command line does, or when the list is not packages at all.

## Running on choreographers {#running-on-worker-nodes}

With choreographer links, from [`execution.choreographers`](../configuration/execution.md#choreographers) or from
`--choreographer`, each task is placed by the package’s `runOnly`. A group runs one ordinary task per selected member. Choreographers and the orchestrator both run eligible work with `DISPAT_STAGE=run:<script>`. By default, provider exports reach consumers across machines. The sweep
takes no release lock, so it neither waits for nor excludes a release of the same repositories, and it ends with one
`task outcome` line per task naming the node it ran on, its computation, its artifacts and how many values it exported,
before the usual `run finished` line.

```sh
dispat run tests --since all --choreographer ci-worker-1
```

What a delegated task writes stays on its node unless the script declares it.
[`runArtifacts`](../distributed-execution.md#running-scripts-on-workers) in the root file names the folders a script
writes, relative to each package's repository root; after every task has answered, dispat merges the files the
delegated tasks wrote there into this checkout, keeping every file no task wrote. A single safe returned file can replace the existing file even if it changed while the task ran. Two tasks writing one path with
different bytes fail the run with `E227` and neither file is merged. With local placement, an ordinary script and the members of a script group run in their usual working directory. These output installation and merge rules apply to delegated files.

The coordinator counts verified terminal reports in the order it accepts them. If reports are accepted in one batch, declaration order breaks the tie. For a distributed sweep, a remote consumer receives files through the verified output set backing a provider’s typed path export. The consumer verifies the set against the supplying member’s signed manifest and installs the admitted files in its own checkout. A sweep does not install a provider’s build artifacts. With `--on-error continue`, files in an admitted partial set from a failed member can reach a consumer through the same checks. [Running scripts on workers](../distributed-execution.md#running-scripts-on-workers)

For `dispat run checks`, `runArtifacts.checks` declares the group’s roots. When it is absent, members use their own declarations. Sets from the same package that supply typed paths to a remote consumer must declare the same list of roots. For example, suppose `unit` supplies `out/unit.json` from `[out]` and `lint` supplies `reports/lint.json` from `[reports]`. The consumer fails with `E227` when it installs both sets. Declare `runOutputs: { checks: [out, reports] }` for `checks` to give both members one root list, and the consumer can install both admitted paths. The returned files in the sweep's originating checkout and the files installed for a consumer are separate. An explicit empty declaration selects no roots. The alias `runOutputs` works the same way. Different bytes from selected outputs for the same path still fail the merge with `E227`.

In a distributed sweep, a successful `all` group exposes member exports in declaration order. For `group: [unit, lint]`, an export from `lint` wins a duplicate key even when `unit` finishes last. A failed `all` group exposes the admissible outputs accepted through the deciding failure, including any eligible partial output. These rules describe exports and installed files passed between tasks.

`--distribution-mode=compilation` is the default. In `interpretation`, each admitted node independently derives
the same pinned plan and graph before proposing a ready task, and takes each task's source state from the snapshots the
run pinned before planning; the first node signs no preparation event, still validates exact claims, and refuses a
claim whose derived inputs differ from its own (`E227`). In `hybrid`, a sweep has no first-only effect segment, so every task is a compiled command and the sweep runs as it does
in compilation. A sweep does not acquire a release lock or publish release artifacts.

## Running on miners

For a paid mined sweep, each member is one ordinary paid task using the existing offer. A group used inside a release stage instead belongs to the stage’s one task. By default the task is unsharded and runs as one job. Free Git-only sweeps can also run grouped scripts on pinned miners, with no monetary reward for their jobs. When you select `checks`, the effective mining rule for `checks` applies to all its members. In a paid sweep, the project’s `rewards.perTask` sets the default gross reward for each member. The selected script’s mining rule can override that amount with `reward`, for example `mining.scripts.checks.reward`. Running `lint` directly uses its own effective rule, which can set a different `reward`.

If the group’s rule sets `shards.count` to N, each member runs as N ordinary jobs. Those jobs share that member’s gross reward, which must divide exactly into equal whole-wei shares. A task may declare outputs with `count: 1`. Dispat refuses declared outputs when `count > 1`. All paid members and shards draw from the same invocation-wide `maximumPerRun` reward budget and `maximumGasPerRun` gas budget. A member failure leaves other selected jobs eligible to run and earn their ordinary rewards. [Placement and sharding](../configuration/mining.md#choose-where-work-runs) · [Project reward limits](../configuration/mining.md#estimate-a-sonic-job)

## Choosing the packages

Three flags name the same thing three ways. Use `--package` (`-p`) to name packages, `--space` (`-s`) to name spaces
and select every package inside them, and `--group` (`-g`) to name
[versioning groups](../reference/releasing/versioning.md) and select every package that versions with the group. All
three are repeatable, comma-separated (`-p core,web`, `-p core -p web`), and matched case-insensitively.

All three accept `*` globs, like `-p '@acme/*'` for a prefix, `-p '*'` for every package, `-s '*'` for every space, or
`-g '*'` for every group. Quote a glob, or the shell expands it first. No word is reserved, so a package named `all` is
selected by `all` and by nothing else. Terms combine by union, so a package named twice over is still selected once.

A space is a folder and a group is a versioning relationship, which is why they are separate flags. A group may hold
packages from several spaces, or a single package out of one. A
[standalone package](../configuration/packages.md#standalone-packages-path) that joined a group is reachable by
`--group` although it belongs to no space at all.

A package that versions on its own belongs to no group. This means `-g '*'` never reaches it.

A term that matches nothing is an error, never an empty selection, because a command that quietly acts on nothing hides
typos. The error names what dispat discovered and looks across the other two flags. Naming a space in `--package`, a
group in `--space`, or a package in `--group` triggers a message pointing to the correct flag.

A standalone package belongs to no space. This makes `--package` (or `-p '*'`) the only way to name one unless it
joined a group. The `-s '*'` flag means every configured space and leaves it out.

With no terms at all, dispat selects the folder you invoked the command from. Inside a package folder it selects that
package, inside a space folder it selects that space, and anywhere else it selects nothing so the command covers its
usual set. The deepest match wins, so a standalone package nested inside another package's folder still selects itself.

A term on the command line always beats the folder you typed it in. A group is never inferred this way because no
folder is a group. You must use `--group` to name one.

Eleven commands read the same selection: `release`, `status`, `run`, `preview`, `changelog`, `autoversion`,
`autowriter`, `autoreplacer`, `commit`, `github` and `compute`. What each command *does* with the selection differs. A
release additionally respects publish order, described in [Releasing part of the graph](./release.md), but which
packages a term picks out never changes.

## Passing arguments to the script

For local scripts, pass arguments after `--` to send them to the script instead of to dispat:

```sh
dispat run test -- --watch
dispat test -- --watch          # the shorthand does the same
```

With `"test": "vitest run"` in your config, both of those commands run `vitest run --watch`. The arguments are
**appended to the command text**, matching what `npm run test -- --watch` does. You do not have to rewrite anything in
your config to accept them.

Arguments are forwarded according to these rules:

**Every covered package gets them.** `dispat run test -- --watch` adds `--watch` to each selected package's test
script. Use `--package` to target just one.

**They land at the end of the command.** A script that is a single command takes them where you expect. A script that
ends in something else does not:

```json
{
  "scripts": {
    "test": "vitest run",              // dispat run test -- --watch  →  vitest run --watch
    "check": "npm run lint; vitest run" // →  npm run lint; vitest run --watch
  }
}
```

The second script still works, but only because the argument landed on the command it was meant for. If a script ends
in a command that should not receive arguments, wrap the part that should. Use `sh -c 'vitest run "$@"' _` to control
where the arguments go.

**For a [multi-command script](../configuration/scripts.md#one-name-several-commands), only the last command receives
them.** Earlier commands run as written:

```json
{
  "scripts": {
    "test": ["npm ci", "vitest run"]   // dispat run test -- --watch
  }                                    //   →  npm ci
}                                      //   →  vitest run --watch
```

If the command that should receive the arguments is not the last one, reorder the script or split it in two.

When `checks` runs locally, `dispat run checks -- --watch` leaves `make fixtures` unchanged and passes `--watch` to both `./test.sh` and `./lint.sh`. A mined task cannot carry unpublished arguments supplied after `--`. [Script groups](../configuration/scripts.md#script-groups)

You must include the `--`. A bare word after the script name is an error, because you choose packages with flags:

```sh
dispat run test core        # error: the selection is a flag
dispat run test -p core     # this is how you narrow it
dispat run test -- core     # and this passes "core" to the script
```

dispat quotes arguments carrying spaces or shell characters for you, so `dispat run test -- --filter 'my suite'`
arrives as one argument. Only `run` and `exec` forward arguments. Every other command refuses a `--` rather than
ignoring it.

## Group output examples

These examples concern exports and verified file sets passed between tasks in distributed sweeps. Local members write directly to the shared working directory, including after settlement.

**Exhausted `any`.** Suppose `test:integration` fails with exit 3 and `test:unit` later fails with exit 7. The group reports both failures in declaration order: `test:unit` (7), then `test:integration` (3). Neither member contributes exports or artifacts, even if a member wrote a partial report. A step allowed to continue receives no outputs from this group.

**Failed `all` with a tie.** Suppose `test:unit` is listed before `test:integration`. The coordinator accepts a failure from `test:unit` and a success from `test:integration` in the same batch. The group fails at `test:unit`. With `--on-error continue`, a downstream step can receive `test:unit`’s admissible partial report. It does not receive `test:integration`’s files. If a third member finished in an earlier batch, its admitted outputs remain available. The file and export rules still apply.

## Flags

Beside the [global flags](./README.md#global-flags):

### `--package`, `-p`

Use with every package-selecting command (`release`, `status`, `run`, `preview`, `changelog`, `autoversion`,
`autowriter`, `autoreplacer`, `commit`, `github`, `compute`) and `if --changed` to narrow to the named packages. The
flag is repeatable, comma-separated, matched case-insensitively, and accepts `*` globs (`-p '*'` is every package). See
[Choosing the packages](#choosing-the-packages).

### `--space`, `-s`

Use with the same commands to narrow to every package of the named spaces, using the same spellings. A standalone
package belongs to no space. See [Choosing the packages](#choosing-the-packages).

### `--group`, `-g`

Use with the same commands to narrow to every package of the named
[versioning groups](../reference/releasing/versioning.md), using the same spellings. A group is a `versionGroups` entry
or a space that versions as one, so it may cross spaces. See [Choosing the packages](#choosing-the-packages).

### `--since`

Use with the seven sweeping commands and `if --changed` to cover the packages the commits since a git revision address,
instead of the release window. Pass `all` to cover every package. See [the run command](./run.md).

### `--consumers`

Use with the seven sweeping commands and `if --changed` to additionally cover every package that transitively depends
on a selected one. For `if`, the expansion runs before the selection narrows. See
[the if command](./if.md#changed-packages).

### `--runtime` {#runtime}

Pass `--runtime os` or `--runtime docker` to override the [configured runtime](../configuration/runtime.md)
for this invocation. Each selected package resolves the runtime of the named script. Docker needs a configured
image or Buildx definition. The override does not edit the configuration or change release policy.

```sh
dispat run test --runtime docker --since all
dispat run lint --runtime os --package web
```

### `--ignore-order` {#ignore-order}

Use this when each package can do its work independently. For example, to lint every package that declares `lint`, run

```sh
dispat run lint --since all --ignore-order
```

All selected packages can start without waiting for providers. The build concurrency limit, package weights and
available slots still apply. Selection works as usual, including `--consumers`. Commands in a script array still run in order and stop at the first failure. Group settlement and member scheduling follow the usual group rules.

A failing package still makes the run exit `1`. With either `--on-error` setting, other packages keep running and
queued packages remain eligible. No package inherits exports from another package in this sweep, even if its provider
finishes first. Local scripts and local group members still share their ordinary working directory. Use the default order if a script depends on provider exports. When continuing after a local group fails, some member writes can still occur after a dependent starts.

The same rule applies on choreographers in compilation, interpretation and hybrid modes. A sweep task never receives
a provider's build artifacts, in either order. With `--ignore-order`, a remote consumer also receives no value its
providers export and no file an exported path points at. Keep the default order if the script needs them.

Live logs can interleave. The distributed summary still lists tasks in plan order, and dispat still merges
declared `runArtifacts` at the end.

### `--settle` {#settle}

Use `--settle all|any|race` to choose a group rule for this invocation. These follow JavaScript’s `Promise.all`, `Promise.any` and `Promise.race`. The flag overrides the `settle` key on a script group. It has no effect on an ordinary command or command list. For outputs passed between tasks in a distributed sweep, a successful `any` or a `race` admits only the deciding member’s eligible outputs. Exhausted `any` admits none. Groups never stop or skip members. Local members keep writing to their shared working directory after settlement. The same holds for a group used in `publish`: a later upload can start after an earlier failure, and a verified upload can lead to adoption. Use a sequence (an array of scripts) when later commands must not start after failure. The invocation still waits for selected member work to finish before exiting. [Settlement rules](../configuration/scripts.md#choosing-a-settlement-rule)

### `--on-error`

For `run`, `autowriter`, `autoreplacer`, `changelog`, `autoversion`, `commit` and `github`, `--on-error` chooses what happens to dependents of a failed package. The default `skip` skips them transitively. With `continue`, dependents remain eligible. In a distributed script sweep they may receive the group’s admitted outputs. In a local sweep they may see further changes in the provider’s directory while its late members finish. A failed package makes the sweep exit `1`.

### `--choreographer`

Adds a choreographer for this sweep, written `name` or `name=endpoint`, beside the ones
[`execution.choreographers`](../configuration/execution.md#links-named-on-the-command-line) lists. A name alone reaches the
repository being released, whose remote is resolved when the sweep starts, and an endpoint names another mailbox. You
can repeat it. The link is held to every rule a configured one is, and the file has to name `execution.secretEnv`. See
[Running on choreographers](#running-on-worker-nodes).

### `--distribution-mode`

Selects `compilation` (default), `interpretation` or `hybrid`. Interpretation makes every admitted node independently
derive and verify the pinned plan and graph before choosing ready work. Hybrid compiles nonpush commands and
reserves effect decisions for the first node after exact prerequisites settle. Unknown values are refused before task
effects. See [Running on choreographers](#running-on-worker-nodes).

<DistributionModesStatus />

### `--network`

Opens the run's marketplace jobs on that entry of `execution.decentralized.sonic.networks` instead of its `network`,
for example `--network testnet`. It is refused when the project's `sonic` block is flat or absent and when the name is
not an entry. The flag belongs to this invocation: a `dispat` that a script of the run starts loads the configured
`network` unless the script passes `--network` itself. When the marketplace is disabled or does not take this command's work (`tasks` is not set), the flag
is accepted, the run opens no job on that network, and it warns `--network "testnet" selects a Sonic network, but
this command opens no marketplace job`; the exit status does not change. See
[Choose the Sonic network](../configuration/mining.md#choose-the-sonic-network).

### `--return-endpoint`, `--return-listen`

When remote workers participate, `--return-endpoint` names the first node's advertised authenticated HTTPS
return channel, such as `https://runner.example:8443`. `--return-listen` optionally selects a different local
`host:port` to bind; otherwise the listener address is derived from the advertised endpoint. Workers send
claim and result requests there. They create only their own signed pending and outcome Git refs; the first node
alone advances canonical task, ledger and native refs. A local-only sweep needs no return listener and opens none.
A sweep with remote workers opens the listener once its run identity is durable and before it writes anything
signed, usually while it computes the plan. A plan that fails, or an interrupt, closes the listener again or keeps
it from opening.
