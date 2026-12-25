// Package mining exchanges signed task offers with independently configured Git miners.
package mining

import (
	"context"
	"math/big"
	"time"
)

// acceptanceWindow is DispatMarketplace.ACCEPTANCE_SECONDS: after the disclosure window, the time left to pay.
const acceptanceWindow = time.Minute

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
	rounds := time.Duration(1 + t.MaximumMiners - t.Matches)
	lifetime := rounds*(time.Duration(t.TimeoutSeconds)*time.Second+admission) + deadlineBuffer
	if t.IsBonded {
		lifetime += time.Duration(t.DisclosureWindowSeconds)*time.Second + acceptanceWindow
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
	SourceDateEpoch int64 `json:",omitempty"`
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
