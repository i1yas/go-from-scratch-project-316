package htmlparser

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/require"
)

func TestExtractLinks_PageWithLinks(t *testing.T) {
	pageContent := loadFixture(t, "page-with-links.html")
	pageContentReader := bytes.NewReader(pageContent)

	doc, err := goquery.NewDocumentFromReader(pageContentReader)
	require.NoError(t, err)

	gotLinks := ExtractLinks(doc, docURL(t))

	wantLinks := []Link{
		{
			Source: LinkSourceStyle,
			URL:    testURL(t, "http://test.com/alt-style.css"),
		},
		{
			Source: LinkSourceStyle,
			URL:    testURL(t, "http://test.com/style.css"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/link"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/nested/page?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/nested/relative-with-dot"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/nested/relative-with-dot?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/nested/relative-no-dot"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/nested/relative-no-dot?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/relative-5-dir-up"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/relative-5-dir-up?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/item-1"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/item-2"),
		},
		{
			Source: LinkSourceImage,
			URL:    testURL(t, "http://test.com/image"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://test.com/banner"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "https://example.com/page?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://example.com/page?param=value"),
		},
		{
			Source: LinkSourceScript,
			URL:    testURL(t, "http://test.com/script.js"),
		},
	}

	requireLinksMatch(t, wantLinks, gotLinks)
}

func TestExtractLinks_PageWithBase(t *testing.T) {
	pageContent := loadFixture(t, "page-with-base.html")
	pageContentReader := bytes.NewReader(pageContent)

	doc, err := goquery.NewDocumentFromReader(pageContentReader)
	require.NoError(t, err)

	gotLinks := ExtractLinks(doc, docURL(t))

	wantLinks := []Link{
		{
			Source: LinkSourceStyle,
			URL:    testURL(t, "http://other.test/alt-style.css"),
		},
		{
			Source: LinkSourceStyle,
			URL:    testURL(t, "http://other.test/style.css"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/link"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/base?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/relative-with-dot"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/relative-with-dot?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/relative-no-dot"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/relative-no-dot?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/relative-5-dir-up"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/relative-5-dir-up?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/item-1"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/item-2"),
		},
		{
			Source: LinkSourceImage,
			URL:    testURL(t, "http://other.test/image"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://other.test/banner"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "https://example.com/page?param=value"),
		},
		{
			Source: LinkSourceAnchor,
			URL:    testURL(t, "http://example.com/page?param=value"),
		},
		{
			Source: LinkSourceScript,
			URL:    testURL(t, "http://other.test/script.js"),
		},
	}

	requireLinksMatch(t, wantLinks, gotLinks)
}

func TestExtractLinks_PageWithoutLinks(t *testing.T) {
	pageContent := loadFixture(t, "page-without-links.html")
	pageContentReader := bytes.NewReader(pageContent)

	doc, err := goquery.NewDocumentFromReader(pageContentReader)
	require.NoError(t, err)

	gotLinks := ExtractLinks(doc, docURL(t))

	require.Equal(t, 0, len(gotLinks))
}

func TestExtractLinks_InvalidHTML(t *testing.T) {
	pageContent := loadFixture(t, "not-html.txt")
	pageContentReader := bytes.NewReader(pageContent)

	doc, err := goquery.NewDocumentFromReader(pageContentReader)
	require.NoError(t, err)

	gotLinks := ExtractLinks(doc, docURL(t))

	require.Equal(t, 0, len(gotLinks))
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()

	path := filepath.Join("testdata", "fixture", name)

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	return data
}

func docURL(t *testing.T) *url.URL {
	t.Helper()

	u, err := url.Parse("http://test.com/nested/page")
	require.NoError(t, err)

	return u
}

func testURL(t *testing.T, rawURL string) *url.URL {
	t.Helper()

	u, err := url.Parse(rawURL)
	require.NoError(t, err)

	return u
}

func requireLinksMatch(t *testing.T, wantLinks, gotLinks []Link) {
	require.Equal(t, len(wantLinks), len(gotLinks), "links amount")

	for _, wantLink := range wantLinks {
		ok := slices.ContainsFunc(gotLinks, func(l Link) bool {
			return l.URL.String() == wantLink.URL.String() && l.Source == wantLink.Source
		})

		if !ok {
			t.Errorf("link not found: '%s' (%s)", wantLink.URL.String(), wantLink.Source)
		}
	}

	if t.Failed() {
		t.Logf("got links:\n%s", printLinks(gotLinks))
	}
}

func printLinks(links []Link) string {
	var sb strings.Builder

	for _, l := range links {
		fmt.Fprintf(&sb, "- '%s' (%s)\n", l.URL.String(), l.Source)
	}

	return sb.String()
}
