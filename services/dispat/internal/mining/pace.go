package mining

import "time"

// dutyPaceOverride shortens the pauses of the bonded duty loops and of the first node's wait for a final payout in
// a build whose linker sets it (-X github.com/yohimik/dispat/services/dispat/internal/mining.dutyPaceOverride=200ms),
// so an integration test drives hour-long windows of a fake chain in seconds. It can only shorten a pause; a value
// that does not parse changes nothing.
var dutyPaceOverride string

// paced is the pause to wait instead of interval.
func paced(interval time.Duration) time.Duration {
	pace, err := time.ParseDuration(dutyPaceOverride)
	if err != nil || pace <= 0 || pace >= interval {
		return interval
	}
	return pace
}
