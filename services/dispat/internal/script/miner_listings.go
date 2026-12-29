// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var listingEntryKey = regexp.MustCompile(`^DISPAT_(WORKSPACE_[A-Z0-9_]+_(NAME|VERSION|CHANNEL|RELEASING)|UPDATED_[A-Z0-9_]+_(NAME|SPACE|OLD_VERSION|NEW_VERSION|CHANNEL|TAG))$`)

// MinerListings contains only the data from the four signed listing families.
type MinerListings struct {
	entries []dockerVariable
}

// NewMinerListings checks the wire ordering and permits only listing fields.
func NewMinerListings(listings []string) (MinerListings, error) {
	var result MinerListings
	previous := ""
	for _, entry := range listings {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key <= previous || !isListingKey(key) || !utf8.ValidString(entry) || strings.ContainsRune(entry, 0) {
			return MinerListings{}, errors.New("invalid signed mining listing")
		}
		result.entries = append(result.entries, dockerVariable{name: key, value: value})
		previous = key
	}
	return result, nil
}

// SetMinerListings attaches verified v2 listing data separately from task env.
func (r *DockerRuntime) SetMinerListings(listings MinerListings) {
	r.minerListings = listings
}

func (listings MinerListings) has(key string) bool {
	_, ok := slices.BinarySearchFunc(listings.entries, key, func(pair dockerVariable, name string) int {
		return strings.Compare(pair.name, name)
	})
	return ok
}

func isListingKey(key string) bool {
	switch key {
	case "DISPAT_PACKAGE", "DISPAT_SPACE", "DISPAT_OLD_VERSION", "DISPAT_STABLE_BASELINE",
		"DISPAT_NEW_VERSION", "DISPAT_BUMP", "DISPAT_TAG", "DISPAT_CHANNEL", "DISPAT_OLD_CHANNEL",
		"DISPAT_IS_PRERELEASE", "DISPAT_SEMVER_TAG", "DISPAT_VERSION", "DISPAT_MAJOR", "DISPAT_MINOR",
		"DISPAT_PATCH", "DISPAT_TAG_VERSION", "DISPAT_BASELINE", "DISPAT_GROUP", "DISPAT_COUNTER",
		"DISPAT_OLD_COUNTER", "DISPAT_STAGE", "DISPAT_BREAKING_CHANGES", "DISPAT_FEATURES", "DISPAT_FIXES",
		"DISPAT_DEPENDENCIES", "DISPAT_WORKSPACE_PACKAGES", "DISPAT_UPDATED_PACKAGES":
		return true
	default:
		return listingEntryKey.MatchString(key)
	}
}
