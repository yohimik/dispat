# shellcheck shell=bash disable=SC2016,SC2034
# Sourced by run.sh after lib/common.sh: the single-quoted strings below are
# jq filters and bash -c programs that expand their own variables, and the
# COLLEAGUE and RELEASE marks set here are read by common.sh.
#
# A colleague pushes to origin/main while nx is releasing. Under the git
# settings nx documents for a release run (release.git with commit, tag and
# push), nx commits and tags, then pushes the branch and the tags in one
# atomic push; the colleague's push lands right before that push. What
# follows is the recovery an operator is left with: publish what the run
# versioned, rebase onto the branch, push again, then ask nx what it would
# version next.

# The packages a correct next plan holds once the colleague's commit is on
# main and this run's release is recorded. nx's cascade reaches every
# dependent of a changed package, transitively, so the conflict scenario's
# patch of core reaches all six; the clean scenario's patch of api reaches
# api alone, which has no dependents. Sorted, space-ended, the way the
# transcript renders a plan's package list.
next_plan() {
  case "$SCENARIO" in
    conflict) echo 'api cli core docs theme ui ' ;;
    *) echo 'api ' ;;
  esac
}

run_experiment() {
  fixture nx --feature --colleague
  baseline_publish
  observe before

  step release:release with_shim nx release --skip-publish
  COLLEAGUE=$(colleague_sha)
  RELEASE=$(release_sha core@1.1.0)
  observe_marked after-release

  # The versions are committed and tagged whether or not the branch went out,
  # and `nx release publish` publishes what the manifests name.
  step release:publish nx release publish --registry "$REGISTRY"
  observe_marked after-publish

  # Recovery by hand: take the colleague's commit under the release, push
  # the branch and every tag the run made.
  recover_by_rebase
  step manual:push git push --follow-tags origin main
  observe_marked after-recovery

  step query:next nx release --dry-run --skip-publish
  echo "   next plan: $(grep -E '^[a-z]+ .*New version [0-9.]+ written' "$OUT/step-next.log" | sed -E 's/^([a-z]+) .*New version ([0-9.]+) written.*/\1 \2/' | sort -u | tr '\n' ';')"

  assert "release exited 0" [ "${STEP_RC[release]}" = 0 ]
  assert "the release run left a commit and tags behind" \
    observed after-release '.packages.core.tags | has("1.1.0")'
  assert "registry serves core 1.1.0" observed after-publish '.packages.core.registry == "1.1.0"'
  assert "the release commit is on origin/main after recovery" observed after-recovery '.marks.release.onOriginMain == true'
  assert "every released package is consistent after recovery" \
    observed after-recovery '[.packages[] | select(.registry != "1.0.0")] | length > 0 and all(.state == "consistent")'
  assert "the next plan is the colleague's change and its dependents alone" \
    bash -c '[ "$(grep -E "^[a-z]+ .*New version [0-9.]+ written" "$1" | cut -d" " -f1 | sort -u | tr "\n" " ")" = "$2" ]' \
    _ "$OUT/step-next.log" "$(next_plan)"
}
