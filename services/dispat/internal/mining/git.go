// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	transferLimitError          = "execution transfer exceeds its configured limit"
	gitEvidenceFormat           = "Git %s failed for mining evidence: %w"
	evidenceCeilingError        = "execution evidence exceeds transfer ceiling"
	invalidExecutionObjectError = "missing or invalid execution object"
	invalidSourceObjectError    = "invalid source object id"
	uncommittedDeclarationError = "public tasks require committed single-line declarations"
	unprovenPublicSourceError   = "cannot prove public source ownership of miner command or image"
)

const (
	branchRoot           = "refs/heads/dispat-mining/"
	evidenceFile         = "evidence.json"
	maxEvidenceBytes     = 24 << 20
	maxGitResponseBytes  = 1 << 20
	gitDeadline          = 2 * time.Minute
	signingError         = "miner identity requires a base64url Ed25519 seed in the configured environment variable"
	badSignature         = "execution evidence signature or branch identity is invalid"
	badRemote            = "repository requires an HTTPS or SSH Git URL without embedded credentials"
	artifactsAccessError = "cannot confirm create-only write access to the artifacts repository"
)

var (
	scpURL   = regexp.MustCompile(`^git@[a-zA-Z0-9._-]+:[a-zA-Z0-9_.\-/]+$`)
	objectID = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
)

func ValidateURL(raw string) error {
	if scpURL.MatchString(raw) {
		host, repo, _ := strings.Cut(raw, ":")
		if strings.HasPrefix(host, "git@-") || !safeRemotePath(repo) {
			return errors.New(badRemote)
		}
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || !safeRemotePath(u.Path) || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "\r\n\t ") {
		return errors.New(badRemote)
	}
	if u.Scheme == "https" && u.User == nil {
		return nil
	}
	if u.Scheme == "ssh" && (u.User == nil || u.User.String() == "git") {
		return nil
	}
	return errors.New(badRemote)
}

// Reject aliases of a different path, including percent-encoded traversal
// and control characters decoded by a Git transport.
func safeRemotePath(name string) bool {
	name = strings.TrimSuffix(strings.TrimPrefix(name, "/"), "/")
	return name != "" && name != "." && name != ".." && !strings.HasPrefix(name, "../") && !strings.HasPrefix(name, "/") && path.Clean(name) == name && !strings.Contains(name, "\\") && strings.IndexFunc(name, unicode.IsControl) == -1
}

func signingKey(env string) (ed25519.PrivateKey, error) {
	seed, err := base64.RawURLEncoding.DecodeString(os.Getenv(env))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New(signingError)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func nonce() string {
	var entropy [16]byte
	rand.Read(entropy[:])
	return hex.EncodeToString(entropy[:])
}

type envelope struct {
	Ref       string
	Key       []byte
	Body      json.RawMessage
	Signature []byte
}

type mailbox struct {
	dir, source, artifacts string
	private                ed25519.PrivateKey
}

func newMailbox(ctx context.Context, dir string, repo models.MinerRepository, key ed25519.PrivateKey) (*mailbox, error) {
	if repo.ArtifactsRepository == "" {
		repo.ArtifactsRepository = repo.URL
	}
	for _, remote := range []string{repo.URL, repo.ArtifactsRepository} {
		if err := ValidateURL(remote); err != nil {
			return nil, err
		}
	}
	m := &mailbox{dir: dir, source: repo.URL, artifacts: repo.ArtifactsRepository, private: key}
	_, err := m.git(ctx, nil, "init", "--quiet")
	return m, err
}

type boundedBuffer struct {
	bytes.Buffer
	limit int
	// isTruncating keeps the first bytes up to the limit and drops the rest
	// behind one marker instead of failing the writer.
	isTruncating, isTruncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) <= b.limit-b.Len() {
		return b.Buffer.Write(p)
	}
	if !b.isTruncating {
		return 0, errors.New(transferLimitError)
	}
	if b.isTruncated {
		return len(p), nil
	}
	marker := fmt.Sprintf(truncatedLogMarkerFormat, b.limit)
	kept := max(0, b.limit-len(marker))
	if b.Len() > kept {
		b.Truncate(kept)
	}
	b.Buffer.Write(p[:kept-b.Len()])
	b.Buffer.WriteString(marker)
	b.isTruncated = true
	return len(p), nil
}
func (b *boundedBuffer) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{b}, r)
}

func (m *mailbox) git(ctx context.Context, input []byte, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitDeadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "protocol.ext.allow=never", "-c", "user.name=dispat", "-c", "user.email=miner@localhost"}, args...)...)
	// Parent Git hooks may export repository-specific locations. Never let
	// those redirect mailbox writes into the caller's project.
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_SHALLOW_FILE":
			continue
		}
		cmd.Env = append(cmd.Env, value)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1")
	cmd.Dir = m.dir
	cmd.Stdin = bytes.NewReader(input)
	out := &boundedBuffer{limit: maxGitResponseBytes}
	if args[0] == "show" {
		out.limit = maxEvidenceBytes
	}
	cmd.Stdout = out
	cmd.WaitDelay = time.Second
	// A remote helper (git-remote-https) outlives a killed git and holds a stalled connection open: cancelling
	// signals the whole group.
	script.SetProcessGroup(cmd)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf(gitEvidenceFormat, args[0], err)
	}
	return strings.TrimSpace(out.String()), nil
}

