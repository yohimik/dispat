// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"os"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

const (
	retainedRunProbeRetireTimeoutSeconds       = 30
	retainedRunProbeRetireSkippedMessage       = "the probe branches of the run that is over are left: they cannot be authenticated"
	retainedRunProbeRetireFailedMessage        = "the probe branches of the run that is over could not all be deleted"
	retainedRunProbeRetireRunLogField          = "run"
	retainedRunProbeRetireOtherRunMessage      = "the probe branches of the run that is over are left: its journal names a bootstrap of another run"
	retainedRunProbeRetireBootstrapRunLogField = "bootstrapRun"
)

// retireOverRunProbes deletes the probe branches a run of this checkout left
// when it stopped before any node was admitted. The run is over: its journal
// was reopened under the checkout's gate, which its process held for its
// whole life. Its bootstrap names the mailbox, and only probes whose signed
// assignment names that run and bootstrap are deleted, at the tips read. A
// probe it cannot authenticate stays, and the next preflight names it if it
// keeps a node from answering.
func (a *App) retireOverRunProbes(ctx context.Context, identity firstRunIdentity) {
	settings := a.cfg.Execution
	if identity.BootstrapOID == retainedRunAbsentValueText || settings == nil ||
		settings.SecretEnv == retainedRunAbsentValueText {
		return
	}
	log := a.log.With().Str(retainedRunProbeRetireRunLogField, identity.Run).Logger()
	signer, err := execution.NewSigner(os.Getenv(settings.SecretEnv))
	if err != nil {
		log.Warn().Err(err).Msg(retainedRunProbeRetireSkippedMessage)
		return
	}
	limits := formatTransferLimits(settings)
	local := execution.NewGitMailbox(retainedRunAbsentValueText, a.git, signer, a.log)
	bootstrap, err := local.ReadChoreographyBootstrap(ctx, identity.BootstrapOID,
		int64(limits.MaxManifestBytes), limits.MaxPackBytes)
	if err != nil {
		log.Warn().Err(err).Msg(retainedRunProbeRetireSkippedMessage)
		return
	}
	if bootstrap.Run != identity.Run {
		log.Warn().Str(retainedRunProbeRetireBootstrapRunLogField, bootstrap.Run).
			Msg(retainedRunProbeRetireOtherRunMessage)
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
		log.Warn().Err(err).Msg(retainedRunProbeRetireFailedMessage)
	}
}
