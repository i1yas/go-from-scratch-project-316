package requester

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// Requester performs requests with retries and delays, can switch method on error
// Uses given [http.Client]
type Requester struct {
	retries   int
	userAgent string
	client    *http.Client
}

// Options contains options for [Requester]
type Options struct {
	// TODO: add delay, user-agent
	Retries   int
	UserAgent string
	Client    *http.Client
}

// NewRequester creates configured [Requester]
func NewRequester(opts Options) *Requester {
	return &Requester{
		retries:   opts.Retries,
		userAgent: opts.UserAgent,
		client:    opts.Client,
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
func (r *Requester) Do(request Request) (*http.Response, error) {
	retiresLeft := r.retries

	for {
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

// Request contains prepared request
type Request struct {
	method    string
	altMethod string
	httpReq   *http.Request
}

func (req Request) shouldSwitchMethod(resp *http.Response) bool {
	if req.altMethod == "" {
		return false
	}

	return req.httpReq.Method == req.method && resp != nil && resp.StatusCode == 405
}

func (req Request) switchMethod() {
	req.httpReq.Method = req.altMethod
}

func isRetriableStatus(statusCode int) bool {
	return statusCode == 429 || statusCode >= 500
}
