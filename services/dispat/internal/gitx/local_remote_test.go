// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// remoteStrategy is one way of naming the same bare repository: as a file://
// URL, which the Git transport reaches, or as its path, which is read and
// written in place. The contract tests run every scenario under both and
// compare what they answer.
type remoteStrategy struct {
	name     string
	isDirect bool
	address  func(bare string) string
}

var remoteStrategies = []remoteStrategy{
	{name: "transport", address: func(bare string) string { return "file://" + bare }},
	{name: "local", isDirect: true, address: func(bare string) string { return bare }},
}

// localRemoteLog captures a handle's log lines, trace included, so a test can
// say which git processes an operation ran. Idle timers log from their own
// goroutines, so it is guarded.
type localRemoteLog struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (l *localRemoteLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.Write(p)
}

func (l *localRemoteLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.String()
}

func (l *localRemoteLog) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buffer.Reset()
}

func newLoggedGitx(dir string) (*LocalGitx, *localRemoteLog) {
	captured := &localRemoteLog{}
	return &LocalGitx{Dir: dir, Log: zerolog.New(captured).Level(zerolog.TraceLevel)}, captured
}

// countVerb is how many git processes the log shows starting with verb.
func (l *localRemoteLog) countVerb(verb string) int {
	return strings.Count(l.String(), `"args":["`+verb+`"`)
}

// transportVerbs are the git commands that reach a remote through the
// transport; a direct operation starts none of them.
var transportVerbs = []string{"ls-remote", "push", "fetch", "upload-pack", "receive-pack"}

func (l *localRemoteLog) requireNoTransport(t *testing.T) {
	t.Helper()
	for _, verb := range transportVerbs {
		require.Zero(t, l.countVerb(verb), "a direct operation started git %s:\n%s", verb, l.String())
	}
}

// localRemoteFixture is a bare repository with branches chosen to exercise
// ls-remote's pattern rule, and a checkout whose commits it holds.
type localRemoteFixture struct {
	root   string
	bare   string
	first  string
	second string
}

func newLocalRemoteFixture(t *testing.T) *localRemoteFixture {
	t.Helper()
	f := newTransportFixture(t)
	fixture := &localRemoteFixture{root: f.root, bare: f.bare, first: f.first, second: f.second}
	fixture.setRefs(t, map[string]string{
		"refs/heads/dispat-a":                   f.first,
		"refs/heads/dispat-b/c":                 f.first,
		"refs/heads/x/refs/heads/dispat-a":      f.second,
		"refs/heads/other":                      f.second,
		"refs/heads/" + strings.Repeat("a", 40): f.second,
		"refs/tags/dispat-a":                    f.first,
	})
	return fixture
}

// setRefs writes refs straight into the bare repository, with the objects
// they need, the way another node's earlier pushes would have left them.
func (f *localRemoteFixture) setRefs(t *testing.T, refs map[string]string) {
	t.Helper()
	runGit(t, f.root, "push", "-q", f.bare, f.second+":refs/heads/dispat-fixture-objects")
	var commands strings.Builder
	for ref, oid := range refs {
		fmt.Fprintf(&commands, "update %s %s\n", ref, oid)
	}
	commands.WriteString("delete refs/heads/dispat-fixture-objects\n")
	cmd := exec.Command("git", "-C", f.bare, "update-ref", "--stdin")
	cmd.Stdin = strings.NewReader(commands.String())
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "update-ref: %s", out)
}

// listingAnswer is what one listing answered, with the remote's own spelling
// taken out of an error so two spellings of one repository compare equal.
type listingAnswer struct {
	heads   []RemoteHead
	err     string
	isLimit bool
}

func newListingAnswer(heads []RemoteHead, err error, remote string) listingAnswer {
	if err == nil {
		return listingAnswer{heads: heads}
	}
	message := strings.ReplaceAll(err.Error(), RedactURL(remote), "<remote>")
	// The git process each strategy ran is named in its own failure text,
	// which is not part of the contract; the sentinel and the cause are.
	if index := strings.Index(message, ": git "); index >= 0 {
		message = message[:index]
	}
	return listingAnswer{err: message, isLimit: errors.Is(err, ErrTransportLimit)}
}

