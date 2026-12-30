# Maven modules

This example releases a library and a service, each with its own `pom.xml`. Maven still verifies and deploys the
artifacts; dispat supplies the versions and dependency order. If your modules inherit their versions, use the
[parent-managed version setup](#if-your-modules-inherit-their-version-from-a-parent) below.

## The layout

```
libs/core/pom.xml         com.acme:core 1.2.0
services/api/pom.xml      com.acme:api 0.4.1, depends on core
dispat.json
```

## The configuration

```json title="dispat.json"
{
  "scripts": {
    "verify": "mvn -B verify",
    "deploy": "mvn -B deploy"
  },
  "spaces": {
    "libs": {
      "path": "libs",
      "isBuildWaitingPublish": true,
      "flow": {"build": "verify", "publish": "deploy"},
      "autoVersion": {"enabled": true}
    },
    "services": {
      "path": "services",
      "flow": {"build": "verify", "publish": "deploy"},
      "autoVersion": {"enabled": true}
    }
  }
}
```

For modules with literal versions, dispat updates `pom.xml` before Maven runs. Maven then builds with those
coordinates without a `-Dversion` flag, `versions:set`, or `${revision}` property.

This configuration runs Maven separately in each package folder, so the service resolves `com.acme:core` from a
repository. Configure the service to resolve the library from the repository where `mvn deploy` publishes it. The
waiting flag on `libs` makes the service wait for that publish before its version and build stages.

The other option is a multi-module build. When a parent `pom.xml` lists both modules and Maven runs from that parent,
Maven's reactor builds `core` before `api` and puts it on `api`'s classpath in the same invocation. See Maven's
[guide to multiple modules](https://maven.apache.org/guides/mini/guide-multiple-modules.html). The service then builds
from the checkout instead of a repository, so that build does not need the waiting flag, as with a local Gradle
project dependency. That setup runs the build at the parent rather than in each package folder, so it needs
different scripts from the configuration above, which this page does not show.

## A release

```console
$ dispat compute --write
+ add     api -> core (dependencies)  services/api/pom.xml dependencies "com.acme:core": "1.2.0"
+ initial api 0.4.1  services/api/pom.xml declares 0.4.1; no release tag yet
+ initial core 1.2.0  libs/core/pom.xml declares 1.2.0; no release tag yet

applied 3 change(s) to dispat.json (previous copies carry the .backup suffix)

$ git commit -m "feat(core)^: add the retry policy"
$ dispat status
12:41:17 INF ● changed baselineFromInitials=true bump=minor channel=stable dueToProviders=[] ownCommits=1 package=core reason=direct space=libs version="1.2.0 -> 1.3.0"
12:41:17 INF ● changed baselineFromInitials=true bump=patch channel=stable dependsOn=["core"] dueToProviders=["core"] ownCommits=0 package=api reason="propagated from core" space=services version="0.4.1 -> 0.4.2"
12:41:17 INF release plan ready held=0 packages=2 releasing=2
```

Write the folder names, `core` and `api`, as the scopes in your commits. Do not use the Maven coordinates. If you
prefer to write `feat(com.acme:core)`, set that coordinate in
[`manifestNames`](../configuration/packages.md#manifestnames) for the package.

## What dispat reads and writes

dispat identifies a Maven manifest by its `groupId:artifactId`. A module inherits the parent's group if it omits its
own `groupId`:

```console
$ dispat scanner
libs/core/pom.xml  maven  com.acme:core@1.2.0
services/api/pom.xml  maven  com.acme:api@0.4.1
  dependencies     com.acme:core                                1.2.0
  dependencies     com.fasterxml.jackson.core:jackson-databind  ${jackson.version}
  devDependencies  org.junit.jupiter:junit-jupiter              5.11.0
2 manifest(s), 3 dependency declaration(s)
```

dispat reports a `test` scope as a dev dependency, and an `optional` scope as an optional one. It reads a version
written as a property exactly as it is written. Writes will not touch that property:

```console
$ dispat writer services/api/pom.xml --set-version 0.5.0 --set com.acme:core=1.3.0 --set com.fasterxml.jackson.core:jackson-databind=2.18.1
services/api/pom.xml
  version written
  applied  dependencies  com.acme:core  1.3.0
  skipped  dependencies  com.fasterxml.jackson.core:jackson-databind  2.18.1
1 manifest(s): 1 applied, 1 skipped, 0 missing
```

`${jackson.version}` is skipped because its value is defined elsewhere. Replacing the reference with a literal would
break that arrangement. A skipped write does not fail the release. dispat also leaves `<parent><version>` alone; it
writes only the project's own `<version>`.

Look at the colon in `--set com.acme:core=1.3.0`. dispat reads a prefix before the colon as a manifest field only when
it matches `dependencies`, `devDependencies`, `peerDependencies` or `optionalDependencies`. This means Maven
coordinates keep their own colon and need no escaping.

## If your modules inherit their version from a parent

When the library is itself a Maven reactor, make `libs/core` its root directory. The reactor's root POM owns
the version, and its modules inherit that version. Add the script below to the main configuration's `scripts`
object:

```json
{
  "set-version": "mvn -B versions:set -DnewVersion=$DISPAT_NEW_VERSION -DprocessAllModules=true -DgenerateBackupPoms=false"
}
```

Set `spaces.libs.flow.version: set-version` in the same configuration. Keep `libs`'s waiting flag and the existing
`api -> core` edge. The build and deploy still run from `libs/core`, so the service waits for the reactor's
deploy before it can verify against its artifacts. If the reactor deploys a different coordinate from the one
declared by its root POM, set `manifestNames` on `core` to include the coordinate the service consumes and
check the edge with [`dispat compute`](../cli/compute.md).

## Worth knowing

- **Maven Central is append-only and slow to sync.** A release spends that version if it fails after the deploy. Fix
  forward and let the next run take the next number.
- **Credentials live in `settings.xml`.** Write this file in a CI step before you run dispat. You can also write it in
  a [`flow.login`](./login.md) script so it happens once per space.
- **`SNAPSHOT` versions are outside all of this.** dispat computes release versions. Keep your snapshot publishes in a
  separate job that never runs `dispat`.
- **`mvn -B` matters.** A stage runs without a terminal. Maven hangs the run if it decides to be interactive.

## Verify promoted coordinates

A local Maven reactor build can succeed while the packaged metadata is incomplete. If a later build resolves the
provider from a repository, set the waiting flag on that provider. Validate its staged POM, JAR and required classifiers
before publication, then let the publication command return immediately on success. See
[build boundaries](./release-integration.md#choose-the-build-boundary).

Check artifact contents as well as coordinate metadata. Put representative `jar tf` assertions in the build stage
before publishing an immutable version. dispat can enforce that gate; it does not add missing resources.

Keep registry promotion and secondary outputs distinct. Model a separately deployed documentation archive as another
checked output rather than treating a successful reactor build as proof that every destination completed. The build
tool and distribution format can also differ. Preserve property-based versioning and inspect the generated POM; a
literal-value writer is not a substitute for evaluating the publisher's version inputs.

## See also

- [A Gradle library and its version catalog](./gradle.md) for the other JVM build tool.
- [autoVersion](../configuration/autoversion.md) explains what the version stage reconciles.
- [Release steps](../reference/releasing/steps.md) shows how to run the pieces of a release by hand.
