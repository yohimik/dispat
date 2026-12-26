package app

import (
	"crypto/tls"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	runJournalErrorsEndpoint        = "https://127.0.0.1:43881"
	runJournalErrorsListen          = "127.0.0.1:43881"
	runJournalErrorsOtherEndpoint   = "https://127.0.0.2:43881"
	runJournalErrorsSHA1Length      = 40
	runJournalErrorsOversizeBytes   = firstRunJournalMaximumIdentityBytes + 1
	runJournalErrorsReadOnlyDirMode = 0o500
	runJournalErrorsUnreadableMode  = 0o000
	runJournalErrorsSharedMode      = 0o644
	runJournalErrorsSharedDirMode   = 0o755
	runJournalErrorsTag             = "core@1.0.0"
)

// runJournalErrorsSkipUnlessPosixUser skips where the journal cannot exist
// (Windows refuses it without directory durability) or where permission
// bits do not bind the test process (root reads and writes anything).
func runJournalErrorsSkipUnlessPosixUser(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the first-node journal needs POSIX permissions that bind this process")
	}
}

func runJournalErrorsRun(fill string) string {
	return strings.Repeat(fill, firstRunJournalRunIDHexCharacters)
}

func runJournalErrorsOID(fill string) string { return strings.Repeat(fill, runJournalErrorsSHA1Length) }

// runJournalErrorsIdentity is a complete, valid identity for run.
func runJournalErrorsIdentity(t *testing.T, run string) firstRunIdentity {
	t.Helper()
	certificate, pin, err := newRunReturnCertificate(runJournalErrorsEndpoint)
	require.NoError(t, err)
	leaf, key, err := encodeFirstRunCertificate(certificate)
	require.NoError(t, err)
	return firstRunIdentity{Run: run, Endpoint: runJournalErrorsEndpoint, Listen: runJournalErrorsListen,
		CertPin: pin, CertificatePEM: leaf, PrivateKeyPEM: key}
}

// runJournalErrorsOpen opens a journal in a fresh git directory and writes a
// valid identity whose ledger root is already recorded.
func runJournalErrorsOpen(t *testing.T) (*firstRunJournal, firstRunIdentity, string) {
	t.Helper()
	gitDir := t.TempDir()
	run := runJournalErrorsRun("a")
	journal, err := openFirstRunJournal(gitDir, run)
	require.NoError(t, err)
	t.Cleanup(func() { _ = journal.close() })
	identity := runJournalErrorsIdentity(t, run)
	identity.BootstrapOID, identity.Generation = runJournalErrorsOID("d"), "generation"
	identity.LedgerRootOID = runJournalErrorsOID("e")
	require.NoError(t, journal.write(identity))
	return journal, identity, gitDir
}

func runJournalErrorsMarshal(t *testing.T, identity firstRunIdentity) []byte {
	t.Helper()
	document, err := json.Marshal(identity)
	require.NoError(t, err)
	return document
}

func runJournalErrorsIdentityBytes(t *testing.T, journal *firstRunJournal) []byte {
	t.Helper()
	document, err := os.ReadFile(filepath.Join(journal.dir, firstRunJournalIdentityFileName))
	require.NoError(t, err)
	return document
}

