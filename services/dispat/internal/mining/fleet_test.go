// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"golang.org/x/sync/errgroup"
)

// BenchmarkPrivateFleet measures one full signed Git round with one shard
// per single-slot worker. All workers share the local Docker engine. Run
// with DISPAT_TEST_MINER_DOCKER=1 and -benchtime=1x on a disposable host.
func BenchmarkPrivateFleet(b *testing.B) {
	if os.Getenv("DISPAT_TEST_MINER_DOCKER") != "1" || os.Getuid() <= 0 {
		b.Skip("requires explicit opt-in and a non-root Docker client")
	}
	for _, n := range []int{2, 4, 8, 16} {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchmarkFleet(b, n) })
	}
}

func benchmarkFleet(b *testing.B, count int) {
	const image = "alpine@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f"
	box, remote := localMailbox(b)
	require.NoError(b, os.WriteFile(filepath.Join(box.dir, "input"), []byte("verified"), 0600))
	for _, args := range [][]string{{"add", "input"}, {"commit", "-qm", "fixture"}, {"remote", "add", "origin", testMailboxURL}, {"push", "origin", "HEAD:refs/heads/main"}} {
		_, err := box.git(b.Context(), nil, args...)
		require.NoError(b, err)
	}
	b.Setenv("FLEET_PROJECT", base64.RawURLEncoding.EncodeToString(box.private.Seed()))
	starter, allow := 0, true
	cfg := &models.MarketplaceConfig{IdentityKeyEnv: "FLEET_PROJECT", Enabled: true, Tasks: true, MinReputation: &starter, MinerKeys: map[string]string{}}
	repo := models.MinerRepository{URL: testMailboxURL, ProjectKey: box.identity(), AllowUnpaid: &allow}
	var workers []*models.MinerConfig
	for i := range count {
		name := fmt.Sprintf("WORKER_%d", i)
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(b, err)
		b.Setenv(name, base64.RawURLEncoding.EncodeToString(key.Seed()))
		cfg.MinerKeys[name] = base64.RawURLEncoding.EncodeToString(pub)
		workers = append(workers, &models.MinerConfig{Name: name, IdentityKeyEnv: name, Repositories: &models.MinerRepositories{Include: []models.MinerRepository{repo}}})
	}
	task := Task{Name: "test", Dir: box.dir, Runtime: &models.Runtime{Type: models.RuntimeDocker, Image: image}, Commands: []string{`test "$(cat input)" = verified && test "$DISPAT_SHARD_INDEX" -lt "$DISPAT_SHARD_COUNT"`}, Rule: models.Mining{Shards: &models.Shards{Count: count}}}
	b.ReportAllocs()
	for b.Loop() {
		ctx, cancel := context.WithCancel(b.Context())
		group, ctx := errgroup.WithContext(ctx)
		for _, worker := range workers {
			group.Go(func() error {
				err := Serve(ctx, worker, zerolog.New(os.Stderr).Level(zerolog.WarnLevel))
				if ctx.Err() != nil {
					return nil
				}
				return err
			})
		}
		session := NewSession(box.dir, &models.ExecutionConfig{Decentralized: cfg, Timeouts: &models.ExecutionTimeoutsConfig{Admission: 180, Task: 60}}, zerolog.Nop(), false)
		err := session.Execute(ctx, task)
		cancel()
		session.Close()
		require.NoError(b, group.Wait())
		require.NoError(b, err)
	}
	evidence, err := box.list(b.Context(), box.source, "*/verified", "history/*")
	require.NoError(b, err)
	verified, operators := 0, 0
	for ref := range evidence {
		if strings.HasSuffix(ref, "/verified") {
			verified++
		} else if strings.HasPrefix(ref, "history/") {
			operators++
		}
	}
	require.Equal(b, count*b.N, verified)
	b.ReportMetric(float64(operators), "distinct-miners")
	b.ReportMetric(float64(verified)/float64(b.N), "shards/op")
	var bytes int64
	require.NoError(b, filepath.WalkDir(filepath.Join(remote, "objects"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			bytes += info.Size()
		}
		return err
	}))
	b.ReportMetric(float64(bytes)/float64(b.N), "Git-bytes/op")
}
