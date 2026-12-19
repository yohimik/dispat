// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"
)

// BenchmarkExceptedIncludeReads is the once-per-run pass that finds, for P
// independent packages under `include: [packages]`, the writers each
// package's reads meet: its own folder and the include, which leaves out the
// other P-1 package folders (pass 4's F4-PERF-1 kernel).
func BenchmarkExceptedIncludeReads(b *testing.B) {
	for _, count := range []int{1000, 2000} {
		b.Run(fmt.Sprintf("packages=%d", count), func(b *testing.B) {
			writers := newChoreographyWriterFolders()
			paths := make([]string, 0, count)
			for index := range count {
				path := fmt.Sprintf("packages/p%05d", index)
				paths = append(paths, path)
				writers.add(path+":version", []ChoreographyFolder{{Repository: "r", Path: path}})
			}
			writers.seal()
			reads := make([]ChoreographyFolder, 0, count)
			for index := range count {
				except := make([]string, 0, count-1)
				except = append(except, paths[:index]...)
				reads = append(reads, ChoreographyFolder{Repository: "r", Path: "packages",
					Except: append(except, paths[index+1:]...)})
			}
			b.ResetTimer()
			for range b.N {
				for index, read := range reads {
					meeting := make(map[string]bool)
					writers.collectMeeting(ChoreographyFolder{Repository: "r", Path: paths[index]}, meeting)
					writers.collectMeeting(read, meeting)
					if len(meeting) != 1 {
						b.Fatalf("package %d meets %d writers, want its own", index, len(meeting))
					}
				}
			}
		})
	}
}
