package requester

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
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

	lastRequestTime map[string]time.Time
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

		lastRequestTime: map[string]time.Time{},
		mu:              &sync.Mutex{},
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
		r.waitRequestDelay(ctx, request)

		r.recordRequestTime(request)

		resp, err := r.client.Do(request.httpReq)
		if errors.Is(err, context.Canceled) {
			return nil, err
		}

		if resp != nil && request.shouldSwitchMethod(resp) {
			request.switchMethod()
			continue
		}

		if retiresLeft > 0 && (err != nil || isRetriableStatus(resp.StatusCode)) {
			retiresLeft--
			continue
		}

		return resp, err
	}
}

func (r *Requester) waitRequestDelay(ctx context.Context, req Request) {
	r.mu.Lock()
	defer r.mu.Unlock()

	lastRequestTime, ok := r.lastRequestTime[req.httpReq.Host]

	if !ok {
		return
	}

	sinceLastReq := r.clock().Sub(lastRequestTime)
	delay := r.delay - sinceLastReq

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

func (r *Requester) recordRequestTime(req Request) {
	t := r.clock()

	r.mu.Lock()
	r.lastRequestTime[req.httpReq.Host] = t
	r.mu.Unlock()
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

func isRetriableStatus(statusCode int) bool {
	return statusCode == 429 || statusCode >= 500
}
