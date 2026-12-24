# The registry refuses one package mid-release, under Turborepo's documented
# publishing script: `turbo run build`, `changeset version`, which commits
# what it writes, and `changeset publish`. Changesets tags after it publishes,
# so the refused package carries no tag. The recovery is the same script
# again; it stops at `changeset version`, which has nothing left to version,
# and `changeset publish` then runs alone.

run_experiment() {
  fixture turbo --feature
  baseline_publish
  observe before

  step release:build turbo run build
  step release:version changeset version
  observe after-version

  deny cli
  step release:publish changeset publish
  observe after-refusal

  allow cli
  catch_up
  turbo_rerun -recovery
  observe after-recovery
  step manual:push git push --follow-tags origin main
  observe after-push

  step query:status changeset status --verbose
  echo "   next plan: $(grep -E '^\s+- [a-z]+ -> |no changesets' "$OUT/step-status.log" | sed -E 's/^\s+- //' | sort -u | tr '\n' ';')"

  orphan_asserts publish
  assert "every released package is consistent once pushed" \
    observed after-push '[.packages[] | select(.registry != "1.0.0")] | length > 0 and all(.state == "consistent")'
  assert "the next plan is empty" plan_is_empty status
}
