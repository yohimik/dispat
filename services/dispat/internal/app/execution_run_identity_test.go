package app

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestAppPreparesOneDurableReturnIdentityBeforeListener(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	endpoint := "https://" + listener.Addr().String()
	require.NoError(t, listener.Close())
	a := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	a.startExecutionRun()
	require.NoError(t, a.prepareFirstRunIdentity(t.Context(), endpoint, ""))
	defer a.finishFirstRunIdentity(true)
	prepared, err := a.returnJournal.read()
	require.NoError(t, err)
	require.Equal(t, a.runID, prepared.Run)
	require.Equal(t, endpoint, prepared.Endpoint)
	channel, err := a.openRunReturnChannel(endpoint, "")
	require.NoError(t, err)
	require.Equal(t, prepared.CertPin, channel.certPin)
	require.NoError(t, channel.close())
	_, err = os.Stat(a.returnJournal.dir)
	require.NoError(t, err)
}

func TestAppPersistsReturnListenOverrideForSameGenerationRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	a := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	a.startExecutionRun()
	require.NoError(t, a.prepareFirstRunIdentity(t.Context(), "https://return.example:43881", "127.0.0.1:43881"))
	identity, err := a.returnJournal.read()
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:43881", identity.Listen)
	identity.Listen = "other-host"
	require.ErrorContains(t, a.returnJournal.write(identity), "malformed first-node return listen address")
	require.NoError(t, a.finishFirstRunIdentity(true))
}

func TestExpiredRetainedReturnIdentityCanBeCleanedButCannotListen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	const endpoint = "https://127.0.0.1:43881"
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	settings := &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}
	a := newTestApp(root, settings, zerolog.Nop())
	a.startExecutionRun()
	certificate, _, err := newRunReturnCertificate(endpoint)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(certificate.Certificate[0])
	require.NoError(t, err)
	expired := *parsed
	expired.NotBefore = time.Now().Add(-72 * time.Hour)
	expired.NotAfter = time.Now().Add(-48 * time.Hour)
	der, err := x509.CreateCertificate(rand.Reader, &expired, &expired,
		parsed.PublicKey, certificate.PrivateKey)
	require.NoError(t, err)
	certificate = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: certificate.PrivateKey}
	leaf, key, err := encodeFirstRunCertificate(certificate)
	require.NoError(t, err)
	gitDir, err := a.git.GitDir(t.Context())
	require.NoError(t, err)
	journal, err := openFirstRunJournal(gitDir, a.runID)
	require.NoError(t, err)
	sum := sha256.Sum256(der)
	require.NoError(t, journal.write(firstRunIdentity{Run: a.runID, Endpoint: endpoint,
		Listen: "127.0.0.1:43881", CertPin: hex.EncodeToString(sum[:]),
		CertificatePEM: leaf, PrivateKeyPEM: key}))
	a.returnJournal = journal
	_, err = a.openRunReturnChannel(endpoint, "")
	require.ErrorContains(t, err, "outside its validity period")
	require.NoError(t, journal.close())
	a.returnJournal = nil
	restarted := newTestApp(root, settings, zerolog.Nop())
	require.NoError(t, restarted.reconcilePriorFirstRun(t.Context()),
		"read-only cleanup must not require a live-valid certificate")
}

func TestFirstNodeCanReopenExactActiveIdentityWithoutRotatingTLS(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	a := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	a.startExecutionRun()
	require.NoError(t, a.prepareFirstRunIdentity(t.Context(), "https://127.0.0.1:43881", ""))
	original, err := a.returnJournal.read()
	require.NoError(t, err)
	require.NoError(t, a.returnJournal.close())
	a.returnJournal = nil
	recovered, identity, err := reopenActiveFirstRunIdentity(t.Context(), a.git)
	require.NoError(t, err)
	require.NotNil(t, recovered)
	require.Equal(t, original.Run, identity.Run)
	require.Equal(t, original.CertPin, identity.CertPin)
	require.Equal(t, original.PrivateKeyPEM, identity.PrivateKeyPEM)
	require.NoError(t, recovered.markCompleted())
	require.NoError(t, recovered.close())
}

