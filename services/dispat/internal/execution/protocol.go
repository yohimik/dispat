// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// What travels through a mailbox, and what each message is called.
//
// A task branch starts with an inert reservation and carries one attempt as
// a first-parent message chain. Assignment secondary parents carry exact
// source and predecessor objects. A separate signed slot ref tells a worker
// which task branch to fetch. Ref names route work; signed messages authorize it.
//
// Everything here is data and pure functions over it, so both parties read
// one description of the protocol rather than two agreeing ones.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	public "github.com/yohimik/dispat/pkg/models"
)

// ProtocolVersion is the version every message states and every reader
// requires exactly. There is no negotiation: two nodes of one run execute one
// engine's plan, and a message a reader does not fully understand is a
// message it must not act on.
const ProtocolVersion = 2

// The kinds of work an assignment may carry. The kind is a diagnostic label
// in the branch name and a decision in the signed message: it is what a
// serving node reads to know whether the work is something it performs.
const (
	// KindProbe asks a node what it is. It runs no command, consumes no
	// capacity and is what preflight dispatches to every configured worker
	// before anything else is sent anywhere.
	KindProbe = "probe"
	// KindBuild is one package's build stage.
	KindBuild = "build"
	// KindStage is one package's frame of any other delegable stage, such as
	// the test stage. The assignment names the stage, which is what its
	// scripts read as DISPAT_STAGE and what its hooks are named after; the
	// build keeps a kind of its own. Publish runs on the orchestrator.
	KindStage = "stage"
	// KindPublish is retained to recognize and refuse legacy assignments.
	KindPublish = "publish"
	// KindPrepare is a build of a provider that this run does not release,
	// performed so that its outputs can reach a consumer.
	KindPrepare = "prepare"
	// KindRun is one package's task of a command sweep: the commands one
	// declared script binds for that package, run as `dispat run` runs them
	// and never as a stage of a release (§28.10).
	KindRun = "run"
	// KindSnapshot names a legacy transport branch, never a v2 task.
	KindSnapshot = "snapshot"
	// KindRelay names a legacy copied-result branch, never a v2 task.
	KindRelay = "relay"
	// KindSlot labels the per-node dispatch notice, which runs no command.
	KindSlot = "slot"
)

// PreflightTask is the task name a probe is issued under, and the one task
// name that is not a package's: a probe is not part of the plan. It is the
// same on every node, because the run and the node already tell two probes
// apart, and it is stated here rather than at the orchestrator because a
// serving node remembers the work it answered by that name.
const PreflightTask = "preflight"

// MessageKind is one message of the protocol and, at the same time, the name
// its blob takes in the commit tree and the state the branch is in once that
// commit is on it. The three are deliberately one word: a reader that has
// fetched a tip knows the state of the branch from the file it found, without
// a second field anybody could disagree with.
type MessageKind string

// The messages, in the order one attempt produces them.
const (
	// MessageReservation is an inert, node-neutral task attempt.
	MessageReservation MessageKind = "reservation"
	// MessageSlot is one node's signed dispatch index entry.
	MessageSlot MessageKind = "slot"
	// MessageAssignment binds a reservation to exact work, node and inputs.
	MessageAssignment MessageKind = "assignment"
	// MessageClaim is the worker taking the assignment, which it does only
	// when it has a free slot for it.
	MessageClaim MessageKind = "claim"
	// MessagePending is the worker's signed, immutable pickup branch root.
	MessagePending MessageKind = "pending"
	// MessageReady is retained for reading and refusing legacy publish chains.
	MessageReady MessageKind = "ready"
	// MessageGo is retained for reading and refusing legacy publish chains.
	MessageGo MessageKind = "go"
	// MessageResult is the terminal report of one attempt.
	MessageResult MessageKind = "result"
	// MessageCancel is the orchestrator withdrawing an attempt.
	MessageCancel MessageKind = "cancel"
	// MessageAck is the worker confirming that the cancelled attempt has
	// stopped, which is what lets its capacity be reused.
	MessageAck MessageKind = "ack"
)

