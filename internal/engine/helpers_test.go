package engine

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tu "code/internal/testutils"
)

type analyzeRunResult struct {
	report Report
	err    error
}

func requireReportMatches(t *testing.T, want, got Report) {
	t.Helper()

	require.Equal(t, want.RootURL, got.RootURL, "root url")
	require.Equal(t, want.Depth, got.Depth, "report depth")
	require.NotZero(t, got.GeneratedAt, "report generation time is set")

	requirePagesMatch(t, want.Pages, got.Pages)
}

func requirePagesMatch(t *testing.T, want, got []PageReport) {
	t.Helper()

	requirePagesAmountIsEqual(t, want, got)

	slices.SortFunc(got, comparePageReports)
	slices.SortFunc(want, comparePageReports)

	for i := range want {
		wantPage := want[i]
		gotPage := got[i]

		assert.Equal(t, wantPage.URL, gotPage.URL, "url")
		assert.Equal(t, wantPage.Depth, gotPage.Depth, "depth")
		assertErrorMessageContains(t, gotPage.Error, wantPage.Error)
		assert.Equal(t, wantPage.HTTPStatus, gotPage.HTTPStatus, "http status")
		assert.Equal(t, wantPage.Status, gotPage.Status, "status")
		assert.Equal(t, wantPage.SEO, gotPage.SEO, "seo")

		requireAssetsMatch(t, wantPage.Assets, gotPage.Assets)
		requireBrokenLinksMatch(t, wantPage.BrokenLinks, gotPage.BrokenLinks)

		require.NotZero(t, gotPage.DiscoveredAt, "discovered time is set")
	}
}

func requirePagesAmountIsEqual(t *testing.T, want, got []PageReport) {
	t.Helper()

	if len(want) != len(got) {
		var message strings.Builder

		fmt.Fprintf(&message, "expected %d pages, got %d\n", len(want), len(got))
		fmt.Fprintf(&message, "expected pages:\n")

		for _, p := range want {
			fmt.Fprintf(&message, "- %s\n", p.URL.String())
		}

		fmt.Fprintf(&message, "got pages:\n")

		for _, p := range got {
			fmt.Fprintf(&message, "- %s\n", p.URL.String())
		}

		t.Fatal(message.String())
	}
}

func requireAssetsMatch(t *testing.T, want, got map[string]*Asset) {
	t.Helper()

	require.Equal(t, len(want), len(got), "amount of assets")

	for key, wantAsset := range want {
		gotAsset, ok := got[key]
		require.Truef(t, ok, "asset '%s' not found", wantAsset.URL.String())

		assert.Equal(t, wantAsset.Type, gotAsset.Type, "asset type")
		assert.Equal(t, wantAsset.StatusCode, gotAsset.StatusCode, "status")
		assert.Equal(t, wantAsset.SizeBytes, gotAsset.SizeBytes, "size bytes")
		assertErrorMessageContains(t, gotAsset.Error, wantAsset.Error)
		require.Equal(t, wantAsset.URL.String(), gotAsset.URL.String(), "url")
	}
}

func requireBrokenLinksMatch(t *testing.T, want, got map[string]*BrokenLink) {
	t.Helper()

	require.Equal(t, len(want), len(got), "amount of broken links")

	for key, wantLink := range want {
		gotLink, ok := got[key]
		require.Truef(t, ok, "broken link '%s' not found", key)

		assert.Equal(t, wantLink.StatusCode, gotLink.StatusCode)
		assertErrorMessageContains(t, gotLink.Error, wantLink.Error)
		require.Equal(t, wantLink.URL, gotLink.URL)
	}
}

func assertErrorMessageContains(t *testing.T, errMessage, contains string) {
	if contains != "" {
		assert.NotEmpty(t, errMessage, "error message is empty")
		assert.Contains(t, errMessage, contains)
	} else {
		assert.Empty(t, errMessage, "error message is not empty")
	}
}

func comparePageReports(a, b PageReport) int {
	return strings.Compare(a.URL.String(), b.URL.String())
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()

	path := filepath.Join("testdata", "fixture", name)

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	return data
}

func generatePageWithLinks(links []string) []byte {
	var sb strings.Builder

	sb.WriteString("<body>")

	for _, link := range links {
		fmt.Fprintf(&sb, `<a href="%s">link</a>`, link)
	}

	sb.WriteString("</body>")

	return []byte(sb.String())
}

func generatePageWithLinksAmount(linkCount int) []byte {
	links := make([]string, linkCount)

	for i := range linkCount {
		n := i + 1
		links[i] = fmt.Sprintf(`/link-%d`, n)
	}

	return generatePageWithLinks(links)
}

func testURL(t *testing.T, rawURL string) *url.URL {
	t.Helper()

	u, err := url.Parse(rawURL)
	require.NoError(t, err)

	return u
}

func errorTextFromStatusCode(statusCode int) string {
	if statusCode == 0 {
		return ""
	}

	return strings.ToLower(http.StatusText(statusCode))
}

func waitWithTimeout[T any](t *testing.T, ch <-chan T, timeout time.Duration, message string) T {
	var zero T

	select {
	case v := <-ch:
		return v
	case <-time.After(timeout):
		t.Fatal(message)
		return zero
	}
}

func triggerUnexpectedEOF(w http.ResponseWriter) {
	_, err := w.Write(make([]byte, 50))
	if err != nil {
		log.Printf("failed to write: %v\n", err)
		w.WriteHeader(500)

		return
	}

	err = tu.FlushAndClose(w)
	if err != nil {
		log.Printf("flush and close: %v\n", err)
		w.WriteHeader(500)

		return
	}
}

// newBlocker returns receive-only channel with unblock function that closes channel
// unblock function can be called multiple times
func newBlocker() (<-chan struct{}, func()) {
	block := make(chan struct{})

	var once sync.Once

	unblock := func() {
		once.Do(func() {
			close(block)
		})
	}

	return block, unblock
}