// TestLocalRemoteListingsAnswerAsLsRemote: every pattern and exact listing of
// one repository answers the same names, the same object ids, the same
// absences, the same order and the same refusals whether the repository is
// named by a file:// URL, which ls-remote reads, or by its path, which is read
// in place without ls-remote. The refs include one that merely ends in a
// requested name, which ls-remote's tail rule matches and counts against an
// exact listing's bound.
func TestLocalRemoteListingsAnswerAsLsRemote(t *testing.T) {
	f := newLocalRemoteFixture(t)
	patterns := []string{
		"refs/heads/dispat-*", "refs/heads/dispat-a", "refs/heads/absent", "refs/heads/*", "dispat-a",
		"refs/heads/dispat-b", "refs/heads/dispat-b/*", "*", "refs/heads/" + strings.Repeat("a", 40),
	}
	exact := [][]string{
		{"other"}, {"other", "absent"}, {"dispat-b/c", "other"}, {"dispat-a"}, {"dispat-a", "other"},
		{"absent"}, {strings.Repeat("a", 40)},
	}
	answers := map[string][]listingAnswer{}
	for _, strategy := range remoteStrategies {
		git, log := newLoggedGitx(f.root)
		remote := strategy.address(f.bare)
		for _, pattern := range patterns {
			heads, err := git.ListRemoteHeads(t.Context(), remote, pattern)
			answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
		}
		for _, branches := range exact {
			heads, err := git.ListRemoteHeadsExact(t.Context(), remote, branches)
			answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
		}
		if strategy.isDirect {
			log.requireNoTransport(t)
			require.Zero(t, log.countVerb("for-each-ref"), "every listing was read from the ref files")
		}
	}
	require.Equal(t, answers["transport"], answers["local"])
	// The fixture still proves what it is for: a tail match widened an exact
	// listing past its bound, and a pattern listing named the ref that only
	// ends in the pattern.
	assert.True(t, answers["local"][len(patterns)+3].isLimit, "dispat-a and x/refs/heads/dispat-a: %+v",
		answers["local"][len(patterns)+3])
	assert.Contains(t, answers["local"][4].heads, RemoteHead{Name: "x/refs/heads/dispat-a", OID: f.second})
}

// TestLocalRemoteListingOfAHeadHoldingATag: a branch that resolves to an
// annotated tag is advertised with its peeled line, which a wildcard listing
// refuses as malformed and an exact one never matches. Both strategies answer
// both listings the same way.
func TestLocalRemoteListingOfAHeadHoldingATag(t *testing.T) {
	f := newLocalRemoteFixture(t)
	runGit(t, f.root, "tag", "-a", "annotated", "-m", "annotated", f.first)
	tag := strings.TrimSpace(runGit(t, f.root, "rev-parse", "refs/tags/annotated"))
	runGit(t, f.root, "push", "-q", f.bare, "refs/tags/annotated:refs/tags/annotated")
	runGit(t, f.bare, "symbolic-ref", "refs/heads/tagged", "refs/tags/annotated")
	// git refuses to point a branch at a tag; another writer of the files
	// does not.
	require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "u-tagged"), []byte(tag+"\n"), 0o644))
	answers := map[string][]listingAnswer{}
	for _, strategy := range remoteStrategies {
		git, _ := newLoggedGitx(f.root)
		remote := strategy.address(f.bare)
		for _, pattern := range []string{"refs/heads/t*", "refs/heads/u*", "u-tagged"} {
			heads, err := git.ListRemoteHeads(t.Context(), remote, pattern)
			answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
		}
		heads, err := git.ListRemoteHeadsExact(t.Context(), remote, []string{"tagged"})
		answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
	}
	require.Equal(t, answers["transport"], answers["local"])
	assert.NotEmpty(t, answers["local"][0].err, "the peeled line is refused")
	assert.NotEmpty(t, answers["local"][1].err, "the peeled line of a plain ref holding a tag is refused")
	assert.Equal(t, []RemoteHead{{Name: "u-tagged", OID: tag}}, answers["local"][2].heads)
	assert.Equal(t, []RemoteHead{{Name: "tagged", OID: tag}}, answers["local"][3].heads)
}