// The three statuses a result reports. They are distinct from the run's own
// package outcomes: a task says what became of the work it was given, and
// what that means for a release is the orchestrator's to decide.
const (
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// messageDir is the one folder every transport tree puts its message in, so
// that build outputs travelling in the same tree can never collide with the
// protocol's own files. One message's document is `<kind>.json` inside it and
// the signature over its exact bytes is `<kind>.sig` beside it.
const messageDir = "dispat"

// outputsDir is the folder a result's captured build outputs travel in, beside
// the message folder rather than inside it. A reader never looks anything up
// by that name: the signed result names the tree by object id, and the folder
// exists so that a push of the commit sends the blobs.
const outputsDir = "outputs"

// branchPrefix retains the node-addressed probe namespace. V2 task refs are
// node-neutral and slot refs use their own per-node prefix.
const branchPrefix = "dispat-worker-"

// FormatBranchPrefix is the legacy and probe namespace addressed to one node.
// A worker named `build` also matches `build-a`'s probe branches; the signed
// message, not the name, decides what the worker accepts.
func FormatBranchPrefix(node string) string { return branchPrefix + node + "-" }

// FormatBranchPattern is the single ref pattern one node polls its mailbox
// with, which is what keeps one node's poll independent of how much work
// every other node has.
func FormatBranchPattern(node string) string { return "refs/heads/" + FormatBranchPrefix(node) + "*" }

// FormatBranch names one attempt's coordination branch:
// `dispat-worker-<id>-<YYYYMMDD>-<kind>-<32 hex>` (§28.4).
//
// The date and the kind are labels for a person reading `git branch` on a
// mailbox, and nothing ever parses them back: a node that trusted the date
// would be trusting the clock of whoever created the branch, and a node that
// trusted the kind would be executing work the signature never covered. The
// randomness is what makes the name unique, and it is cryptographic because
// guessing a name must not let anybody address a node.
func FormatBranch(node, kind string, at time.Time) string {
	return FormatBranchPrefix(node) + at.UTC().Format("20060102") + "-" + kind + "-" + formatRandomHex(16)
}

const reservationBranchPrefix = "dispat-task-"
const slotBranchPrefix = "dispat-slot-"
const choreographyTaskBranchSeparator = "-"
const choreographyTaskHashPrefixBytes = 16
const compiledClaimAssignmentDomain = "assignment:"

// FormatChoreographyTaskBranch names the one authoritative ref of a logical
// task across every attempt. No node or attempt is in the ref name: competing
// workers must race on one CAS domain rather than different replicas.
func FormatChoreographyTaskBranch(run, task string) string {
	sum := sha256.Sum256([]byte(task))
	return reservationBranchPrefix + run + choreographyTaskBranchSeparator + hex.EncodeToString(sum[:choreographyTaskHashPrefixBytes])
}

// CompiledClaimInputDigest binds a compilation-mode claim to the complete
// signed Assignment commit, including its exact source and provider inputs.
// Interpretation mode derives its input digest from accepted input events.
func CompiledClaimInputDigest(assignmentOID string) string {
	sum := sha256.Sum256([]byte(compiledClaimAssignmentDomain + assignmentOID))
	return hex.EncodeToString(sum[:])
}

// FormatReservationBranch names one inert attempt without choosing a node.
// The task digest keeps arbitrary package names out of a Git ref. Its signed
// reservation still carries the complete task name and is the authority.
func FormatReservationBranch(run, task string, attempt int) string {
	sum := sha256.Sum256([]byte(task))
	return reservationBranchPrefix + run + "-" + hex.EncodeToString(sum[:16]) +
		"-" + strconv.Itoa(attempt)
}

// FormatSlotPrefix isolates one node's fixed dispatch slots. A digest avoids
// one node name being a prefix of another node name in ref listings.
func FormatSlotPrefix(node string) string {
	sum := sha256.Sum256([]byte(node))
	return slotBranchPrefix + hex.EncodeToString(sum[:16]) + "-"
}

// FormatSlotPattern is the only new task-index pattern a worker polls.
func FormatSlotPattern(node string) string { return "refs/heads/" + FormatSlotPrefix(node) + "*" }

// FormatSlotBranch names one reusable dispatch slot for a run and node.
func FormatSlotBranch(node, run string, slot int) string {
	return FormatSlotPrefix(node) + run + "-" + strconv.Itoa(slot)
}

// ResolveBranchKindHint is the kind segment of a coordination branch name, and
// the empty string for a name that is not shaped like one.
//
// It is a hint and says so: the name is written by whoever created the branch,
// so nothing a node acts on may be decided by it. What it is good for is the
// opposite decision, refusing to act: a branch whose name says it carries a
// prepared input state or a relayed result is not an assignment addressed to
// anybody, so a node skips it instead of reading a repository tree and
// reporting that it holds no message. The signed message is still the whole
// authority for every branch that is not skipped.
//
// The segments are read from the right because a node name may itself hold
// hyphens: the last three fields of `dispat-worker-<id>-<date>-<kind>-<hex>`
// are the date, the kind and the randomness, whatever the id spelled.
func ResolveBranchKindHint(branch string) string {
	fields := strings.Split(branch, "-")
	if len(fields) < 5 || !strings.HasPrefix(branch, branchPrefix) {
		return ""
	}
	return fields[len(fields)-2]
}

// IsBranchCarryingWork reports whether a branch name could name work a node is
// asked to perform, which every name that is not a prepared input state or a
// relayed result could.
//
// A name this function rejects is skipped without being read, and a name it
// accepts is read and then believed only as far as its signature goes. It is
// stated as a positive question about work rather than as a list of the two
// transport kinds so that a kind added later is read rather than silently
// skipped: the safe default for an unknown name is to authenticate it.
func IsBranchCarryingWork(branch string) bool {
	switch ResolveBranchKindHint(branch) {
	case KindSnapshot, KindRelay:
		return false
	default:
		return true
	}
}

// FormatRunID names one run: 128 bits of randomness, which is what binds
// every assignment, claim and result of one release together without anything
// derived from a clock or a hostname.
func FormatRunID() string { return formatRandomHex(16) }

// FormatSweepGeneration names the ownership a command sweep's messages are
// bound to: a digest of the sweep's own run identity, one value per sweep.
//
// A sweep holds no release lock, so there is no lock object to derive a
// generation from, and it needs none: it authorizes no effect a generation
// would have to fence (§28.10). What the generation still does is what it does
// for a release, which is reject a duplicate or stale message, and a value
// drawn from a fresh run identity does that exactly as well. The prefix keeps
// it apart from anything else ever digested from the same run identity.
func FormatSweepGeneration(run string) string {
	sum := sha256.Sum256([]byte("dispat-sweep-generation\x00" + run))
	return hex.EncodeToString(sum[:16])
}

// formatRandomHex is n cryptographically random bytes as lowercase hex.
//
// crypto/rand.Read is documented never to fail and always to fill its buffer
// (it stops the program if the system source is broken), so the error it
// returns for compatibility is deliberately not turned into an arm nothing
// could ever take.
func formatRandomHex(n int) string {
	value := make([]byte, n)
	_, _ = rand.Read(value)
	return hex.EncodeToString(value)
}

// Header is what every message of the protocol carries, whatever it is.
//
// It is one struct embedded in each message rather than repeated fields,
// because the acceptance rules are asked of the header alone: a node decides
// whether a message is authentically this run's, addressed to it, and on the
// branch it was found on, before it looks at anything the message is about.
type Header struct {
	// Protocol is ProtocolVersion, matched exactly by every reader.
	Protocol int `json:"protocol"`
	// Kind is the work the branch carries: one of the Kind constants above.
	Kind string `json:"kind"`
	// Run is the run this message belongs to (FormatRunID).
	Run string `json:"run"`
	// PlanDigest names the fixed plan the run executes (§28.3), so a node can
	// refuse work belonging to another planning of the same repository.
	PlanDigest string `json:"planDigest"`
	// Task is the unit of work inside the run, stable across its attempts.
	Task string `json:"task"`
	// Attempt counts from one and distinguishes two attempts of one task,
	// which is what makes (run, task, attempt) the triple a replay is
	// recognised by.
	Attempt int `json:"attempt"`
	// Generation names the ownership the run holds, derived from the release
	// lock objects (§28.3), so an authorization from an earlier acquisition
	// is recognisably not this one's.
	Generation string `json:"generation"`
	// Node is the name of the node the work is addressed to, compared byte
	// for byte with the serving node's own name.
	Node string `json:"node"`
	// Branch is the coordination branch this message may appear on, compared
	// with the ref it was actually found on so that a message cannot be
	// replayed onto a branch of another attempt.
	Branch string `json:"branch"`
	// IssuedAt is when the message was written, in RFC3339. It bounds replay
	// and nothing else: no scheduling decision is made from it, because it is
	// the writer's clock rather than the reader's.
	IssuedAt string `json:"issuedAt"`
}

// Reservation is a signed, inert attempt created before execution begins.
// Its Header.Node is empty because placement is decided at readiness, and
// it has no source snapshot, commands or publication authority.
type Reservation struct {
	Header
	// V3 has one branch per logical task. The retained signed bootstrap is
	// its exact parent, and attempts advance this branch up to the bound.
	BootstrapOID string `json:"bootstrapOid,omitempty"`
	MaxAttempts  int    `json:"maxAttempts,omitempty"`
}

// SlotNotice points one worker's reusable dispatch slot at an activated
// assignment. An empty AssignmentOID is the initial inert notice. The
// assignment branch and object are both signed so the worker fetches only
// the exact task the orchestrator selected for this node.
type SlotNotice struct {
	Header
	BootstrapOID  string `json:"bootstrapOid,omitempty"`
	GraphRootOID  string `json:"graphRootOid,omitempty"`
	Sequence      uint64 `json:"sequence"`
	TaskBranch    string `json:"taskBranch,omitempty"`
	AssignmentOID string `json:"assignment,omitempty"`
}

// Assignment is one unit of work offered to one node.
//
// Everything a task needs travels here, because a worker never rediscovers
// policy or history from a transported checkout (§28.3): the configuration,
// the commands, the platforms and the permitted writes are the orchestrator's
// resolved input, and the fields below are that input rather than a summary
// of it. The fields the later gates fill are declared now and left empty, so
// that the document one gate writes is the document every gate reads.
type Assignment struct {
	Header
	// Weight is the exact signed physical slot demand for a v3 command task.
	Weight int `json:"weight,omitempty"`
	// A signed probe announces the first node's direct return channel and
	// independently compiled graph. Ordinary assignments leave these empty.
	ReturnEndpoint   string `json:"returnEndpoint,omitempty"`
	ReturnCertSHA256 string `json:"returnCertSha256,omitempty"`
	GraphDigest      string `json:"graphDigest,omitempty"`
	GraphRootOID     string `json:"graphRootOid,omitempty"`
	InputsDigest     string `json:"inputsDigest,omitempty"`
	TemplateDigest   string `json:"templateDigest,omitempty"`
	BindingsDigest   string `json:"bindingsDigest,omitempty"`
	DistributionMode string `json:"distributionMode,omitempty"`
	// BootstrapOID is the signed, retained run identity. Probe carriers
	// include it directly; later task and ledger roots keep it reachable.
	BootstrapOID string           `json:"bootstrapOid,omitempty"`
	PinnedInputs *PinnedRunInputs `json:"pinnedInputs,omitempty"`
	// Repositories are the checkouts the task needs, each with the exact
	// object id of the prepared input state it is to be materialized at.
	Repositories []AssignmentRepository `json:"repositories,omitempty"`
	// Package names the package the task belongs to and the folder its
	// commands run in, relative to its repository.
	Package *AssignmentPackage `json:"package,omitempty"`
	// Frame is the stage's script frame: the login that precedes it, the
	// hooks before and after, and the stage commands themselves.
	Frame *AssignmentFrame `json:"frame,omitempty"`
	// Script is the declared script a sweep task runs, and empty for every
	// other kind. It is the stage the task's commands read as DISPAT_STAGE,
	// `run:<script>`, which is how the same script names its stage when a
	// sweep runs it on one machine.
	Script string `json:"script,omitempty"`
	// Stage is the stage a frame of the generic kind belongs to, which is what
	// its scripts read as DISPAT_STAGE and what its hooks are named after.
	// Every other kind leaves it out, so their assignments read exactly as
	// they always have.
	Stage string `json:"stage,omitempty"`
	// Env are the computed DISPAT_* pairs of the stage, which are public
	// metadata of the run and carry no secret.
	Env []string `json:"env,omitempty"`
	// StaticEnv are the declared environment pairs exactly as the
	// configuration wrote them, unresolved. A pair naming a secret travels as
	// that reference and is expanded on the executing node from its own
	// environment, so a resolved secret never reaches a branch (§28.3).
	StaticEnv []string `json:"staticEnv,omitempty"`
	// Exports are the values the run's earlier stages of this package already
	// exported, so that the scripts of this frame read the same accumulated
	// state they would read at home. What this frame exports travels back in
	// the result rather than being echoed here.
	Exports []ExportedValue `json:"exports,omitempty"`
	// Shell is the interpreter the commands run through.
	Shell []string `json:"shell,omitempty"`
	// Platforms are the node platforms the task may run on, in GOOS/GOARCH
	// spelling. Empty means any node.
	Platforms []string `json:"platforms,omitempty"`
	// Inputs are the results of other tasks this one consumes, each named by
	// the exact object its outputs were captured into.
	Inputs []AssignmentInput `json:"inputs,omitempty"`
	// Outputs are the declared output roots the task is expected to produce:
	// a build's relative to the package folder, and a sweep task's relative to
	// the root of the package's repository.
	Outputs []string `json:"outputs,omitempty"`
	// Permits is what this assignment authorizes beyond running its commands.
	Permits AssignmentPermits `json:"permits"`
	// DeadlineSeconds is how long the run will wait for this attempt, so that
	// the node bounds the work itself rather than being abandoned while it is
	// still running: the orchestrator's wait and the node's own are then the
	// same number instead of two machines disagreeing about when an attempt is
	// over. Zero is no bound of the node's own.
	DeadlineSeconds int `json:"deadlineSeconds,omitempty"`
	// Limits are the transfer ceilings the orchestrator holds this task to,
	// which a node compares against its own before it accepts any work.
	Limits TransferLimits `json:"limits"`
}

// AssignmentRepository is one checkout a task needs: the repository's
// identity in the run, where it sits relative to the task folder, the exact
// commit the node materializes, and the immutable branch that commit is
// reachable from.
//
// The branch is named because a node fetches objects by ref and then reads the
// exact object: the name is how the state gets there, and the object id is
// what decides what is checked out, so a branch somebody moved cannot change
// what a task builds.
type AssignmentRepository struct {
	Name        string `json:"name"`
	Path        string `json:"path,omitempty"`
	Snapshot    string `json:"snapshot"`
	Branch      string `json:"branch,omitempty"`
	PlannedHead string `json:"plannedHead,omitempty"`
}

// PinnedNativeRef is one exact tag or other planning ref read before the
// first task. A peer compares these to its read-only repository view before
// interpreting; a matching source commit alone cannot pin tag-based history.
type PinnedNativeRef struct {
	Repository string `json:"repository"`
	Name       string `json:"name"`
	Object     string `json:"object"`
	Peeled     string `json:"peeled,omitempty"`
}

// PinnedRunInputs is a signed probe's complete planning input envelope.
// Selection and Options are canonical, secret-free JSON from the existing
// planner inputs. Repository snapshots are direct parents of the probe
// commit, so the one probe ref transports the same exact bytes to peers.
type PinnedRunInputs struct {
	// DockerImages freezes mutable tags for independent plan interpretation.
	DockerImages          map[string]string            `json:"dockerImages,omitempty"`
	Repositories          []AssignmentRepository       `json:"repositories"`
	RepositoryCoordinates []PinnedRepositoryCoordinate `json:"repositoryCoordinates,omitempty"`
	ConfigFiles           []PinnedConfigFile           `json:"configFiles,omitempty"`
	NativeRefs            []PinnedNativeRef            `json:"nativeRefs,omitempty"`
	SinceAnchor           *PinnedSinceAnchor           `json:"sinceAnchor,omitempty"`
	// Invocation is the explicit, path-independent CLI policy overlay. Peers
	// apply it to captured config bytes before independently planning.
	Invocation     json.RawMessage `json:"invocation,omitempty"`
	Selection      json.RawMessage `json:"selection"`
	Options        json.RawMessage `json:"options"`
	RootRepository string          `json:"rootRepository,omitempty"`
}

// PinnedSinceAnchor is the exact entry-history commit selected by a sweep's
// --since spelling. Peers use this OID, never a moving branch or tag name.
type PinnedSinceAnchor struct {
	Repository string `json:"repository"`
	OID        string `json:"oid"`
}

// PinnedConfigFile locates a selected entry or import inside one exact
// repository snapshot. Path is relative to that repository's root.
type PinnedConfigFile struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
}

