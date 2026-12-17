package formatter

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"code/internal/engine"
)

func TestFormat_Report(t *testing.T) {
	cases := []struct {
		name  string
		input engine.Report
		want  []byte
	}{
		{
			name: "basic case",
			input: engine.Report{
				RootURL:     testURL(t, "http://test.com"),
				Depth:       10,
				GeneratedAt: testTime(t),
				Pages: []engine.PageReport{
					{
						URL:        testURL(t, "http://test.com"),
						Depth:      0,
						HTTPStatus: 200,
						Status:     "ok",
						SEO: engine.PageSEO{
							HasTitle:       true,
							Title:          "Test title",
							HasDescription: true,
							Description:    "Test description",
							HasH1:          true,
						},
						Assets: map[string]*engine.Asset{
							"http://test.com/static/style.css": {
								URL:        testURL(t, "http://test.com/static/style.css"),
								Type:       "style",
								SizeBytes:  456,
								StatusCode: 200,
							},
							"http://test.com/static/script.js": {
								URL:        testURL(t, "http://test.com/static/script.js"),
								Type:       "script",
								SizeBytes:  123,
								StatusCode: 200,
							},
						},
						BrokenLinks:  map[string]*engine.BrokenLink{},
						DiscoveredAt: testTime(t),
					},
					{
						URL:          testURL(t, "http://test.com/empty"),
						Depth:        1,
						HTTPStatus:   200,
						Status:       "ok",
						SEO:          engine.PageSEO{},
						Assets:       map[string]*engine.Asset{},
						BrokenLinks:  map[string]*engine.BrokenLink{},
						DiscoveredAt: testTime(t),
					},
				},
			},
			want: loadFixture(t, "basic-case-report.json"),
		},
		{
			name: "page with broken links",
			input: engine.Report{
				RootURL:     testURL(t, "http://test.com"),
				Depth:       10,
				GeneratedAt: testTime(t),
				Pages: []engine.PageReport{
					{
						URL:        testURL(t, "http://test.com"),
						Depth:      0,
						HTTPStatus: 200,
						Status:     "ok",
						Assets:     map[string]*engine.Asset{},
						BrokenLinks: map[string]*engine.BrokenLink{
							"http://test.com/static/style.css": {
								URL:        testURL(t, "http://test.com/static/style.css"),
								StatusCode: 404,
							},
							"http://test.com/static/script.js": {
								URL:        testURL(t, "http://test.com/static/script.js"),
								StatusCode: 0,
								Error:      "some error details",
							},
						},
						DiscoveredAt: testTime(t),
					},
				},
			},
			want: loadFixture(t, "page-with-broken-links-report.json"),
		},
		{
			name: "page error",
			input: engine.Report{
				RootURL:     testURL(t, "http://test.com"),
				Depth:       10,
				GeneratedAt: testTime(t),
				Pages: []engine.PageReport{
					{
						URL:          testURL(t, "http://test.com"),
						Depth:        0,
						Status:       "error",
						Assets:       map[string]*engine.Asset{},
						BrokenLinks:  map[string]*engine.BrokenLink{},
						Error:        "some error details",
						DiscoveredAt: testTime(t),
					},
				},
			},
			want: loadFixture(t, "page-error-report.json"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Format(tc.input, false)
			require.NoError(t, err)

			require.JSONEq(t, string(tc.want), string(got))
		})
	}
}

func TestFormat_PagesOrder(t *testing.T) {
	inputPages := []engine.PageReport{}

	pagesCount := 11

	for i := range pagesCount {
		d := (i + 1) / 2
		inputPages = append(inputPages, engine.PageReport{
			Depth:      d,
			URL:        testURL(t, fmt.Sprintf("http://test.com/%d", 100-i)),
			HTTPStatus: 200,
			Status:     "ok",
		})
	}

	rand.Shuffle(pagesCount, func(i, j int) {
		inputPages[i], inputPages[j] = inputPages[j], inputPages[i]
	})

	inputReport := engine.Report{
		RootURL: testURL(t, "http://test.com/100"),
		Depth:   20,
		Pages:   inputPages,
	}

	gotRaw, err := Format(inputReport, false)
	require.NoError(t, err)

	var got Report

	err = json.Unmarshal(gotRaw, &got)

	require.NoError(t, err)

	require.Equal(t, pagesCount, len(got.Pages))

	wantOrder := []struct {
		depth int
		id    int
	}{
		{depth: 0, id: 100},
		{depth: 1, id: 98},
		{depth: 1, id: 99},
		{depth: 2, id: 96},
		{depth: 2, id: 97},
		{depth: 3, id: 94},
		{depth: 3, id: 95},
		{depth: 4, id: 92},
		{depth: 4, id: 93},
		{depth: 5, id: 90},
		{depth: 5, id: 91},
	}

	for i, wantItem := range wantOrder {
		url := fmt.Sprintf("http://test.com/%d", wantItem.id)

		require.Equal(t, url, got.Pages[i].URL)
		require.Equal(t, wantItem.depth, got.Pages[i].Depth)
	}
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()

	fixturePath := filepath.Join("testdata", "fixture", name)

	data, err := os.ReadFile(fixturePath)
	require.NoError(t, err)

	return data
}

func testURL(t *testing.T, rawURL string) *url.URL {
	t.Helper()

	u, err := url.Parse(rawURL)
	require.NoError(t, err)

	return u
}

func testTime(t *testing.T) time.Time {
	t.Helper()

	tt, err := time.Parse(time.RFC3339, "2024-06-01T12:34:56Z")
	require.NoError(t, err)

	return tt
}
