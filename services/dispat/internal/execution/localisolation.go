// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// prepareLocalPublishInputs retains the authoritative checkout for a local
// publisher, including scripts that call dispat commit. Every gating producer
// has finished before publish, so its graph-selected output sets can replace
// the shared root as one verified view immediately before the frame starts.
func (c *Coordinator) prepareLocalPublishInputs(ctx context.Context, request release.StageRequest) error {
	stages := request.Descriptor.OwnOutputStages
	if len(stages) == 0 {
		stages = []string{StageBuild}
	}
	var sets []InstallRequest
	for _, stage := range stages {
		admitted := c.outputs.findStage(request.Release.Pkg.Name, stage)
		if admitted == nil && stage == StageBuild {
			admitted = c.outputs.find(request.Release.Pkg.Name)
		}
		if admitted == nil {
			continue
		}
		manifest, objects, err := c.readAdmittedLocalInput(ctx, admitted, request)
		if err != nil {
			return err
		}
		sets = append(sets, InstallRequest{Git: admitted.store, Manifest: manifest,
			Objects: objects, Dir: request.Dir, turn: &c.installs, Log: c.Log})
	}
	if len(sets) == 0 {
		return nil
	}
	staging, err := os.MkdirTemp(filepath.Dir(request.Dir), ".dispat-publish-inputs-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	for i := range sets {
		sets[i].Staging = staging
	}
	c.guard.RLock()
	defer c.guard.RUnlock()
	return InstallOutputSets(ctx, sets)
}

func (c *Coordinator) readAdmittedLocalInput(ctx context.Context, admitted *admittedOutputs,
	request release.StageRequest) (*OutputManifest, []string, error) {
	mailbox := &GitMailbox{plumbing: admitted.store, signer: c.Signer}
	tree, err := mailbox.readTree(ctx, admitted.commit)
	if err != nil {
		return nil, nil, fmt.Errorf("execution: admitted output result cannot be read: %w", err)
	}
	if tree.kind != MessageResult {
		return nil, nil, fmt.Errorf("execution: admitted output result has kind %s", tree.kind)
	}
	document, err := mailbox.Read(ctx, ChainTip{Kind: MessageResult,
		document: tree.document, signature: tree.signature}, c.Limits.MaxManifestBytes)
	if err != nil {
		return nil, nil, err
	}
	var result Result
	if err := json.Unmarshal(document, &result); err != nil {
		return nil, nil, fmt.Errorf("execution: admitted output result cannot be decoded: %w", err)
	}
	if result.Outputs == nil {
		return nil, nil, fmt.Errorf("execution: admitted output result has no manifest")
	}
	manifest := result.Outputs
	validated, err := ValidateOutputs(ctx, admitted.store, manifest, OutputExpectation{
		Run: c.Run, PlanDigest: c.PlanDigest, Generation: c.Generation,
		Task: admitted.manifest.task, Roots: manifest.Roots,
		Platforms: request.Release.Pkg.Space.BuildPlatforms,
		Digest:    admitted.manifest.digest, Limits: c.Limits,
	})
	if err != nil {
		return nil, nil, err
	}
	return manifest, validated.Objects, nil
}
