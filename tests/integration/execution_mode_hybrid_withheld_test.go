// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vector 53, the negative half. In
// hybrid a first-only effect (version preparation, publication, record) is
// interpreted by the first node alone: a peer never claims or runs it, and no
// executable frame of it reaches the peer. The only bytes of its command a
// peer can hold are the repository's own configuration file, which is part
// of the pinned source every node checks out.

import (
	"bufio"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

const (
	// hybridWithheldMarker is spelled only in the publish and prepare
	// commands, so a peer object carrying it carries their text.
	hybridWithheldMarker  = "hybrid-withheld-effect-7f3a"
	hybridWithheldPublish = executionPublishProbe + ` && : ` + hybridWithheldMarker
	hybridWithheldPrepare = hybridPreparationProbe + ` && : ` + hybridWithheldMarker
	hybridWithheldConfig  = "dispat.json"
	hybridWithheldBuild   = "core:1:"
)

// hybridWithheldStores are the Git object stores under a node's state folder.
func hybridWithheldStores(t *testing.T, root string) []string {
	t.Helper()
	var stores []string
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "objects" {
			stores = append(stores, filepath.Dir(path))
			return filepath.SkipDir
		}
		return nil
	}))
	return stores
}

// hybridWithheldBlobs are the blob ids in a store whose content contains
// the marker.
func hybridWithheldBlobs(t *testing.T, store, marker string) []string {
	t.Helper()
	listed, err := exec.Command("git", "--git-dir", store, "cat-file", "--batch-all-objects",
		"--batch-check=%(objectname) %(objecttype)").Output()
	require.NoError(t, err)
	var blobs []string
	scanner := bufio.NewScanner(strings.NewReader(string(listed)))
	for scanner.Scan() {
		oid, kind, _ := strings.Cut(scanner.Text(), " ")
		if kind != "blob" {
			continue
		}
		content, readErr := exec.Command("git", "--git-dir", store, "cat-file", "blob", oid).Output()
		require.NoError(t, readErr)
		if strings.Contains(string(content), marker) {
			blobs = append(blobs, oid)
		}
	}
	return blobs
}

// TestExecutionHybridPeerNeverReceivesInterpretedEffectCommands: in a hybrid
// release whose peer may run the build, the peer claims and runs the build
// alone; the version preparation and the publication run on the first node,
// no claim for them is accepted from the peer, and no object the peer
// fetched carries their command text except the repository's configuration
// file itself.
func TestExecutionHybridPeerNeverReceivesInterpretedEffectCommands(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.Scripts["prepare"] = models.Script{hybridWithheldPrepare}
		cfg.Scripts["publish"] = models.Script{hybridWithheldPublish}
		space := cfg.Spaces["libs"]
		space.Flow.Sign = []string{"prepare"}
		cfg.Spaces["libs"] = space
	}, pinPackages(map[string]*models.RunOnly{
		"core": placedOn(models.RunOnlyChoreographer, models.RunOnlyOrchestrator),
	}))
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)

	res := rig.repo.StartReleaseEnv(rig.env(), "release", "--distribution-mode", hybridDistributionModeName,
		"--return-endpoint", rig.returnURL).WaitForDiagnostic(interpretationReleaseWait, func() {
		t.Logf("hybrid ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
	})
	served := worker.stop(t)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.Equal(t, executionNode, rig.nodesByPackage()["core"], "the peer ran the compiled build")
	require.Equal(t, "orchestrator", executionProbeValues(rig, "prepare")["core"])
	require.Equal(t, "orchestrator", executionProbeValues(rig, "publish")["core"])
	require.Equal(t, []string{"core@0.1.0"}, rig.repo.TagList())
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Node == executionNode {
			require.Equal(t, hybridWithheldBuild, event.Task, "the peer's only ledger events are its build's: %+v", event)
		}
	}
	require.NotContains(t, served.Stdout+served.Stderr, hybridWithheldMarker, "the peer never logged the commands")
	config := strings.TrimSpace(rig.repo.Git("rev-parse", "HEAD:"+hybridWithheldConfig))
	stores := hybridWithheldStores(t, worker.stateDir)
	require.NotEmpty(t, stores, "the peer kept an object store")
	for _, store := range stores {
		for _, blob := range hybridWithheldBlobs(t, store, hybridWithheldMarker) {
			require.Equal(t, config, blob, "only the pinned configuration file carries the command text (%s)", store)
		}
	}
}
