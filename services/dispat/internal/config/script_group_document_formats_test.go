// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package config

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"gopkg.in/yaml.v3"
)

// As in TestLoadFormats, JSON defines the model's canonical keys. The YAML
// and TOML encoders take that document tree, not the Go field names.
func TestScriptGroupModelLoadsFromJSONAndTranscodedYAMLAndTOML(t *testing.T) {
	groups := func(name string) map[string]public.ScriptGroupConfig {
		return map[string]public.ScriptGroupConfig{
			name: {Members: []string{"build", "test:unit"}, Settle: "any"},
		}
	}
	root := minimalConfig()
	root.Scripts["test:unit"] = Script{"prepare", "check"}
	root.ScriptGroups = groups("rootChecks")
	withLibs(&root, func(space *SpaceConfig) { space.ScriptGroups = groups("spaceChecks") })
	root.Packages = map[string]PackageConfig{"core": {ScriptGroups: groups("packageChecks")}}
	folder := SpaceFile{ScriptGroups: groups("folderChecks")}
	for _, format := range []string{"json", "yaml", "toml"} {
		t.Run(format, func(t *testing.T) {
			write := func(document any) string {
				t.Helper()
				data, err := json.Marshal(document)
				require.NoError(t, err)
				var tree map[string]any
				require.NoError(t, json.Unmarshal(data, &tree))
				switch format {
				case "yaml":
					data, err = yaml.Marshal(tree)
				case "toml":
					data, err = toml.Marshal(tree)
				}
				require.NoError(t, err)
				return writeConfigFile(t, "dispat."+format, string(data))
			}
			cfg, err := Load(write(root), nil)
			require.NoError(t, err)
			local, _, err := loadSpaceFile(filepath.Dir(write(folder)))
			require.NoError(t, err)
			for _, group := range []public.ScriptGroupConfig{
				cfg.ScriptGroups["rootChecks"],
				cfg.Spaces["libs"].ScriptGroups["spaceChecks"],
				cfg.Packages["core"].ScriptGroups["packageChecks"],
				local.ScriptGroups["folderChecks"],
			} {
				require.Equal(t, []string{"build", "test:unit"}, group.Members)
				require.Equal(t, "any", group.Settle)
			}
		})
	}
}
