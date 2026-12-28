package config

// The `execution` key: this node's capacity and its linked choreographers.
//
// Two things make the key unlike every other object in the language, and both
// are enforced here. It is a node-startup setting, so its line lives in
// fileFields alone: writing it on a space, a package or in a folder file is
// an unknown key, because a checkout that travels to another machine must not
// be able to assign that machine a static role. And it is read from the
// entry configuration alone, so an imported or linked peer's own `execution`
// object is generally legal to state and is simply never consulted. Run-on
// is an entry-only policy and linked peers cannot set it. Each file is still
// validated when that file is loaded, because a file that cannot say what it
// means is a file nobody should be running from either.
//
// Every refusal below carries DiagnosticExecution, so a configuration a
// distributed run could not be started under is one machine-readable code in
// the log rather than a sentence a CI job has to match on.

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/pflag"

	public "github.com/yohimik/dispat/pkg/models"
	lib "github.com/yohimik/kit/pkg/config"

	"github.com/yohimik/dispat/services/dispat/internal/envname"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// The execution models under this package's own names, beside the tables that
// decode them, for the reason the other aliases sit beside theirs: the tables
// read as the config language rather than as a tour of another package.
type (
	ExecutionConfig         = public.ExecutionConfig
	ExecutionWorkerConfig   = public.ExecutionWorkerConfig
	ExecutionTimeoutsConfig = public.ExecutionTimeoutsConfig
	ExecutionTransferConfig = public.ExecutionTransferConfig
)

// LoadResolvedNode reads the file ResolveConfigFile found as a serving node's
// configuration rather than as a release's, decoding the tree the ascent
// parsed rather than reading the file and its references again.
//
// The difference is one rule: a file that declares no space and no package is
// complete here. A node serving tasks is told what to do by the assignments
// it receives, so a machine that only ever serves has nothing to declare
// beyond what it is, and refusing its file for holding no packages would be
// refusing it for being exactly what it is. Everything else about the load is
// the same, the `execution` object's own validation included.
func LoadResolvedNode(found ResolvedFile, flags *pflag.FlagSet) (*File, error) {
	return load(found, flags, true)
}

// DiagnosticExecution reports a configuration no distributed run could be
// executed under. As the configuration is read, that is an `execution` object
// with an unknown role, a capacity that is not a capacity, a choreographer link that
// names no node or states an endpoint no mailbox could be, or a missing
// signing secret; and it is a `buildOutputs` or `buildPlatforms` list that
// does not describe a place a build product can travel from, two packages that
// claimed one folder included. A run that dispatches reports the same code for
// what only it can decide: before any lock, a lock bypass, a lock it could not
// read back, a missing secret or a release remote a link with no endpoint may
// not reach; and once the plan is fixed, a stage pinned to a choreographer it has
// none of, a platform no node satisfies or a node that failed preflight. No
// command has run whichever it is.
const DiagnosticExecution = "E225"

// executionNodeName is the whole vocabulary of a node name. It is the fleet
// identity's alphabet and deliberately a separate rule: a node names an
// authenticated execution endpoint, a repository identity names a history,
// and the two are free to diverge.
var executionNodeName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

const invalidLateJoinIdentityPublicKeyErrorFormat = "%s.identityPublicKey must be a canonical base64url Ed25519 public key for lateJoin"
const invalidExecutionIdentityKeyEnvErrorFormat = "execution.identityKeyEnv %q is not an environment variable name"
const invalidExecutionTimeoutErrorFormat = "%s must be <= %d seconds, got %d"

// MaximumExecutionTimeoutSeconds bounds every execution.timeouts value and
// execution.transfer.timeout, in seconds (one year). A run converts each one
// to a duration and signs task deadlines from it; a larger value would
// overflow that duration and make every task time out at once. The late
// admission window keeps its own, shorter protocol maximum.
const MaximumExecutionTimeoutSeconds = 365 * 24 * 60 * 60

