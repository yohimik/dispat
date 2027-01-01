// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestGroupedPublishRunsQueuedMemberBeforeAdoption(t *testing.T) {
	for _, trial := range []struct {
		name, verify, events string
		want                 Status
	}{
		{"adopt", "true", "fail\nupload\nverify\n", StatusPublished},
		{"absent", "exit 3", "fail\nupload\nverify\nonFail\n", StatusFailed},
		{"unverifiable", "exit 4", "fail\nupload\nverify\nonFail\n", StatusFailed},
		{"disabled", "true", "fail\nupload\nonFail\n", StatusFailed},
		{"builtin-default", "", "fail\nupload\nonFail\n", StatusFailed},
	} {
		t.Run(trial.name, func(t *testing.T) {
			log := filepath.Join(t.TempDir(), "events")
			event := func(name string) string { return fmt.Sprintf("echo %s >> %q", name, log) }
			fail := event("fail") + `; printf 'DECISION=failed\n' >> "$DISPAT_OUTPUT"; exit 23`
			upload := event("upload") + `; touch late-file; printf 'LATE=uploaded\n' >> "$DISPAT_OUTPUT"`
			space := &model.Space{Name: "libs", BuildScript: []string{"true"}, PublishScript: []string{fail, upload},
				OnFailScript: []string{event("onFail")}, StageScriptGroups: map[string][]model.ScriptSpan{
					"publish": {{Members: []model.ScriptMember{
						{Name: "primary", Commands: []string{fail}},
						{Name: "mirror", Commands: []string{upload}},
					}}},
				}}
			space.AdoptPublished.IsDisabled = trial.name == "disabled"
			if trial.verify != "" {
				space.AdoptPublished.VerifyScript = []string{event("verify") + "; " + trial.verify}
			}
			p, dir := shellPlan(t, space)
			e := newExecutor(execSpec{Build: 1, Publish: 1})
			e.Runner = &script.ShellRunner{}
			result := e.Run(t.Context(), p)["core"]
			require.Equal(t, trial.want, result.Status, "%v", result.Err)
			data, err := os.ReadFile(log)
			require.NoError(t, err)
			require.Equal(t, trial.events, string(data))
			require.FileExists(t, filepath.Join(dir, "late-file"))
		})
	}
}

func TestOneSlotGroupSharesLiveEditsAndFreezesExports(t *testing.T) {
	root := t.TempDir()
	witness := filepath.Join(t.TempDir(), "late")
	first := `echo first > lockfile; printf 'FIRST=first\n' >> "$DISPAT_OUTPUT"`
	failure := `test "$(cat lockfile)" = first && echo failed >> lockfile; printf 'DECISION=failed\n' >> "$DISPAT_OUTPUT"; exit 23`
	late := `test "$(tail -n1 lockfile)" = failed && echo late >> lockfile && printf 'LATE=excluded\n' >> "$DISPAT_OUTPUT"`
	last := fmt.Sprintf(`test "$(tail -n1 lockfile)" = late && touch %q`, witness)
	seq := Sequence{Runner: &script.ShellRunner{}, Dir: root, FailFast: true,
		ScriptGroups: []model.ScriptSpan{{Members: []model.ScriptMember{
			{Name: "first", Commands: []string{first}},
			{Name: "failure", Commands: []string{failure}},
			{Name: "late", Commands: []string{late}},
			{Name: "last", Commands: []string{last}},
		}}}}
	outputs, err := seq.RunCollectingOutputs(t.Context(), "syncLock")
	require.ErrorContains(t, err, "23")
	require.Len(t, outputs, 2)
	require.Equal(t, "FIRST", outputs[0].Name)
	require.Equal(t, "DECISION", outputs[1].Name)
	require.Equal(t, "failed", outputs[1].Value)
	require.FileExists(t, witness)
	data, err := os.ReadFile(filepath.Join(root, "lockfile"))
	require.NoError(t, err)
	require.Equal(t, "first\nfailed\nlate\n", string(data))
}
