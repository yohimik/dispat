// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/semaphore"
)

const (
	unboundedShardsError                 = "shards require a bounded count and independent output paths"
	unknownMinerPoolError                = "unknown miner pool"
	excludedPlatformError                = "miner pool excludes target platform"
	outsideProjectPoolError              = "miner outside project pool"
	unapprovedLinkedRepositoryError      = "linked mining requires an approved repository URL"
	privateOfferOnPublicSourceError      = "a public source cannot carry a private offer"
	unpinnedMinerKeysError               = "private execution requires pinned minerKeys"
	publicArtifactsForPrivateInputsError = "private inputs require a private artifacts repository"
	unauthorizedInputsError              = "task requires inputs outside the authorized repository"
	uncommittedInputsError               = "miner inputs must match committed project sources"
	missingProjectBudgetError            = "paid assignments require a project budget"
	rewardAboveRunBudgetError            = "reward exceeds project run budget"
	indivisibleTaskBudgetError           = "task budget must divide exactly into shard rewards"
	sonicRequiredForTaskError            = "paid or public tasks require Sonic"
	unclaimedRetryFormat                 = "confirmed partition failed and its retry was unclaimed (%v): %w"
)

const (
	maxShards              = 1024
	defaultAssignments     = 16
	privateVisibility      = "private"
	publicVisibility       = "public"
	unverifiedReleaseError = "a mined release stage runs only on miners pinned in minerKeys with private visibility or under a quorum of at least two matching results"
	minimumReleaseMatches  = 2
	unpinnedPaidWorkError  = "paid work runs only on miners pinned in minerKeys with private visibility, or as bonded jobs on the open market (openMarket)"
	sourceDateError        = "bonded task source commit has no valid commit time"
	bondedQuorumError      = "a bonded job needs verification.requiredMatches of 2 or 3 and maximumMiners equal to it"
	unverifiableTaskError  = "a mined task without declared outputs, every sharded task included, runs only on miners pinned in minerKeys with private visibility"
	// pendingDutyReportTimeout bounds the reads behind the closing report of bonded jobs that need the client duty.
	pendingDutyReportTimeout = 30 * time.Second
)

type imagePins struct{ image, manifest string }

type openedRecoverx interface {
	RecoverOpened(context.Context, zerolog.Logger)
}

type pendingDutyReporterx interface {
	reportPendingDuties(context.Context, zerolog.Logger)
}

type Session struct {
	factory                  marketapi.Factoryx
	images                   sync.Map // per-run image reference -> func() (imagePins,error)
	root, run                string
	log                      zerolog.Logger
	cfg                      *models.MarketplaceConfig
	admission                time.Duration
	timeout, limit, attempts int
	slots                    *semaphore.Weighted
	timingOnce               sync.Once
	plannedTiming            chainprofile.MiningTiming
	timingErr                error
	once                     sync.Once
	key                      ed25519.PrivateKey
	chain                    Chainx
	initErr                  error
	// isRelease marks a session whose outputs can feed a publication.
	isRelease bool
}

func NewSession(root string, x *models.ExecutionConfig, log zerolog.Logger, release bool, factories ...marketapi.Factoryx) *Session {
	if x == nil || x.Decentralized == nil {
		return nil
	}
	cfg := x.Decentralized
	if !cfg.Enabled || release && !cfg.Releases || !release && !cfg.Tasks {
		return nil
	}
	limit := defaultAssignments
	if policy := cfg.Scheduling; policy != nil {
		if policy.MaxConcurrentAssignments > 0 {
			limit = policy.MaxConcurrentAssignments
		}
		if policy.MaxConcurrentMiners > 0 {
			limit = min(limit, policy.MaxConcurrentMiners)
		}
	}
	times := x.ResolveTimeouts()
	return &Session{factory: configuredFactory(factories), isRelease: release, root: root, attempts: x.ResolveMaxAttempts(), run: nonce(), log: log, cfg: cfg, admission: time.Duration(times.Admission) * time.Second, timeout: times.Task, limit: limit, slots: semaphore.NewWeighted(int64(limit))}
}

// Close tells the user which bonded jobs still need `dispat marketplace duty`, then closes the chain. The report
// runs on its own bounded context: the run's context may be cancelled already, and the process is about to exit.
func (s *Session) Close() {
	if s == nil || s.chain == nil {
		return
	}
	if reporter, ok := s.chain.(pendingDutyReporterx); ok {
		ctx, cancel := context.WithTimeout(context.Background(), pendingDutyReportTimeout)
		reporter.reportPendingDuties(ctx, s.log)
		cancel()
	}
	s.chain.Close()
}

