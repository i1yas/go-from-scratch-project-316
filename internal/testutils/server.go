package testutils

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestServerRoute contains route config for test server
type TestServerRoute struct {
	Status            int
	Body              []byte
	ContentType       string
	ContentLength     int64
	OmitContentLength bool
	Fn                func(w http.ResponseWriter, r *http.Request)
}

type call struct {
	method string
	uri    string
	host   string
	time   time.Time
}

// TestServer is test server that uses [httptest.Server] under the hood and collects metrics
type TestServer struct {
	Client     *http.Client
	calls      []call
	mu         *sync.Mutex
	requestsWG sync.WaitGroup

	secureServer *httptest.Server
	plainServer  *httptest.Server
}

// SetupTestServer creates and sets up [TestServer]
func SetupTestServer(
	t *testing.T,
	host string,
	internalRoutesMapper map[string]TestServerRoute,
	externalRoutesMapper map[string]TestServerRoute,
) *TestServer {
	t.Helper()

	server := &TestServer{
		mu: &sync.Mutex{},
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.requestsWG.Add(1)
		defer server.requestsWG.Done()

		reqT := time.Now()

		server.mu.Lock()
		server.calls = append(server.calls, call{
			method: r.Method,
			uri:    r.Host + r.RequestURI,
			host:   r.Host,
			time:   reqT,
		})
		server.mu.Unlock()

		if r.Host != host {
			handleTestRequest(externalRoutesMapper, w, r)
			return
		}

		handleTestRequest(internalRoutesMapper, w, r)
	})

	plainServer := httptest.NewServer(handler)
	server.plainServer = plainServer

	secureServer := httptest.NewTLSServer(handler)
	server.secureServer = secureServer

	t.Cleanup(func() {
		server.Close(t, time.Second*5)
	})

	var d net.Dialer

	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			target := plainServer.Listener.Addr().String()
			if _, port, _ := net.SplitHostPort(addr); port == "443" { // nolint: errcheck
				target = secureServer.Listener.Addr().String()
			}

			return d.DialContext(ctx, network, target)
		},
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives: true,
	}

	client := &http.Client{Transport: tr}

	server.Client = client

	return server
}

// TotalCallsCount returns total calls count to server
func (ts *TestServer) TotalCallsCount() int {
	defer ts.mu.Unlock()

	ts.mu.Lock()

	return len(ts.calls)
}

// CallsCountToURI returns calls count to specified uri (combine all routes)
func (ts *TestServer) CallsCountToURI(uri string) int {
	defer ts.mu.Unlock()

	ts.mu.Lock()

	count := 0

	for _, c := range ts.calls {
		if matchCallByURI(c, uri) {
			count++
		}
	}

	return count
}

// CallsCountToRoute returns calls count to specified route (method + uri)
func (ts *TestServer) CallsCountToRoute(method, uri string) int {
	defer ts.mu.Unlock()

	ts.mu.Lock()

	count := 0

	for _, c := range ts.calls {
		if c.method == method && matchCallByURI(c, uri) {
			count++
		}
	}

	return count
}

// MinDelayBetweenRequests calculates min delay between requests
func (ts *TestServer) MinDelayBetweenRequests(t *testing.T) time.Duration {
	defer ts.mu.Unlock()

	ts.mu.Lock()

	if len(ts.calls) < 2 {
		t.Fatalf("need 2 or more calls to calculate min delay, got %d", len(ts.calls))
	}

	minDelay := time.Duration(math.MaxInt64)

	var lastT *time.Time

	for i := 0; i < len(ts.calls); i++ {
		call := ts.calls[i]

		if lastT != nil {
			delay := call.time.Sub(*lastT)
			if delay < minDelay {
				minDelay = delay
			}
		}

		lastT = &call.time
	}

	return minDelay
}

// DelaysBetweenRequests calculates delays between requests
func (ts *TestServer) DelaysBetweenRequests() []time.Duration {
	defer ts.mu.Unlock()

	ts.mu.Lock()

	if len(ts.calls) <= 1 {
		return nil
	}

	delays := []time.Duration{}
	lastT := ts.calls[0].time

	for i := 1; i < len(ts.calls); i++ {
		call := ts.calls[i]

		delay := call.time.Sub(lastT)
		delays = append(delays, delay)

		lastT = call.time
	}

	return delays
}

// WaitPendingRequests waits request handlers that started before call and are still running
func (ts *TestServer) WaitPendingRequests() {
	ts.requestsWG.Wait()
}

// Close shuts down the test server and blocks until all outstanding requests completed or timeout exceeded.
func (ts *TestServer) Close(t *testing.T, timeoutPerServer time.Duration) {
	closeServerWithTimeout(t, ts.secureServer, timeoutPerServer, "secure server")
	closeServerWithTimeout(t, ts.plainServer, timeoutPerServer, "plain server")
}

func handleTestRequest(
	mapper map[string]TestServerRoute,
	w http.ResponseWriter,
	r *http.Request,
) {
	respConf, ok := mapper[r.RequestURI]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	if respConf.Fn != nil {
		respConf.Fn(w, r)
		return
	}

	if respConf.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(respConf.ContentLength, 10))
	}

	if respConf.ContentType != "" {
		w.Header().Set("Content-Type", respConf.ContentType)
	}

	w.WriteHeader(respConf.Status)

	_, err := w.Write(respConf.Body)
	if err != nil {
		log.Printf("failed to write: %v\n", err)
	}

	if respConf.OmitContentLength {
		flusher, ok := w.(http.Flusher)
		if !ok {
			log.Printf("given response writer does not support flusher\n")
			return
		}

		flusher.Flush()
	}
}

// HijackAndCloseHandler is a handler that hijacks response and closes connection.
// This handler triggers [io.EOF] error on [http.Client]
func HijackAndCloseHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		err := HijackAndClose(w)
		if err != nil {
			log.Printf("wailed to hijack and close: %v\n", err)
		}
	}
}

// FlushAndClose flushes data written to body and closes connection
func FlushAndClose(w http.ResponseWriter) error {
	f, ok := w.(http.Flusher)
	if !ok {
		return errors.New("given ResponseWriter does not support Flusher")
	}

	f.Flush()

	err := HijackAndClose(w)
	if err != nil {
		return err
	}

	return nil
}

// HijackAndClose hijacks response and closes connection
func HijackAndClose(w http.ResponseWriter) error {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return errors.New("hijacking not supported")
	}

	conn, _, err := hj.Hijack()
	if err != nil {
		return err
	}

	return conn.Close()
}

func matchCallByURI(c call, uri string) bool {
	head, ok := strings.CutSuffix(c.uri, uri)

	return ok && !strings.Contains(head, "/")
}

func closeServerWithTimeout(t *testing.T, srv *httptest.Server, timeout time.Duration, message string) {
	t.Helper()

	done := make(chan struct{})

	cleanupCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	go func() {
		srv.Close()
		close(done)
	}()

	select {
	case <-done:
		return
	case <-cleanupCtx.Done():
		t.Fatal("waited for server close too long", message)
	}
}
