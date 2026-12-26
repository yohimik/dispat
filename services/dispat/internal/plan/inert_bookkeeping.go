// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import "path/filepath"

const (
	inertUnitPrefix  = "unit resolved to no package and is inert: "
	inertFleetAdvice = ". This commit only moved fleet links. Set nonPackageScopes: [release, links] in this repository and use chore(links): follow sdk for future moves."
	gitmodulesPath   = ".gitmodules"
)

func (cp *computation) inertUnitMessage(rec *commitRec, header string, isScoped bool) string {
	message := inertUnitPrefix + header
	if isScoped || !cp.isFleetPointerMove(rec) {
		return message
	}
	return message + inertFleetAdvice
}

func (cp *computation) isFleetPointerMove(rec *commitRec) bool {
	history, known := cp.history(rec.repository)
	if !known {
		return false
	}
	var hasPointer bool
	for _, file := range rec.commit.Files {
		path := filepath.ToSlash(file)
		if path == gitmodulesPath {
			continue
		}
		if !cp.isLinkPath(rec.repository, path) && !(history.Control && cp.isControlPointer(path)) {
			return false
		}
		hasPointer = true
	}
	return hasPointer
}

func (cp *computation) isControlPointer(path string) bool {
	for _, source := range cp.histories {
		if !source.Control && source.Path != "" && filepath.ToSlash(source.Path) == path {
			return true
		}
	}
	return false
}