// TestLocalRemoteListingRefusesRevisionSyntaxBeforeReading: a branch name
// that revision syntax would read as something else (a parent, an ancestor,
// a path in a tree or a reflog entry) never reaches either strategy, so no
// spelling of a name can make the in-place read answer about another object.
func TestLocalRemoteListingRefusesRevisionSyntaxBeforeReading(t *testing.T) {
	f := newLocalRemoteFixture(t)
	for _, strategy := range remoteStrategies {
		git, log := newLoggedGitx(f.root)
		for _, name := range []string{"other^", "other~1", "other:x", "other@{0}", "other^{tree}", "other..x"} {
			_, err := git.ListRemoteHeadsExact(t.Context(), strategy.address(f.bare), []string{name})
			require.Error(t, err, "%s %s", strategy.name, name)
		}
		assert.Empty(t, log.String(), "%s: no git process ran for a refused name", strategy.name)
	}
}

// TestLocalRemoteListingBoundsAPatternListing: a pattern listing that would
// name more branches than MaxRemoteHeads is refused with ErrTransportLimit by
// both strategies.
func TestLocalRemoteListingBoundsAPatternListing(t *testing.T) {
	f := newLocalRemoteFixture(t)
	refs := make(map[string]string, MaxRemoteHeads+1)
	for i := 0; i <= MaxRemoteHeads; i++ {
		refs[fmt.Sprintf("refs/heads/dispat-many-%05d", i)] = f.first
	}
	f.setRefs(t, refs)
	for _, strategy := range remoteStrategies {
		git, _ := newLoggedGitx(f.root)
		_, err := git.ListRemoteHeads(t.Context(), strategy.address(f.bare), "refs/heads/dispat-many-*")
		require.ErrorIs(t, err, ErrTransportLimit, strategy.name)
	}
}

// TestLocalRemoteListingSeesLaterUpdates: a direct listing reads the
// repository as it is at each call, not as it was when the remote was first
// judged.
func TestLocalRemoteListingSeesLaterUpdates(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, _ := newLoggedGitx(f.root)
	heads, err := git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other"})
	require.NoError(t, err)
	require.Equal(t, []RemoteHead{{Name: "other", OID: f.second}}, heads)
	runGit(t, f.bare, "update-ref", "refs/heads/other", f.first)
	heads, err = git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other"})
	require.NoError(t, err)
	require.Equal(t, []RemoteHead{{Name: "other", OID: f.first}}, heads)
	runGit(t, f.bare, "update-ref", "-d", "refs/heads/other")
	heads, err = git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other"})
	require.NoError(t, err)
	require.Empty(t, heads)
}

// TestLocalRemoteHiddenRefsAreListedByTheTransport: a repository that hides
// refs from upload-pack is listed by the transport, which applies the
// setting, with one warning naming it; the answer is the transport's.
func TestLocalRemoteHiddenRefsAreListedByTheTransport(t *testing.T) {
	f := newLocalRemoteFixture(t)
	runGit(t, f.bare, "config", "uploadpack.hideRefs", "refs/heads/other")
	git, log := newLoggedGitx(f.root)
	for range 2 {
		heads, err := git.ListRemoteHeads(t.Context(), f.bare, "refs/heads/*")
		require.NoError(t, err)
		assert.NotContains(t, heads, RemoteHead{Name: "other", OID: f.second})
	}
	assert.Positive(t, log.countVerb("ls-remote"))
	assert.Equal(t, 1, strings.Count(log.String(), `"level":"warn"`), log.String())
	assert.Contains(t, log.String(), "uploadpack.hiderefs")
}

