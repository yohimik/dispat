//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

var bondedV1GitKey = v1AttemptKey{
	Offer: v1OfferKey{
		Job:   v1JobRef{ChainID: 146, Genesis: [32]byte{1}, Version: 1, Marketplace: [20]byte{2}, JobID: [32]byte{3}},
		Offer: [32]byte{4},
	},
	Miner: [20]byte{5}, Generation: 7,
}

func bondedV1GitSigner(m *mailbox) string {
	return base64.RawURLEncoding.EncodeToString(m.private.Public().(ed25519.PublicKey))
}

func TestBondedV1GitRecordCodec(t *testing.T) {
	m := &mailbox{private: ed25519.NewKeyFromSeed(bytes.Repeat([]byte{22}, ed25519.SeedSize))}
	ref, err := m.v1GitRef(bondedV1GitKey, v1GitProposal)
	require.NoError(t, err)
	body := []byte(`{"proposal":"<&>","nonce":"01"}`)
	packet, err := m.prepareV1Git(bondedV1GitKey, v1GitProposal, body)
	require.NoError(t, err)
	repeated, err := m.prepareV1Git(bondedV1GitKey, v1GitProposal, body)
	require.NoError(t, err)
	require.Equal(t, packet, repeated)
	decoded, err := ref.verify(packet, bondedV1GitSigner(m))
	require.NoError(t, err)
	require.Equal(t, body, decoded)

	_, err = ref.verify(packet, "foreign-signer")
	require.ErrorIs(t, err, errV1GitPacket)
	_, err = ref.verify(packet, "")
	require.ErrorIs(t, err, errV1GitPacket)
	_, err = ref.verify(append(bytes.Clone(packet), '\n'), bondedV1GitSigner(m))
	require.ErrorIs(t, err, errV1GitPacket)
	_, err = ref.verify(bytes.Replace(packet, []byte(`"01"`), []byte(`"02"`), 1), bondedV1GitSigner(m))
	require.ErrorIs(t, err, errV1GitPacket)
	_, err = ref.verify([]byte(`{"Ref":`), bondedV1GitSigner(m))
	require.ErrorIs(t, err, errV1GitPacket)

	var old envelope
	require.NoError(t, json.Unmarshal(packet, &old))
	old.Signature = ed25519.Sign(m.private, append([]byte(ref.name+"\x00"), body...))
	legacy, err := marshalV1GitPacket(old)
	require.NoError(t, err)
	_, err = ref.verify(legacy, bondedV1GitSigner(m))
	require.ErrorIs(t, err, errV1GitPacket)

	_, err = marshalV1GitPacket(envelope{Body: []byte(`{`)})
	require.ErrorIs(t, err, errV1GitPacket)
	for _, uncanonical := range [][]byte{nil, []byte(" {}"), []byte("{} {}"), []byte(`{"a": 1}`)} {
		_, err := m.prepareV1Git(bondedV1GitKey, v1GitProposal, uncanonical)
		require.ErrorIs(t, err, errV1GitPacket)
	}
	ctx := t.Context()
	require.ErrorIs(t, m.publishV1Git(ctx, bondedV1GitKey, v1GitResult, packet), errV1GitPacket)
	m.private = nil
	_, err = m.prepareV1Git(bondedV1GitKey, v1GitProposal, body)
	require.ErrorIs(t, err, errV1GitPacket)
	require.ErrorIs(t, m.publishV1Git(ctx, bondedV1GitKey, v1GitProposal, packet), errV1GitPacket)
}

