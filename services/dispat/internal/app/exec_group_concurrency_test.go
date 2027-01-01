// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func concurrentExecFixture(t *testing.T) *App {
	t.Helper()
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
		"first":"one","second":"two","third":"three",
		"join":{"group":["first","second","third"]}
	}}`), &cfg))
	cfg.BuildConcurrency = 2
	return execRepo(t, &cfg)
}

func TestExecGroupHandlesSecondFailureBeforeDraining(t *testing.T) {
	for _, mode := range []string{"all", "race"} {
		t.Run(mode, func(t *testing.T) {
			a := concurrentExecFixture(t)
			first, second, handled := exitErr(t, 3), exitErr(t, 7), exitErr(t, 9)
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				started, handler := make(chan struct{}), make(chan struct{})
				ended := make(chan string, 4)
				runner := localGroupRunner(func(ctx context.Context, _, cmd string, _ []string) error {
					defer func() { ended <- cmd }()
					switch cmd {
					case "one --watch":
						close(started)
						select {
						case <-handler:
							return first
						case <-ctx.Done():
							return ctx.Err()
						}
					case "two --watch":
						<-started
						return second
					case "notify":
						close(handler)
						return handled
					case "three --watch":
						return nil
					default:
						return errors.New("unexpected command")
					}
				})
				code, err := a.Exec(ctx, ExecOptions{Script: "join", Settle: mode, Args: []string{"--watch"}, OnFailure: "notify", Runner: runner})
				require.NoError(t, err)
				require.NoError(t, ctx.Err())
				require.Equal(t, 9, code)
				require.Len(t, ended, 4)
				require.Equal(t, "two --watch", <-ended)
				require.ElementsMatch(t, []string{"one --watch", "three --watch", "notify"}, []string{<-ended, <-ended, <-ended})
			})
		})
	}
}

// Starting the queued member proves a slot really opened after the second
// member returned. The first cannot finish before that event.
func TestExecGroupSettlesByCompletionAndDrainsQueuedMembers(t *testing.T) {
	for _, tc := range []struct {
		name, mode       string
		secondCode, want int
	}{
		{"second passes", "race", 0, 0},
		{"second fails", "race", 7, 7},
		{"first failure", "all", 7, 7},
		{"any passes", "any", 0, 0},
		{"all fail", "any", 7, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := concurrentExecFixture(t)
			first, third := exitErr(t, 3), exitErr(t, 5)
			var second error
			if tc.secondCode != 0 {
				second = exitErr(t, tc.secondCode)
			}
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				started, queued, drained := make(chan struct{}), make(chan struct{}), make(chan struct{})
				runner := localGroupRunner(func(ctx context.Context, _, cmd string, _ []string) error {
					switch cmd {
					case "one":
						close(started)
						select {
						case <-queued:
							close(drained)
							return first
						case <-ctx.Done():
							return ctx.Err()
						}
					case "two":
						<-started
						return second
					default:
						close(queued)
						return third
					}
				})
				var logs bytes.Buffer
				a.log = zerolog.New(&logs)
				code, err := a.Exec(ctx, ExecOptions{Script: "join", Settle: tc.mode, Runner: runner})
				require.NoError(t, err)
				require.NoError(t, ctx.Err())
				require.Equal(t, tc.want, code)
				select {
				case <-drained:
				default:
					t.Fatal("returned before drain")
				}
				if tc.mode == "any" && tc.want != 0 {
					text := logs.String()
					require.Contains(t, text, "first: exit status 3")
					require.Less(t, strings.Index(text, "first: exit status 3"), strings.Index(text, "second: exit status 7"))
					require.Less(t, strings.Index(text, "second: exit status 7"), strings.Index(text, "third: exit status 5"))
				}
			})
		})
	}
}

func TestExecGroupOneExplicitSlotKeepsDeclarationOrder(t *testing.T) {
	a := concurrentExecFixture(t)
	a.cfg.Execution = &public.ExecutionConfig{Concurrency: public.Int(1)}
	first := exitErr(t, 7)
	var order []string
	runner := localGroupRunner(func(_ context.Context, _, cmd string, _ []string) error {
		order = append(order, cmd)
		if cmd == "one" {
			return first
		}
		return nil
	})
	code, err := a.Exec(t.Context(), ExecOptions{Script: "join", Settle: "race", Runner: runner})
	require.NoError(t, err)
	require.Equal(t, 7, code)
	require.Equal(t, []string{"one", "two", "three"}, order)
}

func TestExecGroupCancellationStopsAdmissionAndWaitsForStartedMembers(t *testing.T) {
	a := concurrentExecFixture(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		ended := make(chan string, 3)
		runner := localGroupRunner(func(ctx context.Context, _, cmd string, _ []string) error {
			<-ctx.Done()
			ended <- cmd
			return ctx.Err()
		})
		code, err := a.Exec(ctx, ExecOptions{Script: "join", Runner: runner})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, 1, code)
		require.Len(t, ended, 2)
		require.ElementsMatch(t, []string{"one", "two"}, []string{<-ended, <-ended})
	})
}

type execGroupStreamRunner struct{}

func (execGroupStreamRunner) Run(_ context.Context, _, cmd string, _ []string, out, errOut io.Writer) error {
	for range 100 {
		if _, err := io.WriteString(out, cmd+"\n"); err != nil {
			return err
		}
		if _, err := io.WriteString(errOut, cmd+"\n"); err != nil {
			return err
		}
	}
	return nil
}

func TestExecGroupSerializesSharedStreams(t *testing.T) {
	a := concurrentExecFixture(t)
	var buf bytes.Buffer
	code, err := a.Exec(t.Context(), ExecOptions{Script: "join", Runner: execGroupStreamRunner{}, Stdout: &buf, Stderr: &buf})
	require.NoError(t, err)
	require.Zero(t, code)
	for _, cmd := range []string{"one", "two", "three"} {
		require.Equal(t, 200, strings.Count(buf.String(), cmd+"\n"))
	}
}

func TestExecGroupPackageWeightLimitsThreeSlots(t *testing.T) {
	var cfg config.File
	require.NoError(t, json.Unmarshal([]byte(`{
		"scripts":{"first":"one","second":"two","join":{"group":["first","second"]}},
		"spaces":{"libs":{"path":"packages","flow":{},"packages":{"core":{"concurrency":[2]}}}}
	}`), &cfg))
	cfg.BuildConcurrency = 3
	a := execRepo(t, &cfg)
	subject := LocationPackage("core")
	pkg, err := a.discoverPackage(subject.name)
	require.NoError(t, err)
	require.Equal(t, 2, pkg.BuildWeight)
	synctest.Test(t, func(t *testing.T) {
		starts := make(chan string, 2)
		resume := make(chan struct{})
		done := make(chan error, 1)
		runner := localGroupRunner(func(_ context.Context, _, cmd string, _ []string) error {
			starts <- cmd
			<-resume
			return nil
		})
		go func() {
			_, err := a.Exec(t.Context(), ExecOptions{Subject: subject, Fallback: true, Script: "join", Runner: runner})
			done <- err
		}()
		synctest.Wait()
		count := len(starts)
		close(resume)
		require.NoError(t, <-done)
		require.Equal(t, 1, count)
		require.Len(t, starts, 2)
		require.Equal(t, "one", <-starts)
		require.Equal(t, "two", <-starts)
	})
}

// The real host script cannot finish before the fake Docker handler. For
// exhausted any, the queued third script releases it instead, and the host
// must run the handler for the first declared failure.
func TestExecGroupHandlerUsesReportingMemberRuntime(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(script.DockerImageEnv, "")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
[ "$1" = run ] || exit 0
for command do :; done
case "$command" in
  fail) echo failed > second; exit 7;;
  *) echo docker >> handled; echo go > resume; exit 9;;
esac
`), 0700))
	for _, tc := range []struct {
		mode    string
		code    int
		handled string
	}{{"race", 9, "docker\n"}, {"any", 11, "host\n"}} {
		t.Run(tc.mode, func(t *testing.T) {
			var cfg config.File
			require.NoError(t, json.Unmarshal([]byte(`{"scripts":{
				"first":"while [ ! -f resume ]; do sleep 0.01; done; echo drained > first; exit 3",
				"second":"fail","third":"echo go > resume; exit 5",
				"join":{"group":["first","second"]},
				"exhaust":{"group":["first","second","third"]}
			}}`), &cfg))
			cfg.Runtime = &public.Runtime{Type: public.RuntimeOS}
			cfg.Runtimes = &public.Runtimes{Scripts: map[string]public.Runtime{
				"second": {Type: public.RuntimeDocker, Image: "example.invalid/worker@sha256:" + strings.Repeat("a", 64)},
			}}
			cfg.BuildConcurrency = 2
			a := execRepo(t, &cfg)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			name := "join"
			if tc.mode == "any" {
				name = "exhaust"
			}
			code, err := a.Exec(ctx, ExecOptions{Dir: a.root, Script: name, Settle: tc.mode, OnFailure: "echo host >> handled; exit 11"})
			require.NoError(t, err)
			require.NoError(t, ctx.Err())
			require.Equal(t, tc.code, code)
			require.FileExists(t, filepath.Join(a.root, "first"))
			require.FileExists(t, filepath.Join(a.root, "second"))
			data, err := os.ReadFile(filepath.Join(a.root, "handled"))
			require.NoError(t, err)
			require.Equal(t, tc.handled, string(data))
		})
	}
}