func (m *mailbox) list(ctx context.Context, remote string, patterns ...string) (map[string]string, error) {
	args := []string{"ls-remote", "--heads", remote}
	for _, pattern := range patterns {
		args = append(args, branchRoot+pattern)
	}
	raw, err := m.git(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string)
	for line := range strings.SplitSeq(raw, "\n") {
		id, ref, ok := strings.Cut(line, "\t")
		if ok && objectID.MatchString(id) && strings.HasPrefix(ref, branchRoot) {
			result[strings.TrimPrefix(ref, branchRoot)] = id
		}
	}
	return result, nil
}

func (m *mailbox) publish(ctx context.Context, remote, name string, body any) (string, error) {
	return m.appendSigned(ctx, remote, name, "", body)
}
func (m *mailbox) appendSigned(ctx context.Context, remote, name, parent string, body any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	packet := envelope{Ref: name, Key: m.private.Public().(ed25519.PublicKey), Body: raw, Signature: ed25519.Sign(m.private, append([]byte(name+"\x00"), raw...))}
	data, err := json.Marshal(packet)
	if err != nil || len(data) > maxEvidenceBytes {
		return "", errors.New(evidenceCeilingError)
	}
	blob, err := m.git(ctx, data, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	tree, err := m.git(ctx, []byte("100644 blob "+blob+"\t"+evidenceFile+"\n"), "mktree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", tree, "-m", "dispat signed execution evidence"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	id, err := m.git(ctx, nil, args...)
	if err != nil {
		return "", err
	}
	ref := branchRoot + name
	_, pushErr := m.git(ctx, nil, "push", "--force-with-lease="+ref+":"+parent, remote, id+":"+ref)
	refs, err := m.list(ctx, remote, name)
	if err != nil || refs[name] != id {
		return "", errors.Join(errors.New(artifactsAccessError), pushErr, err)
	}
	return id, nil
}

func (m *mailbox) read(ctx context.Context, remote, name, id string, into any) (string, error) {
	if !objectID.MatchString(id) {
		return "", errors.New(invalidExecutionObjectError)
	}
	if _, err := m.git(ctx, nil, "fetch", "--no-tags", "--depth=1", remote, branchRoot+name); err != nil {
		return "", err
	}
	// Reading an old cached object by id would accept a moved branch.
	// Each mailbox has its own temporary Git directory and fetches serially.
	fetched, err := m.git(ctx, nil, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil || fetched != id {
		return "", errors.Join(errors.New(badSignature), err)
	}
	raw, err := m.git(ctx, nil, "show", id+":"+evidenceFile)
	if err != nil {
		return "", err
	}
	var packet envelope
	if json.Unmarshal([]byte(raw), &packet) != nil || packet.Ref != name || len(packet.Key) != ed25519.PublicKeySize || !ed25519.Verify(packet.Key, append([]byte(name+"\x00"), packet.Body...), packet.Signature) {
		return "", errors.New(badSignature)
	}
	return base64.RawURLEncoding.EncodeToString(packet.Key), json.Unmarshal(packet.Body, into)
}

func (m *mailbox) probe(ctx context.Context) error {
	ref := "probes/" + nonce()
	id, err := m.publish(ctx, m.artifacts, ref, nonce())
	if err != nil {
		return err
	}
	full := branchRoot + ref
	_, pushErr := m.git(ctx, nil, "push", "--force-with-lease="+full+":"+id, m.artifacts, ":"+full)
	refs, err := m.list(ctx, m.artifacts, ref)
	if err != nil || refs[ref] != "" {
		return errors.Join(errors.New(artifactsAccessError), pushErr, err)
	}
	return nil
}

func (m *mailbox) materialize(ctx context.Context, source string) (string, error) {
	if !objectID.MatchString(source) {
		return "", errors.New(invalidSourceObjectError)
	}
	if _, err := m.git(ctx, nil, "fetch", "--no-tags", "--depth=1", m.source, source); err != nil {
		return "", err
	}
	return m.checkout(ctx, source)
}

// checkout writes a fetched commit's tree to the mailbox's source folder.
func (m *mailbox) checkout(ctx context.Context, source string) (string, error) {
	if _, err := m.git(ctx, nil, "read-tree", source); err != nil {
		return "", err
	}
	root := filepath.Join(m.dir, "source")
	if err := os.Mkdir(root, 0700); err != nil {
		return "", err
	}
	_, err := m.git(ctx, nil, "checkout-index", "-a", "--prefix="+root+"/")
	return root, err
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Do not copy commands or image references from private configuration into
// a public Git offer. Match literals at the task's committed revision only.
func (m *mailbox) checkPublished(ctx context.Context, source string, fields []string) error {
	for _, field := range fields {
		if field == "" || strings.ContainsAny(field, "\r\n\x00") {
			return errors.New(uncommittedDeclarationError)
		}
		if _, err := m.git(ctx, []byte(field+"\n"), "grep", "-q", "-F", "-f", "-", source, "--", "dispat.*", ":(glob)**/dispat.*"); err != nil {
			return errors.New(unprovenPublicSourceError)
		}
	}
	return nil
}