func TestBondedV1GitRefsBindIdentity(t *testing.T) {
	t.Run("maximum refs are valid and never collide as files and directories", checkBondedV1MaximumGitRefs)

	m := &mailbox{source: "source", artifacts: "artifacts"}
	ref, err := m.v1GitRef(bondedV1GitKey, v1GitReadiness)
	require.NoError(t, err)
	require.Equal(t, "source", ref.remote)
	require.Equal(t, "v1/146-0100000000000000000000000000000000000000000000000000000000000000-1-0200000000000000000000000000000000000000/0300000000000000000000000000000000000000000000000000000000000000/0400000000000000000000000000000000000000000000000000000000000000/readiness/0500000000000000000000000000000000000000/7", ref.name)
	for _, change := range []func(*v1AttemptKey){
		func(k *v1AttemptKey) { k.Offer.Job.ChainID++ },
		func(k *v1AttemptKey) { k.Offer.Job.Genesis[0]++ },
		func(k *v1AttemptKey) { k.Offer.Job.Marketplace[0]++ },
		func(k *v1AttemptKey) { k.Offer.Job.JobID[0]++ },
		func(k *v1AttemptKey) { k.Offer.Offer[0]++ },
		func(k *v1AttemptKey) { k.Miner[0]++ },
		func(k *v1AttemptKey) { k.Generation++ },
	} {
		key := bondedV1GitKey
		change(&key)
		changed, err := m.v1GitRef(key, v1GitReadiness)
		require.NoError(t, err)
		require.NotEqual(t, ref.name, changed.name)
	}
	for _, change := range []func(*v1AttemptKey){
		func(k *v1AttemptKey) { k.Offer.Job.Version++ },
		func(k *v1AttemptKey) { k.Offer.Offer = [32]byte{} },
		func(k *v1AttemptKey) { k.Miner = [20]byte{} },
		func(k *v1AttemptKey) { k.Generation = 0 },
	} {
		key := bondedV1GitKey
		change(&key)
		_, err := m.v1GitRef(key, v1GitProposal)
		require.ErrorIs(t, err, errV1GitIdentity)
	}
	for _, unsafe := range []v1GitStage{"", "../offer", "result.lock", "Result"} {
		_, err := m.v1GitRef(bondedV1GitKey, unsafe)
		require.ErrorIs(t, err, errV1GitIdentity)
	}
	ctx := t.Context()
	_, err = m.prepareV1Git(bondedV1GitKey, v1GitOffer, []byte("{}"))
	require.ErrorIs(t, err, errV1GitIdentity)
	require.ErrorIs(t, m.publishV1Git(ctx, bondedV1GitKey, v1GitOffer, nil), errV1GitIdentity)
	_, _, err = m.readV1Git(ctx, bondedV1GitKey, v1GitOffer, "irrelevant")
	require.ErrorIs(t, err, errV1GitIdentity)
}

func checkBondedV1MaximumGitRefs(t *testing.T) {
	m, _ := localMailbox(t)
	var largestHash [32]byte
	for index := range largestHash {
		largestHash[index] = 0xff
	}
	largestAddress := [20]byte(largestHash[:20])
	offer := v1OfferKey{
		Job:   v1JobRef{ChainID: math.MaxUint64, Genesis: largestHash, Version: 1, Marketplace: largestAddress, JobID: largestHash},
		Offer: largestHash,
	}
	attempt := v1AttemptKey{Offer: offer, Miner: largestAddress, Generation: math.MaxUint64}
	stages := []v1GitStage{v1GitOffer, v1GitProposal, v1GitClaim, v1GitApproval, v1GitAck, v1GitReadiness, v1GitResult}
	refs := make([]string, 0, len(stages))
	for _, stage := range stages {
		key := attempt
		if stage == v1GitOffer {
			key = v1AttemptKey{Offer: offer}
		}
		ref, err := m.v1GitRef(key, stage)
		require.NoError(t, err, stage)
		full := branchRoot + ref.name
		_, err = m.git(t.Context(), nil, "check-ref-format", full)
		require.NoError(t, err, full)
		for _, component := range strings.Split(full, "/") {
			require.NotEmpty(t, component, full)
			require.Equal(t, strings.ToLower(component), component, full)
			require.LessOrEqual(t, len(component), 255, full)
		}
		refs = append(refs, full)
	}

	for index, first := range refs {
		for _, second := range refs[index+1:] {
			require.NotEqual(t, first, second)
			require.False(t, strings.HasPrefix(second, first+"/"), "%s would occupy a directory needed by %s", first, second)
			require.False(t, strings.HasPrefix(first, second+"/"), "%s would occupy a directory needed by %s", second, first)
		}
	}
}

