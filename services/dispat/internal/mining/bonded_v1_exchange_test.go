//go:build !tinygo

package mining

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

var errV1TestLostResponse = errors.New("test lost response after accepted send")

type v1ExchangeChainFixture struct {
	request                                      v1ClaimRequest
	ready                                        v1Ready
	claimTx, activationTx                        [32]byte
	claimSends, activationSends, proposalSigns   int
	loseClaim, loseActivation, reportPendingHash bool
	replace, claimClosed                         bool
	paymentProof                                 v1Payment
	payments                                     map[v1AttemptKey]v1Payment
	headTime                                     uint64
}

func (c *v1ExchangeChainFixture) admission(context.Context, v1AttemptKey) (v1Admission, error) {
	return v1Admission{
		Head:       v1Checkpoint{Number: 8, Hash: [32]byte{8}, Time: 100},
		Generation: c.request.Key.Generation, OriginalAvailable: !c.replace, ReplacementAvailable: c.replace,
		LiveReservation: c.claimClosed,
	}, nil
}

func (c *v1ExchangeChainFixture) signProposal(_ v1JobRef, digest [32]byte) ([]byte, error) {
	c.proposalSigns++
	return digest[:], nil
}

func (c *v1ExchangeChainFixture) isValidProposal(_ v1JobRef, _ [20]byte, digest [32]byte, signature []byte) bool {
	return bytes.Equal(digest[:], signature)
}

func (c *v1ExchangeChainFixture) claim(ctx context.Context, request v1ClaimRequest) (v1Claim, error) {
	if c.claimTx == ([32]byte{}) {
		if request.Replacement != c.replace {
			return v1Claim{}, errV1Unavailable
		}
		c.claimSends++
		c.claimTx = [32]byte{7}
		request.Tx = c.claimTx
		c.request = request
	}
	if c.loseClaim {
		c.loseClaim = false
		return v1Claim{}, errV1TestLostResponse
	}
	request.Tx = c.claimTx
	return c.verifyClaim(ctx, request)
}

func (c *v1ExchangeChainFixture) verifyClaim(_ context.Context, request v1ClaimRequest) (v1Claim, error) {
	if c.claimTx == ([32]byte{}) || request != c.request {
		return v1Claim{}, errV1ExchangeMismatch
	}
	return v1Claim{Request: request, Inclusion: v1Inclusion{Number: 8, Block: [32]byte{8}, Tx: c.claimTx}, Deadline: 200}, nil
}

func (c *v1ExchangeChainFixture) signReadiness(_ context.Context, request v1Ready) ([]byte, error) {
	if request.Claim != c.request || request.Inputs == ([32]byte{}) || request.Approval == ([32]byte{}) {
		return nil, errV1ExchangeMismatch
	}
	hash, err := v1Hash("local readiness fixture", request)
	return hash[:], err
}

func (c *v1ExchangeChainFixture) activate(ctx context.Context, request v1Ready, known [32]byte) (v1Activation, error) {
	if known != ([32]byte{}) && known != c.activationTx {
		return v1Activation{}, errV1ExchangeMismatch
	}
	material := request
	material.Signature = nil
	signature, err := c.signReadiness(ctx, material)
	if err != nil || !bytes.Equal(signature, request.Signature) {
		return v1Activation{}, errV1ExchangeMismatch
	}
	if c.activationTx == ([32]byte{}) {
		c.activationSends++
		c.activationTx = [32]byte{9}
		c.ready = request
	}
	if c.loseActivation {
		c.loseActivation = false
		if c.reportPendingHash {
			return v1Activation{Inclusion: v1Inclusion{Tx: c.activationTx}}, errV1TestLostResponse
		}
		return v1Activation{}, errV1TestLostResponse
	}
	return c.verifyActivation(ctx, request, c.activationTx)
}

func (c *v1ExchangeChainFixture) verifyActivation(_ context.Context, request v1Ready, tx [32]byte) (v1Activation, error) {
	if c.activationTx == ([32]byte{}) || tx != c.activationTx || !bytes.Equal(request.Signature, c.ready.Signature) {
		return v1Activation{}, errV1ExchangeMismatch
	}
	return v1Activation{
		Head:      v1Checkpoint{Number: 10, Hash: [32]byte{10}, Time: c.headTime},
		Inclusion: v1Inclusion{Number: 9, Block: [32]byte{9}, Tx: tx},
		Deadline:  136, ActivationSeconds: 10, TimeoutSeconds: 20, CommitmentSeconds: 5, ExecutionSeconds: 36, HasReserve: true,
	}, nil
}

