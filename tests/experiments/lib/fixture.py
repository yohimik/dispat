"""The fixture the experiments share, in one flavour per tool.

Every flavour has the same graph. The six-package shape is the one every
experiment uses: cli, ui and api depend on core; theme and docs depend on ui.
The wide shape, behind --wide, is the timing experiment's second scenario:
core, a chain of four packages each depending on the one before it (the first
on core), and 36 leaves depending on core alone, so a release of every
package has a short longest chain and a large total. Both shapes share
the same baseline (every package at 1.0.0, tagged, published) and the same bare
origin the release is pushed to, so the tools differ only in how they are
told about the change and what they do about it. Dependencies are declared
as tilde ranges, so a minor of core is outside its consumers' ranges and
every tool has a reason to release them.

Every package carries one `build` script, and the propagation experiment runs
it where each tool documents a build: dispat's build stage through the
flavour's `dispat.yaml`, nx's `release.version.preVersionCommand`, and the
`prepack` lifecycle script that `lerna publish` and `changeset publish` run
for every package they publish, and the `turbo run build` that opens
Turborepo's documented publishing script. A build failure is therefore one
fault seen through five tools rather than five faults sharing a name. The
orphan and midrelease fixtures run no build under lerna, nx or changesets;
Turborepo's script builds in every experiment, because the build is part of
the one script it documents. The timing experiment builds where propagation
does, and its build records when it ran.

    fixture.py <root> lerna|nx|changesets|turbo|dispat
    fixture.py <root> <flavour> --feature      also commit the minor to core
    fixture.py <root> <flavour> --held        also hold cli's release first
    fixture.py <root> <flavour> --propagation  also commit the patch to core
    fixture.py <root> <flavour> --deferred    also commit own cli and provider fixes
    fixture.py <root> <flavour> --colleague    also clone the origin a second time
    fixture.py <root> <flavour> --wide        the wide shape instead of the six
    fixture.py --packages six|wide             print the shape's package names

EXPERIMENT and SCENARIO are read from the environment, as the harness exports
them.

Every commit is made at a pinned date, so two runs of the same cell produce
the same commit shas and two transcripts can be diffed against each other.
The folder must not exist: a fixture built over a previous run's leftovers is
a fixture nobody can reason about, and `git init` over an existing repository
succeeds quietly.
"""
import json
import os
import subprocess
import sys

SIX = {"core": [], "cli": ["core"], "ui": ["core"], "api": ["core"],
       "theme": ["ui"], "docs": ["ui"]}

# The wide shape's sizes. The chain is what makes the longest chain longer
# than one provider and one consumer; the leaves are what make the total work
# large beside it.
WIDE_CHAIN = 4
WIDE_LEAVES = 36


def wide():
    graph = {"core": []}
    for i in range(1, WIDE_CHAIN + 1):
        graph[f"chain{i}"] = ["core" if i == 1 else f"chain{i - 1}"]
    for i in range(1, WIDE_LEAVES + 1):
        graph[f"leaf{i:02d}"] = ["core"]
    return graph


SHAPES = {"six": lambda: SIX, "wide": wide}


def shape_graph(name):
    """The shape's graph, held to the package list the harness exported: the
    observer and the proxy read that list, and a fixture that built other
    packages would be a run neither of them is about."""
    graph = SHAPES[name]()
    named = os.environ.get("EXPERIMENT_PACKAGES")
    if named is not None and named.split() != list(graph):
        raise SystemExit(f"EXPERIMENT_PACKAGES names {named.split()}, the {name} shape is {list(graph)}")
    return graph


# The shape this run builds, set once from the command line before anything
# is written.
SHAPE = "six"
PKGS = list(SIX)
DEPS = SIX
REG = os.environ.get("REGISTRY", "http://127.0.0.1:4873")
TOKEN = os.environ.get("NPM_TOKEN", "anonymous")
BASELINE = os.environ.get("EXPERIMENT_BASELINE", "1.0.0")

# The clock every commit is dated by: fixed, and advanced one minute per
# commit so history reads in the order it was written. 2025-01-01T00:00:00Z.
EPOCH = int(os.environ.get("EXPERIMENT_EPOCH", "1735689600"))
COMMITS = 0

