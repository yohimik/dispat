// Package mining exchanges signed task offers with independently configured Git miners.
package mining

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

const (
	// jobIDPrefix starts a job ID as the chain client writes it.
	jobIDPrefix = "0x"
	// Values: the offer's job ID.
	nonCanonicalJobIDFormat = "offer names Sonic job %q, but a job ID must be 0x and 64 lower-case hexadecimal digits as the chain writes it: a juror digests that form, so this miner refuses the offer before claiming it"
)

type Offer struct {
	Reward, GroupReward                                                string
	TimeoutSeconds                                                     int
	Matches, MaximumMiners, MinimumReputation, MinerScore, ClientScore int
	ClientCompletedTasks, ClientDisputes                               uint64
	EstimatedGas                                                       string
	IsPrivate                                                          bool
	// A bonded job's miners lock StakeMultiple times their share; its payout can be challenged for
	// ChallengeWindowSeconds.
	IsBonded                bool `json:",omitempty"`
	StakeMultiple           int  `json:",omitempty"`
	ChallengeWindowSeconds  int  `json:",omitempty"`
	DisclosureWindowSeconds int  `json:",omitempty"`
	// ClientWallet and DependableJurorBondWei are what the miner read from the chain for a bonded job: they are
	// never part of the signed offer.
	ClientWallet           string   `json:"-"`
	DependableJurorBondWei *big.Int `json:"-"`
}

// lifetime is how long a job with these terms stays open: every round's admission and execution and a buffer. A
// bonded job also keeps its disclosure and acceptance windows after the last execution, which the marketplace
// refuses to cut short, so its lifetime covers them.
func (t Offer) lifetime(admission time.Duration) time.Duration {
	return t.lifetimeFor(admission, legacyMiningTiming.Job)
}

func (t Offer) lifetimeFor(admission time.Duration, timing chainprofile.JobTiming) time.Duration {
	rounds := time.Duration(1 + t.MaximumMiners - t.Matches)
	lifetime := rounds*(time.Duration(t.TimeoutSeconds)*time.Second+admission) + timing.DeadlineBuffer
	if t.IsBonded {
		lifetime += time.Duration(t.DisclosureWindowSeconds)*time.Second + timing.AcceptanceWindow
	}
	return lifetime
}

// Work describes a single repeat-safe partition. Never put host credentials here.
type Work struct {
	MinimumCompletedJobs, MinimumCPU                                 int
	MinimumMemory                                                    int64
	Commands                                                         []string
	ArtifactsRepository                                              string
	ID, Run, Task, Source, Image, Command, Directory, Project, JobID string
	Index, Count, Attempt                                            int
	Recipient                                                        [32]byte
	ExpiresAt                                                        int64
	Terms                                                            Offer
	Platform, Manifest                                               string
	Miners                                                           []string
	Outputs                                                          []string
	// SourceDateEpoch is the source commit's time, given to a bonded task as SOURCE_DATE_EPOCH.
	SourceDateEpoch int64              `json:",omitempty"`
	Listings        []string           `json:",omitempty"`
	BeforeSpans     []model.ScriptSpan `json:"beforeSpans,omitempty"`
	CommandSpans    []model.ScriptSpan `json:"commandSpans,omitempty"`
	AfterSpans      []model.ScriptSpan `json:"afterSpans,omitempty"`
}

// isCanonicalJobID reports whether id is written as the chain writes a job ID. The chain client also reads other
// spellings of the same job, but a result digest covers the offer's text, and a juror digests the chain's form.
func isCanonicalJobID(id string) bool {
	digits, hasPrefix := strings.CutPrefix(id, jobIDPrefix)
	_, err := hex.DecodeString(digits)
	return hasPrefix && err == nil && len(digits) == hashHexDigits && digits == strings.ToLower(digits)
}

func checkJobID(id string) error {
	if !isCanonicalJobID(id) {
		return fmt.Errorf(nonCanonicalJobIDFormat, id)
	}
	return nil
}

type Chainx interface {
	Close()
	Open(context.Context, Work) (string, error)
	Inspect(context.Context, Work) (Offer, string, error)
	Claim(context.Context, string) error
	Confirm(context.Context, string, string) error
	Commit(context.Context, string, [32]byte, [32]byte) error
	Reveal(context.Context, string, [32]byte, [32]byte) error
	Seal(context.Context, string) error
	Accept(context.Context, string, [32]byte) error
	IsDisclosable(context.Context, string) (bool, error)
	IsAcceptable(context.Context, string, [32]byte) (bool, error)
	SettlementRank(context.Context, string, [32]byte) (SettlementRank, error)
	ExcuseFailure(context.Context, string, string, [32]byte) error
	TimeoutAssignment(context.Context, string, string) error
	Release(context.Context, string, bool) (bool, error)
	Settlement(context.Context, string) (string, [32]byte, error)
	Expire(context.Context, string) error
	Dispute(context.Context, string, string, [32]byte) error
	Commitments(context.Context, string) (int, error)
	RecordDisagreement(context.Context, string) error
}

func configuredFactory(factories []marketapi.Factoryx) marketapi.Factoryx {
	if len(factories) == 1 {
		return factories[0]
	}
	return nil
}
