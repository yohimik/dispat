# shellcheck shell=bash disable=SC2016,SC2034
# Sourced by run.sh after lib/common.sh: the single-quoted strings below are
# jq filters and bash -c programs that expand their own variables, and the
# COLLEAGUE and RELEASE marks set here are read by common.sh.
#
# A colleague pushes to origin/main while Turborepo's documented publishing
# script runs: `turbo run build`, `changeset version`, which commits what it
# writes, and `changeset publish`, which tags. Neither tool pushes, so the
# operator pushes the branch and the tags, and the colleague's push lands
# right before that. Then the recovery an operator is left with: rebase onto
# the branch, push again, and ask Changesets what it would release next.

# The packages a correct next plan holds, as under changesets, which versions
# for this flow: the colleague's patch of core reaches nothing beyond core,
# and the clean scenario's patch of api is api's alone. Sorted, space-ended.
next_plan() {
  case "$SCENARIO" in
    conflict) echo 'core ' ;;
    *) echo 'api ' ;;
  esac
}

run_experiment() {
  fixture turbo --feature --colleague
  baseline_publish
  observe before

  step release:build turbo run build
  step release:version changeset version
  RELEASE=$(git rev-parse HEAD)
  step release:publish changeset publish
  observe_marked after-publish

  step manual:push with_shim git push --follow-tags origin main
  COLLEAGUE=$(colleague_sha)
  observe_marked after-push

  recover_by_rebase
  step manual:push2 git push --follow-tags origin main
  observe_marked after-recovery

  step query:status changeset status --verbose
  echo "   next plan: $(grep -E '^\s+- [a-z]+ -> ' "$OUT/step-status.log" | sed -E 's/^\s+- //' | sort -u | tr '\n' ';')"

  assert "publish exited 0" [ "${STEP_RC[publish]}" = 0 ]
  assert "registry serves core 1.1.0" observed after-publish '.packages.core.registry == "1.1.0"'
  assert "the release commit is on origin/main after recovery" observed after-recovery '.marks.release.onOriginMain == true'
  assert "every released package is consistent after recovery" \
    observed after-recovery '[.packages[] | select(.registry != "1.0.0")] | length > 0 and all(.state == "consistent")'
  assert "the next plan is the colleague's change and its dependents alone" \
    bash -c '[ "$(grep -E "^\s+- [a-z]+ -> " "$1" | sed -E "s/^\s+- ([a-z]+) ->.*/\1/" | sort -u | tr "\n" " ")" = "$2" ]' \
    _ "$OUT/step-status.log" "$(next_plan)"
}
