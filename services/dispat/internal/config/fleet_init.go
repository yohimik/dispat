// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

// FleetLinksInitCommand is the command that initializes every link of a linked
// fleet at its branch tip, from whichever repository it runs in. The
// diagnostics that meet a fleet checkout which is incomplete or behind name
// it as their remedy, so it is spelled once.
const FleetLinksInitCommand = "dispat compute --init"
