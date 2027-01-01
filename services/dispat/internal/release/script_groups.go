// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package release

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

type scriptMemberResult struct {
	index   int
	outputs []plan.Output
	err     error
}

func (s Sequence) runScriptSpans(ctx context.Context, source string, collect, discard bool) (outputs []plan.Output, result error) {
	if s.GroupExecution == nil {
		s.GroupExecution = NewGroupExecution(1)
		s.isGroupDrainSynchronous = true
	}
	if s.isGroupDrainSynchronous {
		defer func() {
			if err := s.GroupExecution.drainError(); err != nil {
				result = errors.Join(result, err)
			}
		}()
	}
	var produced plan.Release
	base := s
	base.ScriptGroups = nil
	for _, span := range s.ScriptGroups {
		if err := ctx.Err(); err != nil {
			return produced.Outputs, err
		}
		child := base
		child.Env = scriptSpanEnvironment(base.Env, produced.OutputVars())
		var outputs []plan.Output
		var err error
		if len(span.Members) != 0 {
			outputs, err = child.runScriptMembers(ctx, source, span.Members, span.Settle, discard)
		} else {
			child.Commands = span.Commands
			if collect {
				outputs, err = child.runCollectingOutputs(ctx, source, discard)
			} else {
				err = child.Run(ctx)
			}
		}
		if !discard {
			MergeOutputs(&produced, outputs)
		}
		if err != nil {
			if s.FailFast || ctx.Err() != nil {
				return produced.Outputs, err
			}
			s.warnGroupFailure(err)
			if s.Warned != nil {
				s.Warned()
			}
		}
	}
	return produced.Outputs, nil
}

func scriptSpanEnvironment(env, outputs []string) []string {
	if len(outputs) == 2 && outputs[0] == "DISPAT_OUTPUTS=" && outputs[1] == "DISPAT_ARTIFACTS=" {
		return env
	}
	out := slices.Clone(env)
	for _, entry := range outputs {
		key, value, _ := strings.Cut(entry, "=")
		if key == "DISPAT_OUTPUTS" || key == "DISPAT_ARTIFACTS" {
			names := []string{}
			for _, existing := range env {
				if old, found := strings.CutPrefix(existing, key+"="); found {
					names = append(names, strings.Fields(old)...)
				}
			}
			for _, name := range strings.Fields(value) {
				if !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
			entry = key + "=" + strings.Join(names, " ")
		}
		out = slices.DeleteFunc(out, func(existing string) bool { return strings.HasPrefix(existing, key+"=") })
		out = append(out, entry)
	}
	return out
}

func (s Sequence) runScriptMembers(ctx context.Context, source string, members []model.ScriptMember, mode string, discard bool) ([]plan.Output, error) {
	reports := make(chan scriptMemberResult, len(members))
	execute := func(index int, member model.ScriptMember) {
		report := scriptMemberResult{index: index}
		defer func() {
			if recovered := recover(); recovered != nil {
				report.err = fmt.Errorf("script group member %q panicked: %v", member.Name, recovered)
			}
			reports <- report
		}()
		report.outputs, report.err = s.runScriptMember(ctx, source, member, discard)
	}
	settled := make([]scriptMemberResult, len(members))
	var firstError error
	var failures []error
	var anySucceeded bool
	if mode == model.SettleAny {
		failures = make([]error, len(members))
	}
	remaining := len(members)
	jobs := make(chan int, len(members))
	for index := range members {
		jobs <- index
	}
	close(jobs)
	for range min(len(members), cap(s.GroupExecution.slots)) {
		go func() {
			for index := range jobs {
				execute(index, members[index])
			}
		}()
	}
	for remaining > 0 {
		report := <-reports
		remaining--
		switch mode {
		case model.SettleAny:
			if report.err != nil {
				failures[report.index] = fmt.Errorf("%s: %w", members[report.index].Name, report.err)
				continue
			}
			for _, failure := range failures {
				if failure != nil {
					s.warnGroupFailure(failure)
				}
			}
			settled[report.index] = report
			anySucceeded = true
		case model.SettleRace:
			settled[report.index] = report
			firstError = report.err
		default:
			settled[report.index] = report
			if report.err == nil {
				continue
			}
			firstError = report.err
		}
		break
	}
	if mode == model.SettleAny && !anySucceeded {
		firstError = errors.Join(failures...)
	}
	var admitted plan.Release
	for _, report := range settled {
		MergeOutputs(&admitted, report.outputs)
	}
	drain := func() {
		for remaining > 0 {
			report := <-reports
			remaining--
			if report.err != nil && ctx.Err() == nil {
				s.warnGroupFailure(report.err)
			}
		}
	}
	if remaining != 0 {
		s.GroupExecution.drains.Go(drain)
	}
	return admitted.Outputs, firstError
}

func (s Sequence) runScriptMember(ctx context.Context, source string, member model.ScriptMember, discard bool) ([]plan.Output, error) {
	s.ScriptGroups = nil
	s.Commands = member.Commands
	// capture appends per-member variables. Do not share that append capacity.
	s.Env = s.Env[:len(s.Env):len(s.Env)]
	s.FailFast = true
	s.Warned = nil
	return s.runCollectingOutputs(ctx, source, discard)
}

func (s Sequence) warnGroupFailure(err error) {
	s.resolveLogger().Warn("script group member failed", logger.Err(err), logger.Str("stage", s.Stage))
}

func stageScriptWeight(pkg *model.Package, stage Stage) int {
	switch stage.Budget {
	case BudgetPublish:
		return pkg.PublishWeight
	case BudgetSyncLock:
		return 1
	default:
		return pkg.BuildWeight
	}
}

// groupParallelism is the stage width charged to the local graph and used by
// its commands and hooks. Signed or physical reservations carry only one
// member's cost; changing those reservations is a separate protocol decision.
func (r *run) groupParallelism(pkg *model.Package, stage Stage) int {
	width := 0
	keys := []string{"onFail", "onSkip"}
	if stage.kind == taskBeforeAll {
		keys = append(keys, "beforeAll")
	} else {
		keys = append(keys, stage.Name, "before"+stage.Title, "post"+stage.Title)
	}
	if stage.kind == taskPublish {
		keys = append(keys, "login", "publish.adoptPublished.verify")
	}
	if stage.kind == taskPublish || stage.kind == taskRecord {
		keys = append(keys, pkg.Space.VersionStage.String())
	}
	for _, key := range keys {
		for _, span := range pkg.Space.StageScriptGroups[key] {
			width = max(width, len(span.Members))
		}
	}
	if width == 0 {
		return 0
	}
	if r.isGroupFrameReserved() {
		return 1
	}
	weight := max(1, stageScriptWeight(pkg, stage))
	return min(width, max(1, r.stageBudgets[stage.Budget]/weight))
}

// taskGroupExecution lets a local hook give way at settlement. A remote or
// physically reserved sequence drains before returning to its caller, so no
// late writer outlasts the frame that owns its reservation or its guard.
func (r *run) taskGroupExecution(pkg *model.Package, stage Stage) *GroupExecution {
	width := r.groupParallelism(pkg, stage)
	if width == 0 {
		return nil
	}
	return NewGroupExecution(width)
}

func (r *run) isGroupFrameReserved() bool {
	return r.Remote != nil || r.LocalTaskLifecycle != nil || r.BeginFirstOnlyTask != nil || r.BeginLocalAuthorityTask != nil
}
