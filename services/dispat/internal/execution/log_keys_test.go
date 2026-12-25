// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMessageKindLogLinesHaveOneMessageKey: four lines name the kind of a
// coordination message. Keyed "message", that field was a second "message"
// key on the line, so a reader that keeps the last key lost the kind and one
// that keeps the first lost the text.
func TestMessageKindLogLinesHaveOneMessageKey(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message string
		kind    MessageKind
		log     func(t *testing.T, log zerolog.Logger)
	}{
		{"a reply that is neither a claim nor a result", "the attempt moved on", MessageAck,
			func(t *testing.T, log zerolog.Logger) {
				w := &watcher{coordinator: &Coordinator{Log: log}, link: Link{Name: "build-a"}}
				assert.False(t, w.acceptReply(t.Context(), ChainTip{Branch: "b", Kind: MessageAck}, &attemptState{}))
			}},
		{"a tip a worker does not act on", "assignment inspected", MessageResult,
			func(t *testing.T, log zerolog.Logger) {
				(&Worker{Log: log}).reportIgnoredTip(ChainTip{Branch: "b", OID: "c", Kind: MessageResult})
			}},
		{"an advanced coordination branch", "coordination branch advanced", MessageClaim,
			func(t *testing.T, log zerolog.Logger) {
				fixture := newCoordinatorFixture(t, TransferLimits{MaxManifestBytes: 1 << 20}, answeredPreflight)
				branch := FormatBranch("build-a", KindBuild, time.Now())
				assignment := probeAssignment("build-a", branch)
				offered, err := assign(t.Context(), fixture.orchestrator.mailbox, assignment)
				require.NoError(t, err)
				node := NewGitMailbox(fixture.node.endpoint, fixture.node.git, fixture.node.signer, log)
				_, err = node.Reread(t.Context(), branch)
				require.NoError(t, err)
				_, err = node.Advance(t.Context(), branch, offered, MessageClaim,
					mustMarshalValue(Claim{Header: replyHeader(*assignment), Assignment: offered}), nil)
				require.NoError(t, err)
			}},
		{"an attempt that ended while it was withdrawn", "the attempt ended before it could be withdrawn", MessageResult,
			func(t *testing.T, log zerolog.Logger) {
				fixture := newCoordinatorFixture(t, TransferLimits{MaxManifestBytes: 1 << 20}, answeredPreflight)
				fixture.coordinator.Log = log
				fixture.coordinator.Timeouts.Cancel = 5 * time.Second
				branch := FormatBranch("build-a", KindBuild, time.Now())
				assignment := probeAssignment("build-a", branch)
				assignment.Kind, assignment.Task = KindBuild, "app:build"
				offered, err := assign(t.Context(), fixture.orchestrator.mailbox, assignment)
				require.NoError(t, err)
				fixture.coordinator.recordOwnedRef(t.Context(), ownedRefStep{node: "build-a", branch: branch, oid: offered})
				_, err = fixture.node.mailbox.Reread(t.Context(), branch)
				require.NoError(t, err)
				claimed, err := fixture.node.mailbox.Advance(t.Context(), branch, offered, MessageClaim,
					mustMarshalValue(Claim{Header: replyHeader(*assignment), Assignment: offered}), nil)
				require.NoError(t, err)
				transport := &retryRaceTransport{transportx: fixture.orchestrator.mailbox.remote}
				transport.onRetry = func() error {
					_, pushErr := fixture.node.mailbox.Advance(t.Context(), branch, claimed, MessageResult,
						mustMarshalValue(Result{Header: replyHeader(*assignment), Assignment: offered,
							Status: StatusSucceeded}), nil)
					return pushErr
				}
				fixture.orchestrator.mailbox.remote = transport
				fixture.coordinator.withdrawAttempt(t.Context(), "build-a", "app:build", 1,
					KindBuild, taskOffer{branch: branch, kind: KindBuild, offered: offered}, offered)
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			tc.log(t, zerolog.New(&out).Level(zerolog.TraceLevel))
			line := findLogLine(t, out.String(), tc.message)
			requireUniqueKeys(t, line)
			var fields map[string]any
			require.NoError(t, json.Unmarshal([]byte(line), &fields))
			assert.Equal(t, tc.message, fields["message"])
			assert.Equal(t, string(tc.kind), fields[messageKindLogField])
		})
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
