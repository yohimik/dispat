// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"
)

func TestArtifactRootCannotAliasRepositoryMetadata(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0700))
	require.NoError(t, os.Symlink(".git", filepath.Join(dir, "dist")))
	o := outcome{Success: true, Artifacts: []artifact{{Path: "dist/config", Data: []byte("unexpected")}}}
	require.NoError(t, o.validate([]string{"dist"}))
	require.Error(t, o.install(dir))
	require.NoFileExists(t, filepath.Join(dir, ".git", "config"))
}

func TestArtifactRootsCannotCollide(t *testing.T) {
	for _, paths := range [][]string{{"out/x", "out/x/y"}, {"out/x/y", "out/x"}, {"out/X", "out/x"}} {
		o := outcome{Success: true, Artifacts: []artifact{{Path: paths[0]}, {Path: paths[1]}}}
		require.Error(t, o.validate([]string{"out"}), paths)
	}
}

func TestArtifactFileAndDirectoryRoundTrip(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "dist"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "program"), []byte("code"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "report.txt"), []byte("ok"), 0644))
	files, err := collect(dir, []string{"dist", "report.txt"})
	require.NoError(t, err)
	require.Equal(t, []artifact{{Path: "dist/program", Executable: true, Data: []byte("code")}, {Path: "report.txt", Data: []byte("ok")}}, files)
	result := outcome{Success: true, Artifacts: files}
	require.NoError(t, result.validate([]string{"dist", "report.txt"}))
	output := t.TempDir()
	require.NoError(t, result.install(output))
	for _, file := range files {
		path := filepath.Join(output, file.Path)
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, file.Data, data)
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.Equal(t, file.Executable, info.Mode()&0111 != 0)
	}
	require.NoError(t, (outcome{}).install(""))
	require.Error(t, result.install(filepath.Join(dir, "absent")))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "newdir"), 0755))
	require.Error(t, (outcome{Artifacts: []artifact{{Path: "newdir"}}}).install(dir))
}

func TestArtifactsTransportRequiresMatchingRecipientAndContent(t *testing.T) {
	pub, sec, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	other, osk, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	o := outcome{Offer: "offer", Approval: "approval", Success: true, Log: "private-log", Artifacts: []artifact{{Path: "dist/bin", Data: []byte("private-artifact")}}}
	data, err := o.seal(*pub)
	require.NoError(t, err)
	require.NotContains(t, string(data), o.Log)
	require.NotContains(t, string(data), "private-artifact")
	roundtrip, err := openSealedArtifacts(data, pub, sec)
	require.NoError(t, err)
	require.Equal(t, o, roundtrip)
	_, err = openSealedArtifacts(data, other, osk)
	require.Error(t, err)
	data[len(data)-1] ^= 1
	_, err = openSealedArtifacts(data, pub, sec)
	require.Error(t, err)
	first, err := o.digest(Work{Task: "build"})
	require.NoError(t, err)
	o.Log, o.Approval = "unrelated", "another"
	same, err := o.digest(Work{Task: "build"})
	require.NoError(t, err)
	require.Equal(t, first, same)
	changed, err := o.digest(Work{Task: "other"})
	require.NoError(t, err)
	require.NotEqual(t, first, changed)
	o.Artifacts[0].Data = []byte("changed")
	changed, err = o.digest(Work{Task: "build"})
	require.NoError(t, err)
	require.NotEqual(t, first, changed)
}

func TestArtifactPathsAndCeilings(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, path := range []string{"", ".", "/abs", "../outside", "out/../x", "out/.git/config", "out/.GIT/hooks", "out/.git./config", "out/.git /config", "out\\x", "out/file\x00"} {
		require.False(t, safePath(path), path)
		_, err := collect(dir, []string{path})
		require.Error(t, err)
	}
	require.NoError(t, os.Mkdir(filepath.Join(dir, "out"), 0755))
	require.NoError(t, os.Symlink("..", filepath.Join(dir, "out", "child")))
	for _, path := range []string{"out", "out/child", "absent"} {
		_, err := collect(dir, []string{path})
		require.Error(t, err)
	}
	large := make([]byte, maxArtifactBytes+1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large"), large, 0644))
	_, err = collect(dir, []string{"large"})
	require.Error(t, err)
	for _, o := range []outcome{
		{Log: strings.Repeat("x", maxLogBytes+1)},
		{Artifacts: make([]artifact, maxArtifactFiles+1)},
		{Artifacts: []artifact{{Path: "out", Data: large}}},
		{Artifacts: []artifact{{Path: "out"}, {"out", false, nil}}},
		{Artifacts: []artifact{{Path: "outside"}}},
	} {
		require.Error(t, o.validate([]string{"out"}))
	}
}

func TestArtifactSafetyBeforeWrite(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dist", ".git"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", ".git", "config"), []byte("private"), 0600))
	_, err = collect(dir, []string{"dist"})
	require.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "report"), []byte("old"), 0600))
	_, err = collect(dir, []string{"report", "report"})
	require.Error(t, err)
	require.Error(t, (outcome{}).validate([]string{"../outside"}))
	for _, path := range []string{"../outside", strings.Repeat("x", maxPathBytes), "dist/\u200b.git", "dist/.GIT/hooks"} {
		require.Error(t, (outcome{Artifacts: []artifact{{Path: "report"}, {Path: path}}}).install(dir))
		data, err := os.ReadFile(filepath.Join(dir, "report"))
		require.NoError(t, err)
		require.Equal(t, "old", string(data))
	}
	require.NoError(t, (outcome{Artifacts: []artifact{{Path: "report", Data: []byte("new")}}}).install(dir))
	data, err := os.ReadFile(filepath.Join(dir, "report"))
	require.NoError(t, err)
	require.Equal(t, "new", string(data))
}

