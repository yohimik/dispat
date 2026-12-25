// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPropagationTraceLinesHaveOneLevelKey: the propagation traces name how far
// from its source a package was reached. Keyed "level", that number was a
// second "level" key on a trace line, so a reader that keeps the last key read
// the line's severity as a number.
func TestPropagationTraceLinesHaveOneLevelKey(t *testing.T) {
	git := newFakeGit(
		commit{sha: "c1", message: "feat(core)^: streaming", files: []string{"libs/core/a.go"}},
	)
	pkgs, deps := testPackages()
	var out bytes.Buffer
	_, err := Compute(context.Background(), git, Options{
		Packages: pkgs, Dependencies: deps, Root: "/r", Log: zerolog.New(&out).Level(zerolog.TraceLevel),
	})
	require.NoError(t, err)

	for _, message := range []string{"plan: propagation edge", "plan: bump propagated"} {
		line := findLogLine(t, out.String(), message)
		requireUniqueKeys(t, line)
		var fields map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &fields))
		assert.Equal(t, "trace", fields["level"], "%s", line)
		assert.EqualValues(t, 1, fields[propagationDepthLogField], "%s", line)
	}
}

func findLogLine(t *testing.T, out, message string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, `"message":"`+message+`"`) {
			return line
		}
	}
	t.Fatalf("no line says %q:\n%s", message, out)
	return ""
}

// requireUniqueKeys fails when any object in the JSON line repeats a key,
// which encoding/json accepts silently.
func requireUniqueKeys(t *testing.T, line string) {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(line))
	var walk func() error
	walk = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		switch token {
		case json.Delim('{'):
			seen := map[string]bool{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				name := key.(string)
				if seen[name] {
					return errors.New("duplicate key " + name)
				}
				seen[name] = true
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		case json.Delim('['):
			for decoder.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = decoder.Token()
			return err
		}
		return nil
	}
	err := walk()
	if errors.Is(err, io.EOF) {
		err = nil
	}
	require.NoError(t, err, "line: %s", line)
}
