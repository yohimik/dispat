// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package model

// StageFrame is one stage's commands in execution order: the hook that
// precedes it, the stage's own commands, and the hook that follows. It is the
// gating frame stageFrame runs locally, as data, so that the two paths cannot
// disagree about what a stage consists of.
type StageFrame struct {
	Before       []string
	Commands     []string
	After        []string
	BeforeSpans  []ScriptSpan
	CommandSpans []ScriptSpan
	AfterSpans   []ScriptSpan
}