func TestArtifactNameNearFilesystemLimit(t *testing.T) {
	dir := t.TempDir()
	name := strings.Repeat("x", 250)
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("old"), 0600))
	o := outcome{Artifacts: []artifact{{Path: name, Data: []byte("replacement")}}}
	require.NoError(t, o.install(dir))
}

func TestOpenSealedArtifactsRejectsExcessFilesBeforeMaterialization(t *testing.T) {
	pub, sec, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	result := outcome{Artifacts: make([]artifact, maxArtifactFiles+1)}
	encoded, err := result.seal(*pub)
	require.NoError(t, err)
	partial, err := openSealedArtifacts(encoded, pub, sec)
	require.Error(t, err)
	require.Empty(t, partial.Artifacts)
}

func TestArtifactListDecoder(t *testing.T) {
	var list artifactList
	require.NoError(t, list.UnmarshalJSON([]byte("null")))
	require.Nil(t, list)
	for _, raw := range []string{"", "{}", "[42]"} {
		require.Error(t, list.UnmarshalJSON([]byte(raw)))
	}
}

func TestMinerCannotOmitDeclaredArtifacts(t *testing.T) {
	result := outcome{Success: true, Artifacts: []artifact{{Path: "dist/api"}}}
	require.Error(t, result.validate([]string{"dist", "other"}))
	require.Error(t, (outcome{Success: true}).validate([]string{"dist"}))
	require.NoError(t, result.validate([]string{"dist"}))
}

func TestOutputRootsMustBeDisjointBeforeAdmission(t *testing.T) {
	for _, paths := range [][]string{{"out", "OUT"}, {"out/subdir", "Out"}, {"../outside"}, {"out", "out"}, make([]string, maxArtifactFiles+1)} {
		require.ErrorContains(t, validateOutputPaths(paths), "artifact")
	}
	require.NoError(t, validateOutputPaths([]string{"api/dist", "docs/dist", "coverage"}))
}

func TestConsoleOutputBeyondTheLimitIsTruncatedWithoutChangingTheVerdict(t *testing.T) {
	logs := &boundedBuffer{limit: maxLogBytes, isTruncating: true}
	chunk := []byte(strings.Repeat("y", 4096))
	for range 2 * maxLogBytes / len(chunk) {
		written, err := logs.Write(chunk)
		require.NoError(t, err, "a verbose command is not killed by its own log")
		require.Equal(t, len(chunk), written)
	}
	require.Equal(t, maxLogBytes, logs.Len())
	require.True(t, strings.HasSuffix(logs.String(), fmt.Sprintf(truncatedLogMarkerFormat, maxLogBytes)))
	work := Work{ID: "job"}
	full := outcome{Success: true, Log: logs.String()}
	require.NoError(t, full.validate(nil))
	truncated, err := full.digest(work)
	require.NoError(t, err)
	quiet, err := outcome{Success: true}.digest(work)
	require.NoError(t, err)
	require.Equal(t, quiet, truncated, "the log is not part of the digest")
	strict := &boundedBuffer{limit: 1}
	_, err = strict.Write([]byte("xy"))
	require.Error(t, err, "Git transfers keep failing past their bound")
}

func TestArtifactCeilingsNameTheLimit(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "large"), make([]byte, maxArtifactBytes+1), 0644))
	_, err = collect(dir, []string{"large"})
	require.ErrorContains(t, err, fmt.Sprintf("more than %d bytes", maxArtifactBytes))
	many := filepath.Join(dir, "many")
	require.NoError(t, os.Mkdir(many, 0755))
	for i := range maxArtifactFiles + 1 {
		require.NoError(t, os.WriteFile(filepath.Join(many, fmt.Sprint(i)), nil, 0644))
	}
	_, err = collect(dir, []string{"many"})
	require.ErrorContains(t, err, fmt.Sprintf("more than %d files", maxArtifactFiles))
}

func TestArtifactsDigestBindsTheAttemptItWasProducedFor(t *testing.T) {
	result := outcome{Success: true, Artifacts: artifactList{{Path: "out", Data: []byte("same bytes")}}}
	first, err := result.digest(Work{ID: "partition-nonce", Attempt: 1})
	require.NoError(t, err)
	retry, err := result.digest(Work{ID: "partition-nonce", Attempt: 2})
	require.NoError(t, err)
	reissued, err := result.digest(Work{ID: "next-nonce", Attempt: 1})
	require.NoError(t, err)
	require.NotEqual(t, first, retry, "a digest disclosed in an expired attempt cannot be replayed in the next one")
	require.NotEqual(t, first, reissued)
}

// TestUndeliveredArtifactsEvidenceStaysFixed pins the text whose SHA-256 a
// round sends as dispute evidence against a silent miner: a juror or a client
// of another build must derive the same evidence, so the text never changes.
func TestUndeliveredArtifactsEvidenceStaysFixed(t *testing.T) {
	require.Equal(t, "no paid miner delivered artifacts that match the accepted digest", undeliveredArtifactsError)
	evidence := sha256.Sum256([]byte(undeliveredArtifactsError))
	require.Equal(t, "47468c6ecbc7af5e61705e171da24ad4a5d533c9a830ff7a8d47b6359f86e296", hex.EncodeToString(evidence[:]))
}
