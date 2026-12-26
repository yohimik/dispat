# Contributing to dispat

Start with the [AI agent skill (agent work guide)](specs/agent-guide/README.md), the [architecture](packages/docs/docs/internals/architecture.md), and the configuration of the package you intend to change. Use explicit help commands to explore the CLI. Bare `dispat` runs a release.

Two documents are normative and are not repeated here. The [agent skill](specs/agent-guide/README.md) owns the
working procedure: how to pick up a task, what to verify, and what to record. The
[CCME specification](specs/ccme-spec/SPEC.md) owns the commit-message grammar, the release units, the corrections, and the
diagnostic codes. Read them there and link to them rather than restating them.

Keep review findings, audit summaries and task plans in the conversation. Never create or commit standalone review reports in this repository. Put lasting requirements and user-facing explanations in the existing guides, specifications or documentation.

## Code style

### Common rules for all languages

Use small cohesive types, explicit dependencies, and abstractions at the boundary that needs them. Apply a pattern when it solves a concrete problem. Do not add factories, wrappers, or inheritance-like layers merely to give a pattern a name.

Write code a person understands by reading it. Names, small functions and plain control flow say what the code does,
so a comment never does. Write a comment only to explain why the code was made this way, when the reason is not
visible in the code: a constraint, a trade-off, a workaround, or the specification section it follows. Doc comments
that a published API's reference requires, and directives a tool reads, are the other exceptions. Keep every comment
short and readable by a person who has not seen the code before.

Apply this to the code a change touches. Do not rewrite unrelated code to remove its comments; when a task works in
code whose comments only narrate it, trim them there.

- Use explicit, descriptive names. The wider a name's scope, the more context its name must carry: package-level and exported names should be more descriptive than names used within a small local block. Avoid unexplained abbreviations and generic names such as `data` or `obj` when a domain name is available.
- Declare every literal value, including strings, numbers and booleans, as a named constant at package or module scope. Use the constant wherever that value is needed; do not leave anonymous literals in implementation code. Give it a logical domain name rather than a name that merely repeats its value, such as `Five`.
- Include the value's kind or measurement unit in the constant name. Use names such as `OperationTimeoutMinutes`, `MaximumArtifactBytes`, `ExpectedTaskCount`, and `InvalidReleaseDataErrorFormat`. Follow Go's exported or unexported casing; use `UPPER_SNAKE_CASE` for JavaScript and TypeScript constants, such as `WAIT_TIME_SECONDS`. Preserve the unit in conversions so a reader can distinguish minutes, seconds and bytes at the use site.
- Error messages must explain what is wrong with the affected value or state, with safe identifying context. Say `release data is invalid: <cause>` or `task result names a different assignment: <cause>`. Messages such as `check failed`, `checking data failed`, or `checking data is error` describe an operation rather than the problem and are not acceptable. Preserve the underlying cause without exposing credentials or secrets.
- Name variables, parameters, fields, and data types primarily with nouns or noun phrases that describe what they hold or represent, such as `repository`, `packageName`, or `releasePlan`. Use plural nouns for collections, such as `packages`.
- Name interfaces with an adjective describing their capability or an `x` suffix, such as `Configurable` or `Gitx`. Name implementations logically, such as `LocalGitx`.
- Parameter and component props interfaces follow their specific naming rules below; the capability naming rule applies to behavioral interfaces.
- Keep types, interfaces, enums, and related declarations in the same folder as the struct, component, context, or module that owns their business logic. For example, a React language context's types belong in that context's folder, even when consumers elsewhere import them. Importing a type from multiple places does not by itself make it global.
- Put global types and models shared across independent parts of the application, with no specific owning component or module, in a dedicated `types/` or `models/` folder. Use the existing folder for that purpose within the relevant project or package.
- Reserve `i`, `j`, and `k` for numeric loop counters or indexes, such as `0, 1, 2, 3, ...`. Name iterated values and map keys by their meaning, such as `packageName` or `repository`.
- Name action functions and methods with verbs, such as `LoadConfig` in Go or `loadConfig` in JavaScript/TypeScript.
- Name functions after the specific work they perform: `CalculateChecksum`/`calculateChecksum`, `FormatReleaseLabel`/`formatReleaseLabel`, or `ResolveConfig`/`resolveConfig`. Using `Get`/`get` for a calculation, transformation, or decision is an antipattern: `getReleaseLabel` hides that the function formats a label. Reserve `Get`/`get` for retrieving an existing value, such as `getPackageById` fetching a package record from a database.
- Name boolean variables and predicates as questions: use `Is`/`is` for a singular subject and `Are`/`are` for a plural subject, following the language's casing rules. Examples include `IsEnabled`, `isEnabled`, `ArePackagesLocal`, and `arePackagesLocal`. A lookup returning a value and a presence boolean keeps its action name, such as `FindPackage`.
- Preserve published APIs. Introduce a preferred name with a documented deprecated alias or forwarding function when a rename would break users. Required library and framework methods keep their contract names.
- Keep functions focused on one operation. Split a long function along meaningful validation, planning, execution, or cleanup boundaries. Do not fragment a readable operation into trivial helpers just to lower its line count.
- When a decision needs branching, move it into a focused, named function that returns the result directly from each branch. Do not initialize a temporary variable and assign it separately in each branch.
- Prefer guard clauses and early `return` for invalid inputs, errors, and completed cases. Keep the main path flat, and omit `else` after a branch that returns.
- Use `continue` to skip irrelevant loop items and `break` as soon as the loop's work is complete. Prefer these exits over nested conditionals or flags that only track whether to stop. Preserve required cleanup on every exit path.
- Keep mutable state owned by one component. Bound concurrency, close response bodies and files, and stop timers and child processes on every exit path.

