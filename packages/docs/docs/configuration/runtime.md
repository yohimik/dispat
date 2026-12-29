# Choosing a script runtime

Use `runtime` to run a package's commands in a Docker image or on the machine that picked up the work.
Start with an image containing the shell and tools your script needs.

```yaml title="dispat.yaml"
runtime:
  type: docker
  image: node:24-bookworm

scripts:
  test: node --test

spaces:
  libraries:
    path: packages
```

Pin the image and run the test script in every selected package.

```sh
dispat compute docker --write
dispat run test --since all
```

[Computing Docker pins](../cli/compute.md#docker-image-pins) keeps the tag for future updates and adds the
manifest digest to the same `image` value. Commit the resulting configuration so every node reads the same
reference. A tag alone produces a warning and dispat resolves it at execution time. A tag that moves between
invocations can then produce different results.

## Selecting an image

A Docker runtime accepts one `image` or one [Buildx definition](#building-a-dockerfile-target).
An image reference may include a registry port, repository path, tag and SHA-256 manifest digest.
For example, the following reference retains its readable tag but runs the pinned image.

```yaml
runtime:
  type: docker
  image: node:24-bookworm@sha256:4263982f73a031278ff65ad6b3ddcc9d1c636d841d09cc827b291030995dec3b
```

A multi-platform image can select different binaries for different machines. Use
[`buildPlatforms`](../distributed-execution.md#where-a-stage-runs) to constrain the platform.
A digest fixes the image. Your scripts still need to control network inputs, timestamps and other
sources of variation.

For ordinary Docker commands, the repository is mounted at the same path and the command starts in its
selected working directory. Files written there persist between commands. Each command runs in a fresh
container. Install tools in the image if they need to survive across commands. The image must supply the
configured shell and any executable your scripts call, including `dispat` for nested commands.
Docker needs access to the repository directory and to the temporary artifact file for commands that export
[script artifacts](./scripts.md).
Image task containers carry `io.dispat.*` ownership labels, and the first image task of a later dispat
process removes containers and temporary environment files left by a killed dispat process when it can
confirm the owner is gone and the boot session matches.
Because the checkout keeps its host path inside a Linux container, an image runtime needs a Linux or macOS
host. On Windows, dispat refuses such a command before starting Docker: run dispat inside WSL or select
`type: os`. A [Buildx target](#building-a-dockerfile-target) sends the checkout as its build context
instead of mounting it, so this refusal does not apply to it.

Declare the environment your command needs. Docker commands receive the values dispat passes to the
runner, byte for byte, including multi-line values such as `DISPAT_FEATURES`. The host's entire
environment stays outside the container. A variable name may be any UTF-8 text without whitespace, `=`
or a leading `#`, so a name such as `my-var` reaches the container as it reaches a host command.

Dispat writes single-line values to a temporary environment file that only your user can read. A value
with a line break or more than 32 KiB cannot travel in that file, so the `docker run` client reads it from
its own environment. That client then gets a minimal environment instead of the host's:

- `PATH`, `HOME`, `USER`, `LOGNAME`, `LANG`, `LC_ALL`, `TMPDIR`, `SSH_AUTH_SOCK`, `XDG_RUNTIME_DIR`,
  `XDG_CONFIG_HOME`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, `NIX_SSL_CERT_FILE`, `KRB5CCNAME`, `KRB5_CONFIG`,
  the proxy variables, and every `DOCKER_*`, `CONTAINER_*` and `CONTAINERS_*` variable, which also
  select the engine of a docker-compatible client such as podman's, each only when the host sets it;
- `DOCKER_CLI_HOOKS=false`, so no CLI plugin runs after the command;
- the multi-line and long task values, under their own names.

The task values keep their own names because the configured shell is the only program every image has,
and no shell-independent way exists to rename a value inside the container. Dispat therefore refuses a
multi-line or long value whose name something in or under the client could interpret, and names the
variable. This is a deny-list of names and prefixes, compared without case: `HOME`, `PATH`, `TMPDIR`,
`USER`, `LOGNAME`, `LANG`, `KUBECONFIG`, `REQUEST_METHOD`, `NO_PROXY`, any name ending in `_PROXY`, and
any name starting with `LD_`, `DYLD_`, `GO`, `SSL`, `OTEL_`, `DOCKER_`, `CONTAINER`, `BUILDKIT_`, `AWS_`,
`GOOGLE_`, `AZURE_`, `GIT_`, `SSH_`, `KRB5`, `NIX_`, `LC_` or `XDG_`. It covers the dynamic loader, the
Go runtime with its TLS and proxy settings, telemetry exporters, engine, registry and cloud credential
lookups, and user and locale settings. A single-line value under any of these names still reaches the
container through the environment file. Before such a run dispat checks for the image
and pulls it if it is missing, with the host's own environment and no task value. The run itself then
uses `--pull never`, so the client never needs a credential helper. The `docker` process and, with an
`ssh://` `DOCKER_HOST`, the `ssh` connection it starts can see those values, as can other processes of
your user that read a process environment. A command on the host sees them the same way. Docker cannot
carry a NUL byte or text that is not valid UTF-8. Linux refuses an entry longer than 128 KiB, and macOS
refuses a command whose arguments and environment together pass 1 MiB. Dispat names the variable when
it refuses any of these. An ordinary local Docker job can read and write the mounted checkout. Run only
trusted scripts against that checkout.

## Limits on a miner's sealed artifacts

A command that a [miner](./mining.md) runs returns its console output and its declared outputs as signed,
sealed artifacts. The first node downloads and decrypts the sealed artifacts of every miner that took the task,
so they have fixed ceilings. The miner and the first node apply the same values, and no setting changes
them.

| Limit | Value | When a task exceeds it |
| --- | --- | --- |
| Console output, standard output and error together | 128 KiB | The miner keeps the first 128 KiB and replaces the rest with a marker. The command keeps running and its verdict does not change: the log is not part of the result digest. |
| Files under the declared outputs | 1024 | The miner refuses to seal the artifacts with an error that names the 1024-file limit. |
| Bytes under the declared outputs | 8 MiB | The miner refuses to seal the artifacts with an error that names the 8 MiB limit. |

Keep a miner's console output short, for example with a quiet test reporter, and write detailed logs to a
file that is not a declared output. Build a large artifact, such as a release binary, in a stage on the
first node. These ceilings belong to mining. An ordinary Docker command streams its console output and
keeps its files in the mounted checkout.

## Selecting the host

Choose the host when a command needs tooling or credentials available only there.

```yaml
runtime:
  type: os
```

The OS runtime uses the configured shell and emits a warning because host tools can vary. Combining
`type: os` with `image` or `build` is a configuration error. In 1.11, a project with no runtime keeps
its host behavior and receives a migration warning. Make that choice explicit before upgrading to the
next major release.

Upgrade the CLI before committing runtime keys and duration strings. If a nested command still says a
timeout “wants a number”, check `dispat --version` and which executable the shell finds on `PATH`.
A freshly built CLI and an older globally installed CLI can otherwise read the same file differently.
Use the same binary for the outer command and nested calls.

## Per-package and per-task settings

The [configuration ladder](./packages.md) applies from the root through the space and package to the
package's own configuration file. A closer `runtime` replaces the whole runtime. The `runtimes.scripts`
and `runtimes.stages` maps inherit by name. Each named value also replaces the whole runtime.

```yaml title="packages/web/dispat.yaml"
runtime:
  type: docker
  image: node:24-bookworm

runtimes:
  scripts:
    lint:
      image: node:24-alpine
  stages:
    publish:
      type: os
```

Here `dispat run lint` and `dispat exec lint --for pkg:web` choose the Alpine variant. A release
selects by stage name, so the publish stage runs on the host. A stage and its hooks stay together.
Runtime selection does not grant another machine permission to publish.

Use [`run --runtime`](../cli/run.md#runtime) or [`exec --runtime`](../cli/exec.md#runtime)
for a one-off override. A release always reads its configured policy.

## Building a Dockerfile target

For a multi-stage Dockerfile, bind the script to `dispat:build` and select a Buildx target.
This example exports files from the `dist` stage of a Dockerfile at the repository root.

```yaml title="dispat.yaml"
scripts:
  bundle: dispat:build

runtimes:
  scripts:
    bundle:
      type: docker
      build:
        image: moby/buildkit:buildx-stable-1
        context: .
        dockerfile: Dockerfile
        target: dist
        output:
          type: local
          destination: dist

spaces:
  libraries:
    path: packages
```

```sh
dispat compute docker --write
dispat exec bundle --in root
```

Here `build.image` selects the BuildKit builder. The Dockerfile provides the images that run the build
steps. Pin those base images separately. Docker and the Buildx plugin must be available to the host
running the task.

Builds that use the same pinned `build.image` on the same Docker daemon share one Docker container
builder. Its name is `dispat-buildkit-`, the first 12 hexadecimal characters of the image digest, a dash
and 8 characters that identify the daemon: `DOCKER_HOST` when it is set, otherwise the current Docker
context. Dispat creates the builder on first use and keeps it, so a later build reuses its layer cache.
Before each build dispat checks that the builder uses the `docker-container` driver with the pinned
image and that it starts. Dispat never removes a shared builder, because another task or process may be
using it. When the check fails, dispat uses the same name followed by `-2`, `-3` or `-4`, creating the
first one that does not exist, and stops with an error when none of the four passes. A new pin or another
daemon gets a new builder. Remove an unused or stale builder with `docker buildx rm <name>`. A choreographer
instead creates a builder for each task and removes it afterwards, so removing it proves that a
cancelled build stopped.

| Setting | Meaning |
| --- | --- |
| `context`, `dockerfile` | Build context and optional Dockerfile. Relative paths start at the script's working directory. |
| `target` | Dockerfile stage to build. Omit it for the final stage. |
| `args` | Build argument names and values. Values can reference script variables such as `$DISPAT_PACKAGE`. |
| `contexts` | Additional named local build contexts. |
| `platforms` | Target platforms as a list, such as `[linux/amd64, linux/arm64]`. |
| `secrets` | Mapping from secret IDs to host environment variable names. Only nonempty variables are forwarded. |
| `cacheFrom`, `cacheTo` | Lists of Buildx cache settings. GitHub Actions cache entries are skipped outside Actions. |
| `output` | `{type: cacheonly}` by default. Choose `local` and supply a `destination` to export files. |

Keep local paths inside the repository. For a build argument with a computed value, export it in the
calling script and reference it by the same name, for example `args: {VERSION: $VERSION}`. A declared
task variable takes precedence. BuildKit can record build arguments in image history and caches.
Pass credentials through `secrets` and consume them in a Dockerfile secret mount.

For GitHub Actions use `type=gha,scope=tests`. For a local cache use `type=local,src=cache` on import
and `type=local,dest=cache` on export. A registry cache uses `type=registry,ref=registry.example/team/cache`.
An export can end with `,mode=max` or `,mode=min`.

`dispat:build` runs one target. For a sequence that also needs host commands, call the named build
from a host script with `dispat exec`.
