//go:build !tinygo && windows

package sonic

import (
	"context"
	"errors"
	"os"
)

func lockJournal(context.Context, *os.File) error {
	return errors.New("Sonic signing requires durable directory updates on Linux or macOS")
}
