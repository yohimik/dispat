// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/rs/zerolog"
	"github.com/yohimik/kit/pkg/logger"
)

// The objects of one signed message are written by one of two writers. The
// loose object writer (loose_object_writer.go) writes them from this process
// and costs no git process. It writes only what it can prove git would write
// the same way, and leaves everything else, before it wrote anything, to
// `git unpack-objects`, which then writes or refuses the message itself.
const (
	transportUnpackObjectsCommandName  = "unpack-objects"
	transportQuietFlag                 = "-q"
	transportStrictFlag                = "--strict"
	transportConfigurationOverrideFlag = "-c"
	transportMessageWriteErrorFormat   = "gitx: writing the transport message %s: %w"
	transportWriteLeftToGitLogMessage  = "transport objects are written by a git process"
	transportWriteKindLogField         = "kind"
	transportWriteStoreLogField        = "dir"
)

// errObjectWriteLeftToGit is the loose object writer declining a write it
// cannot prove right. Nothing was written, and git decides instead.
var errObjectWriteLeftToGit = errors.New("gitx: the write is left to git")

// transportObjectWrite is the objects of one message: every object after the
// ones it names, the entries of its trees, and the parents and trees of its
// commits.
type transportObjectWrite struct {
	kind    string
	format  string
	objects []transportObject
	entries []TreeEntry
	parents []string
	// trees are the trees its commits name; a message's own commit names a
	// tree of the message.
	trees []string
	// isCopy is a request of objects another store already holds, which the
	// transport would write without unpack-objects --strict, so the names of
	// their tree entries are not judged.
	isCopy bool
	// isSynced is a request whose objects, written or held, are synced to
	// disk with their folders before the write returns, as the pack git
	// would have kept for as many objects is.
	isSynced bool
	// layerEnds, when set, splits objects into layers that name only objects
	// of earlier layers or objects the store holds: the index after the last
	// object of each layer, in order. The objects of one layer may then be
	// written at once. Without it every object is a layer of its own.
	layerEnds []int
}

// transportObjectWritable stores the objects of one message, or refuses all
// of them when an entry or a parent is not in the store with its type.
type transportObjectWritable interface {
	writeObjects(ctx context.Context, request transportObjectWrite) error
}

// gitProcessObjectWriter hands the objects to one `git unpack-objects`.
type gitProcessObjectWriter struct {
	git *LocalGitx
}

func (w gitProcessObjectWriter) writeObjects(ctx context.Context, request transportObjectWrite) error {
	pack, err := formatTransportPack(request.format, request.objects)
	if err != nil {
		return err
	}
	stream := gitStream{stdin: bytes.NewReader(pack), env: []string{transportDisableReplacementEnvironmentValue}}
	if _, err := w.git.runStream(ctx, stream, transportConfigurationOverrideFlag,
		fmt.Sprintf(transportMessageConfigFormat, request.kind),
		transportUnpackObjectsCommandName, transportQuietFlag, transportStrictFlag); err != nil {
		return fmt.Errorf(transportMessageWriteErrorFormat, request.kind, err)
	}
	return nil
}

// fallbackObjectWriter asks preferred first and hands git what it declined.
type fallbackObjectWriter struct {
	preferred transportObjectWritable
	git       gitProcessObjectWriter
	log       zerolog.Logger
}

func (w fallbackObjectWriter) writeObjects(ctx context.Context, request transportObjectWrite) error {
	err := w.preferred.writeObjects(ctx, request)
	if !errors.Is(err, errObjectWriteLeftToGit) {
		return err
	}
	level := w.resolveDeclineLevel(err)
	if log := gitLogger(w.log, level); log.IsEnabled(level) {
		log.Log(level, transportWriteLeftToGitLogMessage,
			logger.Err(err),
			logger.Str(transportWriteStoreLogField, w.git.git.Dir),
			logger.Str(transportWriteKindLogField, request.kind),
		)
	}
	return w.git.writeObjects(ctx, request)
}

// resolveDeclineLevel is debug for a message git has to write and for the
// first time a store is left to git, and trace for each later message there.
func (w fallbackObjectWriter) resolveDeclineLevel(err error) logger.Level {
	if _, isStoreDeclined := w.preferred.(declinedObjectWriter); !isStoreDeclined {
		return logger.LevelDebug
	}
	return w.git.git.looseObjects.resolveDeclineLevel(err.Error())
}

// declinedObjectWriter is the preferred writer of a store whose objects only
// git may write: it declines every write for the store's reason.
type declinedObjectWriter struct {
	reason error
}

func (w declinedObjectWriter) writeObjects(context.Context, transportObjectWrite) error {
	return w.reason
}

// objectWriter is the writer of this store's message objects.
func (c *LocalGitx) objectWriter(ctx context.Context) transportObjectWritable {
	return fallbackObjectWriter{preferred: c.preferredObjectWriter(ctx), git: gitProcessObjectWriter{git: c}, log: c.Log}
}
