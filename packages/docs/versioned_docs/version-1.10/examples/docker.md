# A Docker image chain

You can version a Docker monorepo with dispat. Images that depend on images are released in order. A consumer's build
waits for its base image to be published, and `FROM` lines follow the released versions.

For a registry-backed chain, a consumer that pulls your base image needs it *pushed* before it can build. Set
`isBuildWaitingPublish` on the provider space to express that boundary. Local BuildKit contexts can instead share
build output without publishing it first.

```json
{
  "scripts": {
    "build": "docker build -t registry.example.com/$DISPAT_PACKAGE:$DISPAT_NEW_VERSION .",
    "publish": "docker push registry.example.com/$DISPAT_PACKAGE:$DISPAT_NEW_VERSION"
  },
  "spaces": {
    "images": {
      "path": "images",
      "isBuildWaitingPublish": true,
      "autoVersion": {"enabled": true},
      "packages": {
        "base": {"manifestNames": ["registry.example.com/base"]}
      },
      "flow": {
        "build": "build",
        "publish": "publish"
      }
    }
  },
  "dependencies": {
    "app": ["base"]
  }
}
```

Set the initial base image reference in `images/app/Dockerfile`. Dispat matches its image name to the
provider's `manifestNames` and rewrites the literal tag before the app build.

```dockerfile
FROM registry.example.com/base:0.1.0
```

Commit a change to the base image, and include a caret so the change reaches the images built on top of it:

```console
$ git commit -m "feat(base)^: harden the base image"
$ dispat
12:04:05 INF ● changed bump=minor channel=stable dueToProviders=[] ownCommits=1 package=base reason=direct space=images version="0.0.0 -> 0.1.0"
12:04:05 INF ● changed bump=patch channel=stable dependsOn=["base"] dueToProviders=["base"] ownCommits=0 package=app reason="propagated from base" space=images version="0.0.0 -> 0.0.1"
12:04:05 INF release plan ready held=0 packages=2 releasing=2
12:04:05 INF build started package=base stage=build version=0.1.0
12:04:05 INF docker build -t registry.example.com/base:0.1.0 . package=base stage=build version=0.1.0
12:04:05 INF build succeeded package=base stage=build version=0.1.0
12:04:05 INF publish started package=base stage=publish version=0.1.0
12:04:05 INF docker push registry.example.com/base:0.1.0 package=base stage=publish version=0.1.0
12:04:05 INF published package=base stage=publish tag=base@0.1.0 version=0.1.0
12:04:05 INF version succeeded package=app stage=version version=0.0.1
12:04:05 INF build started package=app stage=build version=0.0.1
12:04:05 INF docker build -t registry.example.com/app:0.0.1 . package=app stage=build version=0.0.1
12:04:05 INF build succeeded package=app stage=build version=0.0.1
12:04:05 INF publish started package=app stage=publish version=0.0.1
12:04:05 INF docker push registry.example.com/app:0.0.1 package=app stage=publish version=0.0.1
12:04:05 INF published package=app stage=publish tag=app@0.0.1 version=0.0.1
12:04:05 INF summary channel=stable package=base status=published tag=base@0.1.0 took=1.2s version="0.0.0 -> 0.1.0"
12:04:05 INF summary channel=stable package=app status=published tag=app@0.0.1 took=1.2s version="0.0.0 -> 0.0.1"
12:04:05 INF done cancelled=0 failed=0 held=0 published=2 skipped=0 took=1.2s unchanged=0
```

The `app` version stage and build start after `base` finishes pushing its image. In a later release of
`base` 0.2.0, dispat rewrites the literal reference to `registry.example.com/base:0.2.0`.
[`dispat compute`](../cli/compute.md) can infer the declared `app` → `base` edge from that literal reference.

**Or pass the version as a build argument.** Use this Dockerfile form and keep the explicit dependency edge.

```dockerfile
ARG BASE_VERSION
FROM registry.example.com/base:${BASE_VERSION}
```

Override the `build` script for `app` to supply the provider's version. The
[`DISPAT_WORKSPACE_BASE_VERSION`](../reference/environment.md) variable also covers runs where the base is unchanged.

```sh
docker build --build-arg BASE_VERSION="$DISPAT_WORKSPACE_BASE_VERSION" \
  -t "registry.example.com/$DISPAT_PACKAGE:$DISPAT_NEW_VERSION" .
```

**A worked example, in this repository.** The [container images](https://github.com/yohimik/dispat/tree/main/docker)
for dispat are four packages set up this way, and they go one step further. Each one's `docker-compose.yml` *is* its
manifest, so the version lives there and the build and publish stages are `docker compose build` and
`docker compose push`. The same file shows both halves of this section: a rewritten literal (`image:`) beside an
interpolated reference dispat leaves alone (the channel tag).

A deployment Compose file can identify a third-party image as its own version source. Inspect the scanner's detected
identity before enabling automatic own-version rewriting; use explicit dependency edits or a dedicated manifest for
the image you publish.

## Verify the registry boundary

Set the waiting flag on the provider whose image must be pushed before a consumer builds. Validate the built image's
digest, required platforms and source revision before publication. Check the production registry separately after
native release records exist. A consumer build that uses a moving tag can receive different bytes during a retry.

Publication order does not fix an image built from a moving base or labelled with the wrong source revision. Use an
immutable provider reference, validate its provenance, and carry that identity through partial retries.

Shared BuildKit contexts can avoid the registry hop, so they do not need this wait. See
[integration findings](./release-integration.md#choose-the-build-boundary) for both build boundaries.

See [From one package to many](./one-to-many.md) to add deliverables while preserving existing package identities and release history.
