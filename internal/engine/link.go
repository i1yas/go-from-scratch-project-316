package engine

import (
	"net/url"

	"code/internal/htmlparser"
)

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
