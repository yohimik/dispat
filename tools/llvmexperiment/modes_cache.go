package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The remote cache of a reading C row: the HTTP server a self-hosted
// Turborepo or Nx remote cache is, on the host every process of the cell
// runs on, keeping each artifact as one file in place. It implements only
// what the pinned clients send: Turborepo's status, artifact GET, HEAD and
// PUT and its usage events (the Remote Cache API, turborepo.dev/api/remote-
// cache-spec), and Nx's artifact GET and PUT (the OpenAPI specification on
// nx.dev/docs/kb/self-hosted-caching).
const (
	remoteCacheListenAddress       = "127.0.0.1:0"
	remoteCacheURLFormat           = "http://%s"
	turboArtifactsPath             = "/v8/artifacts"
	turboStatusPath                = turboArtifactsPath + "/status"
	turboEventsPath                = turboArtifactsPath + "/events"
	nxArtifactsPath                = "/v1/cache"
	remoteCacheStatusBody          = `{"status":"enabled"}`
	remoteCacheUploadBody          = `{"urls":[]}`
	remoteCacheBearerPrefix        = "Bearer "
	remoteCacheJSONType            = "application/json"
	remoteCacheBinaryType          = "application/octet-stream"
	remoteCacheTemporaryPattern    = ".upload-*"
	remoteCacheHashPattern         = `^[a-fA-F0-9]{1,128}$`
	remoteCacheArtifactLimitBytes  = 64 << 20
	remoteCacheEventsLimitBytes    = 1 << 20
	remoteCacheConcurrentRequests  = 32
	remoteCacheRequestLimitCount   = 100000
	remoteCacheHeaderTimeout       = 10 * time.Second
	remoteCacheIdleTimeout         = 30 * time.Second
	remoteCacheShutdownTimeout     = 5 * time.Second
	remoteCacheRequestsFileName    = "cache-requests.json"
	remoteCacheTokenMissingText    = "remote cache request has no valid bearer token"
	remoteCacheHashErrorFormat     = "remote cache artifact hash %q is not 1 to 128 hexadecimal digits"
	remoteCacheLengthErrorFormat   = "remote cache upload of %s declares %d bytes; expected 0 to %d"
	remoteCacheTruncatedFormat     = "remote cache upload of %s carried %d of its %d bytes"
	remoteCacheUnknownRouteFormat  = "remote cache has no %s %s"
	remoteCacheRequestsDroppedText = "remote cache stopped recording requests at its limit"
	remoteCacheHitsErrorFormat     = "remote cache record holds %d artifacts with one accepted upload and one served download each, of %d packages: %s"
)

var (
	remoteCacheHash = regexp.MustCompile(remoteCacheHashPattern)
	// errArtifactStored is an Nx upload of a hash already stored.
	errArtifactStored = errors.New("remote cache artifact is already stored")
)

