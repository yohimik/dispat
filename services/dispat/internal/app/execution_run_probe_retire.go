// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"os"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	retainedRunProbeRetireTimeoutSeconds       = 30
	retainedRunProbeRetireSkippedMessage       = "the probe branches of the run that is over are left: they cannot be authenticated"
	retainedRunProbeRetireFailedMessage        = "the probe branches of the run that is over could not all be deleted"
	retainedRunProbeRetireRunLogField          = "run"
	retainedRunProbeRetireOtherRunMessage      = "the probe branches of the run that is over are left: its journal names a bootstrap of another run"
	retainedRunProbeRetireBootstrapRunLogField = "bootstrapRun"
)

// retireOverRunProbes attempts to delete probe branches left before
// admission. The caller holds the same checkout gate that the original
// process held during its run. The bootstrap names the mailbox. Only a probe whose
// signed assignment names the run and bootstrap is eligible for deletion
// at the tip read. A failed deletion or missing authentication leaves the
// probe for a later preflight to diagnose.
func (a *App) retireOverRunProbes(ctx context.Context, identity firstRunIdentity) {
	settings := a.cfg.Execution
	if identity.BootstrapOID == retainedRunAbsentValueText || settings == nil ||
		settings.SecretEnv == retainedRunAbsentValueText {
		return
	}
	log := a.log.With().Str(retainedRunProbeRetireRunLogField, identity.Run).Logger()
	signer, err := execution.NewSigner(os.Getenv(settings.SecretEnv))
	if err != nil {
		logbridge.FromZerolog(log).Warn(retainedRunProbeRetireSkippedMessage,
			logger.Err(err),
		)
		return
	}
	limits := formatTransferLimits(settings)
	local := execution.NewGitMailbox(retainedRunAbsentValueText, a.git, signer, a.log)
	bootstrap, err := local.ReadChoreographyBootstrap(ctx, identity.BootstrapOID,
		int64(limits.MaxManifestBytes), limits.MaxPackBytes)
	if err != nil {
		logbridge.FromZerolog(log).Warn(retainedRunProbeRetireSkippedMessage,
			logger.Err(err),
		)
		return
	}
	if bootstrap.Run != identity.Run {
		logbridge.FromZerolog(log).Warn(retainedRunProbeRetireOtherRunMessage,
			logger.Str(retainedRunProbeRetireBootstrapRunLogField, bootstrap.Run),
		)
		return
	}
	nodes := make([]string, 0, len(bootstrap.JoinPolicy.Authorized))
	for _, node := range bootstrap.JoinPolicy.Authorized {
		nodes = append(nodes, node.Name)
	}
	retireCtx, cancel := context.WithTimeout(ctx, retainedRunProbeRetireTimeoutSeconds*time.Second)
	defer cancel()
	mailbox := execution.NewGitMailbox(bootstrap.CoordinationEndpoint, a.git, signer, a.log)
	if _, err := execution.RetireOverRunProbes(retireCtx, execution.OverRunProbes{Mailbox: mailbox,
		Run: identity.Run, BootstrapOID: identity.BootstrapOID, Nodes: nodes,
		MaxDocumentBytes: int64(limits.MaxManifestBytes)}); err != nil {
		logbridge.FromZerolog(log).Warn(retainedRunProbeRetireFailedMessage,
			logger.Err(err),
		)
	}
}
