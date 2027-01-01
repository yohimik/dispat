// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path"
	"path/filepath"
	"slices"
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
	preparationPathSeparator      = "/"
	// preparationPatternCharacters mark a commit.include entry that names
	// paths by pattern; it is taken to cover the whole repository.
	preparationPatternCharacters = "*?["
)

// preparationScopes answers the first node's ahead preparation (§28.3) from
// the release plan. A task reads what its package's relevant inputs are
// compared over (§28.6): the folders of the package, of the providers its
// build reads and of its version group, and the shared include paths, each
// less the folders of the other packages inside it, whose own writes there
// the comparison leaves to them (see isComparedChange). A version, sign,
// publication or record task writes its package's folder. Every other native
// writer (beforeAll, syncLock, a stage placed on the first node) runs
// commands that may write anywhere and is left unanswered, so it holds back
// every preparation it does not follow.
type preparationScopes struct {
	reads   map[string][]execution.ChoreographyFolder
	folders map[string]execution.ChoreographyFolder
}

// preparationPackage is one package folder of a repository, by package.
type preparationPackage struct {
	name string
	path string
}

// preparationPackages is the package folders of each repository, sorted by
// path, so the ones inside a folder are one range of them.
type preparationPackages map[string][]preparationPackage

// newPreparationScopes resolves every package's folder and read folders once.
func (r *relevantInputs) newPreparationScopes() *preparationScopes {
	scopes := &preparationScopes{reads: make(map[string][]execution.ChoreographyFolder),
		folders: make(map[string]execution.ChoreographyFolder)}
	packages := preparationPackages{}
	for name, rel := range r.plan.Releases {
		if folder, ok := r.resolvePackageFolder(rel); ok {
			scopes.folders[name] = folder
			packages[folder.Repository] = append(packages[folder.Repository],
				preparationPackage{name: name, path: folder.Path})
		}
	}
	for _, folders := range packages {
		slices.SortFunc(folders, func(a, b preparationPackage) int { return strings.Compare(a.path, b.path) })
	}
	for name, rel := range r.plan.Releases {
		if reads, ok := r.resolvePreparationReads(rel, scopes.folders, packages); ok {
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
	folders map[string]execution.ChoreographyFolder, packages preparationPackages) ([]execution.ChoreographyFolder, bool) {
	own, ok := folders[rel.Pkg.Name]
	if !ok {
		return nil, false
	}
	relevant := make(map[string]bool)
	for _, name := range r.resolveRelevantPackages(rel) {
		relevant[name] = compiledRelevantPackageSelected
	}
	var reads []execution.ChoreographyFolder
	for name := range relevant {
		if folder, known := folders[name]; known {
			reads = append(reads, packages.exceptIrrelevant(folder, relevant))
		}
	}
	for _, include := range r.app.cfg.Commit.Include {
		// A pattern is taken to cover the whole repository.
		folder, _ := formatPreparationInclude(include)
		read := execution.ChoreographyFolder{Repository: own.Repository, Path: folder}
		if packages.isIrrelevantFolder(read, relevant) {
			// The include is another package's folder, which the comparison
			// leaves to that package.
			continue
		}
		reads = append(reads, packages.exceptIrrelevant(read, relevant))
	}
	slices.SortFunc(reads, func(a, b execution.ChoreographyFolder) int {
		return strings.Compare(a.Repository+"\x00"+a.Path, b.Repository+"\x00"+b.Path)
	})
	return reads, true
}

// exceptIrrelevant leaves out of a read folder the folders inside it of the
// packages outside relevant.
func (p preparationPackages) exceptIrrelevant(read execution.ChoreographyFolder,
	relevant map[string]bool) execution.ChoreographyFolder {
	folders := p[read.Repository]
	start := 0
	if read.Path != preparationRootFolderPath {
		inside := read.Path + preparationPathSeparator
		start, _ = slices.BinarySearchFunc(folders, inside, func(folder preparationPackage, target string) int {
			return strings.Compare(folder.path, target)
		})
		folders = folders[start:]
		end := slices.IndexFunc(folders, func(folder preparationPackage) bool {
			return !strings.HasPrefix(folder.path, inside)
		})
		if end >= 0 {
			folders = folders[:end]
		}
	}
	for _, folder := range folders {
		if !relevant[folder.name] && folder.path != read.Path {
			read.Except = append(read.Except, folder.path)
		}
	}
	return read
}

// isIrrelevantFolder reports whether a read folder is the folder of a package
// outside relevant.
func (p preparationPackages) isIrrelevantFolder(read execution.ChoreographyFolder, relevant map[string]bool) bool {
	return slices.ContainsFunc(p[read.Repository], func(folder preparationPackage) bool {
		return folder.path == read.Path && !relevant[folder.name]
	})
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
	pkg, _, _ := execution.SweepMember(spec)
	reads, ok := s.reads[pkg]
	return reads, ok
}

// ResolveWriteFolders is the folder a version, sign, publication or record
// task writes, which is its package's.
func (s *preparationScopes) ResolveWriteFolders(spec execution.ChoreographyTaskSpec) ([]execution.ChoreographyFolder, bool) {
	switch spec.Kind {
	case execution.KindRun:
		return nil, spec.ExecutorOwned
	case models.FlowStageVersion, models.FlowStageSign, choreographyPublishStageName, choreographyRecordStageName:
		folder, ok := s.folders[spec.Package]
		return []execution.ChoreographyFolder{folder}, ok
	}
	return nil, false
}
