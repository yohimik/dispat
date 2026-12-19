// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestExceptedReadMeetsOnlyTheWritersOutsideItsExceptions: a read that
// leaves folders out meets a writer of a folder inside it unless the writer's
// folder is one of them or lies in one, at any depth; a folder whose name
// only begins with an excepted one is met, and a writer of a folder holding
// the read is met whatever it leaves out. An Except listed out of order is
// read the same.
func TestExceptedReadMeetsOnlyTheWritersOutsideItsExceptions(t *testing.T) {
	writers := newChoreographyWriterFolders()
	for _, path := range []string{"", "packages", "packages/a", "packages/a/nested/deep", "packages/a-two",
		"packages/b", "packages/c/inner", "tools"} {
		writers.add("writes "+path, []ChoreographyFolder{{Repository: "r", Path: path}})
	}
	writers.seal()
	for _, except := range [][]string{
		{"packages/a", "packages/c"},
		{"packages/c", "packages/a"},
	} {
		read := ChoreographyFolder{Repository: "r", Path: "packages", Except: except}.sortExcept()
		meeting := make(map[string]bool)

		writers.collectMeeting(read, meeting)

		met := slices.Sorted(maps.Keys(meeting))
		assert.Equal(t, []string{"writes ", "writes packages", "writes packages/a-two", "writes packages/b"}, met,
			"except %v", except)
	}
	unsorted := []string{"packages/c", "packages/a"}
	ChoreographyFolder{Except: unsorted}.sortExcept()
	assert.Equal(t, []string{"packages/c", "packages/a"}, unsorted, "the scope's list is not sorted in place")
}
