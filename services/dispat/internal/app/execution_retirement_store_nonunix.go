//go:build !unix

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import "fmt"

func retirementDirectoryID(string) (string, error) {
	return "", fmt.Errorf("execution: durable checkout retirement is unavailable on this platform")
}
