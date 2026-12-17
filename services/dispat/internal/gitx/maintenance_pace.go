// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"path/filepath"
	"sync"
	"time"
)

// automaticMaintenancePacedText is the trace line of a fetch that runs
// without automatic maintenance because its repository ran it within the
// pace interval.
const automaticMaintenancePacedText = "the fetch runs without automatic maintenance: the repository ran it " +
	"within the pace interval"

const (
	// automaticMaintenancePaceSeconds is how often one repository's fetches
	// may run Git's automatic maintenance in this process.
	automaticMaintenancePaceSeconds = 60
)

// automaticMaintenanceOffOptions turn automatic maintenance off for one
// invocation. Repository configuration is not touched.
var automaticMaintenanceOffOptions = []string{"-c", "maintenance.auto=false", "-c", "gc.auto=0"}

// automaticMaintenancePacer lets one fetch per repository and pace interval
// run Git's automatic maintenance; the others skip it.
//
// Maintenance stays attached to the fetch (see newCommand), and attached
// maintenance never writes the gc.log that stops a detached one from
// retrying. A coordinating checkout writes many objects that it pushes but
// never references itself; they stay loose until they are two weeks old.
// Once there are more than gc.auto of them, every fetch ran gc, which
// repacked and pruned without lowering the count: in a 512-task run, 127
// prunes in 30 s and fetches growing from 6 to 155 ms. Pacing keeps the
// maintenance an operator configured, attached, at most once a minute.
type automaticMaintenancePacer struct {
	mu   sync.Mutex
	now  func() time.Time
	last map[string]time.Time
}

func newAutomaticMaintenancePacer(now func() time.Time) *automaticMaintenancePacer {
	return &automaticMaintenancePacer{now: now, last: make(map[string]time.Time)}
}

var automaticMaintenance = newAutomaticMaintenancePacer(time.Now)

// isDue answers whether a fetch in dir may run automatic maintenance now,
// and if so counts this one as the interval's run.
func (p *automaticMaintenancePacer) isDue(dir string) bool {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if last, found := p.last[dir]; found && p.isWithinPace(now, last) {
		return false
	}
	p.forgetElapsed(now)
	p.last[dir] = now
	return true
}

func (p *automaticMaintenancePacer) isWithinPace(now, last time.Time) bool {
	return now.Sub(last) < automaticMaintenancePaceSeconds*time.Second
}

// forgetElapsed drops every repository whose interval has passed. An elapsed
// entry decides nothing, and a node that fetches into one checkout per task
// would otherwise keep one entry per checkout for as long as it runs.
func (p *automaticMaintenancePacer) forgetElapsed(now time.Time) {
	for dir, last := range p.last {
		if !p.isWithinPace(now, last) {
			delete(p.last, dir)
		}
	}
}

// maintenanceOptions are the options one invocation adds to pace automatic
// maintenance: none, except for a fetch whose repository already ran it
// within the pace interval.
func (p *automaticMaintenancePacer) maintenanceOptions(dir string, args []string) []string {
	if len(args) == 0 || args[0] != gitFetchCommandName || p.isDue(dir) {
		return nil
	}
	return automaticMaintenanceOffOptions
}
