// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package mining

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func TestMiningJurorReplaysAuthenticatedPlanListings(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("miner runtime requires a non-root OS user")
	}
	miner, box, work := pickupFixture(t)
	work.Run = "listing-run"
	work.Terms = Offer{Reward: "5 S", GroupReward: "5 S", TimeoutSeconds: 60,
		Matches: 2, MaximumMiners: 2, IsBonded: true, StakeMultiple: 9,
		ChallengeWindowSeconds: 3600, DisclosureWindowSeconds: 900}
	work.Listings = []string{
		"DISPAT_FEATURES=first=1\nsecond", "DISPAT_PACKAGE=lib", "DISPAT_STAGE=run:test",
		"DISPAT_UPDATED_PACKAGES=", "DISPAT_WORKSPACE_PACKAGES=PRIVATE_KEY",
		"DISPAT_WORKSPACE_PRIVATE_KEY_NAME=private-key",
	}
	work.Command = `set -eu
test "$DISPAT_FEATURES" = 'first=1
second'
test "$DISPAT_STAGE" = run:test
test "$DISPAT_PACKAGE" = lib
test "${DISPAT_UPDATED_PACKAGES?}" = ''
test "${DISPAT_OUTPUTS?}" = ''
test "$DISPAT_WORKSPACE_PACKAGES" = PRIVATE_KEY
test "$DISPAT_WORKSPACE_PRIVATE_KEY_NAME" = private-key
test "${DISPAT_CONFIGURED_SECRET-unset}" = unset
test "${DISPAT_OUTPUT_INHERITED-unset}" = unset
test "$DISPAT_SHARD_INDEX/$DISPAT_SHARD_COUNT/$DISPAT_TASK_ID" = "0/1/test"
test -n "$DISPAT_ASSIGNMENT_ID"
test -f "$DISPAT_OUTPUT"
printf 'OBSERVED=ok\n' >> "$DISPAT_OUTPUT"
test "$(cat "$DISPAT_OUTPUT")" = OBSERVED=ok
printf '%s\n' "$DISPAT_FEATURES" > result.txt
awk 'BEGIN { for (name in ENVIRON) if (name ~ /^DISPAT_/) printf "%s=%s%c", name, ENVIRON[name], 0 }'`
	work.Outputs = []string{"result.txt"}
	t.Setenv("DISPAT_CONFIGURED_SECRET", "must stay on the host")
	t.Setenv("DISPAT_OUTPUT_INHERITED", "must stay on the host")
	envPath := filepath.Join(t.TempDir(), "environment")
	installListingDockerFixture(t, envPath)

	ctx := t.Context()
	spec, err := jobSpec(work)
	require.NoError(t, err)
	job := marketapi.JobView{ID: "0x" + strings.Repeat("a", 64), Recipe: wireDigest(spec.Recipe), Policy: wireDigest(spec.Policy), Bonded: true}
	location, err := offerLocation(work)
	require.NoError(t, err)
	encoded, ok := strings.CutPrefix(location, listingLocationPrefix)
	require.True(t, ok)
	body, err := base64.RawURLEncoding.DecodeString(encoded)
	require.NoError(t, err)
	bad := bytes.Replace(body, []byte("DISPAT_PACKAGE=lib"), []byte("DISPAT_PACKAGE=net"), 1)
	reader := func(location string, job marketapi.JobView, timing chainprofile.JobTiming) (Work, error) {
		return decodeAnnouncedOffer(location, job, timing, true)
	}
	_, err = reader(listingLocationPrefix+base64.RawURLEncoding.EncodeToString(bad), job, legacyMiningTiming.Job)
	require.Error(t, err)
	jurorWork, err := reader(location, job, legacyMiningTiming.Job)
	require.NoError(t, err)
	require.Equal(t, work.Listings, jurorWork.Listings)

	ref := work.offerRef()
	oid, err := box.publish(ctx, box.source, ref, work.offerBody())
	require.NoError(t, err)
	minerWork, _, err := box.readOffer(ctx, ref, oid)
	require.NoError(t, err)
	// Use the same ID written to result digests for the miner and juror.
	minerWork.JobID = job.ID
	root, err := box.materialize(ctx, work.Source)
	require.NoError(t, err)
	run, err := prepareRun(ctx, root, minerWork, miner.limits.MinerLimits, zerolog.Nop())
	require.NoError(t, err)
	var outputSizes []int64
	got, err := run.run(ctx, "miner-assignment", func() error {
		files, err := filepath.Glob(filepath.Join(filepath.Dir(run.root), "dispat-output-*"))
		require.NoError(t, err)
		require.Len(t, files, 1, "the monitored assignment contains the output at both storage checks")
		info, err := os.Stat(files[0])
		require.NoError(t, err)
		outputSizes = append(outputSizes, info.Size())
		return nil
	})
	require.NoError(t, err)
	require.True(t, got.Success, got.Log)
	require.Equal(t, []int64{0, int64(len("OBSERVED=ok\n"))}, outputSizes)
	require.Len(t, got.Artifacts, 1)
	minerEnv := readListingScriptEnvironment(t, envPath)
	require.NoError(t, os.Remove(envPath))
	want, err := got.digest(minerWork)
	require.NoError(t, err)
	d := &duty{market: &marketplace{client: listingAnnouncementRuntime{location: location}}, limits: miner.limits}
	_, err = d.verdict(ctx, job, marketapi.RoundView{}, 0, zerolog.Nop())
	require.ErrorIs(t, err, errMissingInputs)
	require.NoFileExists(t, envPath, "production duty must not replay the versioned offer")
	actual, err := d.verdictWithOfferReader(ctx, job, marketapi.RoundView{}, 0, zerolog.Nop(), reader)
	require.NoError(t, err)
	require.Equal(t, want, actual)

	jurorEnv := readListingScriptEnvironment(t, envPath)
	require.Equal(t, "miner-assignment", minerEnv["DISPAT_ASSIGNMENT_ID"])
	require.Regexp(t, `^reexecution-[a-f0-9]{32}$`, jurorEnv["DISPAT_ASSIGNMENT_ID"])
	require.Equal(t, filepath.Dir(run.root), filepath.Dir(minerEnv["DISPAT_OUTPUT"]))
	require.NoFileExists(t, minerEnv["DISPAT_OUTPUT"])
	require.True(t, filepath.IsAbs(jurorEnv["DISPAT_OUTPUT"]))
	require.NotEqual(t, minerEnv["DISPAT_OUTPUT"], jurorEnv["DISPAT_OUTPUT"])
	expected := map[string]string{
		"DISPAT_SHARD_INDEX":            "0",
		"DISPAT_SHARD_COUNT":            "1",
		"DISPAT_TASK_ID":                "test",
		"DISPAT_OUTPUTS":                "",
		"DISPAT_INTERNAL_RUNTIME_IMAGE": work.Manifest,
	}
	for _, listing := range work.Listings {
		name, value, _ := strings.Cut(listing, "=")
		expected[name] = value
	}
	for _, environment := range []map[string]string{minerEnv, jurorEnv} {
		delete(environment, "DISPAT_ASSIGNMENT_ID")
		require.Contains(t, environment, "DISPAT_ARTIFACT")
		require.Equal(t, environment["DISPAT_OUTPUT"], environment["DISPAT_ARTIFACT"])
		require.Contains(t, environment, "DISPAT_ARTIFACTS")
		require.Equal(t, environment["DISPAT_OUTPUTS"], environment["DISPAT_ARTIFACTS"])
		delete(environment, "DISPAT_ARTIFACT")
		delete(environment, "DISPAT_ARTIFACTS")
		delete(environment, "DISPAT_OUTPUT")
		require.Equal(t, expected, environment)
	}
}

