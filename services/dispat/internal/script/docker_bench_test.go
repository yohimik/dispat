// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package script

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
)

const benchmarkFakeDocker = `#!/bin/sh
echo "$*" >>"$DOCKER_LOG"
case "$1 $2" in
 "buildx inspect") if test "$3" = --bootstrap; then test -e "$DOCKER_LOG.builder.$4"; else test -e "$DOCKER_LOG.builder.$3" && cat "$DOCKER_LOG.builder.$3"; fi;;
 "buildx create") printf 'Driver: docker-container\nDriver Options: %s\n' "$6" >"$DOCKER_LOG.builder.$8";;
 "context show") echo default;;
esac
`

// BenchmarkBuildxBuilderLifecycle counts the Buildx builders one
// dispat:build task creates and removes. A created builder starts with an
// empty layer cache, so builder-creates/op is the share of builds that run
// cold; the Docker calls themselves are faked.
func BenchmarkBuildxBuilderLifecycle(b *testing.B) {
	bin := b.TempDir()
	root := b.TempDir()
	log := filepath.Join(bin, "log")
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(benchmarkFakeDocker), 0o700); err != nil {
		b.Fatal(err)
	}
	b.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	b.Setenv("DOCKER_LOG", log)
	b.Setenv(DockerImageEnv, "")
	build := models.RuntimeBuild{Image: imagePin}
	runtime := NewDockerRuntime(root, models.Runtime{Build: &build}, nil, zerolog.Nop())
	b.ResetTimer()
	for range b.N {
		if err := runtime.Run(b.Context(), root, models.BuildCommand, nil, io.Discard, io.Discard); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	data, err := os.ReadFile(log)
	if err != nil {
		b.Fatal(err)
	}
	calls := string(data)
	b.ReportMetric(float64(strings.Count(calls, "buildx create"))/float64(b.N), "builder-creates/op")
	b.ReportMetric(float64(strings.Count(calls, "buildx rm"))/float64(b.N), "builder-removals/op")
	b.ReportMetric(float64(strings.Count(calls, "\n"))/float64(b.N), "docker-calls/op")
}
