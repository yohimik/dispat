// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	retirementLocalHookUnproved  = "execution: cannot prove first-node quiescence for %q: a pinned shell hook can outlive its parent"
	retirementLocalFrameUnproved = "execution: cannot prove first-node quiescence for task %q: a pinned first-node shell frame can outlive its parent"
)

// Worker results and Acks already require process-group quiescence. The
// standalone first-node shell runner does not attest that property. Exclude
// pinned hooks that run outside accepted pickups and accepted first-only
// frames that could have executed such a shell on the old first node.
func verifyRetirementLocalPolicy(opened *openedRetainedRelease, stopped retirementLedger) error {
	app := opened.plan.app
	if hasRetirementRunHooks(app.cfg) {
		return fmt.Errorf(retirementLocalHookUnproved, "entry repository")
	}
	if app.workspace != nil {
		for _, repo := range app.workspace.Repositories {
			if hasRetirementRunHooks(repo.Config) {
				return fmt.Errorf(retirementLocalHookUnproved, repo.Name)
			}
		}
	}
	for name, rel := range opened.plan.plan.Releases {
		if rel == nil || rel.Pkg == nil || rel.Pkg.Space == nil {
			return fmt.Errorf(retirementLocalFrameUnproved, name)
		}
		space := rel.Pkg.Space
		if len(space.OnFailScript)+len(space.OnSkipScript) > retainedRunNoEntriesCount {
			return fmt.Errorf(retirementLocalHookUnproved, name)
		}
	}
	byTask := make(map[string]execution.ChoreographyTaskSpec, len(opened.retained.Carrier.Tasks))
	for _, spec := range opened.retained.Carrier.Tasks {
		byTask[spec.Task] = spec
	}
	for key := range stopped.claims {
		spec := byTask[key.task]
		if !spec.ExecutorOwned || spec.LocalAuthority {
			continue
		}
		rel := opened.plan.plan.Releases[spec.Package]
		if rel == nil || rel.Pkg == nil || rel.Pkg.Space == nil ||
			hasRetirementLocalFrameScripts(spec.Kind, rel.Pkg.Space) {
			return fmt.Errorf(retirementLocalFrameUnproved, key.task)
		}
	}
	return nil
}

func hasRetirementRunHooks(cfg *config.File) bool {
	if cfg == nil || cfg.Run == nil {
		return false
	}
	run := cfg.Run
	return len(run.BeforeAll)+len(run.PostAll)+len(run.BeforeCommit)+len(run.AfterCommit)+
		len(run.PostCommit)+len(run.BeforePush)+len(run.AfterPush) > retainedRunNoEntriesCount
}

func hasRetirementLocalFrameScripts(kind string, space *model.Space) bool {
	switch kind {
	case "beforeAll":
		return len(space.BeforeAllScript) > retainedRunNoEntriesCount
	case "sign":
		return len(space.SignScript)+len(space.BeforeSignScript)+len(space.PostSignScript) > retainedRunNoEntriesCount
	case "version", "propagate":
		return len(space.VersionScript)+len(space.BeforeVersionScript)+len(space.PostVersionScript) > retainedRunNoEntriesCount
	case "syncLock":
		return space.AutoVersion != nil && len(space.AutoVersion.SyncLock) > retainedRunNoEntriesCount
	case "announce":
		return len(space.AnnounceScript)+len(space.BeforeAnnounceScript)+len(space.PostAnnounceScript) > retainedRunNoEntriesCount
	default:
		return true
	}
}