type listingAnnouncementRuntime struct {
	marketapi.Runtimex
	location string
}

func (r listingAnnouncementRuntime) Announcements(context.Context, string, uint64, uint64) ([]string, error) {
	return []string{r.location}, nil
}

func readListingScriptEnvironment(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	fields := bytes.Split(data, []byte{0})
	require.NotEmpty(t, data)
	require.Empty(t, fields[len(fields)-1])
	environment := make(map[string]string)
	for _, row := range fields[:len(fields)-1] {
		name, value, ok := strings.Cut(string(row), "=")
		require.True(t, ok)
		require.NotContains(t, environment, name)
		environment[name] = value
	}
	return environment
}

func installListingDockerFixture(t *testing.T, envPath string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	capture := "'" + strings.ReplaceAll(envPath, "'", `'\''`) + "'"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(fmt.Sprintf(`#!/bin/sh
set -eu
case "$1" in
 buildx) echo "$MINING_INDEX";;
 image|rm|ps) :;;
 run)
  unset DISPAT_CONFIGURED_SECRET DISPAT_OUTPUT_INHERITED
  shift
  while [ "$1" != --entrypoint ]; do
   case "$1" in
    --env-file)
     while IFS= read -r entry; do export "$entry"; done < "$2"
     shift;;
    --env) export "$2"; shift;;
    --workdir) cd "$2"; shift;;
   esac
   shift
  done
  shell="$2"
  shift 3
  exec "$shell" "$@" > %s
 ;;
esac
`, capture)), 0o700))
}