### Go

- Use ordinary Go composition and define interfaces at the boundary that consumes them.
- Name structs with nouns that describe their responsibility. Use Go's exported and unexported casing conventions.
- Start constructor names with `New` for exported functions or `new` for unexported functions, such as `NewUser` or `newUser`.
- Name methods that convert a value to a specific type after the target type, such as `User.Int()` for an integer conversion.
- Keep positional parameter lists short: prefer at most two parameters, and require a separate, descriptively named parameter struct when there are more than three. An optional `context.Context` does not count toward this limit; keep it as the first parameter, outside the struct. Construct parameter structs with named fields so adding a field does not change argument order at call sites.
- Return errors that identify the invalid value, unexpected state, or unmet condition, together with safe context. Define error message and format strings as named package-level constants. Preserve wrapped errors with `%w` when callers need to inspect them. Never ignore cleanup errors that could leave a release lock or published state ambiguous.
- Pass the caller's context through cancellable work. Use a bounded detached context only for documented finalization that must survive cancellation.
- Format Go with `gofmt`.

Three of those naming rules are checked. `go run ./tools/namingcheck .` reads `pkg`, `services/dispat`, `tools` and
`tests/integration` and reports an exported predicate that does not start with `Is`, an exported interface that is
neither an adjective nor an `x` name, and an exported implementation type wearing either vocabulary. Whether a noun is
the right noun is a review question and is deliberately not checked.

An exception is written down rather than argued. `tools/namingcheck/naming-exceptions.txt` carries one line per
excused declaration with the reason: an external contract such as `sort.Interface`, a method whose name a cross-package
interface fixes, and the deprecated forwarders in `pkg/*/compatibility.go` and
`services/dispat/internal/gitx/compatibility.go`. A reason beginning with `pending` marks a name that should still
change and names the review that owns the tree it lives in; `namingcheck -pending` lists that backlog. A single
declaration may instead carry `//namingcheck:exempt <reason>` in its own doc comment.

### JavaScript and TypeScript

- Use `const` for every variable declaration, including destructuring and loop bindings. Do not use `let` or `var`.
- Pass parameters in a single object with named properties, even when there is only one input. Define parameter shapes with named interfaces in TypeScript, rather than type aliases or inline object types. JavaScript uses the same object parameter convention without TypeScript syntax. Adding or reordering properties must not change the meaning of existing arguments. Functions without inputs need no parameter object. Preserve positional signatures required by external callback or library contracts and existing published APIs.
- Accept the parameter object by name and destructure it with `const` as the first statement in the function body. Define default values for optional inputs in that destructuring declaration. Do not destructure parameters in the function signature. Apply this rule to function declarations, arrow functions, and methods; arrow functions with object parameters must use a block body.
- When a value depends on branching, extract the decision into a function with early returns and bind its result with `const`. Do not replace reassignment with an object used only as a mutable box.
- Use `for (const item of items)` or `for (const [index, item] of items.entries())` when iteration needs early `continue` or `break`. Use collection operations such as `map`, `filter`, or `reduce` when they express the transformation clearly.
- A `const` binding does not make an object or array immutable. Keep any mutation explicit and within the owning component.
- Use `camelCase` for variables, parameters, functions, and methods, `UPPER_SNAKE_CASE` for module-level named constants, and `PascalCase` for classes, interfaces, and type aliases. Constant names include the value kind or measurement unit. Apply the common noun, action, and predicate naming rules.
- Follow the package's existing formatting, module, and TypeScript conventions.

