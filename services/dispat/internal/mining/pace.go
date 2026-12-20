package mining

import "time"

// dutyPaceOverride shortens the pauses of the bonded duty loops and of the first node's wait for a final payout in
// a build whose linker sets it (-X github.com/yohimik/dispat/services/dispat/internal/mining.dutyPaceOverride=200ms),
// so an integration test drives hour-long windows of a fake chain in seconds. It can only shorten a pause; a value
// that does not parse changes nothing.
var dutyPaceOverride string

// unixNow is the wall clock in Unix seconds, the clock the chain's deadlines are compared with.
func unixNow() uint64 { return uint64(time.Now().Unix()) }

// paced is the pause to wait instead of interval.
func paced(interval time.Duration) time.Duration {
	pace, err := time.ParseDuration(dutyPaceOverride)
	if err != nil || pace <= 0 || pace >= interval {
		return interval
	}
	return pace
}

// graceOverride shortens how long the first node waits past a confirmed miner's deadline for its claim and for a
// paid miner's delivery, in a build whose linker sets it
// (-X github.com/yohimik/dispat/services/dispat/internal/mining.graceOverride=3s), so an integration test reaches
// a timed-out assignment or a dispute in seconds. Like dutyPaceOverride it can only shorten a wait.
var graceOverride string

// graced is the wait to allow instead of grace.
func graced(grace time.Duration) time.Duration {
	shorter, err := time.ParseDuration(graceOverride)
	if err != nil || shorter <= 0 || shorter >= grace {
		return grace
	}
	return shorter
}
