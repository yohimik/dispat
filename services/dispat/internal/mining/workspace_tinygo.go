//go:build tinygo

package mining

import (
	"context"
	"errors"
)

// TinyGo's os has no Root, and a check-then-open walk cannot keep artifacts and
// storage scans inside the workspace when a path changes underneath it.
const unsupportedWorkspaceError = "miner storage and artifact installation require the standard Go build of dispat"

func remainingStorage(context.Context, string, int64) (int64, error) {
	return 0, errors.New(unsupportedWorkspaceError)
}

func (o outcome) install(string) error {
	if len(o.Artifacts) == 0 {
		return nil
	}
	return errors.New(unsupportedWorkspaceError)
}
