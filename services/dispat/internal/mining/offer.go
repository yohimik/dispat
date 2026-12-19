// Package mining exchanges signed task offers with independently configured Git miners.
package mining

import "context"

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
}

// Work describes a single repeat-safe partition. Never put host credentials here.
type Work struct {
	MinimumCompletedJobs, MinimumCPU                                 int
	MinimumMemory                                                    int64
	Commands                                                         []string
	ResultRepository                                                 string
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
	ExcuseFailure(context.Context, string, string, [32]byte) error
	TimeoutAssignment(context.Context, string, string) error
	Release(context.Context, string, bool) (bool, error)
	Settlement(context.Context, string) (string, [32]byte, error)
	Expire(context.Context, string) error
	Dispute(context.Context, string, string, [32]byte) error
	Commitments(context.Context, string) (int, error)
	RecordDisagreement(context.Context, string) error
}
