package engine

import (
	"net/http"
	"net/url"
	"time"
)

type result interface {
	isResult()
	key() string
}

type pageResult struct {
	url          *url.URL
	links        []link
	seo          PageSEO
	status       string
	statusCode   int
	err          error
	depth        int
	assets       map[string]*assetResult
	brokenLinks  map[string]*BrokenLink
	discoveredAt time.Time

	parent    *pageResult
	checkResp *http.Response
}

func (*pageResult) isResult() {}

func (p *pageResult) hasError() bool {
	return p.err != nil || p.statusCode >= 400
}

func (p *pageResult) errorMessage() string {
	if p.statusCode >= 400 {
		return p.status
	}

	if p.err != nil {
		return p.err.Error()
	}

	return ""
}

func (p *pageResult) key() string {
	return p.url.String()
}

type assetResult struct {
	url        *url.URL
	typ        AssetType
	statusCode int
	status     string
	sizeBytes  int64
	err        error
	parent     *pageResult
}

func (*assetResult) isResult() {}

func (a *assetResult) errorMessage() string {
	if a.statusCode >= 400 {
		return a.status
	}

	if a.err != nil {
		return a.err.Error()
	}

	return ""
}

func (a *assetResult) key() string {
	return a.url.String()
}

type omittedResult struct{}

func (*omittedResult) isResult() {}

func (or *omittedResult) key() string {
	return ""
}

type unexpectedErrorResult struct {
	err error
}

func (*unexpectedErrorResult) isResult() {}

func (*unexpectedErrorResult) key() string {
	return ""
}