# The build every package carries. It is a stage rather than a name: it reads
# the package's source and writes an artifact, so a build that did not run
# leaves nothing behind. Every tool's propagation run reaches this same script,
# which is what makes a build failure one fault observed through four tools
# rather than four faults.
BUILD = ('node -e \'const fs=require("fs");fs.mkdirSync("dist",{recursive:true});'
         'fs.writeFileSync("dist/index.js",fs.readFileSync("index.js"))\'')

# The propagation experiment's build fault, armed by a sentinel file the
# protocol creates before the first run. It is the first statement of the
# consumer's build script, so a run that reaches it has reached the build: a
# fault anywhere else would fail some other step and the build and publish
# scenarios would be one fault under two names. When it fires it leaves
# /fault-fired behind, which is how the harness knows the run it records met
# the fault at all.
BUILD_FAULT = ('test ! -f /fault-consumer-build || '
               '{ touch /fault-fired; echo "injected cli build failure" >&2; exit 42; }')

# The scenarios whose fault is the consumer's build. The others leave the
# build script as every other package has it.
BUILD_FAULT_SCENARIOS = ("build", "build-distributed")

# The experiments whose fixtures build where each tool documents a build.
BUILDING = ("propagation", "timing")

# The timing experiment's build: the same artefact, held for a fixed half
# second so a build lasts as long as a short compile rather than as long as
# node takes to start, then one JSON line with its wall-clock interval
# appended to the file the harness names in EXPERIMENT_TIMING. The fixture
# records the build rather than any tool's log, so all four tools are timed
# by the same clock.
BUILD_HOLD_MS = 500
TIMED_BUILD = ('node -e \'const fs=require("fs");const start=Date.now()/1000;'
               'const monotonicStart=process.hrtime.bigint();'
               'fs.mkdirSync("dist",{recursive:true});'
               'fs.writeFileSync("dist/index.js",fs.readFileSync("index.js"));'
               f'Atomics.wait(new Int32Array(new SharedArrayBuffer(4)),0,0,{BUILD_HOLD_MS});'
               'const monotonicEnd=process.hrtime.bigint();'
               'const file=process.env.EXPERIMENT_TIMING;'
               'if(file)fs.appendFileSync(file,JSON.stringify({package:require("./package.json").name,'
               'task:"build",start,end:Date.now()/1000,measurement:{'
               'durationSeconds:Number(monotonicEnd-monotonicStart)/1e9,'
               'startNanoseconds:String(monotonicStart),endNanoseconds:String(monotonicEnd),'
               'clockKind:"monotonic",clockAPI:"process.hrtime.bigint",'
               'clockDomain:(process.env.EXPERIMENT_MEASUREMENT_TRIAL_ID||"unrecorded")+":build:"+process.pid+":"+monotonicStart,'
               'phase:{trialId:process.env.EXPERIMENT_MEASUREMENT_TRIAL_ID||null,'
               'step:process.env.EXPERIMENT_MEASUREMENT_STEP||null},'
               'boundary:"build script artifact creation and fixed hold, excluding Node startup and evidence append"}})+"\\n")\'')

# Where lerna and changesets document a build: `lerna publish` and
# `changeset publish` pack every package they publish, and packing runs the
# package's `prepack` script.
PREPACK = "npm run --silent build"

# Where nx documents a build: a command nx release runs before it versions.
PRE_VERSION = "npx nx run-many -t build"

# Turborepo has no version or publish command. Its "Publishing libraries"
# guide (https://turborepo.dev/docs/guides/publishing-libraries) publishes
# with Changesets, after building through turbo, from one root script:
#
#   "publish-packages": "turbo run build lint test && changeset version && changeset publish"
#
# The fixture has no lint or test task, so the script is the build and the
# two Changesets commands. The protocols run its three commands as three
# steps, stopping where `&&` would.
TURBO_PUBLISH_SCRIPT = "turbo run build && changeset version && changeset publish"

# The guide's build task: a package builds after its dependencies' builds,
# and its output is dist. The pass-through variables are the harness's: the
# timing build writes its record to the file EXPERIMENT_TIMING names, and
# Turborepo's strict environment mode hands a task only the variables
# turbo.json names. Passed through, they reach the task without entering its
# hash.
TURBO_TASKS = {"build": {"dependsOn": ["^build"], "outputs": ["dist/**"],
                         "passThroughEnv": ["EXPERIMENT_TIMING", "EXPERIMENT_MEASUREMENT_TRIAL_ID",
                                            "EXPERIMENT_MEASUREMENT_STEP"]}}