func TestBondedV1GitExchangeUsesScopedRemotes(t *testing.T) {
	for _, same := range []bool{false, true} {
		label := "split remotes"
		if same {
			label = "shared remote"
		}
		t.Run(label, func(t *testing.T) {
			m, _ := localMailbox(t)
			ctx := t.Context()
			if !same {
				artifacts := filepath.Join(t.TempDir(), "artifacts.git")
				_, err := m.git(ctx, nil, "init", "--bare", "--quiet", artifacts)
				require.NoError(t, err)
				m.artifacts = "https://example.invalid/artifacts.git"
				config, err := os.OpenFile(os.Getenv("GIT_CONFIG_GLOBAL"), os.O_APPEND|os.O_WRONLY, 0600)
				require.NoError(t, err)
				_, err = config.WriteString("\n[url \"" + artifacts + "\"]\n insteadOf = " + m.artifacts + "\n")
				require.NoError(t, err)
				require.NoError(t, config.Close())
			}
			restarted, err := newMailbox(ctx, t.TempDir(), models.MinerRepository{
				URL: m.source, ArtifactsRepository: m.artifacts,
			}, m.private)
			require.NoError(t, err)
			for _, stage := range []struct {
				name   v1GitStage
				source bool
			}{
				{v1GitOffer, true}, {v1GitProposal, false}, {v1GitClaim, false},
				{v1GitApproval, true}, {v1GitAck, false}, {v1GitReadiness, true}, {v1GitResult, false},
			} {
				key := bondedV1GitKey
				if stage.name == v1GitOffer {
					key = v1AttemptKey{Offer: key.Offer}
				}
				_, _, err := m.readV1Git(ctx, key, stage.name, bondedV1GitSigner(m))
				require.ErrorIs(t, err, errV1GitMissing)
				body := []byte(`{"stage":"` + string(stage.name) + `"}`)
				packet, err := m.prepareV1Git(key, stage.name, body)
				require.NoError(t, err)
				require.NoError(t, m.publishV1Git(ctx, key, stage.name, packet))

				ref, err := m.v1GitRef(key, stage.name)
				require.NoError(t, err)
				wantRemote, other := m.artifacts, m.source
				if stage.source {
					wantRemote, other = other, wantRemote
				}
				require.Equal(t, wantRemote, ref.remote)
				before, err := m.list(ctx, wantRemote, ref.name)
				require.NoError(t, err)
				require.True(t, objectID.MatchString(before[ref.name]))
				if !same {
					outside, err := m.list(ctx, other, ref.name)
					require.NoError(t, err)
					require.Empty(t, outside)
				}

				require.NoError(t, restarted.publishV1Git(ctx, key, stage.name, packet))
				gotPacket, gotBody, err := restarted.readV1Git(ctx, key, stage.name, bondedV1GitSigner(m))
				require.NoError(t, err)
				require.Equal(t, packet, gotPacket)
				require.Equal(t, body, gotBody)
				conflicting, err := restarted.prepareV1Git(key, stage.name, []byte("{}"))
				require.NoError(t, err)
				require.ErrorIs(t, restarted.publishV1Git(ctx, key, stage.name, conflicting), errV1GitConflict)
				after, err := m.list(ctx, wantRemote, ref.name)
				require.NoError(t, err)
				require.Equal(t, before, after)
			}
		})
	}
}

func publishBondedV1GitTestCommit(t *testing.T, m *mailbox, ref v1GitRef, packet []byte) string {
	t.Helper()
	ctx := t.Context()
	blob, err := m.git(ctx, packet, "hash-object", "-w", "--stdin")
	require.NoError(t, err)
	tree, err := m.git(ctx, []byte("100644 blob "+blob+"\t"+evidenceFile+"\n"), "mktree")
	require.NoError(t, err)
	id, err := m.git(ctx, nil, "commit-tree", tree, "-m", "competing fixture root")
	require.NoError(t, err)
	_, err = m.git(ctx, nil, "push", ref.remote, id+":"+branchRoot+ref.name)
	require.NoError(t, err)
	return id
}

func TestBondedV1GitPublishReconcilesUncertainWrite(t *testing.T) {
	dropped := errors.New("lost push response")
	for _, tc := range []struct {
		name      string
		competing string
		push      bool
		want      error
	}{
		{name: "landed but connection lost", push: true},
		{name: "never landed", want: errV1GitMissing},
		{name: "simultaneous same packet", competing: `{"x":1}`},
		{name: "simultaneous foreign packet", competing: `{"x":2}`, want: errV1GitConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := localMailbox(t)
			ref, err := m.v1GitRef(bondedV1GitKey, v1GitClaim)
			require.NoError(t, err)
			packet, err := ref.sign([]byte(`{"x":1}`), m.private)
			require.NoError(t, err)
			var pushes int
			var winner string
			ref.run = func(ctx context.Context, data []byte, args ...string) (string, error) {
				if args[0] != "push" {
					return m.git(ctx, data, args...)
				}
				pushes++
				require.Contains(t, args, "--no-follow-tags")
				require.Contains(t, args, "--force-with-lease="+branchRoot+ref.name+":")
				if tc.competing != "" {
					other, err := ref.sign([]byte(tc.competing), m.private)
					require.NoError(t, err)
					winner = publishBondedV1GitTestCommit(t, m, ref, other)
					_, err = m.git(ctx, data, args...)
					require.Error(t, err)
				}
				if tc.push {
					_, err := m.git(ctx, data, args...)
					require.NoError(t, err)
				}
				return "", dropped
			}
			err = ref.publish(t.Context(), packet)
			if tc.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.want)
				require.ErrorIs(t, err, dropped)
			}
			require.Equal(t, 1, pushes)
			observed, err := m.list(t.Context(), ref.remote, ref.name)
			require.NoError(t, err)
			if winner != "" {
				require.Equal(t, winner, observed[ref.name])
			}
			if tc.want == errV1GitMissing {
				require.Empty(t, observed)
			}
		})
	}
	m, _ := localMailbox(t)
	for _, command := range []string{"ls-remote", "hash-object", "mktree", "commit-tree"} {
		ref, err := m.v1GitRef(bondedV1GitKey, v1GitClaim)
		require.NoError(t, err)
		ref.run = func(ctx context.Context, data []byte, args ...string) (string, error) {
			if args[0] == command {
				return "", dropped
			}
			require.NotEqual(t, "push", args[0])
			return m.git(ctx, data, args...)
		}
		require.ErrorIs(t, ref.publish(t.Context(), []byte("{}")), dropped)
	}
}

