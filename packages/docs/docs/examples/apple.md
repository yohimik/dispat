# An iOS app and a CocoaPods library

This example publishes a pod to a private CocoaPods specs repository, then archives and uploads an iOS app that
depends on it. [Public CocoaPods Trunk is read-only](https://blog.cocoapods.org/Future-of-Xcodeproj/).

## The layout

```
pods/core/AcmeCore.podspec              the library, published to the private specs repository
apps/ios/Podfile                        the app's dependencies, including AcmeCore
apps/ios/App/Info.plist                 CFBundleShortVersionString and CFBundleVersion
apps/ios/Acme.xcodeproj/project.pbxproj MARKETING_VERSION and CURRENT_PROJECT_VERSION
apps/ios/ExportOptions.plist           the project's IPA export and signing options
dispat.json
```

## The configuration

```json title="dispat.json"
{
  "scripts": {
    "stamp": "dispat writer App/Info.plist Acme.xcodeproj/project.pbxproj --set-version \"$DISPAT_NEW_VERSION\" --set-build \"$GITHUB_RUN_NUMBER\"",
    "install-pods": "pod install --repo-update",
    "archive": "xcodebuild archive -workspace Acme.xcworkspace -scheme App -archivePath build/App.xcarchive",
    "export": "xcodebuild -exportArchive -archivePath build/App.xcarchive -exportPath build -exportOptionsPlist ExportOptions.plist",
    "upload": "xcrun altool --upload-app -f build/App.ipa -u \"$APPLE_ID\" -p \"$APP_PASSWORD\"",
    "check-podspec": "pod ipc spec AcmeCore.podspec > /dev/null",
    "changelog": "dispat changelog --ignore-errors=false",
    "commit": "dispat commit --tag --push",
    "pod-push": "pod repo push acme-specs AcmeCore.podspec --sources=https://github.com/acme/pod-specs.git,https://cdn.cocoapods.org/"
  },
  "spaces": {
    "pods": {
      "path": "pods",
      "flow": {"build": "check-podspec", "publish": ["changelog", "commit", "pod-push"]},
      "autoVersion": {"enabled": true, "range": "~> {version}"}
    },
    "apps": {
      "path": "apps",
      "flow": {"beforeBuild": "stamp", "build": ["install-pods", "archive", "export"], "publish": "upload"},
      "autoVersion": {"enabled": true, "manifests": "all", "range": "~> {version}"}
    }
  },
  "packages": {
    "core": {
      "manifestNames": ["AcmeCore"],
      "tagFormat": "pods/core/v{version}",
      "isBuildWaitingPublish": true
    },
    "ios": {"dependencies": ["core"]}
  }
}
```

Set **`range: "~> {version}"`** to write CocoaPods' pessimistic version constraint, such as `~> 1.3.0`.

Use **`manifestNames`** to connect the pod name `AcmeCore` to the folder called `core`. dispat then recognises a
`pod 'AcmeCore'` line anywhere as this package.

**The `stamp` script** targets `App/Info.plist` and `Acme.xcodeproj/project.pbxproj` explicitly. It runs in
`beforeBuild` to write the planned version and CI build number into both files. `manifests: "all"` also includes nested
manifests in automatic reconciliation; a version write alone does not update their build counters.

**Archive, then export.** The archive command creates `build/App.xcarchive`. The export command turns that archive
into an IPA using your `ExportOptions.plist`. Create those options for your distribution method and signing setup;
Apple's [command-line guide](https://developer.apple.com/library/archive/technotes/tn2339/_index.html) describes the
export command. This example assumes the exported app is named `App.ipa`; update the upload path if yours differs.

Create the private specs repository and grant CI write access to it and read access to the pod's source
repository. Register the specs repository on each runner with
`pod repo add acme-specs https://github.com/acme/pod-specs.git`. In the app's Podfile, add
`source 'https://github.com/acme/pod-specs.git'` and retain `source 'https://cdn.cocoapods.org/'` if it uses
public pods. See [Private Pods](https://guides.cocoapods.org/making/private-cocoapods.html).

In `AcmeCore.podspec`, set the source to the application repository and match the release tag:

```ruby
s.source = { :git => 'https://github.com/acme/monorepo.git', :tag => "pods/core/v#{s.version}" }
```

With a monorepo source, make the podspec's file patterns relative to the repository root, for example
`pods/core/Sources/**/*`. dispat writes the changelog and pushes the source tag before `pod repo push`
validates the spec against that tag and publishes it. The app's version and build stages wait for `core` to
finish, and `pod install --repo-update` refreshes the spec source before archiving.

If the source tag was pushed but the spec push failed, check the private specs repository for that exact
version before retrying. If the spec is absent, retry `pod repo push` with the podspec from the existing tag.
Keep the tag at its original commit.

## A release

```sh
git commit -m "feat(core)^: background refresh"
dispat status
dispat release
```

The pod publishes first. dispat reconciles the app's `Podfile` to `~> 1.3.0`. Both project files end up carrying
`0.4.2` with `CFBundleVersion` and `CURRENT_PROJECT_VERSION` set to the run number:

```
<key>CFBundleShortVersionString</key>
<string>0.4.2</string>
<key>CFBundleVersion</key>
<string>87</string>
```

## What dispat reads and writes

```console
$ dispat scanner
apps/ios/Acme.xcodeproj/project.pbxproj  xcode  com.acme.app@0.4.1  build 41
apps/ios/App/Info.plist  plist  com.acme.app@0.4.1  build 41
apps/ios/Podfile  cocoapods
  dependencies  AcmeCore   ~> 1.2.0
  dependencies  Alamofire  ~> 5.9
pods/core/AcmeCore.podspec  cocoapods  AcmeCore@1.2.0
  dependencies  Alamofire  ~> 5.9
4 manifest(s), 3 dependency declaration(s)
```

| File | Identity | Version | Build counter | Dependencies |
|------|----------|---------|---------------|--------------|
| `Info.plist` | `CFBundleIdentifier` | `CFBundleShortVersionString` | `CFBundleVersion` | none |
| `project.pbxproj` | `PRODUCT_BUNDLE_IDENTIFIER` | `MARKETING_VERSION` | `CURRENT_PROJECT_VERSION` | none |
| `Podfile` | none | none | none | every `pod` line |
| `*.podspec` | `name` | `version` | none | every `s.dependency` |

Writes to `project.pbxproj` reach every build configuration so Debug and Release do not drift apart. Point an
[`autoVersion.replace`](../configuration/autoversion.md) rule at the file that really holds the number when a value
defers to something else. dispat skips these values rather than flattening them. For example, `$(MARKETING_VERSION)` in
a plist points at the build setting, and a podspec saying `s.version = Acme::VERSION` points at a Ruby constant.

dispat reports a pod inside a test target as a dev dependency. Pods pinned by `:git` or `:path` name a place rather
than a version. dispat never rewrites them.

## Worth knowing

- **`CFBundleVersion` must increase for every upload**, even when the marketing version does not change. That is the
  whole reason it is separate. The stamp script uses the CI run number rather than anything derived from the release.
- **A version write never moves a build counter**, and `--set-build` never moves a version. You get two numbers and two
  writes.
- **App Store Connect is asynchronous.** The upload succeeding is not the release being live. The tag records what you
  shipped, and review is downstream of it.

## Validate fresh packaged frameworks

Create framework outputs in a clean directory and propagate every build and signing failure. Test the resulting
XCFramework in a clean consumer project; stale output can otherwise hide a failed build. See the
[release integration guidance](./release-integration.md#make-success-mean-available-to-the-next-stage).

Compare the release tag with every file that supplies shipped metadata. A podspec can say `5.12.1` while an Xcode
project still gives the built framework `MARKETING_VERSION = 5.12.0`; an `Info.plist` that contains
`$(MARKETING_VERSION)` inherits that mismatch. Check the resolved build setting, not just the placeholder in the
plist. Keep intentionally separate releases separate too: a ZIP-only packaging correction can use a new GitHub tag
while leaving the CocoaPods version unchanged.

Check the project's release policy before requiring every destination's version to advance.

## Pin the vendored source behind a Swift tag

For a Swift package with `Package.swift` at its repository root, consumers resolve tags such as `1.3.0`. Set
`tagFormat: "{version}"` for that package. If another package resolves the new version during the same release,
declare the edge explicitly and push the Swift tag in the provider's publish stage using the
[tag publication sequence](./release-integration.md#choose-the-build-boundary).

A Swift Package Manager tag identifies the wrapper repository, including the submodule commits and generated native
sources it contains. Check that source identity when a release delivers a vendor fix. Before recording delivery,
resolve every submodule at the proposed tag and test the packaged Swift consumer on the affected hardware path.
dispat can create the wrapper tag after the build succeeds; it does not infer whether a vendored commit contains a
native fix.

See [From one package to many](./one-to-many.md) to add deliverables while preserving existing package identities and release history.

## See also

- Check [A Flutter app and its packages](./flutter.md) if the app is built from Dart.
- Read [An Android app](./android.md) for the same shape on the other platform.
- See [Manifest tools](../editing/manifests.md#writing-the-build-counter) for `--set-build` on its own.
