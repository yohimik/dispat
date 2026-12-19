//go:build tinygo

package cli

import (
	"context"
	"errors"
	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

const tinygoSonicError = "Sonic marketplace commands require a standard Go build of dispat"

func runSonic(context.Context, []string, *config.File, zerolog.Logger) error {
	return errors.New(tinygoSonicError)
}

func runSonicCommand(context.Context, sonicInvocation, *config.File, zerolog.Logger) error {
	return errors.New(tinygoSonicError)
}
