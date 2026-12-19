// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

const (
	MinerPlatform         = "linux/" + runtime.GOARCH
	manifestInspectLimit  = 4 << 20
	manifestPlatformError = "Docker image has no unambiguous manifest for " + MinerPlatform
	manifestConfigFormat  = "{{json .Image}}"
)

type imagePlatform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type imageManifest struct {
	SchemaVersion int `json:"schemaVersion"`
	Manifests     []struct {
		Platform imagePlatform `json:"platform"`
		Digest   string        `json:"digest"`
	} `json:"manifests"`
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
}

type manifestOutput []byte

func (o *manifestOutput) Write(p []byte) (int, error) {
	if len(p) > manifestInspectLimit-len(*o) {
		return 0, errors.New("Docker image metadata exceeds the inspection limit")
	}
	*o = append(*o, p...)
	return len(p), nil
}

func inspectManifest(ctx context.Context, image string, dest any, flags ...string) error {
	args := append([]string{"buildx", "imagetools", "inspect"}, flags...)
	cmd := exec.CommandContext(ctx, dockerCLI, append(args, image)...)
	cmd.WaitDelay = dockerWaitDelay
	setSysProcAttr(cmd)
	var raw manifestOutput
	cmd.Stdout = &raw
	if err := cmd.Run(); err != nil {
		return fmt.Errorf(dockerInspectError, err)
	}
	if json.Unmarshal(raw, dest) != nil {
		return errors.New(manifestPlatformError)
	}
	return nil
}

// ResolveMinerManifest resolves the pinned index independently on each side of
// an offer. A single-platform manifest needs its image config to verify the OS.
func ResolveMinerManifest(ctx context.Context, image string) (string, error) {
	if err := ValidateDockerPin(image); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, dockerMetadataTimeout)
	defer cancel()
	ref := dockerPullReference(image)
	var manifest imageManifest
	if err := inspectManifest(ctx, ref, &manifest, "--raw"); err != nil {
		return "", err
	}
	if manifest.SchemaVersion != 2 {
		return "", errors.New(manifestPlatformError)
	}
	if manifest.Manifests == nil && dockerDigestPattern.MatchString(manifest.Config.Digest) {
		var config imagePlatform
		if err := inspectManifest(ctx, ref, &config, "--format", manifestConfigFormat); err != nil {
			return "", err
		}
		if config.OS+"/"+config.Architecture != MinerPlatform {
			return "", errors.New(manifestPlatformError)
		}
		return ref, nil
	}
	var selected string
	for _, entry := range manifest.Manifests {
		if entry.Platform.OS+"/"+entry.Platform.Architecture != MinerPlatform {
			continue
		}
		if selected != "" || !dockerDigestPattern.MatchString(entry.Digest) {
			return "", errors.New(manifestPlatformError)
		}
		selected = entry.Digest
	}
	if selected == "" {
		return "", errors.New(manifestPlatformError)
	}
	name, _, _ := strings.Cut(ref, dockerDigestDelimiter)
	return name + dockerDigestDelimiter + selected, nil
}
