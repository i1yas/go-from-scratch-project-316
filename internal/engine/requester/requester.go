package requester

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sync"
	"syscall"
	"time"
)

// Requester performs requests with retries and delays, can switch method on error
// Uses given [http.Client]
type Requester struct {
	retries     int
	delay       time.Duration
	backoffBase time.Duration
	timeout     time.Duration
	userAgent   string
	client      *http.Client
	clock       func() time.Time

	nextPlannedRequest *time.Time
	mu                 *sync.Mutex
}

// Options contains options for [Requester]
type Options struct {
	Retries     int
	Delay       time.Duration
	UserAgent   string
	Timeout     time.Duration
	BackoffBase time.Duration
	MaxBackoff  time.Duration
	Client      *http.Client
	Clock       func() time.Time
}

// NewRequester creates configured [Requester]
func NewRequester(opts Options) *Requester {
	return &Requester{
		retries:     opts.Retries,
		delay:       opts.Delay,
		backoffBase: opts.BackoffBase,
		timeout:     opts.Timeout,
		userAgent:   opts.UserAgent,
		client:      opts.Client,
		clock:       opts.Clock,

		mu: &sync.Mutex{},
	}
}

// PrepareRequest create configured [Request]
func (r *Requester) PrepareRequest(
	method, altMethod string,
	u *url.URL,
) (Request, error) {
	httpReq, err := http.NewRequest(method, u.String(), nil)
	if err != nil {
		return Request{}, err
	}

	if r.userAgent != "" {
		httpReq.Header.Set("User-Agent", r.userAgent)
	}

	return Request{
		method:    method,
		altMethod: altMethod,
		httpReq:   httpReq,
	}, nil
}

// Do sends given [Request]
func (r *Requester) Do(ctx context.Context, request Request) Result {
	var lastResult *Result
	for {
		if ctx.Err() != nil {
			return Result{Err: ctx.Err()}
		}

		result := r.try(ctx, &request, lastResult)
		if result.needRetry {
			result.CleanupIgnoreError()
			lastResult = &result

			r.waitDelay(ctx, r.backoffAfter(result))

			continue
		}

		return result
	}
}

func (r *Requester) try(ctx context.Context, request *Request, lastResult *Result) Result {
	attempt := 0
	if lastResult != nil {
		attempt = lastResult.attempt + 1
	}

	delay := r.scheduleRequest()
	r.waitDelay(ctx, delay)

	attemptCtx, cancel := contextWithOptionalTimeout(ctx, r.timeout)

	httpReq := request.httpReq.WithContext(attemptCtx)

	resp, err := r.client.Do(httpReq)

	wrapBody(resp, cancel)

	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return Result{
			Response: resp,
			Err:      err,
			attempt:  attempt,
		}
	}

	if resp != nil && request.shouldSwitchMethod(resp) {
		request.switchMethod()

		return Result{
			Response:    resp,
			needRetry:   true,
			skipBackoff: true,
			attempt:     attempt,
		}
	}

	retriesLeft := r.retries - attempt

	if retriesLeft > 0 && isRetriableResponse(resp, err) {
		return Result{
			Response:  resp,
			needRetry: true,
			attempt:   attempt,
		}
	}

	return Result{
		Response: resp,
		Err:      err,
		attempt:  attempt,
	}
}

func (r *Requester) scheduleRequest() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()

	t := r.clock()

	if r.nextPlannedRequest == nil {
		r.nextPlannedRequest = &t
		return time.Duration(0)
	}

	tillNextRequest := r.clock().Sub(*r.nextPlannedRequest)
	delay := r.delay - tillNextRequest

	if delay <= 0 {
		r.nextPlannedRequest = &t
		return time.Duration(0)
	}

	t = t.Add(delay)
	r.nextPlannedRequest = &t

	return delay
}

func (r *Requester) waitDelay(ctx context.Context, delay time.Duration) {
	if delay <= 0 {
		return
	}

	select {
	case <-time.After(delay):
		return
	case <-ctx.Done():
		return
	}
}

func (r *Requester) backoffAfter(result Result) time.Duration {
	if result.skipBackoff {
		return 0
	}

	return r.backoff(result.attempt + 1)
}

func (r *Requester) backoff(attempt int) time.Duration {
	if attempt == 0 {
		return 0
	}

	base := r.backoffBase
	if r.delay > 0 {
		base = r.delay
	}

	k := math.Pow(2, float64(attempt-1))

	return base * time.Duration(k)
}

// Request contains prepared request
type Request struct {
	method    string
	altMethod string
	httpReq   *http.Request
}

var switchMethodOnStatusMapper = map[int]struct{}{
	400: {},
	401: {},
	403: {},
	405: {},
	501: {},
}

func (req Request) shouldSwitchMethod(resp *http.Response) bool {
	if req.altMethod == "" {
		return false
	}

	if req.httpReq.Method == req.method && resp != nil {
		_, ok := switchMethodOnStatusMapper[resp.StatusCode]
		return ok
	}

	return false
}

func (req Request) switchMethod() {
	req.httpReq.Method = req.altMethod
}

// Result contains result of request attempt
type Result struct {
	Response    *http.Response
	Err         error
	needRetry   bool
	skipBackoff bool
	attempt     int
}

// Cleanup releases resources
func (res Result) Cleanup() error {
	if res.Response == nil || res.Response.Body == nil {
		return nil
	}

	return res.Response.Body.Close()
}

// CleanupIgnoreError calls [Result.Cleanup] and ignores error
func (res Result) CleanupIgnoreError() {
	res.Cleanup() // nolint: errcheck // ignoring error in this variant
}

func isRetriableResponse(resp *http.Response, reqErr error) bool {
	if isRetriableError(reqErr) {
		return true
	}

	return reqErr == nil && isRetriableStatus(resp.StatusCode)
}

func isRetriableStatus(statusCode int) bool {
	return statusCode == 429 || statusCode >= 500
}

func isRetriableError(err error) bool {
	// NOTE: timeout errors: dial timeout, tls handshake timeout, etc
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	return errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.ErrUnexpectedEOF)
}

func contextWithOptionalTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout > 0 {
		return context.WithTimeout(ctx, timeout)
	}

	return ctx, func() {}
}
