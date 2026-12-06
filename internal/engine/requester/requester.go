package requester

import (
	"context"
	"errors"
	"io"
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
	retries   int
	delay     time.Duration
	userAgent string
	client    *http.Client
	clock     func() time.Time

	nextRequestTime *time.Time
	mu              *sync.Mutex
}

// Options contains options for [Requester]
type Options struct {
	Retries   int
	Delay     time.Duration
	UserAgent string
	Timeout   time.Duration
	Client    *http.Client
	Clock     func() time.Time
}

// NewRequester creates configured [Requester]
func NewRequester(opts Options) *Requester {
	client := opts.Client
	client.Timeout = opts.Timeout

	return &Requester{
		retries:   opts.Retries,
		delay:     opts.Delay,
		userAgent: opts.UserAgent,
		client:    client,
		clock:     opts.Clock,

		mu: &sync.Mutex{},
	}
}

// PrepareRequest create configured [Request]
func (r *Requester) PrepareRequest(
	ctx context.Context,
	method, altMethod string,
	u *url.URL,
) (Request, error) {
	httpReq, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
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
func (r *Requester) Do(ctx context.Context, request Request) (*http.Response, error) {
	retiresLeft := r.retries

	for {
		delay := r.scheduleRequest()
		r.waitRequestDelay(ctx, delay)

		resp, err := r.client.Do(request.httpReq)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}

		if resp != nil && request.shouldSwitchMethod(resp) {
			request.switchMethod()
			continue
		}

		if retiresLeft > 0 && isRetriableResponse(resp, err) {
			retiresLeft--
			continue
		}

		return resp, err
	}
}

func (r *Requester) scheduleRequest() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()

	t := r.clock()

	if r.nextRequestTime == nil {
		r.nextRequestTime = &t
		return time.Duration(0)
	}

	tillNextRequest := r.clock().Sub(*r.nextRequestTime)
	delay := r.delay - tillNextRequest

	if delay <= 0 {
		r.nextRequestTime = &t
		return time.Duration(0)
	}

	t = t.Add(delay)
	r.nextRequestTime = &t

	return delay
}

func (r *Requester) waitRequestDelay(ctx context.Context, delay time.Duration) {
	select {
	case <-time.After(delay):
		return
	case <-ctx.Done():
		return
	}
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