# The flavours whose versions and publications are Changesets': changesets
# itself, and Turborepo's documented flow, which publishes through it.
CHANGESETS_FLAVOURS = ("changesets", "turbo")


def experiment():
    return os.environ.get("EXPERIMENT")


def scenario():
    return os.environ.get("SCENARIO")


def build_script(package):
    """The package's build, with the build scenarios' fault in the
    consumer's."""
    if package == "cli" and experiment() == "propagation" and scenario() in BUILD_FAULT_SCENARIOS:
        return f"{BUILD_FAULT}; {BUILD}"
    if experiment() == "timing":
        return TIMED_BUILD
    return BUILD


def package_scripts(package, flavour):
    """The package's scripts: the build, and in the propagation experiment the
    lifecycle hook through which lerna and changesets run it.

    In the deferred scenario cli has no build. dispat's flavour says so with
    `flow: {build: []}` and keeps the script; the other tools run every build
    script they find, so their cli carries none."""
    if (package == "cli" and experiment() == "propagation" and scenario() == "deferred"
            and flavour != "dispat"):
        return {}
    scripts = {"build": build_script(package)}
    if experiment() in BUILDING and flavour in ("lerna", "changesets"):
        scripts["prepack"] = PREPACK
    return scripts


def dispat_packages():
    """The dispat flavour's `packages:` block: the graph, plus the options one
    experiment or another needs. A package with nothing to say is left out,
    because the space already discovers it.

    isBuildWaitingPublish is the provider's setting: it says that consumers of
    this package may only start building once it has been published. The
    propagation experiment sets it on core, so cli's build begins after core's
    publication rather than beside it, and a consumer failure is one that
    followed a provider success rather than one that raced it.
    """
    block = ""
    for p in PKGS:
        options = []
        if DEPS.get(p):
            options.append(f"    dependencies: [{', '.join(DEPS[p])}]")
        if p == "cli" and experiment() in ("orphan", "propagation"):
            options.append("    revertOnFail: true")
        if p == "cli" and experiment() == "propagation" and scenario() == "deferred":
            # With no build, its own release may reconcile from the provider's
            # planned version to the actually published baseline after a
            # provider failure. A built artifact could already embed the
            # planned version and must be skipped instead.
            options.append("    flow: {build: []}")
        if p == "core" and experiment() == "propagation":
            if scenario() in ("deferred", "deferred-build"):
                options.append("    revertOnFail: true")
            else:
                options.append("    isBuildWaitingPublish: true")
        if options:
            block += f"  {p}:\n" + "".join(line + "\n" for line in options)
    return block


def dispat_execution():
    """The root keys a distributed release adds: the name of the variable the
    signing secret is read from, never the secret itself, a choreographer identity
    pinned to the fixture's exact origin, a preflight wait sized for a choreographer
    started beside the run, and every build placed on that choreographer while every
    publication stays here."""
    if experiment() != "propagation" or scenario() != "build-distributed":
        return ""
    return """\
execution:
  secretEnv: EXPERIMENT_EXECUTION_SECRET
  choreographers:
    - name: build-a
      endpoint: file:///work/dispat-origin.git
  timeouts:
    preflight: 60
runOnly: [choreographer, orchestrator]
"""


def git_env():
    stamp = f"{EPOCH + 60 * COMMITS} +0000"
    return {**os.environ, "GIT_AUTHOR_DATE": stamp, "GIT_COMMITTER_DATE": stamp}


def sh(args, cwd):
    """One command, with everything it said kept on failure. Truncated output
    is how a fixture that could not build comes to fail on a later step for a
    reason that names something else."""
    r = subprocess.run(args, cwd=cwd, capture_output=True, text=True, env=git_env())
    if r.returncode != 0:
        raise RuntimeError(f"{args} in {cwd} exited {r.returncode}\n"
                           f"stdout:\n{r.stdout}\nstderr:\n{r.stderr}")
    return r.stdout


