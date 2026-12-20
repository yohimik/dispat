//go:build !tinygo && windows

package sonic

import (
	"context"
	"errors"
	"os"
)

const (
	unsupportedSigningPlatformError = "Sonic signing requires durable directory updates on Linux or macOS"
)

func lockJournal(context.Context, *os.File) error {
	return errors.New(unsupportedSigningPlatformError)
}
