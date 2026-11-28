package engine

import (
	"net/url"
	"time"

	"code/internal/htmlparser"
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
	parent       *pageResult
}

func (*pageResult) isResult() {}

func (p *pageResult) hasError() bool {
	return p.err != nil || p.statusCode >= 400
}

func (p *pageResult) key() string {
	return p.url.String()
}

type assetResult struct {
	url        *url.URL
	typ        AssetType
	statusCode int
	sizeBytes  int64
	err        error
	parent     *pageResult
}

func (*assetResult) isResult() {}

func (a *assetResult) key() string {
	return a.url.String()
}

type omitedResult struct{}

func (*omitedResult) isResult() {}

func (or *omitedResult) key() string {
	return ""
}

type linkType string

const (
	pageLink  linkType = "page"
	assetLink linkType = "asset"
)

type link struct {
	url    *url.URL
	typ    linkType
	source *htmlparser.LinkType
	depth  int
	parent *pageResult
}

func linkSourceToLinkType(source htmlparser.LinkType) linkType {
	switch source {
	case htmlparser.LinkTypeAnchor:
		return pageLink
	default:
		return assetLink
	}
}
