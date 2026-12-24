package config

// The flags that override a config key, as the loader's override layer.
//
// A flag the caller actually passed replaces what the file says; a flag left
// alone carries its default, and writing a default over a configured value
// would make every run look like it had been asked for the default.

import (
	"github.com/spf13/pflag"

	lib "github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/flags/pflagbind"
)

// boundFlags are the config keys an explicitly set flag overrides, and the
// flags that override them.
var boundFlags = pflagbind.Bindings{
	"concurrency": "concurrency",
	"logLevel":    "log-level",
	"logFormat":   "log-format",
}

// flagOverrides renders the flags the caller passed as the override layer the
// loader writes over the file. A nil flag set, and a flag set nobody touched,
// are both no overrides at all. A list-valued flag hands over its elements, so
// --concurrency 4,2 reaches the decode as two values rather than "[4,2]".
//
// The overlay replaces the file's spelling rather than sitting beside it —
// a file writing `logLevel` and an overlay writing `loglevel` would otherwise
// be two keys the decode refuses as a collision, over a flag the operator
// passed correctly — which is the rule the config library applies to every
// override.
func flagOverrides(flags *pflag.FlagSet) lib.Overrides {
	return boundFlags.Overrides(flags)
}
