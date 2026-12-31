// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package models

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

var (
	errBuildArtifactConflict = errors.New("buildArtifacts and buildOutputs must have equal values")
	errRunArtifactConflict   = errors.New("runArtifacts and runOutputs must have equal values")
)

// Keep the declared spelling on the wire. Nil is absent, but an explicit
// empty list or map must survive a round trip to clear an inherited value.
func checkBuildArtifacts(artifacts, outputs []string) error {
	if artifacts != nil && outputs != nil && !slices.Equal(artifacts, outputs) {
		return errBuildArtifactConflict
	}
	return nil
}

func (c *File) hasConflictingRunArtifacts() bool {
	return c.RunArtifacts != nil && c.RunOutputs != nil && !maps.EqualFunc(c.RunArtifacts, c.RunOutputs, slices.Equal[[]string])
}

func (c *File) checkArtifactNames() error {
	if c.hasConflictingRunArtifacts() {
		return errRunArtifactConflict
	}
	return checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs)
}

type fileJSON File
type spaceConfigJSON SpaceConfig
type spaceFileJSON SpaceFile
type packageConfigJSON PackageConfig

func (c File) MarshalJSON() ([]byte, error) {
	if err := c.checkArtifactNames(); err != nil {
		return nil, err
	}
	return json.Marshal(fileJSON(c))
}

func (c *File) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, (*fileJSON)(c)); err != nil {
		return err
	}
	return c.checkArtifactNames()
}

func (c SpaceConfig) MarshalJSON() ([]byte, error) {
	if err := checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs); err != nil {
		return nil, err
	}
	return json.Marshal(spaceConfigJSON(c))
}

func (c *SpaceConfig) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, (*spaceConfigJSON)(c)); err != nil {
		return err
	}
	return checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs)
}

func (c SpaceFile) MarshalJSON() ([]byte, error) {
	if err := checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs); err != nil {
		return nil, err
	}
	return json.Marshal(spaceFileJSON(c))
}

func (c *SpaceFile) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, (*spaceFileJSON)(c)); err != nil {
		return err
	}
	return checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs)
}

func (c PackageConfig) MarshalJSON() ([]byte, error) {
	if err := checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs); err != nil {
		return nil, err
	}
	return json.Marshal(packageConfigJSON(c))
}

func (c *PackageConfig) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, (*packageConfigJSON)(c)); err != nil {
		return err
	}
	return checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs)
}
