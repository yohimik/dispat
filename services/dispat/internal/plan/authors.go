// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"math/bits"
	"slices"
	"strings"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/globx"
)

// coAuthorTrailer is the trailer key that names someone besides the git author
// as an author of the commit. It is one of ccme's default message-level
// trailers (§4.5), which is why a footer carrying it is ignored for versioning
// and available here.
const coAuthorTrailer = "Co-authored-by"

// Author is one person a release record attributes work to.
//
// The identity is git's own and nothing else: the name and email the commit
// was authored under. No forge is asked who that is, so the attribution works
// the same on a repository that has never seen GitHub, costs no API call and
// cannot change under a record that has already been published.
type Author struct {
	Name  string
	Email string
}

// Username is the short form of the identity: the local part of the email,
// which is what a forge account is almost always called.
//
// An email with no "@" is returned whole rather than dropped — it is not a
// well-formed address, but it is what the commit says, and inventing nothing
// beats attributing to nobody. An identity with no email at all falls back to
// the name, so the username form never renders an empty author.
func (a Author) Username() string {
	if a.Email == "" {
		return a.Name
	}
	if at := strings.Index(a.Email, "@"); at >= 0 {
		return a.Email[:at]
	}
	return a.Email
}

// key identifies the person for deduplication. The email is the identifier
// when there is one: one person commits under several spellings of their name
// far more often than under several addresses. Both sides are folded with
// globx.Fold, the equivalence every other name comparison in the tool uses,
// because neither git nor a forge treats the case as significant here. The
// fold, unlike lowercasing, keeps a final sigma, a micro sign or a long s in
// the class of its ordinary letter and leaves a dotted capital I apart from i.
func (a Author) key() string {
	if a.Email != "" {
		return globx.Fold(a.Email)
	}
	return globx.Fold(a.Name)
}

// empty reports an identity with nothing to render.
func (a Author) empty() bool { return a.Name == "" && a.Email == "" }

// ParseCoAuthor reads a Co-authored-by trailer value.
//
// The conventional form is "Name <email>", but the trailer is free text — no
// specification governs what a person types after the colon — so the two
// degenerate forms are accepted rather than discarded: a bare address (it has
// an "@" and no angle brackets) and a bare name. A value that carries neither
// a name nor an address is not an author and reports false, which is the
// caller's signal to skip it silently: a malformed trailer is a typo in a
// commit message that has already been written, and no diagnostic could now be
// acted on.
func ParseCoAuthor(value string) (Author, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return Author{}, false
	}
	if open := strings.LastIndex(value, "<"); open >= 0 {
		if shut := strings.Index(value[open:], ">"); shut >= 0 {
			a := Author{
				Name:  strings.TrimSpace(value[:open]),
				Email: strings.TrimSpace(value[open+1 : open+shut]),
			}
			if a.empty() {
				return Author{}, false
			}
			return a, true
		}
	}
	if strings.Contains(value, "@") && !strings.ContainsAny(value, " \t") {
		return Author{Email: value}, true
	}
	return Author{Name: value}, true
}

// unitAuthors is who a unit is by: the commit's git author, then everyone its
// Co-authored-by trailers name, in the order they were written.
//
// The git author comes first because they are the one identity git guarantees
// exists; the trailers are what the convention adds on top. A trailer naming
// the git author again — which a squash-merge of one person's own branch
// produces routinely — is deduplicated away rather than rendered twice.
func unitAuthors(c gitx.Commit, u *ccme.Unit) []Author {
	var out []Author
	if git := (Author{Name: c.AuthorName, Email: c.AuthorEmail}); !git.empty() {
		out = append(out, git)
	}
	if u != nil {
		for _, f := range u.Footers {
			// EqualFold, not equality: CanonicalKey keeps the spelling the
			// author actually wrote for any key outside the §8.1 registry, and
			// Co-authored-by is not in it. MessageLevel is itself computed
			// case-insensitively, so "CO-AUTHORED-BY:" reaches here with its
			// own casing intact and an exact comparison would drop it.
			if !f.MessageLevel || !strings.EqualFold(f.CanonicalKey, coAuthorTrailer) {
				continue
			}
			if a, ok := ParseCoAuthor(f.Value); ok {
				out = append(out, a)
			}
		}
	}
	return DedupeAuthors(out)
}

