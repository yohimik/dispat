package config

import (
	"maps"
	"slices"
	"strings"

	public "github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	runtimeKey         = "runtime"
	runtimesKey        = "runtimes"
	runtimeSpacesKey   = "spaces"
	runtimePackagesKey = "packages"
)

// RuntimeSource retains the declaring file and key before inheritance. ResolveEdit
// follows an explicit reference from this location to the final write target.
type RuntimeSource struct {
	Path  string
	Keys  []string
	Image string
}

type runtimeLocations map[string]RuntimeSource

func (locations runtimeLocations) add(path string, prefix []string, runtime *public.Runtime, overrides *public.Runtimes) {
	addRuntime := func(keys []string, value public.Runtime) {
		key := strings.Join(keys, ".")
		image := value.Image
		if value.Build != nil {
			keys = append(keys, runtimeBuildKey)
			image = value.Build.Image
		}
		locations[key] = RuntimeSource{Path: path, Keys: slices.Concat(prefix, keys, []string{runtimeImageKey}), Image: image}
	}
	if runtime != nil {
		addRuntime([]string{runtimeKey}, *runtime)
	}
	if overrides == nil {
		return
	}
	for name, value := range overrides.Scripts {
		addRuntime([]string{runtimesKey, runtimeScriptsKey, name}, value)
	}
	for name, value := range overrides.Stages {
		addRuntime([]string{runtimesKey, runtimeStagesKey, name}, value)
	}
}

func (locations runtimeLocations) images() []RuntimeSource {
	var sources []RuntimeSource
	for _, key := range slices.Sorted(maps.Keys(locations)) {
		if item := locations[key]; item.Image != "" {
			sources = append(sources, item)
		}
	}
	return sources
}

// DockerSources reuses discovery's folder authority, space ordering and package
// key matching. A filtered request only edits declarations the selection inherits.
func (w *Workspace) DockerSources(repo Repository, packages []*model.Package, filtered bool) ([]RuntimeSource, error) {
	inputs := allowAllFolderInputs
	if w != nil {
		inputs = newWorkspaceFolderPolicy(w, &repo, &gitRootMemo{byDir: make(map[string]string)}).allow
	}
	d, err := newDiscoveryMode(repo.Config, repo.Root, inputs)
	if err != nil {
		return nil, err
	}
	root := runtimeLocations{}
	root.add(repo.ConfigPath, nil, repo.Config.Runtime, repo.Config.Runtimes)
	var sources []RuntimeSource
	if !filtered {
		sources = root.images()
	}
	spaces := map[string]*spaceScan{}
	effective := map[string]runtimeLocations{}
	for _, name := range sortedSpaceNames(repo.Config) {
		space, err := d.resolveSpace(name)
		if err != nil {
			return nil, err
		}
		spaces[name] = space
		locations := maps.Clone(root)
		declared := repo.Config.Spaces[name]
		locations.add(repo.ConfigPath, []string{runtimeSpacesKey, name}, declared.Runtime, declared.Runtimes)
		if !filtered {
			sources = append(sources, locations.images()...)
		}
		for i, folder := range space.files {
			locations.add(space.srcs[i], nil, folder.Runtime, folder.Runtimes)
			if !filtered {
				sources = append(sources, locations.images()...)
			}
		}
		effective[name] = locations
	}
	for _, pkg := range packages {
		locations := maps.Clone(root)
		if space := spaces[pkg.Space.Name]; space != nil {
			locations = maps.Clone(effective[space.name])
			layers, err := d.packageLayers(space, pkg.Name, pkg.Dir, pkg.Name)
			if err != nil {
				return nil, err
			}
			for _, layer := range layers {
				path := layer.src.File
				if path == "" {
					path = repo.ConfigPath
				}
				// The dependency key is the final path component in packageLayers.
				locations.add(path, layer.src.KeyPath[:len(layer.src.KeyPath)-1], layer.po.Runtime, layer.po.Runtimes)
				if !filtered {
					sources = append(sources, locations.images()...)
				}
			}
		} else {
			key, entry, _ := public.FoldLookup(repo.Config.Packages, pkg.Name)
			locations.add(repo.ConfigPath, []string{runtimePackagesKey, key}, entry.Runtime, entry.Runtimes)
			if !filtered {
				sources = append(sources, locations.images()...)
			}
			if inputs(pkg.Dir) && !sameDir(pkg.Dir, repo.Root) {
				folder, path, err := loadPackageFile(pkg.Dir)
				if err != nil {
					return nil, err
				}
				locations.add(path, nil, folder.Runtime, folder.Runtimes)
			}
		}
		sources = append(sources, locations.images()...)
	}
	return sources, nil
}
