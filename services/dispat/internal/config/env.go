package config

// The static `env` objects: five layers of KEY=value, merged key by key with
// the most local winning.
//
//	the root file's `env`
//	  the root file's `spaces.<space>.env`
//	    the space folder's own config file `env`
//	      the root file's `packages.<pkg>.env` and `spaces.<s>.packages.<p>.env`
//	        the package folder's own config file `env`
//
// The keys arrive spelled exactly as their file wrote them, like every other
// map key in the configuration, and here that is not a nicety: PATH and Path
// are two variables, and a script handed one when it asked for the other would
// fail in a way nothing here could explain.
//
// The flattening and the merge are kit/pkg/config's, and so is the refusal; what
// is dispat's is the namespace the computed variables own.

import (
	"fmt"
	"strings"

	lib "github.com/yohimik/kit/pkg/config"
)

// reservedEnvPrefix is the namespace the computed variables own. A static key
// could never win against one anyway (StaticEnv places the computed set
// last), so configuring one is a mistake worth naming rather than a silent
// no-op.
const reservedEnvPrefix = "DISPAT_"

// reservedEnvKeyErrorFormat is the loader's own sentence for a reserved key,
// so a key refused by either check below reads the same.
const reservedEnvKeyErrorFormat = "%s: key %q uses the reserved %s prefix"

// EnvPairs flattens an env map to sorted KEY=value pairs — the deterministic
// form scripts receive, so two runs of the same configuration build the same
// environment in the same order.
func EnvPairs(env map[string]string) []string { return lib.EnvPairs(env) }

// MergeEnv overlays one env layer onto another, key by key, and returns a new
// map: the single merge rule every level shares. A nil overlay leaves the base
// alone, which is what "the layer says nothing" has to mean.
//
// Exported for `dispat exec`, which layers a space's declared env over the
// file's outside the package build, and must do it the same way the build
// does or the same configuration would mean two things.
func MergeEnv(base, over map[string]string) map[string]string { return lib.MergeEnv(base, over) }

// validateEnv rejects the env keys that could never reach a script intact:
// empty, carrying "=", claiming the DISPAT_ namespace the computed variables
// own, or colliding case-insensitively. The last one is the decode's own rule
// for every object applied once more here, because an env layer is also merged
// with the layers around it, and two keys that fold together across layers
// would leave the survivor to luck.
//
// The loader compares the prefix by case folding, which lets `dıspat_x`
// (dotless i) through; dispat has always compared upper-cased names, which
// refuses it. The upper-case check stays, because an environment that compares
// names case-insensitively, as Windows does, may treat that key as DISPAT_X.
func validateEnv(label string, env map[string]string) error {
	if err := lib.ValidateEnv(label, env, reservedEnvPrefix); err != nil {
		return err
	}
	for _, key := range lib.SortedKeys(env) {
		if strings.HasPrefix(strings.ToUpper(key), reservedEnvPrefix) {
			return fmt.Errorf(reservedEnvKeyErrorFormat, label, key, reservedEnvPrefix)
		}
	}
	return nil
}
