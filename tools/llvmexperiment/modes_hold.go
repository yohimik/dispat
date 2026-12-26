package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A held task is the synthetic workload of the mode cells: it waits for the
// cell's hold, leaves a small output where the tool expects one, and appends
// one line to the shared record file. All processes of a cell run on one host,
// so the wall-clock start and end of every task share one clock with the
// harness's window.
const (
	holdBuildKind                     = "build"
	holdPublishKind                   = "publish"
	holdSignKind                      = "sign"
	holdRecordsEnvironment            = "EXPERIMENT_MODES_RECORDS"
	holdPublishedEnvironment          = "EXPERIMENT_MODES_PUBLISHED"
	holdMillisecondsEnvironmentFormat = "EXPERIMENT_MODES_%s_HOLD_MS"
	holdPackageEnvironment            = "DISPAT_PACKAGE"
	holdOrchestratorNode              = "orchestrator"
	holdOutputFileName                = "out"
	holdManifestFileName              = "package.json"
	holdRecordFileMode                = 0644
	nanosecondsPerSecond              = 1e9
	holdUsageErrorText                = "hold requires one task kind: build, publish or sign"
	holdKindErrorFormat               = "held task kind %q is not build, publish or sign"
	holdRecordsMissingErrorText       = "held task has no record file: EXPERIMENT_MODES_RECORDS is empty"
	holdDurationErrorFormat           = "held task duration %q is not a non-negative number of milliseconds"
	holdPublishedMissingErrorText     = "held publish has no destination: EXPERIMENT_MODES_PUBLISHED is empty"
)

type holdRecord struct {
	Package   string  `json:"package"`
	Kind      string  `json:"kind"`
	Version   string  `json:"version,omitempty"`
	Node      string  `json:"node"`
	Host      string  `json:"host"`
	ProcessID int     `json:"pid"`
	Start     float64 `json:"start"`
	End       float64 `json:"end"`
}

func holdTask(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(holdUsageErrorText)
	}
	kind := args[0]
	if kind != holdBuildKind && kind != holdPublishKind && kind != holdSignKind {
		return fmt.Errorf(holdKindErrorFormat, kind)
	}
	records := os.Getenv(holdRecordsEnvironment)
	if records == "" {
		return errors.New(holdRecordsMissingErrorText)
	}
	hold, err := holdDuration(kind)
	if err != nil {
		return err
	}
	manifest, err := readHeldManifest()
	if err != nil {
		return err
	}
	if kind == holdBuildKind && manifest.BuildHoldMilliseconds != nil {
		if *manifest.BuildHoldMilliseconds < 0 {
			return fmt.Errorf(holdDurationErrorFormat, strconv.Itoa(*manifest.BuildHoldMilliseconds))
		}
		hold = time.Duration(*manifest.BuildHoldMilliseconds) * time.Millisecond
	}
	started := time.Now()
	timer := time.NewTimer(hold)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	if err := leaveHeldOutput(kind, manifest); err != nil {
		return err
	}
	record := holdRecord{Package: manifest.Name, Kind: kind, Version: manifest.Version, Node: heldNode(), Host: readHostIdentity().ID,
		ProcessID: os.Getpid(), Start: unixSeconds(started), End: unixSeconds(time.Now())}
	return appendRecord(records, record)
}

func holdDuration(kind string) (time.Duration, error) {
	value := os.Getenv(fmt.Sprintf(holdMillisecondsEnvironmentFormat, strings.ToUpper(kind)))
	if value == "" {
		return 0, nil
	}
	milliseconds, err := strconv.Atoi(value)
	if err != nil || milliseconds < 0 {
		return 0, fmt.Errorf(holdDurationErrorFormat, value)
	}
	return time.Duration(milliseconds) * time.Millisecond, nil
}

type heldManifest struct {
	Name                  string `json:"name"`
	Version               string `json:"version"`
	BuildHoldMilliseconds *int   `json:"experimentBuildHoldMilliseconds,omitempty"`
}

func readHeldManifest() (heldManifest, error) {
	var manifest heldManifest
	content, err := os.ReadFile(holdManifestFileName)
	if err != nil {
		return manifest, err
	}
	if err := json.Unmarshal(content, &manifest); err != nil {
		return manifest, err
	}
	if name := os.Getenv(holdPackageEnvironment); name != "" {
		manifest.Name = name
	}
	return manifest, nil
}

// leaveHeldOutput writes the build's declared output under the repository
// root, two levels above the package, and the publication's file into the
// cell's destination folder: the publish is a file write, so no registry is
// part of what the cell measures.
func leaveHeldOutput(kind string, manifest heldManifest) error {
	switch kind {
	case holdBuildKind:
		directory := filepath.Join("..", "..", artifactsDirectory, manifest.Name)
		if err := os.MkdirAll(directory, directoryMode); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(directory, holdOutputFileName), []byte(heldOutputContent(manifest.Name)), fileMode)
	case holdPublishKind:
		destination := os.Getenv(holdPublishedEnvironment)
		if destination == "" {
			return errors.New(holdPublishedMissingErrorText)
		}
		if err := os.MkdirAll(destination, directoryMode); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(destination, manifest.Name+"@"+manifest.Version), []byte(manifest.Version+"\n"), fileMode)
	}
	return nil
}

// heldOutputContent is what a package's build writes as its output.
func heldOutputContent(name string) string {
	return name + "\n"
}

func heldNode() string {
	if node := taskNode(); node != "" {
		return node
	}
	return holdOrchestratorNode
}

func unixSeconds(moment time.Time) float64 {
	return float64(moment.UnixNano()) / nanosecondsPerSecond
}

// appendRecord writes one line with one write call on a file opened for
// append, so concurrent tasks on one host never interleave inside a line.
func appendRecord(path string, record holdRecord) error {
	content, err := json.Marshal(record)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, holdRecordFileMode)
	if err != nil {
		return err
	}
	_, writeError := file.Write(append(content, '\n'))
	return errors.Join(writeError, file.Close())
}
