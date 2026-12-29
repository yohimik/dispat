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
	"fmt"
	"strconv"
	"strings"
)

type v1GitStage string

const (
	v1GitOffer     v1GitStage = "offer"
	v1GitProposal  v1GitStage = "proposal"
	v1GitClaim     v1GitStage = "claim"
	v1GitApproval  v1GitStage = "approval"
	v1GitAck       v1GitStage = "ack"
	v1GitReadiness v1GitStage = "readiness"
	v1GitResult    v1GitStage = "result"
)

var (
	errV1GitIdentity = errors.New("invalid Sonic V1 Git record identity")
	errV1GitPacket   = errors.New("invalid signed Sonic V1 Git record")
	errV1GitMissing  = errors.New("Sonic V1 Git record is absent")
	errV1GitConflict = errors.New("Sonic V1 Git ref contains different evidence")
)

type v1GitRef struct {
	remote string
	name   string
	run    func(context.Context, []byte, ...string) (string, error)
}

func (m *mailbox) v1GitRef(key v1AttemptKey, stage v1GitStage) (v1GitRef, error) {
	job := key.Offer.Job
	if !job.isValid() || key.Offer.Offer == ([32]byte{}) {
		return v1GitRef{}, errV1GitIdentity
	}
	var remote string
	switch stage {
	case v1GitOffer, v1GitApproval, v1GitReadiness:
		remote = m.source
	case v1GitProposal, v1GitClaim, v1GitAck, v1GitResult:
		remote = m.artifacts
	default:
		return v1GitRef{}, errV1GitIdentity
	}
	name := fmt.Sprintf("v1/%d-%x-%d-%x/%x/%x/%s", job.ChainID, job.Genesis, job.Version, job.Marketplace, job.JobID, key.Offer.Offer, stage)
	hasMiner := key.Miner != ([20]byte{})
	if stage == v1GitOffer {
		if hasMiner || key.Generation != 0 {
			return v1GitRef{}, errV1GitIdentity
		}
	} else {
		if !hasMiner || key.Generation == 0 {
			return v1GitRef{}, errV1GitIdentity
		}
		name += fmt.Sprintf("/%x/%d", key.Miner, key.Generation)
	}
	return v1GitRef{remote: remote, name: name, run: m.git}, nil
}

// The signed packet binds the exact compact stage body to a single V1 ref.
// Stage-specific producers and readers define and verify the body's schema.
func (m *mailbox) prepareV1Git(key v1AttemptKey, stage v1GitStage, canonicalBody []byte) ([]byte, error) {
	ref, err := m.v1GitRef(key, stage)
	if err != nil {
		return nil, err
	}
	return ref.sign(canonicalBody, m.private)
}

func (ref v1GitRef) sign(body []byte, key ed25519.PrivateKey) ([]byte, error) {
	var compact bytes.Buffer
	if len(key) != ed25519.PrivateKeySize || len(body) > maxEvidenceBytes ||
		json.Compact(&compact, body) != nil || !bytes.Equal(body, compact.Bytes()) {
		return nil, errV1GitPacket
	}
	packet := envelope{
		Ref:       ref.name,
		Key:       key.Public().(ed25519.PublicKey),
		Body:      body,
		Signature: ed25519.Sign(key, ref.message(body)),
	}
	return marshalV1GitPacket(packet)
}

func marshalV1GitPacket(packet envelope) ([]byte, error) {
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(packet); err != nil || data.Len()-1 > maxEvidenceBytes {
		return nil, errV1GitPacket
	}
	return bytes.TrimSuffix(data.Bytes(), []byte("\n")), nil
}

func (ref v1GitRef) message(body []byte) []byte {
	return append([]byte("dispat/mining/git/v1\x00"+ref.name+"\x00"), body...)
}

