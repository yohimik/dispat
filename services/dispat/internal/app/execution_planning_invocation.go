// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

// pinnedSemanticInvocation carries command-line edits and inherited tag
// masks that affect planning. Runtime node addresses, return routes and
// resolved secrets are deliberately absent.
type pinnedSemanticInvocation struct {
	Concurrency          []int                        `json:"concurrency,omitempty"`
	ConcurrencySet       bool                         `json:"concurrencySet,omitempty"`
	EffectiveConcurrency []int                        `json:"effectiveConcurrency,omitempty"`
	Polyrepo             bool                         `json:"polyrepo,omitempty"`
	PolyrepoSet          bool                         `json:"polyrepoSet,omitempty"`
	QuietParser          bool                         `json:"quietParser,omitempty"`
	QuietParserSet       bool                         `json:"quietParserSet,omitempty"`
	Imports              []execution.PinnedConfigFile `json:"imports,omitempty"`
	IgnoredTags          []string                     `json:"ignoredTags,omitempty"`
	IgnoredByRepo        map[string][]string          `json:"ignoredTagsByRepository,omitempty"`
	// OverlapPublications carries the first node's execution.overlapPublications.
	// It removes the publication-order chain from the signed graph, so a peer
	// compiles with the first node's value, and a binary that does not know
	// the field refuses the whole document rather than compile another graph.
	// Omitted when off, which keeps every earlier document byte for byte.
	OverlapPublications bool `json:"overlapPublications,omitempty"`
}

func (a *App) pinnedInvocation() (json.RawMessage, error) {
	invocation := pinnedSemanticInvocation{
		Concurrency:    append([]int(nil), a.planningInvocation.Concurrency...),
		ConcurrencySet: a.planningInvocation.ConcurrencySet,
		Polyrepo:       a.planningInvocation.Polyrepo,
		PolyrepoSet:    a.planningInvocation.PolyrepoSet,
		QuietParser:    a.planningInvocation.QuietParser,
		QuietParserSet: a.planningInvocation.QuietParserSet,
		IgnoredTags:    append([]string(nil), a.ignoreTags...),
		IgnoredByRepo:  a.ignoreTagsByRepository,
	}
	if a.cfg != nil && a.cfg.BuildConcurrency > pinnedPlanningNoEffectiveConcurrency &&
		a.cfg.PublishConcurrency > pinnedPlanningNoEffectiveConcurrency {
		invocation.EffectiveConcurrency = []int{a.cfg.BuildConcurrency, a.cfg.PublishConcurrency}
	}
	for _, path := range a.planningInvocation.ImportedConfigs {
		name, relative, err := a.pinnedRelativeConfigPath(path)
		if err != nil {
			return nil, err
		}
		invocation.Imports = append(invocation.Imports,
			execution.PinnedConfigFile{Repository: name, Path: filepath.ToSlash(relative)})
	}
	return json.Marshal(invocation)
}

// pinnedReleaseInvocation is pinnedInvocation for a release, which also
// carries the node's execution.overlapPublications when it is on. Only a
// release's graph depends on it, so a sweep's document never names it.
func (a *App) pinnedReleaseInvocation() (json.RawMessage, error) {
	document, err := a.pinnedInvocation()
	if err != nil || !a.cfg.Execution.IsPublicationOverlapAllowed() {
		return document, err
	}
	invocation, err := parsePinnedInvocation(document)
	if err != nil {
		return nil, err
	}
	invocation.OverlapPublications = a.cfg.Execution.IsPublicationOverlapAllowed()
	return json.Marshal(invocation)
}

func parsePinnedInvocation(document json.RawMessage) (pinnedSemanticInvocation, error) {
	var invocation pinnedSemanticInvocation
	if len(document) == pinnedPlanningEmptyEntryCount {
		return invocation, fmt.Errorf(pinnedPlanningInvocationAbsentErrorText)
	}
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&invocation); err != nil {
		return pinnedSemanticInvocation{}, fmt.Errorf(pinnedPlanningInvocationInvalidErrorFormat, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return pinnedSemanticInvocation{}, fmt.Errorf(pinnedPlanningInvocationTrailingDataErrorText)
	}
	for _, imported := range invocation.Imports {
		path := filepath.Clean(filepath.FromSlash(imported.Path))
		if imported.Path == pinnedPlanningAbsentText || filepath.IsAbs(path) || path == pinnedPlanningParentPath ||
			strings.HasPrefix(path, pinnedPlanningParentPath+string(filepath.Separator)) {
			return pinnedSemanticInvocation{}, fmt.Errorf(pinnedPlanningConfigImportEscapeErrorText)
		}
	}
	return invocation, nil
}