// ExecutionDurations are the effective execution bounds as durations. Every
// conversion from configured seconds happens here, after the loader has
// bounded the seconds by MaximumExecutionTimeoutSeconds.
type ExecutionDurations struct {
	Preflight time.Duration
	Admission time.Duration
	Task      time.Duration
	Cancel    time.Duration
	Decision  time.Duration
	Transfer  time.Duration
}

// ResolveExecutionDurations fills every unstated bound with its default and
// converts it. Nil-safe, like the resolvers it reads.
func ResolveExecutionDurations(x *ExecutionConfig) ExecutionDurations {
	timeouts := x.ResolveTimeouts()
	return ExecutionDurations{
		Preflight: time.Duration(timeouts.Preflight) * time.Second,
		Admission: time.Duration(timeouts.Admission) * time.Second,
		Task:      time.Duration(timeouts.Task) * time.Second,
		Cancel:    time.Duration(timeouts.Cancel) * time.Second,
		Decision:  time.Duration(timeouts.Decision) * time.Second,
		Transfer:  time.Duration(x.ResolveTransfer().Timeout) * time.Second,
	}
}

const invalidExecutionMaxAttemptsErrorFormat = "execution.maxAttempts must be between 1 and %d total accepted pickups, got %d"

func refuseRemovedExecutionKeys(raw map[string]any) error {
	return refuseRemovedExecutionKeyPath(raw, nil)
}

func refuseRemovedExecutionKeyPath(raw map[string]any, parent []string) error {
	for _, key := range sortedKeys(raw) {
		path := append(parent, strings.Split(key, keyDelim)...)
		if removed := removedExecutionKey(path); removed != "" {
			return WithDiagnostic(DiagnosticExecution, fmt.Errorf(
				"%s: execution.%s was removed; use execution.choreographers for linked nodes and dispat choreographer to serve tasks",
				strings.Join(path, keyDelim), removed))
		}
		if nested, ok := raw[key].(map[string]any); ok && isExecutionConfigPath(path) {
			if err := refuseRemovedExecutionKeyPath(nested, path); err != nil {
				return err
			}
		}
	}
	return nil
}

func isExecutionConfigPath(path []string) bool {
	switch len(path) {
	case 1:
		return strings.EqualFold(path[0], "execution") || strings.EqualFold(path[0], "packages") || strings.EqualFold(path[0], "spaces")
	case 2:
		return strings.EqualFold(path[0], "packages") || strings.EqualFold(path[0], "spaces")
	case 3:
		return (strings.EqualFold(path[0], "packages") || strings.EqualFold(path[0], "spaces")) && strings.EqualFold(path[2], "execution") ||
			strings.EqualFold(path[0], "spaces") && strings.EqualFold(path[2], "packages")
	case 4:
		return strings.EqualFold(path[0], "spaces") && strings.EqualFold(path[2], "packages")
	case 5:
		return strings.EqualFold(path[0], "spaces") && strings.EqualFold(path[2], "packages") && strings.EqualFold(path[4], "execution")
	}
	return false
}

func removedExecutionKey(path []string) string {
	if len(path) < 2 || !strings.EqualFold(path[len(path)-2], "execution") {
		return ""
	}
	key := lib.Fold(path[len(path)-1])
	if key != "role" && key != "workers" {
		return ""
	}
	switch len(path) {
	case 2:
		return key
	case 4:
		if strings.EqualFold(path[0], "packages") || strings.EqualFold(path[0], "spaces") {
			return key
		}
	case 6:
		if strings.EqualFold(path[0], "spaces") && strings.EqualFold(path[2], "packages") {
			return key
		}
	}
	return ""
}