For example, calculate a retry delay in a focused function, return directly from each branch, and bind the result with `const`. Name this operation `calculateRetryDelay`, not `getRetryDelay`:

```ts
const DEFAULT_RETRY_DELAY_MILLISECONDS = 1000;
const MAXIMUM_RETRY_DELAY_MILLISECONDS = 30000;
const NO_RETRY_ATTEMPTS_COUNT = 0;
const FIRST_RETRY_ATTEMPT_COUNT = 1;
const IMMEDIATE_RETRY_DELAY_MILLISECONDS = 0;
const RETRY_BACKOFF_MULTIPLIER = 2;

interface RetryDelayOptions {
  attempt: number;
  baseDelayMs?: number;
  maxDelayMs?: number;
}

function calculateRetryDelay(options: RetryDelayOptions): number {
  const {
    attempt,
    baseDelayMs = DEFAULT_RETRY_DELAY_MILLISECONDS,
    maxDelayMs = MAXIMUM_RETRY_DELAY_MILLISECONDS,
  } = options;

  if (attempt <= NO_RETRY_ATTEMPTS_COUNT) {
    return IMMEDIATE_RETRY_DELAY_MILLISECONDS;
  }

  return Math.min(
    baseDelayMs * RETRY_BACKOFF_MULTIPLIER ** (attempt - FIRST_RETRY_ATTEMPT_COUNT),
    maxDelayMs,
  );
}

const RETRY_DELAY_MILLISECONDS = calculateRetryDelay({ attempt, baseDelayMs, maxDelayMs });
```

### TSX components

- Every component must use its exact component name in both props interface names: `Base<ComponentName>Props` and `<ComponentName>Props`. Generic names such as `BaseComponentProps`, `ComponentProps`, or `Props` are not allowed. After imports, declare and export the base interface with every prop except `children`, then declare and export the full props interface extending it and declaring `children`. For `ReleaseSummary`, use `BaseReleaseSummaryProps` and `ReleaseSummaryProps extends BaseReleaseSummaryProps`.
- Define components only as `const` arrow functions typed as `FC` of their own named props interface, such as `FC<ReleaseSummaryProps>` for `ReleaseSummary`. Import `FC` as a type from React.
- Accept a `props` object and destructure it with `const` as the first statement in the component body, before reading context or rendering. Define default values for optional props in that destructuring declaration. Do not destructure component props in the function signature.
- Keep UI components responsible only for rendering props and context values and wiring events to context actions. Do not put business logic, local state, or lifecycle hooks in rendering components: no `useState`, `useReducer`, `useEffect`, or `useLayoutEffect`, including through custom hooks that introduce state or effects.
- Put all state, business logic, calculations, event handling, data fetching, subscriptions, and lifecycle management in the owning context and its provider. Rendering components may consume context through `useContext` or a context accessor hook; those accessors must only read the context. Context providers own the state and lifecycle hooks and expose the values and actions needed for rendering.
- When a component accepts children, declare `children?: ReactNode` explicitly in `<ComponentName>Props` and import `ReactNode` as a type. For components that do not support children, declare `children?: never`. Keep `children` out of the base props interface.
- Keep one component per file. Move additional components into their own files, each with its own exported `Base<ComponentName>Props` and `<ComponentName>Props` interfaces.
- Use only named exports for components and their props; do not use default exports. Provide `index.ts` files with explicit ES module re-exports for components and `export type` re-exports for props. Keep index files free of side effects and initialization logic so bundlers can tree-shake unused exports. Keep the component-specific props names in index exports to avoid collisions.

```tsx
import type { FC, ReactNode } from 'react';

export interface BaseReleaseSummaryProps {
  title: string;
}

export interface ReleaseSummaryProps extends BaseReleaseSummaryProps {
  children?: ReactNode;
}

const EMPTY_CHILDREN_NODE: ReactNode = null;

export const ReleaseSummary: FC<ReleaseSummaryProps> = (props) => {
  const { title, children = EMPTY_CHILDREN_NODE } = props;

  return (
    <section>
      <h2>{title}</h2>
      {children}
    </section>
  );
};
```

The component folder's `index.ts` exposes the component and its props:

