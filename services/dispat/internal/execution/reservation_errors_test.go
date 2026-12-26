// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	reservationErrorsEndpoint = "https://git.example/coordination.git"
	reservationErrorsBranch   = "dispat/run/task"
	reservationErrorsOID      = "0123456789abcdef0123456789abcdef01234567"
	reservationErrorsForeign  = "89abcdef0123456789abcdef0123456789abcdef"
)

var reservationErrorsListing = errors.New("listing refused")

// reservationErrorsLister answers every remote listing with fixed heads.
type reservationErrorsLister struct {
	transportx
	heads []gitx.RemoteHead
	err   error
	asked []string
}

func (l *reservationErrorsLister) ListRemoteHeads(_ context.Context, _, pattern string) ([]gitx.RemoteHead, error) {
	l.asked = append(l.asked, pattern)
	return l.heads, l.err
}

func TestReservationErrorsInitialRefsAreAcceptedOnlyWhenExact(t *testing.T) {
	refs := []gitx.CreateRef{{Branch: reservationErrorsBranch, OID: reservationErrorsOID}}
	tests := []struct {
		name   string
		lister *reservationErrorsLister
		want   string
		cause  error
	}{
		{name: "listing fails", lister: &reservationErrorsLister{err: reservationErrorsListing},
			want: reservationErrorsListing.Error(), cause: reservationErrorsListing},
		{name: "branch carries a foreign object", want: reservationErrorsBranch + " has a foreign object",
			lister: &reservationErrorsLister{heads: []gitx.RemoteHead{{Name: reservationErrorsBranch, OID: reservationErrorsForeign}}}},
		{name: "only an alias is there", want: reservationErrorsBranch + " is absent",
			lister: &reservationErrorsLister{heads: []gitx.RemoteHead{{Name: reservationErrorsBranch + "-alias", OID: reservationErrorsOID}}}},
		{name: "branch points at the prepared object",
			lister: &reservationErrorsLister{heads: []gitx.RemoteHead{
				{Name: reservationErrorsBranch + "-alias", OID: reservationErrorsForeign},
				{Name: reservationErrorsBranch, OID: reservationErrorsOID}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := &Coordinator{}

			err := c.verifyInitialRefs(t.Context(), reservationErrorsEndpoint, &GitMailbox{remote: test.lister}, refs)

			require.Equal(t, []string{"refs/heads/" + reservationErrorsBranch}, test.lister.asked)
			if test.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.want)
			if test.cause != nil {
				require.ErrorIs(t, err, test.cause)
			}
		})
	}
}
