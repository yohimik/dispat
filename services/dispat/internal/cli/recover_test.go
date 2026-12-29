// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestRetireRunCLIOnlyAcceptsAnExplicitRun(t *testing.T) {
	t.Setenv(updateCheckEnv, "0")
	id := strings.Repeat("a", 32)
	for _, tc := range []struct {
		name    string
		args    []string
		message string
	}{
		{"missing action", []string{"recover", "--run", id}, retireRunUsageError},
		{"unknown action", []string{"recover", "reconcile", "--run", id}, retireRunUsageError},
		{"missing run", []string{"recover", "retire-run"}, retireRunIDError},
		{"duplicate run", []string{"recover", "retire-run", "--run", id, "--run=" + id}, retireRunIDError},
		{"uppercase run", []string{"recover", "retire-run", "--run=" + strings.ToUpper(id)}, retireRunIDError},
		{"extra positional", []string{"recover", "retire-run", "extra", "--run=" + id}, retireRunUsageError},
		{"forwarded executable", []string{"recover", "retire-run", "--run=" + id, "--", "script"}, "does not forward arguments"},
		{"foreign flag", []string{"status", "--run=" + id}, "--run is not"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			require.Equal(t, 2, Run(tc.args, &stdout, &stderr))
			require.Contains(t, stderr.String(), tc.message)
		})
	}
	var stdout, stderr bytes.Buffer
	require.Equal(t, 0, Run([]string{"recover", "retire-run", "--help"}, &stdout, &stderr))
	require.Contains(t, stderr.String(), "retire-run")
	require.Contains(t, stderr.String(), "--run")
}

func TestRetireRunCLIRefusesAnExecutingChoreographer(t *testing.T) {
	require.True(t, isRefusedUnderWorkerAuthority(cmdRecover))
}

type retireRunRecorder struct {
	ctx context.Context
	run string
	err error
}

func (r *retireRunRecorder) RetireRun(ctx context.Context, run string) error {
	r.ctx, r.run = ctx, run
	return r.err
}

func TestRetireRunCLIInvokesOperatorWithExactRunAndLogsRefusal(t *testing.T) {
	runs := []string{strings.Repeat("d", 32)}
	r := &runner{o: &options{retirementRunIDs: &runs}}
	ctx := t.Context()
	operator := &retireRunRecorder{}
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	require.Equal(t, 0, r.runRetirement(ctx, operator, logger))
	require.Equal(t, ctx, operator.ctx)
	require.Equal(t, runs[0], operator.run)
	operator.err = errors.New("the signed stop cannot be verified")
	require.Equal(t, 1, r.runRetirement(ctx, operator, logger))
	require.Contains(t, logs.String(), runs[0])
	require.Contains(t, logs.String(), operator.err.Error())
	require.Contains(t, logs.String(), `"level":"error"`)
}