func TestBondedV1GitReadRejectsMovedOrMismatchedRef(t *testing.T) {
	m, remote := localMailbox(t)
	ctx := t.Context()
	ref, err := m.v1GitRef(bondedV1GitKey, v1GitClaim)
	require.NoError(t, err)
	packet, err := ref.sign([]byte(`{"claim":"bound"}`), m.private)
	require.NoError(t, err)
	require.NoError(t, m.publishV1Git(ctx, bondedV1GitKey, v1GitClaim, packet))
	refs, err := m.list(ctx, ref.remote, ref.name)
	require.NoError(t, err)
	original := refs[ref.name]
	_, _, err = m.readV1Git(ctx, bondedV1GitKey, v1GitClaim, "wrong-signer")
	require.ErrorIs(t, err, errV1GitPacket)

	otherRef, err := m.v1GitRef(bondedV1GitKey, v1GitResult)
	require.NoError(t, err)
	otherPacket, err := otherRef.sign([]byte(`{"result":"foreign"}`), m.private)
	require.NoError(t, err)
	other := publishBondedV1GitTestCommit(t, m, otherRef, otherPacket)
	for _, command := range []string{"fetch", "rev-parse", "cat-file", "show"} {
		failed := errors.New("interrupted " + command)
		read := ref
		read.run = func(ctx context.Context, data []byte, args ...string) (string, error) {
			if args[0] == command {
				return "", failed
			}
			return m.git(ctx, data, args...)
		}
		_, err := read.read(ctx)
		require.ErrorIs(t, err, failed)
	}
	for _, size := range []string{"oops", "-1", "0", "999999999"} {
		read := ref
		read.run = func(ctx context.Context, data []byte, args ...string) (string, error) {
			require.NotEqual(t, "show", args[0])
			if args[0] == "cat-file" {
				return size, nil
			}
			return m.git(ctx, data, args...)
		}
		_, err := read.read(ctx)
		require.ErrorIs(t, err, errV1GitPacket)
	}

	invalid := ref
	invalid.run = func(context.Context, []byte, ...string) (string, error) {
		return original + "\t" + branchRoot + otherRef.name, nil
	}
	_, err = invalid.read(ctx)
	require.ErrorIs(t, err, errV1GitConflict)

	moved := ref
	moved.run = func(ctx context.Context, data []byte, args ...string) (string, error) {
		if args[0] == "fetch" {
			_, err := m.git(ctx, nil, "--git-dir="+remote, "update-ref", branchRoot+ref.name, other, original)
			require.NoError(t, err)
		}
		return m.git(ctx, data, args...)
	}
	_, err = moved.read(ctx)
	require.ErrorIs(t, err, errV1GitConflict)
	_, _, err = m.readV1Git(ctx, bondedV1GitKey, v1GitClaim, bondedV1GitSigner(m))
	require.ErrorIs(t, err, errV1GitPacket)
	require.ErrorIs(t, m.publishV1Git(ctx, bondedV1GitKey, v1GitClaim, packet), errV1GitConflict)

	paddedRef, err := m.v1GitRef(bondedV1GitKey, v1GitApproval)
	require.NoError(t, err)
	padded, err := paddedRef.sign([]byte("{}"), m.private)
	require.NoError(t, err)
	publishBondedV1GitTestCommit(t, m, paddedRef, append(bytes.Clone(padded), '\n'))
	_, _, err = m.readV1Git(ctx, bondedV1GitKey, v1GitApproval, bondedV1GitSigner(m))
	require.ErrorIs(t, err, errV1GitPacket)
	require.ErrorIs(t, m.publishV1Git(ctx, bondedV1GitKey, v1GitApproval, padded), errV1GitPacket)
}
