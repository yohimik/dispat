package config

// Where an edit lands when the document itself is a `$ref`.
//
// The kit loader follows a reference at the root of a document the way it
// follows one under a key. For a key a referenced file holds, that is the
// documented rule: the write goes to the file that holds the key. For a key no
// referenced file holds, dispat creates it beside the reference, in the file
// the user named, because a referenced file may be shared by other
// repositories. A key held by one file of a `$ref` list is written beside the
// reference too, as dispat always did; only a key several of those files hold
// is refused as merged.

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	noEntries                = 0
	firstKeyIndex            = 0
	emptyRefTargetName       = ""
	singleRootRefTargetCount = 1
	noHoldingTargetCount     = 0
	singleHoldingTargetCount = 1
)

// isEditBesideRootRef answers whether an edit of keyPath stays in the file at
// path, beside a `$ref` its document is. Anything it cannot read is left to
// the loader, which reports it.
func isEditBesideRootRef(path string, keyPath []string) bool {
	if len(keyPath) == noEntries {
		return false
	}
	targets, isRootRef := readRootRefTargets(path, keyPath[firstKeyIndex])
	if !isRootRef {
		return false
	}
	holding, isReadable := countHoldingTargets(targets, keyPath[firstKeyIndex])
	if !isReadable {
		return false
	}
	if holding == noHoldingTargetCount {
		return true
	}
	return len(targets) > singleRootRefTargetCount && holding == singleHoldingTargetCount
}

// readRootRefTargets returns the files the document's own `$ref` names, when
// the document is a reference and does not write key beside it.
func readRootRefTargets(path, key string) ([]string, bool) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	parse, ok := loader.Options().Dependencies.Formats[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return nil, false
	}
	doc, err := parse(content)
	if err != nil {
		return nil, false
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, false
	}
	if _, isBeside := lookupFold(root, key); isBeside {
		return nil, false
	}
	names, ok := refTargetNames(root[refKey])
	if !ok {
		return nil, false
	}
	targets := make([]string, 0, len(names))
	for _, name := range names {
		targets = append(targets, refTargetPath(path, name))
	}
	return targets, true
}

func refTargetNames(value any) ([]string, bool) {
	if name, ok := value.(string); ok {
		return []string{name}, strings.TrimSpace(name) != emptyRefTargetName
	}
	list, ok := value.([]any)
	if !ok || len(list) == noEntries {
		return nil, false
	}
	names := make([]string, 0, len(list))
	for _, entry := range list {
		name, ok := entry.(string)
		if !ok || strings.TrimSpace(name) == emptyRefTargetName {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

// refTargetPath resolves a reference against the file that wrote it, as the
// loader does.
func refTargetPath(path, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(filepath.Dir(path), name)
}

func countHoldingTargets(targets []string, key string) (int, bool) {
	holding := noHoldingTargetCount
	for _, target := range targets {
		parsed, err := readTree(target)
		if err != nil {
			return noHoldingTargetCount, false
		}
		if _, isHeld := lookupFold(parsed.Root, key); isHeld {
			holding++
		}
	}
	return holding, true
}
