package config

import (
	"fmt"
	"maps"
	"regexp"
	"strings"

	public "github.com/yohimik/dispat/pkg/models"
)

const (
	runtimeImageKey           = "image"
	runtimeBuildKey           = "build"
	runtimeTypeKey            = "type"
	runtimeScriptsKey         = "scripts"
	runtimeStagesKey          = "stages"
	runtimeDockerKeysError    = "%s: runtime type os cannot have image or build settings"
	runtimeRequiredImageError = "%s: Docker requires exactly one image or build definition"
	runtimeTypeError          = "%s.type %q must be docker or os"
	runtimeImageError         = "%s.image must name a Docker image with an optional tag and sha256 digest"
	runtimeOutputError        = "%s.build.output requires cacheonly or local with a destination"
	cacheOutput               = "cacheonly"
	localOutput               = "local"
)

var dockerReference = regexp.MustCompile(`^(?:[a-zA-Z0-9][a-zA-Z0-9.-]*:[0-9]+/)?[a-z0-9]+(?:[._/-]+[a-z0-9]+)*(?::[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127})?(?:@sha256:[0-9a-f]{64})?$`)

func runtimeFields(dst *public.Runtime) fields {
	return fields{runtimeTypeKey: str(&dst.Type), runtimeImageKey: str(&dst.Image), runtimeBuildKey: obj(&dst.Build, buildFields)}
}

func buildFields(dst *public.RuntimeBuild) fields {
	return fields{runtimeImageKey: str(&dst.Image), "context": str(&dst.Context), "dockerfile": str(&dst.Dockerfile), "target": str(&dst.Target),
		"output": func(val any, at string) error {
			return decodeObject(val, at, fields{runtimeTypeKey: str(&dst.Output.Type), "destination": str(&dst.Output.Destination)})
		},
		"args": strMap(&dst.Args), "contexts": strMap(&dst.Contexts), "secrets": strMap(&dst.Secrets), "platforms": strs(&dst.Platforms), "cachefrom": strs(&dst.CacheFrom), "cacheto": strs(&dst.CacheTo)}
}

func readRuntime(val any, at string) (public.Runtime, error) {
	r := public.Runtime{Type: public.RuntimeDocker}
	if err := decodeObject(val, at, runtimeFields(&r)); err != nil {
		return r, err
	}
	if r.Type == public.RuntimeOS {
		if obj, ok := val.(map[string]any); ok {
			for key := range obj {
				if !strings.EqualFold(key, runtimeTypeKey) {
					return r, fmt.Errorf(runtimeDockerKeysError, at)
				}
			}
		}
		return r, nil
	}
	if r.Type != public.RuntimeDocker {
		return r, fmt.Errorf(runtimeTypeError, at, r.Type)
	}
	if (r.Image == "") == (r.Build == nil) {
		return r, fmt.Errorf(runtimeRequiredImageError, at)
	}
	image := r.Image
	if b := r.Build; b != nil {
		image = b.Image
		if b.Output.Type == "" {
			b.Output.Type = cacheOutput
		}
		if !(b.Output.Type == cacheOutput && b.Output.Destination == "" || b.Output.Type == localOutput && b.Output.Destination != "") {
			return r, fmt.Errorf(runtimeOutputError, at)
		}
	}
	if !dockerReference.MatchString(image) || strings.Contains(image, "//") {
		return r, fmt.Errorf(runtimeImageError, at)
	}
	return r, nil
}

func runtimeSetting(dst **public.Runtime) setter {
	return func(val any, at string) error {
		r, err := readRuntime(val, at)
		if err != nil {
			return err
		}
		*dst = &r
		return nil
	}
}

func namedRuntimes(dst *map[string]public.Runtime) setter {
	return func(val any, at string) error {
		entries, ok := val.(map[string]any)
		if !ok {
			return wants(at, "an object")
		}
		*dst = make(map[string]public.Runtime, len(entries))
		for _, key := range sortedKeys(entries) {
			r, err := readRuntime(entries[key], keyPath(at, key))
			if err != nil {
				return err
			}
			(*dst)[strings.ToLower(key)] = r
		}
		return nil
	}
}
func runtimeOverrides(dst **public.Runtimes) setter {
	return obj(dst, func(r *public.Runtimes) fields {
		return fields{runtimeScriptsKey: namedRuntimes(&r.Scripts), runtimeStagesKey: namedRuntimes(&r.Stages)}
	})
}

func mergeRuntimes(base, override *public.Runtimes) *public.Runtimes {
	if override == nil {
		return base
	}
	if base == nil {
		return override
	}
	return &public.Runtimes{Scripts: combineRuntimes(base.Scripts, override.Scripts), Stages: combineRuntimes(base.Stages, override.Stages)}
}

func combineRuntimes(base, override map[string]public.Runtime) map[string]public.Runtime {
	result := make(map[string]public.Runtime, len(base)+len(override))
	maps.Copy(result, base)
	maps.Copy(result, override)
	return result
}
