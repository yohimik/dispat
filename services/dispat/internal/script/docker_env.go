// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	// The Docker CLI reads an env-file one bufio.Scanner line at a time
	// (docker/cli pkg/kvfile), so a line is limited to 64 KiB. Half of it
	// leaves room for the name and keeps the file channel well inside it.
	dockerEnvFileValueBytes = 32 * 1024
	// Linux refuses to start a process whose environment holds one entry
	// longer than MAX_ARG_STRLEN (32 pages), counting NAME=value and its NUL.
	dockerEnvEntryBytes         = 32 * 4096
	dockerEnvTerminatorBytes    = 1
	dockerEnvLineBreaks         = "\r\n"
	dockerEnvNUL                = "\x00"
	dockerEnvSeparator          = "="
	dockerEnvFileLineFormat     = "%s=%s\n"
	dockerEnvPairErrorFormat    = "Docker task variable %q has no NAME=value form"
	dockerEnvNameErrorFormat    = "Docker task variable name %q is not a portable environment name ([A-Za-z_][A-Za-z0-9_]*)"
	dockerEnvNULErrorFormat     = "Docker task variable %s contains a NUL byte, which no process environment can hold"
	dockerEnvUTF8ErrorFormat    = "Docker task variable %s is not valid UTF-8: the Docker API carries environment values as JSON text and would replace the invalid bytes"
	dockerEnvSizeErrorFormat    = "Docker task variable %s needs %d bytes, more than the %d bytes Linux accepts for one environment entry"
	dockerEnvClientErrorFormat  = "Docker task variable %s holds a line break or more than %d bytes, which only the Docker client's own environment can carry, and the Docker client reads %s itself: use a single shorter value"
	dockerEnvMinerSecretFormat  = "miner Docker execution does not pass the credential-like variable %s"
	dockerEnvProxySuffix        = "_PROXY"
	dockerEnvCGIRequestMethod   = "REQUEST_METHOD"
	dockerEnvDockerPrefix       = "DOCKER_"
	dockerEnvBuildKitPrefix     = "BUILDKIT_"
	dockerEnvBuildxPrefix       = "BUILDX_"
	dockerEnvComposePrefix      = "COMPOSE_"
	dockerEnvTelemetryPrefix    = "OTEL_"
	dockerEnvXDGPrefix          = "XDG_"
	dockerEnvSSHPrefix          = "SSH_"
	dockerEnvLinkerPrefix       = "LD_"
	dockerEnvDarwinLinkerPrefix = "DYLD_"
)

// dockerClientPrefixes and dockerClientNames are the variables the Docker
// client, its plugins, credential helpers and the Go runtime read. A task
// value under one of them must never reach the client's own environment.
var (
	dockerClientPrefixes = []string{dockerEnvDockerPrefix, dockerEnvBuildKitPrefix, dockerEnvBuildxPrefix, dockerEnvComposePrefix, dockerEnvTelemetryPrefix, dockerEnvXDGPrefix, dockerEnvSSHPrefix, dockerEnvLinkerPrefix, dockerEnvDarwinLinkerPrefix}
	dockerClientNames    = map[string]bool{"PATH": true, "HOME": true, "USERPROFILE": true, "TMPDIR": true, "TMP": true, "TEMP": true, "KUBECONFIG": true, dockerEnvCGIRequestMethod: true,
		"GODEBUG": true, "GOMAXPROCS": true, "GOGC": true, "GOMEMLIMIT": true, "GOTRACEBACK": true}
)

// dockerEnvironment is a task's variables split over the two channels the
// Docker client offers. The env-file keeps values out of the client's
// arguments and environment but holds one line of valid UTF-8 per entry; a
// name-only --env makes the client copy the value from its own environment,
// which carries line breaks and long values byte for byte.
type dockerVariable struct {
	name, value string
}

type dockerEnvironment struct {
	file   []dockerVariable
	names  []string
	client []string
	output string
}

func (r *DockerRuntime) environment(env []string) (dockerEnvironment, error) {
	var result dockerEnvironment
	pairs, err := lastDockerPairs(env)
	if err != nil {
		return result, err
	}
	for _, pair := range pairs {
		name, value := pair.name, pair.value
		if err := r.validateDockerPair(name, value); err != nil {
			return result, err
		}
		if name == dockerOutputEnv {
			result.output = value
		}
		if name == DockerImageEnv {
			continue
		}
		if isDockerEnvFileValue(value) {
			result.file = append(result.file, pair)
			continue
		}
		if isDockerClientVariable(name) {
			return result, fmt.Errorf(dockerEnvClientErrorFormat, name, dockerEnvFileValueBytes, name)
		}
		result.names = append(result.names, name)
		result.client = append(result.client, name+dockerEnvSeparator+value)
	}
	return result, nil
}

// lastDockerPairs keeps the last value of a repeated name, as a host shell
// would, so the two channels can never disagree about which one wins.
func lastDockerPairs(env []string) ([]dockerVariable, error) {
	index := map[string]int{}
	var pairs []dockerVariable
	for _, pair := range env {
		name, value, found := strings.Cut(pair, dockerEnvSeparator)
		if !found {
			return nil, fmt.Errorf(dockerEnvPairErrorFormat, name)
		}
		if at, seen := index[name]; seen {
			pairs[at].value = value
			continue
		}
		index[name] = len(pairs)
		pairs = append(pairs, dockerVariable{name: name, value: value})
	}
	return pairs, nil
}

func (r *DockerRuntime) validateDockerPair(name, value string) error {
	if !dockerEnvPattern.MatchString(name) {
		return fmt.Errorf(dockerEnvNameErrorFormat, name)
	}
	if r.limits != nil && !safeMinerEnvironment(name) {
		return fmt.Errorf(dockerEnvMinerSecretFormat, name)
	}
	if strings.Contains(value, dockerEnvNUL) {
		return fmt.Errorf(dockerEnvNULErrorFormat, name)
	}
	if !utf8.ValidString(value) {
		return fmt.Errorf(dockerEnvUTF8ErrorFormat, name)
	}
	if size := len(name) + len(dockerEnvSeparator) + len(value) + dockerEnvTerminatorBytes; size > dockerEnvEntryBytes {
		return fmt.Errorf(dockerEnvSizeErrorFormat, name, size, dockerEnvEntryBytes)
	}
	return nil
}

func isDockerEnvFileValue(value string) bool {
	return len(value) <= dockerEnvFileValueBytes && !strings.ContainsAny(value, dockerEnvLineBreaks)
}

func isDockerClientVariable(name string) bool {
	upper := strings.ToUpper(name)
	if dockerClientNames[upper] || strings.HasSuffix(upper, dockerEnvProxySuffix) {
		return true
	}
	for _, prefix := range dockerClientPrefixes {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	return false
}

func writeDockerEnvironmentFile(file io.Writer, pairs []dockerVariable) error {
	for _, pair := range pairs {
		if _, err := fmt.Fprintf(file, dockerEnvFileLineFormat, pair.name, pair.value); err != nil {
			return err
		}
	}
	return nil
}
