// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	lib "github.com/yohimik/kit/pkg/config"
)

func TestBootLoggerEncodesGenericFieldsThroughKit(t *testing.T) {
	var output bytes.Buffer
	previous := bootLog.Load()
	t.Cleanup(func() { bootLog.Store(previous) })
	UseLogger(zerolog.New(&output).Level(zerolog.TraceLevel))

	// Generic fields have no production callers in the pinned config module.
	// Keep the bridge's current encoding visible if that changes.
	const durationMicroseconds = 1500
	(bootLogger{}).Log(lib.LevelDebug, "config fixture",
		lib.Any("binary", []byte("AB")),
		lib.Any("duration", durationMicroseconds*time.Microsecond),
		lib.Any("share", bootLogStringer{Value: "fixture"}),
		lib.Any("genericError", errors.New("fixture failure")),
	)
	const line = `{"level":"debug","binary":"AB","duration":1.5,"share":"string fixture","genericError":"fixture failure","message":"config fixture"}`
	require.Equal(t, line+"\n", output.String())
}

type bootLogStringer struct{ Value string }

func (s bootLogStringer) String() string { return "string " + s.Value }
