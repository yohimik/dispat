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
	if len(c.ScriptGroups) == 0 {
		return json.Marshal(fileJSON(c))
	}
	entries, err := ScriptBindings{Scripts: c.Scripts, Groups: c.ScriptGroups}.declarations()
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		fileJSON
		Scripts map[string]any `json:"scripts"`
	}{fileJSON: fileJSON(c), Scripts: entries})
}

func (c *File) UnmarshalJSON(data []byte) error {
	document := struct {
		*fileJSON
		Scripts scriptEntries `json:"scripts"`
	}{fileJSON: (*fileJSON)(c), Scripts: scriptEntries{Scripts: c.Scripts, Groups: c.ScriptGroups}}
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	c.Scripts, c.ScriptGroups = document.Scripts.Scripts, document.Scripts.Groups
	return c.checkArtifactNames()
}

func (c SpaceConfig) MarshalJSON() ([]byte, error) {
	if err := checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs); err != nil {
		return nil, err
	}
	if len(c.ScriptGroups) == 0 {
		return json.Marshal(spaceConfigJSON(c))
	}
	entries, err := ScriptBindings{Scripts: c.Scripts, Groups: c.ScriptGroups}.declarations()
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		spaceConfigJSON
		Scripts map[string]any `json:"scripts"`
	}{spaceConfigJSON: spaceConfigJSON(c), Scripts: entries})
}

func (c *SpaceConfig) UnmarshalJSON(data []byte) error {
	document := struct {
		*spaceConfigJSON
		Scripts scriptEntries `json:"scripts"`
	}{spaceConfigJSON: (*spaceConfigJSON)(c), Scripts: scriptEntries{Scripts: c.Scripts, Groups: c.ScriptGroups}}
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	c.Scripts, c.ScriptGroups = document.Scripts.Scripts, document.Scripts.Groups
	return checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs)
}

func (c SpaceFile) MarshalJSON() ([]byte, error) {
	if err := checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs); err != nil {
		return nil, err
	}
	if len(c.ScriptGroups) == 0 {
		return json.Marshal(spaceFileJSON(c))
	}
	entries, err := ScriptBindings{Scripts: c.Scripts, Groups: c.ScriptGroups}.declarations()
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		spaceFileJSON
		Scripts map[string]any `json:"scripts"`
	}{spaceFileJSON: spaceFileJSON(c), Scripts: entries})
}

func (c *SpaceFile) UnmarshalJSON(data []byte) error {
	document := struct {
		*spaceFileJSON
		Scripts scriptEntries `json:"scripts"`
	}{spaceFileJSON: (*spaceFileJSON)(c), Scripts: scriptEntries{Scripts: c.Scripts, Groups: c.ScriptGroups}}
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	c.Scripts, c.ScriptGroups = document.Scripts.Scripts, document.Scripts.Groups
	return checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs)
}

func (c PackageConfig) MarshalJSON() ([]byte, error) {
	if err := checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs); err != nil {
		return nil, err
	}
	if len(c.ScriptGroups) == 0 {
		return json.Marshal(packageConfigJSON(c))
	}
	entries, err := ScriptBindings{Scripts: c.Scripts, Groups: c.ScriptGroups}.declarations()
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		packageConfigJSON
		Scripts map[string]any `json:"scripts"`
	}{packageConfigJSON: packageConfigJSON(c), Scripts: entries})
}

func (c *PackageConfig) UnmarshalJSON(data []byte) error {
	document := struct {
		*packageConfigJSON
		Scripts scriptEntries `json:"scripts"`
	}{packageConfigJSON: (*packageConfigJSON)(c), Scripts: scriptEntries{Scripts: c.Scripts, Groups: c.ScriptGroups}}
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	c.Scripts, c.ScriptGroups = document.Scripts.Scripts, document.Scripts.Groups
	return checkBuildArtifacts(c.BuildArtifacts, c.BuildOutputs)
}
