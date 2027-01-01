package mining

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/minerstage"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	unisolatedExecutionError        = "miners require isolated Docker execution with network disabled"
	insufficientCapacityError       = "miner capacity cannot accommodate the configured resource limits"
	excessiveResourcesError         = "task requires more CPU or memory than this miner permits"
	outsideTaskPoolError            = "miner is outside this task pool"
	publicMiningDisabledError       = "public mining is disabled"
	sonicRequiredError              = "paid or public job requires Sonic"
	unavailableAssignmentProofError = "Sonic assignment proof unavailable"
	unboundAssignmentError          = "assignment does not bind the pending request or deadline"
	expiredAssignmentError          = "miner assignment expired before execution"
	retiredOfferError               = "offer retired before admission"
	gitOnlyOfferMessage             = "free offer carries no Sonic job: this miner sends no transaction for it"
	lateOutcomeFormat               = "assignment %s passed its deadline before result publication was confirmed"
)

const (
	defaultCPU            = 100
	defaultMemoryBytes    = 1 << 30
	defaultProcesses      = 128
	maximumSlots          = 64
	taskSuffix            = "/offer"
	invalidMinerDirectory = "invalid miner working directory"
	invalidSourceError    = "miner requires an explicit Git project URL and a pinned Docker workload"
	// An offer carries the first node's own platform, so a miner serves only first nodes of its architecture.
	foreignPlatformFormat = "offer is for %s and this miner executes only %s: an offer carries its first node's platform"
	// A paid miner keeps settling and delivering for this long after the job's expiry.
	deliveryGrace           = 10 * time.Minute
	claimInfix              = "/claim/"
	outcomeInfix            = "/outcome/"
	minerFailureErrorFormat = "miner command failed for %s"
	unpaidResultError       = "Sonic job ended without paying this miner's result"
	irreproducibleError     = "a second run under another time zone, locale, path and CPU share gave a different digest"
	// A rerun halves the CPU share only while it keeps at least one core.
	minimumRerunCPU = 100
)

var taskRef = regexp.MustCompile(`^[a-f0-9]{32}/offer$`)

type assignmentVerifierx interface {
	signProposal(proposal, string) (string, error)
	verifyAssignment(context.Context, string, string) (int64, error)
	reportFailure(context.Context, string, [32]byte) error
}

type proposal struct{ Offer, Name, Wallet, WalletSignature string }
type approval struct {
	Pending  string
	Deadline int64
}
type pickup struct {
	repo    models.MinerRepository
	id, ref string
}
type miner struct {
	factory       marketapi.Factoryx
	manifests     manifestCache
	cfg           *models.MinerConfig
	log           zerolog.Logger
	limits        minerCapacity
	groupedRunner minerstage.Run
	// exposure bounds the bonded rewards the miner takes from one client.
	exposure *exposureLedger
	// settling holds the jobs whose settlement a live assignment drives, for the duty sweep to leave alone.
	settling *settlingJobs
}

func capacity(cfg *models.MinerConfig) (minerCapacity, int, error) {
	limits := minerCapacity{MinerLimits: script.MinerLimits{CPUPercent: defaultCPU, MemoryBytes: defaultMemoryBytes, PIDs: defaultProcesses}, storage: defaultStorageBytes}
	count := cfg.Concurrency
	if count == 0 {
		count = 1
	}
	var err error
	if task := cfg.Isolation; task != nil {
		if task.Network != "" && task.Network != "disabled" || task.Runtime != "" && task.Runtime != models.RuntimeDocker {
			return limits, 0, errors.New(unisolatedExecutionError)
		}
		if task.CPU != "" {
			limits.CPUPercent, err = models.ParseCPUPercent(task.CPU)
			if err != nil {
				return limits, 0, err
			}
		}
		if task.Memory != "" {
			limits.MemoryBytes, err = models.ParseBytes(task.Memory)
			if err != nil {
				return limits, 0, err
			}
		}
	}
	if aggregate := cfg.Resources; aggregate != nil {
		if aggregate.CPU != "" {
			cpu, err := models.ParseCPUPercent(aggregate.CPU)
			if err != nil {
				return limits, 0, err
			}
			count = min(count, cpu/limits.CPUPercent)
		}
		if aggregate.Memory != "" {
			memory, err := models.ParseBytes(aggregate.Memory)
			if err != nil {
				return limits, 0, err
			}
			count = min(count, int(memory/limits.MemoryBytes))
		}
		if aggregate.Storage != "" {
			if limits.storage, err = models.ParseBytes(aggregate.Storage); err != nil {
				return limits, 0, err
			}
		}
	}
	if count < 1 || count > maximumSlots {
		return limits, 0, errors.New(insufficientCapacityError)
	}
	if limits.storage/int64(count) < storageBlockBytes {
		return limits, 0, errStorageLimit
	}
	return limits, count, nil
}

