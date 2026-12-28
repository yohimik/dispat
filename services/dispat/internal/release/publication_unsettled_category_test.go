// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestUnsettledPublicationCarriesDiagnosticCategory(t *testing.T) {
	p := mkPlan(planSpec{Names: []string{"a"}})
	runner := &panickingRunner{panicOn: "publish a"}
	executor := newExecutor(execSpec{Runner: &runner.fakeRunner, Tagger: &fakeTagger{}, Build: 1, Publish: 1})
	executor.Runner = runner
	var unsettled error
	executor.OnPublicationUnsettled = func(err error) { unsettled = err }

	runWithin(t, executor, p)

	require.ErrorContains(t, unsettled, "internal error: stage bug")
	// The app keeps the callback error and joins it with the other run errors.
	err := fmt.Errorf("release stopped: %w", errors.Join(unsettled))
	require.Equal(t, "E228", config.DiagnosticCode(err))
	var diagnostic interface{ DiagnosticCategory() string }
	require.ErrorAs(t, err, &diagnostic)
	require.Equal(t, "publication-unknown", diagnostic.DiagnosticCategory())
}
