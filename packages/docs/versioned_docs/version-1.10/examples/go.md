# Releasing Go modules

Release each Go module by pushing its Git tag during its publish stage. A consumer in the same release can then
resolve the provider's new version before it runs `go mod tidy` or tests. The configuration works whether or not
the repository uses a Go workspace. First
[choose how tests resolve sibling modules](#choose-how-tests-resolve-sibling-modules).

## The layout

In the `github.com/acme/monorepo` repository, each release package has its own `go.mod`.

```text
packages/core/go.mod      module github.com/acme/monorepo/packages/core
services/api/go.mod       module github.com/acme/monorepo/services/api
go.work                   optional: use ./packages/core and ./services/api
dispat.json
```

The `api` module imports `core` and already requires a published version, such as
`require github.com/acme/monorepo/packages/core v1.2.0`.

## Choose how tests resolve sibling modules

Go supports two ways to build `api`. Both release with the same configuration below; only the test script differs.

**With a workspace.** A `go.work` file at the repository root lists both modules. The go command uses it whenever it
finds one in the current directory or a parent, unless `GOWORK=off` is set. See Go's
[workspaces reference](https://go.dev/ref/mod#workspaces).

- `go test ./...` in `services/api` builds against the `core` folder in the checkout, not the version `api` requires.
  It does not fetch `core` or need a `go.sum` line for it, so it passes even when that version is not published yet.
- Other modules are selected across every workspace module's requirements. `api` can be tested with a newer
  third-party module than its own `go.mod` requires, when `core` requires the newer one.
- Choose it to test every commit across modules from the checkout, before anything is tagged. A passing workspace
  test does not prove that `api` works with the published `core` it requires.

**Without a workspace.** The repository has no `go.work`, or the scripts set `GOWORK=off`, which is needed only when a
`go.work` file exists in the repository or above it.

- `go test ./...` builds against the versions in `api`'s `go.mod`, fetched through the module proxy or Git and checked
  against `go.sum`. This is what a consumer of `api` gets.
- A change in `core` reaches `api`'s tests only after `core` is tagged and `api` requires the new version.
- Choose it when tests must exercise the published dependency graph.

Some repositories combine the two: a workspace for everyday tests, and a `GOWORK=off` test in the release flow. See
[Use both](#use-both).

In both cases `go mod tidy` reads the module's own `go.mod` and ignores `go.work`. It fetches the required provider
version and updates the module's `go.mod` and `go.sum`, so the provider's tag must be pushed before the consumer runs
it. Running it without a workspace with `GOWORK=off` gives the same result.

## The configuration

With `commit.enabled` and `commit.push` alone, the release commit and tags are pushed during finalization, after
consumer builds have run. Go needs the provider's tag earlier, for `go mod tidy`. Put the changelog and commit scripts
in `flow.publish` to commit, tag and push the provider during the run.

```json title="dispat.json"
{
  "concurrency": [0, 1],
  "isBuildWaitingPublish": true,
  "scripts": {
    "test": "go test ./...",
    "go-mod-tidy": "go mod tidy",
    "changelog": "dispat changelog",
    "commit": "dispat commit --tag --push"
  },
  "flow": {
    "build": "test",
    "publish": ["changelog", "commit"]
  },
  "autoVersion": {"enabled": true, "syncLock": ["go-mod-tidy"]},
  "changelog": {"enabled": true},
  "commit": {"enabled": true, "push": true},
  "spaces": {
    "libs": {
      "path": "packages",
      "tagFormat": "packages/{name}/v{version}"
    },
    "services": {
      "path": "services",
      "tagFormat": "services/{name}/v{version}"
    }
  },
  "dependencies": {"api": ["core"]}
}
```

With a workspace, keep the scripts as shown. Without one, write the test script as
`"test": "GOWORK=off go test ./..."` if a `go.work` file could be found; `go-mod-tidy` stays the same.

Run `dispat release` from the repository root in a single checkout with a Git author configured and permission to
push the release branch and tags. Use a Go toolchain that supports workspaces and `GOWORK` (Go 1.18 or later). The
publish budget of one serializes the stages that commit, tag and push in that checkout.

1. For each releasing module, dispat reconciles its existing `require` versions. If that rewrite changes the manifest,
   `autoVersion.syncLock` runs `go mod tidy` in the module's own directory before `go test ./...`. This updates
   `go.sum` and can adjust requirements in `go.mod`, for example raising a third-party module that the new `core`
   requires. The release commit carries both files.
2. Each publish stage writes the changelog, then commits the module changes, creates the release tag and pushes it.
   In dispat 1.10, `dispat changelog` fails the publish stage if it cannot write the entry.
3. When both modules release, the `api` → `core` edge and `isBuildWaitingPublish: true` on the provider make `api`
   wait for `core` to publish before starting its version stage, `syncLock` and tests. Both spaces inherit the setting
   from the root, so it also applies when a service is a provider. Go must be able to resolve the pushed version
   through the release runner's configured proxy or direct Git access. This holds with a workspace too, because
   `go mod tidy` does not use it.

Without the publish-stage push and the wait, `api`'s `go mod tidy` stops with `unknown revision` for the provider's
tag, with or without a workspace. Do not drop `go mod tidy` to avoid that: `go.sum` would keep the old provider's
lines, and a build without a workspace fails with `missing go.sum entry`. A workspace build does not notice.

A workspace build can also record checksums that no module's `go.sum` holds in `go.work.sum` at the repository root.
That file is outside every package folder. If you commit it and a release step changes it, list it in
[`commit.include`](../configuration/records.md#commit).

### Use both

To test the checkout in everyday CI and the published graph during the release, keep the workspace test as the build
script and add a test without the workspace before the build:

```json title="dispat.json (additions)"
{
  "scripts": {
    "release-test": "GOWORK=off go test ./..."
  },
  "flow": {
    "beforeBuild": "release-test"
  }
}
```

`dispat run test` tests the checkout. In a release, `release-test` runs after `syncLock`, against the provider tags
pushed earlier in the run.

## The tag format matters here

The tag prefix matches the module's directory relative to the repository root. For example, Go looks for
`packages/core/v1.3.0` for `core` and `services/api/v1.0.0` for `api`. See Go's
[guide to module source layouts](https://go.dev/doc/modules/managing-source).

## Letting dispat read the graph

The configuration already declares the edge. For a repository where the edge is missing, run
[`dispat compute --write`](../cli/compute.md) to add it from the `require` in `services/api/go.mod`.
Use `dispat status` to review the release plan before running the release.

## What dispat reads and writes

The scanner reads the module path as the name, every `require` as a dependency, and a relative `replace` as a link to a
folder. A `go.mod` file declares no version of its own. This is why the identity line below carries no `@version`:

```console
$ dispat scanner
packages/core/go.mod  gomod  github.com/acme/monorepo/packages/core
services/api/go.mod  gomod  github.com/acme/monorepo/services/api
  dependencies  github.com/acme/monorepo/packages/core  v1.2.0
  dependencies  github.com/go-chi/chi/v5                 v5.1.0
2 manifest(s), 2 dependency declaration(s)
```

dispat writes through the same module parser the go tool uses. A `require` block keeps its grouping and its comments:

```console
$ dispat writer services/api/go.mod --set github.com/acme/monorepo/packages/core=v1.3.0
services/api/go.mod
  applied  dependencies  github.com/acme/monorepo/packages/core  v1.3.0
1 manifest(s): 1 applied, 0 skipped, 0 missing
```

`go.mod` uses exact versions, so even a `caret` or `tilde` policy writes `vX.Y.Z`. dispat updates existing requirements.
Use `go get` to add a new one and update `go.sum`.

## Building against the working tree

A [workspace](#choose-how-tests-resolve-sibling-modules) builds against the checkout without editing any
`go.mod`. Without a workspace, use local `replace` directives instead.

Write a `replace` directive to compile a service against the copy of the library next door rather than a published
version, and take it away again afterwards. Run [`dispat autowriter`](../editing/autowriter.md) to do both across every
package the plan covers:

```json title="dispat.json (the link bracket)"
{
  "scripts": {
    "link": "dispat autowriter --since all --sync-lock=false --link-local",
    "unlink": "dispat autowriter --since all --sync-lock=false --unlink-local",
    "verify": "dispat scanner --root-only --verify-unlinked"
  }
}
```

A `replace` directive must never reach a tag, because a consumer fetching the module would get a path that does not
exist on their machine. Run `verify` before the release. A leftover link fails the run with code `E215` instead of
shipping.

## Major versions

When `core` releases v2 from the same directory, update the module and import paths to
`github.com/acme/monorepo/packages/core/v2` and tag it `packages/core/v2.0.0`. Update the consumer's imports and
`require` path as part of the migration. Auto-versioning updates versions for existing requirements.

## Verify the published module

After pushing the tag, fetch the exact module path and version from a clean consumer outside any workspace, or
with `GOWORK=off`, and with no local replacements. Check it through the same module proxy or direct Git
configuration your consumers use. See
[integration patterns](./release-integration.md#apply-the-pattern-to-your-ecosystem).

## Keep each module namespace explicit

Treat every `go.mod` as its own version namespace. A nested module commonly uses a path-prefixed tag and a distinct
proxy path; that prefix is part of the publication identity. A repository-wide tag is not a substitute.

A nested manifest is not proof that maintainers intend to release it independently. Record the declared release
policy before treating an absent module version as a failure. In a coordinated multi-module workflow, reconcile
drafts, assets and already-published module releases by exact tag OID. dispat can order those module records, but it
cannot infer release intent from the directory tree.

See [From one package to many](./one-to-many.md) to add deliverables while preserving existing package identities and release history.

## See also

- Read [Manifest tools](../editing/manifests.md) to use the scanner and writer on their own.
- Run [`dispat compute`](../cli/compute.md) to derive the graph and the starting versions.
- Check [Pipeline patterns](../reference/pipelines.md) for the working-tree link bracket in a CI job.