func (c *v1ExchangeChainFixture) payment(_ context.Context, key v1AttemptKey) (v1Payment, error) {
	if proof, ok := c.payments[key]; ok {
		return proof, nil
	}
	return c.paymentProof, nil
}

type v1ExchangeFixture struct {
	coordinator v1Exchange
	miner       v1Exchange
	chain       *v1ExchangeChainFixture
	spec        v1ExchangeSpec
}

func v1TestSigner(mark byte) (ed25519.PrivateKey, string) {
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{mark}, ed25519.SeedSize))
	return key, base64.RawURLEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}

func newV1ExchangeFixture(t *testing.T, sharedRemote bool) v1ExchangeFixture {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "no-config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	source := filepath.Join(t.TempDir(), "source.git")
	artifacts := source
	if !sharedRemote {
		artifacts = filepath.Join(t.TempDir(), "artifacts.git")
	}
	clientKey, clientSigner := v1TestSigner(31)
	minerKey, minerSigner := v1TestSigner(32)
	clientBox := &mailbox{dir: t.TempDir(), source: source, artifacts: artifacts, private: clientKey}
	minerBox := &mailbox{dir: t.TempDir(), source: source, artifacts: artifacts, private: minerKey}
	for _, box := range []*mailbox{clientBox, minerBox} {
		_, err := box.git(t.Context(), nil, "init", "--quiet")
		require.NoError(t, err)
	}
	_, err := clientBox.git(t.Context(), nil, "init", "--bare", "--quiet", source)
	require.NoError(t, err)
	if !sharedRemote {
		_, err = clientBox.git(t.Context(), nil, "init", "--bare", "--quiet", artifacts)
		require.NoError(t, err)
	}
	chain := &v1ExchangeChainFixture{headTime: 102, paymentProof: v1Payment{Head: v1Checkpoint{Hash: [32]byte{10}}}}
	clientRoot := v1PrivateTestRoot(t)
	c := v1Exchange{journal: v1Journal{root: clientRoot, scheduler: clock.System{}}, chain: chain, wire: clientBox,
		storeResult: func(_ context.Context, key v1OfferKey, result outcome) error {
			return v1Write(v1TestStoredResultPath(clientRoot, key), result)
		},
	}
	miner := v1Exchange{journal: v1Journal{root: v1PrivateTestRoot(t), scheduler: clock.System{}}, chain: chain, wire: minerBox}
	job := v1JobRef{ChainID: 146, Version: 1, Genesis: [32]byte{1}, Marketplace: [20]byte{2}, JobID: [32]byte{3}}
	offer, err := c.openOffer(t.Context(), job, newV1OfferedWork(job))
	require.NoError(t, err)
	spec := v1ExchangeSpec{
		Offer: offer, Attempt: v1AttemptKey{Offer: offer.Key, Miner: [20]byte{4}, Generation: 1},
		Terms: [32]byte{5}, Inputs: [32]byte{6}, ProjectKey: clientSigner, MinerKey: minerSigner,
	}
	return v1ExchangeFixture{coordinator: c, miner: miner, chain: chain, spec: spec}
}

func (fixture v1ExchangeFixture) inputs(context.Context, Work) ([32]byte, error) {
	return fixture.spec.Inputs, nil
}

func (fixture v1ExchangeFixture) approve(t *testing.T) {
	t.Helper()
	require.NoError(t, fixture.miner.propose(t.Context(), fixture.spec, fixture.inputs))
	require.NoError(t, fixture.coordinator.approve(t.Context(), fixture.spec))
	require.NoError(t, fixture.miner.acknowledge(t.Context(), fixture.spec, fixture.inputs))
	require.NoError(t, fixture.coordinator.authorize(t.Context(), fixture.spec))
}

func v1TestOutput() outcome {
	return outcome{Success: true, Artifacts: artifactList{{Path: "out/result", Data: []byte("V1 result")}}}
}