// Serve runs a miner without grouped stage support.
func Serve(ctx context.Context, cfg *models.MinerConfig, log zerolog.Logger, factories ...marketapi.Factoryx) error {
	return ServeWithOptions(ctx, cfg, ServeOptions{Log: log, Factory: configuredFactory(factories)})
}

// ServeOptions supplies the backend and the optional grouped stage executor.
type ServeOptions struct {
	Log             zerolog.Logger
	Factory         marketapi.Factoryx
	RunGroupedStage minerstage.Run
}

// ServeWithOptions runs a miner with the supplied execution capabilities.
func ServeWithOptions(ctx context.Context, cfg *models.MinerConfig, options ServeOptions) error {
	log := options.Log
	if cfg == nil || cfg.Repositories == nil || len(cfg.Repositories.Include) == 0 || cfg.Name == "" {
		return errors.New(invalidSourceError)
	}
	limits, count, err := capacity(cfg)
	if err != nil {
		return err
	}
	if err := checkMinerJournal(ctx, cfg, log, options.Factory); err != nil {
		return err
	}
	key, err := signingKey(cfg.IdentityKeyEnv)
	if err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "dispat-miner-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	mailboxes := make([]*mailbox, len(cfg.Repositories.Include))
	for i, repo := range cfg.Repositories.Include {
		mailboxes[i], err = newMailbox(ctx, root, repo, key)
		if err != nil {
			return err
		}
	}
	limits.storage, err = slotStorage(ctx, root, limits.storage, count)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	active := make(chan struct{}, count)
	stop := make(chan error, count)
	seen := map[string]bool{}
	caps, err := parseBondedCaps(cfg.Economics)
	if err != nil {
		return err
	}
	m := miner{
		factory: options.Factory, cfg: cfg, log: log, limits: limits, groupedRunner: options.RunGroupedStage,
		exposure: newExposureLedger(caps, log), settling: newSettlingJobs(),
	}
	workers.Go(func() {
		if err := resumeReveals(ctx, cfg, log, m.factory); err != nil {
			log.Warn().Err(err).Msg("journaled Sonic reveals not resumed")
		}
	})
	workers.Go(func() {
		if err := serveDuty(ctx, cfg, limits, m.settling, log, m.factory); err != nil {
			log.Warn().Err(err).Msg("bonded jobs and jury duty not served")
		}
	})
	log.Info().Int("slots", count).Int64("storageBytesPerSlot", limits.storage).Msg("miner started")
	// unlisted marks the repositories whose offers could not be listed, so each outage is reported once.
	unlisted := make([]bool, len(mailboxes))
	for {
		current := map[string]bool{}
		for i, repo := range cfg.Repositories.Include {
			box := mailboxes[i]
			offers, err := box.list(ctx, box.source, "*"+taskSuffix, listingRefPrefix+"*"+listingOfferSuffix)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// A project that cannot be reached, or took its repository down, stops no other work: the
				// duty loop must still appeal, seed and deliver.
				if !unlisted[i] {
					log.Warn().Err(err).Str("repository", repo.URL).Msg("offers of a repository not listed; retrying while serving the others and the duty")
				}
				unlisted[i] = true
				continue
			}
			if unlisted[i] {
				log.Info().Str("repository", repo.URL).Msg("offers of a repository listed again")
			}
			unlisted[i] = false
			for ref, id := range offers {
				if !taskRef.MatchString(ref) && !listingTaskRef.MatchString(ref) {
					continue
				}
				current[id] = true
				if seen[id] {
					continue
				}
				select {
				case active <- struct{}{}:
				default:
					continue
				}
				seen[id] = true
				work := pickup{repo, id, ref}
				workers.Go(func() {
					defer func() { <-active }()
					if err := m.pick(ctx, work); err != nil {
						if errors.Is(err, script.ErrProcessGroupUnsettled) || errors.Is(err, errWriteDenied) || errors.Is(err, errStorageCleanup) {
							select {
							case stop <- err:
							default:
							}
							cancel()
							return
						}
						log.Warn().Err(err).Str("offer", work.id).Msg("miner assignment skipped or interrupted")
					}
				})
			}
		}
		for id := range seen {
			if !current[id] {
				delete(seen, id)
			}
		}
		select {
		case <-ctx.Done():
			select {
			case err := <-stop:
				return err
			default:
				return ctx.Err()
			}
		case <-time.After(pollInterval):
		}
	}
}