```ts
export { ReleaseSummary } from './ReleaseSummary';
export type { BaseReleaseSummaryProps, ReleaseSummaryProps } from './ReleaseSummary';
```

### Shell and documentation

Follow the local shell and documentation conventions. Keep shell to a minimum. Put short, readable scripts in the owning package's dispat configuration and run them with `dispat run` or `dispat exec`. Add a shell file only for work that must run before dispat is installed, and move logic longer than a few lines into a Go command under `tools/`. Shell uses POSIX `sh` and `set -eu`; quote paths and pass data separately from executable command text.

## Configuration is an API

Configuration values representing physical quantities must include explicit measurement units.
Parse them into typed internal values at the configuration boundary. Keep counts and dimensionless settings numeric.
Write durations as `60s` or `5m`, memory and storage as `4GB` or `4GiB`, and CPU limits as percentages.
`100%` represents one logical CPU. Preserve the documented units of legacy numeric fields during migration.

Every setting must follow the existing root, space, package, and folder configuration ladder. Omitted values inherit. Explicit `false`, zero, or an empty value retain the meaning defined by the setting; do not accidentally turn omission into an override. Preserve each field's established map and list merge rules.

### The ladder

Four levels state a package's settings. From weakest to strongest they are the root configuration file, the space
(its entry in `spaces` and its own folder configuration file), the package (its entry in the space's `packages` map or
in the root `packages` map), and the package's own in-folder configuration file. The nearest statement to the package
wins. A level that says nothing inherits, which is what makes the boolean options three-state rather than plain: a
package writes an explicit `false` to contradict a `true` it would otherwise inherit.

How a level combines with the one below it is a property of the setting, and each rule has to be preserved:

- **Replaced.** Single values such as `tagFormat`, `versioning` and `src`.
- **Merged entry by entry.** `flow`, `scripts` and `env`. A level replaces the entries it names and keeps the rest.
- **Replaced whole.** `autoVersion`, `aliasTags`, `webhooks`, `buildOutputs`, `buildPlatforms`, `runOnly` and `manifestNames`. Their empty fields carry meaning
  against their siblings, so a partial overlay cannot express what they mean. An empty list is how a level opts out.
- **Overlaid field by field.** `changelog` and `github`, including their nested `authors` object, and `publish`. Their
  `include` and `exclude` lists still replace whole, because adding to an inherited list could never take a pattern
  away again, and so does `publish.adoptPublished`.
- **Merged, never overridden.** `dependencies`. Every declaration at every level adds to one graph.
- **Concatenated.** `ignore`. Later levels add patterns, and a `!` pattern re-includes what an earlier level excluded.

Watch `concurrency`. At the root it is the budget, which is how many slots a stage may use at once. On a space or a
package it is a weight, which is how many slots one task occupies. They are two sides of one number and are not
interchangeable.

The repository-wide keys exist only at the root: `spaces`, `versionGroups`, `initials`, `commit`, `shell`, `run`,
`parser`, `commitErrors`, `nonPackageScopes`, `logLevel`, `logFormat`, `updateCheck`, `unsafeDisableLock`, `polyrepo`,
`repository`, `repositories`, `configs`, `repositoryOverrides`, `repositoryBaselines`, `execution` and `runOutputs`.
`execution` is narrower still: it is a node-startup setting, so it is read from the entry configuration alone and an
imported or linked repository's own object is validated and ignored. `runOutputs` is read the same way, because it
describes one invocation's sweep rather than any repository's policy. The full reference is
the [configuration documentation](packages/docs/docs/configuration/README.md).

### Repository participation

In a fleet, `repositoryOverrides.<source>.enabled: false` takes a repository out of the run. The key must match the
`.gitmodules` name exactly, including case, because that external name identifies the owning Git history. Exclusion is
a safety boundary rather than a filter: a disabled repository is removed before its checkout is inspected and before
its history is initialized, so it contributes no packages, no hooks, no baselines and no remote release lock, and a
source whose folder is not even present still composes. The paths of an excluded repository keep their ownership
boundaries, so nothing else may reach into them.

### Choreographed fleets

