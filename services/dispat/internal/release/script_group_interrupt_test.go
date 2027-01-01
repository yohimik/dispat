// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

type interruptedGroupRunner struct {
	cancel context.CancelFunc
}

func (r interruptedGroupRunner) Run(ctx context.Context, _, _ string, env []string, _, _ io.Writer) error {
	if err := os.WriteFile(stageGroupOutputPath(env), []byte("PARTIAL=before-cancel\n"), 0o600); err != nil {
		return err
	}
	r.cancel()
	return ctx.Err()
}

type interruptedGroupRestoration struct {
	seen    bool
	outputs []plan.Output
}

func (*interruptedGroupRestoration) RevertDir(context.Context, string) error { return nil }

func (*interruptedGroupRestoration) FolderRestorationStarted(context.Context, *plan.Release) {}

func (*interruptedGroupRestoration) FolderRestorationEnded(context.Context, *plan.Release) {}

func (r *interruptedGroupRestoration) FolderRestored(_ context.Context, rel *plan.Release) {
	r.seen = true
	r.outputs = append(r.outputs, rel.Outputs...)
}

func TestReleaseInterruptedOneSlotGroupExports(t *testing.T) {
	for _, mode := range []string{model.SettleAny, model.SettleAll} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			space := &model.Space{Name: "libs", BuildScript: []string{"build"},
				BeforeBuildScript: []string{"first", "second"}, RevertOnFail: true,
				StageScriptGroups: map[string][]model.ScriptSpan{"beforeBuild": {{
					Settle: mode,
					Members: []model.ScriptMember{
						{Name: "a", Commands: []string{"first"}},
						{Name: "b", Commands: []string{"second"}},
					},
				}}}}
			p, _ := shellPlan(t, space)
			e := newExecutor(execSpec{Build: 1, Publish: 1})
			restoration := &interruptedGroupRestoration{}
			e.Runner = interruptedGroupRunner{cancel: cancel}
			e.Reverter, e.FolderRestorations = restoration, restoration
			result := e.Run(ctx, p)["core"]
			require.Equal(t, StatusCancelled, result.Status)
			require.True(t, restoration.seen)
			if mode == model.SettleAny {
				require.Empty(t, restoration.outputs)
			} else {
				require.Equal(t, []plan.Output{{
					Name: "PARTIAL", Value: "before-cancel", Source: "core:beforeBuild",
				}}, restoration.outputs)
			}
		})
	}
}
