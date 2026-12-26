// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

const (
	// sourceLocationPrefix marks an announced location that serves a bonded job's source commit under
	// sourceMirrorRefPrefix + the job ID. A juror fetches only that ref and only the commit the job's offer names.
	sourceLocationPrefix  = "dispat-source:"
	sourceMirrorRefPrefix = "refs/dispat/sources/"
	// maximumSourceMirrors bounds how many announced mirrors a juror tries, newest first, each within gitDeadline.
	maximumSourceMirrors = 8
	httpsScheme          = "https"
	sourceMirrorError    = "miner.sourceMirror must be an HTTPS Git URL without embedded credentials"
	// Values: the commit the mirror serves, the commit the offer names.
	mirroredSourceFormat = "the mirrored source is commit %s, not the offer's %s"
)

// ValidateSourceMirror accepts an HTTPS Git URL a juror can fetch without credentials.
func ValidateSourceMirror(raw string) error {
	if err := ValidateURL(raw); err != nil {
		return errors.New(sourceMirrorError)
	}
	if u, err := url.Parse(raw); err != nil || u.Scheme != httpsScheme {
		return errors.New(sourceMirrorError)
	}
	return nil
}

func sourceLocation(mirror string) string { return sourceLocationPrefix + mirror }

// sourceMirrors are the HTTPS mirrors among announced locations, newest first, without repeats, at most
// maximumSourceMirrors of them.
func sourceMirrors(locations []string) []string {
	var mirrors []string
	for i := len(locations) - 1; i >= 0 && len(mirrors) < maximumSourceMirrors; i-- {
		mirror, ok := strings.CutPrefix(locations[i], sourceLocationPrefix)
		if !ok || ValidateSourceMirror(mirror) != nil || slices.Contains(mirrors, mirror) {
			continue
		}
		mirrors = append(mirrors, mirror)
	}
	return mirrors
}

// mirrorSource pushes the job's source commit, with its history, to the miner's mirror under the job's ref, so the
// jury can fetch it when the client withholds its repository.
func (m *mailbox) mirrorSource(ctx context.Context, mirror, source, jobID string) error {
	if _, err := m.git(ctx, nil, "fetch", "--no-tags", "--unshallow", m.source, source); err != nil {
		return err
	}
	_, err := m.git(ctx, nil, "push", "--quiet", "--force", mirror, source+":"+sourceMirrorRefPrefix+canonicalJobID(jobID))
	return err
}

// materializeFrom checks out the source commit from the project's repository, or else from the first mirror that
// serves exactly that commit under the job's ref: git verifies every object it fetches against its ID, and the
// fetched commit must be the offer's.
func (m *mailbox) materializeFrom(ctx context.Context, source, jobID string, mirrors []string) (string, error) {
	if !objectID.MatchString(source) {
		return "", errors.New(invalidSourceObjectError)
	}
	_, err := m.git(ctx, nil, "fetch", "--no-tags", "--depth=1", m.source, source)
	failures := []error{err}
	for _, mirror := range mirrors {
		if err == nil {
			break
		}
		err = m.fetchMirrored(ctx, mirror, source, jobID)
		failures = append(failures, err)
	}
	if err != nil {
		return "", errors.Join(failures...)
	}
	return m.checkout(ctx, source)
}

func (m *mailbox) fetchMirrored(ctx context.Context, mirror, source, jobID string) error {
	if _, err := m.git(ctx, nil, "fetch", "--no-tags", "--depth=1", mirror, sourceMirrorRefPrefix+jobID); err != nil {
		return err
	}
	fetched, err := m.git(ctx, nil, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return err
	}
	if fetched = strings.TrimSpace(fetched); fetched != source {
		return fmt.Errorf(mirroredSourceFormat, fetched, source)
	}
	return nil
}