// PinnedRepositoryCoordinate is the credential-free repository identity the
// first node derived before planning. It replaces a peer's live remote URL
// lookup when the private planning checkout has no configured Git remote.
type PinnedRepositoryCoordinate struct {
	Repository string `json:"repository"`
	Host       string `json:"host"`
	Owner      string `json:"owner"`
	Repo       string `json:"repo"`
}

// AssignmentPackage names the package a task belongs to: the package's name
// in the plan, the version this run is releasing it as, the repository it
// lives in and its folder inside it.
//
// The version is carried so that the manifest of what the task produces can
// name it. A node could read the same number out of the computed environment,
// but reading policy out of an environment variable is what §28.3 forbids: a
// task executes the input it was given.
type AssignmentPackage struct {
	Name       string `json:"name"`
	Version    string `json:"version,omitempty"`
	Repository string `json:"repository,omitempty"`
	Dir        string `json:"dir,omitempty"`
	// SourceDir and OutputRoots remap a declared-root path export between
	// the orchestrator's package and this task's private checkout.
	SourceDir   string   `json:"sourceDir,omitempty"`
	OutputRoots []string `json:"outputRoots,omitempty"`
}

// AssignmentFrame is the script frame of one stage, in execution order. It is
// the frame the orchestrator resolved, so that a node runs exactly the
// commands the run's configuration produced and resolves nothing of its own.
//
// There is no login here and there never will be. A space that authenticates
// publishes on the orchestrator, in the checkout its own credentials are on,
// so no login command, no login export and no login state ever enters a
// mailbox: giving a space a `flow.login` is what pins its publishes to the
// machine the release was started on.
type AssignmentFrame struct {
	BeforeRuntime *public.Runtime `json:"beforeRuntime,omitempty"`
	Runtime       *public.Runtime `json:"runtime,omitempty"`
	AfterRuntime  *public.Runtime `json:"afterRuntime,omitempty"`
	Before        []string        `json:"before,omitempty"`
	Commands      []string        `json:"commands,omitempty"`
	After         []string        `json:"after,omitempty"`
}

