// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// Copying the objects a set of commits needs from one object store into
// another on the same machine, without pack-objects, unpack-objects or
// index-pack.
//
// The copy is a walk from the tips that stops at every object the
// destination already holds, as a push stops at what the receiving side
// advertises. Every object read is hashed and refused unless it hashes to
// its own name, because the receiving side of a push or a fetch recomputes
// every hash and a store another node writes into is not trusted to be
// intact. The objects are written through the destination's loose object
// writer, under that store's own gates, referenced objects first: a blob
// before its tree, a tree before its commit, a parent before its child. So
// an object the destination holds always has its closure there too, which is
// what lets the next walk stop at it. A copy that grows past its ceilings,
// meets an object it does not carry (a tag, a gitlink, a link) or that the
// writer declines is left to the git transport before or between writes;
// everything written by then is a complete closure nothing names yet.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

const (
	// localObjectCopyMaximumCount and localObjectCopyMaximumBytes bound one
	// copy. Coordination messages are a handful of small objects; a copy
	// beyond them, such as a large build output set, is left to the
	// transport, which streams a pack instead of holding objects in memory.
	localObjectCopyMaximumCount = 1024
	localObjectCopyMaximumBytes = 8 << 20
	// localObjectCopyBatchCount is how many objects one presence check asks
	// the destination about in one exchange with its reader.
	localObjectCopyBatchCount = 32
	// localObjectCopyMessageKind names the copied objects in the writer's
	// trace lines.
	localObjectCopyMessageKind = "closure copy"

	localObjectCopyCommitTreePrefix   = "tree "
	localObjectCopyCommitParentPrefix = "parent "
	localObjectCopyHeaderEnd          = "\n\n"

	localObjectCopyFormatReasonFormat   = "the stores hash objects with %s and %s"
	localObjectCopySourceReasonFormat   = "this checkout does not hold the object %s"
	localObjectCopyCeilingReasonFormat  = "the objects to copy exceed %d objects or %d bytes"
	localObjectCopyTypeReasonFormat     = "the object %s is a %s, which is left to the transport"
	localObjectCopyEntryReasonFormat    = "the tree %s holds an entry of mode %s, which is left to the transport"
	localObjectCopyHashErrorFormat      = "%w: the object %s read from %s does not hash to its name"
	localObjectCopyCommitErrorFormat    = "gitx: the commit %s read from %s is malformed"
	localObjectCopyReadErrorFormat      = "gitx: reading the objects to copy from %s: %w"
	localObjectCopyPresenceErrorFormat  = "gitx: asking %s which objects it holds: %w"
	localObjectCopyDeclinedErrorFormat  = "%w: %s"
	localObjectCopyReaderSizeError      = "gitx: the object %s is %d bytes, at most %d are copied: %w"
	localObjectCopyReaderContentError   = "gitx: reading the %d bytes of %s: %w"
	localObjectCopyReaderTerminatorText = "gitx: the object %s has no terminating newline"
)

// errLocalCopyDeclined is a copy this file does not make: nothing the
// operation depends on was written, and the transport takes over.
var errLocalCopyDeclined = errors.New("gitx: the objects are left to the git transport")

// localObjectCopy copies object closures from source into destination.
type localObjectCopy struct {
	source      *LocalGitx
	destination *LocalGitx
}

// copiedObject is one object to write, with what it names.
type copiedObject struct {
	object  transportObject
	entries []TreeEntry
	parents []string
	// references are the objects this one names: a commit's tree and
	// parents, a tree's entries.
	references []string
}

// copyClosures makes every object the tips need present in the destination.
func (c localObjectCopy) copyClosures(ctx context.Context, tips []string) error {
	format, err := c.resolveFormat(ctx)
	if err != nil {
		return err
	}
	writer := c.destination.preferredObjectWriter(ctx)
	if declined, isDeclined := writer.(declinedObjectWriter); isDeclined {
		return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined, declined.reason)
	}
	if err := c.requireSourceTips(ctx, tips); err != nil {
		return err
	}
	collected, err := c.collect(ctx, format, tips)
	if err != nil {
		return err
	}
	for _, layer := range orderCopiedLayers(collected) {
		request := transportObjectWrite{kind: localObjectCopyMessageKind, format: format}
		for _, object := range layer {
			request.objects = append(request.objects, object.object)
			request.entries = append(request.entries, object.entries...)
			request.parents = append(request.parents, object.parents...)
		}
		err := writer.writeObjects(ctx, request)
		if errors.Is(err, errObjectWriteLeftToGit) {
			return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined, err)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// requireSourceTips declines a copy whose tips this checkout does not hold,
// even when the destination does: git pushes only what it holds, and a push
// of an object this checkout lost fails rather than finding a copy another
// attempt left in the destination.
func (c localObjectCopy) requireSourceTips(ctx context.Context, tips []string) error {
	types, err := c.source.readObjectTypes(ctx, tips)
	if err != nil {
		return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined, err)
	}
	for index, objectType := range types {
		if objectType == transportAbsentObjectText {
			return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
				fmt.Sprintf(localObjectCopySourceReasonFormat, tips[index]))
		}
	}
	return nil
}