func TestRunJournalErrorsWriteRefusesAMalformedIdentityAndKeepsTheRetainedOne(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	journal, valid, _ := runJournalErrorsOpen(t)
	retained := runJournalErrorsIdentityBytes(t, journal)
	other := runJournalErrorsIdentity(t, valid.Run)
	lock := release.PreparedLockIdentity{Run: valid.Run, Remote: "origin",
		LocalTag: "dispat-release-lock-attempt-a", Object: runJournalErrorsOID("b")}
	deferred := func(intent firstRunDeferredTag) map[string]firstRunDeferredTag {
		return map[string]firstRunDeferredTag{runJournalErrorsTag: intent}
	}
	tests := []struct {
		name   string
		mutate func(*firstRunIdentity)
		want   string
	}{
		{"another run", func(i *firstRunIdentity) { i.Run = runJournalErrorsRun("b") }, firstRunJournalIdentityMismatchErrorText},
		{"no endpoint", func(i *firstRunIdentity) { i.Endpoint = "" }, firstRunJournalReturnIdentityIncompleteErrorText},
		{"key of another certificate", func(i *firstRunIdentity) { i.PrivateKeyPEM = other.PrivateKeyPEM }, "invalid first-node return certificate"},
		{"two leaves", func(i *firstRunIdentity) { i.CertificatePEM += i.CertificatePEM }, "has 2 leaves, expected one"},
		{"plain http endpoint", func(i *firstRunIdentity) { i.Endpoint = "http://127.0.0.1:43881" }, firstRunJournalCertificateEndpointMismatchErrorText},
		{"endpoint of another host", func(i *firstRunIdentity) { i.Endpoint = runJournalErrorsOtherEndpoint }, firstRunJournalCertificateEndpointMismatchErrorText},
		{"no listen address", func(i *firstRunIdentity) { i.Listen = "" }, firstRunJournalRunIdentityMalformedErrorText},
		{"bootstrap without generation", func(i *firstRunIdentity) { i.Generation = "" }, firstRunJournalRunIdentityMalformedErrorText},
		{"ledger without bootstrap", func(i *firstRunIdentity) { i.BootstrapOID, i.Generation = "", "" }, firstRunJournalRunIdentityMalformedErrorText},
		{"short ledger root", func(i *firstRunIdentity) { i.LedgerRootOID = "short" }, firstRunJournalRunIdentityMalformedErrorText},
		{"deferred tag without ledger", func(i *firstRunIdentity) {
			i.LedgerRootOID, i.DeferredTags = "", deferred(firstRunDeferredTag{Tag: runJournalErrorsTag})
		}, firstRunJournalRunIdentityMalformedErrorText},
		{"listen not a host and port", func(i *firstRunIdentity) { i.Listen = "nowhere" }, firstRunJournalListenAddressMalformedErrorText},
		{"lock of another run", func(i *firstRunIdentity) {
			l := lock
			l.Run = runJournalErrorsRun("c")
			i.PreparedLocks = map[string]release.PreparedLockIdentity{"control": l}
		}, firstRunJournalPreparedLockMalformedErrorText},
		{"lock tag outside the attempt namespace", func(i *firstRunIdentity) {
			l := lock
			l.LocalTag = "v1.0.0"
			i.PreparedLocks = map[string]release.PreparedLockIdentity{"control": l}
		}, firstRunJournalPreparedLockMalformedErrorText},
		{"lock object not an object id", func(i *firstRunIdentity) {
			l := lock
			l.Object = "zz"
			i.PreparedLocks = map[string]release.PreparedLockIdentity{"control": l}
		}, firstRunJournalPreparedLockMalformedErrorText},
		{"deferred tag under another name", func(i *firstRunIdentity) {
			i.DeferredTags = deferred(firstRunDeferredTag{Tag: "util@1.0.0"})
		}, "malformed deferred release tag intent"},
		{"deferred target not an object id", func(i *firstRunIdentity) {
			i.DeferredTags = deferred(firstRunDeferredTag{Tag: runJournalErrorsTag, Target: "zz"})
		}, "malformed deferred release tag intent"},
		{"deferred object without target", func(i *firstRunIdentity) {
			i.DeferredTags = deferred(firstRunDeferredTag{Tag: runJournalErrorsTag, Object: runJournalErrorsOID("1")})
		}, "malformed deferred release tag intent"},
		{"deferred receipt object without commit", func(i *firstRunIdentity) {
			i.DeferredTags = deferred(firstRunDeferredTag{Tag: runJournalErrorsTag, ReceiptObject: runJournalErrorsOID("1")})
		}, "malformed deferred release tag intent"},
		{"deferred receipt not object ids", func(i *firstRunIdentity) {
			i.DeferredTags = deferred(firstRunDeferredTag{Tag: runJournalErrorsTag, ReceiptObject: "zz", ReceiptCommit: "zz"})
		}, "malformed deferred release tag intent"},
		{"deferred branch head not an object id", func(i *firstRunIdentity) {
			i.DeferredTags = deferred(firstRunDeferredTag{Tag: runJournalErrorsTag, BranchHead: "zz"})
		}, "malformed deferred release tag intent"},
		{"deferred branch not a ref name", func(i *firstRunIdentity) {
			i.DeferredTags = deferred(firstRunDeferredTag{Tag: runJournalErrorsTag, Branch: "bad..branch"})
		}, "malformed deferred release tag intent"},
		{"identity past its bound", func(i *firstRunIdentity) {
			l := lock
			l.Remote = strings.Repeat("r", runJournalErrorsOversizeBytes)
			i.PreparedLocks = map[string]release.PreparedLockIdentity{"control": l}
		}, firstRunJournalIdentityLimitErrorText},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			identity := valid
			test.mutate(&identity)
			require.ErrorContains(t, journal.write(identity), test.want)
			require.Equal(t, retained, runJournalErrorsIdentityBytes(t, journal),
				"a refused identity leaves the retained one in place")
		})
	}
}