const (
	executionConcurrencyFieldKey    = "concurrency"
	executionMaxAttemptsFieldKey    = "maxattempts"
	executionNameFieldKey           = "name"
	executionEndpointFieldKey       = "endpoint"
	executionSecretEnvFieldKey      = "secretenv"
	executionIdentityKeyEnvFieldKey = "identitykeyenv"
	executionRetryUncertainFieldKey = "retryafteruncertainattempt"
	executionOverlapFieldKey        = "overlappublications"
	executionRunOnFieldKey          = "runon"
	executionConfigFieldKey         = "execution"
	executionRunOnFieldPath         = "execution.runOn"
	executionRunOnTypeError         = "execution.runOn must be a boolean"
	executionWorkersFieldKey        = "choreographers"
	executionTimeoutsFieldKey       = "timeouts"
	executionTransferFieldKey       = "transfer"
	executionLateJoinFieldKey       = "latejoin"
	executionPublicKeyFieldKey      = "identitypublickey"
	executionPreflightFieldKey      = "preflight"
	executionAdmissionFieldKey      = "admission"
	executionTaskFieldKey           = "task"
	executionCancelFieldKey         = "cancel"
	executionDecisionFieldKey       = "decision"
	executionMaxFilesFieldKey       = "maxfiles"
	executionMaxBytesFieldKey       = "maxbytes"
	executionMaxManifestBytesKey    = "maxmanifestbytes"
	executionMaxPackBytesKey        = "maxpackbytes"
	executionTransferTimeoutKey     = "timeout"
)

// isExecutionNodeName reports whether name can identify a node. The alphabet
// is not the whole rule: a node's name is written into the coordination
// branches addressed to it, and git refuses a ref name holding two dots in a
// row, so such a name would pass the load and then fail the first push a run
// makes to that node.
func isExecutionNodeName(name string) bool {
	return executionNodeName.MatchString(name) && !strings.Contains(name, "..")
}

// executionFields is the top-level `execution` object.
func executionFields(dst *ExecutionConfig) fields {
	return fields{
		"decentralized":                 obj(&dst.Decentralized, marketplaceConfigFields),
		executionConcurrencyFieldKey:    numPtr(&dst.Concurrency),
		executionMaxAttemptsFieldKey:    numPtr(&dst.MaxAttempts),
		executionNameFieldKey:           str(&dst.Name),
		executionEndpointFieldKey:       str(&dst.Endpoint),
		executionSecretEnvFieldKey:      str(&dst.SecretEnv),
		executionIdentityKeyEnvFieldKey: str(&dst.IdentityKeyEnv),
		executionRetryUncertainFieldKey: flag(&dst.RetryAfterUncertainAttempt),
		executionOverlapFieldKey:        flag(&dst.OverlapPublications),
		executionRunOnFieldKey:          executionRunOn(&dst.RunOn),
		executionWorkersFieldKey:        objList(&dst.Workers, executionWorkerFields),
		executionTimeoutsFieldKey:       obj(&dst.Timeouts, executionTimeoutsFields),
		executionTransferFieldKey:       obj(&dst.Transfer, executionTransferFields),
	}
}

func executionRunOn(dst **bool) setter {
	return func(value any, _ string) error {
		enabled, ok := value.(bool)
		if !ok {
			return WithDiagnostic(DiagnosticExecution, fmt.Errorf(executionRunOnTypeError))
		}
		*dst = &enabled
		return nil
	}
}

// Validate each authored spelling before settings expansion can discard empty
// objects or merge a dotted key with a nested one.
func validateRawExecutionRunOn(raw map[string]any) error {
	for key, value := range raw {
		if isMalformedRunOnEntry(key, executionRunOnFieldPath, value) {
			return WithDiagnostic(DiagnosticExecution, fmt.Errorf(executionRunOnTypeError))
		}
		if strings.EqualFold(key, executionConfigFieldKey) {
			entries, _ := value.(map[string]any)
			for nested, value := range entries {
				if isMalformedRunOnEntry(nested, executionRunOnFieldKey, value) {
					return WithDiagnostic(DiagnosticExecution, fmt.Errorf(executionRunOnTypeError))
				}
			}
		}
	}
	return nil
}

