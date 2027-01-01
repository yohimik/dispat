package app

import (
	"fmt"
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/logger"
)

// sweepReservationsSkippedMessage is the first node writing no reservation
// root ahead: graph initialization writes every one of them instead.
const sweepReservationsSkippedMessage = "reservation roots are not written ahead: the sweep's tasks could not be listed"

type sweepChoreographySpecOptions struct {
	Script        string
	Plan          *plan.Plan
	Covered       []string
	Tasks         []execution.ReservationTask
	Roster        []execution.ChoreographyRuntimeNode
	BuildCapacity int
}

// sweepChoreographySpecs uses the same covered-package vertices and direct
// provider edges as runSweep. A covered package without the selected script
// remains a virtual gate, so its consumers retain their dependency order.
func sweepChoreographySpecs(options sweepChoreographySpecOptions) ([]execution.ChoreographyTaskSpec, []execution.ChoreographyRuntimeBudget, error) {
	pl, covered, tasks, roster, buildCapacity := options.Plan, options.Covered, options.Tasks, options.Roster, options.BuildCapacity

	if pl == nil || len(roster) == choreographyNoEntriesCount || buildCapacity <= choreographyNoCapacityCount {
		return nil, nil, fmt.Errorf(choreographyIncompleteSweepGraphErrorText)
	}
	known := make(map[string]execution.ReservationTask, len(tasks))
	for _, task := range tasks {
		if task.Kind != execution.KindRun || task.Task == choreographyAbsentIdentityText || known[task.Task].Task != choreographyAbsentIdentityText {
			return nil, nil, fmt.Errorf(choreographyInvalidSweepTaskErrorText)
		}
		known[task.Task] = task
	}
	coveredSet := make(map[string]bool, len(covered))
	for _, name := range covered {
		if name == choreographyAbsentIdentityText || coveredSet[name] || pl.Releases[name] == nil {
			return nil, nil, fmt.Errorf(choreographyInvalidCoveredPackageErrorText)
		}
		coveredSet[name] = choreographyKnownMemberState
	}
	specs := make([]execution.ChoreographyTaskSpec, choreographyNoEntriesCount, len(covered))
	for _, name := range covered {
		id := name + choreographyTaskPartSeparatorText + execution.KindRun
		predecessors := make([]string, choreographyNoEntriesCount, len(pl.Providers[name]))
		for _, provider := range pl.Providers[name] {
			if coveredSet[provider] {
				predecessors = append(predecessors, provider+choreographyTaskPartSeparatorText+execution.KindRun)
			}
		}
		base := execution.ChoreographyTaskSpec{
			Task: id, Package: name, Kind: execution.KindRun,
			Predecessors: predecessors,
		}
		rel := pl.Releases[name]
		if _, reached := known[id]; !reached {
			base.Virtual = choreographyVirtualTaskState
			specs = append(specs, base)
			continue
		}
		if rel.Pkg == nil || rel.Pkg.BuildWeight <= choreographyNoCapacityCount {
			return nil, nil, fmt.Errorf(choreographyNoCompatibleSweepNodeErrorFormat, id)
		}
		command := func(spec execution.ChoreographyTaskSpec) execution.ChoreographyTaskSpec {
			task := known[spec.Task]
			delete(known, spec.Task)
			spec.Budget = execution.ChoreographyBudgetBuild
			spec.NeedsPreparedInput = choreographyNeedsPreparedInputState
			spec.Weight = rel.Pkg.BuildWeight
			spec.Placement = task.Placement
			spec.Platforms = slices.Clone(task.Platforms)
			spec.EligibleNodes = execution.EligibleChoreographyNodes(execution.ChoreographyEligibleNodeOptions{
				Roster: roster, Platforms: task.Platforms, Placement: task.Placement, Weight: spec.Weight,
			})
			return spec
		}
		count := 0
		if rel.Pkg.Space != nil && options.Script != "" {
			members, err := rel.Pkg.Space.RunScriptGroup(options.Script)
			if err != nil {
				return nil, nil, err
			}
			count = len(members)
		}
		if count == 0 {
			specs = append(specs, command(base))
			continue
		}
		mode := model.SettleAll
		for _, candidate := range []string{model.SettleAny, model.SettleRace} {
			if _, ok := known[execution.SettledSweepMemberID(name, 0, candidate)]; ok {
				mode = candidate
				break
			}
		}
		for index := range count {
			leaf := base
			leaf.Task = execution.SettledSweepMemberID(name, index, mode)
			leaf.Package = leaf.Task
			if _, exists := known[leaf.Task]; !exists {
				return nil, nil, fmt.Errorf(choreographyInvalidSweepTaskErrorText)
			}
			specs = append(specs, command(leaf))
		}
		// Downstream edges depend on one signed executor decision. The
		// executor, never a worker, observes the deciding terminal prefix.
		delete(known, id)
		base.ExecutorOwned = true
		base.Placement = execution.PlacementOrchestrator
		base.Weight = 1
		base.Budget = execution.ChoreographyBudgetBuild
		for _, node := range roster {
			if node.First {
				base.EligibleNodes = []string{node.Name}
			}
		}
		specs = append(specs, base)
	}
	if len(known) != choreographyNoEntriesCount {
		return nil, nil, fmt.Errorf(choreographyUncoveredSweepTaskErrorText)
	}
	return specs, []execution.ChoreographyRuntimeBudget{{
		Name: execution.ChoreographyBudgetBuild, Capacity: buildCapacity,
	}}, nil
}

