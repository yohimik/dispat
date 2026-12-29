import {DemoScene} from '@site/src/components/DemoScene';

# A single package, no monorepo

You need one entry under `packages` to release a single project. There is no need to define a space.

Choose the layout that matches your repository: a root manifest with code in `src/`, a manifest inside a package
folder, or the [whole repository as one package](#the-repository-itself-as-the-package). The examples below use npm;
the build and publish commands can be replaced with your own tools.

## One root manifest

Install dispat once with `npm install --save-dev @dispat/bin` and commit the npm lockfile. Follow
[npm installation](../getting-started.md#install-with-npm) if your package manager requires installation-script approval.

```text
project/
  package.json             # your package, scripts, and @dispat/bin devDependency
  package-lock.json
  dispat.yaml
  CHANGELOG.md             # created by release recording
  src/
    index.js
```

The source folder needs no manifest of its own. Save this configuration at the repository root:

```yaml title="dispat.yaml"
scripts:
  version: cd .. && npm version "$DISPAT_NEW_VERSION" --no-git-tag-version --ignore-scripts --allow-same-version
  tests: cd .. && npm test
  build: cd .. && npm run build
  publish: cd .. && npm publish --access public

packages:
  app:
    path: src
    tagFormat: v{version}
    changelog:
      enabled: true
      file: ../CHANGELOG.md
    autoVersion:
      enabled: true
      manifests: none
    flow:
      version: version
      beforeBuild: tests
      build: build
      publish: publish

commit:
  enabled: true
  include: [package.json, package-lock.json, CHANGELOG.md]
```

Use `path: lib` instead for a root-level `lib/` folder. Scripts start inside that folder, and `cd ..` selects the root
manifest for every npm command. Keep your actual test and build scripts; omit the build script and its flow entry if
you publish directly from source. Keep the manifest publishable and select the shipped files with its `files` field.
A private application can use its deployment command in the publish stage instead.

The version stage updates `package.json` and its existing npm lockfile. It skips npm's version lifecycle scripts and
Git commit/tag creation, leaving release recording to dispat. `autoVersion.enabled` schedules the version stage;
`manifests: none` disables native manifest scanning. Keep this block so a direct release runs `flow.version`.
`compute` does not discover the parent manifest.

Each new package starts versioning from `0.0.0`. You choose how it first releases through its commits:

| Commit | First version |
| --- | --- |
| `fix(app): handle empty input` | `0.0.1` |
| `feat(app): add the first feature` | `0.1.0` |
| `feat(app)!: release the first stable API` | `1.0.0` |
| `feat(app)%beta: try the first feature` | `0.1.0-beta.0` |
| `feat(app)%beta!: try the first stable API` | `1.0.0-beta.0` |

These examples are alternatives for a new package with no earlier release tags. An unscoped `feat!: ...` also
selects `1.0.0` when its changed files belong to the source folder. For a beta release, add `--tag beta` to the npm
publish command so it publishes on the matching npm dist-tag. See [Channels and prereleases](../reference/commits.md#channels-and-prereleases)
for continuing a prerelease or graduating it to stable.

Once the package has a release tag, that tag supplies the baseline for subsequent versions. When adopting an already
published package, preserve its existing `tagFormat` and history; see [Adopting dispat](./adopting.md).

Commit the setup, then inspect the release from the repository root:

```sh
npm exec -- dispat status
npm exec -- dispat preview
```

An unscoped `fix: handle empty input` counts when it changes `src/`. Use `fix(app): update runtime dependencies` for a
release change confined to the root manifest, lockfile, tests, or other files outside `src/`. The scope is the dispat
key `app`, even when the npm name differs. Files outside the package folder do not gain change ownership through
`commit.include`; that list controls release-commit staging. See [What counts as a change](../configuration/change-scope.md).

`changelog.file` is relative to the package folder: `../CHANGELOG.md` writes at the repository root for both `src/`
and `lib/`. The file is created on the first release if absent, and new entries are prepended while existing history
is preserved. Add the root-relative `CHANGELOG.md` to `commit.include` so the release commit and its tag include the
notes alongside `package.json` and `package-lock.json`. Without that include, a file outside the source folder is not
staged automatically. See [Changelog configuration](../configuration/records.md#changelog).

Run actual releases through
[CI](../reference/ci.md), with npm authentication and Git permissions for your destination. These npm publish commands
target stable releases; add your intended npm dist-tag when releasing prereleases.

If versioning succeeds and a later stage fails, inspect the root manifest and lockfile before retrying.
`revertOnFail` restores the configured package folder, not these parent files. The version command accepts the same
planned version on retry, but existing release-input edits must still be resolved before dispat's clean-path check
allows another run. Use a fresh CI checkout of the reviewed revision for a retry after a failure before publication;
after any accepted publication, reconcile its records first as described below.

## A manifest inside the package folder

If your manifest already lives beside the code in a subfolder, commands can run there directly:

```yaml title="dispat.yaml"
scripts:
  build: npm ci && npm run build
  publish: npm publish --access public

packages:
  app:
    path: src
    flow: {build: build, publish: publish}
```

Here, scripts run beside the manifest and the changelog is written in the same folder. Keep the dispat configuration
at the repository root; release tags still belong to the repository.

Write commits scoped with the package name to drive releases. A commit with no scope also counts when it touches files
inside the folder. Watch how dispat handles a new feature:

```console
$ git commit -m "feat(app): first version"
$ dispat status
09:31:07 INF ● changed bump=minor channel=stable dueToProviders=[] ownCommits=1 package=app reason=direct space=app version="0.0.0 -> 0.1.0"
09:31:07 INF release plan ready held=0 packages=1 releasing=1
```

A release of this configuration leaves two records: the `app@0.1.0` tag and the entry in `src/CHANGELOG.md`. It
creates no GitHub release, because a package opts into one by exporting `DISPAT_EXPORT_GITHUB` from a script, or through
[`github.allPackages`](../configuration/records.md#github). The animation below runs this configuration.

<DemoScene name="single" />

Channels, changelogs, GitHub releases, hooks and `dispat run` also work with one package. To release a second
deliverable later, add another entry or a space and declare any dependency between them.

## The repository itself as the package

Use `path: .` when the package is the whole repository. Scripts then run at the root, beside the manifest and
changelog:

```yaml title="dispat.yaml"
scripts:
  version: npm version "$DISPAT_NEW_VERSION" --no-git-tag-version --ignore-scripts --allow-same-version
  build: npm run build
  publish: npm publish --access public

packages:
  app:
    path: .
    tagFormat: v{version}
    changelog:
      enabled: true
    flow:
      version: version
      build: build
      publish: publish

commit:
  enabled: true
```

Scripts run in the repository root, `CHANGELOG.md` is written there, and `commit.include` is unnecessary because the
manifest and the lockfile are already inside the package. The release commit covers the whole repository, so release
from a clean checkout. Two settings are refused for a package rooted this way: `revertOnFail`, which would discard
every local change in the tree, and a `buildArtifacts` root holding another package's folder. See
[The repository as the package](../configuration/packages.md#the-repository-as-the-package).

## When it grows

When you add another package, keep the existing package's name, path and tag format. Its published tags continue to
supply its version baseline. [From one package to many](./one-to-many.md) walks through adding a CLI, container,
documentation site and marketing site to an existing library.

## One package can still have a partial release

A single npm package may also publish a binary archive, a GitHub release and a documentation site. Count those
external writes when designing recovery. Preserve the exact source revision and artifact identity across publication
and recording; updating the checkout after a build can associate release records with code that was never built.

dispat records a successful package publish with a tag and uses that record when planning a retry. Already completed
uploads stay in place. There is no transaction that can undo a release across npm, GitHub and a website, so each
publisher needs a way to check what happened before it retries.

| Where the run stops | Integration requirement |
|---|---|
| Before an upload | Retry after fixing the build or publisher. |
| After the registry accepted the version but before its completion was recorded | Reconcile that exact version and artifact outside the publish command before retrying. |
| Between two destinations inside one publish script | Reconcile each destination before a retry, or model independently recoverable deliverables as explicit packages. |
| After a tag exists but a separate announcement or document deployment failed | Give that operation an explicit retry path; the tag alone is not its delivery receipt. |

## Write release notes with the change

For a commit changing only this package, an unscoped message can derive its package from the changed path:

```text
fix: handle empty input without throwing

Return an empty result when no records are supplied.
```

Run `dispat status` and `dispat preview --changelog --github` to inspect the planned version and rendered notes.
The description and body supply the prose; a separate per-change release-intent file is unnecessary. Keep the reviewed
message when squash-merging. Issue and PR discussion comments are not release input.

For the root-manifest layout above, scope changes outside the source folder with `app` when they should release it.

## Correct a pending note

Add a later commit with `Edits: <original-commit-sha>` to replace an unreleased record without rebasing shared history.
The original Git message stays unchanged. Once the record has shipped, publish a new correction instead. See
[the editing example](./npm.md#edit-pending-notes-without-rewriting-shared-history) and
[correction rules](../reference/corrections.md).