// resolveAuthors records who each of a commit's parsed units is by (§13.4).
//
// It runs per commit rather than per unit so the trailers are read once for a
// message that carries several units: every unit of one commit shares the
// commit's git author and its Co-authored-by trailers are message-level, which
// §4.5 defines as describing the message rather than any one unit in it.
func (cp *computation) resolveAuthors(rec *commitRec) {
	if len(rec.units) == 0 {
		return
	}
	distinct := make(map[string]bool)
	for _, u := range rec.units {
		authors := unitAuthors(rec.commit, u)
		if len(authors) == 0 {
			continue
		}
		cp.unitAuthors[u] = authors
		for _, a := range authors {
			distinct[a.key()] = true
		}
	}
	if len(distinct) == 0 {
		return
	}
	// Trace, not debug: this is one line per commit of every window, which is
	// the volume a reader asks for only when chasing an attribution that came
	// out wrong.
	primary := 0
	if !(Author{Name: rec.commit.AuthorName, Email: rec.commit.AuthorEmail}).empty() {
		primary = 1
	}
	if cp.log.IsEnabled(logger.LevelTrace) {
		cp.log.Trace("authors resolved", logger.Str("commit", rec.key), logger.Int("authors", len(distinct)),
			logger.Int("coauthors", len(distinct)-primary))
	}
}

// collectReleaseAuthors fills in the window attribution of every release that
// has an entry to attribute: a changed package that versions at all. Those are
// the only releases anything renders, a record, a preview or a step's aligned
// plan, and every one of them is changed. A package with nothing to release,
// and a versioning none package, which never has a record, is not scanned: in
// a large workspace that is most packages, and the scan is its whole window.
func (cp *computation) collectReleaseAuthors() {
	if cp.collectChainReleaseAuthors() {
		cp.dropAuthorScratch()
		return
	}
	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil || !rel.IsReleasable() || !rel.IsChanged() {
			continue
		}
		rel.WindowAuthors, rel.FreshWindowAuthors = cp.collectWindowAuthors(name)
		if len(rel.WindowAuthors) > 0 && cp.log.IsEnabled(logger.LevelDebug) {
			cp.log.Debug("release authors collected", logger.Str("package", name),
				logger.Int("window", len(rel.WindowAuthors)), logger.Int("fresh", len(rel.FreshWindowAuthors)))
		}
	}
	cp.dropAuthorScratch()
}

// collectChainReleaseAuthors shares the ordered author list of nested pending
// prefixes. It applies only when the verified history and every selected
// window support that representation; the general window walk remains below.
func (cp *computation) collectChainReleaseAuthors() bool {
	if len(cp.histories) != 0 || cp.anc == nil || !cp.anc.chain {
		return false
	}
	type cuts struct{ window, fresh int }
	byPackage := make(map[string]cuts)
	maxCut := 0
	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil || !rel.IsReleasable() || !rel.IsChanged() {
			continue
		}
		window := cp.window[name]
		if window == nil || !window.interval || window.start != 0 {
			return false
		}
		freshCut := window.end
		if rel.BaselineCommit != "" && rel.BaselineCommit != rel.StableCommit {
			baseline := cp.byKey[rel.BaselineCommit]
			if baseline == nil {
				return false
			}
			freshCut = min(freshCut, baseline.rank)
		}
		byPackage[name] = cuts{window: window.end, fresh: freshCut}
		maxCut = max(maxCut, window.end)
	}
	if len(byPackage) == 0 {
		return true
	}
	// The first occurrence in newest-first rank order chooses both the
	// attribution order and the spelling of a repeated author identity.
	counts := make([]int, maxCut+1)
	var authors []Author
	marks := &cp.authorMarks
	marks.begin()
	for rank := 0; rank < maxCut; rank++ {
		author, id := cp.authorOf(cp.commits[rank])
		if id >= 0 && marks.markListed(&marks.window, id) {
			authors = append(authors, author)
		}
		counts[rank+1] = len(authors)
	}
	if cp.stats != nil {
		cp.stats.AuthorScans.Add(int64(maxCut))
	}
	for _, name := range cp.order {
		cut, ok := byPackage[name]
		if !ok {
			continue
		}
		rel := cp.rel[name]
		if count := counts[cut.window]; count > 0 {
			rel.WindowAuthors = slices.Clone(authors[:count])
		}
		if count := counts[cut.fresh]; count > 0 {
			rel.FreshWindowAuthors = slices.Clone(authors[:count])
		}
		if len(rel.WindowAuthors) > 0 && cp.log.IsEnabled(logger.LevelDebug) {
			cp.log.Debug("release authors collected", logger.Str("package", name),
				logger.Int("window", len(rel.WindowAuthors)), logger.Int("fresh", len(rel.FreshWindowAuthors)))
		}
	}
	return true
}

