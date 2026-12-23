// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// BenchmarkSweepMerge measures the merge at the end of a sweep whose tasks
// each wrote one small file: the git processes it starts for each merged set.
func BenchmarkSweepMerge(b *testing.B) {
	for _, count := range []int{1, 16} {
		b.Run(fmt.Sprintf("sets=%d", count), func(b *testing.B) {
			f := newSweepMergeFixture(b)
			for index := range count {
				f.admitFiles(b, fmt.Sprintf("p%02d:run", index), map[string]string{
					fmt.Sprintf("p%02d.out", index): fmt.Sprintf("%d\n", index)})
			}
			before := gitx.GitInvocations()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if err := f.coordinator.MergeSweepOutputs(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(gitx.GitInvocations()-before)/float64(b.N*count), "git-invocations/set")
		})
	}
}