var errWriteDenied = errors.New(artifactsAccessError)

func (m *miner) pick(ctx context.Context, p pickup) (failure error) {
	key, err := signingKey(m.cfg.IdentityKeyEnv)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "dispat-pickup-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			failure = errors.Join(failure, errStorageCleanup, err)
		}
	}()
	ctx, finish, err := watchStorage(ctx, dir, m.limits.storage)
	if err != nil {
		return err
	}
	defer func() {
		if err := finish(); err != nil {
			failure = errors.Join(failure, err)
		}
	}()
	checkStorage := func() error { _, err := remainingStorage(ctx, dir, m.limits.storage); return err }
	box, err := newMailbox(ctx, dir, p.repo, key)
	if err != nil {
		return err
	}
	job, projectKey, err := box.readOffer(ctx, p.ref, p.id)
	if err != nil {
		return err
	}
	if err := checkStorage(); err != nil {
		return err
	}
	if job.offerRef() != p.ref || job.Project != p.repo.URL || job.ArtifactsRepository != box.artifacts || projectKey != p.repo.ProjectKey || !filepath.IsLocal(job.Directory) {
		return errors.New(invalidSourceError)
	}
	if job.Platform != script.MinerPlatform {
		return fmt.Errorf(foreignPlatformFormat, job.Platform, script.MinerPlatform)
	}
	if m.limits.CPUPercent < job.MinimumCPU || m.limits.MemoryBytes < job.MinimumMemory {
		return errors.New(excessiveResourcesError)
	}
	if len(job.Miners) > 0 && !slices.Contains(job.Miners, m.cfg.Name) {
		return errors.New(outsideTaskPoolError)
	}
	if !job.Terms.IsPrivate && !m.cfg.Repositories.AllowPublic {
		return errors.New(publicMiningDisabledError)
	}
	if job.hasStageSpans() && m.groupedRunner == nil {
		return errGroupedStageRunnerUnavailable
	}
	settlement := ctx
	ctx, cancel := context.WithDeadline(ctx, time.Unix(job.ExpiresAt, 0))
	defer cancel()
	if len(job.Listings) != 0 && job.Terms.IsBonded {
		return errors.New(bondedListingError)
	}
	var chain Chainx
	var wallet string
	terms := job.Terms
	if job.JobID != "" {
		if err := checkJobID(job.JobID); err != nil {
			return err
		}
		chain, err = MinerChain(ctx, m.cfg, m.log, m.factory)
		if err != nil {
			return err
		}
		defer chain.Close()
		terms, wallet, err = chain.Inspect(ctx, job)
		if err != nil {
			return err
		}
	} else if !terms.IsPrivate || terms.Reward != zeroReward {
		return errors.New(sonicRequiredError)
	}
	if chain == nil {
		m.log.Debug().Str("offer", p.id).Msg(gitOnlyOfferMessage)
		// The coordinator reads the signed Git history during admission.
		// Never rely on client-supplied scores or gas costs.
		terms.MinimumReputation, terms.MinerScore, terms.ClientScore, terms.EstimatedGas = 0, 0, 0, ""
	}
	eligibilityConfig := m.cfg
	// Eligibility compares the atom scale common to the signed legacy offer.
	// Use the locally configured ceiling normalized by the selected backend.
	if gas, ok := chain.(interface{ configuredGasBudget() string }); ok && m.cfg.Economics != nil {
		if normalized := gas.configuredGasBudget(); normalized != m.cfg.Economics.MaximumGasPerAttempt {
			config := *m.cfg
			economics := *m.cfg.Economics
			economics.MaximumGasPerAttempt = normalized
			config.Economics = &economics
			eligibilityConfig = &config
		}
	}
	if err := Eligible(eligibilityConfig, p.repo, terms); err != nil {
		return err
	}
	if terms.IsBonded && chain != nil {
		if err := m.exposure.admit(ctx, chain, job.JobID, terms); err != nil {
			return err
		}
		defer m.exposure.release(job.JobID)
	}
	if err := m.manifests.verify(ctx, job); err != nil {
		return err
	}
	root, err := box.materialize(ctx, job.Source)
	if err != nil {
		return err
	}
	if err := checkStorage(); err != nil {
		return err
	}
	task, err := prepareRun(ctx, root, job, m.limits.MinerLimits, m.log, m.groupedRunner)
	if err != nil {
		return err
	}
	if err := box.probe(ctx); err != nil {
		return errors.Join(errWriteDenied, err)
	}
	if err := checkStorage(); err != nil {
		return err
	}
	request := proposal{Offer: p.id, Name: m.cfg.Name, Wallet: wallet}
	var verifier assignmentVerifierx
	if chain != nil {
		var ok bool
		verifier, ok = chain.(assignmentVerifierx)
		if !ok {
			return errors.New(unavailableAssignmentProofError)
		}
		key := base64.RawURLEncoding.EncodeToString(box.private.Public().(ed25519.PublicKey))
		request.WalletSignature, err = verifier.signProposal(request, key)
		if err != nil {
			return err
		}
		if err := chain.Claim(ctx, job.JobID); err != nil {
			return err
		}
	}
	name := job.refRoot() + "/pending/" + nonce()
	pending, err := box.publish(ctx, box.artifacts, name, request)
	if err != nil {
		return err
	}
	var accepted approval
	oid, err := box.await(ctx, box.source, job.refRoot()+"/assigned/"+pending, projectKey, &accepted)
	if err != nil {
		return err
	}
	if accepted.Pending != pending || accepted.Deadline > job.ExpiresAt {
		return errors.New(unboundAssignmentError)
	}
	deadline := min(accepted.Deadline, time.Now().Unix()+int64(terms.TimeoutSeconds))
	if chain != nil {
		confirmed, err := verifier.verifyAssignment(ctx, job.JobID, wallet)
		if err != nil {
			return err
		}
		deadline = min(deadline, confirmed) - int64(miningTimingOf(chain).Job.CommitMargin/time.Second)
	}
	if deadline <= time.Now().Unix() {
		return errors.New(expiredAssignmentError)
	}
	attempt, stop := context.WithDeadline(ctx, time.Unix(deadline, 0))
	defer stop()
	m.log.Info().Str("assignment", pending).Int("partition", job.Index).Bool(freeLogField, terms.isFree()).Msg("miner started task")
	result, err := task.run(attempt, pending, checkStorage)
	if err != nil {
		return err
	}
	if job.Terms.IsBonded && result.Success {
		// A juror runs later and elsewhere: commit stake only to a result that survives a perturbed second run.
		if err := m.rerun(attempt, dir, p.repo, key, job, pending, result, checkStorage); err != nil {
			m.log.Warn().Err(err).Str("assignment", pending).Msg("bonded task is not reproducible, reporting a failure instead of committing")
			result = outcome{Success: false, Log: err.Error()}
		}
	}
	result.Offer, result.Approval = p.id, oid
	ciphertext, err := result.seal(job.Recipient)
	if err != nil {
		return err
	}
	hash, err := result.digest(job)
	if !result.Success {
		hash, err = result.failureEvidence(job)
	}
	if err != nil {
		return err
	}
	var salt [32]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return err
	}
	if chain == nil {
		// The first node stops reading at the deadline and prunes the job: a later result would stay for good.
		err = attempt.Err()
		if err == nil {
			_, err = box.publish(attempt, box.artifacts, job.refRoot()+outcomeInfix+oid, ciphertext)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(attempt.Err(), context.DeadlineExceeded) {
				return fmt.Errorf(lateOutcomeFormat, pending)
			}
			return err
		}
		if !result.Success {
			return fmt.Errorf(minerFailureErrorFormat, pending)
		}
		return nil
	}
	if !result.Success && attempt.Err() == nil {
		if err := verifier.reportFailure(ctx, job.JobID, hash); err != nil {
			return err
		}
	}
	ref := job.refRoot() + "/outcome/" + oid
	if result.Success {
		// Journal before committing: a commitment that lands while its call fails still reveals after a restart,
		// and the duty sweep removes the record once the job ended either way.
		remember := func() error { return rememberPinnedDelivery(ctx, chain, box, job, ref, hash, ciphertext) }
		if job.Terms.IsBonded {
			remember = func() error {
				if err := rememberBonded(ctx, chain, job); err != nil {
					return err
				}
				return m.exposure.commit(ctx, chain, job.JobID)
			}
		}
		if err := remember(); err != nil {
			return err
		}
		if err := chain.Commit(ctx, job.JobID, hash, salt); err != nil {
			return err
		}
		if job.Terms.IsBonded && m.cfg.SourceMirror != "" {
			m.mirrorSource(ctx, chain, box, job)
		}
	}
	claim, err := result.claim(hash).seal(job.Recipient)
	if err != nil {
		return err
	}
	// Tell the client the digest only once enough results are committed: a wallet of the client's own
	// can then no longer commit a copy of it.
	if result.Success {
		if err = awaitCommitments(ctx, chain, job); err != nil {
			return err
		}
	}
	if _, err = box.publish(ctx, box.artifacts, job.refRoot()+claimInfix+oid, claim); err != nil {
		return err
	}
	if !result.Success {
		return fmt.Errorf(minerFailureErrorFormat, pending)
	}
	// Disclose as soon as the contract allows; waiting for the client's seal ref would let a silent
	// client cost this miner its points.
	if err = awaitDisclosure(ctx, chain, job.JobID); err != nil {
		return err
	}
	if err = chain.Reveal(ctx, job.JobID, hash, salt); err != nil {
		return err
	}
	paid := paidDelivery{chain: chain, box: box, job: job, ref: ref, hash: hash, ciphertext: ciphertext, log: m.log, settling: m.settling}
	if err := paid.deliver(settlement); err != nil || job.Terms.IsBonded {
		return err
	}
	return forgetPinnedDelivery(ctx, chain, job)
}

