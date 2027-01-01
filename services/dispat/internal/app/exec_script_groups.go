// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	execNestedGroupFormat  = "scripts.%s.group: %q is not an ordinary script in %s"
	execMissingGroupFormat = "scripts.%s.group references unknown script %q: %w"
	execExhaustedMessage   = "all script group members failed"
	execMemberExitFormat   = "%s: exit status %d"
	execLateFailureMessage = "script group member failed after the group settled"
)

func resolveExecGroup(levels []scriptLevel, name string, group public.ScriptGroupConfig) (model.ScriptSpan, error) {
	members := make([]model.ScriptMember, 0, len(group.Members))
	for _, ref := range group.Members {
		var commands public.Script
		for _, level := range levels {
			if _, _, nested := public.FoldLookup(level.groups, ref); nested {
				return model.ScriptSpan{}, fmt.Errorf(execNestedGroupFormat, name, ref, level.label)
			}
			if _, leaf, found := public.FoldLookup(level.scripts, ref); found {
				commands = leaf
				break
			}
		}
		if len(commands) == 0 {
			return model.ScriptSpan{}, fmt.Errorf(execMissingGroupFormat, name, ref, missingExecScript(levels, ref))
		}
		members = append(members, model.ScriptMember{Name: ref, Commands: commands})
	}
	return model.ScriptSpan{Members: members, Settle: group.Settle}, nil
}

type execScriptGroup struct {
	slots  int
	settle string
	args   []string
	call   shellCall
	runner func(context.Context, string) (script.Runnerx, error)
}

// Resolve and validate only the member being launched. A runtime refusal is
// that member's failure, so an any group can still succeed on another runtime.
func (g execScriptGroup) runMember(ctx context.Context, member model.ScriptMember) (script.Runnerx, int, error) {
	runner, err := g.runner(ctx, member.Name)
	if err != nil {
		return nil, 1, err
	}
	leaf := g.call
	leaf.Runner = runner
	leaf.OnFailure = ""
	leaf.Scripts = script.AppendArgsToLast(member.Commands, g.args)
	code, err := leaf.run(ctx)
	return runner, code, err
}

// ExecStreams gives both streams one lock. Shell output, run diagnostics and
// runtime diagnostics may all target the same writer. Leave file descriptors
// intact so child processes still inherit the caller's terminal directly.
func ExecStreams(stdout, stderr io.Writer) (io.Writer, io.Writer) {
	var mu sync.Mutex
	wrap := func(out io.Writer) io.Writer {
		switch out.(type) {
		case nil, *os.File, *execStream:
			return out
		default:
			return &execStream{mu: &mu, out: out}
		}
	}
	return wrap(stdout), wrap(stderr)
}

type execStream struct {
	mu  *sync.Mutex
	out io.Writer
}

func (s *execStream) Write(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.Write(data)
}

// Apply the package's build weight and the two local limits, as for run.
// Exec runs within the caller's process scope and takes no new node lease.
func (a *App) execGroupSlots(subject Location) (int, error) {
	limit := max(1, a.cfg.BuildConcurrency)
	if settings := a.cfg.Execution; settings != nil && settings.Concurrency != nil && !settings.IsDistributed() {
		limit = min(limit, settings.ResolveConcurrency())
	}
	if subject.kind == kindPackage {
		pkg, err := a.discoverPackage(subject.name)
		if err != nil {
			return 0, err
		}
		limit /= max(1, pkg.BuildWeight)
	}
	return max(1, limit), nil
}

type execGroupResult struct {
	index  int
	runner script.Runnerx
	code   int
	err    error
}

// Admission is in declaration order. The receiver alone settles the group
// and keeps scheduling queued siblings after settlement. Only cancellation
// can stop admission. A failure handler spends the deciding member's slot.
func (g execScriptGroup) run(ctx context.Context, members []model.ScriptMember) (int, error) {
	g.call.Stdout, g.call.Stderr = ExecStreams(g.call.Stdout, g.call.Stderr)
	results := make(chan execGroupResult, min(g.slots, len(members)))
	next, active, remaining := 0, 0, len(members)
	var outcome execGroupResult
	var failures []execGroupResult
	settled := false
	for {
		for next < len(members) && active < g.slots && ctx.Err() == nil {
			index := next
			next++
			active++
			go func() {
				runner, code, err := g.runMember(ctx, members[index])
				results <- execGroupResult{index: index, runner: runner, code: code, err: err}
			}()
		}
		if active == 0 {
			if !settled && ctx.Err() != nil {
				return 1, ctx.Err()
			}
			return outcome.code, outcome.err
		}
		result := <-results
		active--
		if result.index == len(members) {
			outcome = result
			continue
		}
		remaining--
		passed := result.code == 0 && result.err == nil
		if settled {
			if !passed {
				logbridge.FromZerolog(g.call.Log).Warn(execLateFailureMessage,
					logger.Str("member", members[result.index].Name), logger.Int("code", result.code), logger.Err(result.err))
			}
			continue
		}
		if ctx.Err() != nil {
			continue
		}
		if g.settle == model.SettleAny && !passed {
			failures = append(failures, result)
		}
		if !groupResolved(g.settle, passed, remaining) {
			continue
		}
		settled = true
		outcome = result
		if len(failures) > 0 {
			first := g.reportFailures(members, failures, passed)
			if !passed {
				outcome = first
			}
		}
		if outcome.err == nil && outcome.code != 0 && g.call.OnFailure != "" {
			active++
			go func(failure execGroupResult) {
				call := g.call
				call.Runner = failure.runner
				code, err := call.handleExit(ctx, failure.code)
				results <- execGroupResult{index: len(members), code: code, err: err}
			}(outcome)
		}
	}
}

// An exhausted any reports the first declared failure, even when it
// completed last. Keep the diagnostics in that same declaration order.
func (g execScriptGroup) reportFailures(members []model.ScriptMember, failures []execGroupResult, passed bool) execGroupResult {
	ordered := make([]error, len(members))
	first := failures[0]
	for _, failure := range failures {
		if failure.index < first.index {
			first = failure
		}
		name := members[failure.index].Name
		if failure.err != nil {
			ordered[failure.index] = fmt.Errorf(groupFailureFormat, name, failure.err)
		} else {
			ordered[failure.index] = fmt.Errorf(execMemberExitFormat, name, failure.code)
		}
	}
	log := logbridge.FromZerolog(g.call.Log)
	if passed {
		log.Warn(groupEarlierFailures, logger.Err(errors.Join(ordered...)))
	} else {
		log.Error(execExhaustedMessage, logger.Err(errors.Join(ordered...)))
	}
	return first
}
