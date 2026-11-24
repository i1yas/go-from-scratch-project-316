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

type link struct {
	url    *url.URL
	typ    htmlparser.LinkType
	depth  int
	parent *pageResult
}