// AssignmentInput is one provider's admitted output set as the consuming node
// has to reach it: which task produced it, the branch of this node's own
// endpoint the bytes are fetchable from, the exact object they are read at,
// the manifest the orchestrator admitted, and where the provider's folder sits
// in the checkout the consumer materializes.
//
// The branch is endpoint-local because the consumer talks to one mailbox and
// to nothing else: when the producer answered somewhere else, the orchestrator
// relays the object onto this endpoint and names the relay branch here, so a
// node never has to be told about a machine it cannot reach (§28.5).
//
// The digest is what makes the reference a transfer rather than a promise. A
// node verifies the manifest it finds at Commit against this value before a
// single file is installed, so an output set somebody swapped on the mailbox
// is refused by the consumer as well as by the orchestrator that admitted it.
type AssignmentInput struct {
	Task    string `json:"task"`
	Package string `json:"package,omitempty"`
	Branch  string `json:"branch"`
	Commit  string `json:"commit"`
	Digest  string `json:"manifestDigest"`
	Path    string `json:"path,omitempty"`
}

// AssignmentPermits are legacy fields. Workers refuse either permission when
// it is set; a normal assignment authorizes only its declared commands.
type AssignmentPermits struct {
	// Publish was the worker publication permission.
	Publish bool `json:"publish"`
	// NativeRefs is the right to write a release ref, and is never granted to
	// a worker: transport credentials do not authorize native records
	// (§28.4).
	NativeRefs bool `json:"nativeRefs"`
}