func (ref v1GitRef) verify(data []byte, expectedSigner string) ([]byte, error) {
	var packet envelope
	if len(data) > maxEvidenceBytes || json.Unmarshal(data, &packet) != nil ||
		packet.Ref != ref.name || len(packet.Key) != ed25519.PublicKeySize ||
		base64.RawURLEncoding.EncodeToString(packet.Key) != expectedSigner ||
		!ed25519.Verify(packet.Key, ref.message(packet.Body), packet.Signature) {
		return nil, errV1GitPacket
	}
	canonical, err := marshalV1GitPacket(packet)
	if err != nil || !bytes.Equal(canonical, data) {
		return nil, errV1GitPacket
	}
	return packet.Body, nil
}

func (m *mailbox) publishV1Git(ctx context.Context, key v1AttemptKey, stage v1GitStage, packet []byte) error {
	ref, err := m.v1GitRef(key, stage)
	if err != nil {
		return err
	}
	if len(m.private) != ed25519.PrivateKeySize {
		return errV1GitPacket
	}
	signer := base64.RawURLEncoding.EncodeToString(m.private.Public().(ed25519.PublicKey))
	if _, err := ref.verify(packet, signer); err != nil {
		return err
	}
	return ref.publish(ctx, packet)
}

func (m *mailbox) readV1Git(ctx context.Context, key v1AttemptKey, stage v1GitStage, expectedSigner string) (packet, body []byte, err error) {
	ref, err := m.v1GitRef(key, stage)
	if err != nil {
		return nil, nil, err
	}
	packet, err = ref.read(ctx)
	if err != nil {
		return nil, nil, err
	}
	body, err = ref.verify(packet, expectedSigner)
	if err != nil {
		return nil, nil, err
	}
	return packet, body, nil
}

func (ref v1GitRef) read(ctx context.Context) ([]byte, error) {
	full := branchRoot + ref.name
	raw, err := ref.run(ctx, nil, "ls-remote", "--heads", ref.remote, full)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, errV1GitMissing
	}
	id, name, ok := strings.Cut(raw, "\t")
	if !ok || name != full || !objectID.MatchString(id) {
		return nil, errV1GitConflict
	}
	if _, err := ref.run(ctx, nil, "fetch", "--no-tags", "--depth=1", ref.remote, full); err != nil {
		return nil, err
	}
	fetched, err := ref.run(ctx, nil, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil || fetched != id {
		return nil, errors.Join(errV1GitConflict, err)
	}
	object := id + ":" + evidenceFile
	sizeText, err := ref.run(ctx, nil, "cat-file", "-s", object)
	if err != nil {
		return nil, err
	}
	size, err := strconv.Atoi(sizeText)
	if err != nil || size <= 0 || size > maxEvidenceBytes {
		return nil, errV1GitPacket
	}
	data, err := ref.run(ctx, nil, "show", object)
	if err != nil {
		return nil, err
	}
	// The mailbox command trims text output. Check the stored length so a
	// ref with added whitespace cannot impersonate the persisted packet.
	if size != len(data) {
		return nil, errV1GitPacket
	}
	return []byte(data), nil
}

func (ref v1GitRef) publish(ctx context.Context, packet []byte) error {
	// Retry from the signed packet persisted before the first write. The
	// same bytes can inhabit different root commits created in a race.
	if observed, err := ref.read(ctx); !errors.Is(err, errV1GitMissing) {
		if err != nil {
			return err
		}
		if !bytes.Equal(observed, packet) {
			return errV1GitConflict
		}
		return nil
	}

	blob, err := ref.run(ctx, packet, "hash-object", "-w", "--stdin")
	if err != nil {
		return err
	}
	tree, err := ref.run(ctx, []byte("100644 blob "+blob+"\t"+evidenceFile+"\n"), "mktree")
	if err != nil {
		return err
	}
	id, err := ref.run(ctx, nil, "commit-tree", tree, "-m", "dispat signed Sonic V1 evidence")
	if err != nil {
		return err
	}
	full := branchRoot + ref.name
	_, pushErr := ref.run(ctx, nil, "push", "--no-follow-tags", "--force-with-lease="+full+":", ref.remote, id+":"+full)
	observed, err := ref.read(ctx)
	if err != nil {
		return errors.Join(pushErr, err)
	}
	if !bytes.Equal(observed, packet) {
		return errors.Join(pushErr, errV1GitConflict)
	}
	return nil
}
