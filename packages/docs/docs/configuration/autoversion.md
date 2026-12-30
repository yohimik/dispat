import {DemoScene} from '@site/src/components/DemoScene';

# autoVersion

Use `autoVersion` to update manifest versions and dependency ranges during a release. It runs before any
`flow.version` script, so your script sees the updated files. You do not need a script for the built-in rewriting.

Write this block on a space. You can also write it at the top level to set the default for every space, or on a single
package that needs its own rules. Everything below describes one such block. The block has a second name,
`autoPropagate`; see [Two names for one block](#two-names-for-one-block).

## Choose what to update

The block offers two independent strategies. You can enable either, both, or neither.

The **parsing** strategy is the default. dispat scans your package manifests, matches each declared dependency against
the workspace, and rewrites the declaration to the provider's end-of-run version. A dependency matches by manifest
name, by a name you configure with [`manifestNames`](./packages.md#manifestnames), or by a declared local path like
`file:`, a relative `replace` or `path =`. Set `manifests: none` to turn this off, otherwise dispat uses the planned
version when the provider is releasing successfully and the baseline version otherwise.

The **replacing** strategy uses the `replace` list to do literal find-and-write over files selected by globs. It parses
nothing. Use this for versions no manifest holds, like a Gradle coordinate or a README example, and read more on
[a page of its own](../editing/replacer.md).

Configure both strategies to reconcile manifests first and replace text second. A block using neither strategy still
schedules a version task. This lets a space ask for [`syncLock`](#the-options) and nothing else.

The rewrite is byte-precise, meaning only the version text changes while your formatting, key order, and comments
survive. `go.mod` is the exception: it is written back through Go's standard formatter. The parsing strategy covers
all formats the scanner reads, including `package.json`, `go.mod`, `Cargo.toml`,
`pyproject.toml`, `requirements*.txt`, `composer.json`, `pom.xml`, the .NET project and package files, `pubspec.yaml`,
the Ruby, CocoaPods, Xcode, Android, Gradle and Docker files, and the Unity, Godot, Unreal, Defold and O3DE project
files. A game engine needs no `replace` rule for its own version because files like `project.godot` and
`ProjectSettings/ProjectSettings.asset` are manifests, and you can find the full list in
[Manifest tools](../editing/manifests.md#supported-formats).

The animation below shows a release writing the version into one manifest after another.

<DemoScene name="polyglot" />

A writer never replaces an indirection with a literal. dispat skips a Maven `${property}`, a Cargo
`{ workspace = true }`, an MSBuild `$(Version)`, or an Xcode `$(MARKETING_VERSION)` and leaves them exactly as they are
because the indirection is deliberate. Use `replace` or a `flow.version` script to edit the file where the number
actually lives.

Two details matter when enabling this:

- Reconciliation covers every workspace dependency, including providers released in earlier runs (§9.4 of the
  [commit specification](https://github.com/yohimik/dispat/blob/main/specs/ccme-spec/SPEC.md)). Every releasing package
  in an auto-versioning space gets a version task, even if none of its providers release in the current run.
- A rewriting failure fails the version stage. With `revertOnFail` enabled, dispat rolls the edited folder back.

### Two names for one block

The version stage is also called the propagate stage: it propagates the versions a package takes from its providers
into its files. The block has a name to match, so `autoPropagate` is `autoVersion` with the same options and the same
meaning, and the flow entries have twins too: `flow.propagate`, `flow.beforePropagate` and `flow.postPropagate` are
`flow.version`, `flow.beforeVersion` and `flow.postVersion`.

Each pair is one setting. Write either spelling. A level that states either one replaces what a level above it stated
under the other, so a package's `autoPropagate` replaces the `autoVersion` its space states, and the other way round.
One object that states both spellings of a pair is refused when the configuration loads, because the merge could keep
only one of them. A message about the block names the key you wrote.

The key you wrote also names the stage at runtime. A package whose stage is configured under a propagate key runs it
as `propagate`: `DISPAT_STAGE` carries `propagate`, `beforePropagate` and `postPropagate`, and `DISPAT_FAILED_STAGE`,
the webhook `stage` and `failedStage` fields and the log label carry `propagate`. Under the version keys every one of
them carries `version`, exactly as before. One name is chosen per package, from its effective configuration, in this
order:

1. The stage's own entry: `flow.propagate` gives `propagate`, `flow.version` gives `version`.
2. Without an entry, the native block: `autoPropagate` gives `propagate`, `autoVersion` gives `version`.
3. Without either, the hooks in the order they run: `beforePropagate` or `beforeVersion`, then `postPropagate` or
   `postVersion`.
4. Without any of them, `version`.

A hook spelled under the other name runs under the stage's name. A space that writes `flow.version` and
`flow.beforePropagate` runs the hook as `beforeVersion`. The plan digest carries the chosen name, because a script
reading `DISPAT_STAGE` sees it.

### Picking up providers released without you

When a provider releases alone, its consumers do not move and their manifests keep the old version until each consumer
releases for a reason of its own. That next release's version stage reconciles the range to the provider's current
released version, even though the provider releases nothing in that run. The parsing strategy resolves every declared
provider against the plan. The `syncLock` scripts run after the rewrite, from the package directory.

For Go modules, use `go mod tidy` in each module's `syncLock` script. It updates `go.sum` and can add, remove or
change requirements in `go.mod`. It ignores `go.work`, so it behaves the same with or without a Go workspace and needs
the provider's version to be fetchable either way. When a consumer needs a version published in the same run, declare
its dependency and set `isBuildWaitingPublish: true` on the provider so the provider's publish stage pushes the tag
before the consumer starts its version stage and runs `syncLock`. See [Releasing Go modules](../examples/go.md).

A consumer can also be released without a provider's new version in the same run: where taking it would close a
cycle through `devDependencies`, dispat gives that version up for the run and logs one info line naming the package
and the provider (see [the provider relation](./spaces.md)). The consumer's manifests keep the provider's version from
before the run, and its next release picks up the new one, with `W197`.

You see this pickup as `W197` in the log and in the release commit's manifest diff, but it does not appear in the
consumer's [changelog entry](./records.md#changelog) because the provider's own release already documented the change.
Hold a provider back with the `match` filter or an explicit [`dependencies` range](./dependencies.md) if a consumer
must not pick it up yet. A provider in a
[`versioning: none`](../reference/releasing/versioning.md#packages-that-never-release-none) space or package is never
picked up at all, because it has no released version: the declaration stays as it is written. Run
[`dispat autoversion`](../cli/autoversion.md) to trigger this pickup standalone and reconcile a lagging manifest
without releasing.

## The options

| Key                   | Type             | Default  | Effect                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
|-----------------------|------------------|----------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `enabled`             | bool             | `true`   | Set to false to turn the block off without deleting it. The minimal opt-in block is `{"enabled": true}` because the config loader prunes an empty `{}` object.                                                                                                                                                                                                                                                                                                                                     |
| `manifests`           | string           | `root`   | Sets the parsing strategy's scope to `root` for manifests directly in the package folder, or `all` for every manifest found under it. dispat never enters dot-folders or output folders like `node_modules`, `vendor`, `dist`, and `venv`. Set to `none` to turn the parsing strategy off and leave `replace` and `syncLock` as the whole version stage.                                                                                                                                         |
| `replace`             | array of objects | none     | Configures the replacing strategy to apply literal text replacements to the files your globs select, parsing nothing. Provide `files` (globs relative to the package folder) alongside `find` and `write` templates over `{name}`, `{version}`, `{previous}`, `{provider}`, `{providerVersion}`, and `{providerPrevious}`. A rule naming a provider applies once per provider, and you can read more in [the replacer](../editing/replacer.md).                                                  |
| `kinds`               | array of strings | all four | Restricts rewriting to the named manifest fields. Pass fields like `dependencies`, `devDependencies`, `peerDependencies`, or `optionalDependencies`.                                                                                                                                                                                                                                                                                                                                               |
| `only`                | array of strings | all      | Restricts rewriting to declarations of the named provider packages. Every name must be a discovered package.                                                                                                                                                                                                                                                                                                                                                                                       |
| `nameMatch`           | string           | `exact`  | Controls how a declared name finds its workspace package when no manifest declares that name and no local path matches. Use `exact` to treat these declarations as external dependencies, or `substring` to match them. See the note below the table.                                                                                                                                                                                                                                              |
| `match`               | array of globs   | any      | Rewrites only declared ranges matching one of your globs, like `["workspace:*"]`. This prevents dispat from overriding a range you pinned by hand. The `*` character matches any run of characters including slashes, so `file:*` and `*` both match `file:../core`.                                                                                                                                                                                                                               |
| `range`               | string           | `caret`  | Sets the write policy to `caret` (`^1.2.3`), `tilde` (`~1.2.3`), `exact` (`1.2.3`), a `{version}` template (`>={version}`), or any literal written verbatim (`workspace:*`). Ecosystems with their own version spelling override the keywords, so `go.mod` always receives exact canonical `vX.Y.Z` and Python files always receive `==X.Y.Z`. Templates and literals pass through everywhere.                                                                                                     |
| `writeVersion`        | bool             | `true`   | Writes the package's own new version into its manifest's version field (§12.4). This applies to the package's **root** manifests only. A nested manifest like an example or fixture keeps its own version even under `manifests: all`. When the package's [`autoSign`](./autosign.md) is enabled, the sign stage owns the own version: the default is `false`, and an explicit `true` is refused because it would ask two stages to write one field.                                                  |
| `syncLock`            | array of names   | none     | Runs script names inside the package folder after files reconcile and before the build, resolving per package like every other name (see [script sequences](./scripts.md)). Use this for scripts like `npm install` so lock files follow the manifests, though dispat skips this for a package whose version stage changed nothing unless you configure neither strategy. List a repo root lock file under [`commit.include`](./records.md#commit) so the release commit carries it, which is optional for npm and Yarn workspaces but unavoidable for pnpm. With release commits and `commit.include` paths in a single repository, when a package that ran its version stage does not publish, each published package's `syncLock` scripts run a second time before the release commit, with that package listed at its previous version, so keep them safe to repeat; see [Shared files of the release commit](../reference/releasing/recovery.md#shared-files-of-the-release-commit). |
| `syncLockConcurrency` | int              | `1`      | Caps simultaneously running `syncLock` scripts across the run. Shared lock files corrupt under parallel writers, which is why the default is serial. The smallest configured value wins when spaces disagree.                                                                                                                                                                                                                                                                                      |

Set `nameMatch: substring` to match a declared name when its last `/`- or `:`-separated segment equals a package's
folder name. A package named `app` matches `@core/app`, `com.acme:app`, or a bare `app` line, even when the `app`
package has no parseable manifest of its own. You must opt in because it can false-positive, like matching a
third-party `@types/app` to your `app` package.

```yaml
spaces:
  js:
    path: packages
    autoVersion:
      match: [ "workspace:*" ]      # only ranges the workspace manages
      range: caret                # write ^<new version>
      syncLock: [ npm-install ]
scripts:
  npm-install: npm install --package-lock-only
  # pnpm's equivalent, resolving into pnpm-lock.yaml without touching
  # node_modules:
  pnpm-lock: pnpm install --lockfile-only --no-frozen-lockfile
```

Run [`dispat autoversion`](../cli/autoversion.md) to call the same reconciliation outside a release. Pass flags like
`--manifests none` to turn the parsing strategy off, or `--no-replace` to skip the rules. Call this in a custom flow to
reconcile exactly when you need, so the version stage later finds nothing left to rewrite.

Three shapes cover most repositories:

```yaml
scripts:
  npm-install: npm install --package-lock-only
  go-mod-tidy: go mod tidy
spaces:
  js:                            # manifests dispat can parse
    path: packages
    autoVersion:
      match: [ "workspace:*" ]
      syncLock: [ npm-install ]

  android:                       # nothing here parses as a manifest
    path: modules
    autoVersion:
      manifests: none
      replace:
        - files: [ "*.gradle" ]
          find:  "com.acme:{provider}:{providerPrevious}"
          write: "com.acme:{provider}:{providerVersion}"

  go:                            # tidy only, with manifest rewriting disabled
    path: services
    autoVersion:
      manifests: none
      syncLock: [ go-mod-tidy ]
```

## Understanding rewrite warnings

| Code | What happened |
|------|---------------|
| `W192` | The manifest's own version disagreed with the baseline. dispat replaced it with the computed version. With [`autoSign`](./autosign.md) enabled, this warning comes from the sign stage. |
| `W197` | A dependency range caught up to a provider released in an earlier run. |
| `W203` | A stable release now depends on a prerelease provider. |
| `W221` | A rewritten dependency has no configured `dependencies` edge. Nothing orders this package after the provider, so the written version assumes an in-flight publish will succeed. Run `dispat compute` to derive the missing edge. |

The replacing strategy raises `W197` and `W203` on the same terms, plus `W222` when a replace rule finds its text in
none of the selected files. This usually means a mistyped template or a stale glob. Re-running a release does not
trigger this warning because dispat checks if the file already reads the way the rule wants before deciding the rule is
stale.