// TransferLimits are the ceilings one task's outputs are held to. They travel
// in both directions: down in the assignment, so the node knows what it is
// held to, and up in a probe report, so the orchestrator can refuse a node
// that would silently truncate what it is asked to move.
type TransferLimits struct {
	MaxFiles         int   `json:"maxFiles"`
	MaxBytes         int64 `json:"maxBytes"`
	MaxManifestBytes int64 `json:"maxManifestBytes"`
	// MaxPackBytes limits the Git object pack on the non-Git return channel;
	// it includes signed result, manifest and tree overhead beyond outputs.
	MaxPackBytes int64 `json:"maxPackBytes,omitempty"`
}

// Every message after the first names the exact object it answers, and that
// is a rule rather than a convenience. A signature says who wrote a document
// and what kind of message it is; the object id is what says where on the
// chain it belongs. Without it an authentic message of the right kind could
// be replayed at another position of the same branch, which is the same
// attack as relabelling one kind as another, one step further in.

// Claim is the worker taking one assignment. It names the exact assignment
// object it read, so that a claim of an assignment somebody rewrote is
// recognisable as one.
type Claim struct {
	Header
	Assignment string `json:"assignment"`
}

// Pending binds one worker-owned branch to an accepted claim and its durable
// local capacity lease. Its commit descends directly from the signed Claim;
// the worker creates its ref before beginning command effects.
type Pending struct {
	Header
	TaskBranch          string `json:"taskBranch"`
	PickupID            string `json:"pickupId"`
	ClaimOID            string `json:"claimOid"`
	AssignmentOID       string `json:"assignmentOid"`
	GraphDigest         string `json:"graphDigest"`
	GraphRootOID        string `json:"graphRootOid"`
	InputsDigest        string `json:"inputsDigest"`
	MembershipEpochOID  string `json:"membershipEpochOid"`
	CapacityAuthorityID string `json:"capacityAuthorityId"`
	LeaseIntentID       string `json:"leaseIntentId"`
	LeaseWeight         int    `json:"leaseWeight"`
}

