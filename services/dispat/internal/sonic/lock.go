//go:build !tinygo && !windows

package sonic

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

const signerRetryInterval = 25 * time.Millisecond

// Concurrent miners and shards may use different clients and processes.
// Bound the wait by the same context as the transaction and receipt.
func lockJournal(ctx context.Context, file *os.File) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		timer := time.NewTimer(signerRetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
