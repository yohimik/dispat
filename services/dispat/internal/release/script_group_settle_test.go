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
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestReleaseScriptGroupSettlementModesWithOneSlot(t *testing.T) {
	for _, trial := range []struct {
		mode  string
		a, b  int
		want  string
		fails bool
	}{
		{"", 7, 0, "A", true},
		{"any", 7, 0, "B", false},
		{"any", 7, 3, "", true},
		{"race", 7, 0, "A", true},
		{"race", 0, 7, "A", false},
	} {
		t.Run(fmt.Sprintf("%s/%d-%d", trial.mode, trial.a, trial.b), func(t *testing.T) {
			dir := t.TempDir()
			trace := filepath.Join(t.TempDir(), "order")
			command := func(name string, code int) string {
				return fmt.Sprintf(`printf '%%s\n' %s >> %q; printf 'WIN=%s\n' >> "$DISPAT_OUTPUT"; exit %d`, name, trace, name, code)
			}
			seq := Sequence{Runner: &script.ShellRunner{}, Dir: dir, Stage: "syncLock", FailFast: true,
				ScriptGroups: []model.ScriptSpan{{Settle: trial.mode, Members: []model.ScriptMember{
					{Name: "a", Commands: []string{command("A", trial.a)}},
					{Name: "b", Commands: []string{command("B", trial.b)}},
				}}}}
			outputs, err := seq.RunCollectingOutputs(t.Context(), "syncLock")
			if trial.fails {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			if trial.mode == "any" && trial.b != 0 {
				require.ErrorContains(t, err, "7")
				require.ErrorContains(t, err, "3")
			}
			if trial.want == "" {
				require.Empty(t, outputs)
			} else {
				require.Len(t, outputs, 1)
				require.Equal(t, trial.want, outputs[0].Value)
			}
			data, err := os.ReadFile(trace)
			require.NoError(t, err)
			require.Equal(t, "A\nB\n", string(data))
		})
	}
}

func TestReleaseScriptGroupPublishSettlesSuccessThenDrains(t *testing.T) {
	for _, mode := range []string{"any", "race"} {
		t.Run(mode, func(t *testing.T) {
			trace := filepath.Join(t.TempDir(), "order")
			command := func(name string, code int) string {
				return fmt.Sprintf(`printf '%%s\n' %s >> %q; printf 'WIN=%s\n' >> "$DISPAT_OUTPUT"; exit %d`, name, trace, name, code)
			}
			a, b := command("A", 0), command("B", 7)
			space := &model.Space{Name: "libs", BuildScript: []string{"true"}, PublishScript: []string{a, b},
				PostPublishScript: []string{fmt.Sprintf(`printf 'post:%%s\n' "$DISPAT_OUTPUT_WIN" >> %q`, trace)},
				StageScriptGroups: map[string][]model.ScriptSpan{"publish": {{Settle: mode, Members: []model.ScriptMember{
					{Name: "primary", Commands: []string{a}},
					{Name: "mirror", Commands: []string{b}},
				}}}},
			}
			p, _ := shellPlan(t, space)
			e := newExecutor(execSpec{Build: 1, Publish: 1})
			e.Runner = &script.ShellRunner{}
			result := e.Run(t.Context(), p)["core"]
			require.Equal(t, StatusPublished, result.Status, "%v", result.Err)
			data, err := os.ReadFile(trace)
			require.NoError(t, err)
			require.Equal(t, "A\nB\npost:A\n", string(data))
		})
	}
}

func TestReleaseScriptGroupSettlementInPlanDigest(t *testing.T) {
	span := model.ScriptSpan{Members: []model.ScriptMember{
		{Name: "a", Commands: []string{"a"}},
		{Name: "b", Commands: []string{"b"}},
	}}
	space := &model.Space{}
	p, _ := shellPlan(t, space)
	digest := func(mode string) string {
		span.Settle = mode
		space.StageScriptGroups = map[string][]model.ScriptSpan{"build": {span}}
		sum, err := p.CalculateDigest(plan.DigestInput{})
		require.NoError(t, err)
		return sum
	}
	all := digest("")
	require.Equal(t, all, digest("all"))
	anyDigest, raceDigest := digest("any"), digest("race")
	require.NotEqual(t, all, anyDigest)
	require.NotEqual(t, all, raceDigest)
	require.NotEqual(t, anyDigest, raceDigest)
}

func TestReleaseOneSlotAnyKeepsPriorEditsAndOnlyWinnerExport(t *testing.T) {
	dir := t.TempDir()
	witness := filepath.Join(t.TempDir(), "late")
	seq := Sequence{Runner: &script.ShellRunner{}, Dir: dir, Stage: "syncLock", FailFast: true,
		ScriptGroups: []model.ScriptSpan{{Settle: "any", Members: []model.ScriptMember{
			{Name: "a", Commands: []string{`echo a > lock; echo FIRST=a >> "$DISPAT_OUTPUT"; exit 7`}},
			{Name: "b", Commands: []string{`test "$(cat lock)" = a && echo b >> lock && echo WIN=b >> "$DISPAT_OUTPUT"`}},
			{Name: "c", Commands: []string{fmt.Sprintf(`test "$(tail -n1 lock)" = b && echo c >> lock && touch %q`, witness)}},
		}}}}
	outputs, err := seq.RunCollectingOutputs(t.Context(), "syncLock")
	require.NoError(t, err)
	require.Len(t, outputs, 1)
	require.Equal(t, "WIN", outputs[0].Name)
	require.Equal(t, "b", outputs[0].Value)
	data, err := os.ReadFile(filepath.Join(dir, "lock"))
	require.NoError(t, err)
	require.Equal(t, "a\nb\nc\n", string(data))
	require.FileExists(t, witness)
}