func isMalformedRunOnEntry(key, field string, value any) bool {
	name := lib.Fold(key)
	field = lib.Fold(field)
	_, isBoolean := value.(bool)
	return name == field && !isBoolean || strings.HasPrefix(name, field+".")
}

// executionWorkerFields is one entry of `execution.choreographers`. It is a list of
// objects rather than a map for the reason a webhook's headers are: node
// names keep the case the file wrote them in, which a folded map key could
// not.
func executionWorkerFields(dst *ExecutionWorkerConfig) fields {
	return fields{
		executionNameFieldKey:      str(&dst.Name),
		executionEndpointFieldKey:  str(&dst.Endpoint),
		executionLateJoinFieldKey:  flag(&dst.LateJoin),
		executionPublicKeyFieldKey: str(&dst.IdentityPublicKey),
	}
}

// executionTimeoutsFields is `execution.timeouts`: the bounded waits.
func executionTimeoutsFields(dst *ExecutionTimeoutsConfig) fields {
	return fields{
		executionPreflightFieldKey: executionDuration(&dst.Preflight),
		executionAdmissionFieldKey: executionDuration(&dst.Admission),
		executionTaskFieldKey:      executionDuration(&dst.Task),
		executionCancelFieldKey:    executionDuration(&dst.Cancel),
		executionDecisionFieldKey:  executionDuration(&dst.Decision),
	}
}

// executionTransferFields is `execution.transfer`: the output ceilings. The
// two byte counts are 64-bit because a build output set is measured in
// gigabytes and a 32-bit ceiling would be a bound nobody chose.
func executionTransferFields(dst *ExecutionTransferConfig) fields {
	return fields{
		executionMaxFilesFieldKey:    num(&dst.MaxFiles),
		executionMaxBytesFieldKey:    executionBytes(&dst.MaxBytes),
		executionMaxManifestBytesKey: executionBytes(&dst.MaxManifestBytes),
		executionMaxPackBytesKey:     executionBytes(&dst.MaxPackBytes),
		executionTransferTimeoutKey:  executionDuration(&dst.Timeout),
	}
}

// num64 fills a 64-bit whole number, through the same weak reader every other
// number goes through so that a file may write the value as a number or as a
// string exactly as it may everywhere else.
func num64(dst *int64) setter {
	return func(val any, at string) error {
		n, err := weakInt(val, at)
		if err != nil {
			return err
		}
		*dst = int64(n)
		return nil
	}
}

// validateExecution checks the `execution` object.
//
// The bounds are checked through the nil-safe resolvers rather than against
// the raw fields, which is what makes the defaults and the stated values one
// rule: a configuration that states nothing travels the same sentences and
// proves that what an absent key means is also what the loader accepts.
func validateExecution(c *File) error {
	if err := validateMining(c); err != nil {
		return WithDiagnostic(DiagnosticExecution, err)
	}
	if err := validateExecutionBounds(c.Execution); err != nil {
		return WithDiagnostic(DiagnosticExecution, err)
	}
	if c.Execution == nil {
		return nil
	}
	if err := validateExecutionNode(c.Execution); err != nil {
		return WithDiagnostic(DiagnosticExecution, err)
	}
	return nil
}