func newV1OfferedWork(job v1JobRef) Work {
	return Work{ID: "private-v1-offer", JobID: "0x" + hex.EncodeToString(job.JobID[:]), Source: "source", Image: "image", Outputs: []string{"out"},
		Terms: Offer{IsBonded: true, TimeoutSeconds: 20}}
}

func (fixture v1ExchangeFixture) pay(t *testing.T) {
	t.Helper()
	digest, err := v1TestOutput().digest(fixture.spec.Offer.Work)
	require.NoError(t, err)
	fixture.chain.paymentProof = v1Payment{Head: v1Checkpoint{Hash: [32]byte{12}}, Generation: fixture.spec.Attempt.Generation,
		Terminal: true, Paid: true, Digest: digest}
}

func TestBondedV1ExchangeResumesThroughEncryptedDelivery(t *testing.T) {
	t.Run("multiple-paid-miners", testV1OtherPaidMiners)
	t.Run("terminal-delivery-faults", testV1TerminalDeliveryFaults)
	t.Run("unpaid-terminal-keeps-key-until-expiry", testV1UnpaidTerminalKeepsKeyUntilExpiry)
	for _, shared := range []bool{false, true} {
		name := "split-repositories"
		if shared {
			name = "shared-repository-replacement"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newV1ExchangeFixture(t, shared)
			useV1SonicBridge(t, &fixture)
			fixture.chain.replace = shared
			fixture.chain.loseClaim = true
			err := fixture.miner.propose(t.Context(), fixture.spec, fixture.inputs)
			require.ErrorIs(t, err, errV1TestLostResponse)
			fixture.approve(t)
			require.Equal(t, 1, fixture.chain.claimSends)
			require.Equal(t, 1, fixture.chain.proposalSigns)
			fixture.chain.loseActivation = true
			fixture.chain.reportPendingHash = shared
			runs := 0
			run := func(context.Context, Work) (outcome, error) {
				runs++
				return v1TestOutput(), nil
			}
			err = fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run)
			require.ErrorIs(t, err, errV1TestLostResponse)
			require.Zero(t, runs)
			restartedMiner := fixture.miner
			require.NoError(t, restartedMiner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run))
			require.NoError(t, restartedMiner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run))
			require.Equal(t, 1, runs)
			require.Equal(t, 1, fixture.chain.activationSends)
			require.ErrorIs(t, restartedMiner.deliver(t.Context(), fixture.spec), errV1DeliveryPending)
			_, _, err = restartedMiner.wire.readV1Git(t.Context(), fixture.spec.Attempt, v1GitResult, fixture.spec.MinerKey)
			require.ErrorIs(t, err, errV1GitMissing)

			restartedCoordinator := fixture.coordinator
			offer := fixture.spec.Offer
			reopened, err := restartedCoordinator.openOffer(t.Context(), offer.Key.Job, newV1OfferedWork(offer.Key.Job))
			require.NoError(t, err)
			require.Equal(t, offer, reopened)
			_, err = restartedCoordinator.receive(t.Context(), fixture.spec)
			require.ErrorIs(t, err, errV1DeliveryPending)
			fixture.pay(t)
			require.NoError(t, restartedMiner.deliver(t.Context(), fixture.spec))
			result, err := restartedCoordinator.receive(t.Context(), fixture.spec)
			require.NoError(t, err)
			require.Equal(t, v1TestOutput().Artifacts, result.Artifacts)
			_, err = restartedCoordinator.openOffer(t.Context(), offer.Key.Job, newV1OfferedWork(offer.Key.Job))
			require.ErrorIs(t, err, errV1ResultKey)
		})
	}
}

func TestBondedV1ExchangeDoesNotRestartUncertainCommand(t *testing.T) {
	t.Run("canonical-reorg-stops-command", testV1CommandReorg)
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	runs := 0
	run := func(context.Context, Work) (outcome, error) {
		runs++
		return outcome{}, errV1TestLostResponse
	}
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1TestLostResponse)
	restarted := fixture.miner
	require.ErrorIs(t, restarted.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1CommandUncertain)
	require.Equal(t, 1, runs)
	require.Equal(t, 1, fixture.chain.activationSends)
}