// dropAuthorScratch releases attribution state after every release has its
// author slices. General histories can hold one rank bitset per shared window;
// neither path needs this scratch for the rest of the plan.
func (cp *computation) dropAuthorScratch() {
	cp.windowCommits = nil
	cp.controlCommits = nil
	cp.authorCandidates = commitSet{}
	cp.authorMarks = authorMarks{}
	cp.authorIDs = nil
	cp.commitAuthors = nil
}

// collectWindowAuthors aggregates the authors of every commit in a package's
// pending window, and of the fresh part of it.
//
// Every commit counts, not only the ones carrying valid units: a commit whose
// message is not a record at all still changed the package, and an "Authors"
// section that silently omitted whoever wrote it would be worse than no
// section. Only the primary author is taken — a message that did not parse has
// no footers worth reading — and the newest-first order of cp.commits is kept,
// which is the order rel.Units is built in.
//
// The collection reads every commit of the union once per package, which is
// the workspace's whole history for a monorepo and every repository's history
// for a fleet. Packages released at the same boundaries see the same commits
// as pending and the same subset as fresh, so the answer is computed once per
// window identity and shared: without that, the pass costs packages × commits,
// which is what makes a large workspace's planning superlinear in its own size.
func (cp *computation) collectWindowAuthors(name string) (window, fresh []Author) {
	// Sharing is worth its key only when the scan it replaces is long enough
	// to pay for one. A workspace whose union holds a handful of commits scans
	// them directly rather than identifying a window it would never look up
	// twice.
	shared := len(cp.commits) >= windowAuthorSharingMinimum
	var identity windowIdentity
	if shared {
		identity = cp.windowIdentity(name)
		if cached, ok := cp.windowAuthors[identity]; ok {
			return cached.window, cached.fresh
		}
	}
	marks := &cp.authorMarks
	marks.begin()
	attribute := func(rec *commitRec) {
		a, id := cp.authorOf(rec)
		if id < 0 {
			return
		}
		if marks.markListed(&marks.window, id) {
			window = append(window, a)
		}
		if !cp.containedInBaseline(name, rec.key) && marks.markListed(&marks.fresh, id) {
			fresh = append(fresh, a)
		}
	}
	if len(cp.histories) == 0 {
		// A single history's window is a set of ranks, and a rank is a
		// position in the union: reading the set in rank order visits
		// exactly the window's commits, newest first, and nothing else.
		set := cp.window[name]
		if cp.stats != nil {
			cp.stats.AuthorScans.Add(int64(set.len()))
		}
		set.each(func(rank int) { attribute(cp.commits[rank]) })
	} else {
		reachable := cp.windowRepositories(name)
		candidates := cp.windowCandidates(name)
		if cp.stats != nil {
			cp.stats.AuthorScans.Add(int64(candidates.len()))
		}
		candidates.each(func(rank int) {
			// A commit from a repository the package's window cannot reach
			// is not pending for it, whatever its key says.
			rec := cp.commits[rank]
			if reachable[globx.Fold(rec.repository)] && cp.inWindow(name, rec.key) {
				attribute(rec)
			}
		})
	}
	// Clipped, so a consumer that appends to a shared list reallocates rather
	// than writing into another release's attribution.
	window, fresh = slices.Clip(window), slices.Clip(fresh)
	if shared {
		cp.windowAuthors[identity] = windowAuthorSet{window: window, fresh: fresh}
	}
	return window, fresh
}