def commit(root, message, *paragraphs, empty=False):
    """One commit at the fixture's clock. Each paragraph is a message
    paragraph of its own, which is where a footer such as Release-As goes."""
    global COMMITS
    COMMITS += 1
    args = ["git", "commit", "-q", "-m", message]
    for paragraph in paragraphs:
        args += ["-m", paragraph]
    if empty:
        args.append("--allow-empty")
    sh(args, root)


def npmrc(path):
    host = REG.split("//", 1)[1]
    with open(path, "w") as f:
        f.write(f"registry={REG}\n//{host}/:_authToken={TOKEN}\n")


# The propagation scenarios in which cli sits the provider's release out,
# selected away or held.
CLI_SITS_OUT = ("deselected", "held")


def write_changeset(root, name, packages, summary):
    """One changeset file asking for a patch of each named package."""
    entries = "".join(f'"{package}": patch\n' for package in packages)
    with open(os.path.join(root, ".changeset", f"{name}.md"), "w") as f:
        f.write(f"---\n{entries}---\n\n{summary}\n")


def write_json(path, data):
    with open(path, "w") as f:
        json.dump(data, f, indent=1)
        f.write("\n")


def base(root, flavour):
    for path in (root, root + "-origin.git", root + "-colleague"):
        if os.path.exists(path):
            raise SystemExit(f"{path} already exists: a fixture is built into a fresh folder")
    os.makedirs(root)
    sh(["git", "init", "-q", "."], root)
    with open(os.path.join(root, ".gitignore"), "w") as f:
        # dist is the build's output. A build stage that dirtied the worktree
        # would be a release safety check firing on the harness rather than on
        # anything the experiment is about. .nx is where nx keeps its cache
        # and workspace data, which an nx workspace ignores the way `nx init`
        # sets one up; without it every nx run leaves the clone dirty. .turbo
        # is Turborepo's cache and task logs, at the root and in each package.
        f.write("node_modules\ndist\n" + {"nx": ".nx\n", "turbo": ".turbo\n"}.get(flavour, ""))
    for p in PKGS:
        d = os.path.join(root, "packages", p)
        os.makedirs(d, exist_ok=True)
        write_json(os.path.join(d, "package.json"),
                   {"name": p, "version": BASELINE,
                    "scripts": package_scripts(p, flavour),
                    "dependencies": {q: f"~{BASELINE}" for q in DEPS.get(p, [])}})
        with open(os.path.join(d, "index.js"), "w") as f:
            f.write("// v1\n")
        # npm publishes from the package folder and reads the .npmrc there,
        # not the workspace root's.
        npmrc(os.path.join(d, ".npmrc"))

    npmrc(os.path.join(root, ".npmrc"))

    if flavour == "lerna":
        write_json(os.path.join(root, "package.json"),
                   {"name": "fixture", "private": True,
                    "workspaces": ["packages/*"]})
        write_json(os.path.join(root, "lerna.json"),
                   {"version": "independent",
                    "command": {"version": {"conventionalCommits": True,
                                            "push": True},
                                "publish": {"registry": REG}}})
    elif flavour == "nx":
        write_json(os.path.join(root, "package.json"),
                   {"name": "fixture", "private": True,
                    "workspaces": ["packages/*"]})
        version = {"conventionalCommits": True,
                   "preserveMatchingDependencyRanges": False}
        if experiment() in BUILDING:
            version["preVersionCommand"] = PRE_VERSION
        write_json(os.path.join(root, "nx.json"),
                   {"release": {
                        "projects": ["*"],
                        "projectsRelationship": "independent",
                        "version": version,
                        "changelog": {"workspaceChangelog": False,
                                      "projectChangelogs": False},
                        "git": {"commit": True, "tag": True, "push": True}},
                    "defaultBase": "main"})
    elif flavour in CHANGESETS_FLAVOURS:
        manifest = {"name": "fixture", "private": True,
                    "workspaces": ["packages/*"],
                    "packageManager": "npm@10.9.2"}
        if flavour == "turbo":
            # The guide names the script publish-packages, so that it does
            # not collide with npm's own publish lifecycle.
            manifest["scripts"] = {"publish-packages": TURBO_PUBLISH_SCRIPT}
        write_json(os.path.join(root, "package.json"), manifest)
        # manypkg, changesets' workspace discovery, recognises an npm
        # workspace only when a package-lock.json exists at the root.
        with open(os.path.join(root, "package-lock.json"), "w") as f:
            f.write("{}\n")
        cs = os.path.join(root, ".changeset")
        os.makedirs(cs, exist_ok=True)
        # The guide recommends that `changeset version` commit its own
        # changes; plain Changesets leaves the commit to the operator.
        write_json(os.path.join(cs, "config.json"),
                   {"changelog": False, "commit": flavour == "turbo",
                    "fixed": [], "linked": [], "ignore": [],
                    "access": "public", "baseBranch": "main",
                    "updateInternalDependencies": "patch"})
        if flavour == "turbo":
            write_json(os.path.join(root, "turbo.json"),
                       {"$schema": "https://turborepo.com/schema.json", "tasks": TURBO_TASKS})
    elif flavour == "dispat":
        with open(os.path.join(root, "dispat.yaml"), "w") as f:
            f.write(f"""\
spaces:
  packages:
    path: packages
    scripts:
      build: npm run --silent build
      publish: npm publish --ignore-scripts --registry {REG} > /tmp/publish-$DISPAT_PACKAGE.log 2>&1
    flow:
      build: build
      publish: publish
packages:
""" + dispat_packages() + dispat_execution() + """\
autoVersion:
  enabled: true
commit:
  enabled: true
  push: true
changelog:
  enabled: false
github:
  enabled: false
""")
    else:
        raise SystemExit(f"unknown flavour {flavour}")

    sh(["git", "add", "-A"], root)
    commit(root, "chore: baseline")
    for p in PKGS:
        # Annotated, which is what every one of these tools writes for a
        # release of its own. `git describe` ignores a lightweight tag, so a
        # baseline tagged lightly is a baseline lerna cannot see: its change
        # detection then reports no previous release and assumes every
        # package changed, and the fixture rather than the tool decides what
        # the run releases.
        sh(["git", "tag", "-a", "-m", f"{p}@{BASELINE}", f"{p}@{BASELINE}"], root)
    origin = root + "-origin.git"
    subprocess.run(["git", "init", "-q", "--bare", origin], check=True)
    sh(["git", "remote", "add", "origin", origin], root)
    sh(["git", "push", "-q", "origin", "main", "--tags"], root)
    sh(["git", "branch", "-q", "--set-upstream-to=origin/main", "main"], root)


