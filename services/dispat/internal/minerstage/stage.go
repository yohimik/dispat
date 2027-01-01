// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

// Package minerstage defines the miner's grouped stage execution boundary.
package minerstage

import (
	"context"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

// Phase pairs a signed stage phase with its prepared runtime.
type Phase struct {
	Stage  string
	Spans  []model.ScriptSpan
	Runner script.Runnerx
}

// Request carries the ordered phases and their shared prepared checkout.
type Request struct {
	Dir        string
	CaptureDir string
	Task       string
	Env        []string
	Phases     []Phase
}

// Run executes the phases within one slot and returns after queued members
// have finished. It returns the stage error or script.ErrProcessGroupUnsettled.
type Run func(context.Context, Request) error
