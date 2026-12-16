// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	preparationRootFolderPath     = ""
	preparationCleanRootPath      = "."
	preparationParentFolderPath   = ".."
	preparationParentFolderPrefix = "../"
	// preparationPatternCharacters mark a commit.include entry that names
	// paths by pattern; it is taken to cover the whole repository.
	preparationPatternCharacters = "*?["
)

// preparationScopes answers the first node's ahead preparation (§28.3) from
// the release plan. A task reads what its package's relevant inputs are
// compared over (§28.6): the folders of the package, of the providers its
// build reads and of its version group, and the shared include paths. A
// version, sign, publication or record task writes its package's folder.
// Every other native writer (beforeAll, syncLock, a stage placed on the first
// node) runs commands that may write anywhere and is left unanswered, so it
// holds back every preparation it does not follow.
type preparationScopes struct {
	reads   map[string][]execution.ChoreographyFolder
	folders map[string]execution.ChoreographyFolder
}

// newPreparationScopes resolves every package's folder and read folders once.
func (r *relevantInputs) newPreparationScopes() *preparationScopes {
	scopes := &preparationScopes{reads: make(map[string][]execution.ChoreographyFolder),
		folders: make(map[string]execution.ChoreographyFolder)}
	for name, rel := range r.plan.Releases {
		if folder, ok := r.resolvePackageFolder(rel); ok {
			scopes.folders[name] = folder
		}
	}
	for name, rel := range r.plan.Releases {
		if reads, ok := r.resolvePreparationReads(rel, scopes.folders); ok {
			scopes.reads[name] = reads
		}
	}
	return scopes
}

// resolvePackageFolder is one package's folder in its own repository, keyed
// by that repository's root.
func (r *relevantInputs) resolvePackageFolder(rel *plan.Release) (execution.ChoreographyFolder, bool) {
	if rel == nil || rel.Pkg == nil {
		return execution.ChoreographyFolder{}, false
	}
	_, root := r.resolveOwner(rel)
	if root == preparationRootFolderPath {
		return execution.ChoreographyFolder{}, false
	}
	folder, ok := formatPreparationPath(relativeRepositoryPath(root, rel.Pkg.Dir))
	return execution.ChoreographyFolder{Repository: root, Path: folder}, ok
}

// resolvePreparationReads is every folder a package's inputs are compared
// over. A provider the plan holds no release for is skipped, as the §28.6
// comparison skips it: no version, sign, publication or record task of this
// run writes its folder.
func (r *relevantInputs) resolvePreparationReads(rel *plan.Release,
	folders map[string]execution.ChoreographyFolder) ([]execution.ChoreographyFolder, bool) {
	own, ok := folders[rel.Pkg.Name]
	if !ok {
		return nil, false
	}
	var reads []execution.ChoreographyFolder
	for _, name := range r.resolveRelevantPackages(rel) {
		if folder, known := folders[name]; known {
			reads = append(reads, folder)
		}
	}
	for _, include := range r.app.cfg.Commit.Include {
		folder, known := formatPreparationInclude(include)
		if !known {
			return append(reads, execution.ChoreographyFolder{Repository: own.Repository}), true
		}
		reads = append(reads, execution.ChoreographyFolder{Repository: own.Repository, Path: folder})
	}
	return reads, true
}

// formatPreparationPath is a repository-relative slash path with the root as
// the empty path; a path outside the repository has no answer.
func formatPreparationPath(relative string) (string, bool) {
	clean := path.Clean(filepath.ToSlash(relative))
	if clean == preparationParentFolderPath || strings.HasPrefix(clean, preparationParentFolderPrefix) {
		return preparationRootFolderPath, false
	}
	if clean == preparationCleanRootPath {
		return preparationRootFolderPath, true
	}
	return clean, true
}

func formatPreparationInclude(include string) (string, bool) {
	if strings.ContainsAny(include, preparationPatternCharacters) {
		return preparationRootFolderPath, false
	}
	return formatPreparationPath(include)
}

// ResolveReadFolders is the folders a task's inputs are compared over.
func (s *preparationScopes) ResolveReadFolders(spec execution.ChoreographyTaskSpec) ([]execution.ChoreographyFolder, bool) {
	reads, ok := s.reads[spec.Package]
	return reads, ok
}

// ResolveWriteFolders is the folder a version, sign, publication or record
// task writes, which is its package's.
func (s *preparationScopes) ResolveWriteFolders(spec execution.ChoreographyTaskSpec) ([]execution.ChoreographyFolder, bool) {
	switch spec.Kind {
	case models.FlowStageVersion, models.FlowStageSign, choreographyPublishStageName, choreographyRecordStageName:
		folder, ok := s.folders[spec.Package]
		return []execution.ChoreographyFolder{folder}, ok
	}
	return nil, false
}
