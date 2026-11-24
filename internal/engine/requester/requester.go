package requester

import (
	"context"
	"net/http"
	"net/url"
)

// Requester performs requests with retries and delays, can switch method on error
// Uses given [http.Client]
type Requester struct {
	client *http.Client
}

// Options contains options for [Requester]
type Options struct {
	// TODO: add retires, delay, user-agent
	Client *http.Client
}

// NewRequester creates configured [Requester]
func NewRequester(opts Options) *Requester {
	return &Requester{
		client: opts.Client,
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

	return Request{
		method:    method,
		altMethod: altMethod,
		httpReq:   httpReq,
	}, nil
}

// Do sends given [Request]
func (r *Requester) Do(request Request) (*http.Response, error) {
	return r.client.Do(request.httpReq)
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
