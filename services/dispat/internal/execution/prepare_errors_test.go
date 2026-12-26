// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	prepareErrorsConsumer = "app"
	prepareErrorsProvider = "lib"
	prepareErrorsReleased = "core"
	prepareErrorsTask     = "app:build"
)

var prepareErrorsBuildFailed = errors.New("provider build failed")

// prepareErrorsCoordinator is a coordinator whose consumer reads one
// released provider and one prepared provider in the given state.
func prepareErrorsCoordinator(pending *preparation) *Coordinator {
	c := &Coordinator{dispatch: Dispatch{Inputs: func(string) []InputPackage {
		return []InputPackage{{Package: prepareErrorsReleased}, {Package: prepareErrorsProvider, IsPrepared: true}}
	}}, preparations: map[string]*preparation{}}
	if pending != nil {
		c.preparations[prepareErrorsProvider] = pending
	}
	return c
}

func prepareErrorsFinished(err error) *preparation {
	done := make(chan struct{})
	close(done)
	return &preparation{done: done, err: err}
}

func TestPrepareErrorsConsumerWaitsForNoProviderItself(t *testing.T) {
	request := release.StageRequest{Release: &plan.Release{Pkg: &model.Package{Name: prepareErrorsConsumer}}}
	tests := []struct {
		name    string
		pending *preparation
		want    string
		cause   error
	}{
		{name: "provider never started", want: "prepared provider lib did not run before app:build"},
		{name: "provider still running", pending: &preparation{done: make(chan struct{})},
			want: "prepared provider lib is still running when app:build became ready"},
		{name: "provider failed", pending: prepareErrorsFinished(prepareErrorsBuildFailed),
			want: "prepared provider lib failed before app:build", cause: prepareErrorsBuildFailed},
		{name: "provider prepared", pending: prepareErrorsFinished(nil)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := prepareErrorsCoordinator(test.pending).requirePreparedProviderOutputs(prepareErrorsTask, request)
			if test.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.want)
			if test.cause != nil {
				require.ErrorIs(t, err, test.cause)
			}
		})
	}
}
