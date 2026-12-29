# Release records

Use this page to configure what dispat records after a package publishes:

- [`changelog`](#changelog) writes release notes into a file in the package.
- [`github`](#github) creates a GitHub release when the package opts in, or for all packages when configured.
- [`commit`](#commit) optionally commits generated files, places the release tags on that commit, and pushes them.

Set `changelog` and `github` defaults at the root, then [override individual fields](./packages.md) for a space or
package. The two records share the formatting options below.

## Entry format options (shared by `changelog` and `github`)

| Key                 | Default            | Description                                                                                                                                    |
|---------------------|--------------------|------------------------------------------------------------------------------------------------------------------------------------------------|
| `dateFormat`        | `2006-01-02`       | Go time layout for the entry date.                                                                                                             |
| `breakingTitle`     | `Breaking Changes` | Section title for breaking changes.                                                                                                            |
| `featuresTitle`     | `Features`         | Section title for features.                                                                                                                    |
| `fixesTitle`        | `Fixes`            | Section title for fixes.                                                                                                                       |
| `dependenciesTitle` | `Dependencies`     | Section title for provider updates.                                                                                                            |
| `releaseName`       | none               | What the release is called. On GitHub it replaces the release name (the tag by default). In a changelog it writes a sub-header under the entry's date line. See [Your own words around an entry](#your-own-words-around-an-entry). |
| `header`            | none               | Lines written inside every entry, above the sections.                                                                                          |
| `footer`            | none               | Lines written inside every entry, after the sections.                                                                                          |
| `authors`           | off                | Attributes the entry to the people who wrote it. See [Attributing an entry to its authors](#attributing-an-entry-to-its-authors).               |
| `sections`          | the built-in order | The entry's sections and the order they render in, the built-ins and sections of your own together. See [Choosing the sections and their order](#choosing-the-sections-and-their-order). |
| `dependencyLink`    | off                | Links each dependency line to the release the provider moved to. See [Linking a dependency line to its release](#linking-a-dependency-line-to-its-release). |
| `commitRefs`        | off                | Names the commit behind each entry line, optionally as a link. See [Naming the commit behind a line](#naming-the-commit-behind-a-line).         |
| `noChangesText`     | the built-in lines | Replaces the line an entry with nothing to group carries. See [What an entry with no sections says](#what-an-entry-with-no-sections-says).      |

`releaseName`, `header`, `footer` and `noChangesText` are interpolated, as are the URL templates `dependencyLink` and
`commitRefs.link` take. See [Variables in record text](#variables-in-record-text).

## Attributing an entry to its authors

Enable `authors` to credit commit authors in changelog entries and GitHub release bodies. Attribution is off by
default.

| Key         | Default    | Description                                                                                                                                       |
|-------------|------------|-----------------------------------------------------------------------------------------------------------------------------------------------------|
| `placement` | `off`      | Where the authors appear: `off`, `inline` (a `(by ...)` suffix on each entry line), `section` (one list under its own heading) or `both`.          |
| `format`    | `fullname` | How one author is written: `fullname`, or `username` for the local part of the email address.                                                      |
| `commits`   | `ccme`     | Which commits the section counts: `ccme` for the ones behind the entry's own lines, `all` for every commit in the release window.                  |
| `include`   | none       | Only authors matching one of these globs are listed. An empty list admits everyone.                                                                |
| `exclude`   | none       | Authors matching one of these globs are dropped. Applied after `include`, and it wins.                                                             |
| `title`     | `Authors`  | The heading of the section.                                                                                                                        |

### Where the identity comes from

dispat reads the author's name and email from Git, plus names in `Co-authored-by` trailers. It makes no API calls to
look up identities, so attribution also works outside GitHub and does not depend on later profile changes.

dispat reads the *author* rather than the committer. A rebase, a cherry-pick or a squash-merge rewrites the committer
and leaves the author alone, so the committer would credit whoever last moved the commit. A `Co-authored-by` trailer
repeating the commit's own author adds nothing, which is the shape a squash-merge of one person's own branch produces.

Authors are deduplicated by email address, ignoring case. Two commits with the same address count as one author even
if the recorded names differ. Name comparisons also ignore case.

### `ccme` against `all`

`commits: ccme` counts the commits behind the entry's own lines. The list and the lines above it then describe the
same work, and everything that narrows the lines narrows the list with them: a prerelease is attributed to its own
changeset, a graduation to the whole train it collects, and a reverted entry takes its attribution out with it.

`commits: all` counts every commit in the release window instead, including those whose messages are not release
records at all. This credits the person who wrote a build fix or a dependency bump outside the convention, at the
cost of naming people no line above mentions. It changes the section alone. An inline suffix can only ever name the
authors of a line that exists.

### Filtering with `include` and `exclude`

Both lists hold case-insensitive globs, where `*` matches any run of characters. Each pattern is tried against the
full name, the username and the email address, and matches on any of the three, because an operator writing a filter
is thinking of a person rather than of a field.

`include` runs first and an empty list admits everyone. `exclude` runs afterwards and wins, which is the only order
that lets a wide-open include coexist with a narrow refusal:

```yaml
changelog:
  authors:
    placement: both
    include: ["*"]
    exclude: ["*[bot]*"]
```

An entry whose authors are all filtered away is written without the section rather than with an empty one.

### The section's place in an entry

The section follows the sections it attributes and precedes both the `### Release` details a GitHub release carries
and the entry's `footer`. The footer stays last on purpose: [self-update](../reference/self-update.md) reads release
notes by cutting at the `---` a release footer conventionally opens with, so a block written after it would be cut
away with the footer.

Authors are listed in the order the release collected its commits, newest first, rather than by the size of the
change each of them happened to make.

## Linking a dependency line to its release

Set `dependencyLink` to link providers in the dependencies section to their new releases. With no setting, dependency
lines are plain text.

```yaml
changelog:
  dependencyLink: auto
github:
  dependencyLink: auto
```

A linked line names the provider, links the name, and keeps the movement after it:

```markdown
### Dependencies

- [core](https://github.com/acme/monorepo/releases/tag/core@1.4.0): 1.3.2 -> 1.4.0
```

`auto` derives the URL from the package's own [`github`](#github) owner and repo, as
`https://github.com/{owner}/{repo}/releases/tag/$DISPAT_DEP_TAG`. The tag is the provider's own, rendered through the
provider's [`tagFormat`](./versions.md#tagformat), so the link points at the release that exists rather than at a name
dispat guessed. A configuration that names neither the owner nor the repo falls back to `$GITHUB_REPOSITORY`, which
every run inside GitHub Actions already carries. A configuration that names one of the two is taken as written, and
`auto` declines rather than crossing the half you wrote with the half the workflow happens to supply. The changelog
destination borrows the package's `github` block for all of this, including its `apiUrl`, because a file has no forge
coordinates of its own.

Anything else is a URL template, interpolated the way the rest of an entry's text is, with the
[dependency variables](#the-variables-a-line-adds) added on top:

```yaml
changelog:
  dependencyLink: "https://git.acme.example/${DISPAT_DEP_NAME}/-/tags/${DISPAT_DEP_TAG}"
```

A template always wins over `auto`, because a template is what you write when the derivation is not what you want.

`off` writes the plain line, spelled out as a value. An omitted key inherits the broader layer, so a package under a
space that turned linking on has no other way to turn it off:

```yaml
spaces:
  libs:
    changelog:
      dependencyLink: auto
packages:
  vendored:
    changelog:
      dependencyLink: off
```

Several cases write the plain line instead of a broken link. `auto` declines when the owner and the repo cannot be
resolved, and when [`github.apiUrl`](#github) points anywhere other than github.com, since a GitHub Enterprise
installation serves its web pages on a host the API URL does not state. It declines again when the provider's tag is
unknown, which is what a [`dispat changelog`](../cli/changelog.md) step aligned to a run's environment sees: the
movement is stated there and the tag it was published under is not. A template that expands to nothing declines the
same way, and is expanded even without a tag, since a template need not name one. A record is published and permanent,
so a link leading nowhere is worse than no link, and the decision is reported at debug level rather than guessed at.

## Naming the commit behind a line

`commitRefs` appends the commit an entry line came out of to the line, so a reader can reach the change itself. It is
off by default.

| Key         | Default                | Description                                                                                                     |
|-------------|------------------------|-----------------------------------------------------------------------------------------------------------------|
| `placement` | `off`                  | Where the reference goes: `off`, or `suffix` for the end of the line.                                            |
| `format`    | `$DISPAT_COMMIT_SHORT` | The reference's text. Interpolated, with the [commit variables](#the-variables-a-line-adds) added.               |
| `link`      | none                   | Empty and `off` write the text plain, `auto` derives the forge URL, and anything else is a URL template.         |

```yaml
changelog:
  commitRefs:
    placement: suffix
    link: auto
```

The reference appears after the description and any correction note, before author attribution:

```markdown
- read the manifest before the lock file ([a1b2c3d](https://github.com/acme/monorepo/commit/a1b2c3d)) (by Ada Lovelace)
```

`auto` derives `https://github.com/{owner}/{repo}/commit/$DISPAT_COMMIT` from the same coordinates
[`dependencyLink`](#linking-a-dependency-line-to-its-release) uses, and declines the same way, leaving the plain
`(a1b2c3d)` behind. `link: off` writes the plain reference as a value, which is how a package switches off a link its
space configured; `placement: off` switches off the reference itself.

A line dispat has no commit id for renders without a reference rather than with one that resolves nowhere. This happens
only where the git implementation reports no sha and an internal key stands in for it. The recorder reports it once per
release as [`W240`](../reference/plan-errors.md#a-record-that-renders-less-than-it-was-asked-to), naming the package and
how many lines it covers.

## Choosing the sections and their order

An entry groups its lines by the bump each commit carries: breaking changes, then features, then fixes, then the
dependency updates. `sections` states a different order, and adds sections of your own that claim commit types out of
that grouping.

A list of built-in names reorders the four and needs nothing else. A bare string names a built-in, and so does an
object carrying only a title:

```yaml
changelog:
  sections: [fixes, features]
```

An element with a `types` list is a section of your own. It needs a `title`, and it may declare the version bump its
types carry:

```yaml
changelog:
  sections:
    - breaking
    - title: Added
      types: [add]
      bump: minor
    - features
    - title: Documentation
      types: [docs]
      bump: patch
```

| Key     | Description                                                                                                                                    |
|---------|--------------------------------------------------------------------------------------------------------------------------------------------------|
| `title` | The section's heading. On an element with no `types` it is the built-in's key instead: `breaking`, `features`, `fixes` or `dependencies`, matched case-insensitively. |
| `types` | The commit types this section claims, matched case-insensitively against the type each commit was written with. An element carrying types is a section of your own. |
| `bump`  | Optional, and only on a section of your own: the bump those types carry (`none`, `patch`, `minor` or `major`), merged into the [parser's type table](./parser.md#parser). |

Sections render in the order you list them. **Omitted built-in sections are appended**, in their default relative
order. For example, a list containing one custom section puts it above all four built-in sections; it does not hide
any release notes.

Three things are refused when the config loads: a built-in listed twice, an element with no `types` whose title is not
a built-in's key, and one commit type claimed by two sections of the same destination.

### The bump a section declares

`bump` is what makes a type dispat has never heard of releasable. Declaring the section that renders `add` is enough,
and [`parser.types`](./parser.md#parser) needs no separate entry for it.

The declaration merges into the one type table the whole repository parses with, so two levels declaring the same type
with different bumps are refused while two agreeing declarations are fine. That is how the two destinations of one
package restate the same section without conflict. The merge lands on the standard table rather than replacing it, so
declaring a section never costs the repository `feat` and `fix` the way a bare `parser.types` map does.

Because the table is the repository's, the declaration belongs in the root configuration file. A `bump` written in a
[package's or space's own config file](./packages.md#in-folder-configuration-files) is refused as that folder is
discovered: the parser is built before the folder is read, so the type would render under its section without ever
becoming releasable.

A type whose bump resolves to `none` never reaches an entry at all. It releases nothing, so it is not part of any
release's notes, and a section claiming only such types never appears.

### What each section claims

A line is grouped by the first of these that holds:

1. **A breaking change always renders under the breaking section**, regardless of its commit type. For example,
   `add(x)!:` belongs under "Breaking changes", so its compatibility impact remains visible.
2. A section of your own claiming the commit's type takes it.
3. Everything else falls to the bump-keyed built-in it always had.

A built-in keeps its configured title wherever it is ordered. `breakingTitle`, `featuresTitle`, `fixesTitle` and
`dependenciesTitle` name the four, and `sections` only says where each of them goes.

A `sections` list [states a package's whole order](#overriding-a-list) rather than adding to the one it inherited, the
way `header` and `footer` do.

## What an entry with no sections says

An entry is never empty. A release with nothing for its notes to group renders a single line naming the cause, and
`noChangesText` replaces that line with your own:

```yaml
changelog:
  noChangesText: "Released with the group. What changed is in https://github.com/acme/monorepo/blob/main/core/CHANGELOG.md"
```

The text is interpolated like every other record line, so a ride release can name the version it moved to or link the
package that actually changed. An expansion that comes out empty, or that comes out as whitespace alone, falls back to
the built-in lines rather than standing, because such an expansion is a template naming variables nobody set rather
than an instruction to publish an empty entry. The fallback is reported as
[`W241`](../reference/plan-errors.md#a-record-that-renders-less-than-it-was-asked-to), once per release and per record,
since nothing in the written entry shows that a sentence was configured at all.

The sentence must contain no horizontal rule: no line of three or more `-`, `*` or `_` characters, at the head of the
text or anywhere inside it. That is where [self-update](../reference/self-update.md) cuts a release's notes, so
everything from the rule down would never be shown to anyone reading them. dispat refuses it when the config loads
rather than at the release that would have published it.

Unlike the link keys, `noChangesText` has no `off` spelling. A nearer layer can replace an inherited sentence with one
of its own, and it cannot take the inherited sentence away: the entry falls back to the built-in lines only when no
layer states one. Write the built-in wording out as the package's own sentence where a package under a configured space
should read the way an unconfigured one does.

## `changelog`

| Key       | Default        | Description                                   |
|-----------|----------------|-----------------------------------------------|
| `enabled`    | `true`         | Write a changelog file per published package.                                          |
| `channels`   | every release  | Which releases get an entry. See [Choosing the channels that record](#choosing-the-channels-that-record). |
| `file`       | `CHANGELOG.md` | Path relative to the package folder.                                                   |
| `fileTitle`  | `# Changelog`  | Heads the file, above every entry. Takes the [line shapes](#your-own-words-around-an-entry) `header` and `footer` take, so it can be several lines and can differ per package. |
| `entrySpacing` | `2`          | Blank lines between the new entry and the entry below it, from 1 to 10. See [The seam between entries](#the-seam-between-entries). |
| *format*     |                | All entry format options above.                                                        |

For a solo package declared with `path: src` or `path: lib`, set `file: ../CHANGELOG.md` to keep the changelog at the
repository root. Add `CHANGELOG.md` to [`commit.include`](#commit) to stage it in the release commit. The changelog
path is package-relative; the include path is repository-relative. See [One root manifest](../examples/single-package.md#one-root-manifest)
for the complete configuration.

dispat prepends new entries below the title, newest first. A file that does not open with the configured title keeps
everything above its first entry heading where it is, and the new entry goes below that. See
[Existing changelogs and history](../examples/adopting.md#existing-changelogs-and-history).

### Which changes appear in the notes

Entries group notes into breaking changes, features, fixes, and provider updates. The commits included depend on the
release:

- A stable release includes pending commits since the package's last release.
- Each prerelease includes **only its new changeset**. For example, `beta.1` does not repeat `beta.0`'s notes.
- A graduation to stable includes **the whole prerelease train**, back to the last stable tag. Provider updates show
  their movement over that whole period, even when earlier prerelease entries documented each step.

Only the notes use this narrower prerelease window. The version calculation still includes the whole train, so a
breaking change in `beta.0` keeps the graduation at the next major. The same note windows apply to the
[GitHub release body](#github) and the
[`DISPAT_BREAKING_CHANGES` / `DISPAT_FEATURES` / `DISPAT_FIXES` variables](../reference/environment.md#release-notes-data).
Run [`dispat preview`](../cli/preview.md) to see exactly what the next entry would contain.

The dependencies section lists the providers whose movement this release picks up because they forced it or released
beside it. A range silently reconciled to a provider released in an *earlier* run is deliberately not listed. That is
[the auto-version pickup](./autoversion.md#picking-up-providers-released-without-you), visible in the manifest diff and
as `W197`, and documented by the provider's own release.

**An entry is never empty.** A release can be admitted to the plan with nothing for its notes to group. This happens
for a version set by an exact `Release-As`, a channel transition carrying no new work, pending work its own reverts
cancel out, or a [shared-versioning ride](../reference/releasing/versioning.md#the-changelog-entry-a-passenger-gets).
Each of these renders a single line naming the cause instead of an empty body, in the changelog entry and the GitHub
release body alike:

```markdown
No changes: a version set by Release-As.
No changes: a channel transition, beta -> stable.
No changes: the pending work and its reverts cancel out.
No changes: a version bump to keep the versioning group on one version.
```

Set [`noChangesText`](#what-an-entry-with-no-sections-says) to say something of your own instead, such as where the
work behind a shared-versioning ride is actually written down.

A changelog write is idempotent. dispat leaves a file untouched if it already carries the entry for the planned tag (a
line starting `## <tag> (`) and reports the skip as `W226`. That makes the [`dispat changelog`](../cli/changelog.md)
step command safe to run before the release, because the entry it writes lands inside the release commit, and the
release stage's own recorder finds it and skips.

### The seam between entries

`entrySpacing` controls the blank lines between a new entry and the one below it. dispat ends the new entry with a
single newline, then adds exactly that many blank lines.

The count applies at that seam alone. Nothing already in the file is rewritten: the entries below keep the spacing and
the line endings they were written with, and lowering the setting today closes up no gap last year's releases left.
`entrySpacing` belongs to the changelog file only, since a GitHub release body is one document with no entry under it.

## `github`

| Key        | Default                   | Description                                                                                                                                                                                                                                                            |
|------------|---------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `enabled`  | `true`                    | Create a GitHub release per published package that exported [`DISPAT_EXPORT_GITHUB`](../reference/environment.md#script-artifacts).                                                                                                                                                |
| `allPackages`  | `false`                  | Create a release for every published package, even when no script exported `DISPAT_EXPORT_GITHUB`. The export then only adds assets. Default: the export is the per-package opt-in. |
| `draft`    | `false`                   | Create every release as a draft, for a person to publish after reading it. A draft carries no tag ref until it is published, so nothing that resolves a release by its tag sees it meanwhile: [`dispat install`](../cli/install.md), [self-update](../cli/self-update.md) and the alias-tag chain all skip it. A re-run finds the draft through the repository's release listing and skips it (`W224`), so a flow converges on one draft rather than a stack of them. Turning this off again leaves any draft already created where it is: dispat creates the published release beside it, and the stale draft is yours to delete. |
| `channels` | every release             | Which releases get a GitHub release. See [Choosing the channels that record](#choosing-the-channels-that-record). A created release is flagged as a prerelease on GitHub whenever the version is one, whatever this says.             |
| `owner`    | from `$GITHUB_REPOSITORY` | Repository owner. The environment supplies the pair only when neither `owner` nor `repo` is configured, so a half-written pair fails rather than being completed from a second source. A source of a control repository or a peer of a linked fleet never reads `$GITHUB_REPOSITORY`: configure the pair in its own configuration.                                                                                  |
| `repo`     | from `$GITHUB_REPOSITORY` | Repository name. Configured together with `owner`, or by neither of them.                                                                                                                                                                                              |
| `apiUrl`   | `https://api.github.com`  | REST endpoint. Set this for GitHub Enterprise.                                                                                                                                                                                                                              |
| `tokenEnv` | `GITHUB_TOKEN`            | Name of the environment variable holding the API token.                                                                                                                                                                                                                |
| *format*   |                           | All entry format options above. The release body contains the sections, with `header` and `footer` around them. The `## pkg@version (date)` header line used in changelog files is omitted, since GitHub shows the release's name and its own date, so `dateFormat` has no effect here. `releaseName` sets the release's name, which otherwise is the tag. |

By default, GitHub releases are **opt-in per package and per run**. A package opts in by exporting
[`DISPAT_EXPORT_GITHUB`](../reference/environment.md#script-artifacts) from one of its scripts. Without that export,
dispat skips the package with an info-level notice. Set `allPackages: true` to create a GitHub release for every
published package; the export then only supplies assets.

The release is named after the tag (`pkg@1.3.0`). Its body is the rendered changelog sections under the same
[release-notes windowing](#changelog). A prerelease's release documents only its own changeset, and a graduation
documents the whole train.

**A body over GitHub's limit.** GitHub refuses release notes longer than 125,000 characters. dispat keeps a body
within 120,000 characters, counted as characters rather than bytes. A longer body loses entries from the end of its
sections, whole entries only, and the sections close with one line saying where the notes continue: the package's
changelog file at the release tag, for example
`The release notes continue in [packages/core/CHANGELOG.md](https://github.com/acme/mono/blob/core@1.3.0/packages/core/CHANGELOG.md).`
The header, the authors, the `### Release` details and the footer are kept. When the changelog does not record the
release, the line links the package folder's commit history at the tag instead. On GitHub Enterprise, the line names
the file and the tag without a link, because the API URL does not say where the web pages are. The cut is logged once
as [`W245`](../reference/plan-errors.md#a-record-that-renders-less-than-it-was-asked-to), and the release it creates
carries every asset the package exported, as an uncut one does. A body within the limit is sent exactly as rendered. Any other refusal from GitHub still fails the package.

dispat handles credentials in two steps. When `enabled` but no repository or token can be resolved at runtime, GitHub
releases are skipped with a warning rather than failing the run. A configuration that *does* resolve is **verified
against the API before any release work starts** (`GET /repos/{owner}/{repo}`). This verification happens whether the
release commit is enabled or not, so misconfigured credentials fail the run before anything is built.

**Which commit the release points at.** A GitHub release hangs off its tag, and GitHub resolves the tag by name on the
*remote*. If the tag already exists there when the release is created, the release attaches to exactly the commit it
marks. If not, GitHub creates the tag ref at the default branch head. Per mode:

| Mode                                                         | Tag ref on GitHub                                   | Release body                                             |
|--------------------------------------------------------------|-----------------------------------------------------|----------------------------------------------------------|
| [`commit`](#commit) disabled (default)                       | Default branch head, until CI pushes the local tag  | The notes alone                                          |
| `commit` enabled, `push` off                                 | Default branch head, until you push                 | Documents the release commit SHA and tag (`### Release`) |
| `commit` enabled, `push` on                                  | Pinned to the release commit via `target_commitish` | Documents the release commit SHA and tag                 |
| [`PACKAGE_<KEY>`](../reference/environment.md#script-artifacts) exported | Pinned to the exported hash via `target_commitish`  | Documents the exported hash                              |

In the usual CI setup with `commit` disabled (a job on the default branch, tags pushed right after the run) the branch
head and the released commit coincide. They can differ if the run released another branch or the push never happened.
With `commit` enabled, releases move to the end of the run and, under `push`, are created after the push, when the SHA
exists on the remote.

A draft is the one release that points at nothing yet. GitHub stores the `target_commitish` on the draft and creates
the tag ref when the release is published, so the table above describes where the tag lands at that moment rather than
when dispat created the release. The commit a pushed release commit names is still the commit the published draft
attaches to.

The export's value names the **release assets**. This is a whitespace-separated list of absolute paths to existing
files. dispat uploads each one (named after the file, `application/octet-stream`) right after the release is created,
even in `commit` mode where the release itself moves to the finalize phase. An invalid entry (a relative path, a
missing file, a directory) is skipped with a warning while the release and the remaining files go through. A failed
upload of a valid file is a [critical recording failure](../internals/architecture.md#after-the-point-of-no-return).
The package stays published, and the run exits `1`.

**Creating a release twice.** A release the repository already carries for the planned tag is a skip (`W224`), not the
API's duplicate-tag rejection. Run a release again after a later stage failed, and the
[`dispat github`](../cli/github.md) step command converges instead of failing. A draft is recognised the same way,
through the repository's release listing rather than the tag it names, which dispat reads only when `draft` is on.

## Your own words around an entry

Use `header`, `footer`, `releaseName`, and `fileTitle` to add text around the notes generated from commits. Common uses
include installation instructions, a package link, a separator between entries, or a descriptive release name.

Here is where each one lands in a changelog file:

```markdown
# Changelog                      <- fileTitle, once at the top of the file

## core@1.2.0 (2026-08-11)       <- the entry, one per release

### Winter release              <- releaseName, when you set one

Built from the acme monorepo.   <- header

### Features

- add streaming

[Full changelog](...)           <- footer

## core@1.1.0 (2026-07-02)      <- the previous entry, with its own header and footer
```

A GitHub release has no file to head, so `fileTitle` does not apply there. `releaseName` becomes the release's own name
rather than a line in its body. The body reads: `header`, the sections, the `### Release` block when
[commit mode](#commit) is on, then `footer`.

`header` and `footer` are written **inside every entry**, not once per file. Each entry keeps the text it was written
with, so changing a footer today does not rewrite what last month's release said.

### Writing the lines

A list holds three kinds of element, and you can mix them freely:

```json title="dispat.json"
{
  "changelog": {
    "footer": [
      "Thanks for reading.",
      ["", "Questions? Open an issue."],
      { "line": "Published from the acme monorepo.", "space": "libs" }
    ]
  }
}
```

* A **string** is one line. An empty string is a blank line, which spaces a block out.
* An **array of strings** is several lines, written one after another.
* An **object** is one or more lines plus the filters that decide which packages get them. `line` holds the text, as a
  string or an array of strings.

Each block is already separated from what surrounds it by one blank line. You only need an empty string where you want
more space than that.

### Choosing which packages a line reaches

Three optional filters narrow an object to part of the workspace:

| Filter    | Matches against                                                                                          |
|-----------|----------------------------------------------------------------------------------------------------------|
| `package` | The package name.                                                                                        |
| `space`   | The name of the [space](./spaces.md) the package belongs to.                                              |
| `group`   | The package's [versioning group](./spaces.md#versioning-groups). A package that shares its version with nothing belongs to no group, so a `group` filter never selects it. |

Each takes one name or an array of names. They match the same way the `--package`, `--space` and `--group` flags do:
case-insensitively, with `*` standing for any run of characters.

### Choosing which releases a line reaches

A fourth filter, `channels`, asks about the release rather than the package. Use it to put a line into the prereleases
and keep it out of the stable entry, or the other way around:

```json title="dispat.json"
{
  "changelog": {
    "header": [
      { "line": "This is a test build. Do not depend on it.", "channels": "*" }
    ],
    "footer": [
      { "line": "Supported until the next major.", "channels": "stable" }
    ]
  }
}
```

It takes one value or an array of them, matched case-insensitively:

| Value      | Reaches                                                                                             |
|------------|-------------------------------------------------------------------------------------------------------|
| `stable`   | Stable releases.                                                                                    |
| `*`        | Every prerelease, whatever its channel is called, and no stable release.                            |
| a name     | The named [channel](../concepts.md#prereleases-and-channels) alone, such as `beta` or `rc`.         |

A line with no `channels` reaches every release. `channels` combines with the package filters the same way the others
do. A line naming a package and a channel is written where both hold.

It does not apply to `fileTitle`, which is written once at the top of the file and matched against on the next release.
A title that changed with the channel would be written again every time the channel moved. dispat refuses it in the
config rather than producing a file with several titles.

```json title="dispat.json"
{
  "changelog": {
    "footer": [
      { "line": "Internal package, no support promised.", "package": ["@acme/internal-*", "scratch"] },
      { "line": "Released together.", "group": "core-libs" }
    ]
  }
}
```

Several values under one filter mean *any of them*. Several filters together mean *all of them*. A line with both
`space` and `group` reaches only packages that match each. A line with no filters at all reaches every package, which
is what a bare string is.

### Overriding a list

A [package override](./packages.md) that sets a list states that package's whole list. It does not add to the one it
inherited. The filters are how a workspace-wide list reaches some packages and not others, so there is one place to
look for what a package writes.

```json title="dispat.json"
{
  "changelog": { "footer": ["shared"] },
  "packages": {
    "core": { "changelog": { "footer": ["core only"] } }
  }
}
```

Core writes `core only`. Every other package writes `shared`.

Configure `header` and `footer` in the file; they have no command-line flags.
`releaseName` and `fileTitle` do have flags on the step commands, `--release-name` and `--file-title`. Each flag
replaces the configured value for that one invocation.

Every key of `authors` has a flag on both [`dispat changelog`](../cli/changelog.md) and
[`dispat github`](../cli/github.md): `--authors`, `--authors-format`, `--authors-commits`, `--authors-include`,
`--authors-exclude` and `--authors-title`. Each one replaces the configured value for that invocation, field by
field, with the two lists replacing whole. A flag naming a value the setting does not admit is refused before
anything is planned, in the words the configuration file would have been refused in.

## Variables in record text

`releaseName`, `header`, `footer` and `fileTitle` expand `$VAR` and `${VAR}`. One configured line can name the package
and the version it belongs to:

```json title="dispat.json"
{
  "github": {
    "releaseName": "${DISPAT_PACKAGE} ${DISPAT_VERSION}",
    "footer": [
      "",
      "Changelog: https://github.com/acme/monorepo/blob/${DISPAT_TAG}/packages/${DISPAT_PACKAGE}/CHANGELOG.md"
    ]
  }
}
```

Three sources answer, in this order:

1. The releasing package's own [`DISPAT_*` variables](../reference/environment.md): its name, version, channel, tag and
   the rest. These are the same variables your scripts receive, so a footer and a publish script name the release the
   same way.
2. Anything the package's scripts [exported](../reference/environment.md#script-artifacts), as `DISPAT_ARTIFACT_<NAME>`.
   This is how a footer links an artifact the run itself produced.
3. The process environment.

A variable absent from all three sources expands to an empty string.

### The variables a line adds

Two settings interpolate against something narrower than a release. Each adds its own names on top of the three sources
above, and a name it does not define falls through to them:

| Variable              | Added for                                                          | Holds                                                                                     |
|-----------------------|--------------------------------------------------------------------|-------------------------------------------------------------------------------------------|
| `DISPAT_DEP_NAME`     | [`dependencyLink`](#linking-a-dependency-line-to-its-release)      | The provider the line is about.                                                           |
| `DISPAT_DEP_FROM`     | `dependencyLink`                                                   | The version the consumer shipped against before.                                          |
| `DISPAT_DEP_TO`       | `dependencyLink`                                                   | The version it picks up.                                                                  |
| `DISPAT_DEP_TAG`      | `dependencyLink`                                                   | The provider's release tag for `DISPAT_DEP_TO`, rendered through the provider's own `tagFormat`. |
| `DISPAT_COMMIT`       | [`commitRefs`](#naming-the-commit-behind-a-line)                   | The full sha of the commit the line came out of.                                          |
| `DISPAT_COMMIT_SHORT` | `commitRefs`                                                       | The same sha, abbreviated to seven characters.                                            |

They are scoped to the line being rendered rather than to the release, which is why they are not among the release's
own `DISPAT_*` variables: a release has no one commit and no one provider.

Two things worth knowing:

* **Everything in the environment expands, secrets included.** `${GITHUB_TOKEN}` in a footer would publish your token.
  Only name variables you mean to show.
* **A `fileTitle` must not contain anything that changes between releases.** The title is written once and matched
  against on the next release so it is not duplicated. A title holding `${DISPAT_TAG}` looks different every time and
  the match fails. What the file opens with is then read as the file's own preamble: the file keeps the title it
  already carries, the configured one is never written into it again, and every later entry goes below. Package and
  space names are safe; versions and tags are not.

## Choosing the channels that record

Both records write on every channel by default. A `1.3.0-beta.0` earns a changelog entry and a GitHub release just like
a stable version does. `channels` names the ones that do, on either object. It is one of the fields a package may
[override](./packages.md), so the choice can be per package.

The most common setting keeps the changelog a history of the stable line:

```json title="dispat.json"
{
  "changelog": { "channels": ["stable"] },
  "github": { "channels": ["stable"] }
}
```

It takes the same values a line's [`channels`](#choosing-which-releases-a-line-reaches) does: `stable`, `*` for every
prerelease, or a channel name such as `beta`. Naming nothing at all is the default, every release. Set
`["stable", "beta"]` to record the stable line and the betas while an rc leaves nothing behind. Set `["*"]` for the
opposite of the example above.

Nothing else about a held-back release changes. It is still planned, still built, still published and still tagged.
Only the records are held. The betas of a version leave nothing behind, and the **graduation** to stable writes the one
entry and creates the one release covering the whole train, under the [release-notes windowing](#changelog) that
already collects it. Each skipped record is reported at info level with the channel it was on, so a run says what it
held back and why.

Because a list states the whole restriction rather than adding to an inherited one, a package under a restricted
workspace opts back in by naming both halves:

```json title="dispat.json"
{
  "changelog": { "channels": ["stable"] },
  "packages": {
    "core": { "changelog": { "channels": ["stable", "*"] } }
  }
}
```

Every package records its stable releases only; `core` records everything.

On GitHub this decides which releases are **created**. Whether a created release is marked as a prerelease is decided
by the version itself and is not configurable. A `1.3.0-beta.0` that gets a release always gets a prerelease one.

## `commit`

| Key             | Default                  | Description                                                                                                                                                                                                                                                                                                                                                                                       |
|-----------------|--------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `enabled`       | `false`                  | Create one release commit at the end of a successful run. In a control repository or a linked fleet, each published package gets its own release commit in the repository that owns it, followed by the control checkpoints or link settlements that record the new revisions.                                                                                                                                                                                                                                                                                                                                         |
| `messageFormat` | `chore(release): {tags}` | Template. `{tags}` and `{packages}` become comma-separated lists.                                                                                                                                                                                                                                                                                                                                 |
| `push`          | `false`                  | Push release records. Each published package gets a remote receipt before optional recorders or dependent publication. With `enabled` on, finalization atomically pushes the branch and release tags while deleting the receipts. With `enabled` off, each tag push consumes its receipt. In a control repository or a linked fleet, a tag-only record uses the same receipt and pushes no branch. A stop before the receipt reaches the remote still requires destination identity verification. |
| `branch`        | unset                    | In polyrepository mode, the target branch for release-commit pushes. Required for a detached checkout only when it will push a branch. |
| `force`         | `true`                   | Write a tag this repository already carries at the release's own commit, instead of failing on it. The branch is never force pushed, a release tag found at a different commit is left as it is, and a release tag on the remote is never replaced at all. See [Force](#force) below. `dispat commit --no-force` turns it off for one invocation.                                                                     |
| `remote`        | `origin`                 | Remote to push to.                                                                                                                                                                                                                                                                                                                                                                                |
| `name`, `email` | unset                    | The git identity every commit and annotated tag dispat creates is authored under, so a CI run needs no `git config` step. Unset values fall back to git's own configuration.  |
| `verify`        | `true`                   | Verify remote access (`git ls-remote`) before any release work when `push` is enabled, read the remote's release tags for the same check, and read the release lock back before each publication. Set `false` to skip all three, e.g. for a remote that rejects ls-remote but accepts pushes. The run then warns that it did not compare the records, because a checkout missing one the remote holds can publish that version a second time, and that it cannot withhold a publication from a run that took its lock over. A release with worker links refuses `false` with `E225`. |
| `include`       | none                     | Extra repo-relative paths the release commit stages on top of the published packages' folders. This includes the shared artifacts a version stage or an [`autoVersion.syncLock`](./autoversion.md) regenerates outside every package folder, a workspace-level lock file (`package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`) first among them. Paths must stay inside the repository. In a distributed release, a package's input check compares an included file only where it reads the package whose folder holds it, or where the include names that file more precisely than that folder; see [publishing on the orchestrator](../distributed-execution.md#publishing-on-the-orchestrator). One that does not exist at commit time is simply not staged. When a package whose version or `syncLock` stage ran does not publish, a single repository re-synchronizes these paths before the release commit so that it records only published versions; see [Shared files of the release commit](../reference/releasing/recovery.md#shared-files-of-the-release-commit). |

**Disabled** (the default), dispat creates no commit at all. Each package's annotated tag is created right after its
publish succeeds and points at the commit the run released from. This is `HEAD` of the checkout, which stays put for
the whole run since nothing is committed. Whatever the release changed on disk (changelog files, version-script
manifest edits) is left in the worktree.

With `push` on, a receipt is pushed before each local release tag is created; each tag and its aliases are then pushed to `remote` before the next
package publishes. The push is create-only: a tag the remote holds at the same commit is the same record written twice
and passes, one it holds at another commit is left there and reported `E221`. The run verifies the remote and compares
its release records before it plans, as a pushing release always does. A checkout on a detached HEAD may push its tags
this way, because no branch is pushed.

With `push` off, pushing the tags is left to CI (`git push origin --tags`). A run stopped after a package published and
before that push leaves the tag only in the runner's checkout, and the next run meets the publication at its destination
instead. See [`publish.adoptPublished`](./spaces.md#publish).

When **enabled**, the run instead finishes with a *finalize phase*. Every published package's folder is staged and
committed in a single commit. The release tags are created **on that commit** rather than during each publish.

The tags therefore cannot reach the remote the moment each package publishes. With `push` on, a *publication receipt*
takes their place: a ref `refs/dispat/receipts/<tag>` recording the planned head, any exported tag target, the package,
the version and the `INTEGRITY` the package exported, pushed right after each publish. Finalize atomically pushes the
branch and release tags while deleting the receipts; aliases are pushed separately after the required records land.
Finalize also runs when a package fails, when the run is interrupted and when the task graph stops early. If a run
is killed after its receipt reaches the remote, a retry with verification enabled and that receipt visible can
finish the record without publishing again after verifying a matching artefact identity. If no identity was
exported, the retry records at the receipt's original commit and replans. See [A run stopped between a publication and its record](../reference/releasing/recovery.md#a-run-stopped-between-a-publication-and-its-record).
No tag listing reads the namespace, so a receipt is never a release record.

Each repository of a [control repository](../control-repository.md#repository-commit-policy) or of
[linked repositories](../choreographed-repositories.md#when-a-record-does-not-reach-its-remote) with `push` on gets the
same receipts on its own remote. Its release push atomically writes the tags and removes the receipt. The push
includes the branch when release commits are enabled. A later run adopts a receipt already on the remote.

The commit carries changelog files, version-script manifest changes and any `include` paths that exist. Add build
outputs to your `.gitignore` or they get committed too. If nothing changed on disk, because changelogs are disabled for
instance, no empty commit is created but the tags are still placed.

One package is an exception. A package whose scripts exported
[`PACKAGE_<KEY>`](../reference/environment.md#script-artifacts) has its tag excluded from the release commit and created
at the exported commit hash instead.

GitHub releases move to the end of the run and document the release commit in their body. What the GitHub side does in
each mode is described under [`github`](#github).

Pushing pushes the branch first and the run's tags after it. A single-repository run requires a checked-out branch (use
`actions/checkout` with a `ref`), and refuses a detached HEAD with
[`E337`](../reference/plan-errors.md#polyrepository-snapshot-and-recording-diagnostics) before it takes the release lock
or builds anything. In polyrepository mode, an explicit `branch` lets a source use a detached,
pinned checkout while naming the branch that receives its release commit. When `push` is enabled, remote access is **verified before any release work starts**
(`git ls-remote`, switched off by `verify: false`), so a misconfigured remote fails the run before anything is built.
The same run also reads the remote's release tags once, under the release lock and before it plans, and refuses a
checkout the remote has records for that it does not hold (`E196`) or names at another commit (`E191`). Before each
publication it reads the [release lock](../reference/releasing/release-lock.md) back and withholds the publication
(`E336`) when another run has taken it over. `verify: false` excuses those reads with the others, and the run warns
that its records were not compared, since a checkout missing one the remote holds can then publish that version again,
and that its lock is not read back. A release that delegates work to worker nodes refuses `verify: false` with `E225`,
because it reads its lock back before every assignment as well. An enabled GitHub configuration is likewise verified
up front, push or not (see [`github`](#github)). A failure during
the finalize phase itself (commit, tag, push, GitHub release) exits 1 with everything else in the phase still done, and
already-published registry artifacts stay published. See
[After the point of no return](../internals/architecture.md#after-the-point-of-no-return).

### Force

`force` (default `true`) decides what happens when a tag is already there **in this repository**.

With it on, a tag this repository already carries at the release's own commit is rewritten (`git tag -f`). Without it,
that tag is left as it is and reported as skipped. Either way a re-run after a partially finished release converges
instead of dying on "tag already exists".

The default is on for two reasons. A tag that is already there is otherwise an error at the very end of a release,
after every artefact is out. And a *moving* tag could never move.

What happens on the remote is not a setting. Every release tag is pushed create-only, so the remote decides in the same
operation that writes it:

- **A tag the remote does not have is created**, which is the ordinary outcome.
- **A tag the remote holds at this release's commit is the same record**, written twice because an earlier answer was
  lost. It is reported as already there and the run carries on.
- **A tag the remote holds at another commit is a published record.** It is left exactly where it is, reported as
  `E221`, and the package stays `published`, because what failed is this run's recording and not its release. Correct
  the tag that is wrong and run again; dispat will not choose for you.
- **A tag the remote declines without holding it is a push that failed.** A hook, a tag rule or a missing permission
  refused the write and the remote records nothing, so the run reports `E224` with the reason the remote gave, and the
  package stays `published`. The tag is already in this checkout: push it from there (`git push <remote> <tag>`) once
  the remote accepts it.
- **Only an alias declared [`moving`](./alias-tags.md) is replaced on the remote.** Moving is what it is for.

Three things `force` deliberately does not do:

- **The branch is never force pushed**, under either setting. A rejected branch push means someone else pushed while
  the run was working. The answer to that is to look, not to overwrite their commits.
- **A release tag found at a different commit is left alone**, in this repository as on the remote. That is reported as
  `E221` and the tag is not written at all, because it is a record some earlier run made. Force means "do not fail
  because the ref exists", not "overwrite whatever is there".
- **The [release lock](../reference/releasing/release-lock.md) is never forced.** Its whole purpose is to fail when the
  name is taken, since a run that took the lock by overwriting somebody else's would be releasing beside them.

The one case force does change for release tags is a tag in this repository on a commit the current branch cannot
reach. dispat's baseline query cannot see it, so nothing planned around it, and the local write simply succeeds. The
push of that tag still asks the remote first, and still leaves a record the remote holds elsewhere where it is.