func (c localObjectCopy) resolveFormat(ctx context.Context) (string, error) {
	sourceFormat, err := c.source.resolveObjectFormat(ctx)
	if err != nil {
		return "", err
	}
	destinationFormat, err := c.destination.resolveObjectFormat(ctx)
	if err != nil {
		return "", err
	}
	if sourceFormat != destinationFormat {
		return "", fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
			fmt.Sprintf(localObjectCopyFormatReasonFormat, sourceFormat, destinationFormat))
	}
	return sourceFormat, nil
}

// collect walks from the tips and answers every object the destination
// lacks, each read from the source and checked against its name.
func (c localObjectCopy) collect(ctx context.Context, format string, tips []string) (map[string]*copiedObject, error) {
	collected := make(map[string]*copiedObject)
	seen := make(map[string]bool, len(tips))
	var frontier []string
	for _, tip := range tips {
		if !seen[tip] {
			seen[tip] = true
			frontier = append(frontier, tip)
		}
	}
	totalBytes := 0
	for len(frontier) > 0 {
		batch := frontier[:min(len(frontier), localObjectCopyBatchCount)]
		frontier = frontier[len(batch):]
		missing, err := c.findMissing(ctx, batch)
		if err != nil {
			return nil, err
		}
		if len(collected)+len(missing) > localObjectCopyMaximumCount {
			return nil, c.declineCeiling()
		}
		objects, err := c.read(ctx, format, missing, localObjectCopyMaximumBytes-totalBytes)
		if err != nil {
			return nil, err
		}
		for _, object := range objects {
			totalBytes += len(object.object.content)
			collected[object.object.oid] = object
			for _, reference := range object.references {
				if !seen[reference] {
					seen[reference] = true
					frontier = append(frontier, reference)
				}
			}
		}
	}
	return collected, nil
}

func (c localObjectCopy) declineCeiling() error {
	return fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
		fmt.Sprintf(localObjectCopyCeilingReasonFormat, localObjectCopyMaximumCount, localObjectCopyMaximumBytes))
}

// findMissing answers the objects of batch the destination does not hold.
func (c localObjectCopy) findMissing(ctx context.Context, batch []string) ([]string, error) {
	types, err := c.destination.readObjectTypes(ctx, batch)
	if errors.Is(err, ErrTransportLimit) {
		return nil, fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined, err)
	}
	if err != nil {
		return nil, fmt.Errorf(localObjectCopyPresenceErrorFormat, c.destination.Dir, err)
	}
	var missing []string
	for index, objectType := range types {
		if objectType == transportAbsentObjectText {
			missing = append(missing, batch[index])
		}
	}
	return missing, nil
}

// read reads the objects whole from the source, within the bytes the copy
// has left, refuses one that does not hash to its name, and parses what each
// one names.
func (c localObjectCopy) read(ctx context.Context, format string, oids []string, remainingBytes int) ([]*copiedObject, error) {
	if len(oids) == 0 {
		return nil, nil
	}
	var read []transportObject
	err := c.source.UseObjectReader(ctx, func(reader *ObjectReader) error {
		read = read[:0]
		remaining := int64(remainingBytes)
		for _, oid := range oids {
			kind, content, err := reader.readWholeObject(oid, remaining)
			if err != nil {
				return err
			}
			remaining -= int64(len(content))
			read = append(read, transportObject{kind: kind, oid: oid, content: content})
		}
		return nil
	})
	if errors.Is(err, ErrTransportLimit) {
		return nil, c.declineCeiling()
	}
	if err != nil {
		return nil, fmt.Errorf(localObjectCopyReadErrorFormat, c.source.Dir, err)
	}
	objects := make([]*copiedObject, 0, len(read))
	for _, object := range read {
		if formatObjectID(format, object.kind, object.content) != object.oid {
			return nil, fmt.Errorf(localObjectCopyHashErrorFormat, errLocalCopyCorrupt, object.oid, c.source.Dir)
		}
		parsed, err := c.parse(object.oid, object.kind, object.content)
		if err != nil {
			return nil, err
		}
		objects = append(objects, parsed)
	}
	return objects, nil
}

