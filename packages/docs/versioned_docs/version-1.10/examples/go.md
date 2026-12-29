# Releasing Go modules

Release each Go module by pushing its Git tag during its publish stage. A consumer in the same release can then
resolve the provider's new version before it runs `go mod tidy` or tests.

## The layout

In the `github.com/acme/monorepo` repository, each release package has its own `go.mod`.

```text
packages/core/go.mod      module github.com/acme/monorepo/packages/core
services/api/go.mod       module github.com/acme/monorepo/services/api
dispat.json
```

The `api` module imports `core` and already requires a published version, such as
`require github.com/acme/monorepo/packages/core v1.2.0`.

## The configuration

With `commit.enabled` and `commit.push` alone, the release commit and tags are pushed during finalization, after
consumer builds have run. Go needs the provider's tag earlier. Put the changelog and commit scripts in
`flow.publish` to commit, tag and push the provider during the run.

```json title="dispat.json"
{
  "concurrency": [0, 1],
  "isBuildWaitingPublish": true,
  "scripts": {
    "test": "GOWORK=off go test ./...",
    "go-mod-tidy": "GOWORK=off go mod tidy",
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

Run `dispat release` from the repository root in a single checkout with a Git author configured and permission to
push the release branch and tags. Use a Go toolchain that supports `GOWORK` (Go 1.18 or later). The publish budget of
one serializes the stages that commit, tag and push in that checkout.

1. For each releasing module, dispat reconciles its existing `require` versions. If that rewrite changes the manifest,
   `autoVersion.syncLock` runs `go mod tidy` in the module's own directory before `go test ./...`. This updates
   `go.sum` and can adjust requirements in `go.mod`. The commands also work in a repository with no `go.work`.
2. Each publish stage writes the changelog, then commits the module changes, creates the release tag and pushes it.
   In dispat 1.10, `dispat changelog` fails the publish stage if it cannot write the entry.
3. When both modules release, the `api` → `core` edge and `isBuildWaitingPublish: true` on the provider make `api`
   wait for `core` to publish before starting its version stage, `syncLock` and tests. Both spaces inherit the setting
   from the root, so it also applies when a service is a provider. Go must be able to resolve the pushed version
   through the release runner's configured proxy or direct Git access.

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

After pushing the tag, fetch the exact module path and version from a clean consumer with `GOWORK=off` and no
local replacements. Check it through the same module proxy or direct Git configuration your consumers use. See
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