// CheckJournal reads the signer's Sonic journal when a run or release that opens marketplace jobs starts, so a
// journal another marketplace on the chain still holds stops the command before its first job; it writes nothing.
func (s *Session) CheckJournal(ctx context.Context) error {
	if s == nil || s.cfg.Sonic == nil {
		return nil
	}
	return checkJournal(ctx, *s.cfg.Sonic, s.log, s.factory)
}

func (s *Session) IsRequired(rule *models.Mining) bool {
	if s == nil {
		return false
	}
	if rule != nil && (rule.Placement == "local" || rule.Enabled != nil && !*rule.Enabled) {
		return false
	}
	return s.cfg.Participate != nil && !*s.cfg.Participate || rule != nil && (rule.Placement != "" || rule.Pool != "" || rule.Reward != "" || rule.Shards != nil || rule.Miners != nil || rule.Enabled != nil)
}

// IsBondedReleaseStage inspects the offer's placement without opening a job.
// A later admission error does not change a known bonded placement.
func (s *Session) IsBondedReleaseStage(rule *models.Mining, repository, repoRoot string) bool {
	if !s.IsRequired(rule) || !s.isRelease || !s.cfg.OpenMarket {
		return false
	}
	if rule == nil {
		rule = &models.Mining{}
	}
	count := 1
	if rule.Shards != nil {
		count = rule.Shards.Count
	}
	if count < 1 || count > maxShards {
		return false
	}
	pool, ok := s.cfg.Pools[rule.Pool]
	if rule.Pool != "" && !ok {
		return false
	}
	source, err := s.resolveTaskSource(repository, repoRoot)
	if err != nil {
		return false
	}
	terms, _ := s.termsFor(source.config, *rule, pool, count)
	return terms.IsBonded
}

type Task struct {
	Listings             []string
	Repository, RepoRoot string
	// InstallRoot separates a group member's artifact destination from its Git source.
	InstallRoot                          string
	Name, Dir                            string
	Commands, Outputs, RepositoryOutputs []string
	Runtime                              *models.Runtime
	Rule                                 models.Mining
	// Frame is the whole, grouped release stage. Ordinary tasks use Commands.
	Frame *model.StageFrame
}

