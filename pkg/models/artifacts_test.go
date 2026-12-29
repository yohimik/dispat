package models

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestArtifactKeysPreserveExplicitEmptyOnEveryLevel(t *testing.T) {
	for _, model := range []any{&File{}, &SpaceConfig{}, &SpaceFile{}, &PackageConfig{}} {
		kind := reflect.TypeOf(model)
		t.Run(kind.Elem().Name(), func(t *testing.T) {
			input := `{"buildArtifacts":[],"buildOutputs":[]}`
			if _, root := model.(*File); root {
				input = `{"buildArtifacts":[],"buildOutputs":[],"runArtifacts":{},"runOutputs":{}}`
			}
			if err := json.Unmarshal([]byte(input), model); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(model)
			if err != nil {
				t.Fatal(err)
			}
			assertArtifactJSON(t, data, "buildArtifacts", "[]")
			assertArtifactJSON(t, data, "buildOutputs", "[]")
			if _, root := model.(*File); root {
				assertArtifactJSON(t, data, "runArtifacts", "{}")
				assertArtifactJSON(t, data, "runOutputs", "{}")
			}
			again := reflect.New(kind.Elem()).Interface()
			if err := json.Unmarshal(data, again); err != nil || !reflect.DeepEqual(model, again) {
				t.Fatalf("round trip = %#v, %v, want %#v", again, err, model)
			}
		})
	}
}

func assertArtifactJSON(t *testing.T, data []byte, key, want string) {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}
	if got := string(object[key]); got != want {
		t.Errorf("%s = %q, want %q", key, got, want)
	}
}
