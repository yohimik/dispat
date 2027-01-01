// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	listingOfferVersion   = 2
	listingRefPrefix      = "v2/"
	listingOfferSuffix    = "/offer-v2"
	listingLocationPrefix = "dispat-offer-v2:"
	bondedListingError    = "mining offers with plan listings cannot open bonded work before the jury supports version 2"
)

var (
	errInvalidListings = errors.New("mining offer has an invalid signed plan listing")
	listingTaskRef     = regexp.MustCompile(`^v2/[a-f0-9]{32}/offer-v2$`)
)

type listingOffer struct {
	Version int
	Work    Work
}

func (offer *listingOffer) UnmarshalJSON(raw []byte) error {
	type body listingOffer
	var decoded body
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	if decoded.Version != listingOfferVersion || len(decoded.Work.Listings) == 0 {
		return errInvalidListings
	}
	if err := validateListings(decoded.Work.Listings); err != nil {
		return err
	}
	if err := decoded.Work.checkGroupedStage(); err != nil {
		return errors.Join(errInvalidListings, err)
	}
	canonical, err := json.Marshal(decoded)
	if err != nil || !bytes.Equal(canonical, raw) {
		return errInvalidListings
	}
	*offer = listingOffer(decoded)
	return nil
}

func validateListings(listings []string) error {
	_, err := script.NewMinerListings(listings)
	if err != nil {
		return errInvalidListings
	}
	return nil
}

func (work Work) refRoot() string {
	if len(work.Listings) != 0 {
		return listingRefPrefix + work.ID
	}
	return work.ID
}

func (work Work) offerRef() string {
	if len(work.Listings) != 0 {
		return work.refRoot() + listingOfferSuffix
	}
	return work.ID + taskSuffix
}

func (work Work) offerBody() any {
	if len(work.Listings) != 0 {
		return listingOffer{Version: listingOfferVersion, Work: work}
	}
	return work
}

func (m *mailbox) readOffer(ctx context.Context, ref, id string) (Work, string, error) {
	if listingTaskRef.MatchString(ref) {
		var offer listingOffer
		key, err := m.read(ctx, m.source, ref, id, &offer)
		if err != nil {
			return Work{}, "", err
		}
		return offer.Work, key, nil
	}
	var work Work
	key, err := m.read(ctx, m.source, ref, id, &work)
	if err == nil && work.hasStageSpans() {
		return Work{}, "", errGroupedOfferVersion
	}
	return work, key, err
}
