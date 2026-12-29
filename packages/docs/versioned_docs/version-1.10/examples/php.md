# Composer packages

This example keeps two Composer packages in one working repository and publishes each to a separate Git repository.
Composer resolves versions from the Git tags in those repositories. dispat updates the constraints and orders PHPUnit
and publication.

## The layout

```
packages/core/composer.json    acme/core
packages/web/composer.json     acme/web, requires acme/core
dispat.json
```

## The configuration

```json title="dispat.json"
{
  "tagFormat": "{name}/v{version}",
  "scripts": {
    "test": "composer install --no-interaction && vendor/bin/phpunit",
    "split": "../../scripts/publish-composer-split \"$DISPAT_PACKAGE\" \"$DISPAT_NEW_VERSION\"",
    "notify": "curl -sf -XPOST -H 'content-type:application/json' \"https://packagist.org/api/update-package?username=$PACKAGIST_USER&apiToken=$PACKAGIST_TOKEN\" -d '{\"repository\":{\"url\":\"https://github.com/acme/'\"$DISPAT_PACKAGE\"'\"}}'"
  },
  "spaces": {
    "packages": {
      "path": "packages",
      "flow": {"build": "test", "publish": ["split", "notify"]},
      "autoVersion": {"enabled": true}
    }
  },
  "packages": {
    "core": {"isBuildWaitingPublish": true},
    "web": {"dependencies": ["core"]}
  }
}
```

Supply `scripts/publish-composer-split` in the monorepo. It takes the package name and version, publishes the current
package files with `composer.json` at the root of `https://github.com/acme/<package>`, and pushes a semantic version
tag such as `v1.3.0` there. It must include the manifest edits from this release. The monorepo tag
`{name}/v{version}` records the release during finalization.

Packagist reads the split repositories. Run `notify` after the split tag is pushed, or omit `notify` when a Packagist
webhook is installed on each split repository. `web` waits for the `core` publish stage because Composer resolves
the updated constraint before PHPUnit runs. A refresh request or webhook can return before indexing finishes.
If both packages must ship in one run, account for that delay when installing dependencies in the consumer build.

A single package with `composer.json` at the repository root can publish by pushing its `v{version}` tag directly
in the publish stage. See [the build boundary](./release-integration.md#choose-the-build-boundary) for that sequence.

## A release

```console
$ git commit -m "feat(core)^: psr-18 client"
$ dispat status
12:44:57 INF ● changed baselineFromInitials=true bump=minor channel=stable dueToProviders=[] ownCommits=1 package=core reason=direct space=packages version="1.2.0 -> 1.3.0"
12:44:57 INF ● changed baselineFromInitials=true bump=patch channel=stable dependsOn=["core"] dueToProviders=["core"] ownCommits=0 package=web reason="propagated from core" space=packages version="0.4.1 -> 0.4.2"
12:44:57 INF release plan ready held=0 packages=2 releasing=2

$ dispat autoversion
12:44:57 INF manifest reconciled manifest=composer.json package=web ranges=1 stage=version versionWritten=false
12:44:57 INF auto-versioning finished failed=0 ran=2 skipped=0 stage=autoversion
```

Expect to see `versionWritten=false` as the normal and correct outcome here. A `composer.json` usually declares no
`version` field because Composer derives it from the tag. dispat writes a version field only where one exists.

The `core` package produced no line at all because nothing in its manifest needed changing. Check the consumer to see
the updated constraint:

```json
{
  "name": "acme/web",
  "require": {
    "php": ">=8.2",
    "acme/core": "^1.3.0",
    "guzzlehttp/guzzle": "^7.9"
  }
}
```

## What dispat reads and writes

dispat reads the `name` field as `vendor/package`. It maps `require` to dependencies and `require-dev` to dev
dependencies. It skips platform requirements because nobody publishes `php` or `ext-mbstring` as packages.

```console
$ dispat scanner
packages/web/composer.json  composer  acme/web
  dependencies     acme/core          ^1.2.0
  dependencies     guzzlehttp/guzzle  ^7.9
  devDependencies  phpunit/phpunit    ^11.3
1 manifest(s), 3 dependency declaration(s)
```

Look at the identity line. It carries no `@version` because this manifest declares none. dispat writes to both
`require` sections, and it updates the `version` field only if the file already has one.

## Worth knowing

- **A tag is permanent in practice.** Packagist caches what it saw. Moving a tag creates two different archives with
  one version number, so fix forward instead.
- **`composer.lock` belongs to applications, not libraries.** Use a targeted lock update such as
  `composer update acme/core --with-dependencies` as a
  [`syncLock`](../configuration/autoversion.md) script if a deployable application in the repository commits one. This
  resolves the changed constraint into the lockfile. If it resolves through Packagist, the tag must be indexed
  before this hook runs.
- **Path repositories are for development.** Prevent a `"repositories": [{"type": "path", ...}]` entry pointing next
  door from reaching a tag. The [`--verify-unlinked` gate](../editing/manifests.md#verifying-the-tree) catches the
  manifest formats dispat links. Use a `dispat if` check to catch the rest.
- **Branch aliases are unnecessary here.** Every release is a real version on a real tag. This is what `^1.3.0`
  resolves against.

## See also

- [A Go module workspace](./go.md) shows the other ecosystem where the tag is the whole publish.
- [Release records](../configuration/records.md) explains pushing tags and writing the changelog.
- [Commit message reference](../reference/commits.md) covers scopes, propagation, and channels.

## Track generated documentation separately

Component tags, Packagist visibility and API documentation deployment are different outputs. Give a separately
deployed documentation site an explicit package, or verify its revision before its final deployment command. See
[integration patterns](./release-integration.md#apply-the-pattern-to-your-ecosystem).

Also verify every split package that a new component requires. A root tag alone cannot prove that each split package
and dependency edge reached its destination. The splitter creates the component tags and Packagist indexes them.
Complete destination checks before publication. Reconcile ambiguous remote results outside the publish command
before retrying.