// mirrorSource pushes a committed bonded job's source to the miner's mirror and journals it for the duty to
// announce if the job is disputed. A miner that cannot mirror still serves the job: only its defence against a
// client that withholds its repository is gone, and it says so.
func (m *miner) mirrorSource(ctx context.Context, chain Chainx, box *mailbox, job Work) {
	if err := box.mirrorSource(ctx, m.cfg.SourceMirror, job.Source, job.JobID); err != nil {
		m.log.Warn().Err(err).Str("job", job.JobID).Msg("bonded job's source not mirrored: if its client withholds its repository, the jury has no inputs to clear this miner's result")
		return
	}
	if err := rememberMirror(ctx, chain, job, m.cfg.SourceMirror); err != nil {
		m.log.Warn().Err(err).Str("job", job.JobID).Msg("bonded job's source mirror not journaled: a dispute will not announce it")
		return
	}
	m.log.Debug().Str("job", job.JobID).Msg("mirrored a bonded job's source")
}

// paidDelivery is a miner's revealed result waiting for its payout: deliver settles the job when its client does
// not, and releases the artifacts to the client only after the contract has paid this digest.
type paidDelivery struct {
	chain      Chainx
	box        *mailbox
	job        Work
	ref        string
	hash       [32]byte
	ciphertext []byte
	log        zerolog.Logger
	// settling tells this process's duty sweep that the job's settlement is driven here; nil in tests.
	settling *settlingJobs
	// poll uses the chain profile, and now time.Now, outside tests. The delivery's deadline is on the real clock: a test's
	// clock starts from it.
	poll time.Duration
	now  func() time.Time
}

