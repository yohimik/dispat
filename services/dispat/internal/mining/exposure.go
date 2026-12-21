// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	// clientExposureWindow is the cycle of the economics review (e4, M3): bond positioned to dominate a pool is
	// tied up about 40 days (3 days of age, the job, the release delay and the 21-day unbonding), so what one
	// client can have judged against this miner is summed over that long.
	clientExposureWindow = 40 * 24 * time.Hour
	// defaultClientExposureMultiple: below 32 times the rewards one attacker can have judged in a cycle, buying
	// the pool pays at 10 %/yr (e4, M3: 28 to 32 times for garbage and withheld work).
	defaultClientExposureMultiple = 32
	maximumBondedRewardError      = "economics.maximumBondedReward must be a positive S amount"
	maximumStakeMultipleError     = "economics.maximumStakeMultiple must be between 3 and 19"
	clientExposureMultipleError   = "economics.clientExposureMultiple must be at least 1"
	// Values: the job's reward, the cap.
	bondedRewardCapFormat = "bonded job reward %s is above economics.maximumBondedReward %s"
	// Values: the job's stake multiple, the cap.
	stakeMultipleCapFormat = "bonded job locks %d times the miner's share, above economics.maximumStakeMultiple %d"
	// Values: the client, the rewards with this job, the job's reward, the dependable bond, the multiple, the bound.
	clientExposureFormat = "bonded jobs from client %s would hold %s of rewards within 40 days with this job of %s: the juror pool's dependable bond of %s divided by economics.clientExposureMultiple %d allows %s"
	unknownExposureError = "bonded offer was not measured against the juror pool and its client"
	exposureJournalError = "Sonic chain does not journal the miner's bonded exposure"
)

// bondedCaps bound what one bonded job and one client can cost a miner.
type bondedCaps struct {
	// maximumReward is nil when the miner takes any reward.
	maximumReward *big.Int
	// maximumStakeMultiple is zero when the miner locks any multiple the marketplace allows.
	maximumStakeMultiple int
	exposureMultiple     int64
}

func parseBondedCaps(economics *models.MinerEconomics) (bondedCaps, error) {
	caps := bondedCaps{exposureMultiple: defaultClientExposureMultiple}
	if economics == nil {
		return caps, nil
	}
	if raw := economics.MaximumBondedReward; raw != "" {
		reward, err := models.ParseSonicAmount(raw)
		if err != nil || reward.Sign() <= 0 {
			return bondedCaps{}, errors.New(maximumBondedRewardError)
		}
		caps.maximumReward = reward
	}
	if multiple := economics.MaximumStakeMultiple; multiple != 0 {
		if multiple < minimumStakeMultiple || multiple > maximumStakeMultiple {
			return bondedCaps{}, errors.New(maximumStakeMultipleError)
		}
		caps.maximumStakeMultiple = multiple
	}
	if multiple := economics.ClientExposureMultiple; multiple != 0 {
		if multiple < 1 {
			return bondedCaps{}, errors.New(clientExposureMultipleError)
		}
		caps.exposureMultiple = int64(multiple)
	}
	return caps, nil
}

// check refuses a bonded job above the miner's reward or stake multiple cap.
func (caps bondedCaps) check(job Offer, reward *big.Int) error {
	if caps.maximumReward != nil && reward.Cmp(caps.maximumReward) > 0 {
		return fmt.Errorf(bondedRewardCapFormat, sonic.FormatAmount(reward), sonic.FormatAmount(caps.maximumReward))
	}
	if caps.maximumStakeMultiple != 0 && job.StakeMultiple > caps.maximumStakeMultiple {
		return fmt.Errorf(stakeMultipleCapFormat, job.StakeMultiple, caps.maximumStakeMultiple)
	}
	return nil
}

// exposureEntry is a bonded job this miner committed stake to: its client, its reward and the head block when it
// committed, which dates it on the chain's clock.
type exposureEntry struct {
	Job, Client string
	Reward      *big.Int
	Block       uint64
}

// exposureJournalx is the chain side of the exposure ledger: the signer's journal and the chain's clock.
type exposureJournalx interface {
	exposureEntries(context.Context) ([]exposureEntry, error)
	saveExposure(context.Context, []exposureEntry) error
	// BondedRecords are the bonded jobs the miner still holds stake in: they count whatever their age.
	BondedRecords(context.Context) (map[string]bondedRecord, error)
	head(context.Context) (uint64, error)
	blockTime(context.Context, uint64) (uint64, error)
}

