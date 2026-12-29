// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaimHeldAheadLogsDistinguishWriterAndWorker(t *testing.T) {
	const (
		writer    = "ci-1"
		worker    = "node-a"
		aheadTask = "d"
		admission = "claim admitted ahead of the node's running task; counted apart until the node's next release"
		release   = "released claim held ahead"
		transfer  = "moved the claim held ahead onto the node's capacity"
	)
	for _, test := range []struct {
		name, releasedTask, message string
	}{
		{name: "release ahead claim", releasedTask: aheadTask, message: release},
		{name: "transfer predecessor charge", releasedTask: "a", message: transfer},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newClaimAheadFixture(t, true)
			var output bytes.Buffer
			opts := f.opts
			opts.Log = zerolog.New(&output).Level(zerolog.DebugLevel).
				With().Str("role", "orchestrator").Str("node", writer).Logger()
			broker, err := RecoverFirstNodeBroker(t.Context(), opts)
			require.NoError(t, err)
			f.broker = broker

			claims := make(map[string]string)
			for _, task := range []string{"a", "b", aheadTask} {
				receipt := f.claim(t, task)
				require.True(t, receipt.Accepted)
				claims[task] = receipt.OID
			}
			broker.mu.Lock()
			broker.releaseNodeClaimLocked(worker, broker.tasks[test.releasedTask], claims[test.releasedTask])
			broker.mu.Unlock()

			var messages []string
			for _, line := range bytes.Split(bytes.TrimSpace(output.Bytes()), []byte("\n")) {
				var event map[string]any
				require.NoError(t, json.Unmarshal(line, &event))
				message, _ := event["message"].(string)
				if message != admission && message != release && message != transfer {
					continue
				}
				messages = append(messages, message)
				t.Logf("%s", line)
				assertClaimAheadLogKeysAreUnique(t, line)
				assert.Equal(t, writer, event["node"])
				assert.Equal(t, worker, event["worker"])
				assert.Equal(t, "orchestrator", event["role"])
				assert.Equal(t, "debug", event["level"])
				assert.Equal(t, opts.Binding.Run, event["run"])
				assert.Equal(t, aheadTask, event["task"])
				if message == admission {
					assert.NotContains(t, event, "releasedTask")
				} else {
					assert.Equal(t, test.releasedTask, event["releasedTask"])
				}
			}
			assert.Equal(t, []string{admission, test.message}, messages)
		})
	}
}

// Unmarshal accepts duplicate object keys. Read the original field names
// before interpreting their decoded values.
func assertClaimAheadLogKeysAreUnique(t *testing.T, line []byte) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(line))
	start, err := decoder.Token()
	require.NoError(t, err)
	require.Equal(t, json.Delim('{'), start)
	keys := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		require.NoError(t, err)
		key, isKey := token.(string)
		require.True(t, isKey, "JSON object field name in %s", line)
		assert.NotContains(t, keys, key, "repeated JSON field in %s", line)
		keys[key] = struct{}{}
		var value json.RawMessage
		require.NoError(t, decoder.Decode(&value))
	}
	end, err := decoder.Token()
	require.NoError(t, err)
	require.Equal(t, json.Delim('}'), end)
}
