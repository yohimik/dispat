# dispat AI agent skill (agent work guide)

**Version:** 1.11.0-rc.14

**License:** MIT. See [LICENSE](./LICENSE).

This is the AI agent skill (agent work guide) for dispat. The agent skill shares dispat’s major/minor release line and can receive its own patches. Released `dispat --help` links to the agent skill and reference documents captured by that CLI’s immutable release tag. Relative documentation links in the agent skill preserve the same snapshot.

The agent skill explains how an AI agent should inspect, test, release, and recover a repository managed by dispat. It complements the [dispat documentation](../../packages/docs/docs/getting-started.md) and the repository's own instructions. It does not replace either one.

dispat can execute arbitrary configured scripts and can publish packages, write files, create commits and tags, push branches, and call external services. Treat the repository configuration as executable release policy.

## Choose compatible guide and documentation patches

Start with the guide linked by `dispat --help`. Check the repository's published `specs/agent-guide/v*` releases for a newer guide patch on the installed CLI's major/minor line, and use the latest available patch on that line. For example, a dispat 1.8.2 installation can use guide 1.8.3: guide patches carry their own version and need not match the CLI's patch number. Do not move to a different major/minor line or a prerelease guide for a stable CLI.

Apply the same versioning rule to documentation: check published `packages/docs/v*` releases and use the latest stable documentation patch on the installed CLI's major/minor line. The CLI, guide and documentation have independent patch numbers; none needs a release merely to match another's patch. On the website, select that major/minor documentation version rather than Next or another line.

Keep the configuration and API references from the installed binary's help pinned to that CLI release when checking its implemented contract. Newer guide and documentation patches can correct advice without adding binary capabilities. If published patches cannot be checked, use the pinned references and report which latest patches could not be verified.

## Working rules

1. Read repository instructions and the effective dispat configuration before choosing commands.
2. Use explicit help commands for discovery. A bare `dispat` starts a release.
3. Keep inspection, testing, configuration changes, and release execution distinct.
4. Preserve the user's authorization across the task. Do not repeatedly ask for the same approval, but do not expand it to unrelated packages, configuration, credentials, or destinations.
5. Preview the exact package selection and environment that will be used for release.
6. Run the repository's required checks as separate parallel CI jobs on commits and before release. Require the complete suite to pass before invoking `dispat release`, then retain release-time checks for rewritten inputs and built artifacts.
7. Preserve command exit codes and inspect diagnostics, including warnings.
8. Treat publishing as non-atomic. Some packages can publish before another package fails.
9. Treat the publish stage as irreversible. A registry, store or bucket that accepted an upload keeps it; dispat never takes a publication back, and a retry cannot replace an immutable version.
10. Serialize normal releases, but interrupt a release immediately when an urgent correction invalidates its contents. The lock must not delay cancellation or local repairs. Verify remote outcomes before retrying.
11. Report what ran, what published, what failed or was skipped, and what remains uncertain.
12. Release through the repository's established CI/CD workflow. Change CI/CD setup only when the user directly instructs you to do so; otherwise use or rerun the existing workflow.
13. When a release delegates work to choreographers, start those nodes through the pipeline and never from your own shell, and read the per-task summary before reporting what a run did.
14. Use dispat's own commands for pipeline logic before writing anything. Do not add a TypeScript, JavaScript, Python or shell helper, a custom CI action or any other separate tool to list packages, find the changed ones, loop over packages, spaces or groups, test an environment variable or a file, or call a script: `dispat run`, `dispat for`, `dispat if` and `dispat exec` already do these. See [Use dispat before writing a helper](#use-dispat-before-writing-a-helper).
15. Commit a change to dispat's own configuration as `chore`, so that it releases nothing. Splitting a large configuration by ownership, moving settings between files and similar reorganization change no package: never write `fix(*)`, `fix:` or `feat:` for them. See [Commit configuration changes as chore](#commit-configuration-changes-as-chore).

## Release through CI/CD

Choose the command by the job it performs:

| Command | Effect | Release lock | Where to use it |
| --- | --- | --- | --- |
| `dispat status` | Compute and display the plan; no release stages, publication, or release records. In an identity-linked fleet it first reads the remote of every peer that pushes with `commit.verify` on, and a stale checkout prints no plan and exits `1`. | Never acquires the lock. | Local inspection and CI/CD plan gates; add `--require-release` to distinguish an empty plan. |
| `dispat` or `dispat release` | Execute the same release lifecycle, including configured version edits, checks, builds, publication, and records. | Acquires the remote `dispat-release-lock` before planning, unless locking is explicitly disabled by the unsafe setting. | The CI/CD release job, after its required gates pass. |

Bare `dispat` is an alias for `dispat release`, not a status check. Even `dispat release --require-release` takes the
lock before it can discover that there is nothing to release. Use `dispat status --require-release` for that CI gate.
A status check does not reserve the repository: the release job acquires its own lock and recomputes the plan.

Set up or repair the repository's CI/CD release workflow only when the user directly instructs you to change that setup. A request to fix tests, rerun checks, or release through an existing pipeline does not authorize changes to workflows, runners, permissions, secrets, toolchain pins, build scripts, or release configuration. Diagnose failures and fix the application or tests within the requested scope, then rerun the existing checks. If the cause requires a CI/CD setup change, report it and obtain a direct instruction before making that change. When setup changes are authorized, keep them in version control so reviewers can inspect the release path before it runs.

Do not run a production release from an agent's local shell, publish directly to a registry, create release tags by hand, or upload release assets outside the workflow. Do not use standalone dispat commands or another tool to bypass this rule. A request to release authorizes using the established pipeline; it does not authorize inventing a manual publication path.

If the repository has no release workflow, report that prerequisite and obtain a direct instruction before configuring one. When a release is authorized, trigger the established workflow for the intended revision, wait for its required gates, and verify its published artifacts and records. A manual workflow dispatch is acceptable: the pipeline still performs the release. Local read-only planning and tests in disposable repositories remain useful preparation.

If the pipeline fails, inspect the failure, fix the cause in version control, and retry through the pipeline after resolving any ambiguous publication. Do not finish the release manually to make a failed run appear successful. Exceptional destructive recovery requires a documented procedure and specific authorization; it must not become an alternative publication path. See [dispat in CI](../../packages/docs/docs/reference/ci.md).

## Establish the installed contract

Start with commands that cannot start a release:

```sh
dispat --version
dispat --help
dispat status --help
dispat release --help
dispat run --help
```

Command-specific help is the contract for the installed binary's command names and flags. Do not invent a flag from memory or transfer a flag from one command to another. In particular, there is no release `--dry-run` flag. An unfamiliar command word can be interpreted as the shorthand for `dispat run <script>`; it is not a safe discovery mechanism.

Keep three sources aligned:

- installed `--help` for accepted commands and flags;
- the documentation version matching the installed binary for behavior and configuration;
- repository source and tests when working on dispat itself or resolving a documentation conflict.

If they disagree, stop relying on the disputed behavior. Record the binary version and the conflicting statements, inspect the matching implementation when available, and use the safer read-only command. Do not silently combine current website documentation with an older installed binary.

Use `status --require-release` for a lock-free CI plan gate. A release invocation acquires the release lock before planning, including when `--require-release` eventually reports no work.

Useful references are the [CLI reference](../../packages/docs/docs/cli/README.md), [configuration reference](../../packages/docs/docs/configuration/README.md), [Go API](../../packages/docs/docs/api.md), and [diagnostic codes](../../packages/docs/docs/reference/plan-errors.md).

## Resolve the effective repository

dispat discovers `dispat.json`, `dispat.yaml`, `dispat.yml`, then `dispat.toml`, and may ascend to a parent repository configuration. `--root` changes the starting directory. An explicit `--config` selects that file without discovery fallback.

Configuration can be split through `$ref` files and inherited through root, space, and package declarations. Inspect the effective package names, paths, spaces, groups, dependencies, scripts, hooks, parser settings, version policy, release records, tags, remotes, and lock policy. A root file alone may not show a package override.

Git submodule links are optional when reusing dependency configuration in ecosystems such as Go and npm. A path to
the locally installed dependency's dispat file can be provided through `$ref`, for example from `node_modules`, a Go
module cache, a vendor directory, or a local replacement checkout. Ensure the dependency is installed at the intended
version and the referenced file exists before loading the configuration. Resolve `$ref` paths relative to the file
containing the reference; absolute paths are also supported. Reusing configuration does not import the dependency's
Git history as a release source; the polyrepository source requirements below apply when composing release histories.

The default `.env` is resolved from the invocation directory rather than `--root`. `--env-file` replaces that default and may be repeated. Keep the working directory, `--root`, `--config`, and environment files identical between status checks and the eventual release. Never print an entire environment, `.env` file, token, signing key, or credential-bearing command.

Read-only inspection does not authorize configuration repair. Change configuration only when the requested task includes that change. This includes `dispat init`, `dispat compute --write`, release hooks, publish commands, channels, credentials, record settings, and lock settings. Once the user has authorized a particular scoped change, carry it through without unnecessary reconfirmation. Ask again only if new evidence materially changes the target or effect.

## Inspect a polyrepository workspace

A control repository can combine the independent Git histories of linked source repositories. It activates this mode
with `polyrepo: true`, `--polyrepo`, a non-empty `configs` list, or repeatable `--configs` flags. A repository with its
own non-empty `repository` identity activates the same multi-history profile automatically; its optional
`repositories` roster names other peers. If none is
present, keep treating submodule pointer changes as ordinary control-repository changes.

