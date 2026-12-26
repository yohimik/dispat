package httpx

import (
	"context"
	"github.com/stretchr/testify/require"
	"io"
	"testing"
	"testing/synctest"
)

func TestGuardedBodyRejectsLateOperationsAndClosesOnce(t *testing.T) {
	const length = 1
	buf := make([]byte, length)
	body := &guardedBody{ctx: t.Context(), finished: make(chan struct{})}
	n, err := body.Read(nil)
	require.NoError(t, err)
	require.Zero(t, n)
	close(body.finished)
	_, err = body.Read(buf)
	require.ErrorIs(t, err, io.ErrClosedPipe)
	require.NoError(t, body.Close())
	require.NoError(t, body.Close())
	_, err = body.Read(buf)
	require.ErrorIs(t, err, io.ErrClosedPipe)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	body = &guardedBody{ctx: ctx}
	_, err = body.Read(buf)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, body.Close(), context.Canceled)
	require.NoError(t, body.Close())
}

func TestGuardedBodyWakesDuringDispatchOrResponse(t *testing.T) {
	const size = 1
	for _, closing := range []bool{false, true} {
		for _, accepted := range []bool{false, true} {
			for _, stopped := range []bool{false, true} {
				synctest.Test(t, func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					body := &guardedBody{ctx: ctx, ops: make(chan bodyOperation), finished: make(chan struct{})}
					answer := make(chan error, size)
					go func() {
						if closing {
							answer <- body.Close()
							return
						}
						_, err := body.Read(make([]byte, size))
						answer <- err
					}()
					if accepted {
						op := <-body.ops
						require.Equal(t, closing, op.isClose)
					}
					synctest.Wait()
					if stopped {
						close(body.finished)
						if closing {
							require.NoError(t, <-answer)
						} else {
							require.ErrorIs(t, <-answer, io.ErrClosedPipe)
						}
					} else {
						cancel()
						require.ErrorIs(t, <-answer, context.Canceled)
					}
				})
			}
		}
	}
}
