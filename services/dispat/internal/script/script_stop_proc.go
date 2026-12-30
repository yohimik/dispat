package script

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	stopProcEntries    = 4096
	stopProcBatch      = 32
	stopProcStatBytes  = 4096
	stopProcMembers    = 16
	stopProcStartIndex = 19
)

type stopProcState struct {
	group int
	state string
	start uint64
}

type stopProcScan struct {
	root  string
	group int
	read  func(string, int) (stopProcState, bool)
}

func (s stopProcScan) observe(ctx context.Context) stopObservation {
	dir, err := os.Open(s.root)
	if err != nil {
		return stopObservation{coverage: "unavailable"}
	}
	defer dir.Close()

	sample := stopObservation{coverage: "sampled"}
	for visited := 0; visited < stopProcEntries; {
		if ctx.Err() != nil {
			sample.coverage = "deadline-or-cancelled"
			return sample
		}
		names, err := dir.Readdirnames(min(stopProcBatch, stopProcEntries-visited))
		for _, name := range names {
			if ctx.Err() != nil {
				sample.coverage = "deadline-or-cancelled"
				return sample
			}
			pid, parseErr := strconv.Atoi(name)
			if parseErr != nil || pid <= 0 {
				continue
			}
			path := filepath.Join(s.root, name, "stat")
			process, ok := s.read(path, pid)
			if !ok {
				sample.coverage = "partial"
				continue
			}
			if process.group != s.group {
				continue
			}
			// The proc name may have been reused between the two reads.
			latest, ok := s.read(path, pid)
			if !ok || latest.start != process.start || latest.group != process.group {
				sample.coverage = "partial"
				continue
			}
			if len(sample.members) == stopProcMembers {
				sample.coverage = "truncated"
				return sample
			}
			sample.members = append(sample.members, stopMember{PID: pid, State: latest.state})
		}
		if err == io.EOF {
			return sample
		}
		if err != nil {
			sample.coverage = "partial"
			return sample
		}
		visited += len(names)
	}
	sample.coverage = "truncated"
	return sample
}

func readStopProcState(path string, pid int) (stopProcState, bool) {
	file, err := os.Open(path)
	if err != nil {
		return stopProcState{}, false
	}
	defer file.Close()
	stat, err := io.ReadAll(io.LimitReader(file, stopProcStatBytes+1))
	if err != nil || len(stat) > stopProcStatBytes {
		return stopProcState{}, false
	}
	return parseStopProcState(string(stat), pid)
}

func parseStopProcState(stat string, pid int) (stopProcState, bool) {
	prefix := strconv.Itoa(pid) + " ("
	end := strings.LastIndexByte(stat, ')')
	if !strings.HasPrefix(stat, prefix) || end < len(prefix) {
		return stopProcState{}, false
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) <= stopProcStartIndex || len(fields[0]) != 1 {
		return stopProcState{}, false
	}
	group, err := strconv.Atoi(fields[2])
	if err != nil || group <= 0 {
		return stopProcState{}, false
	}
	start, err := strconv.ParseUint(fields[stopProcStartIndex], 10, 64)
	if err != nil {
		return stopProcState{}, false
	}
	// Only documented process state codes reach logs, never the comm field.
	state := fields[0]
	if !strings.Contains("RSDZTtXxKWPI", state) {
		state = "?"
	}
	return stopProcState{group: group, state: state, start: start}, true
}