func TestBondedV1ExchangeRejectsCrossQualifiedRecords(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	fixture.chain.claimClosed = true
	for name, mutate := range map[string]func(*v1ExchangeSpec){
		"other-miner":       func(spec *v1ExchangeSpec) { spec.Attempt.Miner[0]++ },
		"other-generation":  func(spec *v1ExchangeSpec) { spec.Attempt.Generation++ },
		"different-terms":   func(spec *v1ExchangeSpec) { spec.Terms[0]++ },
		"different-inputs":  func(spec *v1ExchangeSpec) { spec.Inputs[0]++ },
		"different-project": func(spec *v1ExchangeSpec) { spec.ProjectKey = spec.MinerKey },
	} {
		t.Run(name, func(t *testing.T) {
			spec := fixture.spec
			mutate(&spec)
			require.Error(t, fixture.miner.propose(t.Context(), spec, fixture.inputs))
		})
	}
	next := fixture.spec
	next.Attempt.Generation++
	require.ErrorIs(t, fixture.miner.propose(t.Context(), next, fixture.inputs), errV1Unavailable)
	require.Equal(t, 1, fixture.chain.proposalSigns)
	require.Equal(t, 1, fixture.chain.claimSends)
}

func TestBondedV1ExchangeHasNoCommandWithoutExactReadiness(t *testing.T) {
	t.Run("moved-evidence", testV1ExchangeMovedEvidence)
	t.Run("write-faults", testV1ExchangeWriteFaults)
	t.Run("canonical-faults", testV1ExchangeCanonicalFaults)
	fixture := newV1ExchangeFixture(t, true)
	runs := 0
	run := func(context.Context, Work) (outcome, error) { runs++; return v1TestOutput(), nil }
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1GitMissing)
	fixture.approve(t)
	bad := func(context.Context, Work) ([32]byte, error) { return [32]byte{0xff}, nil }
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, bad, run), errV1Inputs)
	require.Zero(t, fixture.chain.activationSends)
	short, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	require.ErrorIs(t, fixture.miner.activateAndRun(short, fixture.spec, fixture.inputs, run), errV1ExecutionWindow)
	fixture.chain.headTime = 111
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1ExecutionWindow)
	require.Zero(t, runs)
	fixture.chain.headTime = 110
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run))
	require.Equal(t, 1, runs)
}

func testV1OtherPaidMiners(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	run := func(context.Context, Work) (outcome, error) { return v1TestOutput(), nil }
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run))
	fixture.pay(t)
	require.NoError(t, fixture.miner.deliver(t.Context(), fixture.spec))

	missing := fixture.spec
	missing.Attempt.Miner[0]++
	silent := missing
	silent.Attempt.Miner[0]++
	stale := missing
	stale.Attempt.Generation++
	unpaid := fixture.chain.paymentProof
	unpaid.Paid = false
	unpaid.Digest = [32]byte{}
	fixture.chain.payments = map[v1AttemptKey]v1Payment{silent.Attempt: unpaid}
	mixed := fixture.spec
	mixed.Offer.Work.ID = "different-offer"
	_, err := fixture.coordinator.receive(t.Context(), mixed, fixture.spec)
	require.ErrorIs(t, err, errV1ExchangeMismatch)

	// The missing signer has a valid approved stage but no delivered ciphertext. The next authenticated
	// paid signer must be tried immediately, without awaiting the first signer until the delivery deadline.
	claimed := fixture.chain.request
	claimed.Key = missing.Attempt
	approval := v1Approval{Claim: v1Claim{
		Request:   claimed,
		Inclusion: v1Inclusion{Tx: claimed.Tx, Block: [32]byte{8}},
		Deadline:  200,
	}, Inputs: missing.Inputs}
	packet, err := fixture.coordinator.savePacket(missing.Attempt, v1GitApproval, approval, v1Packet{})
	require.NoError(t, err)
	require.NoError(t, fixture.coordinator.wire.publishV1Git(t.Context(), missing.Attempt, v1GitApproval, packet.Data))
	result, err := fixture.coordinator.receive(t.Context(), stale, silent, missing, fixture.spec)
	require.NoError(t, err)
	require.Equal(t, v1TestOutput().Artifacts, result.Artifacts)
	_, err = fixture.coordinator.receive(t.Context(), fixture.spec)
	require.ErrorIs(t, err, errV1ResultKey)
}

