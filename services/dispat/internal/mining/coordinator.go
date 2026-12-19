// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"golang.org/x/crypto/nacl/box"
)

var (
	errUnclaimed      = errors.New("no miner claimed the task before the admission deadline")
	errSettledFailure = errors.New("miner reported command failure")
)

type round struct {
	approvalStarted bool
	*mailbox
	log      zerolog.Logger
	chain    Chainx
	job      Work
	advert   string
	secret   *[32]byte
	keys     map[string]string
	admitted []assignment
	seen     map[string]bool
}

type assignment struct {
	key, oid, wallet string
	deadline         time.Time
	result           outcome
	hash             [32]byte
}

func (r *round) perform(ctx context.Context, admission time.Duration) (outcome, error) {
	var empty outcome
	if _, err := r.list(ctx, r.result, "*"); err != nil {
		return empty, fmt.Errorf("cannot read result repository: %w", err)
	}
	public, secret, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return empty, err
	}
	r.secret = secret
	r.job.Recipient = *public
	t := r.job.Terms
	rounds := 1 + t.MaximumMiners - t.Matches
	r.job.ExpiresAt = time.Now().Add(time.Duration(rounds)*(time.Duration(t.TimeoutSeconds)*time.Second+admission) + deadlineBuffer).Unix()
	ctx, cancel := context.WithDeadline(ctx, time.Unix(r.job.ExpiresAt, 0))
	defer cancel()
	if r.chain != nil {
		r.job.JobID, err = r.chain.Open(ctx, r.job)
		if err != nil {
			return empty, err
		}
	}
	r.advert, err = r.publish(ctx, r.source, r.job.ID+taskSuffix, r.job)
	if err != nil {
		return empty, err
	}
	defer r.retire(ctx)
	r.log.Info().Str("job", r.job.JobID).Str("offer", r.advert).Msg("opened miner assignment")
	r.seen = map[string]bool{}
	for needed := t.Matches; needed <= t.MaximumMiners; needed++ {
		first := len(r.admitted)
		wait, stop := context.WithTimeout(ctx, admission)
		err = r.admit(wait, needed)
		if err != nil && !r.approvalStarted && errors.Is(wait.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			err = errUnclaimed
		}
		stop()
		if err != nil {
			return empty, fmt.Errorf("miner admission: %w", err)
		}
		for i := first; i < needed; i++ {
			if err = r.receive(ctx, &r.admitted[i]); err != nil {
				return empty, err
			}
		}
		for _, candidate := range r.admitted {
			matches := 0
			for _, other := range r.admitted {
				if candidate.hash == other.hash {
					matches++
				}
			}
			if matches >= t.Matches {
				if err := r.settle(ctx, candidate.hash); err != nil {
					return empty, err
				}
				return candidate.result, nil
			}
		}
		r.log.Warn().Int("miners", needed).Msg("independent miner results disagree")
	}
	return empty, errors.New("no matching miner quorum, settlement disputed")
}

// Only the coordinator can remove its own exact offer. Leave all signed
// decisions and results reachable for independent reconciliation.
func (r *round) retire(ctx context.Context) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	name := r.job.ID + taskSuffix
	ref := branchRoot + name
	_, err := r.git(cleanup, nil, "push", "--force-with-lease="+ref+":"+r.advert, r.source, ":"+ref)
	if err != nil {
		refs, readErr := r.list(cleanup, r.source, name)
		if readErr != nil || refs[name] != "" {
			r.log.Error().Err(errors.Join(err, readErr)).Str("offer", r.advert).Msg("offer cleanup requires reconciliation")
		}
	}
}

