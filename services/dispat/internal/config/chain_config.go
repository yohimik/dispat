// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

import (
	"fmt"
	"strings"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
)

type chainSelector struct {
	backend string
	sonic   public.SonicConfig
}

func chainSelectorFields(dst *chainSelector) fields {
	table := sonicConfigFields(&dst.sonic)
	table["backend"] = str(&dst.backend)
	return table
}

// chainSelectors aliases the written spelling to the existing Sonic selection before validation.
// Both spellings take the same path through network validation, defaults, and --network.
func chainSelectors(dst **public.SonicConfig) (setter, setter) {
	var written string
	set := func(spelling string, decode setter) setter {
		return func(value any, at string) error {
			if written != "" && written != spelling {
				block := at
				if last := strings.LastIndex(at, keyDelim); last >= 0 {
					block = at[:last]
				}
				return fmt.Errorf("%s cannot combine sonic and chain", block)
			}
			written = spelling
			return decode(value, at)
		}
	}
	legacy := set("sonic", obj(dst, sonicConfigFields))
	neutral := set("chain", func(value any, at string) error {
		var chain *chainSelector
		if err := obj(&chain, chainSelectorFields)(value, at); err != nil {
			return err
		}
		if chain == nil || chain.backend == "" {
			return fmt.Errorf("%s.backend is required", at)
		}
		if chain.backend != chainprofile.Sonic {
			return fmt.Errorf("%s.backend %q is unsupported", at, chain.backend)
		}
		*dst = &chain.sonic
		return nil
	})
	return legacy, neutral
}
