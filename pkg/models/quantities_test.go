// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package models

import (
	"strings"
	"testing"
	"time"
)

func TestExplicitPhysicalQuantities(t *testing.T) {
	for in, want := range map[string]int64{"512MB": 512000000, "4GiB": 4 << 30, "100GB": 100000000000, "1KiB": 1024, "3B": 3, "2TB": 2000000000000} {
		got, err := ParseBytes(in)
		if err != nil || got != want {
			t.Errorf("%q: got %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "0MB", "-10GB", "3.5GB", "4096", "100Kb", "9223372036854775807TB", "9GB/s", "+4GiB", " 4GiB"} {
		if _, err := ParseBytes(in); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
	if n, err := ParseCPUPercent("400%"); err != nil || n != 400 {
		t.Fatalf("four cores: %d %v", n, err)
	}
	for _, in := range []string{"0%", "100", "-50%", "9.4%", strings.Repeat("9", 40) + "%", "+200%", " 200%"} {
		if _, err := ParseCPUPercent(in); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
	if d, err := ParseTaskDuration("2h1m1s"); err != nil || d != 2*time.Hour+time.Minute+time.Second {
		t.Fatal(d, err)
	}
	for _, in := range []string{"0s", "60", "-1h", "1.5s", "999999999999h", "0.5m", "+10m", "2000ms", "1h0.5m", "1d", ""} {
		if _, err := ParseTaskDuration(in); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
	for in, want := range map[string]bool{"0s": true, "0m0s": true, "00h": true, "1s": false, "0": false, "0.0s": false, "": false} {
		if IsZeroDuration(in) != want {
			t.Errorf("IsZeroDuration(%q) = %v", in, !want)
		}
	}
}

func TestSonicAmountExactToWei(t *testing.T) {
	for in, want := range map[string]string{"0 S": "0", "0.000000000000000001 S": "1", "35.75 S": "35750000000000000000", "2.925 S": "2925000000000000000"} {
		got, err := ParseSonicAmount(in)
		if err != nil || got.String() != want {
			t.Errorf("%q: got %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"-1 S", "1. S", "1", "1S", "0.0000000000000000001 S", "1e18 S", strings.Repeat("9", 60) + " S", strings.Repeat("9", 83)} {
		if _, err := ParseSonicAmount(in); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}