func (d paidDelivery) deliver(ctx context.Context) error {
	ctx, cancel := context.WithDeadline(ctx, time.Unix(d.job.ExpiresAt, 0).Add(deliveryGrace))
	defer cancel()
	defer d.settling.hold(d.job.JobID)()
	settler := newFallbackSettler(d.chain, d.job, d.hash, d.log.With().Str("job", d.job.JobID).Logger())
	if d.now != nil {
		settler.now = d.now
	}
	poll := d.poll
	if poll == 0 {
		poll = miningTimingOf(d.chain).PollInterval
	}
	for {
		status, paid, err := d.chain.Settlement(ctx, d.job.JobID)
		switch {
		case err != nil:
			// One failed read must not hand the job to the duty sweep, which would start its wait again: read
			// again until the deadline, and return the failure then.
			d.log.Debug().Err(err).Str("job", d.job.JobID).Msg("Sonic job not read; reading it again at the next poll")
		case status == jobStatusAccepted && paid == d.hash:
			_, err = d.box.publish(ctx, d.box.artifacts, d.ref, d.ciphertext)
			return err
		// A bonded payout waits for its challenge window and maybe a jury: the duty sweep delivers once paid.
		case d.job.Terms.IsBonded && (status == jobStatusChallengeable && paid == d.hash || status == jobStatusDisputed):
			if err := rememberDelivery(ctx, d.chain, d.box, d.job, d.ref, d.hash, d.ciphertext); err != nil {
				return err
			}
			d.log.Info().Str("job", d.job.JobID).Msg("bonded artifacts held until their payout is final")
			return nil
		case status != jobStatusOpen:
			return errors.New(unpaidResultError)
		default:
			settler.report(settler.settle(ctx))
		}
		select {
		case <-ctx.Done():
			if err != nil {
				return err
			}
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

func awaitCommitments(ctx context.Context, chain Chainx, job Work) error {
	for {
		committed, err := chain.Commitments(ctx, job.JobID)
		if err != nil || committed >= job.Terms.Matches {
			return err
		}
		disclosable, err := chain.IsDisclosable(ctx, job.JobID)
		if err != nil || disclosable {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(miningTimingOf(chain).PollInterval):
		}
	}
}

func awaitDisclosure(ctx context.Context, chain Chainx, id string) error {
	for {
		ready, err := chain.IsDisclosable(ctx, id)
		if err != nil || ready {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(miningTimingOf(chain).PollInterval):
		}
	}
}

func (m *mailbox) await(ctx context.Context, remote, ref, signer string, body any) (string, error) {
	patterns := []string{ref}
	id, _, waitingForApproval := strings.Cut(ref, "/assigned/")
	offerRef := id + taskSuffix
	if strings.HasPrefix(id, listingRefPrefix) {
		offerRef = id + listingOfferSuffix
	}
	if waitingForApproval {
		patterns = append(patterns, offerRef)
	}
	for {
		refs, err := m.list(ctx, remote, patterns...)
		if err != nil {
			return "", err
		}
		if id, ok := refs[ref]; ok {
			key, err := m.read(ctx, remote, ref, id, body)
			if err != nil {
				return "", err
			}
			if key != signer {
				return "", errors.New(badSignature)
			}
			return id, nil
		}
		if waitingForApproval && refs[offerRef] == "" {
			return "", errors.New(retiredOfferError)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// preparedRun is a materialized task ready to run in the pinned Docker runtime.
type preparedRun struct {
	runner        *script.DockerRuntime
	root, workdir string
	job           Work
	stage         []minerstage.Phase
	groupedRunner minerstage.Run
	// extraEnv perturbs a reproducibility rerun.
	extraEnv []string
}

func prepareRun(ctx context.Context, root string, job Work, limits script.MinerLimits, log zerolog.Logger, grouped ...minerstage.Run) (preparedRun, error) {
	if err := job.checkGroupedStage(); err != nil {
		return preparedRun{}, err
	}
	if job.hasStageSpans() && (len(grouped) != 1 || grouped[0] == nil) {
		return preparedRun{}, errGroupedStageRunnerUnavailable
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return preparedRun{}, err
	}
	workdir := filepath.Join(root, job.Directory)
	if resolved, err := filepath.EvalSymlinks(workdir); err != nil || resolved != workdir {
		return preparedRun{}, errors.New(invalidMinerDirectory)
	}
	if info, err := os.Stat(workdir); err != nil || !info.IsDir() {
		return preparedRun{}, errors.New(invalidMinerDirectory)
	}
	if err := validateOutputPaths(job.Outputs); err != nil {
		return preparedRun{}, err
	}
	runner := script.NewMinerDockerRuntime(root, models.Runtime{Type: models.RuntimeDocker, Image: job.Manifest}, nil, log, limits)
	listings, err := script.NewMinerListings(job.Listings)
	if err != nil {
		return preparedRun{}, err
	}
	if job.hasStageSpans() {
		stage, err := prepareGroupedMiningStage(ctx, root, job, limits, listings, log)
		return preparedRun{root: root, workdir: workdir, job: job, stage: stage, groupedRunner: grouped[0]}, err
	}
	runner.SetMinerListings(listings)
	if err := runner.Validate(ctx); err != nil {
		return preparedRun{}, err
	}
	return preparedRun{runner: runner, root: root, workdir: workdir, job: job}, nil
}

// run executes the task's commands and collects its declared outputs. A failed command is a result, not an
// error; an error means the run itself cannot be trusted.
func (p preparedRun) run(attempt context.Context, assignment string, checkStorage func() error) (_ outcome, failure error) {
	job := p.job
	// The log is not part of the digest, so truncating it cannot change the verdict.
	logs := &boundedBuffer{limit: maxLogBytes, isTruncating: true}
	env := []string{"DISPAT_SHARD_INDEX=" + strconv.Itoa(job.Index), "DISPAT_SHARD_COUNT=" + strconv.Itoa(job.Count), "DISPAT_TASK_ID=" + job.Task, "DISPAT_ASSIGNMENT_ID=" + assignment}
	if job.SourceDateEpoch > 0 {
		env = append(env, "SOURCE_DATE_EPOCH="+strconv.FormatInt(job.SourceDateEpoch, 10))
	}
	env = append(env, p.extraEnv...)
	if job.hasStageSpans() {
		env = append(env, "DISPAT_OUTPUTS=", "DISPAT_ARTIFACTS=")
		return p.runGroupedStage(attempt, env, logs, checkStorage)
	}
	if len(job.Listings) != 0 {
		// Keep the file under the monitored assignment and outside the source
		// tree so collecting declared artifacts cannot include it.
		file, err := os.CreateTemp(filepath.Dir(p.root), "dispat-output-*")
		if err != nil {
			return outcome{}, err
		}
		path := file.Name()
		defer func() { failure = errors.Join(failure, os.Remove(path)) }()
		if err := file.Close(); err != nil {
			return outcome{}, err
		}
		env = append(env, "DISPAT_OUTPUT="+path, "DISPAT_OUTPUTS=", "DISPAT_ARTIFACT="+path, "DISPAT_ARTIFACTS=")
	}
	commands := job.Commands
	if len(commands) == 0 {
		commands = []string{job.Command}
	}
	var err error
	for _, command := range commands {
		if err := checkStorage(); err != nil {
			return outcome{}, err
		}
		err = p.runner.Run(attempt, p.workdir, command, env, logs, logs)
		if storageErr := checkStorage(); storageErr != nil {
			return outcome{}, errors.Join(err, storageErr)
		}
		if err != nil {
			break
		}
	}
	if errors.Is(err, script.ErrProcessGroupUnsettled) {
		return outcome{}, err
	}
	result := outcome{Success: err == nil, Log: logs.String()}
	if result.Success {
		result.Artifacts, err = collect(p.root, job.Outputs)
		if err != nil {
			return outcome{}, err
		}
	}
	return result, nil
}

// rerunEnv perturbs what a reproducible task must not depend on: time zone and locale. The container's
// hostname and the host path of the source already differ per run. A dependence on the date or on a time
// bomb cannot be detected this way: the rerun happens minutes, not days, after the first.
var rerunEnv = []string{"TZ=Pacific/Kiritimati", "LANG=tr_TR.UTF-8", "LC_ALL=tr_TR.UTF-8"}

// rerun materializes the source again under another path, runs the task with a perturbed environment and half
// the CPU, and refuses a different digest.
func (m *miner) rerun(ctx context.Context, dir string, repo models.MinerRepository, key ed25519.PrivateKey, job Work, pending string, first outcome, checkStorage func() error) error {
	second := filepath.Join(dir, "rerun")
	if err := os.Mkdir(second, 0700); err != nil {
		return err
	}
	box, err := newMailbox(ctx, second, repo, key)
	if err != nil {
		return err
	}
	root, err := box.materialize(ctx, job.Source)
	if err != nil {
		return err
	}
	limits := m.limits.MinerLimits
	if limits.CPUPercent >= 2*minimumRerunCPU {
		limits.CPUPercent /= 2
	}
	task, err := prepareRun(ctx, root, job, limits, m.log, m.groupedRunner)
	if err != nil {
		return err
	}
	task.extraEnv = rerunEnv
	again, err := task.run(ctx, pending, checkStorage)
	if err != nil {
		return err
	}
	want, err := first.digest(job)
	if err != nil {
		return err
	}
	got, err := again.digest(job)
	if err != nil {
		return err
	}
	if want != got {
		return errors.New(irreproducibleError)
	}
	return nil
}
