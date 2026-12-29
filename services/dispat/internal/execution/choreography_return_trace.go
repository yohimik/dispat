// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// One trace line per HTTPS exchange of the return channel, on the node that
// sends it and on the first node that serves it: the path, the message kind,
// the status, the bytes each way and how long it took. Bodies, headers and
// signatures are never logged, and an endpoint carries no credential.

import (
	"github.com/yohimik/kit/pkg/logger"
	"net/http"
	"time"
)

const (
	returnExchangeLogMessage       = "return exchange"
	returnExchangeServedLogMessage = "return exchange served"
	returnExchangePathLogKey       = "path"
	returnExchangeKindLogKey       = "kind"
	returnExchangeStatusLogKey     = "status"
	returnExchangeSentLogKey       = "sentBytes"
	returnExchangeReceivedLogKey   = "receivedBytes"
	returnExchangeTookLogKey       = "took"
	returnExchangeAnsweredLogKey   = "answered"
)

// do sends one request and traces the exchange once its answer has arrived,
// or once it is known that none will.
func (c *ChoreographyReturnClient) do(request *http.Request, kind MessageKind) (*http.Response, error) {
	started := time.Now()
	response, err := c.client.Do(request)
	if outputLog := executionLogger(c.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		fields := []logger.Field{
			logger.Str(returnExchangePathLogKey, request.URL.Path),
			logger.Str(returnExchangeKindLogKey, string(kind)),
			logger.Int64(returnExchangeSentLogKey, request.ContentLength),
			logger.Duration(returnExchangeTookLogKey, time.Since(started)),
			logger.Bool(returnExchangeAnsweredLogKey, err == nil),
		}
		if err == nil {
			fields = append(fields, logger.Int(returnExchangeStatusLogKey, response.StatusCode),
				logger.Int64(returnExchangeReceivedLogKey, response.ContentLength))
		}
		outputLog.Trace(returnExchangeLogMessage, fields...)
	}
	if err != nil {
		return nil, err
	}
	return response, nil
}

// returnExchangeRecorder keeps the status and the byte count a handler wrote.
type returnExchangeRecorder struct {
	http.ResponseWriter
	status  int
	written int64
}

func (r *returnExchangeRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *returnExchangeRecorder) Write(data []byte) (int, error) {
	n, err := r.ResponseWriter.Write(data)
	r.written += int64(n)
	return n, err
}