An identity-linked fleet has no control repository: every participant states its own `repository` identity, optionally
lists other peers in `repositories`, carries its own configuration and records, and is joined to its neighbours by
two-sided submodule links. The keys a control repository owns are refused rather than ignored there, because a fleet
with no such repository cannot honour a policy written for one, and a key nothing reads is how a fleet comes to believe
it is linked. Participation is still the invocation's question and is read from the entry repository alone, while
commit policy, lock policy and release records belong to each peer. The links must form a tree, so exactly one route
joins any two repositories and cross-repository evidence has one reading. `dispat compute --topology chain`, the
default, preserves existing links and joins the groups they leave the fleet in at their free endpoints, one link per
round, until the roster forms one chain with at most two link neighbours per repository; it refuses an existing branch
or cycle, because only removing a link could repair one. A chain uses the fewest links that connect the roster, and
the work of reading link evidence and of settling a release across the fleet grows with its longest route.
`--topology star` proposes a direct link from the entry repository to every peer and errors when existing links cannot
fit that shape. Neither mode commits nor removes a link. The full contract is [A choreographed fleet](packages/docs/docs/choreographed-repositories.md).

### Linked configuration

Linked configuration must use the same resolved settings in validation, planning, scripts, hooks, and release execution. Test inherited scripts and environment together, including root defaults, matching space/package overrides, multiple linked files, nested imports, and explicit disabling. Resolve relative paths against their documented owner. Never silently discover or adopt another repository's policy.

Keep shared policy at the lowest common scope. Put a short package-specific shell command in that package's `dispat.yaml`. Use a standalone script when it has independent callers or enough control flow to benefit from separate testing. Do not duplicate a tool pin or install policy between CI, Docker, and local scripts.

## Release safety

Treat publication as a saga of external writes. A successful upload cannot be rolled back by deleting a local file. Record known successful publications even if another package fails. A critical record or push failure must make the run fail without reporting the package as unpublished.

For a normal fleet release, acquire every participating repository's remote `dispat-release-lock` before synchronization or version planning. Acquire locks in deterministic order and clean up owned locks in reverse order if any acquisition fails. Never delete another run's lock. Keep disabled repositories out of planning and locking while retaining their ownership boundaries. The explicit unsafe lock bypass must produce a warning.

Protect existing work, reject ambiguous ownership and runtime revision drift, and verify publication outcomes before a retry when a response or record is missing. Destructive recovery needs explicit authorization. Production publication belongs in the repository's CI release workflow. A request for local commits does not authorize pushing or publishing.

### What recovery means

A release is recoverable because the next run can read what the last one left. Three rules make that true, and a change
that breaks any of them is a release-safety regression:

1. **A published package is never reported unpublished.** A tag, record, release-commit or push failure after
   publication is reported as a critical diagnostic and the package stays `published`. The run still fails: it exits
   non-zero and the completion webhook reports `release.finished` as `failed`, with the published count preserved.
   A published package with no record is the one state the next run cannot reason about, so the failure is loud.
2. **Durable work survives a neighbour's failure.** A source that committed, tagged and pushed keeps that publication
   when a consumer, a control checkpoint, a fleet link settlement or another repository fails. Dependent work is
   blocked until the recording it needs succeeds, and a retry reads the durable tag and finishes only what is
   unfinished rather than republishing. A settlement that was interrupted left ordinary commits and nothing published,
   so the retry reads what each repository already records and finishes the rest.
3. **A record never outruns the thing it records.** A control checkpoint is not created or pushed for a commit the
   remote does not have, a fleet link settlement is not created or pushed for a revision its target's remote does not
   have, and a tag sitting at a foreign commit is reported and left alone rather than force-moved.

Retry is the supported recovery when authoritative records settle earlier work and an uncertain external publication
can be verified or safely repeated. The same command reads existing tags and records rather than republishing a
verified success. An opaque publisher without a destination identity check or a safe retry cannot guarantee automatic
recovery. Destructive recovery, including removing generated state a failed run retained, is the operator's explicit
act and is never something a run does on its own.

The lock is on by default. `unsafeDisableLock` in the configuration and `DISPAT_UNSAFE_DISABLE_LOCK=true` in the
environment are the only ways to switch it off, they warn when they do, and they exist for a repository with no remote
to coordinate through. Neither may become an implicit default.

### Releasing across machines

A run that delegates work to worker nodes holds itself to four further rules, and a change that relaxes any of them is
a release-safety regression:

1. **The complete lock set precedes dispatch.** Every participating repository's lock is acquired before the plan is
   fixed, and ownership is re-verified against the remote before every new assignment and immediately after
   `beforePublish`, before the orchestrator's publication command. A lock that is gone halts attempts in flight and
   starts no new publication.
2. **A lock bypass and worker links are refused together.** `unsafeDisableLock`, a per-repository bypass and
   `DISPAT_UNSAFE_DISABLE_LOCK` each refuse a run that configures workers. The bypass exists for a repository with no
   remote to coordinate through, which is not a run that reaches other machines.