func (r *round) admit(ctx context.Context, count int) error {
	for {
		refs, err := r.list(ctx, r.result, r.job.ID+"/pending/*")
		if err != nil {
			return err
		}
		for ref, id := range refs {
			if r.seen[id] {
				continue
			}
			r.seen[id] = true
			var p proposal
			key, err := r.read(ctx, r.result, ref, id, &p)
			if err != nil || p.Offer != r.advert || p.Name == "" {
				continue
			}
			if len(r.job.Miners) > 0 && !slices.Contains(r.job.Miners, p.Name) {
				continue
			}
			if (len(r.keys) > 0 || r.job.Terms.IsPrivate) && r.keys[p.Name] != key {
				continue
			}
			if slices.ContainsFunc(r.admitted, func(a assignment) bool { return key == a.key || (a.wallet != "" && a.wallet == p.Wallet) }) {
				continue
			}
			if key == r.identity() {
				continue
			}
			if r.chain == nil {
				h, _, _, err := r.history(ctx, key)
				if err != nil {
					return err
				}
				if h.Score < r.job.Terms.MinimumReputation || h.Completed < r.job.MinimumCompletedJobs {
					continue
				}
			}
			if r.chain != nil {
				if !verifyProposal(p, key) {
					continue
				}
				if err := verifyMinerHistory(ctx, r.chain, p.Wallet, r.job.MinimumCompletedJobs); err != nil {
					r.log.Debug().Err(err).Msg("miner does not meet completion requirement")
					continue
				}
				if err := r.chain.Confirm(ctx, r.job.JobID, p.Wallet); err != nil {
					return err
				}
			}
			r.approvalStarted = true
			deadline := time.Now().Unix() + int64(r.job.Terms.TimeoutSeconds)
			oid, err := r.publish(ctx, r.source, r.job.ID+"/assigned/"+id, approval{Pending: id, Deadline: deadline})
			if err != nil {
				return err
			}
			r.log.Info().Str("assignment", oid).Str("miner", p.Name).Msg("assigned miner")
			r.admitted = append(r.admitted, assignment{key: key, oid: oid, wallet: p.Wallet, deadline: time.Unix(deadline, 0)})
			if len(r.admitted) == count {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

func (r *round) receive(ctx context.Context, a *assignment) error {
	// A Git-only approval has no contract enforcing its cutoff. Bound the
	// evidence read to that approval, independently of the overall offer.
	if r.chain == nil {
		if !time.Now().Before(a.deadline) {
			return context.DeadlineExceeded
		}
		wait, cancel := context.WithDeadline(ctx, a.deadline)
		defer cancel()
		ctx = wait
	}
	var ciphertext []byte
	if _, err := r.await(ctx, r.result, r.job.ID+"/outcome/"+a.oid, a.key, &ciphertext); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := openResult(ciphertext, &r.job.Recipient, r.secret)
	if err != nil {
		return err
	}
	if result.Offer != r.advert || result.Approval != a.oid {
		return errors.New(badSignature)
	}
	if !result.Success {
		return errSettledFailure
	}
	if err = result.validate(r.job.Outputs); err != nil {
		return err
	}
	a.result = result
	a.hash, err = result.digest(r.job)
	return err
}

func (r *round) settle(ctx context.Context, hash [32]byte) error {
	if r.chain != nil {
		if len(r.admitted) < r.job.Terms.MaximumMiners {
			if err := r.chain.Seal(ctx, r.job.JobID); err != nil {
				return err
			}
		}
		if _, err := r.publish(ctx, r.source, r.job.ID+"/sealed", r.advert); err != nil {
			return err
		}
		for _, a := range r.admitted {
			var offer string
			if _, err := r.await(ctx, r.result, r.job.ID+"/revealed/"+a.oid, a.key, &offer); err != nil {
				return err
			}
			if offer != r.advert {
				return errors.New(badSignature)
			}
		}
	}
	proof, err := r.publish(ctx, r.source, r.job.ID+"/verified", hash)
	if err != nil {
		return err
	}
	if r.chain != nil {
		if err := r.chain.Accept(ctx, r.job.JobID, hash); err != nil {
			return fmt.Errorf("unresolved financial settlement for %s: %w", r.job.JobID, err)
		}
	}
	if r.chain == nil {
		if err := r.credit(ctx, r.admitted[0].key, proof); err != nil {
			return err
		}
	}
	r.log.Info().Str("gross", r.job.Terms.Reward).Int("miners", len(r.admitted)).Msg("accepted miner result")
	return nil
}

func (s *Session) partition(ctx context.Context, job Work) (outcome, error) {
	var empty outcome
	dir, err := os.MkdirTemp("", "dispat-job-*")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(dir)
	repo := models.MinerRepository{URL: job.Project, ResultRepository: job.ResultRepository}
	m, err := newMailbox(ctx, dir, repo, s.key)
	if err != nil {
		return empty, err
	}
	log := s.log.With().Str("run", job.Run).Str("task", job.Task).Int("partition", job.Index).Int("attempt", job.Attempt).Logger()
	r := round{mailbox: m, chain: s.chain, job: job, log: log, keys: s.cfg.MinerKeys}
	return r.perform(ctx, s.admission)
}