Before trusting a plan, inspect `.gitmodules`, the exact source names, current gitlinks, source checkouts, imported
config paths, and effective commit policy per repository. Every active source must be initialized at the commit pinned
by the control checkout and have complete history. Treat the control repository as the reserved identity `control` and
each source's exact `.gitmodules` name as its identity. A commit is identified by repository plus full SHA; equal SHA
text from two repositories says nothing about ancestry.

Composition captures the source head while it verifies the control gitlink and retains that same full commit as the
plan's initial pin boundary. A head move between composition and history loading is drift, not a new implicit input.

Source configuration is never activated by a central path accidentally entering a nested repository. A file named in
`configs` or `--configs` establishes that source's normal local root, space, and package configuration layers. Keep
`--config`, every import, `--polyrepo`, the control checkout, and all source pins identical between status, gates, and
release.
Control-owned folder configuration and ignore/exclude files retain their ordinary behavior. Source-owned folder
configuration, `.dispatignore`, and `.dispatexclude` apply only through an explicitly imported source configuration.

Review ownership before running scripts. A package must live wholly inside one Git repository. In this mode, a
control-owned wrapper may not point `src`, manifests, changelogs, or version writes across a source boundary. Paths in
an imported configuration are source-local; paths in the control configuration retain their control-relative spelling.
Check the closest Git worktree containing each package and its `src`; an unlisted nested repository is an ownership
error rather than an implicitly discovered source.
Package names form one graph. Spaces and groups from an imported configuration stay repository-local. A shared space
or group declared centrally keeps ordinary monorepository semantics and can span sources. An unqualified CLI space or
group selector can match local declarations in several sources.

Read source commits as local direct intent. A source commit can name only its repository's packages directly; its
propagation may cross the combined dependency graph. An explicit control commit can address packages across the fleet
and is evaluated against that control revision's gitlinks. Do not count a gitlink move as a second package change in
polyrepository mode. Do not resolve precedence between incomparable source commits by timestamp, traversal order, or
SHA spelling; use an applicable control directive or stop on the reported conflict.
An applicable direct channel directive takes precedence over conflicting propagated channels; an unmatched or
otherwise inert direct directive does not resolve their conflict.

Read `repositoryOverrides` before trusting a package list. A source whose `enabled` is `false` takes no part in the
run: it supplies no package, commit, tag, baseline, script, record or lock, it needs no initialized checkout, and the
control space paths inside it stop contributing. The composed and excluded repositories are named in the log line
`polyrepo workspace composed`. An excluded repository still owns its paths, so a control package declared inside one
is an ownership error, and a required dependency on one of its packages is refused by name. Do not restore a
repository's participation to make a plan look complete; ask whether the exclusion was intended.

An `external: true` dependency may name a provider omitted from the current imports. Confirm that the skipped-provider
diagnostic is expected. If that provider is present, review the edge as an ordinary one: it affects cycles,
propagation, ordering, failure blocking, reconciliation, `--consumers`, and scripts.

Cross-repository catch-up needs a proven consumer boundary. Accept automatic reconstruction only from an ordinary
control release checkpoint whose message identifies the exact consumer source tag, whose same commit moves that
consumer gitlink to the tag's commit, and whose other gitlinks pin the incorporated source revisions. A matching SHA
alone is not evidence: the tag may have been attached later, or the same pointer may span several provider moves. If
the checkpoint is missing, custom and ambiguous, or conflicting, require an explicit `repositoryBaselines` entry with
`consumer`, `releaseTag`, repository identity, and reachable revision. Never guess from dates.

Resolve a repository boundary only when that history can affect the tagged package. A tag-only consumer release needs
no control boundary when no applicable control intent affects it. When an explicit control directive does affect the
package and must be ordered across the tag, require the ordinary checkpoint association or an explicit baseline whose
repository is `control`; otherwise stop on `E333`.

Source and control commits remain optional. A present `repositoryOverrides.<source>.commit` completely replaces the
inherited commit object and omitted fields take ordinary defaults; it applies only to centrally configured sources.
An imported source owns its commit policy. A detached source needs `commit.branch` only when it will push a release
branch. No mode forces an empty commit or a control checkpoint.

After publication, verify source recording before the control gitlink advances. If the source tag and revision succeed
but the control checkpoint fails, retain that success and stop its consumers. The error names the source, full revision,
and tag. Inspect the source remote, then explicitly reconcile and commit the normal control gitlink to that durable
revision, or restore the intended pin. Until that repair, another run correctly refuses the unpinned checkout. Do not
republish the source or force an automatic checkpoint.

The release lock must cover the combined fleet, including standalone packages. dispat acquires participating remote
locks in exact repository-name order and releases them in reverse; `control` has no special first position. Within one
process, dispat serializes its native Git transactions per repository, takes several repositories in canonical Git
common-directory order, and gives them back in reverse; it claims no exclusion against other processes. Hooks and
scripts run outside those transactions.
Partial publication remains non-atomic:
preserve successful source tags, block consumers of failures, allow independent work, and re-plan from durable records.
After all `beforeAll` hooks, dispat rechecks the whole fleet. After each `beforePublish` hook, it rechecks that package's
owner plus its transitive provider and shared-version-group repository closure, and any applicable control input. Avoid
direct Git commits and release-tag writes in build or hook scripts: a relevant unplanned change stops that package with
`E330` before publication. A native record step can advance the owner when it exports the exact full lowercase 40- or
64-hex package commit. The outer release shares an admitted pin with already-running nested commands through private
coordination bound to that run and removes it afterwards; this does not become a durable baseline or release ledger.
In a fleet, packages in one repository publish and record in a deterministic order; repositories can still publish
concurrently. A distributed single history publishes the same way unless `execution.overlapPublications` lets its
publish commands overlap; its hooks and records then still run one at a time, and a command that changes another
package's build input fails the run with `E234` after both are recorded.
These checks observe drift at the validation points but cannot exclude arbitrary external Git writers after the final
check.
For `--since <control-revision>`, verify that the command projects that revision's gitlinks into one source range per
repository; it must not scan the control history once per consumer or count pointer moves again. Package scripts and
nested hooks share the combined workspace while retaining the triggering source context.

### Identity-linked fleets

Identify the configuration owner before anything else. A non-empty `repository` identity means
there is no control repository: every participant carries its own configuration and release records and is joined to
its neighbours named by the optional `repositories` roster through two-sided submodule links. An omitted or empty
roster is valid for a one-member fleet; a non-empty roster without identity is `E339`. Reading the fleet starts from the repository you are standing in, not
from a central inventory, so record which peer a plan was composed from; the `polyrepo workspace composed` line names
the entry and participants.

Never run `git submodule update --recursive` in a linked fleet. Every peer carries a back-link to the repository that
linked it, deliberately left as an empty folder, and recursion fills it with a second copy of the repository you are in.
Update one declared path at a time, or, after a clone, run `dispat compute --init` in it: it initializes every link the
entry reaches, nested links included, at the branch tip a release compares it with, and never recurses into a back-link.
It refuses a link checkout holding uncommitted changes or unpushed commits; report that rather than discarding the work.
A link path holding no repository is `E330` and names both the command that repairs exactly that link and
`dispat compute --init`; a run started inside another peer's linked checkout meets the same diagnostic, which is
expected rather than a broken fleet. A link checkout behind its branch makes `status` and `release` refuse before any
plan, naming `dispat compute --init` as the remedy.

`dispat compute --write` in an identity-linked fleet touches Git and the network: it creates a checkout for one half of
each link, declares the other half inside it, and stages `.gitmodules` and the gitlinks in both repositories. It also
writes the missing half of a link only one end declares, which needs no fetch because that checkout already exists.
That is a configuration change and needs the same authorization as any other; read-only inspection does not authorize
it. The command never commits, never removes a link, and never recurses, so review and commit the staged result in
each repository yourself. A roster entry with no url is reported rather than written, and a link URL carrying user
information is refused. A repository with no remote has the half that would point at it withheld with a warning,
because a pin has to be a revision its peer can fetch.

Treat a settlement as a release record. Before a cross-repository consumer publishes, each repository on the route
records the revision of its next hop as an ordinary commit carrying the release's own message, which is why two
`chore(release): <tag>` commits can sit on top of each other. That commit's tree is the only evidence the next plan
reads, so never rewrite, squash, amend or drop one, and never delete a link to tidy a history. A commit that only moved
a fleet link is not a change to any package; do not report one as pending work.

`E338` means the links do not form a tree and a pair is joined twice. Ask which link to remove rather than removing
one: a link records what a release incorporated. `E339` means an identity cannot be trusted, usually because a peer's
own `repository` value, the rosters naming it and the submodule name linking it do not agree. `W332` (a one-sided link),
`W333` (a roster missing a fleet member) and `W334` (a roster member no link from where the run started reaches, so
the run leaves it out) do not stop a run and are what `dispat compute` repairs; report them rather than working around
them.

`--polyrepo=false` on an identity-linked configuration releases that repository alone and composes no fleet. A consumer
released that way writes its release commit without settling any link, so the next fleet-wide plan reports `E333` for
that tag and needs an explicit `repositoryBaselines` tuple. Do not use the flag to get a release past a fleet problem.