// TestLocalRemoteRewriteReasonHidesACredential: an address rewrite whose base
// URL carries a credential sends the listing to the transport, and the
// reason logged for it, a warning the first time, names the setting with the
// credential redacted. A pushInsteadOf keeps the listing itself on the
// repository's path, so no network is reached.
func TestLocalRemoteRewriteReasonHidesACredential(t *testing.T) {
	const secret = "s3cret-token"
	f := newLocalRemoteFixture(t)
	runGit(t, f.root, "config", "url.https://user:"+secret+"@example.invalid/mailbox.git.pushInsteadOf", f.bare)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	for range 2 {
		_, err := git.ListRemoteHeadsExact(t.Context(), f.bare, []string{"other"})
		require.NoError(t, err)
	}
	assert.Equal(t, 1, strings.Count(log.String(), `"level":"warn"`), log.String())
	assert.Contains(t, log.String(), localRemoteFallbackMessage)
	assert.Contains(t, log.String(), "url.https://REDACTED@example.invalid/mailbox.git.pushinsteadof")
	assert.NotContains(t, log.String(), secret)
}

// TestLocalRemoteJudgement: a remote is read in place only when it is an
// absolute path to a bare repository this process can open. A file:// URL, a
// checkout with a working tree and a path that holds no repository are each
// reached through the transport, and each judgement is one debug line, the
// URL's included.
func TestLocalRemoteJudgement(t *testing.T) {
	f := newLocalRemoteFixture(t)
	missing := filepath.Join(t.TempDir(), "absent.git")
	cases := []struct {
		remote   string
		isDirect bool
	}{
		{remote: f.bare, isDirect: true},
		{remote: "file://" + f.bare},
		{remote: f.root},
		{remote: missing},
	}
	for _, scenario := range cases {
		git, log := newLoggedGitx(f.root)
		for range 2 {
			_, _ = git.ListRemoteHeads(t.Context(), scenario.remote, "refs/heads/dispat-*")
		}
		judged := strings.Count(log.String(), localRemoteJudgedLocalMessage)
		reached := strings.Count(log.String(), localRemoteJudgedTransportMessage)
		if scenario.isDirect {
			assert.Equal(t, 1, judged, "%s:\n%s", scenario.remote, log.String())
			log.requireNoTransport(t)
			continue
		}
		assert.Zero(t, judged, scenario.remote)
		assert.Equal(t, 2, log.countVerb("ls-remote"), scenario.remote)
		assert.Equal(t, 1, reached, "%s:\n%s", scenario.remote, log.String())
	}
}

// TestLocalRemoteURLsAreRememberedBoundedAndRedacted: the URLs a handle
// remembers as logged are kept by their redacted form, so a remote whose
// token rotated is the same remote, and bounded: past the bound they are
// forgotten and said once more. A repeat of the last URL allocates nothing
// beyond the strategy it answers.
func TestLocalRemoteURLsAreRememberedBoundedAndRedacted(t *testing.T) {
	const urlFormat = "https://example.invalid/mailbox-%d.git"
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	for _, remote := range []string{"https://user:one@example.invalid/a.git", "https://example.invalid/b.git",
		"https://user:two@example.invalid/a.git"} {
		git.resolveRemote(t.Context(), remote)
	}
	assert.Equal(t, 2, strings.Count(log.String(), localRemoteJudgedTransportMessage), log.String())
	assert.Len(t, git.localRemotes.reportedURLs, 2)
	for key := range git.localRemotes.reportedURLs {
		assert.NotContains(t, key, "one")
	}

	log.Reset()
	for i := range localRemoteReportedURLsCount + 1 {
		git.resolveRemote(t.Context(), fmt.Sprintf(urlFormat, i))
	}
	assert.LessOrEqual(t, len(git.localRemotes.reportedURLs), localRemoteReportedURLsCount)
	git.resolveRemote(t.Context(), fmt.Sprintf(urlFormat, 0))
	assert.Equal(t, localRemoteReportedURLsCount+2, strings.Count(log.String(), localRemoteJudgedTransportMessage),
		"a URL forgotten past the bound is said once more")

	repeated := fmt.Sprintf(urlFormat, 0)
	allocations := testing.AllocsPerRun(100, func() { git.resolveRemote(t.Context(), repeated) })
	assert.LessOrEqual(t, allocations, 1.0, "only the strategy answered is allocated")
}