// authorOf is a commit's primary author and the plan-wide id of that person,
// -1 for a commit with no author. The id is interned once per commit, because
// a commit is attributed once for every window identity that holds it and the
// person behind it is the same every time: the dedup key, Author.key, is
// folded once per commit rather than once per visit.
func (cp *computation) authorOf(rec *commitRec) (Author, int) {
	a := Author{Name: rec.commit.AuthorName, Email: rec.commit.AuthorEmail}
	if a.empty() {
		return a, -1
	}
	if len(cp.commitAuthors) <= rec.rank {
		cp.commitAuthors = append(cp.commitAuthors, make([]int32, max(len(cp.commits), rec.rank+1)-len(cp.commitAuthors))...)
	}
	if cp.commitAuthors[rec.rank] == 0 {
		key := a.key()
		id, ok := cp.authorIDs[key]
		if !ok {
			if cp.authorIDs == nil {
				cp.authorIDs = make(map[string]int32)
			}
			id = int32(len(cp.authorIDs))
			cp.authorIDs[key] = id
		}
		cp.commitAuthors[rec.rank] = id + 1
	}
	return a, int(cp.commitAuthors[rec.rank] - 1)
}

// authorMarks records which authors one window attribution has listed,
// indexed by author id and stamped with the attribution's generation, so that
// each attribution starts empty without clearing or allocating a set.
type authorMarks struct {
	window, fresh []uint32
	generation    uint32
}

// begin starts an attribution with nobody listed. A stamp equal to the
// generation reads as listed and unstamped ids hold 0, so a generation that
// wraps to 0 clears the stamps and starts again at 1.
func (m *authorMarks) begin() {
	m.generation++
	if m.generation == 0 {
		clear(m.window)
		clear(m.fresh)
		m.generation = 1
	}
}

// markListed records the author as listed in this generation and reports
// whether that is new, false when this attribution listed it already.
func (m *authorMarks) markListed(listed *[]uint32, id int) bool {
	if id >= len(*listed) {
		*listed = append(*listed, make([]uint32, id+1-len(*listed))...)
	}
	if (*listed)[id] == m.generation {
		return false
	}
	(*listed)[id] = m.generation
	return true
}

// windowCandidates is every commit inWindow can admit for a composed
// package, as ranks: the commits of the shared windows its window was
// attached from, and, for a package outside the control repository, every
// control commit of the union, which inWindow admits by the control rule
// rather than by any window. Reading these in rank order and asking inWindow
// of each visits what a pass over the whole union visits, in the same order,
// at the cost of the package's windows rather than of the union.
func (cp *computation) windowCandidates(name string) *commitSet {
	candidates := &cp.authorCandidates
	if words := (len(cp.commits) + 63) / 64; len(candidates.bits) != words {
		candidates.bits = make([]uint64, words)
	} else {
		clear(candidates.bits)
	}
	for i, key := range cp.windowKeys[name] {
		addCommits(candidates.bits, cp.sharedWindowCommits(key, cp.windowRefs[name][i]))
	}
	if p := cp.byName[name]; p != nil && !strings.EqualFold(p.Repository, cp.controlRepo) {
		addCommits(candidates.bits, cp.controlRepositoryCommits())
	}
	candidates.size = 0
	for _, word := range candidates.bits {
		candidates.size += bits.OnesCount64(word)
	}
	return candidates
}

func addCommits(into []uint64, set *commitSet) {
	for w := range into {
		into[w] |= set.word(w)
	}
}

// sharedWindowCommits is one shared window's commits as ranks, built once per
// window: packages released at the same boundaries share the view.
func (cp *computation) sharedWindowCommits(key string, window map[string]bool) *commitSet {
	if set, ok := cp.windowCommits[key]; ok {
		return set
	}
	set := commitSetOf(len(cp.commits), func(yield func(int)) {
		for commit := range window {
			if rec := cp.byKey[commit]; rec != nil {
				yield(rec.rank)
			}
		}
	})
	if cp.windowCommits == nil {
		cp.windowCommits = make(map[string]*commitSet)
	}
	cp.windowCommits[key] = set
	return set
}