type v1FaultWire struct {
	v1Wire
	stage        v1GitStage
	readFault    func([]byte, []byte, error) ([]byte, []byte, error)
	publishFault error
	prepareFault error
}

func (wire v1FaultWire) readV1Git(ctx context.Context, key v1AttemptKey, stage v1GitStage, signer string) ([]byte, []byte, error) {
	packet, body, err := wire.v1Wire.readV1Git(ctx, key, stage, signer)
	if stage == wire.stage && wire.readFault != nil {
		return wire.readFault(packet, body, err)
	}
	return packet, body, err
}

func (wire v1FaultWire) publishV1Git(ctx context.Context, key v1AttemptKey, stage v1GitStage, packet []byte) error {
	if stage == wire.stage && wire.publishFault != nil {
		return wire.publishFault
	}
	return wire.v1Wire.publishV1Git(ctx, key, stage, packet)
}

func (wire v1FaultWire) prepareV1Git(key v1AttemptKey, stage v1GitStage, body []byte) ([]byte, error) {
	if stage == wire.stage && wire.prepareFault != nil {
		return nil, wire.prepareFault
	}
	return wire.v1Wire.prepareV1Git(key, stage, body)
}

func v1ChangedBody[T any](t *testing.T, edit func(*T)) func([]byte, []byte, error) ([]byte, []byte, error) {
	t.Helper()
	return func(packet, raw []byte, err error) ([]byte, []byte, error) {
		if err != nil {
			return nil, nil, err
		}
		var value T
		require.NoError(t, json.Unmarshal(raw, &value))
		edit(&value)
		raw, err = json.Marshal(value)
		return packet, raw, err
	}
}

func testV1ExchangeMovedEvidence(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	run := func(context.Context, Work) (outcome, error) {
		t.Error("command ran with invalid evidence")
		return outcome{}, nil
	}
	for _, row := range []struct {
		name      string
		stage     v1GitStage
		readFault func([]byte, []byte, error) ([]byte, []byte, error)
		invoke    func(v1Exchange) error
	}{
		{"offer-envelope", v1GitOffer, func(_, raw []byte, err error) ([]byte, []byte, error) { return nil, raw, err },
			func(e v1Exchange) error { return e.propose(t.Context(), fixture.spec, fixture.inputs) }},
		{"offer-recipient", v1GitOffer, v1ChangedBody(t, func(offer *v1Offer) { offer.Work.Recipient[0]++ }),
			func(e v1Exchange) error { return e.propose(t.Context(), fixture.spec, fixture.inputs) }},
		{"proposal-nonce", v1GitProposal, v1ChangedBody(t, func(proposal *v1Proposal) { proposal.Body.Nonce = [32]byte{} }),
			func(e v1Exchange) error { return e.approve(t.Context(), fixture.spec) }},
		{"claim-receipt", v1GitClaim, v1ChangedBody(t, func(claim *v1Claim) { claim.Inclusion.Block[0]++ }),
			func(e v1Exchange) error { return e.approve(t.Context(), fixture.spec) }},
		{"claim-transaction", v1GitClaim, v1ChangedBody(t, func(claim *v1Claim) { claim.Request.Tx[0]++ }),
			func(e v1Exchange) error { return e.approve(t.Context(), fixture.spec) }},
		{"approval-generation", v1GitApproval, v1ChangedBody(t, func(approval *v1Approval) { approval.Claim.Request.Key.Generation++ }),
			func(e v1Exchange) error { return e.acknowledge(t.Context(), fixture.spec, fixture.inputs) }},
		{"approval-altered-claim", v1GitApproval, v1ChangedBody(t, func(approval *v1Approval) { approval.Claim.Inclusion.LogIndex++ }),
			func(e v1Exchange) error { return e.acknowledge(t.Context(), fixture.spec, fixture.inputs) }},
		{"approval-deadline", v1GitApproval, v1ChangedBody(t, func(approval *v1Approval) { approval.Claim.Deadline++ }),
			func(e v1Exchange) error { return e.authorize(t.Context(), fixture.spec) }},
		{"acknowledgement", v1GitAck, v1ChangedBody(t, func(ack *v1Ack) { ack.Approval[0]++ }),
			func(e v1Exchange) error { return e.authorize(t.Context(), fixture.spec) }},
		{"readiness-expiry", v1GitReadiness, v1ChangedBody(t, func(ready *v1Ready) { ready.Expires-- }),
			func(e v1Exchange) error { return e.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run) }},
		{"readiness-noncanonical", v1GitReadiness, func(packet, raw []byte, err error) ([]byte, []byte, error) { return packet, append(raw, ' '), err },
			func(e v1Exchange) error { return e.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run) }},
	} {
		t.Run(row.name, func(t *testing.T) {
			e := fixture.miner
			e.wire = v1FaultWire{v1Wire: e.wire, stage: row.stage, readFault: row.readFault}
			require.ErrorIs(t, row.invoke(e), errV1ExchangeMismatch)
		})
	}
	require.Zero(t, fixture.chain.activationSends)
}

