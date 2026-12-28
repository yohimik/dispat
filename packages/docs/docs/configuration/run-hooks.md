# Run-level hooks

Use the top-level `run` object for checks and notifications that should happen once per release run. Its seven hooks
execute in the **monorepo root**. A fleet runs each repository's hooks in that repository's root, as
[In a fleet](#in-a-fleet) describes. An unconfigured hook does nothing:

```yaml
run:
  beforeAll: check-preconditions
  postAll: notify
```

| Hook               | Runs                                                                              |
|--------------------|-----------------------------------------------------------------------------------|
| `run.beforeAll`    | Once, after planning and verification, before the task graph starts.              |
| `run.postAll`      | Once, after the whole task graph finishes, even when nothing released.            |
| `run.beforeCommit` | Before a release record commit or a fleet commit.                                 |
| `run.afterCommit`  | After the commit succeeds.                                                        |
| `run.postCommit`   | After the commit. During a source release, after its tag is written.              |
| `run.beforePush`   | Before the push. `commit.push` mode only.                                         |
| `run.afterPush`    | After the push succeeded.                                                         |

`run.beforeAll` is the one **gating** run hook. It fires before any release work begins. A failure aborts the run with
exit `1` before dispat builds, publishes, or tags anything. Every other run hook only **warns** on failure. These run
after the work they observe, so dispat executes every command in the sequence even if an earlier one fails. The "after"
hooks only run when their bracketed operation succeeds.

All seven hooks receive `DISPAT_STAGE` naming the hook and the
[workspace listing](../reference/environment.md#workspace-data). `run.postAll` and later hooks also receive the
[run outcome listing](../reference/environment.md#run-outcome-data). This data reports which packages published,
failed, were skipped, or were never planned to release. `run.beforeAll` fires before any outcome exists.

## Release and step commands {#they-belong-to-dispat-release}

A regular `dispat release` runs the hooks for the operations it performs. The single-repository
[step commands](../reference/releasing/steps.md) have no run hooks. In a centrally configured fleet, a standalone
`dispat commit` runs the configured commit and push hooks for the operations it performs. For that step,
`run.postCommit` runs before any requested release tag is written.

When your script calls a step command, put any checks or notifications directly before and after it. For example:

```yaml
scripts:
  notify-before: ./notify.sh starting
  commit: dispat commit --tag --push
  notify-after: ./notify.sh done
spaces:
  libs:
    flow:
      beforePublish: [notify-before, commit, notify-after]
```

The `run` hooks stay separate because they execute once per run. In contrast, `flow.beforePublish` executes **per
package**, and nesting step commands there is a [recommended pattern](../reference/releasing/steps.md). The same
step-command rules apply when called from a flow.

## In a fleet

In a [control repository](../control-repository.md) or a [linked fleet](../choreographed-repositories.md), every
repository keeps its own `run` hooks, and each one runs in the root of the repository that declares it:

- `run.beforeAll` runs first for the repository the run started in, then for every other repository with its own
  configuration, in repository-name order. A failure in any of them stops the run before release work begins.
- `run.postAll` runs for every other repository in repository-name order, then for the repository the run started in.
- The commit and push hooks bracket each repository's own records, in that repository's checkout and from the
  configuration that governs it: around each source release commit, each fleet-link settlement and the control
  checkpoint. After an ordinary source release commit, `run.postCommit` sees the source release tag. A fleet-link
  settlement or control checkpoint also runs `run.postCommit` for its untagged commit.
- They run only around a commit or a push dispat attempts. A tag-only repository runs no commit hooks, a control
  checkpoint that no source release moved is not attempted and runs none, and a tag push alone runs no push hooks,
  as in a single repository.

## The branch guard

Configure `run.allowBranch` to guard your releases. A release run refuses to start unless your checked-out branch
matches one of your listed patterns:

```yaml
run:
  allowBranch: [main, release/*]
```

A run from `main` passes this guard. A run from `feature/tryout` stops with exit `1` and prints a message naming both
the branch and the patterns. In a single repository, it stops before verification, hooks or release work.

A `*` matches any run of characters, including separators. This means `release/*` matches `release/v2/hotfix`. A
detached HEAD has no branch name, so in a single repository it matches nothing, even a pattern as broad as `*`.

For a detached fleet checkout with `run.allowBranch` configured, the guard checks `commit.branch` and refuses if it
is missing or does not match. Once the plan is known, the guard checks the fleet entry even if it has no planned
records, plus every repository the plan records in. This happens before hooks or builds. When preflight reaches the
aggregate record policy check, its refusal names all repositories that failed that check. Earlier head or push-branch
verification can refuse separately. On refusal, dispat attempts to return the acquired release locks.

The guard restricts releasing, not looking. Read-only commands like `status`, `preview`, and `compute` work on any
branch. The [step commands](../reference/releasing/steps.md) are also unguarded so they can be used inside a release
stage that this guard has already cleared.

Leave the list unset to release from any branch. This is the default behavior. It suits single-branch repositories and
disposable clones.

### Releasing from a stale checkout

A second guard needs no configuration. When you set the finalize phase to push ([`commit.push`](./records.md#commit)),
dispat checks your checkout against the remote branch. It refuses to run if your local branch is behind:

```console
$ dispat
ERR refusing to release  error="the checkout is behind origin/main; pull before releasing"
```

dispat computes the plan from local tags. If someone else has released since you last updated the checkout, that plan
could reuse an existing version. The early check catches this before building, publishing, and tagging, rather than
waiting for the final push to fail.

Run `git pull` and try again. dispat ignores this check for a new branch the remote does not have yet and for a
detached source of a control repository. A detached peer of a linked fleet is compared with its `commit.branch`, or
the roster's `branch`, and a stale one is refused with `dispat compute --init` as the remedy. A single repository never reaches it from a detached HEAD: a release that pushes refuses
one with [`E337`](../reference/plan-errors.md#polyrepository-snapshot-and-recording-diagnostics) before it takes the
lock. The check uses `ls-remote`. Set `commit.verify: false` to turn off this check if your remote rejects `ls-remote`
but accepts pushes.