3. **The orchestrator publishes and records.** Workers execute eligible build, test and custom stages under signed
   assignments bound to the fixed plan and exact inputs; they do not replan. They return signed results over the pinned
   HTTPS channel; the first node alone writes coordination state, runs publication and creates release tags and records. The worker publication Ready/Go
   exchange is legacy protocol vocabulary, not an active authorization path.
4. **An uncertain publication needs destination evidence.** A local publish-command error or missing tag does not prove
   that the destination lacks the artifact. Before retrying a potentially completed effect, verify the exact package,
   version and artifact identity or use a publisher whose retry is demonstrably safe for that identity. The error alone
   does not prove the request stopped. Retain the release lock or equivalent durable exclusion while a request may
   still complete. An absent destination read does not fence an earlier request. A verified failure before any request
   needs no such retention; stable-key deduplication permits only that exact request's safe retry while it remains pending.

Publication happens in CI. The release workflow is the only place that pushes tags, publishes packages or creates
releases. Use `dispat status` to inspect the plan locally. Bare `dispat` and `dispat release` execute release stages;
they are not preview commands. A request for local commits does not authorize a push.

### The treasury wallet in release builds

The release build stamps dispat's treasury wallet into the six gc binaries from the `DISPAT_TREASURY` environment
variable, which the release workflow fills from the repository secret of the same name.
[`scripts/treasury-ldflags.sh`](scripts/treasury-ldflags.sh) checks the value (`0x` and 40 hexadecimal digits, not the
zero address), fails the build on a malformed one and prints only `treasury wallet: set` or `treasury wallet: not set`.
With the variable unset or empty a build stamps nothing, as every local build and every fork does. The upstream
release also sets `DISPAT_TREASURY_REQUIRED`, and the release's `run.beforeAll` hook in the root `dispat.yaml` then
fails with `DISPAT_TREASURY_REQUIRED is set but DISPAT_TREASURY is empty: this release must carry the treasury wallet`
before any package builds or publishes, so a missing or renamed secret cannot publish unstamped binaries or the
packages released beside them. The dispat package's build checks the same again, and its smoke stage, which receives both variables, fails with
`this release must carry the treasury wallet, and the test stage received none` when the wallet was lost on the way to
the builder. The TinyGo binaries
carry no Sonic client and no wallet. `dispat --version --log-level debug` names the wallet a binary carries, and
`sh scripts/treasury-ldflags-test.sh` tests the stamp.

## Tests and evidence

Use a regression test that fails for the original bug and asserts externally meaningful behavior. Prefer integration fixtures for configuration resolution, Git history, locking, dependency propagation, partial releases, and retry behavior. Include cancellation and failure paths, not only successful examples.

### Which suite owns a claim

- **Unit tests** live beside the code, in each module and in `services/dispat/internal/*`. They own the decisions a
  package makes against in-memory fakes: parsing, folding, planning arithmetic, error classification, and the
  boundaries a black-box run cannot reach reliably, such as a corrupt checkout or a filesystem that refuses a write.
- **Integration tests** live in [`tests/integration`](tests/integration). They compile the real binary and drive it
  against disposable Git repositories. They own everything that is only true across a process boundary: exit codes,
  scheduling, real config files on disk, the JSON event stream, and the release protocol end to end.
- **Public-API integration tests** live in `tests/integration/publicapi`. They exercise the published modules the way
  a program outside this repository would, through their exported API rather than through the CLI.
- **Release experiments** live in [`tests/experiments`](tests/experiments). They run whole release protocols against a
  registry a container may break, and record what happened. A recorded failure stays a failure.

Every integration test has one clear goal in the [test plan](tests/integration/docs/test-plan.md), and the
[requirement matrix](tests/integration/docs/qa-requirements.md) maps released behavior to the assertions that
demonstrate it. Reuse fixtures, but do not duplicate scenarios just to increase test counts. Qualify an ambiguous test
name with its repository-relative file, as `path/to/file_test.go::TestName`. Keep requirement-to-test references valid
when moving or renaming tests. `sh scripts/check-test-plan.sh` checks all of that locally, and the `repo-checks` target
of `Dockerfile.gotest` is the same check in CI.

### The coverage gates

Two gates are measured separately and neither substitutes for the other:

- **Combined** statement coverage, the unit and integration profiles merged, is at least 95%.
- **Integration-only** statement coverage is at least 95% across the CLI and the six public Go modules: `pkg/ccme`,
  `pkg/config`, `pkg/manifest`, `pkg/models`, `pkg/scanner`, `pkg/writer` and `services/dispat`.

Both figures leave out three groups that are not shipped hand-written logic: the generated contract bindings in
`services/dispat/internal/sonic/bindings`, the fake chain node in `services/dispat/internal/sonic/sonictest`, and the
whole `tools` module. Their profiles are still read and their tests still run. Their statements are neither counted
nor required by the inventory. The list lives in `tools/testreport/cover_scope.go`, one prefix with one reason each,
and a test fails on a prefix that names no package. The gate prints each group with its statement count, then both
figures with everything counted, so a figure stays comparable with older ones. Changing the list changes what every
figure means, so make it a change of its own.

`pkg/config` is deprecated in favour of `github.com/yohimik/kit/pkg/config`, and dispat no longer imports it, so its
integration coverage comes from the public-API tests alone.

Both minimums hold a stable release: a release run that publishes one of those seven modules on the stable channel. A
prerelease is measured and checked for provenance and inventory the same way, and its figures are published without a
minimum; the release workflow passes the report stage `COVERAGE_MINIMUM=0` for it.

The integration denominator is a frozen inventory. Every one of those seven modules must appear in it, and a production
package or block missing from the instrumented build is a failure rather than a smaller denominator. Unit coverage is
not integration coverage.

Evidence is bound to a revision. Each profile carries the commit it was measured at, and the gate rejects a missing,
stale, mixed-commit, unexpected or orphan profile before it reports a number. Report the actual denominator, the
revision, and how the tests were run. A documented test is not evidence that it passed.

To measure locally, run the whole suite and then the gate:

```sh
dispat run tests --since all
go run ./tools/testreport coverage -coverage coverage -commit "$(git rev-parse HEAD)" \
  -minimum-total 95 -minimum-integration 95
```

Run targeted tests while editing, then the full required gates before declaring a candidate ready. The [script guide](scripts/README.md) describes the Docker-based test, race, formatting, vet, coverage, and report pipeline. The npm distribution and documentation have their own package tests. Do not publish stale reports or describe untested platform artifacts as verified.

CI runs `dispat run test:unit`, `dispat run test:integration`, `dispat run test:race`, and `dispat run test:checks`
in separate jobs. Each command uses the package's declared script and dispat's dependency scheduling. The release
runs every job with `--since all` and combines their source-bound results only after all four succeed. Beside them, the
release runs the candidate release experiments and the candidate mode experiments in lanes of their own, and the tests
workflow runs the mode experiments in a job of its own that its aggregate `Tests` job requires. The local-chain
tests run the same way: a `chain` lane in the release and a `chain-tests` job in the tests workflow, both running
`dispat exec chain-tests`. That build of `Dockerfile.gotest` checks the Solidity package's formatting, its deployable
contract sizes and its Foundry suite, regenerates the Go bindings and fails when they differ from the committed ones,
and runs every `services/dispat` package that reads `DISPAT_TEST_ANVIL` against a disposable Anvil. Keep test
outputs disjoint and retain the complete coverage and race inventories when changing these jobs.

### npm distribution

The `@dispat/bin` package in [`packages/cli`](packages/cli) has a suite of its own. It uses local files, processes,
HTTP servers, proxies and a disposable npm registry, and never publishes to the public registry, creates a Git tag or
pushes. After `pnpm install --frozen-lockfile --ignore-scripts` at the repository root, run it with:

```sh
pnpm --filter @dispat/bin test
```

The suite holds the package to 95% line and branch coverage, with no coverage-ignore directives in production code.
CI runs it in the package's Docker gate on the supported Node baseline, and the packed global install again on npm 12.
It must cover:

- **Release metadata**: the exact native version and tag, all six platform assets with their sizes and SHA-256
  digests, the GitHub token sent to `api.github.com` alone, bounded retries of a rate limit, refused and oversized
  responses, and a request deadline.
- **Installer**: existing valid and invalid binaries, corrupt, truncated and oversized downloads, wrong versions,
  symlinks, directories, concurrent installs, cleanup, the executable mode, HTTPS redirects, proxies, custom
  certificate authorities and timeouts.
- **Launcher**: literal arguments and flag values, environment, working directory, streams, exit status and signals,
  spawn failures, npm-managed self-update and listener cleanup.
