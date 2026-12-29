# dispat in CI

Choose how to install dispat on your CI runner, then configure the job to fetch history and push release records:

| You are on | Use |
|---|---|
| A Node project with a lockfile | [npm](#npm-in-node-pipelines) |
| GitHub Actions | [the composite action](#the-github-action) |
| GitLab CI, Jenkins, Buildkite, anything with a job image | [a container image](#the-container-images) |
| anything else, or a custom image | [the install script](#the-install-script) |

These methods install the same native CLI. The container images use the install script internally.

This page covers installing the binary on a runner. Read [Pipeline patterns](./pipelines.md) to learn what to run next.
That guide covers everything from per-commit test windows to a fully gated release pipeline.

## The GitHub Action

```yaml
- uses: yohimik/dispat@v1
- run: dispat --log-format json
  env:
    GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

The action installs the CLI and puts it on `PATH`. It does not run dispat. You run it in your own step, like you would
with `setup-go` and `setup-node`. This lets you pass your own flags, environment and working directory.

### Inputs

| Input | Default | Meaning |
|---|---|---|
| `version` | the latest stable release | Version or tag to install: `1.2.3`, `v1.2.3` or `services/dispat/v1.2.3`. |
| `bin-dir` | `$HOME/.dispat/bin` | Where to install. The action adds it to `PATH` either way. |
| `github-token` | `${{ github.token }}` | dispat's own releases are public, where this only raises the API rate limit. A fork released from a private repository needs it to list the releases and to download the binary. |

Pin a version to make a release reproducible a year from now:

```yaml
- uses: yohimik/dispat@v1
  with:
    version: 1.2.3
```

### Outputs

The `version` output contains the installed version. The `path` output contains the binary's full path. Use the path
when a later step needs an explicit location instead of relying on `PATH`:

```yaml
- id: setup
  uses: yohimik/dispat@v1
- run: echo "installed ${{ steps.setup.outputs.version }}"
```

The action supports `ubuntu-*`, `macos-*` and `windows-*` runners.

### A full release job

```yaml
name: Release
on: workflow_dispatch

permissions:
  contents: write        # the release lock, tags, the release commit, releases

jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0     # dispat reads tags and commit ranges; a shallow clone is refused (E196)
      - uses: yohimik/dispat@v1
      - run: dispat --log-format json
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

Install the tools your stage scripts call, such as `node`, `go`, `cargo`, or `docker`, before the release step.
dispat itself needs only `git` and a POSIX shell. You can also install tools with pinned `dispat install` commands. See [Install manifests as shell scripts](../cli/install.md#install-manifests-as-shell-scripts).

Grant `contents: write` even for a job that pushes nothing. The run claims the repository with a
[release lock](../reference/releasing/release-lock.md) tag on the remote before it plans. This refuses a second job
instead of racing it. You can safely trigger the job on every merge because the second run stops immediately.

`fetch-depth: 0` brings the tags with the history, which is the other half of what the job needs. A checkout made
without them is refused with `E196`: the remote holds release records the checkout cannot see, and planning from them
would publish a released version again. The run reads the remote's records under its lock and says which tag is
missing; the remedy is `git fetch --tags` in the job, because dispat refuses rather than refreshing what it plans from.

## npm in Node pipelines

Add `@dispat/bin` to the project's development dependencies and commit its lockfile. Set up a supported Node
version (`^20.17.0 || >=22.9.0`), then install and run the locked tool:

```sh
npm ci
npm exec -- dispat status
# In the reviewed release job:
npm exec -- dispat --log-format json
```

The install step needs HTTPS access to GitHub release assets in addition to the npm registry. The package carries
an exact native version and digest, so installation does not resolve `latest` or call the GitHub API. An npm-only
patch can carry the same binary as its predecessor. Keep npm upgrades in the dependency-update workflow.

If CI disables installation scripts, or npm 12 has no project approval for this package, invoke the installer
explicitly before running the CLI:

```sh
npm ci --ignore-scripts
npm explore @dispat/bin -- node build/bin/postinstall.js
npm exec -- dispat status
```

For pnpm, retain the workspace's script-approval policy or invoke the same packaged installer after installation.
Do not enable every dependency's scripts just to repair this package. Keep registry credentials in the CI secret
store; installing the public binary requires no GitHub token. See [the npm monorepo example](../examples/npm.md)
for build and publication stages.

When a dispat publish script manages npm dist-tags, map `stable` to `latest` and use the planned prerelease channel
for prerelease versions. Fail the publish when a prerelease version has no prerelease channel instead of allowing it
to become `latest`. Compare complete semantic versions before retaining or moving an existing tag; numeric
prerelease identifiers use numeric order, so `rc.10` follows `rc.2`.
## The container images

Choose from four images on `linux/amd64` and `linux/arm64`:

| Image | Base | Size |
|---|---|---|
| `yohimik/dispat-alpine` | `alpine` | 15 MB |
| `yohimik/dispat-ubuntu` | `ubuntu` | 59 MB |
| `yohimik/dispat-debian` | `debian` | 69 MB |
| `yohimik/dispat-dind` | `docker:dind` | 142 MB |

Each image includes the CLI, `git`, CA certificates, an SSH client, and `tzdata`. Add the tools required by your
pipeline.

```yaml
# GitLab CI
release:
  image: yohimik/dispat-alpine:1
  script:
    - dispat --log-format json
```

```sh
# Anywhere with a Docker daemon
docker run --rm -v "$PWD:/workspace" yohimik/dispat-alpine:1 dispat status
```

### Tags

| Tag | Example | Moves |
|---|---|---|
| exact version | `1.4.2` | never |
| channel | `stable`, `rc` | every release on that channel |
| major, major.minor | `1`, `1.4` | stable releases only |
| `latest` | | stable releases only |

A release publishes every tag from one build. The tags `1`, `1.4` and `latest` share the exact digest of the version
they follow.

Pin `1` in a pipeline. The `latest` tag never points at a prerelease. Use the channel tags for prereleases.

### Two things worth knowing

**The repository you mount is owned by another uid**. Every git call would fail with "dubious ownership" without
configuration. The images set `git config --system --add safe.directory '*'` to make a bind-mounted checkout work.

**Only `dispat-dind` declares an `ENTRYPOINT`**. It inherits this from `docker:dind` to keep behaving like that image.
You still need `--privileged` or a `services: docker:dind` companion. The other three images declare no entrypoint so
GitLab CI and GitHub Actions can run scripts through the image's shell.

**`dispat self-update` is not the way to upgrade one.** That command replaces a binary that dies with the container.
Change the image tag instead. The images set `DISPAT_UPDATE_CHECK=0` to disable update warnings.

## The install script

Use the same [install script](../getting-started.md#install) for a runner or a custom container image:

```sh title="With curl"
curl -fsSL https://raw.githubusercontent.com/yohimik/dispat/main/install.sh | sh
```

```sh title="With wget"
wget -qO- https://raw.githubusercontent.com/yohimik/dispat/main/install.sh | sh
```

The script resolves the latest stable release or takes a `--version` flag. It downloads the binary for the current
platform and verifies it against the GitHub checksum. Then it installs the binary into `--bin-dir`. The script requires
only `curl` or `wget`, with no package manager or Go toolchain needed.

| Option | Default | Meaning |
|---|---|---|
| `--version` | latest stable | `1.2.3`, `v1.2.3` or `services/dispat/v1.2.3`. |
| `--bin-dir` | `/usr/local/bin`, else `$HOME/.local/bin` | Where to install. |
| `--os`, `--arch` | this machine's | Override the platform, for building an image for another one. |
| `--token` | `$GITHUB_TOKEN` | Raises the API rate limit for a public repository, and is what reads the releases and downloads the binary from a private one. |

The script prints the resolved version to stdout and everything else to stderr. Capture the version in your own script:

```sh
VERSION=$(curl -fsSL https://raw.githubusercontent.com/yohimik/dispat/main/install.sh | sh)
```

Pin the URL to a tag rather than `main` to make the installer reproducible. Use a URL like
`https://raw.githubusercontent.com/yohimik/dispat/services/dispat/v1.2.3/install.sh`.

### In your own image

```dockerfile
FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*
ADD https://raw.githubusercontent.com/yohimik/dispat/main/install.sh /tmp/install.sh
RUN sh /tmp/install.sh --version 1.2.3 && rm /tmp/install.sh
```

The dispat images run this script in a throwaway first stage and copy the binary out. This keeps the downloader out of
the published image. Read [docker/README.md](https://github.com/yohimik/dispat/tree/main/docker) to see how this works.

## The other tools a job needs

Once dispat is on the runner, [`dispat install`](../cli/install.md) puts the rest of the job's tools there too. It
reads any GitHub repository's releases, verifies the file against the size and checksum the release published, and
installs it onto a folder on `PATH`, so a setup step needs no package manager and no second downloader:

```yaml
- name: Install the tools the release needs
  run: |
    dispat install acme/deployer --asset 'deployer-{os}-{arch}' --release 2.1.0
    dispat install cli/cli --asset 'gh_{version}_{os}_{arch}.tar.gz' \
      --pipe 'tar -xz --strip-components=2 --wildcards "*/bin/gh"'
```

Pin the version with `--release` for a reproducible job, and put `--check` in front of it on a cached runner: it exits
`1` only when the destination does not already hold that exact file, so a warm cache costs no transfer.

dispat itself uses Aqua for the tools shared by its workflows and build probes. `.aqua/aqua.yaml` records crier 1.1.1
and the `yohimik/tinygo` fork at 0.43.0-net.2, `.aqua/registry.yaml` describes their release assets, and
`.aqua/aqua-checksums.json` records the GitHub release digests. `.aqua/aqua-policy.yaml` admits that local registry.
[`scripts/install-tools.sh`](https://github.com/yohimik/dispat/blob/main/scripts/install-tools.sh) bootstraps the newest
Aqua with `dispat install`, then accepts `[all|crier|tinygo] [destination]`. It writes the Aqua executable and the selected tools
into the destination. Crier is a standalone binary; TinyGo remains a complete `tinygo/` tree, linked from Aqua's cache
so its `lib` and `src` directories stay beside `bin/tinygo`.

CI, Docker builds, and the spikes use the same recorded versions. The
[tool configuration README](https://github.com/yohimik/dispat/blob/main/.aqua/README.md) lists the update commands,
including the required local registry policy. Choose the fork's prerelease explicitly, refresh the checksums, and
review and commit both files together. Explicit selection prevents an unreleased draft tag from becoming a toolchain.

A private repository works too, with a token that may read its contents. dispat uses the same credential for the
releases listing and for the download, taking the asset from its API endpoint rather than from the public URL. On
GitHub Enterprise, name the variable with `--token-env`: the endpoint there is derived from the repository you typed
rather than set by a flag, so `GITHUB_TOKEN` alone is deliberately not sent to it.

```yaml
- name: Install a tool from a private repository
  env:
    GITHUB_TOKEN: ${{ secrets.TOOLS_READ_TOKEN }}
  run: dispat install acme/internal-tool --asset 'tool-{os}-{arch}'
```

## Git credentials on the runner

dispat uses the `git` on the runner's `PATH` and inherits the job's environment. It does not set
`GIT_TERMINAL_PROMPT`, so Git can still ask for credentials during an interactive local run.

In CI, disable those prompts. Otherwise a missing or expired credential can leave Git waiting until the job times out:

```yaml
env:
  GIT_TERMINAL_PROMPT: 0
```

An unauthenticated remote then fails immediately and the job reports which credential is missing, instead of running
until the pipeline's own timeout. If the runner image ships a graphical credential helper, set `GIT_ASKPASS` to an
empty value as well, so the helper cannot answer the prompt with a dialog nobody will see.

## Gating a pipeline on the plan

An empty release plan normally exits `0`, which is useful when a merge contains no releasable changes. If a later
stage should deploy, announce, or trigger another job only when a release is planned, check for pending work first.

Pass `--require-release` to gate these steps. The `release` and `status` commands exit `3` when the plan releases
nothing. This gives you a dedicated code separate from exit `1` failures:

```sh
dispat status --require-release    # 0 releasing, 3 nothing to release, 1 something is wrong
```

Only packages the run will actually publish count. A package held by `Release-As: none` gets no version this run. A
package [withheld until its providers release](./releasing/partial-releases.md) or excluded by your
`--package`/`--space`/`--group` selection also counts as "not releasing".

The simplest pipeline uses one job that decides and one that acts:

```yaml
jobs:
  plan:
    runs-on: ubuntu-latest
    outputs:
      releasing: ${{ steps.plan.outputs.releasing }}
    steps:
      - uses: actions/checkout@v4
        with: { fetch-depth: 0 }
      - uses: yohimik/dispat@v1
      - id: plan
        run: |
          rc=0
          dispat status --require-release --log-format json || rc=$?
          case "$rc" in
            0) echo "releasing=true" >> "$GITHUB_OUTPUT" ;;
            3) echo "releasing=false" >> "$GITHUB_OUTPUT" ;;
            *) exit "$rc" ;;
          esac

  release:
    needs: plan
    if: needs.plan.outputs.releasing == 'true'
    runs-on: ubuntu-latest
    # ... the release job above
```

`status` takes no lock and writes nothing. `release` takes the [release lock](./releasing/release-lock.md) before
planning, then checks `--require-release` before `beforeAll`. An empty plan therefore takes and releases the lock
without executing stage scripts. Use `dispat status --require-release` for a check that never claims the repository.

Capture and map the exit code in your shell script. Running it bare with `set -e` would end the job on `3` before you
can read the answer. Use a `case` statement rather than an `if` statement. An `if` statement folds every nonzero code
together, so a broken configuration would look like "nothing to release" and skip the job instead of failing. Exit `3`
means nothing released, while everything else is a real failure. Use the bare form only when a step *should* fail the
pipeline when nothing releases.

## Gating a step on what changed

Use [`dispat if --changed`](../cli/if.md#changed-packages) to gate one step inside a script. This uses the same
selection `dispat run` covers packages by, while `--require-release` gates a whole job. You can build the docs in a PR
pipeline only when the docs changed:

```sh
dispat if --changed -p docs --consumers --since origin/main --then 'dispat run build-docs'
```

The condition holds when changes reach the selection. It runs the `--then` script and passes the exit code through. It
runs nothing and exits `0` when nothing relevant changed, keeping the step green. You need `fetch-depth: 0` to count
changes against a branch base.

File tests gate on artifacts the same way, with no repository involved. You can require a test report before deploying
the docs:

```sh
dispat if -f packages/docs/data/report.json \
  --then 'dispat run deploy-docs' \
  --else 'echo "no test report; run the test job first" >&2; exit 1'
```

## Choreographers in a pipeline {#worker-nodes-in-a-pipeline}

For [distributed builds](../distributed-execution.md), start choreographers in parallel with the release job. The
release job coordinates the run, and an idle timeout stops the choreographer jobs after the work finishes. The
workflow below shows the job layout. Add `--return-endpoint` to the release command with an HTTPS address
reachable from each choreographer runner.

```yaml
name: Release
on: workflow_dispatch

permissions:
  contents: write

jobs:
  choreographers:
    strategy:
      matrix:
        node: [build-a, build-b]
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: yohimik/dispat@v1
      - run: dispat choreographer --config .dispat/${{ matrix.node }}.yaml --idle-timeout 900
        env:
          DISPAT_EXECUTION_SECRET: ${{ secrets.DISPAT_EXECUTION_SECRET }}

  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: yohimik/dispat@v1
      - run: dispat --log-format json
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          DISPAT_EXECUTION_SECRET: ${{ secrets.DISPAT_EXECUTION_SECRET }}
```

The choreographer and release jobs need to agree on these settings:

- **Both jobs reach the repository being released and hold the same signing secret.** The release job's
  `execution` object lists `build-a` and `build-b` by name alone, so their coordination branches go to the remote where the
  release takes its lock. Each choreographer's file states its name and that repository as its endpoint. A job that creates
  its choreographers with names the committed file cannot know passes them as `--choreographer name` instead.
- **Choreographer runners use outbound connections.** They poll and write to the repository over Git and send
  signed claims and results to the orchestrator's authenticated HTTPS return endpoint. The orchestrator must
  accept those HTTPS connections.
- **A choreographer's Git credential writes only coordination branches.** The choreographer jobs reach the repository
  with the credential their checkout persisted, and the host's branch and tag rules are what keep it from release
  branches, release tags and the lock tag. A job token is the same identity in every job of a workflow, so those rules
  cannot tell a choreographer job from the release job. Give the choreographer jobs their own credential when the rules
  require it, as [a machine the job creates for itself](#a-machine-the-job-creates-for-itself) does.
- **The jobs start in parallel.** The release job plans, then requires each choreographer without `lateJoin: true`
  to answer within `execution.timeouts.preflight`. Allow time for the runner to start and pull its image. A required
  choreographer that misses that deadline causes `E225` before dispatch.
- **`--idle-timeout` ends the choreographer jobs.** They exit `0` once the release is over, so the workflow finishes without
  a step that cancels them. A choreographer whose result could not be reported, as when the release job is cancelled during
  its build, still stops by itself, but exits `1`: the unreported result is a failure of the node, so its job is
  marked failed.

Choreographers need whatever their build commands call, and the secrets those commands read from the environment: a
value written as `$NPM_TOKEN` in `env` travels as that reference and is expanded on the node. Keep publishing
credentials on the orchestrator. Read
[the security section](../distributed-execution.md#security-what-distributed-execution-exposes-and-how-to-contain-it)
before one secret spans machines of different trust levels.

[Choreographers on Kubernetes](../examples/kubernetes-workers.md) is the same arrangement as an Indexed Job, for a
cluster that adds and removes machines for the pool.

### A machine the job creates for itself

A job can create a choreographer machine for one run and remove it afterwards. The job that runs
`dispat run tests --since all` creates the machine, starts `dispat choreographer` on it with a signing secret generated
for that run alone, and names the machine on the command line by name alone. Also set `--return-endpoint` on
the sweep command to an HTTPS address the choreographer can reach. The excerpt shows how to name the node:

```sh
dispat run tests --since all --choreographer "ci-worker-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
```

The link states no endpoint, so the machine's coordination branches go to the repository itself: the job reaches it
with the credential its checkout persisted, which the job's `contents: write` already covers. Give the
choreographer its own credential. The release job's `GITHUB_TOKEN` can push the release branch and its tags. Mint an
installation token of a GitHub App for the run with
[`actions/create-github-app-token`](https://github.com/actions/create-github-app-token), once the machine exists so
that the token's hour covers the suite; the action revokes it when the job ends. The host's rules are what confine that
token: give the App's identity the right to create and delete `dispat-worker-*` branches and keep it out of the rules'
bypass list for the release branch, the release tags and the lock tag.

Send the signing secret and the token to the machine over a channel only the account running `dispat choreographer` can read.
Use SSH and keep the values out of instance metadata. Delete the machine in an `always()` step and give it a lifetime of its own as the
backstop for a job that never reaches that step, then delete any coordination branch of the run's node the sweep could
not close, with the job's own credential. The sweep's test profiles come back to the job through `runArtifacts`, so the
coverage gate that follows reads them where a local run would have left them.

A snapshot of the checkout travels through the repository, and a snapshot carries every untracked file Git does not
ignore, so refuse to start the suite while `git status` shows one, and ignore any credential file a cloud
authentication step writes into the workspace. Two risks remain with this arrangement. A task's commands inherit the
choreographer's environment, so a test on the machine can read the token. And `contents: write` also lets the token edit
GitHub Releases, which branch and tag rules do not cover.

## Somewhere other than GitHub Actions

Read [The release job on other providers](./ci-providers.md) for full release jobs on GitLab CI, CircleCI, Jenkins,
Buildkite and Azure Pipelines. That guide includes the clone settings and tokens each provider needs.