// Ready is the legacy worker publication message kept for chain parsing.
type Ready struct {
	Header
	Assignment string          `json:"assignment"`
	Claim      string          `json:"claim"`
	Exports    []ExportedValue `json:"hookExports,omitempty"`
}

// Go is the legacy publication authorization kept for chain parsing.
type Go struct {
	Header
	Assignment string `json:"assignment"`
	Ready      string `json:"ready"`
	NotAfter   string `json:"notAfter,omitempty"`
}

// Withdrawal is the orchestrator's cancel message: it withdraws an attempt. It
// names the tip it withdraws, so that a cancellation cannot be replayed onto
// work that started after it was written.
type Withdrawal struct {
	Header
	Assignment             string `json:"assignment"`
	Tip                    string `json:"tip"`
	CancelReplyDeadlineUTC string `json:"cancelReplyDeadlineUtc,omitempty"`
}

// Ack is the worker confirming that a cancelled attempt has stopped. It names
// the cancel commit it answers, which is what lets the orchestrator tell an
// acknowledgement of this withdrawal from one of an earlier attempt's.
//
// It is also the only evidence a run has about what the attempt had got to,
// and for a publication that is the whole question: a node that stopped before
// its publish command started leaves an outcome the run knows, and one that
// stopped in the middle of it leaves an outcome nobody can establish from
// here. So the acknowledgement states both, and the run reads them rather than
// inferring anything from the silence it would otherwise have had.
type Ack struct {
	Header
	ProposalID     string `json:"proposalId,omitempty"`
	ProposalDigest string `json:"proposalDigest,omitempty"`
	Assignment     string `json:"assignment"`
	Cancel         string `json:"cancel"`
	// Phase is the part of the frame the attempt was in when it was
	// withdrawn, in the vocabulary of the parts a node reports a failure
	// against, plus PhaseAuthorizationWait for a publication that had not been
	// authorized yet.
	Phase string `json:"phase,omitempty"`
	// CommandStarted says the stage's own command sequence had begun. For a
	// publication that is the difference between a known outcome and an
	// unknown one (§28.6), so it is stated rather than derived from the phase:
	// a node that was killed between the authorization and the first process
	// is in the commands phase and has published nothing.
	CommandStarted bool `json:"commandStarted,omitempty"`
}

