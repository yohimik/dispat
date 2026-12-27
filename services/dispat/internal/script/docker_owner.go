// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	taskMarkerLabel    = "io.dispat.task=v1"
	taskBootLabel      = "io.dispat.boot="
	taskNamespaceLabel = "io.dispat.pidns="
	taskPIDLabel       = "io.dispat.pid="
	taskNonceLabel     = "io.dispat.process="
	taskLabelFlag      = "--label"
	taskListFormat     = `[{{json .ID}},{{json (.Label "io.dispat.task")}},{{json (.Label "io.dispat.boot")}},{{json (.Label "io.dispat.pidns")}},{{json (.Label "io.dispat.pid")}},{{json (.Label "io.dispat.process")}}]`
	taskListCommand    = "ps"
	taskListAllFlag    = "--all"
	taskListFullFlag   = "--no-trunc"
	taskFilterFlag     = "--filter"
	taskMarkerFilter   = "label=" + taskMarkerLabel
	taskFormatFlag     = "--format"
	taskRemovalCommand = "rm"
	taskForceFlag      = "--force"
	taskOwnerVersion   = "v1"
	taskOwnerUnknown   = "unknown"
	taskOwnerPresent   = "present"
	taskOwnerDead      = "dead"
	taskOwnerForeign   = "foreign"
	taskOwnerInvalid   = "invalid"
	taskIDPattern      = "^[0-9a-f]{64}$"
	taskNoncePattern   = "^[0-9a-f]{32}$"
	taskPIDBits        = 31
	taskLineSeparator  = "\n"
	taskListComplete   = "listed Docker tasks for cleanup"
	taskListWarning    = "could not list Docker tasks for cleanup"
	taskRemovalWarning = "could not remove an abandoned Docker task"
	taskRemovalInfo    = "removed an abandoned Docker task"
	taskOwnerDebug     = "checked Docker task owner"
	taskContainerKey   = "container"
	taskPIDKey         = "ownerPID"
	taskVerdictKey     = "verdict"
)

const (
	taskIDIndex = iota
	taskMarkerIndex
	taskBootIndex
	taskNamespaceIndex
	taskPIDIndex
	taskNonceIndex
	taskColumnCount
)

var (
	taskIDExpression    = regexp.MustCompile(taskIDPattern)
	taskNonceExpression = regexp.MustCompile(taskNoncePattern)
	currentTaskOwner    = sync.OnceValue(newTaskOwner)
)

type taskOwner struct {
	boot, namespace, pid, nonce string
}

func newTaskOwner() taskOwner {
	boot, namespace := taskHost()
	var nonce [dockerNameBytes]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return taskOwner{}
	}
	return taskOwner{boot: boot, namespace: namespace, pid: strconv.Itoa(os.Getpid()), nonce: hex.EncodeToString(nonce[:])}
}

func (owner taskOwner) labels() []string {
	return []string{taskLabelFlag, taskMarkerLabel, taskLabelFlag, taskBootLabel + owner.boot, taskLabelFlag, taskNamespaceLabel + owner.namespace, taskLabelFlag, taskPIDLabel + owner.pid, taskLabelFlag, taskNonceLabel + owner.nonce}
}

type taskJudgment struct {
	id      string
	pid     int
	verdict string
}

func taskOwnerPID(value string) (int, bool) {
	pid, err := strconv.ParseUint(value, 10, taskPIDBits)
	return int(pid), err == nil && pid > 0 && strconv.FormatUint(pid, 10) == value
}

func (owner taskOwner) judge(row string) taskJudgment {
	var fields []string
	result := taskJudgment{verdict: taskOwnerInvalid}
	if json.Unmarshal([]byte(row), &fields) != nil || len(fields) != taskColumnCount || !taskIDExpression.MatchString(fields[taskIDIndex]) {
		return result
	}
	result.id = fields[taskIDIndex]
	pid, valid := taskOwnerPID(fields[taskPIDIndex])
	if !valid || fields[taskMarkerIndex] != taskOwnerVersion || !taskNonceExpression.MatchString(fields[taskNonceIndex]) {
		return result
	}
	result.pid = pid
	if fields[taskBootIndex] != owner.boot || fields[taskNamespaceIndex] != owner.namespace {
		result.verdict = taskOwnerForeign
		return result
	}
	result.verdict = taskProcessState(result.pid)
	return result
}

const dockerSweepShutdownSlack = time.Second

// Reserve time for dockerRun to close its pipes and for the process to resume
// after client shutdown.
func dockerTaskSweepContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, dockerCleanupTimeout-dockerWaitDelay-dockerSweepShutdownSlack)
}

func (r *DockerRuntime) sweepTasks(parent context.Context) {
	owner := currentTaskOwner()
	if owner.boot == "" || owner.namespace == "" {
		return
	}
	ctx, cancel := dockerTaskSweepContext(parent)
	defer cancel()
	r.sweepEnvironmentFiles(ctx, owner)
	var rows bytes.Buffer
	args := []string{taskListCommand, taskListAllFlag, taskListFullFlag, taskFilterFlag, taskMarkerFilter, taskFormatFlag, taskListFormat}
	started := time.Now()
	if err := dockerRun(ctx, args, dockerProcess{stdout: &rows, env: dockerClientEnvironment(os.Environ(), nil)}); err != nil {
		r.log.Warn(taskListWarning, logger.Duration(dockerDurationKey, time.Since(started)))
		return
	}
	if r.log.IsEnabled(logger.LevelDebug) {
		r.log.Debug(taskListComplete, logger.Duration(dockerDurationKey, time.Since(started)))
	}
	for row := range strings.SplitSeq(rows.String(), taskLineSeparator) {
		if ctx.Err() != nil {
			return
		}
		if row == "" {
			continue
		}
		candidate := owner.judge(row)
		id := logger.Str(taskContainerKey, candidate.id)
		if r.log.IsEnabled(logger.LevelDebug) {
			r.log.Debug(taskOwnerDebug, id, logger.Int(taskPIDKey, candidate.pid), logger.Str(taskVerdictKey, candidate.verdict))
		}
		if candidate.verdict != taskOwnerDead {
			continue
		}
		if err := dockerRun(ctx, []string{taskRemovalCommand, taskForceFlag, candidate.id}, dockerProcess{env: dockerClientEnvironment(os.Environ(), nil)}); err != nil {
			r.log.Warn(taskRemovalWarning, id, logger.Duration(dockerDurationKey, time.Since(started)))
			continue
		}
		r.log.Info(taskRemovalInfo, id)
	}
}
