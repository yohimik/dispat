// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"os/exec"
	"strings"
	"testing"
)

const (
	miningPackage = "../mining"
	sonicPackage  = "github.com/yohimik/dispat/services/dispat/internal/sonic"
	evmPackage    = "github.com/ethereum/go-ethereum"
)

func TestMiningImportClosureExcludesSonicAndGoEthereum(t *testing.T) {
	output, err := exec.CommandContext(t.Context(), "go", "list", "-deps", miningPackage).CombinedOutput()
	if err != nil {
		t.Fatalf("list mining imports: %v\n%s", err, output)
	}
	for _, banned := range []string{sonicPackage, evmPackage} {
		var imports []string
		for dependency := range strings.FieldsSeq(string(output)) {
			if dependency == banned || strings.HasPrefix(dependency, banned+"/") {
				imports = append(imports, dependency)
			}
		}
		if len(imports) > 0 {
			t.Errorf("mining import closure contains %s (%d packages, including %s)", banned, len(imports), imports[0])
		}
	}
}