def feature(root, flavour):
    """The one pending change: a minor to core. Each tool is told in the
    way it reads: a conventional commit, or a changeset file for changesets,
    which reads no commit messages.

    In the wide shape dispat's commit asks for every transitive consumer with
    `^^`, which is what lerna and nx release on their own, so the chain is in
    its plan; the six-package shape keeps `^`, its direct consumers. The
    changeset names core alone either way, and changesets releases what its
    ranges then require."""
    with open(os.path.join(root, "packages", "core", "index.js"), "a") as f:
        f.write("// streaming\n")
    if flavour in CHANGESETS_FLAVOURS:
        with open(os.path.join(root, ".changeset", "streaming-reader.md"), "w") as f:
            f.write('---\n"core": minor\n---\n\nstreaming reader\n')
    sh(["git", "add", "-A"], root)
    reach = "^^" if SHAPE == "wide" else "^"
    commit(root, f"feat(core){reach}: streaming reader" if flavour == "dispat"
           else "feat(core): streaming reader")
    sh(["git", "push", "-q", "origin", "main"], root)


# How each tool withholds one package, as a committed edit: the file and the
# change that holds cli, which the protocol's resume reverses. lerna never
# publishes a private package, and `lerna version --no-private` does not
# version one; nx releases the projects its `release.projects` patterns match;
# changesets skips the packages its configuration ignores.
HOLDS = {
    "lerna": ("packages/cli/package.json", lambda data: {**data, "private": True}),
    "nx": ("nx.json", lambda data: {**data, "release": {**data["release"], "projects": ["*", "!cli"]}}),
    "changesets": (".changeset/config.json", lambda data: {**data, "ignore": ["cli"]}),
}
HOLDS["turbo"] = HOLDS["changesets"]