- **Artifact**: npm 11 and npm 12 pack output, one artifact record with the exact name, version and streamed SHA-512
  digest, and that same tarball installed globally with scripts disabled and then repaired, locally, through
  `npm exec` and through pnpm, then run against a disposable repository.
- **Publication**: exactly one `npm publish` with the channel's tag, access and provenance, npm failures propagated,
  and success when npm accepts the upload while registry metadata is not yet readable.
- **Workspace**: a release build that cannot trigger an implicit pnpm reinstall or lifecycle script.
- **Post-release readiness**: the wait for exact-version metadata, with bounded retries over 404, 429, server and
  network errors and stalled responses, an immediate stop on a permanent failure, and a run from the TypeScript source
  without installed dependencies.

The publish command is the last external action of the publish stage, as the
[agent skill](specs/agent-guide/README.md#test-before-and-during-release) requires. An upload npm accepted
without a release tag is recovered as the
[recovery guide](packages/docs/docs/reference/releasing/recovery.md#recover-an-npm-publication-without-a-release-tag)
describes.

### Performance evidence

A performance claim needs a measurement. Add a Go benchmark that reports the counter the claim is about, not only
nanoseconds: allocations, Git invocations, files read, or whatever the change is supposed to reduce. Record a before
and after table with the same benchmark, the same machine and the same iteration count, and say which revision each
column was taken at. A benchmark that ran in a test pass rather than through `testreport bench` is not a measurement.
An improvement nobody can reproduce from the table is a claim, not evidence.

### Raising the verified git range

dispat writes loose objects into a local mailbox itself only for git 2.31 to 2.56
(`looseObjectStoreGitMaximumMinorVersion` in `services/dispat/internal/gitx/loose_object_store.go`). A newer git leaves
every write to git processes, and each store says so once in a warning. Raise the ceiling only after checking the new
release against what that code copies from git:

- Loose objects are still not synced by default on Linux and macOS: the default `core.fsync` components and
  `core.fsyncObjectFiles`.
- A loose object is still written the same way: default compression, mode `0444`, `tmp_obj_` names, and link or rename
  as `core.createObject` says.
- `git cat-file --batch` still scans the pack folder again on a miss.
- A setting or repository extension the release adds that changes how objects are written joins
  `looseObjectStoreWriteSettings` or `looseObjectStoreKnownExtensions`, or is declined.

Then run the gitx tests and the path mailbox integration tests with that git first on the `PATH`:
`go test ./internal/gitx -run 'LooseObject|LocalRemote|SharedObjectReader'` in `services/dispat`, and
`go test . -run PathMailbox` in `tests/integration`. Raise the constant and the range the docs state in the same commit.

## Logging

Use trace for detailed event flow, debug for decisions and diagnostic context, info for meaningful user-visible progress and outcomes, warn for recoverable conditions, and error for failures. Avoid duplicate reports of the same error. Include safe repository/package identifiers and stage names so concurrent work can be followed. Redact credentials in remotes, commands, headers, and errors. Never log an entire environment or token-bearing script.

The levels answer different questions, and choosing the wrong one makes a run unreadable:

| Level | What belongs there |
|-------|--------------------|
| `error` | Something failed: a package that could not build or publish, or a record that could not be written after a release was already out. |
| `warn` | Something recoverable that the reader wants to know about. Every `W` diagnostic lives here. |
| `info` | The default, and the story of the run: the plan, which package published at which tag, and how the run ended. Enough to read a CI log and know what shipped. |
| `debug` | How the run decided: which configuration file was read, which folder is the root, which folder each package is scoped to, and the plan's phases. |
| `trace` | Every operation, one line each: every Git command with its arguments and duration, every dependency edge, every package's baseline, window, bump and next version. Verbose on purpose. |

## Documentation and review

Explain the user outcome before implementation details. Use short direct sentences, runnable examples, and descriptive links. Keep README copy slightly formal and the CCME specification formal. Avoid decorative em dashes, unsupported superlatives, and promises of automatic recovery from ambiguous uploads. Any language is supported through configured commands; list built-in manifest support separately.

State repository conventions, design rules, and style requirements directly. Do not attribute them to a user's request, an author's preference, or a conversation. Preserve technical authorship credits and distinguish verified historical outcomes from reported ones.

Update current documentation and examples with behavior changes. Historical version snapshots describe their released binaries and must not be rewritten to advertise unreleased features. Report unresolved findings, incomplete validation, and optional cleanup in the conversation with their impact. A passing suite is evidence for the cases it exercises, not a guarantee that every future release will succeed.
