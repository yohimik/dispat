# The timing experiment under dispat: no fault, the scenario's pending minor
# to core, and dispat's own plan and release, each timed.
#
# The plan is `dispat status`, which plans without releasing. The release is
# `dispat release`, one command for the whole plan, with the npm shim on PATH
# for the publish script the fixture configures.
#
# The relation is `build`: the fixture leaves isBuildWaitingPublish at its
# default, false, and the declared relation is the configuration's (§19.2a).
# The records show `publish` all the same: every consumer here releases
# against core's change, its version frame consumes that changed pickup and
# waits for core's record, and its build follows its version. timing.py then
# records the critical path under the observed relation beside the declared
# one, so the longer chain is not read as overhead. A consumer still
# publishes after its providers (§19.2), and the records are held to the
# declared precedence, edge by edge.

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