// validateExecutionBounds checks how much this node takes on and moves.
func validateExecutionBounds(x *ExecutionConfig) error {
	if attempts := x.ResolveMaxAttempts(); attempts < public.DefaultExecutionMaxAttempts ||
		attempts > public.MaximumExecutionMaxAttempts {
		return fmt.Errorf(invalidExecutionMaxAttemptsErrorFormat,
			public.MaximumExecutionMaxAttempts, attempts)
	}
	if capacity := x.ResolveConcurrency(); capacity < 1 {
		return fmt.Errorf("execution.concurrency must be >= 1, got %d: a node that accepts no task is a node to remove rather than to configure", capacity)
	}
	timeouts := x.ResolveTimeouts()
	// Known hazard, left as it stands on purpose: `maxManifestBytes` bounds
	// every document of the coordination protocol and not only an output
	// manifest, so a value below the size of an ordinary assignment makes the
	// profile unusable rather than merely strict. Refusing such a value at
	// load, and bounding protocol documents by a ceiling of their own, are both
	// behaviour changes that existing fences pin the current meaning of, so the
	// choice belongs to the owner rather than to a passing validation change.
	transfer := x.ResolveTransfer()
	for _, bound := range []struct {
		key   string
		value int64
	}{
		{executionPreflightTimeoutFieldPath, int64(timeouts.Preflight)},
		{executionAdmissionTimeoutFieldPath, int64(timeouts.Admission)},
		{executionTaskTimeoutFieldPath, int64(timeouts.Task)},
		{executionCancelTimeoutFieldPath, int64(timeouts.Cancel)},
		{executionDecisionTimeoutFieldPath, int64(timeouts.Decision)},
		{"execution.transfer.maxFiles", int64(transfer.MaxFiles)},
		{"execution.transfer.maxBytes", transfer.MaxBytes},
		{"execution.transfer.maxManifestBytes", transfer.MaxManifestBytes},
		{executionMaxPackBytesFieldPath, transfer.MaxPackBytes},
		{executionTransferTimeoutFieldPath, int64(transfer.Timeout)},
	} {
		if bound.value < 0 {
			return fmt.Errorf("%s must be >= 0, got %d", bound.key, bound.value)
		}
	}
	for _, bound := range []struct {
		key     string
		value   int
		maximum int
	}{
		{executionPreflightTimeoutFieldPath, timeouts.Preflight, MaximumExecutionTimeoutSeconds},
		{executionAdmissionTimeoutFieldPath, timeouts.Admission, public.MaxExecutionAdmissionTimeoutSeconds},
		{executionTaskTimeoutFieldPath, timeouts.Task, MaximumExecutionTimeoutSeconds},
		{executionCancelTimeoutFieldPath, timeouts.Cancel, MaximumExecutionTimeoutSeconds},
		{executionDecisionTimeoutFieldPath, timeouts.Decision, MaximumExecutionTimeoutSeconds},
		{executionTransferTimeoutFieldPath, transfer.Timeout, MaximumExecutionTimeoutSeconds},
	} {
		if bound.value > bound.maximum {
			return fmt.Errorf(invalidExecutionTimeoutErrorFormat, bound.key, bound.maximum, bound.value)
		}
	}
	// The result returner probes one byte beyond this ceiling to distinguish
	// exact fit from oversize. MaxInt64 cannot be probed without overflow.
	if transfer.MaxPackBytes == math.MaxInt64 {
		return fmt.Errorf(executionMaxPackBytesLimitErrorFormat, int64(math.MaxInt64-executionPackLimitProbeBytes))
	}
	return nil
}

// validateExecutionNode checks what the node says about itself and about the
// nodes it delegates to: the names, the mailboxes and the secret that signs
// what travels between them.
func validateExecutionNode(x *ExecutionConfig) error {
	if x.Name != "" && !isExecutionNodeName(x.Name) {
		return fmt.Errorf("execution.name %q is not a node name (letters, digits, dot, underscore and hyphen, with no two dots in a row)", x.Name)
	}
	if x.Endpoint != "" {
		if err := gitx.RequireTransportEndpoint(x.Endpoint); err != nil {
			return fmt.Errorf("execution.endpoint: %w", err)
		}
	}
	if x.SecretEnv != "" && !envname.IsValid(x.SecretEnv) {
		return fmt.Errorf("execution.secretEnv %q is not an environment variable name: it names the variable holding the signing secret, never the secret itself", x.SecretEnv)
	}
	if x.IdentityKeyEnv != executionIdentityUnsetText && !envname.IsValid(x.IdentityKeyEnv) {
		return fmt.Errorf(invalidExecutionIdentityKeyEnvErrorFormat, x.IdentityKeyEnv)
	}
	if err := validateExecutionWorkers(x.Workers); err != nil {
		return err
	}
	// A run that dispatches has to sign what it sends, and the secret is the
	// one part of the configuration that cannot be defaulted. It is required
	// here rather than at dispatch so the reader hears about it before the
	// locks rather than after them; whether the variable is actually set is a
	// question for the run.
	if x.IsDistributed() && x.SecretEnv == "" {
		return fmt.Errorf("execution.secretEnv is required with execution.choreographers: every message a mailbox carries is signed with the secret it names")
	}
	return nil
}