// TestLocalRemoteJudgementOfAURLSaysWhy: a mailbox named by a URL is judged
// once per handle without a process, and its one debug line names the
// transport and why, with the URL's credential redacted.
func TestLocalRemoteJudgementOfAURLSaysWhy(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	for range 2 {
		_, err := git.ListRemoteHeads(t.Context(), "file://"+f.bare, "refs/heads/dispat-*")
		require.NoError(t, err)
	}
	git.ResolveRemoteRefStamp(t.Context(), "https://user:s3cret@example.invalid/mailbox.git")
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	var judged []string
	for _, line := range lines {
		if strings.Contains(line, localRemoteJudgedTransportMessage) {
			judged = append(judged, line)
		}
	}
	require.Len(t, judged, 2, log.String())
	assert.Contains(t, judged[0], `"level":"debug"`)
	assert.Contains(t, judged[0], `"reason":"`+localRemoteNotPathReason+`"`)
	assert.Contains(t, judged[0], `"remote":"file://`+f.bare+`"`)
	assert.Contains(t, judged[1], `"remote":"https://REDACTED@example.invalid/mailbox.git"`)
	assert.NotContains(t, log.String(), "s3cret")
	assert.Zero(t, log.countVerb("rev-parse"), "judging a URL starts no process")

	ended, cancel := context.WithCancel(t.Context())
	cancel()
	log.Reset()
	for range 3 {
		git.ResolveRemoteRefStamp(ended, "https://example.invalid/other.git")
	}
	assert.Equal(t, 1, strings.Count(log.String(), localRemoteJudgedTransportMessage),
		"a URL is said once, also under an ended context:\n%s", log.String())
}

// TestLocalRemoteEnvironmentIsTheRemoteSide: the repository's git runs
// without the variables git's local transport clears for the remote side, so
// an object directory or a configuration of this process cannot reach it.
func TestLocalRemoteEnvironmentIsTheRemoteSide(t *testing.T) {
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(t.TempDir(), "objects"))
	t.Setenv("GIT_CONFIG_PARAMETERS", "'uploadpack.hiderefs=refs/heads/other'")
	foreign := &LocalGitx{Dir: "/repository", isForeignRepository: true}
	environment := strings.Join(foreign.formatEnvironment(), "\n")
	assert.NotContains(t, environment, "GIT_OBJECT_DIRECTORY=")
	assert.NotContains(t, environment, "GIT_CONFIG_PARAMETERS=")
	assert.Contains(t, environment, "GIT_DIR=/repository")
	own := &LocalGitx{Dir: "/checkout"}
	assert.Equal(t, os.Environ(), own.formatEnvironment(), "a handle on this process's own repository is unchanged")
}

func TestIsRemoteHeadPatternMatchIsLsRemoteTailMatch(t *testing.T) {
	cases := []struct {
		pattern, ref string
		isMatch      bool
	}{
		{"refs/heads/a", "refs/heads/a", true},
		{"refs/heads/a", "refs/heads/x/refs/heads/a", true},
		{"refs/heads/a", "refs/heads/xa", false},
		{"refs/heads/a", "refs/heads/a/b", false},
		{"refs/heads/a-*", "refs/heads/a-b/c", true},
		{"refs/heads/a-*", "refs/heads/a-", true},
		{"a", "refs/heads/a", true},
		{"*", "refs/heads/anything/at/all", true},
		{"refs/heads/*/c", "refs/heads/b/c", true},
		{"refs/heads/*/c", "refs/heads/b/d", false},
	}
	for _, scenario := range cases {
		assert.Equal(t, scenario.isMatch, isRemoteHeadPatternMatch(scenario.pattern, scenario.ref),
			"%s against %s", scenario.pattern, scenario.ref)
	}
}
