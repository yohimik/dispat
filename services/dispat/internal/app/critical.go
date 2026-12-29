package app

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/logger"
)

// A critical is a failure that happens after the point of no return: a
// package's publish script succeeded, or the release commit exists. From that
// moment a run has nothing left to decide — the artefacts are out — and only
// things left to record: the remaining tags, the push, the release records.
// Returning an owned release lock is also critical, even when the plan was empty.
//
// So a critical never stops anything. It is logged with its diagnostic code,
// collected, and the run continues to the end of everything it owed. What the
// collection buys is the exit status: the command still fails, once, at the
// end, because a release whose tag was lost must not look like a clean run to
// whoever reads the exit code.
//
// The alternative — returning the error where it happens — is what this
// replaces. It reported a published package as failed, reverted the folder of
// a package already on its registry, cascade-skipped consumers that had
// nothing wrong with them, and left the rest of the run's durable records
// unwritten because one of them failed.

// criticals collects them. The zero value is ready; a nil *criticals accepts
// records and drops them, which is what the paths with no run to report to
// use.
type criticals struct {
	mu   sync.Mutex
	errs []error
}

// record logs one critical and keeps it. code is the diagnostic code, msg the
// human sentence, and fields are the details specific to this failure.
func (c *criticals) record(log zerolog.Logger, code string, err error, msg string, fields ...logger.Field) {
	details := []logger.Field{logger.Err(err), logger.Str("code", code)}
	logbridge.FromZerolog(log).Error(msg, append(details, fields...)...)
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.errs = append(c.errs, fmt.Errorf("%s: %s: %w", code, msg, err))
}

// keep retains a critical that was already reported where it occurred. Lock
// cleanup uses it so the same failure controls the final status without
// printing a second error event for one failed operation.
func (c *criticals) keep(err error) {
	if c == nil || err == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.errs = append(c.errs, err)
}

// adopt takes in the criticals the executor recorded on each package's result.
// They are kept there because they are that package's news — the summary line
// says which release is missing part of its record — and gathered here because
// the exit status is the run's.
func (c *criticals) adopt(results map[string]*release.Result) {
	names := make([]string, 0, len(results))
	for name := range results {
		names = append(names, name)
	}
	sort.Strings(names) // one run, one order
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, name := range names {
		for _, err := range results[name].Critical {
			c.errs = append(c.errs, fmt.Errorf("%s: %w", name, err))
		}
	}
}

// len reports how many were collected.
func (c *criticals) len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.errs)
}

// err joins everything collected into the one error the command returns, or
// nil when the run had none. It is the last thing a command does, so the work
// is finished by the time anyone sees it.
func (c *criticals) err() error {
	if c.len() == 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return fmt.Errorf("%d release finalization step(s) failed: %w",
		len(c.errs), errors.Join(c.errs...))
}
