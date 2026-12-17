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
	url         *url.URL
	originalURL *url.URL
	typ         linkType
	source      *htmlparser.LinkSource
	depth       int
	parent      *pageResult
}

func linkSourceToLinkType(source htmlparser.LinkSource) linkType {
	switch source {
	case htmlparser.LinkSourceAnchor:
		return pageLink
	default:
		return assetLink
	}
}