// PhaseAuthorizationWait is the phase a publication is in between its
// beforePublish hook and the authorization it waits for. It is not a part of a
// frame, because nothing of the frame is running: the node has reported itself
// ready and is holding a checkout and an installed output set while the run
// decides.
const PhaseAuthorizationWait = "authorization-wait"

// Result is the terminal report of one attempt: what the node did, what came
// of it, and what it produced.
type Result struct {
	Header
	// Assignment is the object id of the assignment this result answers.
	Assignment string `json:"assignment"`
	// A compiled pickup's output or failed branch is an immutable child of
	// its signed pending commit. Branch in Header still names the canonical
	// task ref whose logical outcome the first node settles.
	PickupID      string `json:"pickupId,omitempty"`
	PendingBranch string `json:"pendingBranch,omitempty"`
	PendingOID    string `json:"pendingOid,omitempty"`
	OutcomeBranch string `json:"outcomeBranch,omitempty"`
	// Status is one of StatusSucceeded, StatusFailed or StatusCancelled.
	Status string `json:"status"`
	// FailedPart names the part of the frame that failed, empty for a
	// successful attempt.
	FailedPart string `json:"failedPart,omitempty"`
	// Reason is the stable word for a failure that was not a command exiting
	// non-zero: the rule an input or output set broke. It is an enum so that
	// the orchestrator's log says which rule without echoing anything the
	// task produced.
	Reason string `json:"reason,omitempty"`
	// Exit is the exit status of the failed command.
	Exit int `json:"exit,omitempty"`
	// Platform is what the work actually ran on, which is how a run's records
	// can say where an artefact was built rather than where it was planned.
	Platform Platform `json:"platform"`
	// Exports are what the stage's scripts wrote to their DISPAT_OUTPUT files.
	Exports []ExportedValue `json:"exports,omitempty"`
	// Outputs is the verified description of what this attempt produced, nil
	// when it declared none. It travels inside the result rather than beside
	// it so that the signature over the result is the signature over the
	// manifest: a blob added to the same tree under a name of its own would be
	// trusted for being called what it is called.
	Outputs *OutputManifest `json:"outputs,omitempty"`
	// StrayWrites counts the tracked files the task wrote outside what it
	// declared. They are never admitted; the count is what makes a build that
	// writes where nobody expected it visible.
	StrayWrites int `json:"strayWrites,omitempty"`
	// Report is the node's description of itself, carried by the result of a
	// probe and by nothing else.
	Report *NodeReport `json:"report,omitempty"`
}

// ExportedValue is one value a task's scripts exported through their
// DISPAT_OUTPUT file, on its way back to the run that dispatched the task.
//
// The exporting sequence travels with the value rather than being guessed at
// the other end: an export written by a stage's own script and one written by
// the hook that preceded it reach every later script as the same variable, and
// the provenance variable beside it is the only thing that tells them apart.
type ExportedValue struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Source string `json:"source,omitempty"`
	// DeclaredPath is a typed v3 reference to a verified declared output
	// root. It is mutually exclusive with a literal Value; a string that
	// happens to resemble a path token remains a literal string.
	DeclaredPath *ExportedDeclaredPath `json:"declaredPath,omitempty"`
}

type ExportedDeclaredPath struct {
	Repository string `json:"repository"`
	Package    string `json:"package"`
	Root       string `json:"root"`
	Relative   string `json:"relative,omitempty"`
}

// Platform is where work ran: the operating system and architecture in Go's
// own spelling, and the dispat build that ran it.
type Platform struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Dispat string `json:"dispat"`
}

// The two kinds of thing a build output may be. A declared root travels as
// files and links and as nothing else: a device node, a socket or a submodule
// is not a build product, and a node that installed one would be reproducing
// something about the machine that built it rather than something it made.
const (
	EntryFile    = "file"
	EntrySymlink = "symlink"
)

// The two file modes an output entry may carry, in git's own spelling minus
// the object-type digits. Everything a build writes is either readable or
// runnable; anything else is a permission bit that does not survive the
// journey between two operating systems and must therefore not be promised.
const (
	EntryModeFile       = "0644"
	EntryModeExecutable = "0755"
)