// validateExecutionWorkers checks the choreographer links on their own: each names a
// node, the names are distinct, and each endpoint a link states is a remote
// git could be pointed at. A link that states none reaches the repository
// being released, whose remote is resolved and held to the same rules when a
// run that dispatches starts.
func validateExecutionWorkers(choreographers []ExecutionWorkerConfig) error {
	namedBy := map[string]string{}
	for i, choreographer := range choreographers {
		if err := validateExecutionWorker(fmt.Sprintf("execution.choreographers[%d]", i), choreographer, namedBy); err != nil {
			return err
		}
	}
	return nil
}

// validateExecutionWorker checks one link, under the label that tells the
// reader where it was stated, against the names the links before it took.
func validateExecutionWorker(label string, choreographer ExecutionWorkerConfig, namedBy map[string]string) error {
	if choreographer.Name == "" {
		return fmt.Errorf("%s: name is required: it is how a node recognises the work addressed to it", label)
	}
	if !isExecutionNodeName(choreographer.Name) {
		return fmt.Errorf("%s: name %q is not a node name (letters, digits, dot, underscore and hyphen, with no two dots in a row)", label, choreographer.Name)
	}
	// Folded, because two spellings of one name would be two links to one
	// node, and the second would silently take the first one's work.
	folded := lib.Fold(choreographer.Name)
	if previous, isDuplicate := namedBy[folded]; isDuplicate {
		return fmt.Errorf("%s: name %q is already used by %s", label, choreographer.Name, previous)
	}
	namedBy[folded] = label
	if choreographer.LateJoin || choreographer.IdentityPublicKey != executionIdentityUnsetText {
		key, err := base64.RawURLEncoding.DecodeString(choreographer.IdentityPublicKey)
		if err != nil || len(key) != ed25519.PublicKeySize ||
			base64.RawURLEncoding.EncodeToString(key) != choreographer.IdentityPublicKey {
			return fmt.Errorf(invalidLateJoinIdentityPublicKeyErrorFormat, label)
		}
	}
	if choreographer.Endpoint == "" {
		return nil
	}
	if err := gitx.RequireTransportEndpoint(choreographer.Endpoint); err != nil {
		return fmt.Errorf("%s: endpoint: %w", label, err)
	}
	return nil
}

// WorkerFlag is the command-line flag that names a choreographer node for one
// invocation, `--choreographer name` or `--choreographer name=endpoint`, repeatable. It
// exists for the machine a pipeline created a minute before the run: a link
// the committed file cannot know about, stated where the pipeline knows it. A
// name alone reaches the repository being released, as a configured link with
// no endpoint does.
const WorkerFlag = "choreographer"

// DiagnosticExecutionAuthority reports a task authority refusal.
const DiagnosticExecutionAuthority = "E226"

