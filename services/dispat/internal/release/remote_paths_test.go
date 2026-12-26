package release

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

type refusedNativeWriter struct {
	*fakeRemote
	beginErr   error
	heldNative bool
}

func (r *refusedNativeWriter) BeginNativeInputWrite(context.Context) (func(), error) {
	if r.beginErr != nil {
		return nil, r.beginErr
	}
	r.heldNative = true
	return func() { r.heldNative = false }, nil
}

func TestNativeWriteRefusalsReleaseEveryAcquiredGuard(t *testing.T) {
	const pkg = "a"
	const path = "a/package.json"
	const content = `{"name":"@acme/a","version":"1.0.0"}`
	const lockStep = "locksync"
	const limit = 1
	const denied = "native input refused"
	failure := errors.New(denied)
	for _, point := range []string{"begin", "guard", "after"} {
		t.Run(point, func(t *testing.T) {
			root := t.TempDir()
			seedFile(t, root, path, content)
			p := avPlan(root, signedSpace(model.ScopeRoot, lockStep), pkg)
			fillUpdates(p)
			remote := &refusedNativeWriter{fakeRemote: &fakeRemote{}}
			executor := newExecutor(execSpec{Runner: &fakeRunner{}, Tagger: &fakeTagger{}, Build: limit, Publish: limit})
			executor.Remote = remote
			switch point {
			case "begin":
				remote.beginErr = failure
			case "guard":
				remote.guardErr = failure
			case "after":
				executor.AfterNativeFrame = func(context.Context, NativeFrameCheck) error { return failure }
			}
			results := executor.Run(t.Context(), p)
			require.ErrorContains(t, results[pkg].Err, denied)
			require.False(t, remote.heldNative)
			require.Zero(t, remote.held)
		})
	}
}
