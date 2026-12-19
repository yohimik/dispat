// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "fmt"

const (
	// ChoreographyInterpretationProtocolVersion is the bootstrap protocol of
	// an interpretation run whose nodes derive each task's input identity from
	// the pinned snapshots (§28.3). Message headers keep
	// ChoreographyProtocolVersion; only the signed bootstrap names 4, so a
	// node that does not implement it refuses the run before effects.
	ChoreographyInterpretationProtocolVersion = 4
	// ChoreographyDependencyScopedProtocolVersion is the bootstrap protocol of
	// a run, in any mode, whose first node may admit a claim bound to an
	// earlier ledger position that nothing the claim depends on followed
	// (§28.3). In interpretation it also carries protocol 4's pinned input
	// identity. A reader that predates it refuses the run before effects, so
	// no reader that requires a claim's bound position to be its event's
	// parent ever replays such a ledger.
	ChoreographyDependencyScopedProtocolVersion = 5
	// ChoreographyRuntimeProtocolVersion is the first bootstrap protocol whose
	// readers execute a frame's runtime (§28.3). Runtimes ship in the release
	// that introduced protocol 5, and every earlier reader refuses a protocol 5
	// run before effects. An earlier reader decodes frames without rejecting
	// unknown fields, so it would run a runtime-bearing frame on its host:
	// such a frame is bound only under this protocol or a later one.
	ChoreographyRuntimeProtocolVersion = ChoreographyDependencyScopedProtocolVersion
	// ChoreographyInputIdentityPinned marks a task whose prepared input
	// identity is the pinned source snapshot set of its input closure.
	ChoreographyInputIdentityPinned = "pinned"

	distributionPolicyProtocolErrorFormat = "execution: bootstrap protocol %d is not signed for distribution mode %s"
	distributionPolicyNoNativeWriter      = ""
)

// DistributionPolicy is what a run's signed bootstrap says about how its
// nodes share work. It is derived from the signed mode and protocol, never
// from the binary reading them, so a run started by an older binary keeps its
// own protocol's semantics when a newer one resumes it.
type DistributionPolicy struct {
	mode     DistributionMode
	protocol int
}

// NewDistributionPolicy reads the policy a signed bootstrap binds. Protocol 4
// is valid only with interpretation; protocols 3 and 5 with every mode.
func NewDistributionPolicy(bootstrap RunBootstrap) (DistributionPolicy, error) {
	mode := DistributionMode(bootstrap.Mode)
	if !mode.IsValid() {
		return DistributionPolicy{}, &Rejection{Reason: ReasonDistributionMode, Mode: bootstrap.Mode}
	}
	if !isBootstrapProtocolSignedForMode(bootstrap.Protocol, mode) {
		return DistributionPolicy{}, fmt.Errorf(distributionPolicyProtocolErrorFormat, bootstrap.Protocol, bootstrap.Mode)
	}
	return DistributionPolicy{mode: mode, protocol: bootstrap.Protocol}, nil
}

// NewRunDistributionPolicy is the policy a new run of this binary signs.
func NewRunDistributionPolicy(mode DistributionMode) DistributionPolicy {
	return DistributionPolicy{mode: mode, protocol: ChoreographyBootstrapProtocol(mode)}
}

// ChoreographyBootstrapProtocol is the protocol this binary signs into a new
// run's bootstrap: 5 in every mode. Runs signed with 3 or 4 are still read
// with their own protocol's rules.
func ChoreographyBootstrapProtocol(mode DistributionMode) int {
	return ChoreographyDependencyScopedProtocolVersion
}

func isBootstrapProtocolSignedForMode(protocol int, mode DistributionMode) bool {
	switch protocol {
	case ChoreographyProtocolVersion, ChoreographyDependencyScopedProtocolVersion:
		return true
	case ChoreographyInterpretationProtocolVersion:
		return mode == DistributionInterpretation
	default:
		return false
	}
}

// Protocol is the signed bootstrap protocol.
func (p DistributionPolicy) Protocol() int {
	return p.protocol
}