// ParseWorkerLink reads one `--choreographer` value as the link it names: a node name
// alone, or name=endpoint with both halves stated.
//
// The value is never echoed. The half after the separator is an endpoint, and
// a malformed one is exactly the value that may be carrying a credential; a
// value with no separator that is not a node name is refused here for the
// same reason, because it is most likely an endpoint somebody wrote without
// its name, and the rule that would otherwise refuse it quotes what it read.
func ParseWorkerLink(value string) (ExecutionWorkerConfig, error) {
	name, endpoint, isPaired := strings.Cut(value, "=")
	if isPaired && name != "" && endpoint != "" {
		return ExecutionWorkerConfig{Name: name, Endpoint: endpoint}, nil
	}
	if !isPaired && isExecutionNodeName(name) {
		return ExecutionWorkerConfig{Name: name}, nil
	}
	return ExecutionWorkerConfig{}, fmt.Errorf(
		"--%s takes name or name=endpoint: the node's name, alone to reach the repository being released, or with both halves stated to reach another mailbox",
		WorkerFlag)
}

// appendCommandLineWorkers adds the links the invocation named to the entry
// configuration's own, before anything is validated.
//
// Before, so that a link stated on a command line is held to every rule a
// link written in the file is: the name, the endpoint when it states one, the
// folded uniqueness against the file's own links and the signing secret the
// file has to name.
// Each is checked here under the flag's own label first, so that a refusal
// names the value the operator typed rather than an index into a list they
// never wrote, and the whole list is validated again with everything else.
func appendCommandLineWorkers(c *File, flags *pflag.FlagSet) error {
	values := readWorkerFlag(flags)
	if len(values) == 0 {
		return nil
	}
	if c.Execution == nil {
		c.Execution = &ExecutionConfig{}
	}
	namedBy := map[string]string{}
	for i, choreographer := range c.Execution.Workers {
		namedBy[lib.Fold(choreographer.Name)] = fmt.Sprintf("execution.choreographers[%d]", i)
	}
	for _, value := range values {
		link, err := ParseWorkerLink(value)
		if err != nil {
			return WithDiagnostic(DiagnosticExecution, err)
		}
		label := fmt.Sprintf("--%s %s", WorkerFlag, link.Name)
		if err := validateExecutionWorker(label, link, namedBy); err != nil {
			return WithDiagnostic(DiagnosticExecution, err)
		}
		c.Execution.Workers = append(c.Execution.Workers, link)
	}
	return nil
}

// readWorkerFlag is every `--choreographer` value the invocation passed, in order,
// and nothing for a flag set that does not declare the flag or never set it.
func readWorkerFlag(flags *pflag.FlagSet) []string {
	if flags == nil {
		return nil
	}
	flag := flags.Lookup(WorkerFlag)
	if flag == nil || !flag.Changed {
		return nil
	}
	values, isList := flag.Value.(pflag.SliceValue)
	if !isList {
		return nil
	}
	return values.GetSlice()
}

func executionDuration(dst *int) setter {
	return func(value any, at string) error {
		raw, ok := value.(string)
		if !ok || isLegacyQuantity(raw) {
			return num(dst)(value, at)
		}
		if public.IsZeroDuration(raw) {
			*dst = 0
			return nil
		}
		duration, err := public.ParseTaskDuration(raw)
		if err != nil || duration/time.Second > math.MaxInt {
			return fmt.Errorf("%s must be whole hours, minutes and seconds such as 60s, 5m or 1h30m", at)
		}
		*dst = int(duration / time.Second)
		return nil
	}
}
func executionBytes(dst *int64) setter {
	return func(value any, at string) error {
		raw, ok := value.(string)
		if !ok || isLegacyQuantity(raw) {
			return num64(dst)(value, at)
		}
		n, err := public.ParseBytes(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
		*dst = n
		return nil
	}
}
func isLegacyQuantity(value string) bool {
	_, err := strconv.ParseInt(value, 10, 64)
	return err == nil
}
func hasLegacyLimits(raw map[string]any) bool {
	for _, group := range []string{executionTimeoutsFieldKey, executionTransferFieldKey} {
		for name, value := range rawEntries(raw, "execution", group) {
			if !strings.EqualFold(name, executionMaxFilesFieldKey) && isLegacyQuantity(fmt.Sprint(value)) {
				return true
			}
		}
	}
	return false
}
