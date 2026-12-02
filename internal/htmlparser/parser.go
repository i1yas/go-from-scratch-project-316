package htmlparser

import (
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// LinkSource represents link source: anchor, image, style, script or other
type LinkSource string

const (
	// LinkSourceAnchor represents link from <a> tag
	LinkSourceAnchor LinkSource = "anchor"
	// LinkSourceImage represents link from <img> tag
	LinkSourceImage LinkSource = "image"
	// LinkSourceStyle represents link from <link rel="stylesheet" ...> tag
	LinkSourceStyle LinkSource = "style"
	// LinkSourceScript represents link from <script> tag
	LinkSourceScript LinkSource = "script"
	// LinkSourceOther groups all other links
	LinkSourceOther LinkSource = "other"
)

// Link represents link in html document
type Link struct {
	Source LinkSource
	URL    *url.URL
}

// ExtractLinks extracts links from html document
func ExtractLinks(doc *goquery.Document, docURL *url.URL) []Link {
	var links []Link

	doc.Each(func(i int, s *goquery.Selection) {
		node := s.Nodes[i]
		links = append(links, extractLinksFromNode(node, docURL)...)
	})

	return links
}

func extractLinksFromNode(node *html.Node, docURL *url.URL) []Link {
	var links []Link

	link, ok := extractLinkFromNode(node, docURL)
	if ok {
		links = append(links, link)
	}

	for c := node.FirstChild; c != nil; c = c.NextSibling {
		links = append(links, extractLinksFromNode(c, docURL)...)
	}

	return links
}

func extractLinkFromNode(node *html.Node, docURL *url.URL) (Link, bool) {
	rawLink, typ, ok := extractRawLinkFromNode(node)
	if !ok {
		return Link{}, false
	}

	u, ok := parseURL(rawLink, docURL)
	if !ok {
		return Link{}, false
	}

	return Link{
		Source: typ,
		URL:    u,
	}, true
}

func parseURL(rawLink string, docURL *url.URL) (*url.URL, bool) {
	parsedURL, err := url.Parse(rawLink)
	if err != nil {
		return nil, false
	}

	if strings.HasPrefix(rawLink, "//") {
		parsedURL.Scheme = docURL.Scheme
	}

	if parsedURL.Host == "" && parsedURL.Path == "" {
		return nil, false
	}

	if parsedURL.Scheme == "" && parsedURL.Host == "" {
		path, ok := joinPath(docURL.Path, parsedURL.Path)
		if !ok {
			return nil, false
		}

		parsedURL.Scheme = docURL.Scheme
		parsedURL.Host = docURL.Host
		parsedURL.Path = path
	}

	return parsedURL, true
}

func joinPath(docPath, linkPath string) (string, bool) {
	if strings.HasPrefix(linkPath, "/") {
		return linkPath, true
	}

	if !strings.HasPrefix(linkPath, ".") {
		linkPath = "../" + linkPath
	}

	path, err := url.JoinPath(docPath, linkPath)
	if err != nil {
		return "", false
	}

	return path, true
}

func extractRawLinkFromNode(node *html.Node) (string, LinkSource, bool) {
	switch node.Data {
	case "a":
		href, ok := attr(node, "href")
		if !ok {
			return "", LinkSourceOther, false
		}

		return href, LinkSourceAnchor, true
	case "link":
		href, ok := cssHrefFromLinkTag(node)
		if !ok {
			return "", LinkSourceOther, false
		}

		return href, LinkSourceStyle, true
	case "script":
		src, ok := attr(node, "src")
		if !ok {
			return "", LinkSourceOther, false
		}

		return src, LinkSourceScript, true
	case "img":
		src, ok := attr(node, "src")
		if !ok {
			return "", LinkSourceOther, false
		}

		return src, LinkSourceImage, true
		// TODO: video, audio, source, etc
	}

	return "", LinkSourceOther, false
}

func cssHrefFromLinkTag(node *html.Node) (string, bool) {
	href, ok := attr(node, "href")
	if !ok {
		return "", false
	}

	rel, ok := attr(node, "rel")
	if !ok || rel != "stylesheet" {
		return "", false
	}

	return href, true
}

func attr(node *html.Node, key string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val, true
		}
	}

	return "", false
}
