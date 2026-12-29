package envname

import "strings"

const (
	ArtifactFile   = "DISPAT_ARTIFACT"
	OutputFile     = "DISPAT_OUTPUT"
	ArtifactPrefix = "DISPAT_ARTIFACT_"
	OutputPrefix   = "DISPAT_OUTPUT_"
)

// ArtifactName removes a single supported export prefix.
func ArtifactName(name string) (string, bool) {
	if plain, found := strings.CutPrefix(name, ArtifactPrefix); found {
		return plain, true
	}
	return strings.CutPrefix(name, OutputPrefix)
}

// ArtifactValue prefers the canonical input when it is present, even if empty.
func ArtifactValue(lookup func(string) (string, bool), canonical, legacy string) string {
	if value, ok := lookup(canonical); ok {
		return value
	}
	value, _ := lookup(legacy)
	return value
}
