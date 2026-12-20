// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"golang.org/x/crypto/nacl/box"
)

func TestAdmissionResourceFloors(t *testing.T) {
	cfg := &models.MinerConfig{Concurrency: 12, Isolation: &models.MinerIsolation{CPU: "150%", Memory: "1GiB", Runtime: models.RuntimeDocker, Network: "disabled"}, Resources: &models.MinerResources{CPU: "700%", Memory: "3GiB", Storage: "20GB"}}
	limits, slots, err := capacity(cfg)
	require.NoError(t, err)
	require.Equal(t, 3, slots)
	require.Equal(t, 150, limits.CPUPercent)
	require.Equal(t, int64(1<<30), limits.MemoryBytes)
	require.Equal(t, int64(20_000_000_000), limits.storage)
	cfg.Resources.Memory = "10GiB"
	_, slots, err = capacity(cfg)
	require.NoError(t, err)
	require.Equal(t, 4, slots)
	require.NoError(t, ValidateLimits(cfg))
	for _, invalid := range []models.MinerConfig{
		{Concurrency: maximumSlots + 1},
		{Isolation: &models.MinerIsolation{Runtime: models.RuntimeOS}},
		{Isolation: &models.MinerIsolation{Network: "host"}},
		{Isolation: &models.MinerIsolation{CPU: "0%"}},
		{Isolation: &models.MinerIsolation{Memory: "1"}},
		{Resources: &models.MinerResources{CPU: "1"}},
		{Resources: &models.MinerResources{CPU: "99%"}},
		{Resources: &models.MinerResources{Memory: "1MB"}},
		{Resources: &models.MinerResources{Memory: "0B"}},
		{Resources: &models.MinerResources{Storage: "-1GB"}},
		{Economics: &models.MinerEconomics{HighRewardFrom: "1 S"}},
	} {
		require.Error(t, ValidateLimits(&invalid))
	}
}