// IsInterpreted answers whether every node derives the plan, graph and ready
// frames itself.
func (p DistributionPolicy) IsInterpreted() bool {
	return p.mode == DistributionInterpretation
}

// IsClaimAdmissionDependencyScoped answers whether the run's first node may
// admit a claim bound to an earlier ledger position, and so whether its
// readers accept such a claim on replay.
func (p DistributionPolicy) IsClaimAdmissionDependencyScoped() bool {
	return IsDependencyScopedClaimProtocol(p.protocol)
}

// IsDependencyScopedClaimProtocol answers whether a signed bootstrap protocol
// carries dependency-scoped claim admission.
func IsDependencyScopedClaimProtocol(protocol int) bool {
	return protocol == ChoreographyDependencyScopedProtocolVersion
}

// IsRuntimeFrameProtocol answers whether readers of a run signed with the
// protocol execute the runtimes a frame names instead of ignoring them.
func IsRuntimeFrameProtocol(protocol int) bool {
	return protocol >= ChoreographyRuntimeProtocolVersion
}

// IsInputIdentityPinned answers whether a graph's tasks take their input
// identity from the pinned snapshots: an interpretation run of protocol 4 or
// 5 whose graph has no native-writer task. A native writer changes the first
// node's checkout during the run, so its consumers keep the signed
// preparation event.
func (p DistributionPolicy) IsInputIdentityPinned(specs []ChoreographyTaskSpec) bool {
	_, found := FindChoreographyNativeWriter(specs)
	return p.IsInterpreted() && p.protocol != ChoreographyProtocolVersion && !found
}

// BindInputIdentity marks every executable task of a pinned graph. It
// changes nothing in any other graph, so compilation and hybrid specs, and
// their graph digest, stay byte for byte the same.
func (p DistributionPolicy) BindInputIdentity(specs []ChoreographyTaskSpec) {
	if !p.IsInputIdentityPinned(specs) {
		return
	}
	for index := range specs {
		if specs[index].Virtual {
			continue
		}
		specs[index].InputIdentity = ChoreographyInputIdentityPinned
		specs[index].NeedsPreparedInput = false
	}
}

// FindChoreographyNativeWriter names the first task that runs on the first
// node against its own checkout: a first-only or local-authority task.
func FindChoreographyNativeWriter(specs []ChoreographyTaskSpec) (string, bool) {
	for _, spec := range specs {
		if !spec.Virtual && spec.ExecutorOwned {
			return spec.Task, true
		}
	}
	return distributionPolicyNoNativeWriter, false
}

// IsInputIdentityPinned answers whether this task's input identity is the
// pinned snapshot set of its input closure.
func (s ChoreographyTaskSpec) IsInputIdentityPinned() bool {
	return s.InputIdentity == ChoreographyInputIdentityPinned
}

const distributionPolicyInputIdentityErrorFormat = "execution: task %s of the signed graph does not carry the input identity its bootstrap protocol and graph imply"

// isChoreographyBootstrapPolicySigned answers whether a bootstrap binds a mode
// and protocol this binary implements together.
func isChoreographyBootstrapPolicySigned(bootstrap RunBootstrap) bool {
	_, err := NewDistributionPolicy(bootstrap)
	return err == nil
}

// validateChoreographyInputIdentity checks that the signed graph marks every
// executable task exactly as the signed policy implies, so a node never
// accepts a pinned identity the bootstrap does not allow, or the reverse.
func validateChoreographyInputIdentity(policy DistributionPolicy, specs []ChoreographyTaskSpec) error {
	isPinned := policy.IsInputIdentityPinned(specs)
	for _, spec := range specs {
		if spec.Virtual {
			if spec.InputIdentity != choreographyBindingMissingOID {
				return fmt.Errorf(distributionPolicyInputIdentityErrorFormat, spec.Task)
			}
			continue
		}
		if spec.IsInputIdentityPinned() != isPinned || isPinned && spec.NeedsPreparedInput ||
			!isPinned && spec.InputIdentity != choreographyBindingMissingOID {
			return fmt.Errorf(distributionPolicyInputIdentityErrorFormat, spec.Task)
		}
	}
	return nil
}