def held(root, flavour):
    """cli's release held before the provider's fix, which is how an operator
    withholds one package. The provider's release then ships without the
    consumer, as a release its consumer sat out.

    dispat's hold is an empty commit `release(cli): hold` with the footer
    `Release-As: none`. The other tools have no commit directive for it, so
    their hold is the edit HOLDS names, committed as `chore(release): hold
    cli`."""
    if flavour == "dispat":
        commit(root, "release(cli): hold", "Release-As: none", empty=True)
    else:
        path, hold = HOLDS[flavour]
        manifest = os.path.join(root, path)
        with open(manifest) as f:
            write_json(manifest, hold(json.load(f)))
        sh(["git", "add", "-A"], root)
        commit(root, "chore(release): hold cli")
    sh(["git", "push", "-q", "origin", "main"], root)


def propagation(root, flavour):
    """A patch to core whose ~1.0.0 consumer range remains compatible.

    dispat's caret marks propagation intent; lerna and nx receive the closest
    conventional-commit equivalent without an invented propagation syntax.
    """
    with open(os.path.join(root, "packages", "core", "index.js"), "a") as f:
        f.write("// corrected reader\n")
    if flavour in CHANGESETS_FLAVOURS:
        # Changesets has no CCME caret. Give it the same requested direct
        # consumer releases as explicit changeset entries.
        if scenario() in CLI_SITS_OUT:
            # A changeset that names an ignored package beside others is
            # refused, so where cli sits the release out its entry is a
            # changeset of its own: the same four entries, in two files.
            write_changeset(root, "correct-reader", ("core", "ui", "api"), "correct reader and rebuild direct consumers")
            write_changeset(root, "rebuild-cli", ("cli",), "rebuild against the corrected reader")
        else:
            write_changeset(root, "correct-reader", ("core", "cli", "ui", "api"),
                            "correct reader and rebuild direct consumers")
    sh(["git", "add", "-A"], root)
    commit(root, "fix(core)^: correct reader" if flavour == "dispat"
           else "fix(core): correct reader")
    sh(["git", "push", "-q", "origin", "main"], root)


def deferred(root, flavour):
    """The consumer has its own pending work when its provider first fails.

    It publishes that work at the old provider baseline. The later protocol
    releases the provider alone and asks whether the next full run remembers
    the consumer that missed the provider's release. changesets reads no
    commit, so each fix also gets the changeset that asks for it.
    """
    with open(os.path.join(root, "packages", "cli", "index.js"), "a") as f:
        f.write("// own fix\n")
    if flavour in CHANGESETS_FLAVOURS:
        write_changeset(root, "repair-command", ("cli",), "repair command")
    sh(["git", "add", "-A"], root)
    commit(root, "fix(cli): repair command")
    with open(os.path.join(root, "packages", "core", "index.js"), "a") as f:
        f.write("// corrected reader\n")
    if flavour in CHANGESETS_FLAVOURS:
        write_changeset(root, "correct-reader", ("core", "cli", "ui", "api"),
                        "correct reader and rebuild direct consumers")
    sh(["git", "add", "-A"], root)
    commit(root, "fix(core)^: correct reader" if flavour == "dispat"
           else "fix(core): correct reader")
    sh(["git", "push", "-q", "origin", "main"], root)


def colleague(root):
    """A second clone of the origin: the colleague whose push lands while
    the release runs."""
    clone = root + "-colleague"
    sh(["git", "clone", "-q", root + "-origin.git", clone], os.path.dirname(root) or ".")
    return clone


if __name__ == "__main__":
    if sys.argv[1] == "--packages":
        print(" ".join(SHAPES[sys.argv[2]]()))
        sys.exit(0)
    root, flavour = sys.argv[1], sys.argv[2]
    SHAPE = "wide" if "--wide" in sys.argv[3:] else "six"
    DEPS = shape_graph(SHAPE)
    PKGS = list(DEPS)
    base(root, flavour)
    if "--feature" in sys.argv[3:]:
        feature(root, flavour)
    if "--held" in sys.argv[3:]:
        held(root, flavour)
    if "--propagation" in sys.argv[3:]:
        propagation(root, flavour)
    if "--deferred" in sys.argv[3:]:
        deferred(root, flavour)
    if "--colleague" in sys.argv[3:]:
        colleague(root)
    print("fixture ready:", root, flavour)
