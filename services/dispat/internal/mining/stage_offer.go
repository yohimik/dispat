// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package mining

import (
	"errors"
	"slices"
	"strings"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

var (
	errGroupedOfferVersion = errors.New("grouped mining offer requires version 2 with signed plan listings")
	errGroupedStageFrame   = errors.New("invalid grouped mining stage frame")
	errGroupedStageTerms   = errors.New("grouped mining stage is outside the non-bonded frame")
)

func (work Work) hasStageSpans() bool {
	return len(work.BeforeSpans)+len(work.CommandSpans)+len(work.AfterSpans) != 0
}

// declarationCommands returns the commands the offer can execute in phase
// order, for the existing public-source check. The signed offer keeps spans.
func (work Work) declarationCommands() []string {
	commands := slices.Clone(work.Commands)
	for _, part := range [][]model.ScriptSpan{work.BeforeSpans, work.CommandSpans, work.AfterSpans} {
		for _, span := range part {
			commands = append(commands, span.Commands...)
			for _, member := range span.Members {
				commands = append(commands, member.Commands...)
			}
		}
	}
	return commands
}

func (work Work) signedStage() string {
	for _, entry := range work.Listings {
		if stage, ok := strings.CutPrefix(entry, "DISPAT_STAGE="); ok {
			return stage
		}
	}
	return ""
}

func (work Work) checkGroupedStage() error {
	if !work.hasStageSpans() {
		return nil
	}
	if len(work.Listings) == 0 {
		return errGroupedOfferVersion
	}
	if work.Terms.IsBonded {
		return errGroupedStageTerms
	}
	if work.Count < 1 || work.Count > maxShards || work.Index < 0 || work.Index >= work.Count || work.Count > 1 && len(work.Outputs) != 0 {
		return errors.New(unboundedShardsError)
	}
	stage := work.signedStage()
	if len(work.Commands) != 0 || work.Command != "" || !isMinedReleaseStage(stage) ||
		len(work.Task) <= len(stage)+1 || !strings.HasSuffix(work.Task, ":"+stage) {
		return errGroupedStageFrame
	}
	if err := validateListings(work.Listings); err != nil {
		return err
	}
	var hasGroup bool
	for _, part := range [][]model.ScriptSpan{work.BeforeSpans, work.CommandSpans, work.AfterSpans} {
		for _, span := range part {
			if len(span.Members) == 0 {
				if !validMinedStageCommands(span.Commands) || span.Settle != "" {
					return errGroupedStageFrame
				}
				continue
			}
			hasGroup = true
			if len(span.Commands) != 0 || len(span.Members) < 2 || span.Settle != "" && !model.IsValidSettle(span.Settle) {
				return errGroupedStageFrame
			}
			members := make(map[string]bool, len(span.Members))
			for _, member := range span.Members {
				_, _, duplicate := models.FoldLookup(members, member.Name)
				if member.Name == "" || !validMinedStageCommands(member.Commands) || duplicate {
					return errGroupedStageFrame
				}
				members[member.Name] = true
			}
		}
	}
	if !hasGroup {
		return errGroupedStageFrame
	}
	return nil
}

func isMinedReleaseStage(stage string) bool {
	if stage == models.FlowStageBuild || stage == models.FlowStageTest {
		return true
	}
	if !models.IsFlowStageName(stage) || models.IsFixedFlowStage(stage) || strings.EqualFold(stage, models.FlowStageRecord) {
		return false
	}
	_, _, isHook := models.FlowHookStage(stage)
	return !isHook && !slices.ContainsFunc(models.FlowEntryKeys(), func(name string) bool { return strings.EqualFold(name, stage) })
}

func validMinedStageCommands(commands []string) bool {
	return len(commands) != 0 && !slices.ContainsFunc(commands, func(command string) bool {
		return strings.TrimSpace(command) == "" || script.IsBuildCommand(command)
	})
}

func (work *Work) setGroupedStage(frame model.StageFrame) error {
	if len(frame.BeforeSpans)+len(frame.CommandSpans)+len(frame.AfterSpans) == 0 ||
		len(frame.BeforeSpans) != 0 && len(frame.Before) != 0 ||
		len(frame.CommandSpans) != 0 && len(frame.Commands) != 0 ||
		len(frame.AfterSpans) != 0 && len(frame.After) != 0 {
		return errGroupedStageFrame
	}
	work.BeforeSpans = minedStageSpans(frame.Before, frame.BeforeSpans)
	work.CommandSpans = minedStageSpans(frame.Commands, frame.CommandSpans)
	work.AfterSpans = minedStageSpans(frame.After, frame.AfterSpans)
	return work.checkGroupedStage()
}

func minedStageSpans(commands []string, spans []model.ScriptSpan) []model.ScriptSpan {
	if len(commands) != 0 {
		return []model.ScriptSpan{{Commands: slices.Clone(commands)}}
	}
	cloned := slices.Clone(spans)
	for i := range cloned {
		cloned[i].Commands = slices.Clone(cloned[i].Commands)
		cloned[i].Members = slices.Clone(cloned[i].Members)
		for j := range cloned[i].Members {
			member := &cloned[i].Members[j]
			member.Commands = slices.Clone(member.Commands)
		}
	}
	return cloned
}
