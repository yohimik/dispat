//go:build tinygo

package cli

import (
	"context"
	"errors"
	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func runSonic(context.Context, []string, *config.File, zerolog.Logger) error {
	return errors.New("Sonic marketplace commands require a standard Go build of dispat")
}
