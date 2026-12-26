package models

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The execution object is read by a node deciding what it is allowed to do,
// so the questions worth testing here are the ones a caller asks without
// knowing whether the key was written at all: an absent object has to answer
// every one of them, and answer with the documented default. The other half
// is the contract every model in this package keeps, that a marshalled model
// is a loadable config, which for this key also has to hold that a node that
// never heard of choreographer nodes marshals no execution key whatsoever.

func TestExecutionDefaultsAnswerAnAbsentKey(t *testing.T) {
	// Nil is what File.Execution holds when the key is absent, and it is the
	// receiver every accessor is called on in that state.
	var absent *ExecutionConfig
	if absent.IsDistributed() {
		t.Error("an absent execution key delegates nothing")
	}
	if got := absent.ResolveConcurrency(); got != DefaultExecutionConcurrency {
		t.Errorf("ResolveConcurrency() = %d, want %d", got, DefaultExecutionConcurrency)
	}
	if got := absent.ResolveMaxAttempts(); got != DefaultExecutionMaxAttempts {
		t.Errorf("ResolveMaxAttempts() = %d, want %d", got, DefaultExecutionMaxAttempts)
	}
	wantTimeouts := ExecutionTimeoutsConfig{
		Preflight: DefaultExecutionPreflightTimeout,
		Admission: DefaultExecutionAdmissionTimeoutSeconds,
		Task:      DefaultExecutionTaskTimeout,
		Cancel:    DefaultExecutionCancelTimeout,
		Decision:  DefaultExecutionDecisionTimeout,
	}
	const decisionTenMinutesSeconds = 600
	if absent.ResolveTimeouts().Decision != decisionTenMinutesSeconds {
		t.Errorf("the decision bound defaults to ten minutes, got %d s", absent.ResolveTimeouts().Decision)
	}
	if got := absent.ResolveTimeouts(); got != wantTimeouts {
		t.Errorf("ResolveTimeouts() = %+v, want %+v", got, wantTimeouts)
	}
	wantTransfer := ExecutionTransferConfig{
		MaxFiles:         DefaultExecutionMaxFiles,
		MaxBytes:         DefaultExecutionMaxBytes,
		MaxManifestBytes: DefaultExecutionMaxManifestBytes,
		MaxPackBytes:     DefaultExecutionMaxPackBytes,
		Timeout:          DefaultExecutionTransferTimeout,
	}
	if got := absent.ResolveTransfer(); got != wantTransfer {
		t.Errorf("ResolveTransfer() = %+v, want %+v", got, wantTransfer)
	}
	// An object stating nothing says exactly what no object says, which is
	// what lets the loader check the defaults with the same sentences it
	// checks a written configuration with.
	stated := &ExecutionConfig{}
	if stated.ResolveConcurrency() != absent.ResolveConcurrency() ||
		stated.ResolveMaxAttempts() != absent.ResolveMaxAttempts() ||
		stated.ResolveTimeouts() != absent.ResolveTimeouts() ||
		stated.ResolveTransfer() != absent.ResolveTransfer() {
		t.Error("an empty execution object must resolve exactly as an absent one")
	}
}

func TestExecutionResolvesStatedValues(t *testing.T) {
	// A stated value wins, a zero inside a partially written object still
	// takes its own default, and a stated nonpositive capacity is handed back
	// as written so the loader can name it in the refusal rather than quietly
	// repairing it.
	c := &ExecutionConfig{
		Concurrency: Int(0),
		MaxAttempts: Int(2),
		Timeouts:    &ExecutionTimeoutsConfig{Admission: 120, Task: 90, Decision: 45},
		Transfer:    &ExecutionTransferConfig{MaxBytes: 4096},
	}
	if got := c.ResolveConcurrency(); got != 0 {
		t.Errorf("ResolveConcurrency() = %d, want the stated 0 back", got)
	}
	if got := c.ResolveMaxAttempts(); got != 2 {
		t.Errorf("ResolveMaxAttempts() = %d, want the stated 2", got)
	}
	timeouts := c.ResolveTimeouts()
	if timeouts.Task != 90 {
		t.Errorf("stated task timeout lost: %+v", timeouts)
	}
	if timeouts.Admission != 120 {
		t.Errorf("stated admission timeout lost: %+v", timeouts)
	}
	if timeouts.Decision != 45 {
		t.Errorf("stated decision timeout lost: %+v", timeouts)
	}
	if timeouts.Preflight != DefaultExecutionPreflightTimeout || timeouts.Cancel != DefaultExecutionCancelTimeout {
		t.Errorf("an unstated sibling must keep its default: %+v", timeouts)
	}
	transfer := c.ResolveTransfer()
	if transfer.MaxBytes != 4096 {
		t.Errorf("stated maxBytes lost: %+v", transfer)
	}
	if transfer.MaxFiles != DefaultExecutionMaxFiles ||
		transfer.MaxManifestBytes != DefaultExecutionMaxManifestBytes ||
		transfer.MaxPackBytes != DefaultExecutionMaxPackBytes ||
		transfer.Timeout != DefaultExecutionTransferTimeout {
		t.Errorf("an unstated sibling must keep its default: %+v", transfer)
	}
}