// remoteCacheRequest is one request the server answered, its times in
// seconds since the Unix epoch on the shared host clock.
type remoteCacheRequest struct {
	Method string  `json:"method"`
	Path   string  `json:"path"`
	Status int     `json:"status"`
	Bytes  int64   `json:"bytes"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
}

// remoteCacheServer serves one repetition's cache from Directory to clients
// that present Token. Requests are answered at most remoteCacheConcurrentRequests
// at a time and recorded up to remoteCacheRequestLimitCount.
type remoteCacheServer struct {
	Directory string
	Token     string
	listener  net.Listener
	server    *http.Server
	slots     chan struct{}
	served    chan error
	mutex     sync.Mutex
	requests  []remoteCacheRequest
	dropped   bool
}

// startRemoteCache listens on a loopback port and serves until close.
func startRemoteCache(directory, token string) (*remoteCacheServer, error) {
	if err := os.MkdirAll(directory, directoryMode); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", remoteCacheListenAddress)
	if err != nil {
		return nil, fmt.Errorf("remote cache cannot listen on %s: %w", remoteCacheListenAddress, err)
	}
	cache := &remoteCacheServer{Directory: directory, Token: token, listener: listener,
		slots: make(chan struct{}, remoteCacheConcurrentRequests), served: make(chan error, 1)}
	cache.server = &http.Server{Handler: cache, ReadHeaderTimeout: remoteCacheHeaderTimeout, IdleTimeout: remoteCacheIdleTimeout}
	go func() { cache.served <- cache.server.Serve(listener) }()
	return cache, nil
}

// URL is the base URL the clients are given.
func (cache *remoteCacheServer) URL() string {
	return fmt.Sprintf(remoteCacheURLFormat, cache.listener.Addr().String())
}

// close stops accepting, waits for the requests in flight, and returns what
// ended the server if it was not the close itself.
func (cache *remoteCacheServer) close() error {
	ctx, cancel := context.WithTimeout(context.Background(), remoteCacheShutdownTimeout)
	defer cancel()
	shutdown := cache.server.Shutdown(ctx)
	if errors.Is(shutdown, context.DeadlineExceeded) {
		shutdown = errors.Join(shutdown, cache.server.Close())
	}
	served := <-cache.served
	if errors.Is(served, http.ErrServerClosed) {
		served = nil
	}
	return errors.Join(shutdown, served)
}

// recorded is every request answered so far, oldest first.
func (cache *remoteCacheServer) recorded() []remoteCacheRequest {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	return append([]remoteCacheRequest{}, cache.requests...)
}

// isDropped reports whether requests were answered past the record's limit.
func (cache *remoteCacheServer) isDropped() bool {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	return cache.dropped
}

func (cache *remoteCacheServer) record(request remoteCacheRequest) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if len(cache.requests) >= remoteCacheRequestLimitCount {
		cache.dropped = true
		return
	}
	cache.requests = append(cache.requests, request)
}

func (cache *remoteCacheServer) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	select {
	case cache.slots <- struct{}{}:
	case <-request.Context().Done():
		return
	}
	defer func() { <-cache.slots }()
	started := time.Now()
	status, size := cache.answer(writer, request)
	cache.record(remoteCacheRequest{Method: request.Method, Path: request.URL.Path, Status: status, Bytes: size,
		Start: unixSeconds(started), End: unixSeconds(time.Now())})
}

// answer routes one request and returns its status and the artifact bytes
// it moved.
func (cache *remoteCacheServer) answer(writer http.ResponseWriter, request *http.Request) (int, int64) {
	if request.Header.Get("Authorization") != remoteCacheBearerPrefix+cache.Token {
		return reply(writer, http.StatusUnauthorized, remoteCacheTokenMissingText)
	}
	path := request.URL.Path
	switch {
	case path == turboStatusPath && request.Method == http.MethodGet:
		return replyJSON(writer, http.StatusOK, remoteCacheStatusBody)
	case path == turboEventsPath && request.Method == http.MethodPost:
		_, err := io.Copy(io.Discard, http.MaxBytesReader(writer, request.Body, remoteCacheEventsLimitBytes))
		if err != nil {
			return reply(writer, http.StatusBadRequest, err.Error())
		}
		return replyJSON(writer, http.StatusOK, "")
	case strings.HasPrefix(path, turboArtifactsPath+"/"):
		return cache.artifact(writer, request, strings.TrimPrefix(path, turboArtifactsPath+"/"), http.StatusAccepted)
	case strings.HasPrefix(path, nxArtifactsPath+"/"):
		return cache.artifact(writer, request, strings.TrimPrefix(path, nxArtifactsPath+"/"), http.StatusOK)
	}
	return reply(writer, http.StatusNotFound, fmt.Sprintf(remoteCacheUnknownRouteFormat, request.Method, path))
}

// artifact reads or writes one artifact. Turborepo accepts an upload with
// 202 and may overwrite; Nx accepts with 200 and is told 409 when the hash
// is already stored, as its specification requires.
func (cache *remoteCacheServer) artifact(writer http.ResponseWriter, request *http.Request, hash string, accepted int) (int, int64) {
	if !remoteCacheHash.MatchString(hash) {
		return reply(writer, http.StatusBadRequest, fmt.Sprintf(remoteCacheHashErrorFormat, hash))
	}
	path := filepath.Join(cache.Directory, hash)
	switch request.Method {
	case http.MethodGet, http.MethodHead:
		return cache.download(writer, request, path)
	case http.MethodPut:
		isExclusive := accepted == http.StatusOK
		if _, err := os.Stat(path); err == nil && isExclusive {
			return reply(writer, http.StatusConflict, "")
		}
		size, err := cache.upload(request, hash, path, isExclusive)
		if errors.Is(err, errArtifactStored) {
			return reply(writer, http.StatusConflict, "")
		}
		if err != nil {
			return reply(writer, http.StatusBadRequest, err.Error())
		}
		status, _ := replyJSON(writer, accepted, remoteCacheUploadBody)
		return status, size
	}
	return reply(writer, http.StatusMethodNotAllowed, fmt.Sprintf(remoteCacheUnknownRouteFormat, request.Method, request.URL.Path))
}

func (cache *remoteCacheServer) download(writer http.ResponseWriter, request *http.Request, path string) (int, int64) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return reply(writer, http.StatusNotFound, "")
	}
	if err != nil {
		return reply(writer, http.StatusInternalServerError, err.Error())
	}
	defer file.Close()
	information, err := file.Stat()
	if err != nil {
		return reply(writer, http.StatusInternalServerError, err.Error())
	}
	writer.Header().Set("Content-Type", remoteCacheBinaryType)
	writer.Header().Set("Content-Length", fmt.Sprint(information.Size()))
	writer.WriteHeader(http.StatusOK)
	if request.Method == http.MethodHead {
		return http.StatusOK, 0
	}
	written, _ := io.Copy(writer, file)
	return http.StatusOK, written
}

// upload stores the body under a temporary name and moves it into place
// only once every declared byte has arrived, so a stopped upload never
// leaves a readable artifact. An exclusive upload (Nx's) is linked into place,
// which fails when the hash is stored already, so two concurrent uploads of
// one hash keep the first; another (Turborepo's) is renamed over it.
func (cache *remoteCacheServer) upload(request *http.Request, hash, path string, isExclusive bool) (int64, error) {
	if request.ContentLength < 0 || request.ContentLength > remoteCacheArtifactLimitBytes {
		return 0, fmt.Errorf(remoteCacheLengthErrorFormat, hash, request.ContentLength, remoteCacheArtifactLimitBytes)
	}
	temporary, err := os.CreateTemp(cache.Directory, remoteCacheTemporaryPattern)
	if err != nil {
		return 0, err
	}
	defer os.Remove(temporary.Name())
	written, copyErr := io.Copy(temporary, io.LimitReader(request.Body, request.ContentLength))
	if err := errors.Join(copyErr, temporary.Close()); err != nil {
		return written, err
	}
	if written != request.ContentLength {
		return written, fmt.Errorf(remoteCacheTruncatedFormat, hash, written, request.ContentLength)
	}
	if !isExclusive {
		return written, os.Rename(temporary.Name(), path)
	}
	if err := os.Link(temporary.Name(), path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return written, errArtifactStored
		}
		return written, err
	}
	return written, nil
}

func reply(writer http.ResponseWriter, status int, text string) (int, int64) {
	writer.Header().Set("Content-Type", "text/plain")
	writer.WriteHeader(status)
	io.WriteString(writer, text)
	return status, 0
}

func replyJSON(writer http.ResponseWriter, status int, body string) (int, int64) {
	writer.Header().Set("Content-Type", remoteCacheJSONType)
	writer.WriteHeader(status)
	io.WriteString(writer, body)
	return status, 0
}

// verifyRemoteCacheHits holds a remote-cache row to its record: every
// package's outputs uploaded once and accepted, and served once, so the
// restore run's outputs came from this cache and from nowhere else. A hash
// uploaded or served more than once, or served without an upload, is
// refused, and so is a record that stopped at its limit.
func verifyRemoteCacheHits(requests []remoteCacheRequest, isDropped bool, packages int) error {
	type tally struct{ uploads, downloads int }
	hashes := map[string]*tally{}
	for _, request := range requests {
		hash, isArtifact := artifactHashOf(request.Path)
		if !isArtifact {
			continue
		}
		if hashes[hash] == nil {
			hashes[hash] = &tally{}
		}
		switch {
		case request.Method == http.MethodPut && request.Status >= http.StatusOK && request.Status < http.StatusMultipleChoices:
			hashes[hash].uploads++
		case request.Method == http.MethodGet && request.Status == http.StatusOK:
			hashes[hash].downloads++
		}
	}
	hits, problems := 0, []string{}
	for hash, counted := range hashes {
		switch {
		case counted.uploads == 1 && counted.downloads == 1:
			hits++
		case counted.uploads != 0 || counted.downloads != 0:
			problems = append(problems, fmt.Sprintf("%s uploaded %d and served %d times", hash, counted.uploads, counted.downloads))
		}
	}
	if isDropped {
		problems = append(problems, remoteCacheRequestsDroppedText)
	}
	if hits != packages || len(problems) > 0 {
		sort.Strings(problems)
		return fmt.Errorf(remoteCacheHitsErrorFormat, hits, packages, strings.Join(problems, "; "))
	}
	return nil
}

// artifactHashOf is the hash an artifact request names, by either tool's path.
func artifactHashOf(path string) (string, bool) {
	for _, prefix := range []string{turboArtifactsPath + "/", nxArtifactsPath + "/"} {
		hash, isArtifact := strings.CutPrefix(path, prefix)
		if isArtifact && remoteCacheHash.MatchString(hash) {
			return hash, true
		}
	}
	return "", false
}

// remoteCacheEvidence is the cache's record of one repetition: every request
// with its times in seconds after the window opened.
type remoteCacheEvidence struct {
	Requests []remoteCacheRequest `json:"requests"`
	Dropped  string               `json:"dropped,omitempty"`
}

func writeRemoteCacheEvidence(cache *remoteCacheServer, origin float64, path string) error {
	evidence := remoteCacheEvidence{Requests: []remoteCacheRequest{}}
	for _, request := range cache.recorded() {
		request.Start, request.End = request.Start-origin, request.End-origin
		evidence.Requests = append(evidence.Requests, request)
	}
	if cache.isDropped() {
		evidence.Dropped = remoteCacheRequestsDroppedText
	}
	return writeJSON(path, evidence)
}
