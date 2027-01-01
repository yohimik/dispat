// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestExecScriptGroupConfiguredSettlementDrainsInOrderWithOneSlot(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		badSecond  bool
		wantCode   int
		want       []string
	}{
		{"any wins", "any", false, 0, []string{"one", "two", "three"}},
		{"any exhausted", "any", true, 13, []string{"one", "two", "three", "notify"}},
		{"all fails", "all", false, 13, []string{"one", "notify", "two", "three"}},
		{"race fails", "race", false, 13, []string{"one", "notify", "two", "three"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg config.File
			require.NoError(t, json.Unmarshal([]byte(`{"scripts":{"a":["one","unreachable"],"b":"two","c":"three","join":{"group":["a","b","c"],"settle":"`+tc.mode+`"}}}`), &cfg))
			cfg.BuildConcurrency = 1
			a := execRepo(t, &cfg)
			var logs bytes.Buffer
			a.log = zerolog.New(&logs)
			f := &fakeRunner{outcomes: map[string]error{"one": exitErr(t, 7), "three": exitErr(t, 9), "notify": exitErr(t, 13)}}
			if tc.badSecond {
				f.outcomes["two"] = exitErr(t, 8)
			}
			code, err := a.Exec(t.Context(), ExecOptions{Dir: a.root, Script: "join", OnFailure: "notify", Runner: f})
			require.NoError(t, err)
			require.Equal(t, tc.wantCode, code)
			require.Equal(t, tc.want, f.ran)
			require.Len(t, f.dirs, len(tc.want))
			for _, dir := range f.dirs {
				require.Equal(t, a.root, dir)
			}
			if tc.mode == "any" && !tc.badSecond {
				require.Contains(t, logs.String(), `"level":"warn"`)
			}
			if tc.badSecond {
				require.Contains(t, logs.String(), "a: exit status 7")
				require.Contains(t, logs.String(), "b: exit status 8")
				require.Contains(t, logs.String(), "c: exit status 9")
				require.Less(t, strings.Index(logs.String(), "a: exit status"), strings.Index(logs.String(), "b: exit status"))
				require.Less(t, strings.Index(logs.String(), "b: exit status"), strings.Index(logs.String(), "c: exit status"))
				f.ran = nil
				code, err = a.Exec(t.Context(), ExecOptions{Dir: a.root, Script: "join", Runner: f})
				require.NoError(t, err)
				require.Equal(t, 7, code)
			}
		})
	}
}
