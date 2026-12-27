//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

const (
	bootstrapCoverageLoopback          = "127.0.0.1:0"
	bootstrapCoverageHTTPPrefix        = "http://"
	bootstrapCoverageHTTPSPrefix       = "https://"
	bootstrapCoverageAnotherHost       = "localhost"
	bootstrapCoverageGeneration        = "saved-generation"
	bootstrapCoverageForeignGeneration = "other-generation"
	bootstrapCoverageGraph             = "retained-graph"
	bootstrapCoveragePlan              = "retained-plan"
	bootstrapCoverageClaimPath         = "/dispat/choreography/v1/claim"
	bootstrapCoverageTmpEnv            = "TMPDIR"
	bootstrapCoverageBlockedTmp        = "unavailable-temp"
	bootstrapCoveragePinHex            = "f"
	bootstrapCoveragePinLength         = 64
)

func TestPreparedReturnChannelRefusesAChangedOrUnreadableJournal(t *testing.T) {
	app := runIdentityErrorsApp(t, true)
	listener := holdBootstrapCoveragePort(t)
	listen := listener.Addr().String()
	endpoint := bootstrapCoverageHTTPSPrefix + listen
	channel, err := app.openRunReturnChannel(bootstrapCoverageHTTPPrefix+listen, retainedRunAbsentValueText)
	require.ErrorContains(t, err, returnEndpointShapeError)
	require.Nil(t, channel)
	channel, err = app.openRunReturnChannel(endpoint, retainedRunAbsentValueText)
	require.EqualError(t, err, returnJournalMissingError)
	require.Nil(t, channel)
	require.NoError(t, app.prepareFirstRunIdentity(t.Context(), endpoint, listen))
	t.Cleanup(func() { require.NoError(t, app.returnJournal.close()) })
	_, port, err := net.SplitHostPort(listen)
	require.NoError(t, err)

	channel, err = app.openRunReturnChannel(endpoint, net.JoinHostPort(bootstrapCoverageAnotherHost, port))
	require.EqualError(t, err, returnEndpointPreparedIdentityMismatchError)
	require.Nil(t, channel)
	identityPath := filepath.Join(app.returnJournal.dir, firstRunJournalIdentityFileName)
	require.NoError(t, os.Chmod(identityPath, runJournalErrorsSharedMode))
	channel, err = app.openRunReturnChannel(endpoint, listen)
	require.EqualError(t, err, firstRunJournalUnsafeIdentityFileErrorText)
	require.Nil(t, channel)
	require.NoError(t, os.Chmod(identityPath, firstRunJournalPrivateFileMode))

	message, _, _ := strings.Cut(returnListenerBindErrorFormat, "%")
	channel, err = app.openRunReturnChannel(endpoint, listen)
	require.ErrorContains(t, err, strings.TrimSpace(message))
	require.Nil(t, channel)
	identity, err := app.returnJournal.read()
	require.NoError(t, err)
	require.Equal(t, listen, identity.Listen)
	require.Equal(t, app.runID, identity.Run)
}

func TestRetainedReturnListenerClosesWhenTaskBindingFails(t *testing.T) {
	listener := holdBootstrapCoveragePort(t)
	listen := listener.Addr().String()
	identity := runJournalErrorsIdentity(t, runJournalErrorsRun(bootstrapCoveragePinHex))
	identity.Endpoint, identity.Listen = bootstrapCoverageHTTPSPrefix+listen, listen
	identity.Generation = bootstrapCoverageGeneration
	binding := bootstrapCoverageBinding(identity.Run)
	options := retainedRunReturnChannelOptions{identity: identity, binding: binding, log: zerolog.Nop()}

	wrong := options
	wrong.identity.Endpoint = bootstrapCoverageHTTPPrefix + listen
	channel, err := openRetainedRunReturnChannel(wrong)
	require.ErrorContains(t, err, returnEndpointShapeError)
	require.Nil(t, channel)
	wrong = options
	wrong.identity.Generation = bootstrapCoverageForeignGeneration
	channel, err = openRetainedRunReturnChannel(wrong)
	require.EqualError(t, err, retainedReturnAddressIdentityMismatchError)
	require.Nil(t, channel)
	wrong = options
	wrong.identity.CertPin = strings.Repeat(bootstrapCoveragePinHex, bootstrapCoveragePinLength)
	channel, err = openRetainedRunReturnChannel(wrong)
	require.ErrorContains(t, err, firstRunJournalCertificatePinMismatchErrorText)
	require.Nil(t, channel)

	channel, err = openRetainedRunReturnChannel(options)
	message, _, _ := strings.Cut(retainedReturnListenerBindErrorFormat, "%")
	require.ErrorContains(t, err, strings.TrimSpace(message))
	require.Nil(t, channel)
	require.NoError(t, listener.Close())

	channel, err = openRetainedRunReturnChannel(options)
	require.EqualError(t, err, returnHandlerCannotBindBrokerError)
	require.Nil(t, channel)
	rebound, err := net.Listen(runReturnNetworkName, listen)
	require.NoError(t, err, "failed task binding released the listener it had just opened")
	require.NoError(t, rebound.Close())
}