// ManifestEntry is one file of a task's captured outputs, bound to the digest
// that makes it verifiable on the consuming node.
//
// The path is slash-separated and relative to the package folder, because that
// is the one spelling two machines can agree on; the digest is over the
// content for a file and over the link target for a symlink, so that every
// entry of a manifest is something the consumer can check rather than
// something it has to believe.
type ManifestEntry struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	Mode   string `json:"mode"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
	Target string `json:"target,omitempty"`
}

// OutputManifest is what one successful build says it produced, bound to
// everything that decides whether a consumer may use it (§28.5).
//
// Two halves travel together. The header binds the bytes to the run, the plan,
// the task attempt and the ownership that authorized it, to the exact source
// states the build consumed, to the package and version it was for, to the
// platform it ran on and to the output sets that went into it; the entries
// describe the bytes themselves. Neither half is useful alone: a description
// of files nobody can place in a run is a description of files nobody may
// install, which is exactly the substitution §28.5 forbids.
//
// The whole document travels inside the signed result, so nothing here is
// trusted for being found somewhere. Digest is the manifest's own name, taken
// over the document with that field empty, so that an assignment can name one
// admitted manifest and a consumer can prove the one it fetched is that one.
type OutputManifest struct {
	// Protocol is ProtocolVersion, matched exactly, as on every message.
	Protocol int `json:"protocol"`
	// The work this output set belongs to, in the same vocabulary the
	// protocol's headers use.
	Run        string `json:"run"`
	PlanDigest string `json:"planDigest"`
	Task       string `json:"task"`
	Attempt    int    `json:"attempt"`
	Generation string `json:"generation"`
	Node       string `json:"node"`
	// Package and Version are what was being built, so that an output set can
	// be reported and refused by the name a person reads in a plan.
	Package string `json:"package"`
	Version string `json:"version,omitempty"`
	// Repositories are the prepared input states the build consumed, one per
	// repository of its input closure, repository-qualified so that a
	// composed workspace's states are told apart.
	Repositories []ManifestRepository `json:"repositories,omitempty"`
	// Platform is the machine the build ran on, which is what a consumer
	// compares against the platforms its own package may build on.
	Platform Platform `json:"platform"`
	// Roots are the declared build output roots the entries lie under,
	// exactly as the configuration ladder resolved them.
	Roots []string `json:"roots,omitempty"`
	// Inputs are the output sets installed for this build, so that what a set
	// was made from is as inspectable as what it is.
	Inputs []ManifestInput `json:"inputs,omitempty"`
	// Entries are the files themselves, sorted by path.
	Entries []ManifestEntry `json:"entries,omitempty"`
	// Files and Bytes are the totals the transfer ceilings are applied to.
	// They are stated rather than recomputed so that a reader can refuse a
	// set before it walks it, and they are checked against the entries so
	// that stating them is not a way of lying about them.
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
	// OutputTree is the git tree the entries are read from.
	OutputTree string `json:"outputTree"`
	// Digest names this manifest: the SHA-256 of the document with this field
	// empty.
	Digest string `json:"manifestDigest"`
}

// ManifestRepository is one prepared input state a build consumed: the
// repository's identity in the run and the exact commit that was materialized.
type ManifestRepository struct {
	Name     string `json:"name,omitempty"`
	Snapshot string `json:"snapshot"`
}

// ManifestInput is one provider output set that was installed before a build
// ran: whose it was, the tree it came from and the manifest that described it.
type ManifestInput struct {
	Package    string `json:"package"`
	OutputTree string `json:"outputTree"`
	Digest     string `json:"manifestDigest"`
}

// NodeReport is what a node answers a probe with: everything preflight has to
// know before any work is placed anywhere (§28.2).
type NodeReport struct {
	// Protocol is the node's own ProtocolVersion, compared with the
	// orchestrator's rather than assumed from the message it answered.
	Protocol int `json:"protocol"`
	// Dispat is the node's build, which is what a report of "the versions
	// differ" names.
	Dispat string `json:"dispat"`
	// OS and Arch are the platform the node can run work on.
	OS   string `json:"os"`
	Arch string `json:"arch"`
	// Capacity is how many assigned command tasks the node runs at once.
	Capacity int `json:"capacity"`
	// AuthorityID binds this node to its persistent shared slot ledger.
	AuthorityID string `json:"authorityId,omitempty"`
	// GitVersion is the git the node would move objects with.
	GitVersion string `json:"gitVersion,omitempty"`
	// Limits are the node's own transfer ceilings, which must not be below
	// the ones the run holds its tasks to.
	Limits TransferLimits `json:"limits"`
}

// IsPlatformSatisfied reports whether this report's platform is one of the
// platforms a package's build may run on. An empty list is every platform, so
// a workspace that never says otherwise places its work anywhere.
func (r *NodeReport) IsPlatformSatisfied(platforms []string) bool {
	if len(platforms) == 0 {
		return true
	}
	own := r.OS + "/" + r.Arch
	for _, platform := range platforms {
		if platform == own {
			return true
		}
	}
	return false
}