For link repair, `dispat compute --topology chain` is the default: it preserves existing links and joins free
endpoints until the roster forms one chain, refusing an existing branch or cycle. The 1.11 release candidates called it
`minimal`; that spelling is now refused with a pointer to `chain`. `--topology star` proposes a direct link from the entry repository to
every peer and errors if existing links cannot fit that shape. Neither mode removes or converts links. `--write` and
`--interactive` apply the selected suggestions under the same authorization rule described above.
Known incompatible links are rejected before writes. A peer fetched by `--write` can expose a previously unseen link;
if that link conflicts with the requested topology, the command fails and leaves staged edits for review. Do not
describe or treat that state as an automatic rollback, and do not remove a link without explicit authorization.

## Share configuration across Windows and Linux

A developer can work on Windows while CI releases on Linux. Keep the shared graph, scripts, and lifecycle in `global.yaml`. Give each platform a small configuration that references it and overrides the shell:

```yaml
# global.yaml (repository root)
scripts:
  build: cmake --build build
flow:
  build: [build]
packages:
  app:
    path: app
```

```yaml
# linux.yaml (repository root)
$ref: ./global.yaml
shell: ["/bin/sh", "-c"]
```

```yaml
# windows.yaml (repository root)
$ref: ./global.yaml
shell: ["powershell.exe", "-NoProfile", "-NonInteractive", "-Command"]
```

This example assumes CMake is available and `app/build` has already been configured. The shared build command works in either shell; platform-specific commands may need separate referenced script files. Configure the project's actual test and publish stages before using this as a release configuration.

`$ref` paths are relative to the file containing the reference. Keys beside `$ref` replace whole keys from the referenced object. This is not a deep merge: adding a `scripts` map to `windows.yaml` replaces the entire shared scripts map. Reference and override at the level you intend to change. See [configuration references](../../packages/docs/docs/configuration/refs.md).

Preview locally with `dispat --config windows.yaml status`. On the Linux runner, use `dispat --config linux.yaml status`, then use that same configuration for every gate and the authorized release. The release workflow invokes `dispat --config linux.yaml` after its gates; do not run that production release locally.

Where `/bin/sh` is available, a shared preview wrapper can select the file:

```sh
dispat if OS=Windows_NT \
  --then 'dispat --config windows.yaml status' \
  --else 'dispat --config linux.yaml status'
```

`OS=Windows_NT` compares an environment value; it does not detect the host operating system. The `else` branch here assumes Linux. In dispat 1.8.2, `if` starts the selected command through `/bin/sh -c` without loading a configuration. Only the child dispat invocation reads `windows.yaml` or `linux.yaml`. Setting a PowerShell shell in the Windows file does not remove the outer wrapper's `/bin/sh` requirement. On native Windows without that executable, invoke `dispat --config windows.yaml status` directly. Do not claim Windows execution was tested based on a Linux run with `OS=Windows_NT`.

## Preview the exact release

`status` computes a release plan without running release stages or acquiring the release lock. `preview` renders pending release notes.

```sh
dispat status --log-format json
dispat status --package api --strict --log-format json
dispat preview --package api --changelog --github
```

To rebuild the notes of a release that already happened, for example a GitHub release that was never created, run `dispat preview --package api --version <version> --github`; a bare `--version` takes the latest release, and the notes are planned again at the tag's commit under the current configuration.

Use the same selection for preview and release. Explicit `--package` (`-p`), `--space` (`-s`), or `--group` (`-g`) selection overrides implicit narrowing from the current folder. Quote globs, for example `-p '@acme/*'`. `-p '*'` includes standalone packages that a space selection may omit.

Selection narrows which planned packages execute; the complete dependency graph still participates in version calculation. Review warnings about withheld consumers and split version groups. Use `--strict` when those conditions must fail the gate. Do not suppress them by editing configuration or selecting only the convenient half of a group.

`E201` means the selection would release a provider on the very commit a consumer it still owes was released on, which happens after the consumer published a change of its own while the provider failed or was held. Two releases on one commit cannot be ordered afterwards, so `release` refuses before anything runs and `status` prints the same error while exiting `0`. Never move or delete tags to get past it: select the consumer too (`--package <provider>,<consumer>`), or commit first and release the provider alone, after which the next full run catches the consumer up with `W193`. An `E201` reported by a failed run names a `Release-As` remedy instead: the consumer can only be delivered by committing `release(<consumer>)` with exactly that footer.

A version group's sharing rule decides how far a directive reaches. Where its `channels` axis is `independent`, only the packages a directive names enter or leave a prerelease train; the others stay on the line they are on, and no later run catches them up. Name every package you intend to move, and confirm the resulting channels and versions with `dispat status` before releasing. Where its `counter` axis is `independent`, each member continues its own prerelease counter, so members of one group legitimately sit at different counters and a retry releases only the legs that failed.

`preview` cannot predict values produced only by build or publish scripts. A successful status is evidence about the plan, not proof that scripts, credentials, registries, or artifacts will succeed.

## Keep tool-heavy pipelines reproducible

