# .NET packages

You pack and push projects to NuGet. **dispat** writes `<Version>` and every `PackageReference` between them before
`dotnet pack` runs.

## The layout

```
src/core/Acme.Core.csproj    Acme.Core 1.2.0
src/web/Acme.Web.csproj      Acme.Web 0.4.1, references Acme.Core
dispat.json
```

Give your folders plain names like `core` instead of `Acme.Core`, because folder names become package names and a dot
in a configuration key reads as nesting. **dispat** reads the NuGet id out of the project file to connect the two. If a
project declares no `PackageId`, state the id under [`manifestNames`](../configuration/packages.md#manifestnames).

## The configuration

```json title="dispat.json"
{
  "scripts": {
    "pack": "dotnet pack -c Release",
    "push": "dotnet nuget push \"bin/Release/*.nupkg\" --api-key $NUGET_API_KEY --source https://api.nuget.org/v3/index.json"
  },
  "spaces": {
    "src": {
      "path": "src",
      "isBuildWaitingPublish": true,
      "flow": {"build": "pack", "publish": "push"},
      "autoVersion": {"enabled": true, "range": "exact"}
    }
  }
}
```

Set `range: exact` in your configuration because NuGet already resolves a bare version as "this or newer". Writing
`1.3.0` says exactly what you mean and keeps the diff readable.

`dotnet pack` restores the web package's NuGet dependencies. The waiting flag on `src` makes it wait for the
core upload. The new version must be visible on the web package's configured feed before restore can use it.
If `web` references `core` with a `ProjectReference` instead, it builds against the checkout and restore does not
fetch `Acme.Core` from a feed, so the build does not need the waiting flag. `dotnet pack` then records `core`'s
project version as the package dependency.

## A release

```console
$ dispat compute --write
+ add     web -> core (dependencies)  src/web/Acme.Web.csproj dependencies "Acme.Core": "1.2.0"
+ initial core 1.2.0  src/core/Acme.Core.csproj declares 1.2.0; no release tag yet
+ initial web 0.4.1  src/web/Acme.Web.csproj declares 0.4.1; no release tag yet

applied 3 change(s) to dispat.json (previous copies carry the .backup suffix)

$ git commit -m "feat(core)^: add the resilience handler"
$ dispat status
12:41:35 INF ● changed baselineFromInitials=true bump=minor channel=stable dueToProviders=[] ownCommits=1 package=core reason=direct space=src version="1.2.0 -> 1.3.0"
12:41:35 INF ● changed baselineFromInitials=true bump=patch channel=stable dependsOn=["core"] dueToProviders=["core"] ownCommits=0 package=web reason="propagated from core" space=src version="0.4.1 -> 0.4.2"
12:41:35 INF release plan ready held=0 packages=2 releasing=2
```

The version stage writes both files. Your `dotnet pack` command then picks the versions straight out of them:

```console
$ dispat autoversion
12:41:35 INF manifest reconciled manifest=Acme.Core.csproj package=core ranges=0 stage=version versionWritten=true
12:41:35 INF manifest reconciled manifest=Acme.Web.csproj package=web ranges=1 stage=version versionWritten=true
12:41:35 INF auto-versioning finished failed=0 ran=2 skipped=0 stage=autoversion
```

## What dispat reads and writes

```console
$ dispat scanner
src/core/Acme.Core.csproj  nuget  Acme.Core@1.2.0
src/web/Acme.Web.csproj  nuget  Acme.Web@0.4.1
  dependencies  Acme.Core  1.2.0
  dependencies  Serilog    4.0.1
2 manifest(s), 2 dependency declaration(s)
```

**dispat** reads `PackageId` for the name, falling back to `AssemblyName` and then to the file name. A
`ProjectReference` reports as a link to that folder, so `compute` finds an edge even when no version is declared
anywhere. Writes go to the first `<Version>` and to each `PackageReference`, whether the version sits in an attribute
or in a child element:

```console
$ dispat writer src/web/Acme.Web.csproj --set-version 0.5.0 --set Acme.Core=1.3.0
src/web/Acme.Web.csproj
  version written
  applied  dependencies  Acme.Core  1.3.0
1 manifest(s): 1 applied, 0 skipped, 0 missing
```

**dispat** skips a version written as an MSBuild property like `$(AcmeCoreVersion)` and leaves it alone. It covers four
file names in all: `*.csproj`, `*.fsproj`, and `*.vbproj`, plus `*.nuspec`, `Directory.Packages.props`, and
`packages.config` for the projects that keep their versions in one of those.

## Central package management

With `ManagePackageVersionsCentrally`, no project file carries a version for its references. They all live in one
`Directory.Packages.props` at the repository root, which belongs to no package, so no package's version stage touches
it. Reconcile it once per run in the [`run.beforeAll` hook](../configuration/run-hooks.md), which fires after planning
and before any build:

```json title="dispat.json (central package management)"
{
  "scripts": {
    "pin-central": "dispat writer Directory.Packages.props --set Acme.Core=$DISPAT_WORKSPACE_CORE_VERSION",
    "pack": "dotnet pack -c Release",
    "push": "dotnet nuget push \"bin/Release/*.nupkg\" --api-key $NUGET_API_KEY --source https://api.nuget.org/v3/index.json"
  },
  "run": {"beforeAll": "pin-central"},
  "spaces": {
    "src": {
      "path": "src",
      "isBuildWaitingPublish": true,
      "flow": {"build": "pack", "publish": "push"},
      "autoVersion": {"enabled": true, "range": "exact"}
    }
  },
  "packages": {
    "web": {"dependencies": ["core"]}
  },
  "commit": {"enabled": true, "include": ["Directory.Packages.props"]}
}
```

`DISPAT_WORKSPACE_CORE_VERSION` is the version the `core` package carries at the end of the run: its planned version
when releasing, and its current version otherwise. Every workspace package has this variable, so write one `--set` per
package you publish to your own feed.

The root hook updates `Directory.Packages.props` from the plan. dispat then packs and pushes `core`. The
`web` version and build stages wait for that push, and restore uses the version in the shared file once it
is available on the configured feed.

## Worth knowing

- **Assembly versions are not package versions.** Your `dotnet pack` command derives `AssemblyVersion` and
  `FileVersion` from `Version` unless you set them, which is usually what you want. Set them explicitly if your
  consumers bind strictly.
- **A pushed version is permanent.** Unlisting hides a package on NuGet, but it does not free the number.
- **`--skip-duplicate` makes a re-run survivable.** Add this flag to turn a conflict into a no-op. After a failure
  partway through a run, the next run may re-push a package that already landed.
- **Nothing above needs the .NET SDK to be reasoned about.** Run `dispat scanner` and `dispat writer` to read and edit
  the project files directly, so a CI step can check them before any restore happens.

## See also

- [Run-level hooks](../configuration/run-hooks.md) for the seam the central pin uses.
- [Script environment variables](../reference/environment.md#workspace-data) for the workspace listing.
- [Manifest tools](../editing/manifests.md) for the scanner and writer on their own.

A project using `VersionPrefix`, `VersionSuffix` or computed MSBuild properties needs its existing build-time version
injection or a targeted version script. The native writer does not evaluate these inputs. Inspect the packed version
rather than treating a successful writer exit as proof that it changed.

## Keep publication destinations explicit

NuGet, native runtime packages and an editor marketplace are separate destinations. Validate the package ID, version
and artifact identity before each final publication command, and propagate every nonzero exit. Installing a `.nupkg`
does not verify an editor destination. When a previous push result is unknown, reconcile the feed outside the publish
command before retrying. See [integration guidance](./release-integration.md#test-the-distributed-artifact).

See [From one package to many](./one-to-many.md) to add deliverables while preserving existing package identities and release history.