func TestRunJournalErrorsWriteWithoutAnOwnerOrAWritableDirectory(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	var absent *firstRunJournal
	require.ErrorContains(t, absent.write(firstRunIdentity{}), firstRunJournalIdentityMismatchErrorText)

	journal, identity, _ := runJournalErrorsOpen(t)
	retained := runJournalErrorsIdentityBytes(t, journal)
	require.NoError(t, os.Chmod(journal.dir, runJournalErrorsReadOnlyDirMode))
	t.Cleanup(func() { _ = os.Chmod(journal.dir, firstRunJournalPrivateDirectoryMode) })
	identity.DeferredTags = map[string]firstRunDeferredTag{runJournalErrorsTag: {Tag: runJournalErrorsTag}}
	require.ErrorIs(t, journal.write(identity), os.ErrPermission)
	require.Equal(t, retained, runJournalErrorsIdentityBytes(t, journal))
}

func TestRunJournalErrorsReadRefusesADamagedIdentityFile(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	var absent *firstRunJournal
	_, err := absent.read()
	require.ErrorContains(t, err, firstRunJournalJournalAbsentErrorText)

	other := runJournalErrorsIdentity(t, runJournalErrorsRun("a"))
	tests := []struct {
		name    string
		damage  func(t *testing.T, path string, document []byte)
		want    string
		wantErr error
	}{
		{"removed", func(t *testing.T, path string, _ []byte) { require.NoError(t, os.Remove(path)) }, "", os.ErrNotExist},
		{"past its bound", func(t *testing.T, path string, _ []byte) {
			require.NoError(t, os.WriteFile(path, make([]byte, runJournalErrorsOversizeBytes), firstRunJournalPrivateFileMode))
		}, firstRunJournalUnsafeIdentityFileErrorText, nil},
		{"unreadable", func(t *testing.T, path string, _ []byte) {
			require.NoError(t, os.Chmod(path, runJournalErrorsUnreadableMode))
		}, "", os.ErrPermission},
		{"not JSON", func(t *testing.T, path string, _ []byte) {
			require.NoError(t, os.WriteFile(path, []byte("{"), firstRunJournalPrivateFileMode))
		}, "unexpected EOF", nil},
		{"unknown field", func(t *testing.T, path string, _ []byte) {
			require.NoError(t, os.WriteFile(path, []byte(`{"surprise":1}`), firstRunJournalPrivateFileMode))
		}, "unknown field", nil},
		{"trailing document", func(t *testing.T, path string, document []byte) {
			require.NoError(t, os.WriteFile(path, append(document, document...), firstRunJournalPrivateFileMode))
		}, firstRunJournalIdentityMalformedErrorText, nil},
		{"another run", func(t *testing.T, path string, document []byte) {
			changed := strings.Replace(string(document), runJournalErrorsRun("a"), runJournalErrorsRun("b"), 1)
			require.NoError(t, os.WriteFile(path, []byte(changed), firstRunJournalPrivateFileMode))
		}, firstRunJournalIdentityMalformedErrorText, nil},
		{"pin of another certificate", func(t *testing.T, path string, document []byte) {
			var identity firstRunIdentity
			require.NoError(t, json.Unmarshal(document, &identity))
			identity.CertPin = other.CertPin
			require.NoError(t, os.WriteFile(path, runJournalErrorsMarshal(t, identity), firstRunJournalPrivateFileMode))
		}, firstRunJournalCertificatePinMismatchErrorText, nil},
		{"malformed ledger root", func(t *testing.T, path string, document []byte) {
			var identity firstRunIdentity
			require.NoError(t, json.Unmarshal(document, &identity))
			identity.LedgerRootOID = "short"
			require.NoError(t, os.WriteFile(path, runJournalErrorsMarshal(t, identity), firstRunJournalPrivateFileMode))
		}, firstRunJournalRunIdentityMalformedErrorText, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			journal, _, _ := runJournalErrorsOpen(t)
			path := filepath.Join(journal.dir, firstRunJournalIdentityFileName)
			test.damage(t, path, runJournalErrorsIdentityBytes(t, journal))
			_, err := journal.read()
			if test.wantErr != nil {
				require.ErrorIs(t, err, test.wantErr)
			} else {
				require.ErrorContains(t, err, test.want)
			}
			// Every mutation reads first, so none of them writes over damage.
			require.Error(t, journal.recordBootstrap(runJournalErrorsOID("d"), "generation"))
			require.Error(t, journal.recordLedgerRoot(runJournalErrorsOID("e")))
			require.Error(t, journal.recordPreparedLock("control", release.PreparedLockIdentity{}))
			require.Error(t, journal.expectDeferredTag(runJournalErrorsTag))
			require.Error(t, journal.prepareDeferredTags(nil))
			require.Error(t, journal.recordDeferredTagObject(runJournalErrorsTag, runJournalErrorsOID("3")))
			require.ErrorContains(t, journal.markCompleted(), "first-node identity is no longer readable")
		})
	}
}

