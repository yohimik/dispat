// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"context"
	"encoding/hex"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	retireRunAction      = "retire-run"
	retireRunFlag        = "run"
	retirementRunIDBytes = 16
	retireRunUsageError  = "use dispat recover retire-run --run <run>"
	retireRunIDError     = "retire-run requires exactly one --run with a 32-character lowercase hexadecimal run ID"
)

func (r *runner) validateRetirementRun() (int, bool) {
	runs := *r.o.retirementRunIDs
	if len(runs) == 1 {
		id, err := hex.DecodeString(runs[0])
		if err == nil && len(id) == retirementRunIDBytes && hex.EncodeToString(id) == runs[0] {
			return 0, false
		}
	}
	logbridge.FromZerolog(r.boot).Error(retireRunIDError)
	r.usage(cmdRecover)
	return 2, true
}

type runRetirer interface {
	RetireRun(context.Context, string) error
}

func (r *runner) runRetirement(ctx context.Context, operator runRetirer, log zerolog.Logger) int {
	run := (*r.o.retirementRunIDs)[0]
	if err := operator.RetireRun(ctx, run); err != nil {
		logbridge.FromZerolog(log).Error("run retirement was refused",
			logger.Err(err),
			logger.Str("run", run),
		)
		return 1
	}
	return 0
}
