//go:build !tinygo

package cli

import "github.com/yohimik/dispat/services/dispat/internal/sonic"

// treasuryLine names the treasury wallet the release build stamped into this binary, so a published binary can
// be checked without a chain connection. It is printed only by a verbose --version: install scripts and CI jobs
// run the plain one, and their logs then carry the version alone.
func treasuryLine() string {
	address, isNamed, err := sonic.BuildTreasury()
	if err != nil {
		return treasuryLinePrefix + err.Error()
	}
	if !isNamed {
		return treasuryLinePrefix + treasuryNone
	}
	return treasuryLinePrefix + address.Hex()
}
