package requester

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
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

var (
	ErrTooManyRedirects = errors.New("too many redirects")
	ErrRequestTimeout   = errors.New("request timeout exceeded while awaiting headers")
)

const maxRedirects = 10 // TODO: configure for Requester in options

// NewRequester creates configured [Requester]
func NewRequester(opts Options) *Requester {
	client := *opts.Client

	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	return &Requester{
		retries:     opts.Retries,
		delay:       opts.Delay,
		backoffBase: opts.BackoffBase,
		timeout:     opts.Timeout,
		userAgent:   opts.UserAgent,
		client:      &client,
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
func (r *Requester) Do(ctx context.Context, request Request, lastResult *Result) Result {
	for {
		if ctx.Err() != nil {
			return Result{Err: wrapWithURLError(ctx.Err(), request.httpReq)}
		}

		if lastResult != nil {
			r.waitDelay(ctx, r.backoffAfter(*lastResult))
		}

		result := r.try(ctx, &request, lastResult)

		if result.Response != nil && request.shouldSwitchMethod(result.Response) {
			result.CleanupIgnoreError()
			request.switchMethod()

			continue
		}

		if r.RetriesLeft(result) > 0 && isRetriableResponse(result.Response, result.Err) {
			result.CleanupIgnoreError()
			lastResult = &result

			continue
		}

		return result
	}
}

// RetriesLeft computes amount of retries left based on [Result] attempt
func (r *Requester) RetriesLeft(result Result) int {
	return r.retries - result.attempt
}

func (r *Requester) try(ctx context.Context, request *Request, lastResult *Result) Result {
	attempt := 0
	if lastResult != nil {
		attempt = lastResult.attempt + 1
	}

	redirects := 0

	for {
		delay := r.scheduleRequest()
		r.waitDelay(ctx, delay)

		attemptCtx, cancel := contextWithOptionalTimeout(ctx, r.timeout)

		httpReq := request.httpReq.WithContext(attemptCtx)

		resp, err := r.client.Do(httpReq)

		wrapBody(resp, cancel)

		if ctx.Err() == nil && attemptCtx.Err() != nil {
			return Result{
				Response: resp,
				Err:      fmt.Errorf("%w (%w)", err, ErrRequestTimeout),
				attempt:  attempt,
			}
		}

		if isRedirect(resp) {
			if redirects == maxRedirects {
				return Result{Err: wrapWithURLError(ErrTooManyRedirects, httpReq)}
			}

			if applyRedirect(request, resp) {
				redirects++

				resp.Body.Close() // nolint: errcheck

				continue
			}
		}

		return Result{
			Response: resp,
			Err:      err,
			attempt:  attempt,
		}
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
	404: {},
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
	Response *http.Response
	Err      error
	attempt  int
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

func applyRedirect(request *Request, resp *http.Response) bool {
	loc, err := resp.Location()
	if err != nil {
		return false
	}

	newHTTPReq, err := http.NewRequest(request.httpReq.Method, loc.String(), nil)
	if err != nil {
		return false
	}

	request.httpReq = newHTTPReq

	return true
}

func isRedirect(resp *http.Response) bool {
	return resp != nil && resp.StatusCode >= 300 && resp.StatusCode <= 399
}

// wrapWithURLError wraps error in [url.Error] same as [http.Client] does
func wrapWithURLError(err error, req *http.Request) *url.Error {
	return &url.Error{
		Op:  urlErrorOp(req.Method),
		URL: req.URL.String(),
		Err: err,
	}
}

// urlErrorOp formats http method.
// taken from [http] package
func urlErrorOp(method string) string {
	if method == "" {
		return "Get"
	}

	lowerMethod := strings.ToLower(method)

	return method[:1] + lowerMethod[1:]
}