func TestFirstNodeRetainsActiveIdentityWhileItsPhysicalTaskLeaseIsHeld(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	a := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	a.startExecutionRun()
	require.NoError(t, a.prepareFirstRunIdentity(t.Context(), "https://127.0.0.1:43881", ""))
	slotRoot := filepath.Join(t.TempDir(), "private-slots")
	require.NoError(t, os.Mkdir(slotRoot, 0o700))
	slots, err := execution.OpenNodeSlotAuthority(t.Context(), slotRoot, a.sender.Node, 1)
	require.NoError(t, err)
	a.localNodeSlots = slots
	_, ok, err := slots.TryReserve(t.Context(), execution.NodeSlotIntent{
		Run: a.runID, Task: "core:test", Attempt: 1, Weight: 1,
	})
	require.NoError(t, err)
	require.True(t, ok)
	require.ErrorContains(t, a.finishFirstRunIdentity(true), "retains task core:test capacity")
	reopened, _, err := reopenActiveFirstRunIdentity(t.Context(), a.git)
	require.NoError(t, err)
	require.NotNil(t, reopened)
	require.NoError(t, reopened.close())
}

// An identity made durable on its own goroutine is there, written, once it is
// awaited: what reads the journal after await reads the same identity.
func TestAnIdentityMadeAheadIsDurableOnceAwaited(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	endpoint := "https://127.0.0.1:43881"
	a := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	a.startExecutionRun()
	require.NoError(t, a.prepareFirstRunIdentityAhead(t.Context(), endpoint, "").await())
	defer a.finishFirstRunIdentity(true)
	prepared, err := a.returnJournal.read()
	require.NoError(t, err)
	require.Equal(t, a.runID, prepared.Run)
	require.Equal(t, endpoint, prepared.Endpoint)
}

// An identity refused on its own goroutine is answered by await, so the run
// still refuses before anything reads the journal or leaves this machine.
func TestAnIdentityRefusedAheadIsAnsweredByAwait(t *testing.T) {
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	a := newTestApp(root, &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}, zerolog.Nop())
	a.startExecutionRun()
	err := a.prepareFirstRunIdentityAhead(t.Context(), "", "").await()
	require.ErrorContains(t, err, firstRunInvalidReturnIdentityErrorText)
	require.Nil(t, a.returnJournal)
}

// A run with no worker links prepares no identity and waits for none.
func TestARunWithoutWorkerLinksAwaitsNoIdentity(t *testing.T) {
	require.NoError(t, preparedFirstRunIdentity().await())
}

// TestARefusedIdentityStopsTheRunBeforeAnythingLeavesTheMachine: the identity
// is made durable beside planning, and its refusal is awaited before the
// window is pinned, the return listener binds or a task is offered or run.
// The run reports the refusal once and runs nothing.
func TestARefusedIdentityStopsTheRunBeforeAnythingLeavesTheMachine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	mailbox := t.TempDir()
	fixtureGit(t, mailbox, "init", "-q", "--bare")
	t.Setenv("APP_IDENTITY_TEST_SECRET", "a-secret-long-enough-for-the-test")
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages", "core"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(`{"spaces":{"libs":{"path":["packages"]}},`+
		`"scripts":{"mark":"touch ran"},"execution":{"secretEnv":"APP_IDENTITY_TEST_SECRET",`+
		`"choreographers":[{"name":"peer","endpoint":"file://`+mailbox+`"}]}}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "package.json"),
		[]byte(`{"name":"core","version":"0.0.0"}`), 0o644))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fix(core): first")
	loaded, err := config.Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	log := &aheadLog{}
	a := newTestApp(root, loaded, zerolog.New(log))

	err = a.RunScript(t.Context(), "mark", RunOptions{OnError: OnErrorContinue})
	require.Contains(t, log.String(), pinnedPlanningMaterializedMessage, "the run planned before the refusal")
	require.ErrorContains(t, err, firstRunInvalidReturnIdentityErrorText)
	require.Equal(t, 1, strings.Count(log.String(), "cannot dispatch this sweep"),
		"the refusal is reported once, by the await:\n%s", log.String())
	require.NoFileExists(t, filepath.Join(root, "packages", "core", "ran"), "no task ran")
	require.Empty(t, recordGit(t, mailbox, "for-each-ref"), "nothing was offered")
}
