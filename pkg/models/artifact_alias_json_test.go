// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package models

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestArtifactModelBuildAliases(t *testing.T) {
	for name, level := range levelsWithBuildKeys() {
		t.Run(name, func(t *testing.T) {
			for input, want := range map[string]string{
				`{}`: `{}`,
				`{"buildArtifacts":null,"buildOutputs":null}`:   `{}`,
				`{"buildArtifacts":[],"buildOutputs":null}`:     `{"buildArtifacts":[]}`,
				`{"buildOutputs":[],"buildArtifacts":null}`:     `{"buildOutputs":[]}`,
				`{"buildOutputs":["a"],"buildArtifacts":["a"]}`: `{"buildOutputs":["a"],"buildArtifacts":["a"]}`,
				`{"buildArtifacts":["out"]}`:                    `{"buildArtifacts":["out"]}`,
				`{"buildOutputs":["out"]}`:                      `{"buildOutputs":["out"]}`,
			} {
				fresh := reflect.New(reflect.TypeOf(level).Elem()).Interface()
				if err := json.Unmarshal([]byte(input), fresh); err != nil {
					t.Fatal(err)
				}
				got, err := json.Marshal(fresh)
				if err != nil || string(got) != want {
					t.Errorf("%s marshalled to %s, %v, want %s", input, got, err, want)
				}
			}
			for _, input := range []string{
				`{"buildArtifacts":[],"buildOutputs":["out"]}`,
				`{"buildOutputs":["a","b"],"buildArtifacts":["b","a"]}`,
			} {
				fresh := reflect.New(reflect.TypeOf(level).Elem()).Interface()
				requireArtifactConflict(t, json.Unmarshal([]byte(input), fresh), "build")
			}
		})
	}
}

func TestArtifactModelRejectsTypedConflicts(t *testing.T) {
	old, current := []string{"old"}, []string{}
	for _, value := range []any{
		File{BuildOutputs: old, BuildArtifacts: current},
		SpaceConfig{BuildOutputs: old, BuildArtifacts: current},
		SpaceFile{BuildOutputs: old, BuildArtifacts: current},
		PackageConfig{BuildOutputs: old, BuildArtifacts: current},
		File{Spaces: map[string]SpaceConfig{"libs": {Packages: map[string]PackageConfig{
			"core": {BuildOutputs: old, BuildArtifacts: current},
		}}}},
	} {
		_, err := json.Marshal(value)
		requireArtifactConflict(t, err, "build")
	}
	const nested = `{"spaces":{"libs":{"packages":{"core":{"buildOutputs":["old"],"buildArtifacts":[]}}}}}`
	requireArtifactConflict(t, json.Unmarshal([]byte(nested), &File{}), "build")
}

func TestArtifactModelRunAliases(t *testing.T) {
	for input, want := range map[string]string{
		`{"runArtifacts":null,"runOutputs":null}`:                         `{}`,
		`{"runArtifacts":{},"runOutputs":null}`:                           `{"runArtifacts":{}}`,
		`{"runOutputs":{},"runArtifacts":null}`:                           `{"runOutputs":{}}`,
		`{"runOutputs":{"Test":["out"]},"runArtifacts":{"Test":["out"]}}`: `{"runOutputs":{"Test":["out"]},"runArtifacts":{"Test":["out"]}}`,
		`{"runArtifacts":{"Test":["out"]}}`:                               `{"runArtifacts":{"Test":["out"]}}`,
		`{"runOutputs":{"Test":["out"]}}`:                                 `{"runOutputs":{"Test":["out"]}}`,
	} {
		var file File
		if err := json.Unmarshal([]byte(input), &file); err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(file)
		if err != nil || string(got) != want {
			t.Errorf("%s marshalled to %s, %v, want %s", input, got, err, want)
		}
		if strings.Contains(input, "Test") {
			requireArtifactRunRoots(t, &file)
		}
	}
	roots := map[string][]string{"Test": {"out"}}
	requireArtifactRunRoots(t, &File{RunArtifacts: roots})
	requireArtifactRunRoots(t, &File{RunArtifacts: roots, RunOutputs: roots})
	for _, input := range []string{
		`{"runOutputs":{},"runArtifacts":{"Test":[]}}`,
		`{"runOutputs":{"Test":["a","b"]},"runArtifacts":{"Test":["b","a"]}}`,
		`{"runOutputs":{"Test":["a"]},"runArtifacts":{"test":["a"]}}`,
	} {
		requireArtifactConflict(t, json.Unmarshal([]byte(input), &File{}), "run")
	}
	conflict := File{RunArtifacts: roots, RunOutputs: map[string][]string{}}
	_, err := json.Marshal(conflict)
	requireArtifactConflict(t, err, "run")
}

func requireArtifactConflict(t *testing.T, err error, kind string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), kind+"Artifacts") || !strings.Contains(err.Error(), kind+"Outputs") {
		t.Fatalf("want conflict naming both %s keys, got %v", kind, err)
	}
}

func requireArtifactRunRoots(t *testing.T, file *File) {
	t.Helper()
	roots, ok := file.FindRunOutputs("TEST")
	if !ok || !reflect.DeepEqual(roots, []string{"out"}) {
		t.Errorf("run roots = %v, %v", roots, ok)
	}
}
