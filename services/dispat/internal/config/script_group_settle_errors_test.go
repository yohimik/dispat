// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptGroupSettleRejectsAmbiguousAndWeakValues(t *testing.T) {
	// A parse failure in a nearer declaration cannot fall back to the valid root group.
	for _, test := range []struct{ name, fields, reason string }{
		{"duplicate", `"sEtTle":"any","settle":"all"`, "one name written twice"},
		{"number", `"settle":42`, "wants all, any or race"},
		{"leading space", `"settle":" race"`, "wants all, any or race"},
		{"trailing tab", `"settle":"any\t"`, "wants all, any or race"},
		{"typo", `"mode":"race"`, "group and settle"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := writeConfigFile(t, "dispat.json", `{
				"scripts":{"checks":{"group":["a","b"],"settle":"race"},"a":"make","b":"check"},
				"spaces":{"libs":{"path":"pkgs","scripts":{"CHECKS":{"group":["a","b"],`+test.fields+`}}}}
			}`)
			_, err := Load(path, nil)
			require.ErrorContains(t, err, test.reason)
			require.ErrorContains(t, err, "CHECKS")
		})
	}
}
