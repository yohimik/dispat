package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The two lines are as the LLVM cell's coordinator printed them at
// main@5cd90742; the watcher must find both workers and pass every byte on.
const recordedReadyLines = `{"level":"info","role":"orchestrator","node":"llvm-coordinator","planDigest":"f155b3d194e8b6a47f93e2d1ca9815769871622566dce8db0d19df444fea5bf1","message":"plan fixed"}
{"level":"info","role":"orchestrator","node":"llvm-coordinator","worker":"llvm-node-1","capacity":1,"message":"worker ready"}
{"level":"info","role":"orchestrator","node":"llvm-coordinator","worker":"llvm-node-2","capacity":1,"mess`

const recordedReadyTail = `age":"worker ready"}
not json at all
`

func TestReadinessWatcherFindsEveryExecutorWithoutChangingOutput(t *testing.T) {
	var output bytes.Buffer
	watcher := newReadinessWatcher(&output, time.Now())
	if _, err := watcher.Write([]byte(recordedReadyLines)); err != nil {
		t.Fatal(err)
	}
	if watcher.executorsReady(executorCount) != nil {
		t.Fatal("readiness was reported before the second executor's line was complete")
	}
	if _, err := watcher.Write([]byte(recordedReadyTail)); err != nil {
		t.Fatal(err)
	}
	ready := watcher.executorsReady(executorCount)
	if ready == nil || *ready < 0 {
		t.Fatal("both executors were reported ready but the watcher did not see it")
	}
	if output.String() != recordedReadyLines+recordedReadyTail {
		t.Fatal("the watcher changed the coordinator's output")
	}
}

func TestStartupSplitPlacesTheFirstTaskOnTheWindow(t *testing.T) {
	root := t.TempDir()
	started := time.Now()
	data := fixture{Root: root, Tasks: []task{{Name: "llvm-x86"}, {Name: "llvm-aarch64"}}, Nodes: []nodeFixture{{Name: "a"}, {Name: "b"}}}
	for index, item := range data.Tasks {
		directory := filepath.Join(root, artifactsDirectory, item.Name)
		if err := os.MkdirAll(directory, directoryMode); err != nil {
			t.Fatal(err)
		}
		manifest := taskManifest{Task: item, Started: started.Add(time.Duration(index+2) * time.Second)}
		if err := writeJSON(filepath.Join(directory, manifestFileName), manifest); err != nil {
			t.Fatal(err)
		}
	}
	watcher := newReadinessWatcher(&bytes.Buffer{}, started)
	split := measureStartup(options{Mode: compilationMode}, data, started, watcher)
	if split.FirstTaskStartSeconds == nil || *split.FirstTaskStartSeconds < 1.9 || *split.FirstTaskStartSeconds > 2.1 {
		t.Fatalf("first task start is not the earliest manifest's: %+v", split)
	}
	if split.ExecutorsReadySeconds != nil || split.Reason != readinessUnreportedReason {
		t.Fatalf("readiness that was never reported was recorded: %+v", split)
	}
	manual := measureStartup(options{Mode: manualSplitMode}, data, started, watcher)
	if manual.ExecutorsReadySeconds != nil || manual.Reason != manualStartupReason || manual.FirstTaskStartSeconds == nil {
		t.Fatalf("manual split must record its first task and say why it has no readiness: %+v", manual)
	}
	if err := os.Remove(filepath.Join(root, artifactsDirectory, "llvm-x86", manifestFileName)); err != nil {
		t.Fatal(err)
	}
	if firstTaskStart(data, started) != nil {
		t.Fatal("a missing manifest still produced a first task start")
	}
}
