// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	manifestCacheSize = maximumSlots
	maxImageBytes     = 4096
	manifestMismatch  = "miner Docker platform manifest does not match the signed offer"
)

type manifestLookup struct {
	done   chan struct{}
	digest string
	err    error
}

// The signed input is pinned by digest. Only successful resolutions survive
// a lookup. The service bounds retained keys even across unrelated projects.
type manifestCache struct {
	mu      sync.Mutex
	entries map[string]*manifestLookup
}

// A worker can have at most maximumSlots lookups in progress. Never
// evict a running lookup while another shard may be waiting for it.
func (c *manifestCache) acquire(image string) (*manifestLookup, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if lookup := c.entries[image]; lookup != nil {
		return lookup, false
	}
	if c.entries == nil {
		c.entries = make(map[string]*manifestLookup)
	}
	if len(c.entries) >= manifestCacheSize {
		for key, entry := range c.entries {
			select {
			case <-entry.done:
				delete(c.entries, key)
			default:
				continue
			}
			break
		}
	}
	lookup := &manifestLookup{done: make(chan struct{})}
	c.entries[image] = lookup
	return lookup, true
}

func (c *manifestCache) verify(ctx context.Context, job Work) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(job.Image) > maxImageBytes {
		return errors.New(invalidSourceError)
	}
	lookup, owner := c.acquire(job.Image)
	if owner {
		lookup.digest, lookup.err = script.ResolveMinerManifest(ctx, job.Image)
		c.mu.Lock()
		if lookup.err != nil {
			delete(c.entries, job.Image)
		}
		close(lookup.done)
		c.mu.Unlock()
	} else {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-lookup.done:
		}
	}
	if lookup.err != nil {
		return lookup.err
	}
	if job.Manifest != lookup.digest {
		return errors.New(manifestMismatch)
	}
	return nil
}
