package engine

import (
	"net/url"
	"time"

	"code/internal/htmlparser"
)

type pageResult struct {
	url          *url.URL
	links        []link
	seo          PageSEO
	status       string
	statusCode   int
	err          error
	depth        int
	discoveredAt time.Time
}

func (p *pageResult) key() string {
	return p.url.String()
}

type link struct {
	url   *url.URL
	typ   htmlparser.LinkType
	depth int
}
