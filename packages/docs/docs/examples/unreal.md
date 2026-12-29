# Unreal Engine

This guide covers Unreal's version and dependency files. Plugins use `.uplugin`; projects use
`Config/DefaultGame.ini`; Android store fields live in `Config/DefaultEngine.ini`. dispat can update these files and
read plugin dependencies from `.uproject`. Keep packaging, compatibility tests and publication in your native scripts.

## The short version

Treat a repository of plugins as a standard workspace. Define your packages in `dispat.json`:

```json title="dispat.json"
{
  "packages": {
    "acmenet": {"path": "Plugins/AcmeNet", "autoVersion": {"enabled": true}},
    "acmeui": {"path": "Plugins/AcmeUI", "autoVersion": {"enabled": true}}
  }
}
```

Place each `.uplugin` directly in its package folder so the default manifest scope finds it. The fragment above
configures version updates; add build and publish commands before using it to distribute plugin archives. A feature
commit produces this version change:

```console
$ git commit -m "feat(acmenet): reliable RPC batching"
$ dispat
12:50:45 INF ● changed bump=minor package=acmenet version="1.2.0 -> 1.3.0"
12:50:45 INF manifest reconciled manifest=AcmeNet.uplugin package=acmenet ranges=0 stage=version version=1.3.0 versionWritten=true
12:50:45 INF published package=acmenet tag=acmenet@1.3.0 version=1.3.0
```

## What dispat reads

### `*.uplugin`

```json
{
  "FileVersion": 3,
  "Version": 7,
  "VersionName": "1.2.0",
  "FriendlyName": "Acme Networking",
  "Plugins": [
    { "Name": "ChaosVehiclesPlugin", "Enabled": true }
  ]
}
```

| Field | Read as | Written by |
|-------|---------|------------|
| the file's own name | the package's name | never |
| `VersionName` | the version | `--set-version`, and auto-versioning |
| `Version` | the build counter | `--set-build` |
| `Plugins[].Name` | dependencies, with no version | never |

dispat uses the file's base name as the package name instead of `FriendlyName`. Other descriptors reference the plugin
by this base name, and it matches the folder on disk. A workspace resolves this name directly.

dispat writes `Version` back as a bare integer because the engine's build tool expects that format. If a descriptor
already formats the version as a string, dispat keeps that shape. It avoids reformatting existing files.

### `*.uproject`

```json
{
  "FileVersion": 3,
  "EngineAssociation": "5.4",
  "Plugins": [
    { "Name": "AcmeNet", "Enabled": true }
  ]
}
```

A project descriptor has no version of its own. Its plugin declarations supply dependency edges that
`dispat compute` can propose. They order the project after `AcmeNet`; request propagation when a plugin change should
also trigger a project release.

### `Config/DefaultGame.ini` and `Config/DefaultEngine.ini`

```ini
[/Script/EngineSettings.GeneralProjectSettings]
ProjectName=Acme Game
ProjectVersion=1.2.0.0
```

```ini
[/Script/AndroidRuntimeSettings.AndroidRuntimeSettings]
StoreVersion=7
VersionDisplayName=1.2.0
```

`ProjectVersion` sets the version a packaged game reports at runtime. `VersionDisplayName` controls what the Play Store
listing shows. `StoreVersion` provides the integer Google Play uses to order uploads.

Unreal writes `ProjectVersion` with four components. dispat keeps whatever text you provide because the engine reads
that exact text. Normalising the text would cause disagreements with the engine.

Put both files inside a `Config/` folder so dispat recognises them. A `DefaultEngine.ini` anywhere else acts as
configuration, not a manifest.

When a project uses a plugin from the checkout, its build can use the provider's local output. If it downloads
a newly released plugin archive, declare the dependency in dispat and set `isBuildWaitingPublish: true` on the
plugin provider. Its publish stage must make the archive and any tag used to find it available before the project
build starts. See [the build boundary](./release-integration.md#choose-the-build-boundary).

## Plugin references have no versions {#plugins-have-no-versions-and-that-is-fine}

An Unreal descriptor names a plugin and stops there:

```json
{
  "Plugins": [{ "Name": "AcmeNet", "Enabled": true }]
}
```

The descriptor lacks version text because the engine resolves a plugin by name against the project and the engine
itself. Ask dispat to write a version range for a plugin, and it reports the file as **skipped**, not missing:

```console
$ dispat writer --set AcmeNet=1.3.0 Server.uproject
Server.uproject
1 manifest(s): 0 applied, 1 skipped, 0 missing
```

A skipped dependency is declared but has no version text to change. A missing dependency is not declared at all and
fails a `--strict` run. For Unreal plugin references, skipped is the expected result.

A disabled plugin remains declared and still acts as a dependency edge. A build that turns the plugin back on requires
a released version.

## Build numbers for the stores

```console
$ dispat writer --set-build "$GITHUB_RUN_NUMBER" \
    Plugins/AcmeNet/AcmeNet.uplugin \
    Config/DefaultEngine.ini
```

Run this command to bump the plugin's `Version` and the Android `StoreVersion` without changing any version strings.
Both fields require integers. dispat refuses a version string before it even opens the file.

## What dispat leaves alone

`EngineAssociation` pins the engine a project builds against. This represents a toolchain choice rather than a shipped
artifact. dispat never reads or writes it, just as it ignores a Maven parent version.

`*.Build.cs` and `*.Target.cs` declare module dependencies in C#. dispat ignores them because they are source files,
not manifests.

An array operation like `+ProjectVersion=` or `.ProjectVersion=` acts as a different declaration from a plain
assignment. Unreal resolves the two differently. dispat writes the plain assignment and leaves the array operations
alone.

## The folders dispat stays out of

The `Binaries`, `Intermediate`, `Saved`, and `DerivedDataCache` folders hold generated copies of the descriptors.
dispat never descends into any of them.

## Test the packaged plugin

Check the native library inventory inside each engine/platform archive, then install that archive into a clean test
project. Source-tree builds can pass while the distributed ZIP lacks a library. See
[distributed artifact testing](./release-integration.md#test-the-distributed-artifact).

For Android packages, run every bundled 64-bit `.so` through the shared
[alignment check](./android.md#inspect-every-native-wrapper-for-16-kb-alignment), including middleware and plugin
wrappers.

Treat the source tag and a precompiled plugin archive as different distribution promises. `VersionName` can match the
tag while an archive filename and `EngineVersion` limit that binary to one Unreal release. Verify those values and the
native library inventory together; source compatibility with other engine versions does not prove that a packaged
archive exists for them.

Validate the project's declared destination, then retain any required Unreal build, licensing and marketplace steps
in the configured scripts.

## Test the oldest supported engine

Build the packaged plugin against the oldest engine version its guide claims to support. A build on a newer engine
does not validate the stated minimum.

Keep this compatibility build in the native scripts before publishing each plugin archive. dispat can update its
version fields and order the stages; engine API compatibility still needs the actual engine/compiler check.

## Where to go next

- Read [From one package to many](./one-to-many.md) for a repository that grows past one project.
- Check [Unity](./unity.md) and [Godot](./godot.md) for other game engines.
- Use [compute](../cli/compute.md) to turn the plugin graph into configuration.