func testV1ExchangeWriteFaults(t *testing.T) {
	fixture := newV1ExchangeFixture(t, false)
	e := fixture.miner
	e.wire = v1FaultWire{v1Wire: e.wire, stage: v1GitProposal, prepareFault: errV1TestLostResponse}
	require.ErrorIs(t, e.propose(t.Context(), fixture.spec, fixture.inputs), errV1TestLostResponse)
	require.Zero(t, fixture.chain.claimSends)
	e.wire = v1FaultWire{v1Wire: fixture.miner.wire, stage: v1GitProposal, publishFault: errV1TestLostResponse}
	require.ErrorIs(t, e.propose(t.Context(), fixture.spec, fixture.inputs), errV1TestLostResponse)
	require.Zero(t, fixture.chain.claimSends)
	require.NoError(t, fixture.miner.propose(t.Context(), fixture.spec, fixture.inputs))
	require.Equal(t, 2, fixture.chain.proposalSigns)
	require.Equal(t, 1, fixture.chain.claimSends)

	e = fixture.coordinator
	e.wire = v1FaultWire{v1Wire: e.wire, stage: v1GitApproval, publishFault: errV1TestLostResponse}
	require.ErrorIs(t, e.approve(t.Context(), fixture.spec), errV1TestLostResponse)
	require.ErrorIs(t, fixture.miner.acknowledge(t.Context(), fixture.spec, fixture.inputs), errV1GitMissing)
	require.NoError(t, fixture.coordinator.approve(t.Context(), fixture.spec))
	require.ErrorIs(t, fixture.miner.acknowledge(t.Context(), fixture.spec, nil), errV1Inputs)
	require.ErrorIs(t, fixture.coordinator.authorize(t.Context(), fixture.spec), errV1GitMissing)
	require.NoError(t, fixture.miner.acknowledge(t.Context(), fixture.spec, fixture.inputs))
	require.NoError(t, fixture.coordinator.authorize(t.Context(), fixture.spec))
	require.NoError(t, fixture.coordinator.authorize(t.Context(), fixture.spec))
}

type v1FaultChain struct {
	v1Chain
	failAdmission, failSign, failClaim, failVerifyClaim, failSignReady, failPayment bool
	activationProof                                                                 *v1Activation
	failVerification                                                                *atomic.Bool
}

func (c v1FaultChain) admission(ctx context.Context, key v1AttemptKey) (v1Admission, error) {
	if c.failAdmission {
		return v1Admission{}, errV1TestLostResponse
	}
	return c.v1Chain.admission(ctx, key)
}

func (c v1FaultChain) signProposal(job v1JobRef, digest [32]byte) ([]byte, error) {
	if c.failSign {
		return nil, errV1TestLostResponse
	}
	return c.v1Chain.signProposal(job, digest)
}

func (c v1FaultChain) claim(ctx context.Context, request v1ClaimRequest) (v1Claim, error) {
	if c.failClaim {
		return v1Claim{}, nil
	}
	return c.v1Chain.claim(ctx, request)
}

func (c v1FaultChain) verifyClaim(ctx context.Context, request v1ClaimRequest) (v1Claim, error) {
	if c.failVerifyClaim {
		return v1Claim{}, errV1TestLostResponse
	}
	return c.v1Chain.verifyClaim(ctx, request)
}

func (c v1FaultChain) signReadiness(ctx context.Context, request v1Ready) ([]byte, error) {
	if c.failSignReady {
		return nil, errV1TestLostResponse
	}
	return c.v1Chain.signReadiness(ctx, request)
}

