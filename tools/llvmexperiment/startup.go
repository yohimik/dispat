package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The startup split separates what every build cell's window holds before
// any build runs: executor startup, registration and preflight, then
// scheduling up to the first task start. It is read from what the executors
// and the engine already emit: each task manifest's start, and the
// coordinator's "worker ready" lines as the harness received them.
const (
	startupBoundary           = "seconds after the window opened: executorsReadySeconds when the coordinator reported the last executor ready, by the harness's receive time; firstTaskStartSeconds at the earliest task manifest's start of its configure-and-build operation, on the same host's wall clock"
	manualStartupReason       = "the harness starts each manual-split executor with its task, so no executor reports ready apart from it; the tool's own startup is inside the first task start"
	readinessUnreportedReason = "the coordinator did not report every executor ready"
	workerReadyJSONMessage    = "worker ready"
)

type startupSplit struct {
	ExecutorsReadySeconds *float64 `json:"executorsReadySeconds,omitempty"`
	FirstTaskStartSeconds *float64 `json:"firstTaskStartSeconds,omitempty"`
	Reason                string   `json:"reason,omitempty"`
	Boundary              string   `json:"boundary"`
}

// readinessWatcher passes the coordinator's output through and keeps the
// window offset at which each executor was first reported ready.
type readinessWatcher struct {
	Output  io.Writer
	Origin  time.Time
	Mutex   sync.Mutex
	Pending []byte
	Ready   map[string]float64
}

func newReadinessWatcher(output io.Writer, origin time.Time) *readinessWatcher {
	return &readinessWatcher{Output: output, Origin: origin, Ready: map[string]float64{}}
}

func (watcher *readinessWatcher) Write(content []byte) (int, error) {
	watcher.Mutex.Lock()
	defer watcher.Mutex.Unlock()
	watcher.Pending = append(watcher.Pending, content...)
	for {
		end := bytes.IndexByte(watcher.Pending, '\n')
		if end < 0 {
			break
		}
		watcher.observe(watcher.Pending[:end])
		watcher.Pending = watcher.Pending[end+1:]
	}
	return watcher.Output.Write(content)
}

func (watcher *readinessWatcher) observe(line []byte) {
	var fields struct {
		Message string `json:"message"`
		Worker  string `json:"worker"`
	}
	if json.Unmarshal(line, &fields) != nil || fields.Message != workerReadyJSONMessage || fields.Worker == "" {
		return
	}
	if _, isSeen := watcher.Ready[fields.Worker]; !isSeen {
		watcher.Ready[fields.Worker] = time.Since(watcher.Origin).Seconds()
	}
}

// executorsReady is the offset of the last executor's first ready report,
// once every one of them was reported.
func (watcher *readinessWatcher) executorsReady(executors int) *float64 {
	watcher.Mutex.Lock()
	defer watcher.Mutex.Unlock()
	if len(watcher.Ready) < executors {
		return nil
	}
	latest := 0.0
	for _, seconds := range watcher.Ready {
		latest = max(latest, seconds)
	}
	return &latest
}

// firstTaskStart reads every returned manifest's operation start, a
// wall-clock reading of this host, and places the earliest on the window.
func firstTaskStart(data fixture, started time.Time) *float64 {
	var earliest *time.Time
	for _, item := range data.Tasks {
		content, err := os.ReadFile(filepath.Join(data.Root, artifactsDirectory, item.Name, manifestFileName))
		if err != nil {
			return nil
		}
		var manifest taskManifest
		if json.Unmarshal(content, &manifest) != nil || manifest.Started.IsZero() {
			return nil
		}
		if earliest == nil || manifest.Started.Before(*earliest) {
			moment := manifest.Started
			earliest = &moment
		}
	}
	if earliest == nil {
		return nil
	}
	seconds := earliest.Sub(started.Round(0)).Seconds()
	return &seconds
}

func measureStartup(settings options, data fixture, started time.Time, watcher *readinessWatcher) *startupSplit {
	split := &startupSplit{Boundary: startupBoundary, FirstTaskStartSeconds: firstTaskStart(data, started)}
	if settings.Mode == manualSplitMode {
		split.Reason = manualStartupReason
		return split
	}
	split.ExecutorsReadySeconds = watcher.executorsReady(len(data.Nodes))
	if split.ExecutorsReadySeconds == nil {
		split.Reason = readinessUnreportedReason
	}
	return split
}
