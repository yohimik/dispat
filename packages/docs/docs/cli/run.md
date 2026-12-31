import {DemoScene} from '@site/src/components/DemoScene';
import DistributionModesStatus from '../_distribution-modes-status.mdx';

# The run command

Run `dispat run <script>` to execute a declared [script](../configuration/spaces.md#scripts-and-dispat-run) in each
changed package that provides it. Packages run in dependency order by default. Pass
[`--ignore-order`](#ignore-order) to let them run independently. The command does not release packages or create tags.

Script lookup starts at the package, then checks its space, then the top-level configuration. A package can therefore
override a shared script with its own command.

A package without that script is skipped. A name that is not declared anywhere exits `1`. If the script exists but
none of the selected packages has it, the result depends on the selection:

- An explicit selection (`--package`, `--space`, `--group`, or your current package or space folder) exits `1`.
- A selection based only on changed packages succeeds as a no-op and logs that no covered package has the script.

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
`--choreographer`, a sweep runs on the pool the way a release runs its builds: each package's task is placed by
its `runOnly`, with choreographers and the orchestrator both able to execute eligible work, and runs the script with
`DISPAT_STAGE=run:<script>`. By default, provider exports reach consumers across machines. The sweep
takes no release lock, so it neither waits for nor excludes a release of the same repositories, and it ends with one
`task outcome` line per task naming the node it ran on, its computation, its artifacts and how many values it exported,
before the usual `run finished` line.

```sh
dispat run tests --since all --choreographer ci-worker-1
```

What a delegated task writes stays on its node unless the script declares it.
[`runArtifacts`](../distributed-execution.md#running-scripts-on-workers) in the root file names the folders a script
writes, relative to each package's repository root; after every task has answered, dispat merges the files the
delegated tasks wrote there into this checkout, keeping every file no task wrote. Two tasks writing one path with
different bytes fail the run with `E227` and neither file is merged. Without choreographer links every
task runs in this checkout, as it always has.

`--distribution-mode=compilation` is the default. In `interpretation`, each admitted node independently derives
the same pinned plan and graph before proposing a ready task, and takes each task's source state from the snapshots the
run pinned before planning; the first node signs no preparation event, still validates exact claims, and refuses a
claim whose derived inputs differ from its own (`E227`). In `hybrid`, a sweep has no first-only effect segment, so every task is a compiled command and the sweep runs as it does
in compilation. A sweep does not acquire a release lock or publish release artifacts.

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

Pass arguments after `--` to send them to the script instead of to dispat:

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

You must include the `--`. A bare word after the script name is an error, because you choose packages with flags:

```sh
dispat run test core        # error: the selection is a flag
dispat run test -p core     # this is how you narrow it
dispat run test -- core     # and this passes "core" to the script
```

dispat quotes arguments carrying spaces or shell characters for you, so `dispat run test -- --filter 'my suite'`
arrives as one argument. Only `run` and `exec` forward arguments. Every other command refuses a `--` rather than
ignoring it.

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
available slots still apply. Selection works as usual, including `--consumers`. Commands in a script array still
run in order and stop at the first failure.

A failing package still makes the run exit `1`. With either `--on-error` setting, other packages keep running and
queued packages remain eligible. No package inherits exports from another package in this sweep, even if its provider
finishes first. Local scripts share the checkout, so use the default order if a script needs files a provider creates.

The same rule applies on choreographers in compilation, interpretation and hybrid modes. A sweep task never receives
a provider's build artifacts, in either order. With `--ignore-order`, a remote consumer also receives no value its
providers export and no file an exported path points at. Keep the default order if the script needs them.

Live logs can interleave. The distributed summary still lists tasks in plan order, and dispat still merges
declared `runArtifacts` at the end.

### `--on-error`

The default is `skip`. Use with every sweeping command (`run`, `autowriter`, `autoreplacer`, `changelog`,
`autoversion`, `commit`, `github`) to control what a failed package does to its dependents. Choose `skip` (transitive)
or `continue`. Either way, the command exits `1` on any failure.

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