func TestTaskReturnBindingKeepsProbeOnlyUntilStorageAndBrokerAreReady(t *testing.T) {
	app := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	binding := bootstrapCoverageBinding(runJournalErrorsRun(bootstrapCoveragePinHex))
	signer, err := execution.NewSigner(t.Name())
	require.NoError(t, err)
	limits := formatTransferLimits(&config.ExecutionConfig{})
	coordinator := &execution.Coordinator{Run: binding.Run, Generation: binding.Generation,
		PlanDigest: binding.PlanDigest, GraphDigest: binding.GraphDigest, Signer: signer, Limits: limits}
	channel := &runReturnChannel{gate: &runReturnGate{}}
	t.Cleanup(func() { require.NoError(t, channel.close()) })
	broker := &execution.FirstNodeBroker{}
	require.EqualError(t, app.bindTaskReturnHandler(coordinator, broker, channel), returnHandlerCannotBindBrokerError)
	require.EqualError(t, app.bindProbeReturnHandler(nil, channel), returnProbeMissingPreflightError)
	wrongCoordinator := &execution.Coordinator{Run: binding.Run, Generation: binding.Generation,
		PlanDigest: binding.PlanDigest, GraphDigest: binding.GraphDigest, Limits: limits}
	require.Error(t, app.bindProbeReturnHandler(wrongCoordinator, channel))
	require.Equal(t, http.StatusServiceUnavailable, bootstrapCoverageReturnStatus(channel, bootstrapCoverageClaimPath))

	require.NoError(t, app.bindProbeReturnHandler(coordinator, channel))
	require.Equal(t, http.StatusBadRequest, bootstrapCoverageReturnStatus(channel, execution.ChoreographyProbePath))
	require.Equal(t, http.StatusNotFound, bootstrapCoverageReturnStatus(channel, bootstrapCoverageClaimPath))
	require.EqualError(t, app.bindTaskReturnHandler(coordinator, broker, channel), returnHandlerTransferTimeoutMissingError)
	options := taskReturnHandlerBinding{binding: binding, signer: signer, limits: limits, broker: broker,
		channel: channel, log: zerolog.Nop()}
	require.EqualError(t, bindTaskReturnHandler(options), returnHandlerTransferTimeoutMissingError)

	app.cfg.Execution = &config.ExecutionConfig{}
	directory := t.TempDir()
	staging := t.TempDir()
	blocked := filepath.Join(directory, bootstrapCoverageBlockedTmp)
	require.NoError(t, os.WriteFile(blocked, nil, firstRunJournalPrivateFileMode))
	t.Setenv(bootstrapCoverageTmpEnv, blocked)
	require.ErrorIs(t, app.bindTaskReturnHandler(coordinator, broker, channel), syscall.ENOTDIR)
	require.Equal(t, http.StatusNotFound, bootstrapCoverageReturnStatus(channel, bootstrapCoverageClaimPath))

	t.Setenv(bootstrapCoverageTmpEnv, staging)
	require.Error(t, app.bindTaskReturnHandler(wrongCoordinator, broker, channel))
	entries, err := os.ReadDir(staging)
	require.NoError(t, err)
	require.Empty(t, entries, "a rejected broker binding removes its staging directory")
	require.Empty(t, channel.tempDir)

	require.NoError(t, app.bindTaskReturnHandler(coordinator, broker, channel))
	require.Equal(t, http.StatusBadRequest, bootstrapCoverageReturnStatus(channel, execution.ChoreographyProbePath))
	require.Equal(t, http.StatusBadRequest, bootstrapCoverageReturnStatus(channel, bootstrapCoverageClaimPath))
	path := channel.tempDir
	require.DirExists(t, path)
	require.EqualError(t, app.bindTaskReturnHandler(coordinator, broker, channel), returnHandlerCannotBindBrokerError)
	require.Equal(t, path, channel.tempDir)
	require.NoError(t, channel.close())
	require.NoDirExists(t, path)
}

func holdBootstrapCoveragePort(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen(runReturnNetworkName, bootstrapCoverageLoopback)
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

func bootstrapCoverageBinding(run string) execution.ChoreographyRunBinding {
	return execution.ChoreographyRunBinding{Run: run, Generation: bootstrapCoverageGeneration,
		PlanDigest: bootstrapCoveragePlan, GraphDigest: bootstrapCoverageGraph}
}

func bootstrapCoverageReturnStatus(channel *runReturnChannel, path string) int {
	request := httptest.NewRequest(http.MethodPost, path, nil)
	request.TLS = &tls.ConnectionState{HandshakeComplete: true}
	response := httptest.NewRecorder()
	channel.gate.ServeHTTP(response, request)
	return response.Code
}
