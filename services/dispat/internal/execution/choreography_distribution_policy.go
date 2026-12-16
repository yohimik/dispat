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
// is valid only with interpretation.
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
// run's bootstrap: 4 for interpretation, and 3, unchanged, for compilation
// and hybrid.
func ChoreographyBootstrapProtocol(mode DistributionMode) int {
	if mode == DistributionInterpretation {
		return ChoreographyInterpretationProtocolVersion
	}
	return ChoreographyProtocolVersion
}

func isBootstrapProtocolSignedForMode(protocol int, mode DistributionMode) bool {
	switch protocol {
	case ChoreographyProtocolVersion:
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

// IsInputIdentityPinned answers whether a graph's tasks take their input
// identity from the pinned snapshots: an interpretation run of protocol 4
// whose graph has no native-writer task. A native writer changes the first
// node's checkout during the run, so its consumers keep the signed
// preparation event.
func (p DistributionPolicy) IsInputIdentityPinned(specs []ChoreographyTaskSpec) bool {
	_, found := FindChoreographyNativeWriter(specs)
	return p.IsInterpreted() && p.protocol == ChoreographyInterpretationProtocolVersion && !found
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