// sweepReservationDrafts names the command tasks whose reservation roots the
// first node can write while it waits for the probe replies. The roster only
// decides which nodes may run a task, never a root, so the first node alone
// stands in for it here; graph initialization checks every root written
// ahead, and every inert ref pushed ahead, against the one the fixed graph
// needs, and refuses the run before the roster where one differs or is
// missing.
func (a *App) sweepReservationDrafts(coordinator *execution.Coordinator, work *scriptWork,
	covered []string) []execution.ChoreographyReservationDraft {
	if len(covered) == choreographyNoEntriesCount {
		return nil
	}
	specs, _, err := sweepChoreographySpecs(sweepChoreographySpecOptions{
		Script: work.name,
		Plan:   work.pl, Covered: covered, Tasks: work.tasks,
		Roster:        []execution.ChoreographyRuntimeNode{{Name: coordinator.Local.Name, First: true}},
		BuildCapacity: a.cfg.BuildConcurrency,
	})
	if err != nil {
		if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(sweepReservationsSkippedMessage,
				logger.Err(err),
			)
		}
		return nil
	}
	applyChoreographyRetrySafety(specs, coordinator.JoinPolicy.RetryAfterUncertainAttempt)
	applyChoreographyAttemptLimit(specs, coordinator.JoinPolicy)
	return choreographyReservationDrafts(specs)
}

// choreographyReservationDrafts names the reservation root of every task of
// specs that gets a branch: the command tasks, and no virtual gate.
func choreographyReservationDrafts(specs []execution.ChoreographyTaskSpec) []execution.ChoreographyReservationDraft {
	drafts := make([]execution.ChoreographyReservationDraft, choreographyNoEntriesCount, len(specs))
	for _, spec := range specs {
		if spec.Virtual {
			continue
		}
		drafts = append(drafts, execution.ChoreographyReservationDraft{Task: spec.Task, Kind: spec.Kind,
			MaxAttempts: spec.EffectiveMaxAttempts()})
	}
	return drafts
}

func (p *peerSweepPlan) interpretedSweepSpecs(
	roster execution.ChoreographyRuntimeRoster) ([]execution.ChoreographyTaskSpec, error) {
	if p == nil || p.app == nil || p.app.cfg == nil {
		return nil, fmt.Errorf(choreographyIncompletePeerSweepPlanErrorText)
	}
	specs, budgets, err := sweepChoreographySpecs(sweepChoreographySpecOptions{
		Script:        p.name,
		Plan:          p.plan,
		Covered:       p.covered,
		Tasks:         p.tasks,
		Roster:        roster.Nodes,
		BuildCapacity: p.app.cfg.BuildConcurrency,
	})
	if err != nil {
		return nil, err
	}
	if !slices.Equal(budgets, roster.Budgets) {
		return nil, fmt.Errorf(choreographyRetainedSweepBudgetMismatchErrorText)
	}
	return specs, nil
}
