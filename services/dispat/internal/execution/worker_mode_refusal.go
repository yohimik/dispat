// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
)

// UnsupportedDistributionModeErrorFormat is the one wording both sides use
// for a node that does not implement a run's mode: the choreographer that
// refuses the run, and the first node whose preflight it then never answers.
const UnsupportedDistributionModeErrorFormat = "choreographer %s (dispat %s) does not implement distribution mode %s"

const unansweredProbeModeErrorFormat = "no signed report within the preflight wait; a node whose dispat does not implement distribution mode %s refuses the probe before effects and logs \"" +
	UnsupportedDistributionModeErrorFormat + "\": %w"

// UnsupportedCoordinationProtocolErrorFormat names a node that does not
// implement the bootstrap protocol a run signs. Such a node reads the signed
// bootstrap as unreadable and refuses it before effects.
const UnsupportedCoordinationProtocolErrorFormat = "choreographer %s does not implement coordination protocol %d"

const unansweredProbeProtocolErrorFormat = "no signed report within the preflight wait; " +
	UnsupportedCoordinationProtocolErrorFormat + ", or does not implement distribution mode %s, and refuses the probe before effects: %w"

const (
	unsupportedModeRefusalMessage = "the run is refused before any effect"
	unsupportedModeCodeLogField   = "code"
	unsupportedModeUnknownVersion = "unknown"
)

// refuseUnsupportedMode reports a run whose signed mode this binary does not
// implement and answers whether err was that refusal. The run is never
// joined, so the refusal is reported once, where it is decided.
func (w *Worker) refuseUnsupportedMode(err error) bool {
	var rejection *Rejection
	if !errors.As(err, &rejection) || rejection.Reason != ReasonDistributionMode {
		return false
	}
	version := w.Report.Dispat
	if version == workerRuntimeNoIdentity {
		version = unsupportedModeUnknownVersion
	}
	if outputLog := executionLogger(w.Log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(unsupportedModeRefusalMessage,
			logger.Str(unsupportedModeCodeLogField, CodeConfiguration),
			logger.Err(fmt.Errorf(UnsupportedDistributionModeErrorFormat, w.Node, version, rejection.Mode)))
	}
	return true
}

// explainUnansweredProbe names the run's mode beside a probe that timed out.
// A choreographer that does not implement the mode refuses the probe before
// effects and never answers, so the first node cannot learn its version.
func (c *Coordinator) explainUnansweredProbe(node string, err error) error {
	if c.Mode == coordinatorMissingIdentity || !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if protocol := ChoreographyBootstrapProtocol(DistributionMode(c.Mode)); protocol != ChoreographyProtocolVersion {
		return fmt.Errorf(unansweredProbeProtocolErrorFormat, node, protocol, c.Mode, err)
	}
	return fmt.Errorf(unansweredProbeModeErrorFormat, c.Mode, node, unsupportedModeUnknownVersion, c.Mode, err)
}