func TestExecutionIsDistributedFollowsTheWorkerList(t *testing.T) {
	// Delegation is the one question the release path asks before anything
	// about execution changes, and it is the choreographer list that answers it: a
	// role, a capacity or a mailbox of its own changes nothing.
	for name, tc := range map[string]struct {
		config *ExecutionConfig
		want   bool
	}{
		"absent":                   {nil, false},
		"empty object":             {&ExecutionConfig{}, false},
		"named node only":          {&ExecutionConfig{Name: "build-a", Endpoint: "/srv/mail.git"}, false},
		"empty choreographer list": {&ExecutionConfig{Workers: []ExecutionWorkerConfig{}}, false},
		"one choreographer":        {&ExecutionConfig{Workers: []ExecutionWorkerConfig{{Name: "a"}}}, true},
		"late choreographer only":  {&ExecutionConfig{Workers: []ExecutionWorkerConfig{{Name: "a", LateJoin: true}}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := tc.config.IsDistributed(); got != tc.want {
				t.Errorf("IsDistributed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExecutionModelRoundTrip(t *testing.T) {
	// The json tag is the config file's key, so a marshalled model is a
	// loadable dispat.json. Node names keep their case through the file,
	// which is the whole reason choreographers are a list of objects rather than a
	// map, and a stated capacity of 0 survives as a stated 0 because the
	// field is a pointer.
	f := File{
		Execution: &ExecutionConfig{
			Concurrency:                Int(2),
			MaxAttempts:                Int(2),
			Name:                       "Build-A",
			Endpoint:                   "ssh://build.example.test/srv/mailbox.git",
			SecretEnv:                  "DISPAT_EXECUTION_SECRET",
			IdentityKeyEnv:             "DISPAT_JOIN_SEED",
			RetryAfterUncertainAttempt: true,
			OverlapPublications:        true,
			Workers: []ExecutionWorkerConfig{
				{Name: "Build-B", Endpoint: "https://git.example.test/mailbox-b.git", LateJoin: true,
					IdentityPublicKey: "public-key-model-roundtrip"},
			},
			Timeouts: &ExecutionTimeoutsConfig{Preflight: 30, Admission: 300, Task: 600, Cancel: 15},
			Transfer: &ExecutionTransferConfig{MaxFiles: 10, MaxBytes: 20, MaxManifestBytes: 30, Timeout: 40},
		},
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var got File
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, f) {
		t.Fatalf("round trip:\n got %#v\nwant %#v", got.Execution, f.Execution)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	execution, ok := raw["execution"].(map[string]any)
	if !ok {
		t.Fatalf("the execution key must marshal back into a loadable file: %s", data)
	}
	for _, key := range []string{"concurrency", "name", "endpoint", "secretEnv", "identityKeyEnv", "retryAfterUncertainAttempt", "overlapPublications", "choreographers", "timeouts", "transfer"} {
		if _, stated := execution[key]; !stated {
			t.Errorf("execution is missing key %q: %v", key, execution)
		}
	}
	choreographers, ok := execution["choreographers"].([]any)
	if !ok || len(choreographers) != 1 {
		t.Fatalf("choreographers must marshal as a list: %v", execution["choreographers"])
	}
	if name := choreographers[0].(map[string]any)["name"]; name != "Build-B" {
		t.Errorf("node name case lost in the round trip: %v", name)
	}
	if lateJoin := choreographers[0].(map[string]any)["lateJoin"]; lateJoin != true {
		t.Errorf("late admission policy lost in the round trip: %v", lateJoin)
	}
	if key := choreographers[0].(map[string]any)["identityPublicKey"]; key != "public-key-model-roundtrip" {
		t.Errorf("late admission public identity key lost in the round trip: %v", key)
	}
	// A stated capacity of 0 is a refusal the loader owes the reader, so the
	// key has to survive the file rather than being dropped as a zero value.
	zero, err := json.Marshal(File{Execution: &ExecutionConfig{Concurrency: Int(0)}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"execution":{"concurrency":0}}`; string(zero) != want {
		t.Errorf("a stated zero capacity must reach the file:\n got %s\nwant %s", zero, want)
	}
	// A configuration that never heard of choreographer nodes writes no execution
	// key at all, which is what keeps every existing file byte for byte what
	// it was.
	empty, err := json.Marshal(File{})
	if err != nil {
		t.Fatal(err)
	}
	if string(empty) != "{}" {
		t.Errorf("a node with no execution settings must marshal no execution key: %s", empty)
	}
}

func TestExecutionPublicationOverlapIsOffUnlessStated(t *testing.T) {
	var absent *ExecutionConfig
	if absent.IsPublicationOverlapAllowed() {
		t.Error("an absent execution object must not let publication commands overlap")
	}
	if (&ExecutionConfig{}).IsPublicationOverlapAllowed() {
		t.Error("an execution object that states nothing must not let publication commands overlap")
	}
	var stated ExecutionConfig
	if err := json.Unmarshal([]byte(`{"overlapPublications":false}`), &stated); err != nil {
		t.Fatal(err)
	}
	if stated.IsPublicationOverlapAllowed() {
		t.Error("an explicit false must keep publication commands serial")
	}
	if err := json.Unmarshal([]byte(`{"overlapPublications":true}`), &stated); err != nil {
		t.Fatal(err)
	}
	if !stated.IsPublicationOverlapAllowed() {
		t.Error("an explicit true must let publication commands overlap")
	}
}
