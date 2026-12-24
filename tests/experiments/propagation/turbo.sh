# Turborepo has no version or publish command. Its "Publishing libraries"
# guide publishes with Changesets after building through turbo, from one root
# script: `turbo run build && changeset version && changeset publish`, with
# Changesets committing what `changeset version` writes. The row is that
# flow, so it receives what changesets receives: explicit patch entries for
# core and its three direct consumers.
#
# The first run is the script with the fault armed before it, its three
# commands as three steps that stop where `&&` would. The build is where the
# flow runs one: `turbo run build` builds every package, each after its
# dependencies' builds (`dependsOn: ["^build"]`), before anything is
# versioned. The packages carry no `prepack`, so `changeset publish` builds
# nothing. Nothing is published by hand.
#
# The catch-up, once the fault is gone, is the same script again, then the
# push neither tool makes. Where an earlier run already versioned, the script
# stops at `changeset version`, which exits 1 with no changeset pending, and
# `changeset publish` runs alone: the command the script did not reach, and
# Changesets' documented recovery.
#
# The other scenarios, through the flow's nearest mechanism, which is
# Changesets':
#
#   build-distributed  Turborepo has no distributed executor, so the build
#                      fault runs where turbo runs every build
#   deselected         the first run's `changeset version --ignore cli`, with
#                      cli's entry in a changeset of its own
#   held               the Changesets configuration's `ignore` names cli,
#                      then nothing
#   deferred           the provider is refused while cli's own fix is
#                      pending; the provider's run is the script again
#   deferred-build     the same with cli's real build

run_experiment() {
  case "$SCENARIO" in
    deferred|deferred-build) run_deferred ;;
    deselected) run_deselected ;;
    held) run_held ;;
    *) run_fault ;;
  esac
}

# The step of the first run that reported the failure: the build under a
# build fault, the publication under a refusal.
failed_step() {
  case "$FAULT" in
    build) echo build ;;
    *) echo publish ;;
  esac
}

# ---- build, publish, build-distributed ---------------------------------------

run_fault() {
  fixture turbo --propagation
  baseline_publish
  observe before
  if [ "$SCENARIO" = build-distributed ]; then
    echo "   Turborepo has no distributed executor; every build runs where turbo runs"
  fi

  arm_fault
  turbo_script "" || true
  observe after-failure

  clear_fault
  catch_up
  step query:retry-plan changeset status --verbose
  turbo_rerun 2
  step manual:push git push --follow-tags origin main
  observe after-recovery
  step query:final-plan changeset status --verbose

  first_run_asserts "$(failed_step)" after-failure
  catch_up_asserts 1.0.1
}

# ---- deselected --------------------------------------------------------------

# The first run ignores cli, whose entry stays pending in its own changeset,
# and the catch-up is the same script with nothing ignored.
run_deselected() {
  fixture turbo --propagation
  baseline_publish
  observe before

  turbo_script "" --ignore cli || true
  step manual:push1 git push --follow-tags origin main
  observe after-provider

  catch_up
  step query:retry-plan changeset status --verbose
  turbo_rerun 2
  step manual:push git push --follow-tags origin main
  observe after-catch-up
  step query:final-plan changeset status --verbose

  first_run_shipped after-provider
  assert "the selected run released the provider and the two selected consumers" \
    released_with publish after-provider '[.packages.core, .packages.ui, .packages.api] | all(.state == "consistent")'
  catch_up_asserts 1.0.1
}

# ---- held ----------------------------------------------------------------------

# The Changesets configuration ignores cli before the provider's fix, so the
# provider ships while cli's changeset waits. The operator then empties the
# ignore list, and the catch-up is the same script again.
run_held() {
  fixture turbo --held --propagation
  baseline_publish
  observe before

  turbo_script "" || true
  step manual:push1 git push --follow-tags origin main
  observe after-hold
  resume_release .changeset/config.json '.ignore = []'

  catch_up
  step query:retry-plan changeset status --verbose
  turbo_rerun 2
  step manual:push git push --follow-tags origin main
  observe after-catch-up
  step query:final-plan changeset status --verbose

  first_run_shipped after-hold
  assert "the first run exited 0" [ "${STEP_RC[build]}${STEP_RC[version]}${STEP_RC[publish]}" = 000 ]
  catch_up_asserts 1.0.1
}

# ---- deferred, deferred-build ----------------------------------------------------

# cli has a fix of its own pending when the provider's upload is refused. The
# operator would then release the provider without cli; the script takes no
# selection, so the provider's run is the script again, which publishes
# whatever the registry is missing, and the catch-up is the same once more.
run_deferred() {
  fixture turbo --deferred
  baseline_publish
  observe before

  # shellcheck disable=SC2034 # read by common.sh, which checks the fault fired
  FAULT=provider
  if [ "$SCENARIO" = deferred-build ]; then
    deny core "$REPO/packages/cli/dist/index.js"
  else
    deny core
  fi
  turbo_script "" || true
  observe after-provider-failure

  allow core
  echo "   the script takes no package selection; the provider's run publishes whatever the registry is missing"
  turbo_rerun -provider
  step manual:provider-push git push --follow-tags origin main
  observe after-provider-success

  catch_up
  step query:retry-plan changeset status --verbose
  turbo_rerun 2
  step manual:push git push --follow-tags origin main
  observe after-catch-up
  step query:final-plan changeset status --verbose

  provider_phase_asserts publish after-provider-failure after-provider-success
  if [ "$SCENARIO" = deferred-build ]; then
    catch_up_asserts 1.0.1
  else
    catch_up_asserts 1.0.2
  fi
}
