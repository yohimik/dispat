# Script sequences

Define a name in `scripts` and use it in a stage, hook or command. A name can bind one shell command, a list of commands to run in order, or a group of named scripts.

## Where script names are resolved

For a `flow` entry, dispat resolves the script name for the package whose stage is running.

It checks the closest level first: the package's `scripts`, then its space's, then the file's. If a `flow` name is
missing from all three levels, dispat rejects the config with an error naming that package. This catches a script
defined only in some *other* space or package.

The `run` hooks are different. They execute once at the repository root with no package involved, so they only ever see
the file's `scripts`.

## Script groups

```yaml
scripts:
  unit: [make fixtures, ./test.sh]
  lint: ./lint.sh
  checks: { group: [unit, lint] }
```

The list under `unit` contains commands. The list under `group` contains script names. A group needs at least two distinct names, matched without regard to case. Each member resolves to a command or a list of commands. Groups cannot contain other groups.

Use the same object in JSON, YAML or TOML at the root, in a space entry, in the space’s folder configuration or in a package. A nearer definition replaces the whole entry. A package that inherits `checks` can redefine just `lint`, and the inherited group uses that package’s definition. Dispat resolves member names when the group is used. A flow entry, hook or `syncLock` checks each reference in its usual scope. Root hooks see root definitions. `dispat exec` uses its ordinary missing-script rule for each member. `dispat run` selects members across packages as described in [Run a script group](../cli/run.md#run-a-script-group). `compute --write` preserves the group object and member order.

A scripts group accepts `group` and `settle` and rejects `before` and `after`. Omitting `settle` or setting it to `null` selects `all`. Inline group fields with a null value are treated as absent, including in grouped login. Stage placement belongs to the flow stage.

A script group may use any valid script name, including a built-in stage or hook name. This defines a group called `test` and uses it inside the built-in test stage.

```yaml
scripts:
  test: { group: ["test:unit", "test:integration"] }
  "test:unit": "npm run unit"
  "test:integration": "npm run integration"
flow:
  test: test
```

`dispat run test` runs the group in selected packages that provide it. With `flow.test: test`, the test stage keeps its label, place and gates and runs its stage hooks once. [Mined release stages](mining.md#choose-where-work-runs) can run hooks once per partition.

In this version, Dispat refuses a release stage with a grouped command or hook on bonded mining, so use an ordered array or choose a non-bonded placement.

## Execution order and failures

A stage or hook can name one script or a list of scripts. An array runs its entries in order under the caller’s sequence and failure rules. Wherever you use a group, including in `dispat exec`, hooks, login and `autoVersion.syncLock`, members can start together when slots are available. With one slot they start one at a time in declaration order. For `autoVersion.syncLock`, `syncLockConcurrency` limits how many members can run together. It defaults to `1`, so members run one at a time unless you raise it. A distributed release task can overlap members only within the width it has reserved. Coordinate writes to shared files such as a lockfile in your scripts.

Each member stops at its first failed command, even in a warning-only hook. The default rule follows JavaScript’s `Promise.all`: the first member failure settles the group as failed, and the group passes only when every member passes. A group never stops or skips a selected member, even if it has not started yet and even in `publish`. If dispat cannot confirm that a command’s processes have stopped, one exception applies within that release frame — queued members do not start and running members do not start their next command. Every local member runs in the working directory a single script would use. Settlement fixes only the group’s result. Members can see each other’s file writes as they happen, and late members keep writing to the same directory while subsequent work runs. If members write the same path, coordinate those writes in the scripts. Dispat applies no group file merge or conflict check. In a release gate, use a sequence (an array of scripts) when a later command must not start after an earlier one fails. A failure reported after group settlement is a warning. The invocation waits for member work to finish and retains the settled result. In `publish`, a later upload can therefore start after an earlier member fails. A verified upload can lead to adoption of the package as published even though the group failed. [Publish group and sequence example](./spaces.md#publish)

Inside a release stage, settlement can make its next script span, hooks or failure handling eligible. The next stage starts only after the current task returns and its late members have ended. `race` and `any` decide an outcome early and do not shorten the release by letting the next stage start early.

For `beforeBuild: [prepare, checks, finish]`, `prepare` runs before `checks`. If `make fixtures` fails, `./test.sh` is skipped and `lint` still runs. The enclosing sequence applies its own failure rule when `checks` settles.

- **Release gates** stop the sequence at a failed command or group. In the example, `finish` is skipped and the package fails. A failed run-level `beforeAll` stops the run.
- **Warning-only sequences** log the failure and continue. With `postPublish: [prepare, checks, finish]`, the same failure still skips `./test.sh`, and both `lint` and `finish` remain eligible under the ordinary schedule. The same outer rule applies to the announce frame, `onFail`, `onSkip` and the run-level hooks after `beforeAll`.

For local scripts, pass arguments after `--` with `dispat run` or `dispat exec`. For a group running locally, they go to the last command of each member. Miner tasks cannot include unpublished command-line arguments. Release stages run the commands declared in configuration. An ordinary script can use `flow: { build: release }` to run `release` as the build stage. Its commands run in order and stop on failure. [Passing arguments with run](../cli/run.md#passing-arguments-to-the-script) · [Passing arguments with exec](../cli/exec.md#passing-arguments-to-the-script)

## Choosing a settlement rule

Add `settle: all`, `settle: any` or `settle: race` to a script group. `all` is the default when you omit the key or set it to `null`. `compute --write` preserves an explicit mode and omits a null value. A nearer group declaration with no `settle` uses `all`.

| Rule | When the group settles |
| --- | --- |
| `all` (`Promise.all`) | On the first failure, or after every member passes |
| `any` (`Promise.any`) | On the first success, or after every member fails |
| `race` (`Promise.race`) | On the first member outcome, success or failure |

Use `dispat run test --settle race` or `dispat exec test --settle any` to override the configured rule for one invocation. A valid override has no effect on a command or command list. None of these JavaScript-style rules stops or skips a member, including in `publish`. Local files remain live in the shared directory after settlement. An upload may start after a group failure, and the package can still be adopted as published. Use a sequence (an array of scripts) if a later command must be blocked by an earlier failure. [Group output examples](../cli/run.md#group-output-examples)

## One name, several commands

An ordinary script binds one command or an array of commands to run **in order**.

```yaml
scripts:
  build: "npm run build"        # one command, which is what most scripts are
  release:                      # several, run in the order written
    - npm ci
    - npm run build
    - npm run bundle
```

Referencing a script runs all of its commands. In this example, `flow: {build: release}` runs the three commands as the
build stage. If a `flow` entry names two scripts, dispat runs all commands from the first, then all commands from the
second.

The stage or hook determines how failures are handled: release-gating sequences stop at the first failure; warn-only
hooks log the failure and continue.

These commands are separate invocations of the [configured shell](./README.md#top-level-options). dispat does not join
them into one string. Three things follow from this:

- **Each command reaches the shell exactly as it was written.** dispat inserts nothing between them, so a command
  carrying `&&`, a trailing comment or a `;` means what it would mean on its own line.
- **No shell state carries between them.** A `cd`, an `export` or a `set -e` in one command does not reach the next.
  Every command starts in the package folder with the same environment. A sequence that genuinely needs one shell is
  still one command, so write the `&&` yourself.
- **Every command is reported on its own.** A failure names the command that failed rather than the whole string.

An entry that binds no command at all (`build: []`, or `build: ""`) is a config error. It is not a way to switch off an
inherited name. Redefining a name at a nearer level replaces what it binds **whole**.

A package restating a two-command script as one command gets one command, not a merge of the two.
