// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package script

import (
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yohimik/dispat/services/dispat/internal/envname"
)

const (
	// The Docker CLI reads an env-file one bufio.Scanner line at a time
	// (docker/cli pkg/kvfile), so a line is limited to 64 KiB. Half of it
	// leaves room for the name and keeps the file channel well inside it.
	dockerEnvFileValueBytes = 32 * 1024
	// Linux refuses to start a process whose environment holds one entry
	// longer than MAX_ARG_STRLEN (32 pages), counting NAME=value and its NUL.
	dockerEnvEntryBytes = 32 * 4096
	// macOS limits the arguments and environment of one exec together to
	// ARG_MAX (1 MiB); each string also costs a pointer in the new image.
	darwinArgumentBytes        = 1 << 20
	darwinPointerBytes         = 8
	darwinHostOS               = "darwin"
	dockerEnvTerminatorBytes   = 1
	dockerEnvLineBreaks        = "\r\n"
	dockerEnvNUL               = "\x00"
	dockerEnvSeparator         = "="
	dockerEnvFileComment       = "#"
	dockerEnvNameForbidden     = "=\x00"
	dockerEnvFileLineFormat    = "%s=%s\n"
	dockerEnvPairErrorFormat   = "Docker task variable %q has no NAME=value form"
	dockerEnvNameErrorFormat   = "Docker task variable name %q cannot reach a container: a name must be valid UTF-8 without whitespace, '=' or a leading '#'"
	dockerEnvNULErrorFormat    = "Docker task variable %s contains a NUL byte, which no process environment can hold"
	dockerEnvUTF8ErrorFormat   = "Docker task variable %s is not valid UTF-8: the Docker API carries environment values as JSON text and would replace the invalid bytes"
	dockerEnvSizeErrorFormat   = "Docker task variable %s needs %d bytes, more than the %d bytes Linux accepts for one environment entry"
	dockerEnvTotalErrorFormat  = "the Docker command needs %d bytes of arguments and environment, more than the %d bytes macOS accepts for one process; the largest task variable is %s with %d bytes"
	dockerEnvClientErrorFormat = "Docker task variable %s holds a line break or more than %d bytes, which only the Docker client's own environment can carry, and the Docker client reads %s itself: use a single shorter value"
	dockerEnvMinerSecretFormat = "miner Docker execution does not pass the credential-like variable %s"
	// Plugin hooks run CLI plugins after a command. They only run on a
	// terminal, which a task never is; turning them off keeps it that way.
	dockerHooksSetting = "DOCKER_CLI_HOOKS=false"
)

// dockerClientHostNames and dockerClientHostPrefixes are the host
// variables a Docker client that carries task values is given: what it, or a
// docker-compatible client such as podman's, needs to find its configuration,
// select and reach its engine (also over ssh) and trust its TLS peers.
var (
	dockerClientHostNames = map[string]bool{
		"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "LANG": true, "LC_ALL": true, "TMPDIR": true,
		"SSH_AUTH_SOCK": true, "XDG_RUNTIME_DIR": true, "XDG_CONFIG_HOME": true, "SSL_CERT_FILE": true, "SSL_CERT_DIR": true,
		"NIX_SSL_CERT_FILE": true, "KRB5CCNAME": true, "KRB5_CONFIG": true,
		"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true,
	}
	dockerClientHostPrefixes = []string{"DOCKER_", "CONTAINER_", "CONTAINERS_"}
)

