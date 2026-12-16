// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Captures beside publication commands. A publication command is trusted to
// write its own package's folder (CCME §28.6), both files it removes again
// before it ends and files it leaves. A capture taken while such a command
// runs, for a build's dispatch, a preparation or a revalidation, would record
// whatever its files looked like at that instant, and a later check would
// find them gone or changed and withhold a dependent for a write the rules
// allow. So while a command runs, every capture of the checkout reads that
// package's folder as the package's own accepted check captured it, right
// before the command, and never walks it. When the command ends its folder is
// captured once more, under the same exclusive guard, so a later check can
// tell the command's own writes, which turn the checked state into the state
// the command left, from a write by anybody else, which does not.

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	publicationCommandNoCheckedSnapshot  = ""
	publicationCommandSourceErrorFormat  = "execution: package %s has no source for repository %s to capture what its publication command left"
	publicationCommandStartedLogText     = "the publication command's folder is read as its check accepted it while the command runs"
	publicationCommandOutputLogText      = "the state the publication command left in its folder is captured"
	publicationCommandFolderLogKey       = "folder"
	publicationCommandPackageLogKey      = "package"
	publicationCommandRepositoryLogKey   = "repository"
	publicationCommandPostSnapshotLogKey = "post"
)

// PublicationCommand is one publication command run in this checkout: its
// package, the repository and the folder (relative to that repository's root)
// it may write, and Checked, the capture its own check accepted right before
// it.
type PublicationCommand struct {
	Package    string
	Repository string
	Folder     string
	Checked    string
}

// PublicationOutput is what one ended publication command did to its folder:
// the folder as its check accepted it (Checked) and as the command left it
// (Post), both captures of the whole repository.
type PublicationOutput struct {
	Package    string
	Repository string
	Folder     string
	Checked    string
	Post       string
}

// publicationCommands is what the captures of one checkout know of its
// publication commands: those running, and what each ended one left. Every
// change is made under the coordinator's exclusive snapshot guard as well, so
// a capture sees a command either running for the whole capture or not at all.
type publicationCommands struct {
	mu       sync.Mutex
	running  map[string]PublicationCommand
	ended    map[string]PublicationOutput
	captures uint64
}

// start registers command as running; a later start of the same package (a
// retried publication) replaces what the earlier one left.
func (p *publicationCommands) start(command PublicationCommand) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running == nil {
		p.running = make(map[string]PublicationCommand)
	}
	p.running[command.Package] = command
	delete(p.ended, command.Package)
}

// stop takes packageName out of the running commands.
func (p *publicationCommands) stop(packageName string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.running, packageName)
}

// keep records what an ended command left.
func (p *publicationCommands) keep(output PublicationOutput) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended == nil {
		p.ended = make(map[string]PublicationOutput)
	}
	p.ended[output.Package] = output
	p.captures++
}

// resolveKeeps is what a capture of repository takes from the checks of the
// commands running in it, in package order.
func (p *publicationCommands) resolveKeeps(repository string) []gitx.TreeKeep {
	p.mu.Lock()
	defer p.mu.Unlock()
	names := make([]string, 0, len(p.running))
	for name, command := range p.running {
		if command.Repository == repository {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	keeps := make([]gitx.TreeKeep, 0, len(names))
	for _, name := range names {
		command := p.running[name]
		keeps = append(keeps, gitx.TreeKeep{Tree: command.Checked, Paths: []string{command.Folder}})
	}
	return keeps
}

// resolveOutputs is what every ended command of repository left, in package
// order.
func (p *publicationCommands) resolveOutputs(repository string) []PublicationOutput {
	p.mu.Lock()
	defer p.mu.Unlock()
	outputs := make([]PublicationOutput, 0, len(p.ended))
	for _, output := range p.ended {
		if output.Repository == repository {
			outputs = append(outputs, output)
		}
	}
	slices.SortFunc(outputs, func(a, b PublicationOutput) int {
		switch {
		case a.Package < b.Package:
			return -1
		case a.Package > b.Package:
			return 1
		}
		return 0
	})
	return outputs
}

// capturedOutputs is how many post-command captures were taken.
func (p *publicationCommands) capturedOutputs() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.captures
}

// MarkPublicationCommandStarted records that a publication command starts in
// this checkout. It waits for any capture in progress, so every capture
// either ended before the command started or reads the command's folder as
// its check accepted it. A command whose check captured nothing marks
// nothing: there is no accepted state to read its folder as.
func (c *Coordinator) MarkPublicationCommandStarted(command PublicationCommand) {
	if c == nil || command.Checked == publicationCommandNoCheckedSnapshot {
		return
	}
	c.guard.Lock()
	defer c.guard.Unlock()
	c.publications.start(command)
	c.Log.Trace().Str(publicationCommandPackageLogKey, command.Package).
		Str(publicationCommandFolderLogKey, command.Folder).Msg(publicationCommandStartedLogText)
}

// CapturePublicationCommandOutput is called once command has ended: under
// the exclusive guard it stops reading the command's folder as checked and
// captures the repository as the command left it. A capture that fails leaves
// no output behind, so every later check reads the command's writes as
// changes, which can withhold a dependent but never admits a stray write.
func (c *Coordinator) CapturePublicationCommandOutput(ctx context.Context, command PublicationCommand) error {
	if c == nil || command.Checked == publicationCommandNoCheckedSnapshot {
		return nil
	}
	c.guard.Lock()
	defer c.guard.Unlock()
	c.publications.stop(command.Package)
	if c.dispatch.Sources == nil || c.dispatch.OpenRepository == nil || c.snapshots == nil {
		return fmt.Errorf(publicationCommandSourceErrorFormat, command.Package, command.Repository)
	}
	for _, source := range c.dispatch.Sources(command.Package) {
		if source.Name != command.Repository {
			continue
		}
		post, err := c.snapshots.captureState(ctx, stateRequest{git: c.dispatch.OpenRepository(source.Dir),
			source: source, log: c.Log, kept: c.publications.resolveKeeps(source.Name)})
		if err != nil {
			return err
		}
		c.publications.keep(PublicationOutput{Package: command.Package, Repository: command.Repository,
			Folder: command.Folder, Checked: command.Checked, Post: post})
		c.Log.Debug().Str(publicationCommandPackageLogKey, command.Package).
			Str(publicationCommandRepositoryLogKey, command.Repository).
			Str(publicationCommandPostSnapshotLogKey, post).Msg(publicationCommandOutputLogText)
		return nil
	}
	return fmt.Errorf(publicationCommandSourceErrorFormat, command.Package, command.Repository)
}

// PublicationOutputs is what every ended publication command of repository
// left in its folder, in package order.
func (c *Coordinator) PublicationOutputs(repository string) []PublicationOutput {
	if c == nil {
		return nil
	}
	return c.publications.resolveOutputs(repository)
}

// resolveRunningPublicationKeeps is what a capture of repository keeps from
// the publication commands running in it. Call with the guard held.
func (c *Coordinator) resolveRunningPublicationKeeps(repository string) []gitx.TreeKeep {
	return c.publications.resolveKeeps(repository)
}
