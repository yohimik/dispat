# The timing experiment under dispat: no fault, the scenario's pending minor
# to core, and dispat's own plan and release, each timed.
#
# The plan is `dispat status`, which plans without releasing. The release is
# `dispat release`, one command for the whole plan, with the npm shim on PATH
# for the publish script the fixture configures.
#
# The relation is `build`: the fixture leaves isBuildWaitingPublish at its
# default, false, and the declared relation is the configuration's (§19.2a).
# Every consumer here is in the plan only through core's change, so its
# version frame reads core's planned version and its build follows core's
# build, and the records show `build` too. Before the 1.11 speculative
# version frames they showed `publish`, and timing.py still records the
# critical path under an observed relation that differs from the declared
# one. A consumer still publishes after its providers (§19.2), and the
# records are held to the declared precedence, edge by edge.

run_experiment() {
  timing_fixture dispat
  baseline_publish
  observe before

  step query:plan dispat status --log-format json
  record_plan plan
  step release:run with_npm_shim dispat release --log-format json
  observe after-release

  measure_timing build after-release
  timing_asserts after-release
}
