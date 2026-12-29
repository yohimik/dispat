package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	dockerReferenceDelimiter    = "@"
	dockerTagDelimiter          = ":"
	dockerRepositorySeparator   = "/"
	dockerKeySeparator          = "."
	dockerPinFormat             = "%s [%s] %s -> %s\n"
	dockerPrompt                = "  apply? [y/N] "
	dockerAffirmative           = "yes"
	dockerShortAffirmative      = "y"
	dockerPromptMissingInput    = "interactive mode needs an input stream"
	dockerPinsCurrent           = "Docker image pins are up to date"
	dockerResolutionErrorFormat = "cannot resolve Docker image for %s [%s]: %w"
	dockerWriteErrorFormat      = "cannot update Docker pins in %s: %w"
	dockerComputeError          = "cannot compute Docker image pins"
)

type imageResolver func(context.Context, string) (string, error)

// ComputeDocker reports only image pin changes. It never executes a task or an image.
func (a *App) ComputeDocker(ctx context.Context, cfgPath string, opts ComputeOptions) (int, error) {
	count, err := a.computeDocker(ctx, cfgPath, opts, script.ResolveDockerImage)
	if err != nil {
		logbridge.FromZerolog(a.log).Error(dockerComputeError,
			logger.Err(err),
		)
	}
	return count, err
}

func (a *App) dockerSources(cfgPath string, opts ComputeOptions) ([]config.RuntimeSource, error) {
	found := a.discovery()
	if found.err != nil {
		return nil, found.err
	}
	sel, err := a.selectPackages(a.discoveredWorkspace(found.packages), opts.Filter)
	if err != nil {
		return nil, err
	}
	entry := config.Repository{Root: a.root, ConfigPath: cfgPath, Config: a.cfg, Control: true}
	repositories := []config.Repository{entry}
	if a.workspace != nil {
		repositories = a.workspace.Repositories
	}
	packages := map[string][]*model.Package{}
	for _, pkg := range found.packages {
		if sel.IsActive() && !sel.IsSelected(pkg.Name) {
			continue
		}
		path := cfgPath
		if owner := a.workspace.ConfigurationForPackage(pkg); owner != nil {
			path = owner.ConfigPath
		}
		packages[path] = append(packages[path], pkg)
	}
	var sources []config.RuntimeSource
	for _, repo := range repositories {
		if !repo.Imported && !repo.Control {
			continue
		}
		selected := packages[repo.ConfigPath]
		if sel.IsActive() && len(selected) == 0 {
			continue
		}
		local, err := a.workspace.DockerSources(repo, selected, sel.IsActive())
		if err != nil {
			return nil, err
		}
		sources = append(sources, local...)
	}
	return sources, nil
}

func (a *App) computeDocker(ctx context.Context, path string, opts ComputeOptions, resolve imageResolver) (int, error) {
	sources, err := a.dockerSources(path, opts)
	if err != nil {
		return 0, err
	}
	changes, err := dockerChanges(ctx, sources, resolve)
	if err != nil {
		return 0, err
	}
	if opts.Out == nil {
		opts.Out = io.Discard
	}
	if len(changes) == 0 {
		fmt.Fprintln(opts.Out, dockerPinsCurrent)
		return 0, nil
	}
	edits, left, err := a.selectDockerChanges(changes, opts)
	if err != nil {
		return len(changes), err
	}
	var commit []func() error
	for _, file := range edits.order {
		apply, err := prepareDockerEdits(file, edits.byFile[file])
		if err != nil {
			return len(changes), fmt.Errorf(dockerWriteErrorFormat, file, err)
		}
		commit = append(commit, apply)
	}
	for i, apply := range commit {
		if err := ctx.Err(); err != nil {
			return len(changes), err
		}
		if err := apply(); err != nil {
			return len(changes), fmt.Errorf(dockerWriteErrorFormat, edits.order[i], err)
		}
		a.forgetDiscovery()
	}
	return left, nil
}

type dockerSourceKey struct {
	path string
	keys string
}

func dockerKey(path string, keys []string) dockerSourceKey {
	var encoded strings.Builder
	for _, key := range keys {
		encoded.WriteString(strconv.Quote(key))
	}
	return dockerSourceKey{path, encoded.String()}
}

type dockerChange struct {
	config.RuntimeSource
	pin string
}

func dockerChanges(ctx context.Context, sources []config.RuntimeSource, resolve imageResolver) ([]dockerChange, error) {
	resolved := map[string]string{}
	seen := map[dockerSourceKey]bool{}
	visited := map[dockerSourceKey]bool{}
	var changes []dockerChange
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		location := dockerKey(source.Path, source.Keys)
		if visited[location] {
			continue
		}
		visited[location] = true
		tag, _, pinned := strings.Cut(source.Image, dockerReferenceDelimiter)
		if pinned && strings.LastIndex(tag, dockerTagDelimiter) <= strings.LastIndex(tag, dockerRepositorySeparator) {
			continue
		}
		pin, ok := resolved[tag]
		if !ok {
			var err error
			pin, err = resolve(ctx, tag)
			if err != nil {
				return nil, fmt.Errorf(dockerResolutionErrorFormat, source.Path, strings.Join(source.Keys, dockerKeySeparator), err)
			}
			resolved[tag] = pin
		}
		if pin == source.Image {
			continue
		}
		path, keys, err := config.ResolveEdit(source.Path, source.Keys)
		if err != nil {
			return nil, err
		}
		key := dockerKey(path, keys)
		if seen[key] {
			continue
		}
		seen[key] = true
		source.Path, source.Keys = path, keys
		changes = append(changes, dockerChange{source, pin})
	}
	return changes, nil
}

func (a *App) selectDockerChanges(changes []dockerChange, opts ComputeOptions) (fileEdits, int, error) {
	left := len(changes)
	edits := fileEdits{byFile: make(map[string][]config.Edit)}
	var prompts *bufio.Scanner
	if opts.Interactive && !opts.Check {
		if opts.In == nil {
			return edits, left, errors.New(dockerPromptMissingInput)
		}
		prompts = bufio.NewScanner(opts.In)
	}
	for _, change := range changes {
		fmt.Fprintf(opts.Out, dockerPinFormat, relPath(a.root, change.Path), strings.Join(change.Keys, dockerKeySeparator), change.Image, change.pin)
		if prompts != nil {
			fmt.Fprint(opts.Out, dockerPrompt)
			if !prompts.Scan() {
				return edits, left, prompts.Err()
			}
			answer := strings.TrimSpace(prompts.Text())
			if !strings.EqualFold(answer, dockerAffirmative) && !strings.EqualFold(answer, dockerShortAffirmative) {
				continue
			}
		} else if !opts.Write || opts.Check {
			continue
		}
		if _, ok := edits.byFile[change.Path]; !ok {
			edits.order = append(edits.order, change.Path)
		}
		edits.byFile[change.Path] = append(edits.byFile[change.Path], config.Edit{KeyPath: change.Keys, Value: change.pin})
		left--
	}
	return edits, left, nil
}
