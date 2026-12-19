package cli

// Shared with the TinyGo build, where `dispat marketplace estimate` is still
// recognised as needing no project before it reports the missing support.
const (
	sonicEstimateCommand = "estimate"
	sonicActionIndex     = 1
)

// sonicInvocation is a Sonic command line: its words and the --reward flag.
type sonicInvocation struct {
	args   []string
	reward string
}
