package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

// clockWaitBound is how long a test waits for the code under test to reach
// its clock. It is far longer than any of them needs, and far shorter than the
// package timeout, so a regression fails with a message instead of hanging.
const clockWaitBound = 5 * time.Second

// awaitTimers waits until mock holds n timers, and fails the test if the code
// under test has not set them within clockWaitBound.
func awaitTimers(t testing.TB, mock *clock.Mock, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), clockWaitBound)
	defer cancel()
	require.NoError(t, mock.AwaitTimers(ctx, n),
		"the code under test did not set %d timers on its clock within %s", n, clockWaitBound)
}

// livePinFixture is a control repository pinning one source, with the source
// checkout advanced one commit past the pin: exactly what a nested command
// sees after the release around it committed into the source.
type livePinFixture struct {
	root, path string
	check      livePinCheck
	pinned     string
	advanced   string
}

func newLivePinFixture(t *testing.T) livePinFixture {
	t.Helper()
	sdk := workspaceRepo(t, "sdk", nil)
	root, path := workspaceControl(t, map[string]string{"sdk": sdk},
		File{Polyrepo: true, Packages: map[string]PackageConfig{"app": {Path: "sources/sdk/pkgs/sdk"}}})
	checkout := filepath.Join(root, "sources", "sdk")
	pinned := strings.TrimSpace(workspaceGit(t, checkout, "rev-parse", "HEAD"))
	workspaceGit(t, checkout, "config", "user.name", "Test")
	workspaceGit(t, checkout, "config", "user.email", "test@example.com")
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "later.txt"), []byte("later"), 0o644))
	workspaceGit(t, checkout, "add", ".")
	workspaceGit(t, checkout, "commit", "-m", "feat: advance source")
	advanced := strings.TrimSpace(workspaceGit(t, checkout, "rev-parse", "HEAD"))
	controlHead := strings.TrimSpace(workspaceGit(t, root, "rev-parse", "HEAD"))
	resolvedCheckout, err := filepath.EvalSymlinks(checkout)
	require.NoError(t, err)
	return livePinFixture{
		root: root, path: path, pinned: pinned, advanced: advanced,
		check: livePinCheck{
			controlRoot: root, controlRevision: controlHead,
			module:    submodule{Name: "sdk", Path: "sources/sdk", Root: resolvedCheckout},
			scheduler: clock.System{},
		},
	}
}

// scriptedPins answers one scripted reply per read, repeating the last one,
// and counts the reads.
type scriptedPins struct {
	mu      sync.Mutex
	replies [][]string
	reads   int
}

func (s *scriptedPins) resolve(string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := s.replies[min(s.reads, len(s.replies)-1)]
	s.reads++
	return reply, nil
}

func (s *scriptedPins) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// fastLivePinReads keeps the retry tests quick; the policy itself is what they
// pass in, never a changed default.
var fastLivePinReads = livePinPolicy{attempts: 3, interval: time.Millisecond}

// TestComposeWorkspaceWaitsForTheLivePinOfARecordInProgress: the release
// around a nested command has committed into the source and not yet published
// the revision. Composition reads again rather than refusing, accepts the
// revision once the pin names it, and keeps that revision as the source's
// composition head.
func TestComposeWorkspaceWaitsForTheLivePinOfARecordInProgress(t *testing.T) {
	fixture := newLivePinFixture(t)
	loaded, err := Load(fixture.path, nil)
	require.NoError(t, err)
	pins := &scriptedPins{replies: [][]string{nil, nil, {fixture.advanced}}}
	const pendingWaitCount = 1
	scheduler := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)}})
	type composition struct {
		workspace *Workspace
		err       error
	}
	composed := make(chan composition, 1)
	go func() {
		workspace, err := ComposeWorkspaceWithPinResolver(t.Context(), loaded, fixture.path, fixture.root, nil, nil,
			NewLivePins(scheduler, pins.resolve))
		composed <- composition{workspace: workspace, err: err}
	}()
	awaitTimers(t, scheduler, pendingWaitCount)
	scheduler.Advance(livePinReads.interval - time.Nanosecond)
	require.Equal(t, pendingWaitCount, scheduler.TimerCount(), "the second read came before one interval")
	scheduler.Advance(time.Nanosecond)
	var result composition
	select {
	case result = <-composed:
	case <-time.After(clockWaitBound):
		t.Fatal("the second read did not come after one interval")
	}
	workspace, err := result.workspace, result.err

	require.NoError(t, err)
	assert.Equal(t, 4, pins.count(), "two reads for the unadmitted head, two for the admitted one")
	var head string
	for _, repository := range workspace.Repositories {
		if repository.Name == "sdk" {
			head = repository.CompositionHead
		}
	}
	assert.Equal(t, fixture.advanced, head, "the accepted head is the one the stable pin admitted")
}

// TestStableLivePinNeedsTwoReadsThatAgree: a pin read before HEAD that admits
// it proves nothing when the pin read after it disagrees, because HEAD may
// belong to either side of the release's write. A pin that keeps moving is
// refused once the attempts run out, as a pin rather than as a checkout.
func TestStableLivePinNeedsTwoReadsThatAgree(t *testing.T) {
	fixture := newLivePinFixture(t)
	other := strings.Repeat("e", 40)

	t.Run("a pair that moved is read again", func(t *testing.T) {
		pins := &scriptedPins{replies: [][]string{{other}, {fixture.advanced}, {fixture.advanced}}}
		check := fixture.check
		check.resolve = pins.resolve

		head, err := requireStableLivePin(t.Context(), check, fastLivePinReads)

		require.NoError(t, err)
		assert.Equal(t, fixture.advanced, head)
		assert.Equal(t, 4, pins.count())
	})

	t.Run("a pin that never settles is refused", func(t *testing.T) {
		var mu sync.Mutex
		reads := 0
		check := fixture.check
		check.resolve = func(string) ([]string, error) {
			mu.Lock()
			defer mu.Unlock()
			reads++
			if reads%2 == 1 {
				return []string{fixture.advanced}, nil
			}
			return []string{other}, nil
		}

		_, err := requireStableLivePin(t.Context(), check, fastLivePinReads)

		require.ErrorContains(t, err, "live run pin kept moving")
		requireWorkspaceDiagnostic(t, err, DiagnosticRepositoryInvalid)
		assert.Equal(t, 2*fastLivePinReads.attempts, reads)
	})
}

