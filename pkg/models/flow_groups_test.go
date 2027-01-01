package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNamedStageGroupJSON(t *testing.T) {
	var flow SpaceFlowConfig
	input := `{"checks":{"Group":["unit","integration"],"before":"build"},"unit":{"script":"unit","group":null},"integration":"integration"}`
	if err := json.Unmarshal([]byte(input), &flow); err != nil {
		t.Fatal(err)
	}
	if got := flow.Groups["checks"]; strings.Join(got.Members, ",") != "unit,integration" ||
		strings.Join(got.Before, ",") != "build" || len(flow.Stages) != 2 {
		t.Fatalf("flow = %#v", flow)
	}
	rendered, err := json.Marshal(flow)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rendered), "Origin") || strings.Count(string(rendered), `"before"`) != 1 {
		t.Fatalf("serialized expanded or internal entries: %s", rendered)
	}
	var decoded SpaceFlowConfig
	if err := json.Unmarshal(rendered, &decoded); err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(decoded)
	if err != nil || string(second) != string(rendered) {
		t.Fatalf("encoding changed: %s (%v)", second, err)
	}
}

func TestNamedStageGroupShapeRefusals(t *testing.T) {
	for _, test := range []struct{ name, input, message string }{
		{"scalar", `{"checks":{"group":"unit"}}`, "array"},
		{"empty", `{"checks":{"group":[]}}`, "at least two"},
		{"single", `{"checks":{"group":["unit"]}}`, "at least two"},
		{"coercion", `{"checks":{"group":["unit",1]}}`, "checks.group[1]"},
		{"duplicate", `{"checks":{"group":["unit","unit"]}}`, "repeated"},
		{"alias duplicate", `{"checks":{"group":["version","propagate"]}}`, "repeated"},
		{"folded key", `{"checks":{"GROUP":["unit","build"],"group":["unit","build"]}}`, "one name written twice"},
		{"property", `{"checks":{"group":["unit","build"],"script":null}}`, "unknown key"},
		{"built-in inline", `{"build":{"group":["unit","test"]}}`, ""},
		{"reserved folded", `{"record":{"GROUP":["unit","test"]}}`, "cannot name"},
		{"hook collision", `{"checks":{"group":["unit","test"]},"beforeChecks":"work"}`, "clashes"},
		{"hook member", `{"checks":{"group":["beforeUnit","test"]}}`, "cannot be a group member"},
		{"removed tests", `{"checks":{"group":["unit","tests"]}}`, "renamed to test"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var flow SpaceFlowConfig
			err := json.Unmarshal([]byte(test.input), &flow)
			if test.message == "" {
				if err != nil || strings.Join(flow.Stages["build"].Group, ",") != "unit,test" || len(flow.Groups) != 0 {
					t.Fatalf("expected one inline build group, got %#v (%v)", flow, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("expected %q, got %v", test.message, err)
			}
		})
	}
}

func TestTypedNamedStageGroupCannotOverwriteStage(t *testing.T) {
	flow := SpaceFlowConfig{
		Stages: map[string]StageConfig{"checks": {}},
		Groups: map[string]StageGroupConfig{"checks": {Members: []string{"unit", "integration"}}},
	}
	if _, err := json.Marshal(flow); err == nil {
		t.Fatal("JSON accepted overlapping group and stage")
	}
	if _, err := flow.MarshalYAML(); err == nil {
		t.Fatal("YAML accepted overlapping group and stage")
	}
}

func TestTypedNamedStageGroupCannotOverwriteFoldedHookKey(t *testing.T) {
	flow := SpaceFlowConfig{
		StageHooks: map[string][]string{"beforeUnit": {"setup"}},
		Groups:     map[string]StageGroupConfig{"beforeunit": {Members: []string{"unit", "integration"}}},
	}
	if _, err := json.Marshal(flow); err == nil {
		t.Fatal("JSON accepted a group sharing a folded hook key")
	}
}