When a release pipeline needs many toolchains, prefer containerized build and test stages with pinned tool versions. On a runner that supports it, use Docker-in-Docker (DinD) so dispat can run those stages through a dedicated Docker daemon. The runner must provide the daemon and its required permissions; selecting an image alone does not configure DinD. If the runner already supplies a suitable Docker or remote BuildKit service, use that service. See the [official Docker image guidance](https://hub.docker.com/_/docker).

Configure BuildKit cache import and export for ephemeral CI runners. Use `--cache-from` and `--cache-to` with the CI cache backend or a dedicated registry cache, scoped by package and branch to avoid competing writes. Keep credentials in BuildKit secrets, outside image layers. Check both a cold run and a cached run: cache availability must not determine correctness or replace release records. See [Docker's cache backend documentation](https://docs.docker.com/build/cache/backends/).

### Review runtime and miner authority

Inspect `runtime`, named `runtimes` and `mining` at each configuration level before executing a script.
Use `dispat status` for a read-only runtime preview and `dispat compute docker --check` to inspect pins. Review and commit changes from `--write` deliberately.
The `--runtime` flag applies to `run` and `exec` only. In 1.11 a missing runtime preserves host execution
with a migration warning. State durations, CPU capacity and memory with units such as `60s`, `200%` and `4GiB`.

Treat starting `dispat miner` as authorization to process matching offers and write signed Git evidence.
Check the full input closure, repository visibility, public keys, result write permissions and Docker
isolation. Keep release credentials on the first node. Release mining runs only on miners pinned in `minerKeys`
or under a quorum of at least two matching results; never publish one unpinned miner's outputs.
Paid work runs on miners pinned in `minerKeys` by default. `openMarket: true` also pays miners the project has not
pinned, as bonded jobs: miners lock stake, a challenge window follows each payout and a staked jury rules on disputes.
It needs public visibility and `verification.requiredMatches` of 2 or 3 with `maximumMiners` equal to it. Review the
`bonded` settings and `rewards.maximumPerRun`, which must cover the rewards and a challenge and an appeal bond per
job, before enabling it.
Inspect project and miner spending limits before authorizing a Sonic signer. Use `dispat marketplace estimate "100 S" 2` for an offline estimate.
Verify the signed Linux manifest as well as the image index. Keep `execution.choreographers` separate
from active task and release mining. Declare every artifact that must participate in verification.
Use host quotas alongside sampled miner storage checks.
Keep unresolved Git writes, financial settlement and physical process termination separate during recovery.

## Install dispat and the tools a pipeline needs

Install dispat through the channel that suits the machine, and pin the version in CI:

| Where | How |
| --- | --- |
| GitHub Actions | `uses: yohimik/dispat@v1`, with the `version` input pinned. See [the GitHub Action](../../packages/docs/docs/reference/ci.md#the-github-action). |
| Other CI systems | The [container images](../../packages/docs/docs/reference/ci.md#the-container-images) or the [install script](../../packages/docs/docs/reference/ci.md#the-install-script) with `--version`. |
| A workstation | The install script (`curl`, `wget`, or PowerShell), `npm install --global @dispat/bin`, `go install`, or a binary from a GitHub release. See [Install](../../packages/docs/docs/getting-started.md#install). |

Check `dispat --version` after installing. An older copy earlier on `PATH` shadows the new one; `which -a dispat` lists
every copy.

Install the other tools a job needs with dispat rather than with ad hoc downloads. `dispat install` fetches one
release asset, verifies it and puts it on `PATH`; pin it with `--release`. For a set of tools with recorded checksums,
let dispat install [Aqua](https://aquaproj.github.io/) and let Aqua install the pinned tools:

```yaml
scripts:
  install-tools: |
    dispat install aquaproj/aqua --release v2.63.0 --asset 'aqua_{os}_{arch}.tar.gz' --pipe 'tar -xz aqua'
    aqua -c aqua.yaml install
```

Run it with `dispat exec install-tools`. Keep `aqua.yaml` with `checksum.require_checksum: true` and commit its
checksum file, so an install fails instead of accepting a changed asset. See [the install
command](../../packages/docs/docs/cli/install.md), [the other tools a job
needs](../../packages/docs/docs/reference/ci.md#the-other-tools-a-job-needs) and [Aqua tool
pins](../../packages/docs/docs/examples/aqua.md).

## Preserve structured logs and exit status

Use `--log-format json` when a program or agent consumes dispat logs. Parse each JSON line and its diagnostic `code`; do not scrape colored console text. `--log-level debug` is useful for configuration resolution. Review trace output before sharing it because scripts and environments can expose sensitive data.

The logging flag does not convert help, version output, rendered release notes, or arbitrary configured scripts into JSON. Capture stderr and the original process status. Avoid `|| true` and pipelines that replace dispat's status with a parser's status.

For `status` and `release`:

| Exit | Meaning |
| --- | --- |
| `0` | The command succeeded. Without `--require-release`, the plan may be empty. |
| `1` | Planning, configuration, execution, refusal, interruption, or recording failed. A release may already have published packages. |
| `2` | The command line is invalid. |
| `3` | `--require-release` found nothing to release. |

Helper commands and configured scripts can return their own exit codes. Check their command-specific help.

A lock-free CI plan gate can distinguish no work from failure:

```sh
rc=0
dispat status --require-release --log-format json \
  > dispat-status.jsonl 2> dispat-status.stderr || rc=$?
case "$rc" in
  0) printf '%s\n' 'Release work is pending.' ;;
  3) printf '%s\n' 'Nothing to release.' ;;
  *) cat dispat-status.stderr >&2; exit "$rc" ;;
esac
```

## Test before and during release

The status gate answers whether work is pending. A separate full-suite gate checks the proposed revision across the workspace, including consumers that did not change directly.

In CI triggered by commits and before invoking `dispat release`, run all required check suites as separate jobs in parallel. This includes unit, integration, race, lint, type, packaging, build, and any other checks required by the repository. Each job must validate the intended revision; a successful job for a different revision cannot satisfy the gate.

If any job fails, fail the gate immediately and cancel every remaining queued or running sibling job in that validation run. Preserve cleanup and finalization, wait for the jobs and their cleanup to reach terminal states, and verify that delegated workers and temporary resources are stopped or released. A cancellation request alone does not prove the run has stopped.

Start the release only after all check jobs have finished and every required check has succeeded. Failed, cancelled, skipped, or missing required checks are not passes. The release must depend on the complete result set. Verify that the existing workflow enforces these requirements and report any gap. These requirements do not authorize CI/CD setup changes; the [requirement for direct instructions](#release-through-cicd) still applies.

Use the repository's declared scripts and CI workflow. A typical dispat sweep is:

```sh
dispat run tests --since all
```

`tests` is a configured script name, not a built-in command. A package without that script may do nothing. Confirm that repository-wide lint, type checking, unit, integration, and packaging checks are actually represented. Run from the repository root or use an explicit selection so the current directory does not narrow the suite.

`--on-error continue` lets dependent and independent script work continue after a failure, but the overall `dispat run` still fails. It can collect diagnostic results within one sweep; it does not override cancellation of sibling CI jobs once a job fails. Preserve cleanup with an `always` condition in CI when the suite temporarily edits manifests or links.

When consumers must exercise provider code from the checkout, use the ecosystem's existing workspace mechanism. If the repository temporarily rewrites dependency links, do so in a disposable checkout, clean them up even after failures, and verify cleanup. A release does not automatically remove local links. pnpm repositories should normally retain their existing `workspace:*` declarations; those are persistent workspace policy, not temporary redirects.

Keep three layers of evidence:

| Layer | Placement | Purpose |
| --- | --- | --- |
| Full workspace suite | Before release starts | Exercise the proposed checkout and cross-package behavior. |
| Package checks | After version and lockfile reconciliation | Exercise the inputs the release actually uses. |
| Artifact smoke checks | After build and before publish, in `flow.test` | Exercise the exact files that will be published. |

Under `isBuildWaitingPublish: false` or `{build: none}`, a consumer that a provider's failure would withhold anyway (it is in the plan only because of that provider, or the provider is a blocking provider of it) can run its version stage over the provider's planned version before the provider publishes. Under `false` the consumer's build waits for the provider's build. Under `{build: none}` the builds can run independently. If the provider then fails, the consumer is withheld with `W194` and nothing it built ships. A consumer at the repository root, or in a folder that holds or lies in another package's folder, waits for the provider's record instead. If a consumer's `syncLock`, build, or test must fetch the new provider version, verify that the release graph includes the dependency edge and set `isBuildWaitingPublish: {build: publish}` (or `true`) on the provider. With `logLevel: debug`, each consumer's version stage logs whether it started before the provider's record and why.

Signing and version reconciliation may change manifests, dependency ranges, replacement text, generated files, and lockfiles after the pre-release suite. Put checks that require the final reconciled inputs in `flow.beforeBuild` or later. `flow.postVersion` runs before lockfile synchronization and cannot validate the final installation.

For binaries, invoke the newly built artifact by its explicit path. Check its version, executable permissions, platform and architecture, runtime dependencies, and at least one bounded representative operation. Unpack archives or install packages into a temporary environment to catch missing files. Record which target platforms actually executed.

Publish the same artifact that passed. If signing, packing, or another transform changes the delivered artifact, validate the result of that transform. A rebuild inside `publish` breaks the evidence from an earlier smoke test.

Finish artifact identity, version, digest, install, destination, and channel checks before the publish stage. The
publication command must be the final external action in the publish stage. Do not follow a successful upload with a
registry read, integrity or version lookup, status gate, or channel mutation: a failure there converts an accepted
immutable upload into a failed package leg before dispat can write its native records. After the publication command
succeeds, return success immediately so dispat can write its native release records. Forward the command's stdout and
stderr at their proper severity, and propagate a nonzero publication exit.

dispat's record commands may follow a separate package upload in the same stage. `dispat changelog` and
`dispat github` exit 0 by default when they cannot write their record: they log it as an error
under `E222` and close with a warning naming every package whose record is missing, which a later
`dispat github --since all` or `dispat changelog --since all` writes. Do not pass `--ignore-errors=false` after a
publication. `dispat commit --tag --push` is the one record that still exits 1, because a version without its tag is
released again by the next run. Run `dispat changelog` before it when the entry belongs in the tagged commit, and
`dispat github` after it.

### Publish Go modules that consumers fetch in the same release

A Go module is published by pushing its module version tag. When a consumer needs that tag during the same release,
have the established CI/CD workflow publish the provider through `flow.publish: [changelog, commit]`. Define
`changelog` as `dispat changelog --ignore-errors=false` and `commit` as `dispat commit --tag --push`. The strict
changelog step can stop the release before the tag is pushed. Match the tag prefix to the module directory so Go can
find the version. Declare the consumer's dependency on the provider in the release graph and set
`isBuildWaitingPublish: true` on the provider so the consumer can fetch the tag when its rewritten requirements take
effect. Finalization comes too late for that same-run fetch. For modules whose tags are needed only after the
release, native release records can publish the tags.

Configure `autoVersion.syncLock` to run `go mod tidy` in each releasing module's own directory after version
reconciliation, including modules outside `go.work`. It refreshes `go.mod` and `go.sum` for the versions that ship.
`go mod tidy` ignores `go.work`, so it needs no `GOWORK=off` and needs the provider's tag either way. Remove temporary
local `replace` directives before this step. Tests can run either way: with `go.work` they build against the
checkout's modules, and with `GOWORK=off` against the published versions a module requires. A release check that must
prove the published versions resolve uses `GOWORK=off`. For npm packages and container images, the registry upload is the publication boundary. Apply the
provider publication wait where a consumer fetches that upload during the release. See this repository's
[Go library flow](../../pkg/dispat.yaml) and [shared scripts](../../dispat.yaml).

### Verify publication after the publish stage

The publish stage is irreversible: once the publication command succeeds, the version exists at its destination
whatever happens next. Some registries also answer an upload before the version can be read back. npm reports a
successful publish while the new version can still be missing from the registry's metadata and from `npm view` for a
while. A lookup made right after the upload can therefore fail for a version that did ship. Put every check of the
published result, such as reading the version back, installing it from the registry or verifying its integrity, in
`flow.postPublish`, and make it wait with a bounded retry rather than one immediate read. A `postPublish` failure only
warns, because the package is already published; report it, and never answer it by republishing.

Recurring findings from the ecosystem review suggest these integration checks. Follow the references for evidence and case-specific limits.

| Finding | Integration check | References |
| --- | --- | --- |
| Local builds can hide missing packaged files or published dependencies. | Test the final archive in a clean consumer across supported runtimes; keep native checks in build scripts. | [Artifact tests](../../packages/docs/docs/examples/release-integration.md#test-the-distributed-artifact) |
| Consumers may need a provider’s published artifact rather than its local build. | Set the provider’s publication boundary from what consumers actually fetch; verify the exact version and platform. | [Build boundaries](../../packages/docs/docs/examples/release-integration.md#choose-the-build-boundary) |
| One package can partially publish across registries, assets and channels. | Declare the required destinations and file/platform set; propagate failures and reconcile receipts and artifact identity before retrying. | [Partial release](../../packages/docs/docs/examples/single-package.md#one-package-can-still-have-a-partial-release) |
| Mutable tags, download pointers and workflow searches can select different inputs on retry. | Retain the planned version, source revision, artifact digest and exact workflow invocation; preserve published tags. | [Release identity](../../packages/docs/docs/examples/release-integration.md#keep-the-release-tied-to-its-input-commit), [workflow completion](../../packages/docs/docs/examples/release-integration.md#make-success-mean-available-to-the-next-stage) |
| Generated release output and editable release intent are separate records. | Preserve pending notes and dependency policy during migration; review merge text and use `Edits:` for unreleased corrections. | [Authoring](../../packages/docs/docs/examples/npm.md#moving-release-intent-out-of-changeset-files), [corrections](../../packages/docs/docs/examples/npm.md#edit-pending-notes-without-rewriting-shared-history) |
| A skill, specification or manual includes more than its root document. | Validate referenced files and the delivered artifact; preserve native revision schemes, compatibility policy and publication tools. | [Document artifacts](../../packages/docs/docs/examples/document-artifacts.md) |

## Pass artifact values between scripts

Scripts in a stage sequence can append `NAME=value` lines to the file named by `DISPAT_ARTIFACT`. dispat injects accumulated values into later sequences as `DISPAT_ARTIFACT_<NAME>`.

At the end of a build script:

```sh
binary="$PWD/dist/my-cli"
test -f "$binary" || exit 1
printf 'BINARY=%s\n' "$binary" >> "${DISPAT_ARTIFACT:?Missing dispat artifact file}"
```

In a later `postBuild` or `beforePublish` script:

```sh
binary=${DISPAT_ARTIFACT_BINARY:?Build did not export BINARY}
test -x "$binary" || exit 1
"$binary" --version
```

Printing the assignment to stdout or exporting a shell variable does not populate the next sequence. Artifact values are captured after the whole sequence completes, so a value appended during one command is not immediately available as `DISPAT_ARTIFACT_*` to the next command in that same sequence. Use a shell variable within one script or consume the captured value in a later hook.

An artifact value's presence does not prove its producing sequence succeeded. Preserve the original failure and require the smoke gate to pass. Artifact values are paths or strings. Keep the files accessible to later scripts and containers. See [script artifacts](../../packages/docs/docs/reference/environment.md#script-artifacts).

## Use dispat before writing a helper

A pipeline step calls dispat. Before you add a file, a dependency or a CI action for release or CI/CD plumbing,
check this table: the plumbing is usually one dispat command, and a helper that repeats it has to rediscover the
packages, the release window and the configuration ladder that dispat already knows, and drifts from them.

| You need to | Use | Not |
| --- | --- | --- |
| List the packages, or run a command for each one | `dispat for -p '*' --do '<command>'`; each iteration gets `DISPAT_ITEM`, `DISPAT_PACKAGE`, `DISPAT_DIR`, `DISPAT_SPACE`, `DISPAT_INDEX` and `DISPAT_TOTAL`, and `DISPAT_GROUP` where the package versions in a group | A script that globs for manifests or parses the workspace file |
| Visit the packages of one space or group | `dispat for --since all -s libs --do '<command>'` | A hand-kept list of folders |
| Visit only the changed packages, or those and their consumers | `dispat for --changed [--since <rev>] [--consumers] --do '<command>'`; `--unchanged` is the exact complement | A helper that diffs Git and maps paths to packages |
| Run a declared script in each changed package, in dependency order | `dispat run <script> [--since <rev>] [--consumers]`; `--since all` for every package | A task runner wrapper or a loop over `npm run` |
| Run one declared script once | `dispat exec <script> --for pkg:<name> --in pkg:<name>` | A copy of the script's commands in the workflow file |
| Branch on an environment variable | `dispat if 'NAME' --then '<command>' --else '<command>'`, with `!NAME`, `NAME=value`, `NAME!=value`, `NAME~glob` and `NAME!~glob`, and `--elif` for more cases | A script that reads `process.env` |
| Branch on a file or a folder | `dispat if -f <path> --then '<command>'`, `dispat if -d <path> --then '<command>'` | A script that calls `fs.existsSync` |
| Run a step only when a package changed | `dispat if --changed -p <package> --since <rev> --then '<command>'` | A path filter action kept beside the configuration |
| Fail a job that has nothing to release | `dispat status --require-release` | Parsing the plan output |
| Fail a loop that found nothing | `dispat for --changed --require-items --do '<command>'` | Counting lines of another command's output |

A check that must stop the job says so itself, because a false condition without `--else` succeeds:

```sh
dispat if '!NPM_TOKEN' --then 'echo "NPM_TOKEN is not set" >&2; exit 1'
```

The loop and the condition are dispat's, not the shell's, so they do not depend on a shell's own `for` and `if`
syntax; only the command text you pass has to suit the configured shell. Write a helper only for logic that is the
project's own, such as a code generator or a bundling step, and never for package discovery, change detection,
iteration, or environment and file checks. If one of these commands cannot express what the pipeline needs, say
which need is not covered and ask before adding a tool.

## Keep scripts short and inside the configuration

Put a repository's scripts in the dispat configuration's `scripts` map and trigger them with dispat. Do not add a
shell file for work a few configuration lines can say. A script in the configuration is reviewed with the release
policy it belongs to, resolves through the package, space and root ladder, and runs with the same environment in a
release, in `dispat run` and in `dispat exec`.

Keep each script short and readable by a person who has not seen it before: one task, descriptive names, `set -eu`
when it has more than one step, and no clever shell. When a script that does the project's own work, such as
generating code or assembling an artifact, outgrows a few lines, move that logic into the project's own language,
such as a Go command or a Node script, and keep the configuration entry as the one line that calls it. That is not a
reason to write package discovery, change detection, loops or environment checks in that language: those stay with
`dispat run`, `dispat for`, `dispat if` and `dispat exec`, as [above](#use-dispat-before-writing-a-helper). Add a
shell file only for work that must run before dispat exists on the machine, such as the bootstrap that installs
dispat itself.

```yaml
scripts:
  lint: golangci-lint run ./...
  tests: go test ./...
  build: |
    set -eu
    go build -o dist/app ./cmd/app
    printf 'BINARY=%s\n' "$PWD/dist/app" >> "$DISPAT_ARTIFACT"
```

Run `dispat run tests` to sweep the changed packages, or `dispat exec lint --for pkg:app --in pkg:app` to run one
script once.

## Select script work deliberately

`dispat run <name>` sweeps selected packages in dependency order. It resolves the script through package, space, then root configuration and runs it in each package's folder.

```sh
# Current release window and transitive consumers
dispat run tests --consumers

# Commits in HEAD~1..HEAD and their consumers
dispat run tests --since HEAD~1 --consumers

# Every package, regardless of changes
dispat run tests --since all
```

`HEAD~1` covers only the latest commit. In CI, use the workflow's actual base revision for a multi-commit push and ensure the checkout contains it. Successful script sweeps do not advance release tags or remove packages from the release window.

`dispat exec <name>` runs one declared script once. `--for` chooses the configuration subject; `--in` chooses the working directory. They are independent. Use `--fallback` only when package-to-space-to-root script lookup is intended. `--env both` can add computed plan variables, but it does not reconcile versions, produce artifacts, or run surrounding release hooks.

```sh
dispat exec tests --for pkg:core --in pkg:core --fallback
```

`dispat if` executes shell text chosen by a condition. A false condition without `--else` succeeds, so make a missing required prerequisite fail explicitly.

`dispat for` executes shell text sequentially for each item. Selecting packages does not change directories, and `--do 'tests'` asks the shell for an executable named `tests`; it does not resolve a dispat script. Prefer `dispat run` for dependency scheduling and package script lookup.

All helpers can run mutating or publishing scripts. They are execution tools, not previews. Their `--on-failure` handlers can replace the original exit status, so a successful notification handler must not hide a failed gate.

See [`run`](../../packages/docs/docs/cli/run.md), [`exec`](../../packages/docs/docs/cli/exec.md), [`if`](../../packages/docs/docs/cli/if.md), and [`for`](../../packages/docs/docs/cli/for.md).

## Understand release intent

dispat uses Conventional Commits: Monorepo Extension (CCME). Read the repository's parser settings and the [commit reference](../../packages/docs/docs/reference/commits.md) before predicting versions.

| Commit | Default intent |
| --- | --- |
| `fix(api): handle an empty response` | Patch `api`. |
| `feat(api,web): add pagination` | Minor bump for both packages. |
| `feat(api)!: remove an endpoint` | Breaking change for `api`. |
| `feat(api)^: add a consumer-facing field` | Release `api` and direct consumers. |
| `feat(api)^^: update a shared protocol` | Reach transitive consumers. |
| `feat(api)%beta: introduce an endpoint` | Put the addressed package on beta. |
| `fix: handle an empty response` | In a repository with one configured package, for changes inside its `src`: patch that package. Never scope it. |

Explicit scopes name configured packages. With no scope, ownership can derive from changed files. Propagation and channel syntax change release intent; do not add them as decorative prose. Accurate scopes matter for both releases and `--since` script sweeps.

### Confirm release intent before authoring commits

Confirm the expected packages, versions, channels, and consumer propagation with the operator before authoring final release intent.
Include documentation and guide patches in that confirmation when they are part of the requested release. An explicit
operator selection already given for the task is confirmation; do not repeatedly ask for it. Ask for clarification
when the scope is ambiguous or a read-only plan selects unexpected packages, versions, channels, consumers, or
major/minor version-group changes. An inspection or implementation request does not authorize publication unless the
operator also authorized the release.

Compose distinct release records as distinct CCME units using the package scopes and propagation described below.
Validate the proposed message with `dispat diagnostics`, create the commit through the repository's authoring path,
then run a full-workspace `dispat status` and the exact CI selection with the same root, configuration, environment,
and credentials policy the release will use. Review every diagnostic: status exit `0` does not prove strict release
policy or publication will succeed. Confirm that the complete package set, exact versions, channels, consumers, and
version-group side effects match the operator-approved intent.

If the plan differs, correct the release intent with supported CCME corrections and inspect it again. Do not edit
manifests, create or move tags, narrow CI selection, or change release configuration merely to hide the mismatch.
Keep preparatory commits as non-releasing records when the repository requires one final CCME release commit. Ensure
commit CI selects every module touched by the pushed commit range, including release-plan integration tests.

### Write commits for the task

Apply the repository's versioning policy to documentation and guide commits too. In this repository, corrections and
new explanations of existing behavior use patch intent (`fix:`), preserving the shared major/minor line and each
document package's independent patch counter. Do not use `feat:` merely because a page or section is new: that would
request a minor release for the version group. Do not hand-edit version declarations to match the CLI. Update the
targeted `versioned_docs/version-MAJOR.MINOR` pages alongside their current copies when the correction applies to
that line, then inspect the plan to confirm the intended document patches and any required consumer releases.

When the edited files share the same release record (the same change description, type, and directives), omit the
scope. This applies whether the files belong to one package or several: let file ownership select the packages.
For example, use `fix: handle an empty response` when that record describes the change in every affected package.
Check the configured package paths and `src` boundaries so the intended files resolve to their owners.

In a repository with exactly one configured package, a commit whose release intent is the package's configured `src`
MUST NOT carry a scope. The files it changes inside `src` already select the package; `src` is the whole package
folder when it is not set, minus any `ignore` patterns. Write `fix: handle an empty response`, not
`fix(app): handle an empty response`. The breaking marker and the inline directives work without a scope:
`feat!: replace the plugin API` and `feat%beta: introduce an endpoint` address the same package.

A change outside `src`, such as documentation or CI files, selects nothing and an unscoped unit in it is inert
(`W131`). That is the intended result for work that should not release, so do not add a scope to make it release.
Name the package only when it must release although nothing in `src` changed, as the empty
`release(app): pin the launch version` commit carrying a `Release-As: 3.0.0` footer does.

When the task requires different release records for different packages, write explicitly scoped CCME units, one
per distinct record, separated by a line containing `---`. One Git commit can carry all of them:

```text
fix(api): handle an empty response

---

feat(web): show an empty-state message
```

Here `api` receives the fix record and `web` receives the feature record. Use configured package names in the scopes;
do not assign every package the same record when the task requires different release intent or notes.

Add a separate test commit only when the push task contains more than one commit. For a single-commit push task,
include the test changes with the implementation and describe the task's main change in the commit message. Do not
split out a test commit merely to turn a single-commit task into a multi-commit push. In a multi-commit task, a
separate test commit may describe actual test changes using the repository's configured type (normally `test:`).
This is a commit organization rule; required tests still run for every task. A `---` separator adds a CCME unit,
not another Git commit, so multiple records in one commit do not satisfy the multi-commit condition.

Manifest versions alone do not determine the next release. Tags, commits, dependency propagation, channels, groups, and parser policy contribute to the plan. Use `status` for the computed result. The implemented syntax is described by the [CCME 2.0.0 specification](https://github.com/yohimik/dispat/blob/specs/ccme-spec/v2.0.0/specs/ccme-spec/SPEC.md).

The current CCME 3 specification includes the optional polyrepository Git profile, external VCS adapters, and explicit
rollback. Current dispat implements the polyrepository profile as planning and repository behavior without changing
its published message grammar. It does not execute `rollback(scope)` or accept the adapter/rollback configuration.
Do not use those specification-only examples as runtime commands; the parser can treat the directive as an unknown
type without withdrawing anything.

### Commit configuration changes as chore

A change to dispat configuration maintains the release setup. It is not a change to any package and must not move a
package's version. This covers splitting one large `dispat.yaml` into files by ownership (one per team, space or
package), moving settings between the root file and package files, extracting shared settings into a file that others
extend, and renaming or regrouping scripts. Commit such work as `chore`, which carries bump `none`:

```text
chore: split the release configuration by ownership
```

Do not write `fix(*)` for it. The `*` scope addresses every package in the workspace, so one commit that only moved
configuration gives every package a patch release and a changelog entry for a change none of them contains. An
unscoped `fix:` or `feat:` is wrong for the same reason: a package's own configuration file sits in its folder, so
file ownership selects that package and bumps it. Add no propagation marker and no `Release-As` footer either.

Use the non-releasing type the repository's parser settings give for maintenance when they rename or remap `chore`.
Validate the message with `dispat diagnostics`, and compare `dispat status` before and after the commit: the package
set, versions and channels must be the same. A plan that differs means the reorganization changed the effective
configuration, so correct the configuration instead of accepting the new plan.

When the operator wants a package released together with a configuration change, that is separate release intent:
confirm it and write it as its own unit.

### Choose when dependents release

Releasing a package often also requires releasing the packages that depend on it, especially when they bundle its
code, embed its binary, or ship an application built from it. Determine that project's policy before authoring the
commit. A package scope selects the starting package; propagation describes which dependents (consumers) also need
a release. It follows edges toward consumers, not toward the starting package's own dependencies (providers).

Before choosing `^`, `^^`, or `^+N`:

1. Read recent Git history, including full commit bodies and release records, for comparable changes to the package
   and its consumers. Use `git log --format=full` and path-specific history together: an explicitly scoped release
   directive can address a package without changing files in its folder. Check how prior releases handled consumers.
2. Read the effective dispat configuration, including referenced files, package dependencies, version groups, and
   `parser.propagation.depth`, `bump`, and `kinds`. Check manifests for the actual consumer graph. A configured depth
   can already propagate a commit without a caret, and excluded dependency kinds are not traversed.
3. Read repository instructions, package READMEs, release documentation, and CI/CD workflows for requirements to
   rebuild, republish, or deploy dependents after a provider changes. Use history as evidence; reconcile it with the
   current configuration and documented policy instead of copying an old directive blindly.

| Directive | Reach | Use when |
| --- | --- | --- |
| `^` | Direct consumers, one dependency edge away. | The changed package and its immediate consumers need releases, but consumers further away do not. |
| `^^` | All transitive consumers along eligible dependency edges. | Project policy requires dependent releases through the whole chain, such as a library change that must reach shipped applications. |
| `^+N` (or `+N`) | Consumers up to `N` edges away; replace `N` with a number, for example `^+2`. | The project has a deliberate release boundary after a known number of dependency layers. |
| No directive | The configured default depth; `0` if unset. | That default matches the task's required reach. With depth `0`, this unit adds no consumer releases. |

For a chain where `sdk` depends on `core`, `cli` depends on `sdk`, and `image` depends on `cli`, a change to `core`
with `^` reaches `sdk`; `^+2` reaches `sdk` and `cli`; `^^` reaches all three. In `^+2`, the explicit depth replaces
the caret's implied depth of one. Do not combine `^^` with a finite depth: `^^+2` contradicts its all-consumers intent.
The consumer bump defaults to patch and can be configured or stated separately, for example `^minor+2`.

Keep the scope rule above: use `fix^^: refresh bundled dependency` when file ownership identifies the starting
packages and they share a release record. Use scoped units when the task needs different records or propagation
policies for different packages. If the project normally releases dependents with a provider, preserve that reach
unless the task or documented policy justifies a narrower release.

Validate the message with `dispat diagnostics`, then inspect `dispat status` after the source commit. Check the
whole plan and the exact CI/CD selection: `--package core` does not automatically select every consumer reached by
`^^`. Include the required consumers or use the appropriate space, group, or full-workspace selection. Review holds,
channel constraints, and version-group effects; a directive alone does not guarantee every intended package will
publish. Run the authorized release through CI/CD with the verified selection.

## Build commit tooling around diagnostics

When making an editor integration, commit-message generator, or other tool for dispat commits, use `dispat diagnostics` to check the proposed text. Do not duplicate CCME parsing in the tool or create a temporary commit just to obtain diagnostics.

```sh
dispat diagnostics --config dispat.yaml --log-format json 'fix(core): close the stream'
```

Omit `--config` to check with parser defaults without a repository. An explicit file applies the project's parser settings and normal configuration validation. Pass the message as one literal process argument; do not interpolate generated text into a shell command. Capture the exit status, JSON diagnostics on stdout, and errors on stderr. Exit `0` means no parser errors, `1` means parser or configuration failure, and `2` means invalid usage. Warnings remain visible and need review.

Check `dispat diagnostics --help` for availability on the installed version. Syntax validation does not validate package selection or authorize a release; inspect `dispat status` before proceeding. See the [diagnostics reference](../../packages/docs/docs/cli/diagnostics.md).

## Check source commit messages

When the installed `dispat commit --help` lists authoring flags, stage only the intended files and use
`dispat commit -m "fix(core): close the stream"` to validate the proposed message before Git creates the commit.
A file or editor can supply the message instead. Read the [command reference](../../packages/docs/docs/cli/commit.md)
for supported options. Older dispat versions provide only the per-package release-step command under this name.

Parser errors in any unit reject the source commit; warnings follow the repository's parser policy. Successful syntax
validation does not prove that scopes identify the intended packages or that the release has approval. Inspect the
plan with `dispat status` and keep the CI gates. Do not add `--tag` or `--push` to a source-authoring invocation, and do
not use a standalone release-step command to bypass CI/CD.

## Know the gating boundary

Planning chooses versions before package work starts. An optional sign stage (`autoSign` or `flow.sign`) writes each package's own version first, native `autoVersion` reconciliation and an optional `flow.version` then write the versions taken from providers, and lockfile synchronization follows; together they prepare inputs. The version stage is also called the propagate stage: `autoPropagate` and `flow.propagate` (with `flow.beforePropagate` and `flow.postPropagate`) are the same settings under that name, one spelling per object, and the stage runs and reports under the name its configuration gave it, `propagate` or `version`. Build produces artifacts, and an optional test stage (`flow.test`) checks them before publish. Login authenticates once per configured space. Publish performs external publication. Native records then create the configured tags, changelog, GitHub release, commit, and push. Announce happens after publication.

A package's stages form a graph resolved from its flow (CCME §13.11). Every package has a version stage and a build; `test`, `publish`, `announce` and the stages the flow defines are in the graph where the flow gives them a script or a hook, and a package with no publish stage is recorded once its other stages completed. Name custom stages with verbs such as `lint`, `scan` and `deploy`. A flow key that is no built-in stage or hook defines a stage of that name, with `before<Name>` and `post<Name>` hooks, and a stage entry written as an object (`script`, `label`, `before`, `after`, `parallel`) places its stage: by default the built-in stages form the chain sign, version, syncLock, build, test, publish, the records, announce, and a defined stage sits beside the test; a stage stating `before` or `after` places itself by its constraints and the edges the engine needs (the preparing stages first, the build before the publish), one stating neither keeps its default edge from the stages of the greatest rank below it, and `parallel` only says two stages are unordered. The old prerelease `flow.tests` spelling is refused; use `flow.test` and `test` in constraints. A name that is a built-in stage the package lacks is dropped, so one shared flow stays valid across packages. A nearer level that writes a stage key replaces the whole inherited entry, scripts and constraints alike. Whether a stage gates or observes follows its place: everything the publish does not reach gates before the publication, everything it reaches warns after the records, and what a stage exports reaches only the stages after it in the graph. Read the resolved order from the configuration rather than assuming the default, and expect `dispat status`, `release` and `run` to refuse a configuration no order realises with `E230` (a name that is no stage of the package), `E231` (a cycle) or `E232` (a `parallel` pair the edges relate) before any command runs. See [the order of the stages](../../packages/docs/docs/configuration/spaces.md#the-order-of-the-stages).

| Work | Failure behavior |
| --- | --- |
| `run.beforeAll` | Gates the task graph; the release lock has already been acquired. |
| Package hooks through `postVersion` (the sign frame included), native signing and reconciliation, and lock sync | Gate that package before build. |
| `beforeBuild`, `build`, `postBuild` | Gate that package before publish. |
| `beforeTest`, `test`, `postTest` | Gate that package before publish, after its build. |
| A stage the flow defines, with its `before<Name>` and `post<Name>` hooks, placed before the records | Gates that package where its place puts it. |
| Space `login` | Gates publishes in that space. |
| `beforePublish`, `publish` | Last gating package work. |
| `postPublish`, announce hooks, `announce`, and any stage placed after the records | Warn after a successful publish. |
| `onFail`, `onSkip`, and post-run/commit/push hooks | Warn-only observers. |
| Native records and pushes | Critical after-publish work; failure makes the command fail while preserving the published state. |

Within an active `dispat release`, independent branches of the package graph can continue after a package fails. Consumers may be skipped. A hook named `before...` is not necessarily gating: commit, push, and announce observers occur after publication. Put required artifact and policy checks before `publish` so the publish stage contains only its authorized external action.

Choose the retry policy for each destination before releasing. When a publish response is lost or native records are
missing, reconcile the exact package, version, artifact digest, source revision, and destination outside the publish
script before another workflow run. If the destination does not permit an accepted version to be reused, recover
forward with a new version when the original upload has no dispat record. Verification that remote bytes match is
evidence for the operator's recovery decision. It does not authorize a manual release tag, channel mutation, local
publication, or any bypass of the reviewed CI workflow.

After `publish` succeeds, failure to write a tag, changelog, GitHub record, release commit, or push does not make the package unpublished. Treat the result as published with incomplete recording. See [release steps](../../packages/docs/docs/reference/releasing/steps.md) and [recovery](../../packages/docs/docs/reference/releasing/recovery.md).

## Run a distributed release

This guide uses the current `choreographer` command, `execution.choreographers`, repeatable
`--choreographer` links and `runOnly: choreographer` placement. The removed `worker` command,
`execution.workers`, `execution.role`, `--worker` and `runOnly: worker` spellings must fail with migration
guidance. `dispat run worker` still invokes an ordinary script with that name. Check installed help before
using these settings; a binary from an older release needs its matching guide.

A root `execution` object with a non-empty `choreographers` list makes eligible build, test and custom stages
available to other nodes. The first node is the orchestrator. It also runs ordinary tasks, and it alone advances
canonical task, ledger and release refs, publishes artifacts and writes release records. Choreographers execute
eligible tasks, create their own pending/output/failed Git branches and return signed claim and result requests
over the authenticated non-Git channel. Keep registry and release-write credentials on the orchestrator.
Choreographers need read access to pinned inputs, Git write access for their own pickup refs, and whatever
credentials their own build commands require. Protect canonical and release refs from choreographer credentials at the Git host. Read
[distributed execution](../../packages/docs/docs/distributed-execution.md) before setup.

Distributed orchestrator and choreographer processes currently require Linux or macOS for the persistent weighted
node-slot journal. Windows distributed execution is refused before task effects. Windows local execution without
choreographer links and without explicit shared node capacity remains available.

`--distribution-mode=compilation` is the default. In that mode the orchestrator derives the plan and
graph and initializes one canonical ref for every executable logical task before work starts. Choreographers verify the
signed compiled graph, select compatible ready tasks within their physical capacity, and propose exact claims.
In `interpretation`, each admitted node independently derives and verifies the same plan and graph from pinned
inputs before selecting ready tasks. In `hybrid`, choreographers pick up compiled nonpush commands while the
orchestrator interprets first-only preparation and effect decisions after their exact prerequisites settle. A hybrid
`dispat run` sweep has no first-only segment, so every task is compiled and the sweep runs as compilation does.
Provider publication and recording can unlock a later compiled consumer build; there is no global phase barrier.
Use a mode only when the installed binary advertises it; an unsupported mode must fail before effects. The
orchestrator validates and persists those claims without substituting another task. A mismatch refuses claims. One authoritative claim state and a functioning
orchestrator are required for publication. In hybrid, signed task descriptors bind each segment and its exact
pinned policy. A task containing a native release, ref or receipt mutation is interpreted as a whole unless
the fixed graph already separates it. First-only nonpush preparation may also be interpreted conservatively;
compiling it requires declared write sets and admitted prepared-input identities. Common claim/result/ledger
transactions do not turn an ordinary compiled command into a native effect.

Keep entry, imported, package and space configuration, including every transitive `$ref` target, inside the
captured input closure used for distributed planning. An absolute reference to a live checkout or another
uncaptured path cannot supply pinned policy; move the configuration into a captured repository and reference
that captured file before retrying. A relative spelling must also resolve inside the captured closure. Different
entry files at the same source commit can select different native policies, so preserve the exact `--config`
selection and relevant invocation settings between preview and release. The signed policy identity must bind
that selection as well as the source snapshots.

Set root `runOnly: [choreographer, orchestrator]` when eligible build and validation stages may use choreographers while
publication stays on the orchestrator. Scalar `runOnly: choreographer` and any choreographer publish position are
refused. The orchestrator also prepares native inputs, checks locks and returned artifacts, and runs run-level hooks
and stages after the records. More nodes help only where the graph has ready work and transport overhead leaves
room for a gain. See [stage placement](../../packages/docs/docs/distributed-execution.md#where-a-stage-runs).

For a custom coordination repository, a supported self-hosted Git server in the same data center as the nodes can
reduce latency. Configure each applicable `endpoint` and measure transfer time; the repository holds coordination
state, not a release record. The orchestrator alone advances canonical refs; choreographers create only their own
pending and outcome refs there.

Before a release:

1. Read the entry configuration's `execution.choreographers` links and any repeatable `--choreographer name` or
   `--choreographer name=endpoint` flags. These add nodes for one invocation and do not change the plan digest.
2. Start choreographers with `dispat choreographer` in CI or a cluster workload. A locally started process executes
   authorized tasks with the local machine's credentials.
   A node named in `execution.choreographers` with `lateJoin: true` may start after tasks are running; other named
   choreographers must pass preflight before effects. Set a finite `execution.timeouts.admission` for choreographer-only work.
   In every mode, `execution.maxAttempts` defaults to one total accepted pickup per delegated task. State a
   larger count, up to 64, only when a settled failed command and its hooks may run again safely. A contact-lost
   successor additionally requires `execution.retryAfterUncertainAttempt: true`, which defaults to `false` and
   asserts repeat safety for uncertain external effects. Both settings are signed into the run; neither retries
   native first-node publication. An uncertain successor also requires signed cancellation and its reply grace;
   the old pickup retains its physical lease and capacity charge. Reconcile a lost reply using the same exact
   pickup identity; a reply retry is not a new physical attempt or permission to repeat a command.
   `execution.overlapPublications: true` lets one repository's publication commands run at once on the orchestrator
   while hooks and records stay serial. Enable it only when every publication command of the repository is safe beside
   another; a build input that changed under an overlapping publication fails the run with `E234` after the package
   is published and recorded.
3. Supply the signing secret from a secret store without reading, printing or copying its value. Keep canonical-ref,
   native-release and publication credentials on the orchestrator. Each choreographer's Git credential can write only its own
   pickup refs.
4. Run `dispat status --distribution-mode=<mode>` with the chosen supported `compilation`, `interpretation`
   or `hybrid` mode to inspect the plan before release. Each choreographer must verify
   the signed input and graph identities before claims. A late choreographer needs a signed membership receipt before
   it becomes eligible; a missing reply does not prove its command stopped or free its capacity.
5. Expect `E225` refusal for an unsafe endpoint, absent signing secret, unavailable node, invalid lock bypass or
   unsatisfied platform requirement. Inspect the reported cause; do not bypass the guard.

After a release, read the per-task summary. It separates computation, artifacts, publication and recording: a
completed task is not a released package. A choreographer's result or missing tag does not settle an uncertain publication;
follow the exact identity reconciliation in §19.4 and the [recovery guide](../../packages/docs/docs/reference/releasing/recovery.md).

Treat leftover `dispat-task-*`, `dispat-slot-*` and preflight coordination refs as run state, not release records.
Before deletion, verify their current tips still belong to the run's authenticated chain and no process uses them.
Never write a coordination branch by hand. A task process cannot initiate a nested release (`E226`).

A run is compiled, joined and retired by one dispat release. Keep the orchestrator and every choreographer on the
same release; nodes on different releases refuse the run before any task. Upgrade nodes together between runs. A
release can compile another graph for the same plan, so a newer binary can refuse to retire a sealed run the previous
binary left with `execution: retained release cannot be independently replanned`. Report it and retire that run by
running the same command once with the previous release before upgrading, as
[one release per run](../../packages/docs/docs/distributed-execution.md#one-release-per-run) describes. Never delete
the run's journal or coordination refs to get past the refusal.

`dispat run` uses the same execution pool without release locks or records. Its declared `runArtifacts` are returned
and merged into the orchestrator's checkout. A run with no choreographer link executes locally.

## Respect the release lock

`dispat release` and bare `dispat` use a remote `dispat-release-lock` tag to serialize releases for the repository. During normal work, do not start a second release, push unrelated commits to the release branch, move release tags, delete the lock, or disable locking while a run may be active. Urgent corrections follow the interruption procedure below; the lock is not a reason to let a known-invalid release finish.

Check the configured release remote. For a repository using `origin`:

```sh
git ls-remote --refs origin refs/tags/dispat-release-lock
```

A returned ref can be active or abandoned. An empty result is only a point-in-time observation, and a lookup error proves nothing. dispat's lock acquisition resolves the race.

If a lock appears abandoned, inspect its annotated tag and confirm that the owning process or CI job has ended. Delete it only with authorization for that cleanup. Lock deletion can admit a concurrent publisher and is not routine recovery. See [release locking](../../packages/docs/docs/reference/releasing/release-lock.md).

The lock covers dispat releases, not ordinary Git pushes or other deployment tools. dispat may recover a push that arrives during release by merging it (`W242`) or preserve conflicts on a `release-conflicts/...` branch (`W243`). Review either outcome even if the command exits successfully. If the remote already contains a release tag that the run would overwrite, recovery refuses; update the checkout and plan again.

### Interrupt a release for an urgent correction

If the user identifies incorrect release content, corrects the required scope, requests removal, or otherwise invalidates the revision being released, stop that release immediately. Do not wait for normal completion, defer the correction to a later patch, or treat earlier release authorization as permission to ship the rejected revision. A passing test suite does not override the corrected requirements.

Warn the user when the correction requires interrupting an actual queued or running release: identify the run, explain why it must stop, and note that some outputs may already be published and need reconciliation. Give this brief warning before cancellation when possible; do not delay an urgent stop or turn the warning into another approval request. Local edits or changes that do not invalidate the active release do not by themselves require interruption or a warning.

1. Cancel the exact queued or running workflow through its CI controls immediately. Cancellation and local preparation of the fix do not require the release lock to disappear or another confirmation of the user's instruction.
2. Confirm that the publishing process has stopped, including cancellation finalization. If cancellation is not taking effect, use the CI provider's supported force-cancellation control and report what remains active. Pushing a fix alone does not change the checkout an existing publisher is using.
3. Inspect the destinations, tags, release records and branch. Cancellation can still finish records for an already-published package. Report what shipped; never infer that cancellation undid publication.
4. Apply the urgent correction and any explicitly requested deletion or history repair once the publisher has stopped. Preserve unrelated work and verify remote outcomes. Reuse the user's existing authorization for the specified cleanup. Clear a leftover lock only after verifying its owner has stopped and cleanup is authorized; deleting an active lock does not stop its publisher.
5. Validate the corrected content and recompute the release plan before considering a new CI run. Respect any instruction to stop publishing or keep changes local. Do not automatically restart the cancelled revision or ship an incomplete intermediate patch.

## Recover from failure or interruption

A release is a saga rather than an all-or-nothing transaction. Tags and other configured records let the next plan skip packages already recorded as published and continue with remaining work.

After a failure:

1. Capture the command exit status, diagnostics, package summaries, and CI logs.
2. Identify packages marked published, failed, skipped, cancelled, or held.
3. Inspect local and remote release records.
4. For any publish whose response was lost or whose record is missing, query the registry or destination directly.
5. Repair the cause and rerun status with the same configuration and environment.
6. Retry through the CI/CD release workflow only after resolving ambiguous publications and any stale lock.

Before a retry that can create release commits or revert failed package edits, inspect the selected package folders and configured `commit.include` paths for pre-existing work. Commit or stash only the intended owner's changes through the repository's normal workflow; never let an automatic release commit capture unrelated files.

A nonzero release exit never proves that nothing published. Conversely, a successful remote upload without its dispat record can cause an unsafe duplicate attempt unless the publish script verifies the existing artifact.

On interruption, dispat stops new package work but completes durable records for publishes it knows succeeded, whenever the interrupt arrives, including during `postAll`, a commit or push hook, or the release push. A user hook that is running when the interrupt arrives is stopped and later hooks are skipped. The records get five minutes from the interrupt; a recording that outlasts them is a critical failure. Inspect the final summaries and records rather than inferring state from where the visible log stopped.

Do not manually rewrite tags, force a push, reset files, or invoke standalone record commands as a shortcut unless the recovery procedure specifically requires that action and it is within the authorized task. Standalone `github`, `commit`, `writer`, `replacer`, auto-edit, `install`, and `self-update` commands can mutate local or external state.

## External approval and optional policy tools

dispat itself does not define who may authorize a release. Follow the repository's governance, CI environment protections, branch rules, registry controls, and the user's established authorization. An inspection request does not authorize publishing. A clear request to perform a scoped release remains valid through ordinary pipeline retries and necessary implementation steps unless the scope or consequences materially change. Keep those retries within the CI/CD release path described above.

Some environments add a policy tool that reviews shell commands, including [HOL Guard](https://github.com/hashgraph-online/hol-guard). If one is installed, follow its actual local policy and approval results. Do not assume it exists, claim that it is integrated with dispat, or use helper and standalone commands to route around it. Policy enforcement supplements dispat's release lock and pipeline gates; it does not replace them.

## Final report

For inspection or testing, report:

- installed dispat version and the configuration/root used;
- package selection and release plan, including warnings;
- exact suites and artifact targets exercised;
- skipped checks, platform gaps, and unresolved documentation conflicts;
- whether any files or external state changed.

For a release, also report:

- command exit status and package outcomes;
- packages and versions confirmed published;
- tags, commits, pushes, changelog, and GitHub records created or missing;
- lock cleanup status;
- ambiguous registry outcomes, recovery branches, and required operator action.

Do not describe a repository-wide release as rolled back merely because one package failed. Do not claim an artifact was tested when only source tests or metadata inspection ran. State the limits of the evidence plainly.

## Reference map

- [CLI reference](../../packages/docs/docs/cli/README.md)
- [Configuration](../../packages/docs/docs/configuration/README.md)
- [Go API](../../packages/docs/docs/api.md)
- [Packages](../../packages/docs/docs/configuration/packages.md), [spaces](../../packages/docs/docs/configuration/spaces.md), and [dependencies](../../packages/docs/docs/configuration/dependencies.md)
- [Install](../../packages/docs/docs/getting-started.md#install), [dispat in CI](../../packages/docs/docs/reference/ci.md) and [the install command](../../packages/docs/docs/cli/install.md)
- [Scripts](../../packages/docs/docs/configuration/scripts.md) and [run hooks](../../packages/docs/docs/configuration/run-hooks.md)
- [Environment and script artifacts](../../packages/docs/docs/reference/environment.md)
- [Partial releases](../../packages/docs/docs/reference/releasing/partial-releases.md)
- [Release lock](../../packages/docs/docs/reference/releasing/release-lock.md)
- [Distributed execution](../../packages/docs/docs/distributed-execution.md) and the [`execution` object](../../packages/docs/docs/configuration/execution.md)
- [The choreographer command](../../packages/docs/docs/cli/choreographer.md)
- [Recovery](../../packages/docs/docs/reference/releasing/recovery.md)
- [Diagnostic codes](../../packages/docs/docs/reference/plan-errors.md)
- [CCME specification](https://github.com/yohimik/dispat/blob/specs/ccme-spec/v2.0.0/specs/ccme-spec/SPEC.md)

## Distribution

This guide is versioned independently from the dispat binary. Version `0.0.0` is the unreleased baseline; its first release is `1.0.0` and uses the independent tag `specs/agent-guide/v1.0.0`. Later guide versions do not imply a matching dispat CLI version. The guide is distributed under [MIT](LICENSE).
