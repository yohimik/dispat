// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/config"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	groupTargetJSON = `{
  "scripts":{"work":"echo working"},
  "spaces":{"libs":{"path":"packages","flow":{
    "build":{"script":"work","before":"checks"},
    "alpha":"work","beta":"work","checks":{"group":["alpha","beta"]},
    "lint":"work","audit":"work","reports":{"group":["lint","audit"],"after":"checks"}
  }}}
}`
	groupTargetYAML = `scripts: {work: echo working}
spaces:
  libs:
    path: packages
    flow:
      build: {script: work, before: checks}
      alpha: work
      beta: work
      checks: {group: [alpha, beta]}
      lint: work
      audit: work
      reports: {group: [lint, audit], after: checks}
`
	groupTargetTOML = `[scripts]
work = "echo working"
[spaces.libs]
path = "packages"
[spaces.libs.flow]
build = {script = "work", before = "checks"}
alpha = "work"
beta = "work"
checks = {group = ["alpha", "beta"]}
lint = "work"
audit = "work"
reports = {group = ["lint", "audit"], after = "checks"}
`
	groupTargetTOMLBlock = "[initials]\ncore = '1.4.2'"
	groupTargetRunFormat = "stdout:\n%s\nstderr:\n%s"
)

func TestComputeWritePreservesFlowGroupTargets(t *testing.T) {
	for _, fixture := range []struct{ extension, body string }{
		{".json", groupTargetJSON},
		{".yaml", groupTargetYAML},
		{".toml", groupTargetTOML},
	} {
		t.Run(fixture.extension, func(t *testing.T) {
			repo := harness.New(t)
			path := "dispat" + fixture.extension
			repo.WriteFile(path, fixture.body)
			repo.SeedPackage("packages", "core")
			repo.WriteFile("packages/core/package.json", `{"name":"core","version":"1.4.2"}`)
			repo.Commit("feat(core): bootstrap")
			repo.StatusOK("--config", path)

			write := func() harness.RunResult { return repo.Command("compute", "--write", "--config", path) }
			result := write()
			if fixture.extension == ".toml" {
				// TOML edits are offered as a block for the operator to paste.
				require.Equal(t, 1, result.Code, groupTargetRunFormat, result.Stdout, result.Stderr)
				require.Contains(t, result.Stdout, "# paste over the initials in dispat.toml:\n"+groupTargetTOMLBlock)
				require.Equal(t, fixture.body, readFile(t, repo, path))
				require.NoFileExists(t, repo.Path(path+".backup"))
				repo.WriteFile(path, fixture.body+groupTargetTOMLBlock+"\n")
			} else {
				require.Zero(t, result.Code, groupTargetRunFormat, result.Stdout, result.Stderr)
				require.Equal(t, fixture.body, readFile(t, repo, path+".backup"))
			}

			written := readFile(t, repo, path)
			decode := config.DefaultFormats()[fixture.extension]
			before, err := decode([]byte(fixture.body))
			require.NoError(t, err)
			after, err := decode([]byte(written))
			require.NoError(t, err)
			expected, ok := before.(map[string]any)
			require.True(t, ok)
			expected["initials"] = map[string]any{"core": "1.4.2"}
			require.Equal(t, expected, after, "only initials change, all group targets stay as written")
			repo.StatusOK("--config", path)
			repeat := write()
			require.Zero(t, repeat.Code, groupTargetRunFormat, repeat.Stdout, repeat.Stderr)
			require.Equal(t, written, readFile(t, repo, path))
		})
	}
}

func TestFlowGroupTargetsWaitForEveryMember(t *testing.T) {
	for _, order := range []struct{ first, second string }{{"alpha", "beta"}, {"beta", "alpha"}} {
		t.Run(order.first+" first", func(t *testing.T) {
			repo := harness.New(t)
			cfg := libsConfig(echoBuild, 2, 1)
			space := cfg.Spaces["libs"]
			space.Flow.Stages = map[string]models.StageConfig{
				"seed":   {Script: []string{"seed"}, Before: []string{"checks"}},
				"index":  {Script: []string{"index"}},
				"scan":   {Script: []string{"scan"}},
				"alpha":  {Script: []string{"alpha"}},
				"beta":   {Script: []string{"beta"}},
				"review": {Script: []string{"verify"}, After: []string{"checks"}},
				"lint":   {Script: []string{"verify"}},
				"audit":  {Script: []string{"verify"}},
			}
			space.Flow.Groups = map[string]models.StageGroupConfig{
				"inputs":  {Members: []string{"index", "scan"}, Before: []string{"checks"}},
				"checks":  {Members: []string{"alpha", "beta"}},
				"reports": {Members: []string{"lint", "audit"}, After: []string{"checks"}},
			}
			cfg.Spaces["libs"] = space
			for _, name := range []string{"seed", "index", "scan"} {
				cfg.Scripts[name] = models.Script{`echo "` + name + `=ready" >> "$DISPAT_OUTPUT"`}
			}
			// The first command cannot finish before its peer enters. The peer
			// cannot finish before dispat reports the first success.
			cfg.Scripts[order.first] = models.Script{lockLossWait("test -f ../../entered"), groupTargetCheck}
			cfg.Scripts[order.second] = models.Script{
				"touch ../../entered",
				lockLossWait(`grep -Fq '"message":"` + order.first + ` succeeded"' ../../release.jsonl`),
				groupTargetCheck,
			}
			cfg.Scripts["verify"] = models.Script{groupTargetVerify}
			repo.WriteConfigModel(cfg)
			repo.WriteFile(".gitignore", "/entered\n/release.jsonl\n")
			repo.SeedPackage("packages", "core")
			repo.Commit("feat(core): check the package")
			result := repo.StartReleaseEnvRecordingOutput(repo.Path("release.jsonl"), nil, "release").Wait()
			require.Zero(t, result.Code, groupTargetRunFormat, result.Stdout, result.Stderr)
			require.True(t, repo.IsTagged("core@0.1.0"))
			positions := make(map[string][]int)
			for i, event := range result.Events {
				require.NotContains(t, []string{"inputs", "checks", "reports"}, event.Str("stage"))
				message := event.Str("message")
				positions[message] = append(positions[message], i)
			}
			position := func(message string) int {
				t.Helper()
				require.Len(t, positions[message], 1, "%s in %s", message, result.Stdout)
				return positions[message][0]
			}
			first := position(order.first + " succeeded")
			second := position(order.second + " succeeded")
			require.Less(t, first, second)
			for _, member := range []string{"alpha", "beta"} {
				start := position(member + " started")
				require.Less(t, start, first)
				for _, input := range []string{"seed", "index", "scan"} {
					require.Less(t, position(input+" succeeded"), start)
				}
			}
			for _, consumer := range []string{"review", "lint", "audit"} {
				require.Less(t, second, position(consumer+" started"))
			}
		})
	}
}

const (
	groupTargetCheck = `test "$DISPAT_OUTPUT_seed:$DISPAT_OUTPUT_index:$DISPAT_OUTPUT_scan" = ready:ready:ready &&
echo "$DISPAT_STAGE=checked" >> "$DISPAT_OUTPUT"`
	groupTargetVerify = `test "$DISPAT_OUTPUT_alpha:$DISPAT_OUTPUT_beta" = checked:checked &&
test "$DISPAT_OUTPUT_SOURCE_alpha:$DISPAT_OUTPUT_SOURCE_beta" = core:alpha:core:beta`
)