// dockerClientDeniedNames and dockerClientDeniedPrefixes are the names a task
// value may not take into the client's environment. Task values keep their
// own names there, because the configured shell is the only program every
// image has and a shell-agnostic way to rename a value inside the container
// does not exist. So this is a deny-list, and its reach is what interprets an
// environment in or under the client: the dynamic loader (LD_*, DYLD_*), the
// Go runtime and its TLS and proxy settings (GO*, SSL*, *_PROXY), OpenTelemetry
// exporters (OTEL_*), CGI detection (REQUEST_METHOD), engine, registry and
// cloud credential lookups (DOCKER_*, CONTAINER*_, BUILDKIT_*, KUBECONFIG,
// AWS_*, GOOGLE_*, AZURE_*, GIT_*, SSH_*, KRB5*, NIX_*), user and locale
// settings (HOME, PATH, TMPDIR, USER, LOGNAME, LANG, LC_*, XDG_*), and every
// variable dispat passes from the host.
var (
	dockerClientDeniedNames    = map[string]bool{"HOME": true, "PATH": true, "TMPDIR": true, "USER": true, "LOGNAME": true, "LANG": true, "KUBECONFIG": true, "REQUEST_METHOD": true, "NO_PROXY": true}
	dockerClientDeniedPrefixes = []string{"LD_", "DYLD_", "GO", "SSL", "OTEL_", "DOCKER_", "CONTAINER", "BUILDKIT_", "AWS_", "GOOGLE_", "AZURE_", "GIT_", "SSH_", "KRB5", "NIX_", "LC_", "XDG_"}
	dockerClientDeniedSuffixes = []string{"_PROXY"}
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
	var canonicalOutput bool
	for _, pair := range pairs {
		name, value := pair.name, pair.value
		if err := r.validateDockerPair(name, value); err != nil {
			return result, err
		}
		if r.minerListings.has(name) {
			return result, fmt.Errorf("task environment cannot override the signed mining listing %s", name)
		}
	}
	for _, pair := range r.minerListings.entries {
		if err := validateDockerValue(pair.name, pair.value); err != nil {
			return result, err
		}
	}
	for _, pair := range append(pairs, r.minerListings.entries...) {
		name, value := pair.name, pair.value
		switch {
		case name == envname.ArtifactFile:
			result.output, canonicalOutput = value, true
		case name == dockerOutputEnv && !canonicalOutput:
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
	if !isDockerEnvName(name) {
		return fmt.Errorf(dockerEnvNameErrorFormat, name)
	}
	if r.limits != nil && !safeMinerEnvironment(name) {
		return fmt.Errorf(dockerEnvMinerSecretFormat, name)
	}
	return validateDockerValue(name, value)
}

func validateDockerValue(name, value string) error {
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

// isDockerClientVariable reports a name that a task value may not take into
// the Docker client's environment; see dockerClientDeniedPrefixes.
func isDockerClientVariable(name string) bool {
	upper := strings.ToUpper(name)
	if dockerClientDeniedNames[upper] || dockerClientHostNames[upper] {
		return true
	}
	for _, prefix := range dockerClientDeniedPrefixes {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	for _, suffix := range dockerClientDeniedSuffixes {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	return false
}

func isDockerClientHostVariable(name string) bool {
	if dockerClientHostNames[strings.ToUpper(name)] {
		return true
	}
	for _, prefix := range dockerClientHostPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// dockerClientEnvironment is the whole environment of a Docker client that
// carries task values: the host variables it needs, hooks off, and the task
// pairs, which isDockerClientVariable keeps apart from the rest.
func dockerClientEnvironment(host, task []string) []string {
	env := make([]string, 0, len(task)+len(dockerClientHostNames)+1)
	for _, pair := range host {
		name, _, _ := strings.Cut(pair, dockerEnvSeparator)
		if isDockerClientHostVariable(name) {
			env = append(env, pair)
		}
	}
	env = append(env, dockerHooksSetting)
	return append(env, task...)
}

// checkDarwinArguments names the cause before macOS refuses an exec whose
// arguments and environment together pass ARG_MAX.
func checkDarwinArguments(args, env, task []string) error {
	if dockerHostOS != darwinHostOS {
		return nil
	}
	total := len(dockerCLI) + dockerEnvTerminatorBytes + darwinPointerBytes
	for _, item := range append(append([]string{}, args...), env...) {
		total += len(item) + dockerEnvTerminatorBytes + darwinPointerBytes
	}
	if total <= darwinArgumentBytes {
		return nil
	}
	largest := ""
	for _, pair := range task {
		if len(pair) > len(largest) {
			largest = pair
		}
	}
	name, value, _ := strings.Cut(largest, dockerEnvSeparator)
	return fmt.Errorf(dockerEnvTotalErrorFormat, total, darwinArgumentBytes, name, len(value))
}

// isDockerEnvName accepts what both Docker channels carry and a process
// environment holds: the env-file only splits on '=' and skips '#' lines.
func isDockerEnvName(name string) bool {
	return name != "" && utf8.ValidString(name) && !strings.HasPrefix(name, dockerEnvFileComment) &&
		!strings.ContainsAny(name, dockerEnvNameForbidden) && !strings.ContainsFunc(name, unicode.IsSpace)
}

func writeDockerEnvironmentFile(file io.Writer, pairs []dockerVariable) error {
	for _, pair := range pairs {
		if _, err := fmt.Fprintf(file, dockerEnvFileLineFormat, pair.name, pair.value); err != nil {
			return err
		}
	}
	return nil
}