func TestRunJournalErrorsMutationsRefuseIncompleteOrRepeatedSteps(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	journal, identity, _ := runJournalErrorsOpen(t)
	require.ErrorContains(t, journal.recordPreparedLock("control", release.PreparedLockIdentity{Run: identity.Run}),
		firstRunJournalReleaseLockIncompleteErrorText)
	require.ErrorContains(t, journal.expectDeferredTag(""), "has no retained ledger root")
	require.NoError(t, journal.expectDeferredTag(runJournalErrorsTag))
	require.ErrorContains(t, journal.expectDeferredTag(runJournalErrorsTag), "was already expected")
	require.ErrorContains(t, journal.recordDeferredTagObject(runJournalErrorsTag, runJournalErrorsOID("3")),
		"has no prepared object slot", "no target was prepared yet")
	require.ErrorContains(t, journal.prepareDeferredTags(map[string]firstRunDeferredTag{
		runJournalErrorsTag: {Tag: runJournalErrorsTag, Target: runJournalErrorsOID("1"), Object: "zz"},
	}), "has an invalid pre-tag intent")
	require.NoError(t, journal.prepareDeferredTags(map[string]firstRunDeferredTag{
		runJournalErrorsTag: {Tag: runJournalErrorsTag, Target: runJournalErrorsOID("1")},
	}))
	require.NoError(t, journal.recordDeferredTagObject(runJournalErrorsTag, runJournalErrorsOID("3")))
	require.NoError(t, journal.recordDeferredTagObject(runJournalErrorsTag, runJournalErrorsOID("3")),
		"repeating the exact observation is accepted")
	require.ErrorContains(t, journal.recordDeferredTagObject(runJournalErrorsTag, runJournalErrorsOID("4")),
		"changed its protected object")
	loaded, err := journal.read()
	require.NoError(t, err)
	require.Equal(t, runJournalErrorsOID("3"), loaded.DeferredTags[runJournalErrorsTag].Object)

	noLedger := &firstRunJournal{dir: journal.dir, run: journal.run, lock: journal.lock}
	loaded.LedgerRootOID, loaded.DeferredTags = "", nil
	require.NoError(t, noLedger.write(loaded))
	require.ErrorContains(t, noLedger.expectDeferredTag(runJournalErrorsTag), "has no retained ledger root")
}

func TestRunJournalErrorsCompletionNeedsTheOwnerAndItsOwnLocator(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	var absent *firstRunJournal
	require.NoError(t, absent.close())
	require.ErrorContains(t, absent.markCompleted(), firstRunJournalJournalOwnerAbsentErrorText)
	require.ErrorContains(t, absent.abandonUnwritten(), firstRunJournalJournalOwnerAbsentErrorText)

	journal, _, _ := runJournalErrorsOpen(t)
	base := filepath.Dir(journal.dir)
	active := filepath.Join(base, firstRunJournalActiveLocatorFileName)

	require.NoError(t, os.Chmod(base, runJournalErrorsReadOnlyDirMode))
	err := journal.abandonUnwritten()
	require.NoError(t, os.Chmod(base, firstRunJournalPrivateDirectoryMode))
	require.ErrorIs(t, err, os.ErrPermission)
	require.FileExists(t, active, "a refused removal keeps the locator")

	require.NoError(t, os.WriteFile(active, []byte(runJournalErrorsRun("b")), firstRunJournalPrivateFileMode))
	require.ErrorContains(t, journal.abandonUnwritten(), firstRunJournalRunLocatorChangedErrorText)
	require.NoError(t, os.Chmod(active, runJournalErrorsSharedMode))
	require.ErrorContains(t, journal.markCompleted(), firstRunJournalUnsafeActiveLocatorErrorText)
	require.NoError(t, os.Remove(active))
	require.ErrorContains(t, journal.markCompleted(), firstRunJournalRunLocatorChangedErrorText)

	require.NoError(t, os.WriteFile(active, []byte(journal.run), firstRunJournalPrivateFileMode))
	require.NoError(t, journal.abandonUnwritten())
	require.NoFileExists(t, active)
}