// parse answers what one object names, and declines a kind of object the
// copy does not carry.
func (c localObjectCopy) parse(oid, kind string, content []byte) (*copiedObject, error) {
	object := &copiedObject{object: transportObject{kind: kind, oid: oid, content: content}}
	switch kind {
	case transportBlobObjectTypeName:
		return object, nil
	case transportCommitObjectTypeName:
		tree, parents, err := parseCopiedCommit(content)
		if err != nil {
			return nil, fmt.Errorf(localObjectCopyCommitErrorFormat, oid, c.source.Dir)
		}
		object.parents = parents
		object.references = append([]string{tree}, parents...)
		return object, nil
	case transportTreeObjectTypeName:
		entries, err := parseTreeObject(oid, content)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if _, isPlain := findPlainEntryType(entry.Mode); !isPlain {
				return nil, fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
					fmt.Sprintf(localObjectCopyEntryReasonFormat, oid, entry.Mode))
			}
			object.references = append(object.references, entry.OID)
		}
		object.entries = entries
		return object, nil
	}
	return nil, fmt.Errorf(localObjectCopyDeclinedErrorFormat, errLocalCopyDeclined,
		fmt.Sprintf(localObjectCopyTypeReasonFormat, oid, kind))
}

// parseCopiedCommit reads a commit's tree and parents from its header.
func parseCopiedCommit(content []byte) (string, []string, error) {
	header, _, _ := bytes.Cut(content, []byte(localObjectCopyHeaderEnd))
	tree := ""
	var parents []string
	for line := range strings.Lines(string(header)) {
		line = strings.TrimSuffix(line, transportObjectLineSeparatorText)
		if value, isTree := strings.CutPrefix(line, localObjectCopyCommitTreePrefix); isTree && tree == "" {
			tree = value
			continue
		}
		if value, isParent := strings.CutPrefix(line, localObjectCopyCommitParentPrefix); isParent {
			parents = append(parents, value)
		}
	}
	if !transportOID(tree) || slices.ContainsFunc(parents, func(parent string) bool { return !transportOID(parent) }) {
		return "", nil, errors.New("malformed commit header")
	}
	return tree, parents, nil
}

// orderCopiedLayers groups the collected objects so that each layer names
// only objects of earlier layers or objects the destination already holds:
// writing the layers in order never leaves an object without its closure.
func orderCopiedLayers(collected map[string]*copiedObject) [][]*copiedObject {
	depths := make(map[string]int, len(collected))
	var resolveDepth func(oid string) int
	resolveDepth = func(oid string) int {
		if depth, isKnown := depths[oid]; isKnown {
			return depth
		}
		depth := 0
		for _, reference := range collected[oid].references {
			if _, isCollected := collected[reference]; isCollected {
				depth = max(depth, resolveDepth(reference)+1)
			}
		}
		depths[oid] = depth
		return depth
	}
	oids := make([]string, 0, len(collected))
	for oid := range collected {
		oids = append(oids, oid)
	}
	slices.Sort(oids)
	var layers [][]*copiedObject
	for _, oid := range oids {
		depth := resolveDepth(oid)
		for len(layers) <= depth {
			layers = append(layers, nil)
		}
		layers[depth] = append(layers[depth], collected[oid])
	}
	return layers
}

// readWholeObject reads one object of any type, refusing one larger than
// maxBytes before a byte of it is read. A missing object is ErrObjectMissing
// and leaves the reader at an object boundary.
func (r *ObjectReader) readWholeObject(oid string, maxBytes int64) (string, []byte, error) {
	if r.isBroken {
		return "", nil, fmt.Errorf("gitx: the object reader stopped at an earlier object: %w", ErrTransportLimit)
	}
	kind, size, err := r.requestAnyType(oid)
	if err != nil {
		return "", nil, err
	}
	if size > maxBytes {
		r.isBroken = true
		return "", nil, fmt.Errorf(localObjectCopyReaderSizeError, oid, size, maxBytes, ErrTransportLimit)
	}
	content := make([]byte, size)
	if _, err := io.ReadFull(r.stdout, content); err != nil {
		r.isBroken = true
		return "", nil, fmt.Errorf(localObjectCopyReaderContentError, size, oid, err)
	}
	ending, err := r.stdout.ReadByte()
	if err != nil || ending != transportObjectHeaderLineDelimiterByte {
		r.isBroken = true
		return "", nil, fmt.Errorf(localObjectCopyReaderTerminatorText, oid)
	}
	return kind, content, nil
}
