//go:build tinygo

package cli

// treasuryLine: a TinyGo build carries no Sonic client, so it names no treasury wallet.
func treasuryLine() string { return treasuryLinePrefix + treasuryNoneTinyGo }