// controlRepositoryCommits is the union's commits whose key names the control
// repository, the ones inWindow decides by the control rule.
func (cp *computation) controlRepositoryCommits() *commitSet {
	if cp.controlCommits == nil {
		cp.controlCommits = commitSetOf(len(cp.commits), func(yield func(int)) {
			for _, rec := range cp.commits {
				if repository, _ := splitHistoryKey(rec.key); strings.EqualFold(repository, cp.controlRepo) {
					yield(rec.rank)
				}
			}
		})
	}
	return cp.controlCommits
}

// windowAuthorSharingMinimum is the union length from which one window's
// attribution is worth identifying and sharing: below it, hashing the identity
// costs more than scanning the commits it stands for.
const windowAuthorSharingMinimum = 16

// windowAuthorSet is one window identity's attribution: the authors of its
// pending window and of the fresh part of it.
type windowAuthorSet struct{ window, fresh []Author }

// windowIdentity names every input inWindow and containedInBaseline read for a
// package. Two packages with the same identity give the same answer to both
// questions for every commit in the union, so they share one attribution.
//
// It is a comparable value rather than an assembled key because a single
// history — the ordinary monorepo — identifies a window with three strings it
// already holds, and building a key for each of a thousand packages would
// cost more than the scan the sharing saves. Only a composed workspace, whose
// window spans a variable set of repositories, assembles one.
type windowIdentity struct {
	// The single-history case: the window's shared boundary, and the two
	// commits containedInBaseline compares against.
	window, baseline, stable string
	// The composed case: the package's repository role, the history views its
	// window was attached from, and its boundary in each of them.
	composed string
}

func (cp *computation) windowIdentity(name string) windowIdentity {
	if len(cp.histories) == 0 {
		id := windowIdentity{window: cp.windowKey[name]}
		if rel := cp.rel[name]; rel != nil {
			id.baseline, id.stable = rel.BaselineCommit, rel.StableCommit
		}
		return id
	}
	var b strings.Builder
	switch p := cp.byName[name]; {
	case p == nil:
		b.WriteString("unknown")
	case strings.EqualFold(p.Repository, cp.controlRepo):
		b.WriteString("control")
	default:
		b.WriteString("source")
	}
	b.WriteByte(0x02)
	for _, key := range cp.windowKeys[name] {
		b.WriteString(key)
		b.WriteByte(0x01)
	}
	b.WriteByte(0x02)
	repositories := make([]string, 0, len(cp.stableBoundaries[name]))
	for repository := range cp.stableBoundaries[name] {
		repositories = append(repositories, repository)
	}
	slices.Sort(repositories)
	for _, repository := range repositories {
		b.WriteString(repository)
		b.WriteByte(0x01)
		b.WriteString(cp.stableBoundaries[name][repository])
		b.WriteByte(0x01)
		b.WriteString(cp.publishedBoundaries[name][repository])
		b.WriteByte(0x02)
	}
	return windowIdentity{composed: b.String()}
}

// windowRepositories are the histories whose commits a package's window can
// contain: the repositories its boundaries were resolved against, plus the
// control repository, whose intent reaches a source package through its own
// admission rule rather than through a shared window. A nil result means a
// legacy single history, where every commit is a candidate.
func (cp *computation) windowRepositories(name string) map[string]bool {
	if len(cp.histories) == 0 {
		return nil
	}
	out := make(map[string]bool, len(cp.stableBoundaries[name])+1)
	for repository := range cp.stableBoundaries[name] {
		out[globx.Fold(repository)] = true
	}
	out[globx.Fold(cp.controlRepo)] = true
	return out
}

func appendUniqueAuthor(out []Author, seen map[string]bool, author Author) []Author {
	key := author.key()
	if seen[key] {
		return out
	}
	seen[key] = true
	return append(out, author)
}

// DedupeAuthors keeps the first occurrence of each identity, preserving order.
// Order is what carries the meaning here — the git author before the people a
// trailer adds, and the commit sequence across a window — so sorting would
// throw away the one thing the list says besides who.
//
// The changelog's section reads its authors through this function too, so the
// planner and the renderer cannot disagree about who one person is.
func DedupeAuthors(in []Author) []Author {
	if len(in) < 2 {
		return in
	}
	seen := make(map[string]bool)
	out := make([]Author, 0, min(len(in), 8))
	for _, a := range in {
		out = appendUniqueAuthor(out, seen, a)
	}
	return out
}
