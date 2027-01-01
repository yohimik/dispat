package script

import (
	"context"
	"os/exec"
	"runtime"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	stopConcurrentObservers = 1
	stopObservationLimit    = 5 * time.Second
	stopDiagnosticReason    = "process-group-unsettled"
	stopDiagnosticAction    = "keep this pickup until exact settlement"
)

// Allow one proc scan at a time. stopObservationLimit bounds the report's
// wait for the scan. A blocked kernel read holds the slot until the scan exits.
var stopObservationSlot = make(chan struct{}, stopConcurrentObservers)

type stopMember struct {
	PID   int    `json:"pid"`
	State string `json:"state"`
}

type stopObservation struct {
	members  []stopMember
	coverage string
}

func reportUnsettledStop(log *logger.Logger, cmd *exec.Cmd) {
	if !log.IsEnabled(logger.LevelError) {
		return
	}
	pid, pgid := 0, 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
		if runtime.GOOS != "windows" {
			pgid = pid
		}
	}

	started := time.Now()
	fields := []logger.Field{logger.Str("reason", stopDiagnosticReason), logger.Str("proof", "unsettled"),
		logger.Str("action", stopDiagnosticAction)}
	if pid > 0 {
		fields = append(fields, logger.Int("pid", pid))
	}
	if pgid > 0 {
		fields = append(fields, logger.Int("pgid", pgid))
	}
	log.Error("strict process group stop proof is unresolved", fields...)

	observation := stopObservation{coverage: "unavailable"}
	label := "unknown"
	if runtime.GOOS == "linux" && pgid > 0 {
		// Cancellation may be the reason strict stop proof failed. The
		// advisory scan has its own cap and cannot change that verdict.
		bounded, cancel := context.WithDeadline(context.Background(), started.Add(stopObservationLimit))
		defer cancel()
		scan := stopProcScan{root: "/proc", group: pgid, read: readStopProcState}
		observation = boundedStopObservation(bounded, scan.observe)
		if observation.coverage == "sampled" || observation.coverage == "partial" ||
			observation.coverage == "truncated" {
			label = "none-observed"
		}
	}
	for _, member := range observation.members {
		if member.State != "Z" {
			label = "members-observed"
			break
		}
		label = "zombie-only-observed"
	}
	log.Error("strict process group observation finished", append(fields,
		logger.Str("observation", label), logger.Str("coverage", observation.coverage),
		logger.Any("members", observation.members), logger.Duration("elapsed", time.Since(started)))...)
}

func boundedStopObservation(ctx context.Context, observe func(context.Context) stopObservation) stopObservation {
	if ctx.Err() != nil {
		return stopObservation{coverage: "deadline-or-cancelled"}
	}
	select {
	case stopObservationSlot <- struct{}{}:
	default:
		return stopObservation{coverage: "observer-busy"}
	}
	result := make(chan stopObservation, 1)
	go func() {
		sample := observe(ctx)
		<-stopObservationSlot
		result <- sample
	}()
	select {
	case sample := <-result:
		if ctx.Err() == nil {
			return sample
		}
	case <-ctx.Done():
	}
	return stopObservation{coverage: "deadline-or-cancelled"}
}
