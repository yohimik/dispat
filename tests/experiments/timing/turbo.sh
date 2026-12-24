# The timing experiment under Turborepo's documented publishing flow: no
# fault, the scenario's pending minor to core, and the flow's plan and
# release, each timed.
#
# Turborepo plans no versions, so the plan is the one its flow versions by,
# `changeset status --verbose`. The release is the guide's script, `turbo run
# build`, `changeset version`, which commits what it writes, and `changeset
# publish`, and then the push neither tool makes.
#
# The relation is `build`: turbo.json's build task depends on `^build`, so a
# package builds after its dependencies' builds, and every build ends before
# Changesets versions or publishes anything. The packages carry no `prepack`,
# so nothing builds again while it is packed. The records are held to it,
# edge by edge.

run_experiment() {
  timing_fixture turbo
  baseline_publish
  observe before

  step query:plan changeset status --verbose
  record_plan plan
  step release:run-build turbo run build
  step release:run-version with_npm_shim changeset version
  step release:run-publish with_npm_shim changeset publish
  step manual:run-push git push --follow-tags origin main
  observe after-release

  measure_timing build after-release
  timing_asserts after-release
}
