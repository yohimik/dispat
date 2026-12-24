// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"os"
	"sync"
)

const (
	// recentObjectsMaximumCount and recentObjectsMaximumBytes bound what a
	// handle keeps of the messages it wrote: the objects of the last few
	// dozen ledger transactions, which the next copies to a local remote read.
	recentObjectsMaximumCount = 1024
	recentObjectsMaximumBytes = 4 << 20
)

// recentObjects keeps the content of the objects this handle wrote as
// transport messages, oldest first, so that a copy of them into a local
// remote reads them from memory instead of asking the store's reader for
// each. It keeps nothing until the handle has a remote that is a repository
// on this machine (enable), since only a copy into one reads it.
//
// Memory answers an object only while its loose file is still in the store
// with the size it had once written, so an object the store has lost since
// (a prune) or whose file was cut short is read from the store as git push
// would read it, and found missing or corrupt. A file damaged without
// changing its size is the one case where memory answers and git push would
// refuse. A copy still hashes every object it reads, whichever way it read
// it, and refuses one that does not hash to its name. The LocalGitx it
// belongs to owns it.
type recentObjects struct {
	mu        sync.Mutex
	isEnabled bool
	objects   map[string]recentObject
	order     []string
	bytes     int
}

// recentObject is a kept object, the path of its loose file and the size
// that file had once written.
type recentObject struct {
	transportObject
	path string
	size int64
}

// enable makes remember keep objects from now on.
func (r *recentObjects) enable() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.isEnabled = true
}

// remember keeps the objects written as loose files whose paths formatPath
// answers, a copy of each, dropping the oldest past the bounds. An object
// with no loose file (the store held it already, in a pack) is not kept.
func (r *recentObjects) remember(formatPath func(oid string) string, objects ...transportObject) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.isEnabled {
		return
	}
	if r.objects == nil {
		r.objects = make(map[string]recentObject)
	}
	for _, object := range objects {
		if _, isKept := r.objects[object.oid]; isKept || len(object.content) > recentObjectsMaximumBytes {
			continue
		}
		path := formatPath(object.oid)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		object.content = bytes.Clone(object.content)
		r.objects[object.oid] = recentObject{transportObject: object, path: path, size: info.Size()}
		r.order = append(r.order, object.oid)
		r.bytes += len(object.content)
	}
	for len(r.order) > recentObjectsMaximumCount || r.bytes > recentObjectsMaximumBytes {
		oldest := r.order[0]
		r.order = r.order[1:]
		r.bytes -= len(r.objects[oldest].content)
		delete(r.objects, oldest)
	}
}

// load answers a kept object's type and content while its loose file is
// still in the store, a regular file with the size it had once written;
// isKept is false otherwise.
func (r *recentObjects) load(oid string) (string, []byte, bool) {
	r.mu.Lock()
	object, isKept := r.objects[oid]
	r.mu.Unlock()
	if !isKept {
		return "", nil, false
	}
	if info, err := os.Lstat(object.path); err != nil || !info.Mode().IsRegular() || info.Size() != object.size {
		return "", nil, false
	}
	return object.kind, object.content, true
}
