// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	returnStagingFileName              = "spool-is-a-file"
	returnStagingFileContent           = "occupied"
	returnStagingFileMode              = 0o600
	returnStagingShortBody             = "short"
	returnStagingBrokerSignalCount     = 1
	returnStagingDefaultTransferWindow = 0
	returnStagingUnavailableBody       = "result staging unavailable\n"
	returnStagingPayloadMismatchBody   = "result bytes do not match proposal\n"
)

func TestChoreographyReturnRejectsResultBeforeImportWhenStagingFails(t *testing.T) {
	signer, err := NewSigner(returnTransportTestSecret)
	require.NoError(t, err)
	for _, test := range []struct {
		name           string
		isSpoolBlocked bool
		status         int
		diagnostic     string
	}{
		{
			name:           "spool path is a regular file",
			isSpoolBlocked: true,
			status:         http.StatusServiceUnavailable,
			diagnostic:     returnStagingUnavailableBody,
		},
		{
			name:       "signed payload is truncated",
			status:     http.StatusBadRequest,
			diagnostic: returnStagingPayloadMismatchBody,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			release := make(chan struct{})
			close(release)
			broker := &timedReturnResultBroker{
				entered:  make(chan struct{}, returnStagingBrokerSignalCount),
				observed: make(chan error, returnStagingBrokerSignalCount),
				release:  release,
			}
			handler := timedReturnResultHandler(t, broker, returnStagingDefaultTransferWindow)
			spool := handler.opts.TempDir
			request := timedReturnResultRequest(t, signer, returnTimeoutTestDirectURL)
			request.TLS = &tls.ConnectionState{}
			if test.isSpoolBlocked {
				handler.opts.TempDir = filepath.Join(spool, returnStagingFileName)
				require.NoError(t, os.WriteFile(handler.opts.TempDir, []byte(returnStagingFileContent), returnStagingFileMode))
			} else {
				request.Body = io.NopCloser(bytes.NewBufferString(returnStagingShortBody))
			}

			refusal := httptest.NewRecorder()
			handler.ServeHTTP(refusal, request)
			require.Equal(t, test.status, refusal.Code)
			require.Equal(t, test.diagnostic, refusal.Body.String())
			require.Empty(t, broker.entered, "failed staging must not reach result import")
			if test.isSpoolBlocked {
				contents, err := os.ReadFile(handler.opts.TempDir)
				require.NoError(t, err)
				require.Equal(t, returnStagingFileContent, string(contents))
				require.NoError(t, os.Remove(handler.opts.TempDir))
				handler.opts.TempDir = spool
			}
			entries, err := os.ReadDir(spool)
			require.NoError(t, err)
			require.Empty(t, entries, "partial transfers must leave no staged pack")

			valid := timedReturnResultRequest(t, signer, returnTimeoutTestDirectURL)
			valid.TLS = &tls.ConnectionState{}
			accepted := httptest.NewRecorder()
			handler.ServeHTTP(accepted, valid)
			require.Equal(t, http.StatusOK, accepted.Code, "%s", accepted.Body.String())
			require.Len(t, broker.entered, returnStagingBrokerSignalCount, "restoring staging must admit the same proposal")
			require.NoError(t, <-broker.observed)
		})
	}
}
