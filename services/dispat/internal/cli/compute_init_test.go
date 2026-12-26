// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestComputeInitTakesNoOtherComputeFlag: --init only initializes links, so
// a flag that would make compute suggest, write or select is a usage error
// rather than something silently ignored.
func TestComputeInitTakesNoOtherComputeFlag(t *testing.T) {
	root := t.TempDir()
	for _, extra := range [][]string{
		{"--write"}, {"--interactive"}, {"--check"}, {"--topology", "star"}, {"--package", "api"},
		{"--space", "services"}, {"--group", "platform"},
	} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"compute", "--init", "--root", root}, extra...)
		assert.Equal(t, 2, Run(args, &stdout, &stderr), "%v", extra)
		assert.Contains(t, stderr.String(), computeInitAloneErrorText, "%v", extra)
	}
	var stdout, stderr bytes.Buffer
	assert.Equal(t, 2, Run([]string{"compute", "docker", "--init", "--root", root}, &stdout, &stderr))
	assert.Contains(t, stderr.String(), computeInitAloneErrorText)
}

// TestComputeInitIsAComputeFlagOnly: other commands refuse it as foreign.
func TestComputeInitIsAComputeFlagOnly(t *testing.T) {
	var stdout, stderr bytes.Buffer
	assert.Equal(t, 2, Run([]string{"status", "--init", "--root", t.TempDir()}, &stdout, &stderr))
	assert.NotContains(t, stderr.String(), computeInitAloneErrorText)
}