func (s *Session) Execute(ctx context.Context, t Task) error {
	if t.Runtime == nil || t.Runtime.Type != models.RuntimeDocker || t.Runtime.Build != nil ||
		len(t.Commands) == 0 && t.Frame == nil {
		return errors.New(invalidSourceError)
	}
	job, err := s.prepare(ctx, t)
	if err != nil {
		return err
	}
	s.once.Do(func() {
		s.key, s.initErr = signingKey(s.cfg.IdentityKeyEnv)
		if s.initErr == nil && s.cfg.Sonic != nil {
			s.chain, s.initErr = OpenChain(ctx, s.cfg, s.log, s.factory)
			if s.initErr == nil {
				s.initErr = s.checkPostingTiming()
				if s.initErr != nil {
					s.chain.Close()
					s.chain = nil
				}
			}
		}
		if recoverer, ok := s.chain.(openedRecoverx); ok {
			recoverer.RecoverOpened(ctx, s.log)
		}
		if warning, isLow := samplingWarning(s.cfg.Bonded); s.cfg.OpenMarket && isLow {
			s.log.Warn().Msg(warning)
		}
	})
	if s.initErr != nil {
		return s.initErr
	}
	parent := ctx
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(s.limit)
	for i := range job.Count {
		if ctx.Err() != nil {
			break
		}
		part := job
		part.ID, part.Index = nonce(), i
		group.Go(func() error {
			weight := int64(part.Terms.MaximumMiners)
			if err := s.slots.Acquire(ctx, weight); err != nil {
				return err
			}
			defer s.slots.Release(weight)
			winner, err := s.attempt(ctx, part)
			if err != nil {
				return err
			}
			destination := s.root
			if t.Repository != "" {
				destination = t.RepoRoot
			}
			if t.InstallRoot != "" {
				destination = t.InstallRoot
			}
			return winner.install(destination)
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	return parent.Err()
}

// IsLocalFallback permits an unpaid Git-only assignment that no miner was approved
// for to run on this machine, a quorum's too: the quorum checks miners against each
// other, and the project trusts its own machine more than any of them. Never repeat
// confirmed work, or an offer whose approval may have succeeded.
func (s *Session) IsLocalFallback(rule models.Mining, err error) bool {
	cfg := s.cfg
	return errors.Is(err, errUnclaimed) && rule.Placement == "preferMiner" && rule.Shards == nil && cfg.Sonic == nil && cfg.Scheduling != nil && cfg.Scheduling.Fallback == "local" && (cfg.Participate == nil || *cfg.Participate)
}

func (s *Session) attempt(ctx context.Context, job Work) (outcome, error) {
	var confirmedFailure error
	for {
		result, err := s.partition(ctx, job)
		if confirmedFailure != nil && errors.Is(err, errUnclaimed) {
			return result, fmt.Errorf(unclaimedRetryFormat, err, confirmedFailure)
		}
		if !errors.Is(err, errSettledFailure) || s.chain != nil || job.Attempt >= s.attempts || ctx.Err() != nil {
			return result, err
		}
		confirmedFailure = err
		job.ID = nonce()
		job.Attempt++
		s.log.Debug().Str("task", job.Task).Int("partition", job.Index).Int("attempt", job.Attempt).Msg("retrying confirmed failed partition")
	}
}

func (s *Session) prepare(ctx context.Context, t Task) (Work, error) {
	job := Work{Run: s.run, Task: t.Name, Commands: t.Commands, Attempt: 1, Count: 1, Platform: script.MinerPlatform}
	if t.Rule.Shards != nil {
		job.Count = t.Rule.Shards.Count
	}
	if job.Count < 1 || job.Count > maxShards || job.Count > 1 && len(t.Outputs)+len(t.RepositoryOutputs) > 0 {
		return job, errors.New(unboundedShardsError)
	}
	pool, ok := s.cfg.Pools[t.Rule.Pool]
	if t.Rule.Pool != "" && !ok {
		return job, errors.New(unknownMinerPoolError)
	}
	if len(pool.Platforms) > 0 && !slices.Contains(pool.Platforms, job.Platform) {
		return job, errors.New(excludedPlatformError)
	}
	job.MinimumCompletedJobs = pool.MinimumCompletedJobs
	if pool.MinimumCPU != "" {
		cpu, err := models.ParseCPUPercent(pool.MinimumCPU)
		if err != nil {
			return job, err
		}
		job.MinimumCPU = cpu
	}
	if pool.MinimumMemory != "" {
		memory, err := models.ParseBytes(pool.MinimumMemory)
		if err != nil {
			return job, err
		}
		job.MinimumMemory = memory
	}
	job.Miners = pool.AllowedMiners
	if len(t.Rule.Miners) > 0 {
		for _, miner := range t.Rule.Miners {
			if len(job.Miners) > 0 && !slices.Contains(job.Miners, miner) {
				return job, errors.New(outsideProjectPoolError)
			}
		}
		job.Miners = t.Rule.Miners
	}
	postingSource, err := s.resolveTaskSource(t.Repository, t.RepoRoot)
	if err != nil {
		return job, err
	}
	cfg := postingSource.config
	if cfg.Visibility == publicVisibility && pool.Visibility == privateVisibility {
		return job, errors.New(privateOfferOnPublicSourceError)
	}
	terms, err := s.termsFor(cfg, t.Rule, pool, job.Count)
	if err != nil {
		return job, err
	}
	job.Terms = terms
	// Current bonded jobs keep their original offer and recipe until the
	// compatible jury path is enabled. Choose before validating v2 inputs.
	if !terms.IsBonded {
		if err := validateListings(t.Listings); err != nil {
			return job, err
		}
		job.Listings = slices.Clone(t.Listings)
	}
	if t.Frame != nil {
		if !s.isRelease || len(t.Commands) != 0 {
			return job, errGroupedStageFrame
		}
		if err := job.setGroupedStage(*t.Frame); err != nil {
			return job, err
		}
	}
	if terms.IsPrivate && len(s.cfg.MinerKeys) == 0 {
		return job, errors.New(unpinnedMinerKeysError)
	}
	source := mailbox{dir: postingSource.root}
	job.Project, err = source.git(ctx, nil, "config", "--get", "remote.origin.url")
	if err != nil || ValidateURL(job.Project) != nil || postingSource.requiredURL != "" && job.Project != postingSource.requiredURL {
		return job, errors.New(badRemote)
	}
	job.ArtifactsRepository = cfg.ArtifactsRepository
	if job.ArtifactsRepository == "" {
		job.ArtifactsRepository = job.Project
	}
	if err = ValidateURL(job.ArtifactsRepository); err != nil {
		return job, err
	}
	if terms.IsPrivate && job.Project != job.ArtifactsRepository && cfg.ArtifactsVisibility != privateVisibility {
		return job, errors.New(publicArtifactsForPrivateInputsError)
	}
	job.Source, err = source.git(ctx, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return job, err
	}
	if terms.IsBonded {
		// Miners and jurors run later and elsewhere: fix the build date to the source commit's time.
		epoch, err := source.git(ctx, nil, "show", "-s", "--format=%ct", job.Source)
		if err != nil {
			return job, err
		}
		if job.SourceDateEpoch, err = strconv.ParseInt(epoch, 10, 64); err != nil || job.SourceDateEpoch <= 0 {
			return job, errors.New(sourceDateError)
		}
	}
	if !terms.IsPrivate {
		declarations := append(job.declarationCommands(), t.Runtime.Image)
		if err := source.checkPublished(ctx, job.Source, declarations); err != nil {
			return job, err
		}
	}
	job.Directory, err = filepath.Rel(postingSource.root, t.Dir)
	if err != nil || !filepath.IsLocal(job.Directory) {
		return job, errors.New(unauthorizedInputsError)
	}
	// Frame outputs are package-relative. Sweep roots belong to the
	// repository. Commit one normalized set before asking for replicas.
	for _, output := range t.Outputs {
		if !safePath(output) {
			return job, errors.New(unsafeOutput)
		}
		job.Outputs = append(job.Outputs, filepath.Join(job.Directory, output))
	}
	job.Outputs = append(job.Outputs, t.RepositoryOutputs...)
	if err := validateOutputPaths(job.Outputs); err != nil {
		return job, err
	}
	// Without declared outputs the digest is a function of the public offer: a miner could commit it without
	// running anything. Only miners pinned by key can be trusted with such a task.
	if len(job.Outputs) == 0 && !terms.IsPrivate {
		return job, errors.New(unverifiableTaskError)
	}
	dirty, err := source.git(ctx, nil, "status", "--porcelain", "--untracked-files=no")
	if err != nil || dirty != "" {
		return job, errors.New(uncommittedInputsError)
	}
	pins, err := s.pinImage(ctx, t.Runtime.Image)
	job.Image, job.Manifest = pins.image, pins.manifest
	return job, err
}

type miningTaskSource struct {
	config      *models.MarketplaceConfig
	root        string
	requiredURL string
}

func (s *Session) resolveTaskSource(repository, repoRoot string) (miningTaskSource, error) {
	if repository == "" {
		return miningTaskSource{config: s.cfg, root: s.root}, nil
	}
	_, approved, ok := models.FoldLookup(s.cfg.Repositories, repository)
	if !ok || repoRoot == "" || approved.URL == "" {
		return miningTaskSource{}, errors.New(unapprovedLinkedRepositoryError)
	}
	overlay := *s.cfg
	overlay.Visibility = approved.Visibility
	overlay.ArtifactsVisibility = approved.ArtifactsVisibility
	overlay.ArtifactsRepository = approved.ArtifactsRepository
	return miningTaskSource{config: &overlay, root: repoRoot, requiredURL: approved.URL}, nil
}

func (s *Session) terms(rule models.Mining, pool models.MinerPool, count int) (Offer, error) {
	return s.termsFor(s.cfg, rule, pool, count)
}

func (s *Session) termsFor(cfg *models.MarketplaceConfig, rule models.Mining, pool models.MinerPool, count int) (Offer, error) {
	timing, err := s.postingTiming(cfg)
	if err != nil {
		return Offer{}, err
	}
	t := Offer{IsPrivate: cfg.Visibility != publicVisibility || pool.Visibility == privateVisibility, Matches: 1, MaximumMiners: 1, MinimumReputation: 1, TimeoutSeconds: s.timeout, Reward: zeroReward}
	if v := s.cfg.Verification; v != nil {
		t.Matches, t.MaximumMiners = v.RequiredMatches, v.MaximumMiners
	}
	if t.Matches < 1 || t.MaximumMiners < t.Matches || t.MaximumMiners > 3 || t.MaximumMiners > s.limit || t.Matches == 1 && t.MaximumMiners != 1 || rule.Verification == "quorum" && t.Matches == 1 {
		return t, errors.New(invalidPolicyError)
	}
	if s.cfg.MinReputation != nil {
		t.MinimumReputation = *s.cfg.MinReputation
	}
	if pool.MinReputation != nil {
		t.MinimumReputation = *pool.MinReputation
	}
	if rule.MinReputation != nil {
		t.MinimumReputation = max(*rule.MinReputation, t.MinimumReputation)
	}
	if rule.Timeout != "" {
		duration, err := models.ParseTaskDuration(rule.Timeout)
		if err != nil {
			return t, err
		}
		t.TimeoutSeconds = int(duration / time.Second)
	}
	if s.cfg.Rewards != nil && s.cfg.Rewards.PerTask != "" {
		t.Reward = s.cfg.Rewards.PerTask
	}
	if rule.Reward != "" {
		t.Reward = rule.Reward
	}
	gross, err := models.ParseSonicAmount(t.Reward)
	if err != nil {
		return t, err
	}
	// A disclosed quorum is paid whatever it delivered: unpinned miners are paid only as bonded jobs, where
	// a payout waits for a challenge window and a staked jury rules on disputes.
	if gross.Sign() > 0 && !t.IsPrivate {
		if !cfg.OpenMarket {
			return t, errors.New(unpinnedPaidWorkError)
		}
		if err := CheckBondedMode(); err != nil {
			return t, err
		}
		bonded, err := parseBonded(cfg.Bonded, timing.Job)
		if err != nil {
			return t, err
		}
		if t.Matches < 2 || t.MaximumMiners != t.Matches {
			return t, errors.New(bondedQuorumError)
		}
		if err := CheckTrioStake(t.Matches, bonded.StakeMultiple); err != nil {
			return t, err
		}
		t.IsBonded, t.StakeMultiple, t.MinimumReputation = true, bonded.StakeMultiple, 0
		t.ChallengeWindowSeconds = int(bonded.ChallengeWindow / time.Second)
		t.DisclosureWindowSeconds = int(timing.Job.DefaultDisclosureWindow / time.Second)
	}
	if gross.Sign() > 0 {
		if s.cfg.Rewards == nil {
			return t, errors.New(missingProjectBudgetError)
		}
		ceiling, err := models.ParseSonicAmount(s.cfg.Rewards.MaximumPerRun)
		if err != nil || gross.Cmp(ceiling) > 0 {
			return t, errors.New(rewardAboveRunBudgetError)
		}
	}
	t.GroupReward = t.Reward
	share, rem := new(big.Int).QuoRem(gross, big.NewInt(int64(count)), new(big.Int))
	if rem.Sign() != 0 {
		return t, errors.New(indivisibleTaskBudgetError)
	}
	if t.IsBonded && share.Cmp(minimumBondedReward) < 0 {
		return t, fmt.Errorf(bondedRewardErrorFormat, formatAmount(share))
	}
	if _, err := legacyEstimate(share, t.MaximumMiners); err != nil {
		return t, err
	}
	t.Reward = formatAmount(share)
	if t.IsBonded {
		// Bonds are charged to the run budget like rewards: leave room to challenge and appeal every job once.
		bonds := new(big.Int).Mul(clientBondReserve(share), big.NewInt(int64(count)))
		ceiling, err := models.ParseSonicAmount(s.cfg.Rewards.MaximumPerRun)
		if err != nil || new(big.Int).Add(gross, bonds).Cmp(ceiling) > 0 {
			return t, errors.New(bondedBudgetError)
		}
	}
	// Free work for pinned miners needs no chain: the first node reads every replica's sealed artifacts itself, so
	// a quorum compares digests it computed, and nothing is paid that a commitment would have to protect.
	if s.cfg.Sonic == nil && (!t.IsPrivate || t.Reward != zeroReward) {
		return t, errors.New(sonicRequiredForTaskError)
	}
	// A release stage's outputs can be published: one unpinned miner must not decide them.
	if s.isRelease && !t.IsPrivate && t.Matches < minimumReleaseMatches {
		return t, errors.New(unverifiedReleaseError)
	}
	lifetime := t.lifetimeFor(s.admission, timing.Job)
	if s.cfg.Sonic != nil && (time.Duration(t.TimeoutSeconds)*time.Second > timing.Job.MaximumTimeout || lifetime > timing.Job.MaximumLifetime) {
		return t, errors.New(jobBoundsError)
	}
	return t, nil
}

// Pin once before sharding so all replicas sign the same immutable identities.
func (s *Session) pinImage(ctx context.Context, image string) (imagePins, error) {
	resolve := sync.OnceValues(func() (imagePins, error) {
		pinned, err := script.ResolveDockerImage(ctx, image)
		if err != nil {
			return imagePins{}, err
		}
		manifest, err := script.ResolveMinerManifest(ctx, pinned)
		return imagePins{pinned, manifest}, err
	})
	cached, _ := s.images.LoadOrStore(image, resolve)
	return cached.(func() (imagePins, error))()
}