func TestAdmissionRejectsUnboundSourcesAndOutputs(t *testing.T) {
	box, _ := localMailbox(t)
	ctx := t.Context()
	miningImageFixture(t)
	_, err := box.git(ctx, nil, "remote", "add", "origin", testMailboxURL)
	require.NoError(t, err)
	cfg := &models.MarketplaceConfig{Enabled: true, Tasks: true, IdentityKeyEnv: "ADMISSION_SEED", MinerKeys: map[string]string{"bob": testIdentity(t, "BOB_SEED")}}
	session := NewSession(box.dir, &models.ExecutionConfig{Decentralized: cfg}, zerolog.Nop(), false)
	defer session.Close()
	require.False(t, (*Session)(nil).IsRequired(&models.Mining{Placement: "miner"}))
	task := Task{Dir: filepath.Join(box.dir, "api"), Name: "api:report", Commands: []string{"test"}, Runtime: &models.Runtime{Type: models.RuntimeDocker, Image: "alpine@sha256:" + strings.Repeat("a", 64)}, Rule: models.Mining{Miners: []string{"bob"}}}
	// An unborn HEAD has no pinned source.
	require.ErrorContains(t, session.Execute(ctx, task), "rev-parse")
	require.NoError(t, os.Mkdir(task.Dir, 0700))
	input := filepath.Join(task.Dir, "input")
	require.NoError(t, os.WriteFile(input, []byte("hello"), 0600))
	for _, args := range [][]string{{"add", "api/input"}, {"commit", "-qm", "fixture"}} {
		_, err = box.git(ctx, nil, args...)
		require.NoError(t, err)
	}
	task.Outputs = []string{"dist"}
	task.RepositoryOutputs = []string{"coverage"}
	job, err := session.prepare(ctx, task)
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join("api", "dist"), "coverage"}, job.Outputs)
	require.Equal(t, []string{"bob"}, job.Miners)
	for _, tc := range []struct {
		reason string
		change func(*Task)
	}{
		{"outside", func(x *Task) { x.Dir = t.TempDir() }},
		{"artifact", func(x *Task) { x.Outputs = []string{"../dist"} }},
		{"artifact", func(x *Task) { x.RepositoryOutputs = []string{".git/config"} }},
		{"shards", func(x *Task) { x.Rule.Shards = &models.Shards{Count: 2} }},
		{"Sonic", func(x *Task) { x.Rule.Reward = "1 S"; cfg.Rewards = &models.RewardConfig{MaximumPerRun: "1 S"} }},
	} {
		trial := task
		tc.change(&trial)
		require.ErrorContains(t, session.Execute(ctx, trial), tc.reason)
	}
	cfg.ArtifactsRepository = "http://example.invalid"
	require.ErrorContains(t, session.Execute(ctx, task), "HTTPS")
	cfg.ArtifactsRepository = "https://example.invalid/other.git"
	require.ErrorContains(t, session.Execute(ctx, task), "private artifacts repository")
	cfg.ArtifactsRepository = ""
	cfg.Visibility = publicVisibility
	cfg.Pools = map[string]models.MinerPool{"ci": {Visibility: privateVisibility}}
	task.Rule.Pool = "ci"
	require.ErrorContains(t, session.Execute(ctx, task), "private offer")
	cfg.Visibility = privateVisibility
	require.NoError(t, os.WriteFile(input, []byte("changed"), 0600))
	require.ErrorContains(t, session.Execute(ctx, task), "committed")
	require.NoError(t, os.WriteFile(input, []byte("hello"), 0600))
	t.Setenv(cfg.IdentityKeyEnv, "")
	require.ErrorContains(t, session.Execute(ctx, task), "Ed25519")
	_, err = session.pinImage(ctx, "invalid image")
	require.Error(t, err)
	refs, err := box.list(ctx, box.source, "*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestAdmissionCancellationReturnsCapacity(t *testing.T) {
	box, _ := localMailbox(t)
	miningImageFixture(t)
	for _, args := range [][]string{{"commit", "--allow-empty", "-qm", "fixture"}, {"remote", "add", "origin", testMailboxURL}} {
		_, err := box.git(t.Context(), nil, args...)
		require.NoError(t, err)
	}
	cfg := &models.MarketplaceConfig{Enabled: true, Tasks: true, IdentityKeyEnv: "PROJECT", MinerKeys: map[string]string{"bob": testIdentity(t, "BOB")}, Scheduling: &models.Scheduling{MaxConcurrentAssignments: 1}}
	testIdentity(t, cfg.IdentityKeyEnv)
	session := NewSession(box.dir, &models.ExecutionConfig{Decentralized: cfg}, zerolog.Nop(), false)
	defer session.Close()
	task := Task{Name: "unit", Dir: box.dir, Commands: []string{"test"}, Runtime: &models.Runtime{Type: models.RuntimeDocker, Image: "alpine@sha256:" + strings.Repeat("a", 64)}}
	require.True(t, session.slots.TryAcquire(1))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	require.ErrorIs(t, session.Execute(ctx, task), context.DeadlineExceeded)
	session.slots.Release(1)
	session.admission = 300 * time.Millisecond
	require.ErrorIs(t, session.Execute(t.Context(), task), errUnclaimed)
	require.True(t, session.slots.TryAcquire(1))
	session.slots.Release(1)
	refs, err := box.list(t.Context(), box.source, "*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestPrivateAdmissionRejectsReplaysAndIneligibleOperators(t *testing.T) {
	project, _ := localMailbox(t)
	peer, other := roundPeer(t), roundPeer(t)
	ctx := t.Context()
	job := Work{ID: nonce(), Miners: []string{"self", "duplicate", "unknown", "starter"}, Terms: Offer{IsPrivate: true, MinimumReputation: 1}}
	r := round{mailbox: project, job: job, advert: nonce(), log: zerolog.Nop(), seen: map[string]bool{},
		keys:     map[string]string{"self": project.identity(), "duplicate": other.identity(), "starter": peer.identity()},
		admitted: []assignment{{key: other.identity()}}}
	for _, claim := range []struct {
		name, offer string
		actor       *mailbox
	}{
		{"starter", "stale", peer}, {"unlisted", r.advert, peer}, {"self", r.advert, project}, {"duplicate", r.advert, other}, {"unknown", r.advert, peer}, {"starter", r.advert, peer},
	} {
		_, err := claim.actor.publish(ctx, project.artifacts, job.ID+"/pending/"+nonce(), proposal{Name: claim.name, Offer: claim.offer})
		require.NoError(t, err)
	}
	wait, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	require.ErrorIs(t, r.admit(wait, 2), context.DeadlineExceeded)
	require.Len(t, r.seen, 6)
	require.Len(t, r.admitted, 1)
	require.False(t, r.approvalStarted)
	refs, err := project.list(ctx, project.source, "*/assigned/*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestPrivateHistoryCannotCreditAnotherShardAfterMidnight(t *testing.T) {
	var h history
	require.True(t, h.credit("2026-01-31", "one", "original"))
	require.True(t, h.credit("2026-02-01", "two", "another"))
	require.False(t, h.credit("2026-02-01", "one", "second shard"))
	require.Equal(t, 2, h.Score)
	require.Equal(t, 2, h.Completed)
	require.Equal(t, "another", h.LastEvidence)
}

func TestPrivateArtifactsMustArriveBySignedDeadline(t *testing.T) {
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	public, secret, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	r := round{mailbox: project, job: Work{ID: nonce(), Recipient: *public, Terms: Offer{IsPrivate: true, TimeoutSeconds: 1}}, log: zerolog.Nop(), secret: secret, advert: nonce(), seen: map[string]bool{}, keys: map[string]string{"bob": peer.identity()}}
	id, err := peer.publish(ctx, peer.artifacts, r.job.ID+"/pending/"+nonce(), proposal{Offer: r.advert, Name: "bob"})
	require.NoError(t, err)
	require.NoError(t, r.admit(ctx, 1))
	var accepted approval
	_, err = peer.read(ctx, peer.source, r.job.ID+"/assigned/"+id, r.admitted[0].oid, &accepted)
	require.NoError(t, err)
	time.Sleep(time.Until(time.Unix(accepted.Deadline, 0)))
	result := outcome{Offer: r.advert, Approval: r.admitted[0].oid, Success: true}
	encrypted, err := result.seal(*public)
	require.NoError(t, err)
	_, err = peer.publish(ctx, peer.artifacts, r.job.ID+"/outcome/"+result.Approval, encrypted)
	require.NoError(t, err)
	require.ErrorIs(t, r.receive(ctx, &r.admitted[0]), context.DeadlineExceeded)
	require.Empty(t, r.admitted[0].hash)
}
