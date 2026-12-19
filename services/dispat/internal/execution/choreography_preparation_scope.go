// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"slices"
	"sort"
	"strings"
)

const (
	choreographyEveryRepository = ""
	choreographyWholeRepository = ""
	choreographyFolderSeparator = "/"
	// choreographyFolderFirstIndex is the lowest index strings.LastIndex
	// answers for a separator it found.
	choreographyFolderFirstIndex = 0
	// choreographyNoExcept is the length of a read that leaves nothing out.
	choreographyNoExcept = 0
)

// ChoreographyFolder is one folder of one repository, as a slash path from
// the repository's root. An empty Path is the whole repository and an empty
// Repository is every repository. Except names folders inside Path that a
// read leaves out: a writer that writes only inside one of them does not
// write what the read covers.
type ChoreographyFolder struct {
	Repository string
	Path       string
	Except     []string
}

// isExcepted reports whether a written path lies in a folder the read leaves
// out: whether the path or a folder holding it is among Except, which
// sortExcept has sorted, so each is one binary search.
func (f ChoreographyFolder) isExcepted(path string) bool {
	if len(f.Except) == choreographyNoExcept {
		return false
	}
	for holder := path; ; {
		if _, isFound := slices.BinarySearch(f.Except, holder); isFound {
			return true
		}
		cut := strings.LastIndex(holder, choreographyFolderSeparator)
		if cut < choreographyFolderFirstIndex {
			return false
		}
		holder = holder[:cut]
	}
}

// sortExcept is the folder with Except sorted, which isExcepted searches.
// A list already sorted, as a scope builds it, is kept as it is.
func (f ChoreographyFolder) sortExcept() ChoreographyFolder {
	if !slices.IsSorted(f.Except) {
		f.Except = slices.Sorted(slices.Values(f.Except))
	}
	return f
}

// choreographyEverywhere is the scope of a task or writer nobody could
// answer for: it meets every folder.
var choreographyEverywhere = []ChoreographyFolder{{Repository: choreographyEveryRepository, Path: choreographyWholeRepository}}

// ChoreographyPreparationScopex answers, for the first node's ahead
// preparation, which folders a task's inputs are compared over and which
// folders a native writer can write (§28.3). A task or writer it cannot
// answer for (false) is taken to read or write everything.
type ChoreographyPreparationScopex interface {
	ResolveReadFolders(spec ChoreographyTaskSpec) ([]ChoreographyFolder, bool)
	ResolveWriteFolders(spec ChoreographyTaskSpec) ([]ChoreographyFolder, bool)
}

// choreographyWriterFolders finds the writers whose written folders meet a
// read folder without comparing every writer: per repository the written
// paths are sorted, so the writers of a folder holding the read one are its
// path prefixes and the writers of folders inside it are one sorted range.
type choreographyWriterFolders struct {
	everywhere   []string
	byRepository map[string]*choreographyRepositoryWriters
}

type choreographyRepositoryWriters struct {
	paths   []string
	writers map[string][]string
}

func newChoreographyWriterFolders() *choreographyWriterFolders {
	return &choreographyWriterFolders{byRepository: make(map[string]*choreographyRepositoryWriters)}
}

// add records that writer may write every folder in folders.
func (w *choreographyWriterFolders) add(writer string, folders []ChoreographyFolder) {
	for _, folder := range folders {
		if folder.Repository == choreographyEveryRepository {
			w.everywhere = append(w.everywhere, writer)
			continue
		}
		repository := w.byRepository[folder.Repository]
		if repository == nil {
			repository = &choreographyRepositoryWriters{writers: make(map[string][]string)}
			w.byRepository[folder.Repository] = repository
		}
		if _, known := repository.writers[folder.Path]; !known {
			repository.paths = append(repository.paths, folder.Path)
		}
		repository.writers[folder.Path] = append(repository.writers[folder.Path], writer)
	}
}

// seal sorts each repository's written paths once every writer was added.
func (w *choreographyWriterFolders) seal() {
	for _, repository := range w.byRepository {
		sort.Strings(repository.paths)
	}
}

// collectMeeting adds to meeting every writer that may write a path the read
// folder holds, outside the folders it leaves out, or a folder that holds it.
func (w *choreographyWriterFolders) collectMeeting(read ChoreographyFolder, meeting map[string]bool) {
	for _, writer := range w.everywhere {
		meeting[writer] = true
	}
	if read.Repository == choreographyEveryRepository {
		for _, repository := range w.byRepository {
			repository.collectAll(meeting)
		}
		return
	}
	repository := w.byRepository[read.Repository]
	if repository == nil {
		return
	}
	if read.Path == choreographyWholeRepository {
		for _, path := range repository.paths {
			if !read.isExcepted(path) {
				repository.collectAt(path, meeting)
			}
		}
		return
	}
	repository.collectAt(choreographyWholeRepository, meeting)
	for holder := read.Path; holder != choreographyWholeRepository; {
		repository.collectAt(holder, meeting)
		cut := strings.LastIndex(holder, choreographyFolderSeparator)
		if cut < choreographyFolderFirstIndex {
			break
		}
		holder = holder[:cut]
	}
	inside := read.Path + choreographyFolderSeparator
	for index := sort.SearchStrings(repository.paths, inside); index < len(repository.paths) &&
		strings.HasPrefix(repository.paths[index], inside); index++ {
		if !read.isExcepted(repository.paths[index]) {
			repository.collectAt(repository.paths[index], meeting)
		}
	}
}

func (r *choreographyRepositoryWriters) collectAt(path string, meeting map[string]bool) {
	for _, writer := range r.writers[path] {
		meeting[writer] = true
	}
}

func (r *choreographyRepositoryWriters) collectAll(meeting map[string]bool) {
	for _, writers := range r.writers {
		for _, writer := range writers {
			meeting[writer] = true
		}
	}
}