func (c v1FaultChain) verifyActivation(ctx context.Context, request v1Ready, tx [32]byte) (v1Activation, error) {
	if c.failVerification != nil && c.failVerification.Load() {
		return v1Activation{}, errV1TestLostResponse
	}
	if c.activationProof != nil {
		return *c.activationProof, nil
	}
	return c.v1Chain.verifyActivation(ctx, request, tx)
}

func (c v1FaultChain) payment(ctx context.Context, key v1AttemptKey) (v1Payment, error) {
	if c.failPayment {
		return v1Payment{}, errV1TestLostResponse
	}
	return c.v1Chain.payment(ctx, key)
}

func testV1ExchangeCanonicalFaults(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	e := fixture.miner
	e.chain = v1FaultChain{v1Chain: fixture.chain, failAdmission: true}
	require.ErrorIs(t, e.propose(t.Context(), fixture.spec, fixture.inputs), errV1TestLostResponse)
	e.chain = v1FaultChain{v1Chain: fixture.chain, failSign: true}
	require.ErrorIs(t, e.propose(t.Context(), fixture.spec, fixture.inputs), errV1TestLostResponse)
	e.chain = v1FaultChain{v1Chain: fixture.chain, failClaim: true}
	require.ErrorIs(t, e.propose(t.Context(), fixture.spec, fixture.inputs), errV1ExchangeMismatch)
	require.NoError(t, fixture.miner.propose(t.Context(), fixture.spec, fixture.inputs))
	e = fixture.coordinator
	e.chain = v1FaultChain{v1Chain: fixture.chain, failVerifyClaim: true}
	require.ErrorIs(t, e.approve(t.Context(), fixture.spec), errV1TestLostResponse)
	require.NoError(t, fixture.coordinator.approve(t.Context(), fixture.spec))
	require.NoError(t, fixture.miner.acknowledge(t.Context(), fixture.spec, fixture.inputs))
	e.chain = v1FaultChain{v1Chain: fixture.chain, failSignReady: true}
	require.ErrorIs(t, e.authorize(t.Context(), fixture.spec), errV1TestLostResponse)
	require.NoError(t, fixture.coordinator.authorize(t.Context(), fixture.spec))

	run := func(context.Context, Work) (outcome, error) {
		t.Error("command ran with invalid evidence")
		return outcome{}, nil
	}
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, nil), errV1Unavailable)
	e = fixture.miner
	e.chain = v1FaultChain{v1Chain: fixture.chain, activationProof: &v1Activation{}}
	require.ErrorIs(t, e.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1ExchangeMismatch)
	var unavailable atomic.Bool
	unavailable.Store(true)
	e.chain = v1FaultChain{v1Chain: fixture.chain, failVerification: &unavailable}
	require.ErrorIs(t, e.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1TestLostResponse)

	require.NoError(t, fixture.miner.withAttempt(t.Context(), fixture.spec, func(state *v1AttemptState, persist func() error) error {
		state.Proposal.Replacement = !state.Proposal.Replacement
		return persist()
	}))
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1ExchangeMismatch)
}

type v1RetryScheduler struct {
	clock.Schedulerx
	tick <-chan struct{}
}

func (s v1RetryScheduler) Sleep(ctx context.Context, duration time.Duration) error {
	if duration != pollInterval {
		return s.Schedulerx.Sleep(ctx, duration)
	}
	select {
	case <-s.tick:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func testV1CommandReorg(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	tick := make(chan struct{})
	fixture.miner.journal.scheduler = v1RetryScheduler{Schedulerx: clock.System{}, tick: tick}
	var unavailable atomic.Bool
	fixture.miner.chain = v1FaultChain{v1Chain: fixture.chain, failVerification: &unavailable}
	run := func(ctx context.Context, _ Work) (outcome, error) {
		unavailable.Store(true)
		close(tick)
		select {
		case <-ctx.Done():
			require.ErrorIs(t, context.Cause(ctx), errV1Unavailable)
			return outcome{}, ctx.Err()
		case <-time.After(2 * time.Second):
			t.Fatal("lost canonical assignment did not stop the command")
			return outcome{}, nil
		}
	}
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1Unavailable)
	require.ErrorIs(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run), errV1CommandUncertain)
}