// exposureLedger keeps the rewards a miner has at stake per client: committed jobs in the signer's journal, and
// jobs admitted but not yet committed in memory, so concurrent pickups of one client cannot pass the bound together.
type exposureLedger struct {
	mutex   sync.Mutex
	pending map[string]exposureEntry
	caps    bondedCaps
	log     zerolog.Logger
}

func newExposureLedger(caps bondedCaps, log zerolog.Logger) *exposureLedger {
	return &exposureLedger{pending: map[string]exposureEntry{}, caps: caps, log: log}
}

// admit refuses a bonded job whose client would hold more rewards against this miner, within the window, than the
// juror pool's dependable bond divided by the exposure multiple. An admitted job stays pending until commit or
// release.
func (l *exposureLedger) admit(ctx context.Context, chain Chainx, id string, job Offer) error {
	journal, ok := chain.(exposureJournalx)
	if !ok {
		return errors.New(exposureJournalError)
	}
	reward, err := models.ParseSonicAmount(job.Reward)
	if err != nil {
		return err
	}
	if job.ClientWallet == "" || job.DependableJurorBondWei == nil {
		return errors.New(unknownExposureError)
	}
	l.mutex.Lock()
	defer l.mutex.Unlock()
	entries, err := l.current(ctx, journal)
	if err != nil {
		return err
	}
	total := new(big.Int).Set(reward)
	for _, entry := range entries {
		if strings.EqualFold(entry.Client, job.ClientWallet) {
			total.Add(total, entry.Reward)
		}
	}
	for _, entry := range l.pending {
		if strings.EqualFold(entry.Client, job.ClientWallet) {
			total.Add(total, entry.Reward)
		}
	}
	bound := new(big.Int).Div(job.DependableJurorBondWei, big.NewInt(l.caps.exposureMultiple))
	if total.Cmp(bound) > 0 {
		return fmt.Errorf(clientExposureFormat, job.ClientWallet, sonic.FormatAmount(total), sonic.FormatAmount(reward),
			sonic.FormatAmount(job.DependableJurorBondWei), l.caps.exposureMultiple, sonic.FormatAmount(bound))
	}
	l.pending[id] = exposureEntry{Job: id, Client: job.ClientWallet, Reward: reward}
	l.log.Debug().Str("job", id).Str("client", job.ClientWallet).Str("rewards", sonic.FormatAmount(total)).Str("bound", sonic.FormatAmount(bound)).
		Msg("bonded job within the client's exposure bound")
	return nil
}

// current reads the journaled entries that still count, a job still held or committed within the window, and
// writes the journal back without the others, so it never grows past the jobs of one window.
func (l *exposureLedger) current(ctx context.Context, journal exposureJournalx) ([]exposureEntry, error) {
	entries, err := journal.exposureEntries(ctx)
	if err != nil {
		return nil, err
	}
	held, err := journal.BondedRecords(ctx)
	if err != nil {
		return nil, err
	}
	now := unixNow()
	since := now - min(now, uint64(clientExposureWindow/time.Second))
	kept := make([]exposureEntry, 0, len(entries))
	for _, entry := range entries {
		if _, ok := held[entry.Job]; ok {
			kept = append(kept, entry)
			continue
		}
		at, err := journal.blockTime(ctx, entry.Block)
		if err != nil {
			return nil, err
		}
		if at > since {
			kept = append(kept, entry)
		}
	}
	if len(kept) == len(entries) {
		return kept, nil
	}
	if err := journal.saveExposure(ctx, kept); err != nil {
		return nil, err
	}
	l.log.Debug().Int("pruned", len(entries)-len(kept)).Msg("bonded exposure older than 40 days pruned")
	return kept, nil
}

// commit journals an admitted job once the miner is about to lock stake for it, dated at the current head.
func (l *exposureLedger) commit(ctx context.Context, chain Chainx, id string) error {
	journal, ok := chain.(exposureJournalx)
	if !ok {
		return errors.New(exposureJournalError)
	}
	head, err := journal.head(ctx)
	if err != nil {
		return err
	}
	l.mutex.Lock()
	defer l.mutex.Unlock()
	entry, ok := l.pending[id]
	if !ok {
		return errors.New(unknownExposureError)
	}
	entries, err := journal.exposureEntries(ctx)
	if err != nil {
		return err
	}
	entry.Block = head
	if err := journal.saveExposure(ctx, append(entries, entry)); err != nil {
		return err
	}
	delete(l.pending, id)
	return nil
}

// release forgets a job admitted and never committed; a committed job stays journaled.
func (l *exposureLedger) release(id string) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	delete(l.pending, id)
}