// TestStableLivePinAcceptsTheControlPinWhileTheLivePinMoves: a checkout at
// the revision control pins is admitted whatever the run pins, so a live pin
// that keeps moving around it is no reason to read again or to refuse it.
func TestStableLivePinAcceptsTheControlPinWhileTheLivePinMoves(t *testing.T) {
	fixture := newLivePinFixture(t)
	workspaceGit(t, fixture.check.module.Root, "checkout", "-q", fixture.pinned)
	reads := 0
	check := fixture.check
	check.resolve = func(string) ([]string, error) {
		reads++
		return []string{strings.Repeat(string(rune('a'+reads%6)), 40)}, nil
	}

	head, err := requireStableLivePin(t.Context(), check, fastLivePinReads)

	require.NoError(t, err)
	assert.Equal(t, fixture.pinned, head)
	assert.Equal(t, 2, reads, "one attempt is enough")
}

// TestStableLivePinRefusesACheckoutNobodyAdmitted: a checkout at a revision
// neither control nor the run admitted is the existing E330 refusal, reported
// after the bounded reads rather than on the first one.
func TestStableLivePinRefusesACheckoutNobodyAdmitted(t *testing.T) {
	fixture := newLivePinFixture(t)
	pins := &scriptedPins{replies: [][]string{nil}}
	check := fixture.check
	check.resolve = pins.resolve

	_, err := requireStableLivePin(t.Context(), check, fastLivePinReads)

	require.ErrorContains(t, err, "is checked out at "+fixture.advanced+" but control HEAD pins "+fixture.pinned)
	requireWorkspaceDiagnostic(t, err, DiagnosticRepositoryInvalid)
	assert.Equal(t, 2*fastLivePinReads.attempts, pins.count())

	t.Run("a static run pin needs no live one", func(t *testing.T) {
		admitted := fixture.check
		admitted.runPins = []string{fixture.advanced}
		admitted.resolve = (&scriptedPins{replies: [][]string{nil}}).resolve

		head, err := requireStableLivePin(t.Context(), admitted, fastLivePinReads)

		require.NoError(t, err)
		assert.Equal(t, fixture.advanced, head)
	})
}

// TestStableLivePinStopsWithItsContext: the wait between two reads belongs to
// the invocation, so an interrupt ends it at once and says which wait it was.
func TestStableLivePinStopsWithItsContext(t *testing.T) {
	fixture := newLivePinFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	check := fixture.check
	// A mock nobody advances: only the context can end the wait.
	check.scheduler = clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)}})
	check.resolve = func(string) ([]string, error) {
		cancel()
		return nil, nil
	}

	answered := make(chan error, 1)
	go func() {
		_, err := requireStableLivePin(ctx, check, livePinPolicy{attempts: 10, interval: time.Minute})
		answered <- err
	}()
	var err error
	select {
	case err = <-answered:
	case <-time.After(clockWaitBound):
		t.Fatal("the interrupt did not end the wait")
	}

	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "waiting for a stable live run pin")
	requireWorkspaceDiagnostic(t, err, DiagnosticRepositoryInvalid)
}

// TestStableLivePinRefusesAnUnreadablePinAtOnce: a pin that cannot be read is
// not a release in progress, and waiting would only delay its refusal.
func TestStableLivePinRefusesAnUnreadablePinAtOnce(t *testing.T) {
	fixture := newLivePinFixture(t)
	reads := 0
	check := fixture.check
	check.resolve = func(string) ([]string, error) {
		reads++
		if reads == 2 {
			return nil, errors.New("coordinator record is malformed")
		}
		return nil, nil
	}

	_, err := requireStableLivePin(t.Context(), check, fastLivePinReads)

	require.ErrorContains(t, err, `source repository "sdk": reading live run pin`)
	require.ErrorContains(t, err, "coordinator record is malformed")
	assert.Equal(t, 2, reads, "the failed read ends validation")
}

// TestNewLivePinsWithoutAClockPanicsAtOnce: the constructor refuses a nil
// clock where the pins are built, not at the first wait.
func TestNewLivePinsWithoutAClockPanicsAtOnce(t *testing.T) {
	assert.PanicsWithError(t, errLivePinsWithoutClock.Error(), func() {
		NewLivePins(nil, func(string) ([]string, error) { return nil, nil })
	})
}

// TestLivePinsWithoutAClockRefuseToCompose: live pins built as a literal have
// no clock to wait on, and composition refuses them before it reads a pin.
func TestLivePinsWithoutAClockRefuseToCompose(t *testing.T) {
	fixture := newLivePinFixture(t)
	loaded, err := Load(fixture.path, nil)
	require.NoError(t, err)
	pins := &scriptedPins{replies: [][]string{{fixture.advanced}}}
	_, err = ComposeWorkspaceWithPinResolver(t.Context(), loaded, fixture.path, fixture.root, nil, nil,
		&LivePins{resolve: pins.resolve})
	require.ErrorIs(t, err, errLivePinsWithoutClock)
	assert.Zero(t, pins.count(), "composition read a pin it had no clock to wait on")
}