func TestRunJournalErrorsOpenRefusesAnUnsafeOrForeignCheckout(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	run := runJournalErrorsRun("a")
	runsDir := func(gitDir string) string {
		return filepath.Join(gitDir, firstRunJournalApplicationDirectoryName, firstRunJournalRunsDirectoryName)
	}
	mkRuns := func(t *testing.T, gitDir string) string {
		t.Helper()
		base := runsDir(gitDir)
		require.NoError(t, os.MkdirAll(base, firstRunJournalPrivateDirectoryMode))
		return base
	}
	writeActive := func(t *testing.T, gitDir string, content string, mode os.FileMode) {
		t.Helper()
		path := filepath.Join(mkRuns(t, gitDir), firstRunJournalActiveLocatorFileName)
		require.NoError(t, os.WriteFile(path, []byte(content), firstRunJournalPrivateFileMode))
		require.NoError(t, os.Chmod(path, mode))
	}
	tests := []struct {
		name    string
		run     string
		prepare func(t *testing.T, gitDir string) string
		want    string
		wantErr error
	}{
		{"uppercase run", runJournalErrorsRun("A"), nil, firstRunJournalInvalidPrivateIdentityErrorText, nil},
		{"short run", "abc", nil, firstRunJournalInvalidPrivateIdentityErrorText, nil},
		{"no git directory", run, func(*testing.T, string) string { return "" }, firstRunJournalInvalidPrivateIdentityErrorText, nil},
		{"git directory is a file", run, func(t *testing.T, gitDir string) string {
			path := filepath.Join(gitDir, "file")
			require.NoError(t, os.WriteFile(path, nil, firstRunJournalPrivateFileMode))
			return path
		}, "not a directory", nil},
		{"shared application directory", run, func(t *testing.T, gitDir string) string {
			mkRuns(t, gitDir)
			require.NoError(t, os.Chmod(filepath.Join(gitDir, firstRunJournalApplicationDirectoryName), runJournalErrorsSharedDirMode))
			return gitDir
		}, "is not owner-only", nil},
		{"shared runs directory", run, func(t *testing.T, gitDir string) string {
			require.NoError(t, os.Chmod(mkRuns(t, gitDir), runJournalErrorsSharedDirMode))
			return gitDir
		}, "is not owner-only", nil},
		{"shared checkout lock", run, func(t *testing.T, gitDir string) string {
			path := filepath.Join(mkRuns(t, gitDir), firstRunJournalCheckoutLockFileName)
			require.NoError(t, os.WriteFile(path, nil, firstRunJournalPrivateFileMode))
			require.NoError(t, os.Chmod(path, runJournalErrorsSharedMode))
			return gitDir
		}, "already has an owner in this checkout: " + firstRunJournalUnsafeLockFileErrorText, nil},
		{"checkout lock is a directory", run, func(t *testing.T, gitDir string) string {
			require.NoError(t, os.Mkdir(filepath.Join(mkRuns(t, gitDir), firstRunJournalCheckoutLockFileName),
				firstRunJournalPrivateDirectoryMode))
			return gitDir
		}, "already has an owner in this checkout", nil},
		{"shared active locator", run, func(t *testing.T, gitDir string) string {
			writeActive(t, gitDir, run, runJournalErrorsSharedMode)
			return gitDir
		}, firstRunJournalUnsafeActiveLocatorErrorText, nil},
		{"unreadable active locator", run, func(t *testing.T, gitDir string) string {
			writeActive(t, gitDir, run, runJournalErrorsUnreadableMode)
			return gitDir
		}, "", os.ErrPermission},
		{"active locator not hex", run, func(t *testing.T, gitDir string) string {
			writeActive(t, gitDir, runJournalErrorsRun("z"), firstRunJournalPrivateFileMode)
			return gitDir
		}, firstRunJournalInvalidActiveLocatorErrorText, nil},
		{"run directory is a file", run, func(t *testing.T, gitDir string) string {
			require.NoError(t, os.WriteFile(filepath.Join(mkRuns(t, gitDir), run), nil, firstRunJournalPrivateFileMode))
			return gitDir
		}, "is not owner-only", nil},
		{"shared run directory", run, func(t *testing.T, gitDir string) string {
			path := filepath.Join(mkRuns(t, gitDir), run)
			require.NoError(t, os.Mkdir(path, firstRunJournalPrivateDirectoryMode))
			require.NoError(t, os.Chmod(path, runJournalErrorsSharedDirMode))
			return gitDir
		}, "is not owner-only", nil},
		{"shared owner lock", run, func(t *testing.T, gitDir string) string {
			path := filepath.Join(mkRuns(t, gitDir), run)
			require.NoError(t, os.Mkdir(path, firstRunJournalPrivateDirectoryMode))
			lock := filepath.Join(path, firstRunJournalOwnerLockFileName)
			require.NoError(t, os.WriteFile(lock, nil, firstRunJournalPrivateFileMode))
			require.NoError(t, os.Chmod(lock, runJournalErrorsSharedMode))
			return gitDir
		}, "already has an owner: " + firstRunJournalUnsafeLockFileErrorText, nil},
		{"read-only runs directory without the run", run, func(t *testing.T, gitDir string) string {
			base := mkRuns(t, gitDir)
			require.NoError(t, os.WriteFile(filepath.Join(base, firstRunJournalCheckoutLockFileName), nil, firstRunJournalPrivateFileMode))
			require.NoError(t, os.Chmod(base, runJournalErrorsReadOnlyDirMode))
			t.Cleanup(func() { _ = os.Chmod(base, firstRunJournalPrivateDirectoryMode) })
			return gitDir
		}, "", os.ErrPermission},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gitDir := t.TempDir()
			if test.prepare != nil {
				gitDir = test.prepare(t, gitDir)
			}
			journal, err := openFirstRunJournal(gitDir, test.run)
			require.Nil(t, journal)
			if test.wantErr != nil {
				require.ErrorIs(t, err, test.wantErr)
				return
			}
			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestRunJournalErrorsOpenReleasesBothLocksWhenTheLocatorCannotBeWritten(t *testing.T) {
	runJournalErrorsSkipUnlessPosixUser(t)
	gitDir := t.TempDir()
	run := runJournalErrorsRun("a")
	base := filepath.Join(gitDir, firstRunJournalApplicationDirectoryName, firstRunJournalRunsDirectoryName)
	require.NoError(t, os.MkdirAll(filepath.Join(base, run), firstRunJournalPrivateDirectoryMode))
	require.NoError(t, os.WriteFile(filepath.Join(base, firstRunJournalCheckoutLockFileName), nil, firstRunJournalPrivateFileMode))
	require.NoError(t, os.Chmod(base, runJournalErrorsReadOnlyDirMode))
	_, err := openFirstRunJournal(gitDir, run)
	require.NoError(t, os.Chmod(base, firstRunJournalPrivateDirectoryMode))
	require.ErrorIs(t, err, os.ErrPermission)
	require.NoFileExists(t, filepath.Join(base, firstRunJournalActiveLocatorFileName))

	journal, err := openFirstRunJournal(gitDir, run)
	require.NoError(t, err, "the refused open released the checkout and run locks")
	require.NoError(t, journal.close())
}

func TestRunJournalErrorsEncodeRefusesACertificateWithoutOneLeaf(t *testing.T) {
	_, _, err := encodeFirstRunCertificate(tls.Certificate{})
	require.ErrorContains(t, err, firstRunJournalCertificateLeafAbsentErrorText)
	certificate, _, err := newRunReturnCertificate(runJournalErrorsEndpoint)
	require.NoError(t, err)
	certificate.PrivateKey = nil
	_, _, err = encodeFirstRunCertificate(certificate)
	require.Error(t, err, "a leaf without a private key cannot be retained")
}