func testV1TerminalDeliveryFaults(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	run := func(context.Context, Work) (outcome, error) { return v1TestOutput(), nil }
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run))
	e := fixture.coordinator
	e.chain = v1FaultChain{v1Chain: fixture.chain, failPayment: true}
	_, err := e.receive(t.Context(), fixture.spec)
	require.ErrorIs(t, err, errV1TestLostResponse)
	e = fixture.miner
	e.chain = v1FaultChain{v1Chain: fixture.chain, failPayment: true}
	require.ErrorIs(t, e.deliver(t.Context(), fixture.spec), errV1TestLostResponse)
	_, err = fixture.coordinator.receive(t.Context())
	require.ErrorIs(t, err, errV1ExchangeMismatch)

	fixture.pay(t)
	paid := fixture.chain.paymentProof
	fixture.chain.paymentProof.Digest = [32]byte{}
	require.ErrorIs(t, fixture.miner.deliver(t.Context(), fixture.spec), errV1ExchangeMismatch)
	fixture.chain.paymentProof = paid
	fixture.chain.paymentProof.Generation++
	require.ErrorIs(t, fixture.miner.deliver(t.Context(), fixture.spec), errV1ExchangeMismatch)
	fixture.chain.paymentProof = paid
	require.NoError(t, fixture.miner.deliver(t.Context(), fixture.spec))
	c := fixture.coordinator
	spec := fixture.spec
	_, approval, err := c.readApproval(t.Context(), spec)
	require.NoError(t, err)
	expected := v1PaidAttempt{Spec: spec, Payment: paid}
	_, err = c.journal.resultWindow(t.Context(), spec.Offer, true)
	require.NoError(t, err)
	secret, err := c.journal.loadDeliveryKey(t.Context(), spec.Offer)
	require.NoError(t, err)
	for _, test := range []struct {
		name string
		edit func(*outcome)
	}{
		{"wrong-approval", func(result *outcome) { result.Approval = "wrong" }},
		{"wrong-artifacts", func(result *outcome) { result.Artifacts[0].Data = []byte("other") }},
		{"unsafe-artifact", func(result *outcome) { result.Artifacts[0].Path = "../result" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := v1TestOutput()
			result.Offer = hex.EncodeToString(spec.Offer.Key.Offer[:])
			result.Approval = hex.EncodeToString(approval[:])
			test.edit(&result)
			ciphertext, err := result.seal(spec.Offer.Work.Recipient)
			require.NoError(t, err)
			e := c
			e.wire = v1FaultWire{v1Wire: c.wire, stage: v1GitResult, readFault: v1ChangedBody(t, func(body *[]byte) { *body = ciphertext })}
			_, err = e.receiveWithKey(t.Context(), expected, secret)
			require.Error(t, err)
		})
	}
	c.chain = v1FaultChain{v1Chain: fixture.chain, failPayment: true}
	_, err = c.receiveWithKey(t.Context(), expected, secret)
	require.ErrorIs(t, err, errV1ExchangeMismatch)
}

func testV1UnpaidTerminalKeepsKeyUntilExpiry(t *testing.T) {
	fixture := newV1ExchangeFixture(t, false)
	now := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now().UTC()}})
	fixture.coordinator.journal.scheduler = now
	fixture.chain.paymentProof.Terminal = true
	_, err := fixture.coordinator.receive(t.Context(), fixture.spec)
	require.ErrorIs(t, err, errV1Unavailable)
	offer := fixture.spec.Offer
	_, err = fixture.coordinator.journal.loadDeliveryKey(t.Context(), offer)
	require.NoError(t, err)
	now.Advance(graced(deliveryTimeout))
	_, err = fixture.coordinator.receive(t.Context(), fixture.spec)
	require.ErrorIs(t, err, errV1DeliveryExpired)
	_, err = fixture.coordinator.journal.prepareOffer(t.Context(), offer.Key.Job, offer.Work)
	require.ErrorIs(t, err, errV1DeliveryExpired)
}

func v1TestStoredResultPath(root string, key v1OfferKey) string {
	digest, _ := v1Hash("dispat/mining/test-result/v1", key)
	return filepath.Join(root, hex.EncodeToString(digest[:])+".result")
}
