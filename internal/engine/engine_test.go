package engine

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tu "code/internal/testutils"
)

func TestEngineAnalyze_WellFormedPage(t *testing.T) {
	pageContent := loadFixture(t, "well-formed-page.html")
	host := "test.com"

	rootURL := testURL(t, "http://"+host)

	server := tu.SetupTestServer(t, host,
		map[string]tu.TestServerRoute{
			"/":        {Status: 200, Body: pageContent, ContentType: "text/html"},
			"/working": {Status: 200},
			"/broken":  {Status: 500},
		},
		map[string]tu.TestServerRoute{
			"/home": {Status: 200, Body: pageContent, ContentType: "text/html"},
		},
	)

	want := Report{
		RootURL: rootURL,
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        rootURL,
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				SEO: PageSEO{
					HasTitle:       true,
					HasDescription: true,
					HasH1:          true,
					Title:          "Test <title>",
					Description:    `test <meta name="description">`,
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken": {
						URL:        testURL(t, "http://test.com/broken"),
						Error:      "internal server error",
						StatusCode: 500,
					},
					"https://example.com/page?param1=x&param2=y": {
						URL:        testURL(t, "https://example.com/page?param1=x&param2=y"),
						Error:      "not found",
						StatusCode: 404,
					},
				},
			},
		},
	}

	e, err := New(Options{
		URL:        rootURL.String(),
		Depth:      1,
		UserAgent:  "test",
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/working"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/working"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/broken"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/broken"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "example.com/home"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "example.com/home"))
}

func TestEngineAnalyze_RootURLNormalized(t *testing.T) {
	inputRootURL := "http://TEST.com/page//#section"
	wantRootURL := "http://test.com/page"

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200},
	}, nil)

	e, err := New(Options{
		URL:        inputRootURL,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	require.Equal(t, wantRootURL, got.RootURL.String())
	require.Equal(t, 1, len(got.Pages))
	require.Equal(t, wantRootURL, got.Pages[0].URL.String())
}

func TestEngineAnalyze_CustomUserAgent(t *testing.T) {
	wantUserAgent := "custom-user-agent"

	userAgent := make(chan string, 10)
	analyzeEnded := make(chan error)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
			userAgent <- r.UserAgent()

			w.WriteHeader(http.StatusOK)
		}},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		HTTPClient: server.Client,
		UserAgent:  wantUserAgent,
	})
	require.NoError(t, err)

	go func() {
		_, err := e.Analyze(t.Context())

		analyzeEnded <- err
	}()

	gotUserAgent := waitWithTimeout(t, userAgent, time.Second*5, "waited request too long")
	require.Equal(t, wantUserAgent, gotUserAgent)

	err = waitWithTimeout(t, analyzeEnded, time.Second*5, "waited analyze end too long")
	require.NoError(t, err)
}

func TestEngineAnalyze_RssFeed(t *testing.T) {
	rssPageContent := loadFixture(t, "rss-feed.xml")

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200, Body: generatePageWithLinks([]string{"/rss"}), ContentType: "text/html"},
		"/rss": {Fn: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/rss+xml")
			w.WriteHeader(http.StatusOK)

			_, err := w.Write(rssPageContent)
			assert.NoError(t, err)
		}},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      1,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
			},
			{
				URL:        testURL(t, "http://test.com/rss"),
				Depth:      1,
				Status:     "ok",
				HTTPStatus: 200,
				SEO: PageSEO{
					HasTitle: true,
					Title:    "Test RSS-feed",
				},
			},
		},
	}

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_BadSEO(t *testing.T) {
	pageContent := loadFixture(t, "bad-seo.html")

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200, Body: pageContent},
	}, nil)

	rootURL := testURL(t, "http://test.com")

	e, err := New(Options{
		URL:        rootURL.String(),
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	want := Report{
		RootURL: rootURL,
		Depth:   0,
		Pages: []PageReport{
			{
				URL:        rootURL,
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				SEO: PageSEO{
					HasTitle:       false,
					HasDescription: false,
					HasH1:          false,
					Title:          "",
					Description:    "",
				},
			},
		},
	}

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	requireReportMatches(t, want, got)
}

func TestEngine_CustomClock(t *testing.T) {
	pageContent := loadFixture(t, "page-without-links.html")

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200, Body: pageContent},
	}, nil)

	wantTime := time.Now().Add(time.Minute * 111)

	e, err := New(Options{
		URL:        "http://test.com",
		HTTPClient: server.Client,
		Clock: func() time.Time {
			return wantTime
		},
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	require.Equal(t, wantTime, got.GeneratedAt)
	require.Equal(t, 1, len(got.Pages))
	require.Equal(t, wantTime, got.Pages[0].DiscoveredAt)
}

func TestEningeAnalyze_RootURLFailed(t *testing.T) {
	server := tu.SetupTestServer(t, "test.com",
		map[string]tu.TestServerRoute{
			"/": {Status: 500},
		},
		nil,
	)

	rootURL := testURL(t, "http://test.com")

	e, err := New(Options{
		URL:        rootURL.String(),
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	want := Report{
		RootURL: rootURL,
		Depth:   0,
		Pages: []PageReport{
			{
				URL:        rootURL,
				Depth:      0,
				HTTPStatus: 500,
				Status:     "internal server error",
			},
		},
	}

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_SwitchFromHeadToGet(t *testing.T) {
	cases := []struct {
		name       string
		headStatus int
		noSwitch   bool
	}{
		{
			name:       "switch on 400",
			headStatus: 400,
		},
		{
			name:       "switch on 401",
			headStatus: 401,
		},
		{
			name:       "switch on 403",
			headStatus: 403,
		},
		{
			name:       "switch on 405",
			headStatus: 405,
		},
		{
			name:       "switch on 501",
			headStatus: 501,
		},
		{
			name:       "no switch on 402",
			headStatus: 402,
			noSwitch:   true,
		},
		{
			name:       "no switch on 500",
			headStatus: 500,
			noSwitch:   true,
		},
		{
			name:       "no switch on 503",
			headStatus: 503,
			noSwitch:   true,
		},
		{
			name:       "no switch on 504",
			headStatus: 504,
			noSwitch:   true,
		},
	}

	nestedPageContent := loadFixture(t, "page-without-links.html")

	wantReportOnSwitch := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://external.com/image.png": {
						Type:       AssetTypeImage,
						URL:        testURL(t, "http://external.com/image.png"),
						StatusCode: 200,
						SizeBytes:  121,
					},
				},
			},
		},
	}

	handlerWithHeadStatus := func(headStatus int, body []byte, contentType string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "HEAD" {
				w.WriteHeader(headStatus)
				return
			}

			w.Header().Set("Content-Type", contentType)
			_, err := w.Write(body)
			require.NoError(t, err)
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rootPageContent := []byte(`
			<body>
				<a href="http://external.com/nested">Nested</a>
				<img src="http://external.com/image.png">
			</body>
			`)

			server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
				"/": {Status: 200, Body: rootPageContent, ContentType: "text/html"},
			}, map[string]tu.TestServerRoute{
				"/nested":    {Fn: handlerWithHeadStatus(tc.headStatus, nestedPageContent, "text/html")},
				"/image.png": {Fn: handlerWithHeadStatus(tc.headStatus, make([]byte, 121), "image/png")},
			})

			e, err := New(Options{
				URL:        "http://test.com",
				Depth:      1,
				HTTPClient: server.Client,
			})
			require.NoError(t, err)

			got, err := e.Analyze(t.Context())
			require.NoError(t, err)

			if tc.noSwitch {
				wantReportNoSwitch := Report{
					RootURL: testURL(t, "http://test.com"),
					Depth:   1,
					Pages: []PageReport{
						{
							URL:        testURL(t, "http://test.com"),
							Depth:      0,
							HTTPStatus: 200,
							Status:     "ok",
							Assets: map[string]*Asset{
								"http://external.com/image.png": {
									Type:       AssetTypeImage,
									URL:        testURL(t, "http://external.com/image.png"),
									Error:      errorTextFromStatusCode(tc.headStatus),
									StatusCode: tc.headStatus,
								},
							},
							BrokenLinks: map[string]*BrokenLink{
								"http://external.com/nested": {
									URL:        testURL(t, "http://external.com/nested"),
									Error:      errorTextFromStatusCode(tc.headStatus),
									StatusCode: tc.headStatus,
								},
								"http://external.com/image.png": {
									URL:        testURL(t, "http://external.com/image.png"),
									Error:      errorTextFromStatusCode(tc.headStatus),
									StatusCode: tc.headStatus,
								},
							},
						},
					},
				}

				requireReportMatches(t, wantReportNoSwitch, got)

				return
			}

			requireReportMatches(t, wantReportOnSwitch, got)

			server.Close(t, time.Second*3)

			assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/"))
			assert.Equal(t, 1, server.CallsCountToRoute("GET", "/"))

			assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "external.com/nested"))
			assert.Equal(t, 1, server.CallsCountToRoute("GET", "external.com/nested"))

			assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "external.com/image.png"))
			assert.Equal(t, 1, server.CallsCountToRoute("GET", "external.com/image.png"))
		})
	}
}

func TestEngineAnalyze_SameLinkAsPageAndAsset(t *testing.T) {
	rootPageContent := []byte(`
	<html>
	<body>
		<a href="/link">Link</a>
		<img src="/link">
		
		<a href="/broken">Broken</a>
		<img src="/broken">
	</body>
	</html>
	`)

	nestedPageContent := []byte(`
	<html>
	<head>
		<title>Empty page</title>
	</head>
	</html>
	`)

	nestedPageSize := len(nestedPageContent)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200, Body: rootPageContent, ContentType: "text/html"},
		"/link": {Fn: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")

			if r.Method == "HEAD" {
				// NOTE: force switch to GET when checking asset
				w.WriteHeader(200)
				return
			}

			_, err := w.Write(nestedPageContent)
			assert.NoError(t, err)
		}},
		"/broken": {Status: 500},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      1,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/link": {
						URL:        testURL(t, "http://test.com/link"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  int64(nestedPageSize),
					},
					"http://test.com/broken": {
						URL:        testURL(t, "http://test.com/broken"),
						Type:       AssetTypeImage,
						StatusCode: 500,
						Error:      "internal server error",
					},
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken": {
						URL:        testURL(t, "http://test.com/broken"),
						StatusCode: 500,
						Error:      "internal server error",
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/link"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
				SEO: PageSEO{
					HasTitle: true,
					Title:    "Empty page",
				},
			},
		},
	}

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/link"))
	assert.Equal(t, 2, server.CallsCountToRoute("GET", "/link"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/broken"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/broken"))
}

func TestEngineAnalyze_PagesFetchedOnce(t *testing.T) {
	pageContent := loadFixture(t, "well-formed-page.html")
	host := "test.com"

	rootURL := testURL(t, "http://"+host)

	server := tu.SetupTestServer(t, host,
		map[string]tu.TestServerRoute{
			"/":        {Status: 200, Body: pageContent},
			"/working": {Status: 200, Body: pageContent},
			"/broken":  {Status: 500},
		},
		nil,
	)

	e, err := New(Options{
		URL:        rootURL.String(),
		Depth:      5,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	rootPageReport := PageReport{
		URL:        testURL(t, "http://test.com"),
		Depth:      0,
		HTTPStatus: 200,
		Status:     "ok",
		SEO: PageSEO{
			HasTitle:       true,
			HasDescription: true,
			HasH1:          true,
			Title:          "Test <title>",
			Description:    `test <meta name="description">`,
		},
		BrokenLinks: map[string]*BrokenLink{
			"http://test.com/broken": {
				URL:        testURL(t, "http://test.com/broken"),
				Error:      "internal server error",
				StatusCode: 500,
			},
			"https://example.com/home": {
				URL:        testURL(t, "https://example.com/home"),
				Error:      "not found",
				StatusCode: 404,
			},
			"https://example.com/page?param1=x&param2=y": {
				URL:        testURL(t, "https://example.com/page?param1=x&param2=y"),
				Error:      "not found",
				StatusCode: 404,
			},
		},
	}

	nestedPageReport := rootPageReport
	nestedPageReport.URL = testURL(t, "http://test.com/working")
	nestedPageReport.Depth = 1

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   5,
		Pages: []PageReport{
			rootPageReport,
			nestedPageReport,
		},
	}

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/working"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/working"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/broken"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/broken"))
}

func TestEngineAnalyze_RestrictDepth(t *testing.T) {
	pageContent := loadFixture(t, "well-formed-page.html")
	host := "test.com"

	rootURL := testURL(t, "http://"+host)

	server := tu.SetupTestServer(t, host,
		map[string]tu.TestServerRoute{
			"/":        {Status: 200, Body: pageContent},
			"/working": {Status: 200},
			"/broken":  {Status: 500},
		},
		nil,
	)

	e, err := New(Options{
		URL:        rootURL.String(),
		Depth:      0,
		UserAgent:  "test",
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	require.Equal(t, 1, len(got.Pages), "page count")
}

func TestEngineAnalyze_LimitDepth(t *testing.T) {
	rootPageContent := []byte(`
	<html>
	<body>
		<a href="/nested">Nested</a>
		<a href="/broken">Broken</a>
		
		<img src="/logo.png">
		<img src="/photo.jpg">
		
		<script src="/common.js"></script>
	</body>
	</html>
	`)

	nestedPageContent := []byte(`
	<html>
	<body>
		<a href="/another-page">Another page</a>	
		<a href="/broken">Broken</a>

		<img src="/logo.png">

		<script src="/common.js"></script>
	</body>
	</html>
	`)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/":             {Status: 200, Body: rootPageContent, ContentType: "text/html"},
		"/nested":       {Status: 200, Body: nestedPageContent, ContentType: "text/html"},
		"/another-page": {Status: 200, ContentType: "text/html"},
		"/logo.png":     {Status: 200, Body: make([]byte, 121)},
		"/photo.jpg":    {Status: 200, Body: make([]byte, 456)},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      1,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/logo.png": {
						URL:        testURL(t, "http://test.com/logo.png"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  121,
					},
					"http://test.com/photo.jpg": {
						URL:        testURL(t, "http://test.com/photo.jpg"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  456,
					},
					"http://test.com/common.js": {
						URL:        testURL(t, "http://test.com/common.js"),
						Type:       AssetTypeScript,
						Error:      "not found",
						StatusCode: 404,
					},
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken": {
						URL:        testURL(t, "http://test.com/broken"),
						Error:      "not found",
						StatusCode: 404,
					},
					"http://test.com/common.js": {
						URL:        testURL(t, "http://test.com/common.js"),
						Error:      "not found",
						StatusCode: 404,
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/nested"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
			},
		},
	}

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_RecordPageMinDepth(t *testing.T) {
	rootPageContent := generatePageWithLinks([]string{"/a", "/b", "/c"})
	aPageContent := generatePageWithLinks([]string{"/c", "/d"})

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/":  {Status: 200, Body: rootPageContent, ContentType: "text/html"},
		"/a": {Status: 200, Body: aPageContent, ContentType: "text/html"},
		"/b": {Status: 200, ContentType: "text/html"},
		"/c": {Status: 200, ContentType: "text/html"},
		"/d": {Status: 200, ContentType: "text/html"},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      5,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   5,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
			},
			{
				URL:        testURL(t, "http://test.com/a"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
			},
			{
				URL:        testURL(t, "http://test.com/b"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
			},
			{
				URL:        testURL(t, "http://test.com/c"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
			},
			{
				URL:        testURL(t, "http://test.com/d"),
				Depth:      2,
				HTTPStatus: 200,
				Status:     "ok",
			},
		},
	}

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_Delay(t *testing.T) {
	linkCount := 10
	pageContent := generatePageWithLinksAmount(linkCount)

	host := "test.com"

	rootURL := testURL(t, "http://"+host)

	var (
		analyzeDurationWithoutDelay time.Duration
		analyzeDurationWithDelay    time.Duration
	)

	t.Run("no delay", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		server := tu.SetupTestServer(t, host,
			map[string]tu.TestServerRoute{
				"/": {Status: 200, Body: pageContent},
			},
			nil,
		)

		e, err := New(Options{
			URL:         rootURL.String(),
			Depth:       100,
			Concurrency: 8,
			HTTPClient:  server.Client,
		})
		require.NoError(t, err)

		analyzeStart := time.Now()
		_, err = e.Analyze(ctx)
		analyzeDurationWithoutDelay = time.Since(analyzeStart)

		require.NoError(t, err)

		server.Close(t, time.Second*3)
	})

	t.Run("with delay", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		delay := time.Millisecond * 30
		slack := time.Millisecond * 5

		server := tu.SetupTestServer(t, host,
			map[string]tu.TestServerRoute{
				"/": {Status: 200, Body: pageContent},
			},
			nil,
		)

		e, err := New(Options{
			URL:         rootURL.String(),
			Depth:       100,
			Delay:       delay,
			Concurrency: 8,
			HTTPClient:  server.Client,
		})
		require.NoError(t, err)

		analyzeStart := time.Now()
		_, err = e.Analyze(ctx)
		analyzeDurationWithDelay = time.Since(analyzeStart)

		require.NoError(t, err)

		cancel()

		server.Close(t, time.Second*3)

		require.GreaterOrEqual(t, server.MinDelayBetweenRequests(t), delay-slack)
	})

	t.Run("analyze takes more time with delay", func(t *testing.T) {
		require.Less(t, analyzeDurationWithoutDelay, analyzeDurationWithDelay)
	})

	t.Run("stop delay after cancel", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second*20)
		defer cancel()

		rootPageContent := generatePageWithLinks([]string{"/nested"})

		rootPageVisited := make(chan struct{})
		analyzeEnded := make(chan error)

		server := tu.SetupTestServer(t, host,
			map[string]tu.TestServerRoute{
				"/": {Fn: func(w http.ResponseWriter, _ *http.Request) {
					_, err := w.Write(rootPageContent)
					assert.NoError(t, err)

					close(rootPageVisited)
				}},
			},
			nil,
		)

		e, err := New(Options{
			URL:         rootURL.String(),
			Depth:       100,
			Delay:       time.Hour,
			Concurrency: 8,
			HTTPClient:  server.Client,
		})
		require.NoError(t, err)

		go func() {
			_, err = e.Analyze(ctx)
			analyzeEnded <- err
		}()

		waitWithTimeout(t, rootPageVisited, time.Second*5, "waited page visit too long")

		cancelStart := time.Now()

		cancel()

		err = waitWithTimeout(t, analyzeEnded, time.Second*5, "waited analyze end too long")
		require.ErrorIs(t, err, context.Canceled)

		delayAfterCancel := time.Since(cancelStart)
		require.Less(t, delayAfterCancel, time.Second*5)

		server.Close(t, time.Second*3)

		require.Equal(t, 1, server.TotalCallsCount())
	})

	t.Run("delay on different hosts", func(t *testing.T) {
		rootPageContent := generatePageWithLinks([]string{
			"http://external-1.com",
			"http://external-2.com",
			"http://external-3.com",
			"http://external-4.com",
		})

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Status: 200, Body: rootPageContent, ContentType: "text/html"},
		}, nil)

		delay := time.Millisecond * 30
		slack := time.Millisecond * 5

		e, err := New(Options{
			URL:         "http://test.com",
			Depth:       1,
			Delay:       delay,
			Concurrency: 8,
			HTTPClient:  server.Client,
		})
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
		defer cancel()

		_, err = e.Analyze(ctx)
		require.NoError(t, err)

		server.Close(t, time.Second*3)

		require.GreaterOrEqual(t, server.MinDelayBetweenRequests(t), delay-slack)
	})
}

func TestEngineAnalyze_Timeout(t *testing.T) {
	t.Run("on root page", func(t *testing.T) {
		blockReq, unblock := newBlocker()
		defer unblock()

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, _ *http.Request) {
				<-blockReq
				w.WriteHeader(200)
			}},
		}, nil)

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      0,
			Timeout:    time.Microsecond,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
		defer cancel()

		got, err := e.Analyze(ctx)
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   0,
			Pages: []PageReport{
				{
					URL:    testURL(t, "http://test.com"),
					Depth:  0,
					Error:  context.DeadlineExceeded.Error(),
					Status: "error",
				},
			},
		}

		requireReportMatches(t, want, got)
	})

	t.Run("on nested page", func(t *testing.T) {
		blockReq, unblock := newBlocker()
		defer unblock()

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Status: 200, Body: generatePageWithLinks([]string{"/nested"})},
			"/nested": {Fn: func(w http.ResponseWriter, _ *http.Request) {
				<-blockReq
				w.WriteHeader(200)
			}},
		}, nil)

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      1,
			Timeout:    time.Millisecond * 50,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
		defer cancel()

		got, err := e.Analyze(ctx)
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   1,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
					BrokenLinks: map[string]*BrokenLink{
						"http://test.com/nested": {
							URL:   testURL(t, "http://test.com/nested"),
							Error: context.DeadlineExceeded.Error(),
						},
					},
				},
			},
		}

		requireReportMatches(t, want, got)
	})

	t.Run("enough time", func(t *testing.T) {
		const mb = 1024 * 1024

		pageContent := generatePageWithLinks([]string{"/nested"})

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/":       {Status: 200, Body: pageContent, ContentType: "text/html"},
			"/nested": {Status: 200, Body: make([]byte, mb), ContentType: "text/html"},
		}, nil)

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      5,
			Timeout:    time.Second * 5,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
		defer cancel()

		got, err := e.Analyze(ctx)
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   5,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
				},
				{
					URL:        testURL(t, "http://test.com/nested"),
					Depth:      1,
					HTTPStatus: 200,
					Status:     "ok",
				},
			},
		}

		requireReportMatches(t, want, got)
	})

	t.Run("timeout with retries on root page", func(t *testing.T) {
		blockReq, unblock := newBlocker()
		defer unblock()

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(_ http.ResponseWriter, _ *http.Request) {
				<-blockReq
			}},
		}, nil)

		retries := 3

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      0,
			Retries:    retries,
			Timeout:    time.Millisecond * 30,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   0,
			Pages: []PageReport{
				{
					URL:    testURL(t, "http://test.com"),
					Depth:  0,
					Status: "error",
					Error:  context.DeadlineExceeded.Error(),
				},
			},
		}

		requireReportMatches(t, want, got)

		unblock()

		server.Close(t, time.Second*3)

		require.Equal(t, 1+retries, server.CallsCountToRoute("GET", "/"))
	})

	t.Run("timeout with retries on nested page", func(t *testing.T) {
		blockReq, unblock := newBlocker()
		defer unblock()

		rootPageContent := generatePageWithLinks([]string{"/link-1", "/link-2"})
		nestedPageContent := generatePageWithLinks([]string{"/deep-link"})

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/":       {Status: 200, Body: rootPageContent, ContentType: "text/html"},
			"/link-1": {Status: 200, Body: nestedPageContent, ContentType: "text/html"},
			"/link-2": {Fn: func(_ http.ResponseWriter, _ *http.Request) {
				<-blockReq
			}},
			"/deep-link": {Status: 200, ContentType: "text/html"},
		}, nil)

		retries := 2

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      5,
			Retries:    retries,
			Timeout:    time.Millisecond * 100,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		unblock()

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   5,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
					BrokenLinks: map[string]*BrokenLink{
						"http://test.com/link-2": {
							URL:   testURL(t, "http://test.com/link-2"),
							Error: context.DeadlineExceeded.Error(),
						},
					},
				},
				{
					URL:        testURL(t, "http://test.com/link-1"),
					Depth:      1,
					HTTPStatus: 200,
					Status:     "ok",
				},
				{
					URL:        testURL(t, "http://test.com/deep-link"),
					Depth:      2,
					HTTPStatus: 200,
					Status:     "ok",
				},
			},
		}

		requireReportMatches(t, want, got)

		server.Close(t, time.Second*3)

		require.Equal(t, 1+retries, server.CallsCountToRoute("GET", "/link-2"))
	})
}

func TestEngineAnalyze_RetriesOnRootURL(t *testing.T) {
	cases := []struct {
		name         string
		serverFails  int
		retries      int
		wantCalls    int
		wantStatus   int
		wantError    string
		onServerFail func(w http.ResponseWriter, r *http.Request)
	}{
		{
			name:        "enough retries, success",
			serverFails: 2,
			retries:     3,
			wantCalls:   3,
			wantStatus:  200,
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(500)
			},
		},
		{
			name:        "just enough retries, success",
			serverFails: 3,
			retries:     3,
			wantCalls:   4,
			wantStatus:  200,
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(500)
			},
		},
		{
			name:        "not enough retries, record status",
			serverFails: 4,
			retries:     3,
			wantCalls:   4,
			wantStatus:  500,
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(500)
			},
		},
		{
			name:        "not enough retries, record error",
			serverFails: 4,
			retries:     3,
			wantCalls:   4,
			wantError:   io.ErrUnexpectedEOF.Error(),
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				triggerUnexpectedEOF(w)
			},
		},
		{
			name:         "no retries, record error",
			serverFails:  4,
			retries:      3,
			wantCalls:    1,
			wantError:    io.EOF.Error(),
			onServerFail: tu.HijackAndCloseHandler(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			serverFailsLeft := tc.serverFails

			server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
				"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
					if serverFailsLeft > 0 {
						serverFailsLeft--

						tc.onServerFail(w, r)

						return
					}

					w.WriteHeader(200)
				}},
			}, nil)

			e, err := New(Options{
				URL:        "http://test.com",
				HTTPClient: server.Client,
				Retries:    tc.retries,
			})
			require.NoError(t, err)

			got, err := e.Analyze(t.Context())
			require.NoError(t, err)

			server.Close(t, time.Second*3)

			require.Equal(t, 1, len(got.Pages), "pages amount")

			gotPage := got.Pages[0]
			require.Equal(t, tc.wantStatus, gotPage.HTTPStatus, "status")
			require.Contains(t, gotPage.Error, tc.wantError)
			require.Equal(t, tc.wantCalls, server.TotalCallsCount())
		})
	}
}

func TestEngineAnalyze_RetriesOnNestedURL(t *testing.T) {
	cases := []struct {
		name            string
		serverFails     int
		retries         int
		wantNestedCalls int
		wantPages       int
		wantBrokenLinks int
		wantStatus      int
		wantError       string
		onServerFail    func(w http.ResponseWriter, r *http.Request)
	}{
		{
			name:            "enough retries, no broken links",
			serverFails:     2,
			retries:         3,
			wantNestedCalls: 3,
			wantPages:       2,
			wantBrokenLinks: 0,
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(500)
			},
		},
		{
			name:            "just enough retries, no broken links",
			serverFails:     3,
			retries:         3,
			wantNestedCalls: 4,
			wantPages:       2,
			wantBrokenLinks: 0,
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(500)
			},
		},
		{
			name:            "not enough retries, record status 500",
			serverFails:     4,
			retries:         3,
			wantNestedCalls: 4,
			wantBrokenLinks: 1,
			wantPages:       1,
			wantStatus:      500,
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(500)
			},
		},
		{
			name:            "not enough retries, record status 429",
			serverFails:     4,
			retries:         3,
			wantNestedCalls: 4,
			wantBrokenLinks: 1,
			wantPages:       1,
			wantStatus:      429,
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(429)
			},
		},
		{
			name:            "not enough retries, record error",
			serverFails:     4,
			retries:         3,
			wantNestedCalls: 4,
			wantPages:       1,
			wantBrokenLinks: 1,
			wantError:       io.ErrUnexpectedEOF.Error(),
			onServerFail: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				triggerUnexpectedEOF(w)
			},
		},
		{
			name:            "no retries, record error",
			serverFails:     4,
			retries:         3,
			wantNestedCalls: 1,
			wantPages:       1,
			wantBrokenLinks: 1,
			wantError:       io.EOF.Error(),
			onServerFail:    tu.HijackAndCloseHandler(),
		},
	}

	pageContent := loadFixture(t, "page-with-one-link.html")

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			serverFailsLeft := tc.serverFails

			server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
				"/": {Status: 200, Body: pageContent, ContentType: "text/html"},
				"/link": {Fn: func(w http.ResponseWriter, r *http.Request) {
					if serverFailsLeft > 0 {
						serverFailsLeft--

						tc.onServerFail(w, r)

						return
					}

					w.Header().Set("Content-Type", "text/html")

					w.WriteHeader(200)
				}},
			}, nil)

			e, err := New(Options{
				URL:        "http://test.com",
				HTTPClient: server.Client,
				Depth:      1,
				Retries:    tc.retries,
			})
			require.NoError(t, err)

			got, err := e.Analyze(t.Context())
			require.NoError(t, err)

			require.Equal(t, tc.wantPages, len(got.Pages), "pages amount")

			gotPage, ok := got.findPageByRawURL("http://test.com")
			require.True(t, ok, "page found")

			require.Equal(t, tc.wantBrokenLinks, len(gotPage.BrokenLinks), "amount of broken links")

			if tc.wantBrokenLinks > 0 {
				gotBrokenLink, ok := gotPage.BrokenLinks["http://test.com/link"]
				require.True(t, ok)

				require.Equal(t, tc.wantStatus, gotBrokenLink.StatusCode, "status")
				require.Contains(t, gotBrokenLink.Error, tc.wantError)
			}

			server.Close(t, time.Second*3)

			require.Equal(t, tc.wantNestedCalls, server.CallsCountToURI("/link"))
		})
	}
}

func TestEngineAnalyze_RetriesBackoff(t *testing.T) {
	t.Run("without delay", func(t *testing.T) {
		t.Parallel()

		backoffBase := time.Millisecond * 30
		slack := time.Millisecond * 5

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Status: 429},
		}, nil)

		e, err := New(Options{
			URL:         "http://test.com",
			Retries:     3,
			BackoffBase: backoffBase,
			HTTPClient:  server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		require.Equal(t, 1, len(got.Pages))
		require.Equal(t, 429, got.Pages[0].HTTPStatus)

		server.Close(t, time.Second*3)

		gotDelays := server.DelaysBetweenRequests()
		require.Equal(t, 3, len(gotDelays))

		require.GreaterOrEqual(t, gotDelays[0], backoffBase-slack)
		require.GreaterOrEqual(t, gotDelays[1], 2*backoffBase-slack)
		require.GreaterOrEqual(t, gotDelays[2], 4*backoffBase-slack)
	})

	t.Run("without delay after read body error", func(t *testing.T) {
		t.Parallel()

		backoffBase := time.Millisecond * 30
		slack := time.Millisecond * 5

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				triggerUnexpectedEOF(w)
			}},
		}, nil)

		e, err := New(Options{
			URL:         "http://test.com",
			Retries:     3,
			BackoffBase: backoffBase,
			HTTPClient:  server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		require.Equal(t, 1, len(got.Pages))
		require.Equal(t, "error", got.Pages[0].Status)
		require.Contains(t, got.Pages[0].Error, io.ErrUnexpectedEOF.Error())

		server.Close(t, time.Second*3)

		gotDelays := server.DelaysBetweenRequests()
		require.Equal(t, 3, len(gotDelays))

		require.GreaterOrEqual(t, gotDelays[0], backoffBase-slack)
		require.GreaterOrEqual(t, gotDelays[1], 2*backoffBase-slack)
		require.GreaterOrEqual(t, gotDelays[2], 4*backoffBase-slack)
	})

	t.Run("delay overrides backoff base", func(t *testing.T) {
		t.Parallel()

		delay := time.Millisecond * 30
		backoffBase := time.Millisecond * 10
		slack := time.Millisecond * 5

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Status: 429},
		}, nil)

		e, err := New(Options{
			URL:         "http://test.com",
			Retries:     3,
			Delay:       delay,
			BackoffBase: backoffBase,
			HTTPClient:  server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		require.Equal(t, 1, len(got.Pages))
		require.Equal(t, 429, got.Pages[0].HTTPStatus)

		server.Close(t, time.Second*3)

		gotDelays := server.DelaysBetweenRequests()
		require.Equal(t, 3, len(gotDelays))

		require.GreaterOrEqual(t, gotDelays[0], delay-slack)
		require.GreaterOrEqual(t, gotDelays[1], 2*delay-slack)
		require.GreaterOrEqual(t, gotDelays[2], 4*delay-slack)
	})
}

func TestEngineAnalyze_RetryAfterUnexpectedEOF(t *testing.T) {
	failingHandler := func(failsCount int32, body []byte, contentType string) http.HandlerFunc {
		fails := int32(0)

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "HEAD" {
				w.WriteHeader(200)
				return
			}

			w.Header().Set("Content-Type", contentType)

			failesLeft := failsCount + 1 - atomic.AddInt32(&fails, 1)
			if failesLeft > 0 {
				triggerUnexpectedEOF(w)

				return
			}

			_, err := w.Write(body)
			assert.NoError(t, err)
		})
	}

	rootPageContent := []byte(`
	<html>
		<body>
			<a href="/nested">Nested</a>
			<a href="/broken">Broken</a>
			<img src="/image.png">
			<img src="/broken.png">
		</body>
	</html>
	`)

	nestedPageContent := []byte(`
	<html>
		<head>
			<title>nested</title>
		</head>
	</html>
	`)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/":           {Status: 200, Body: rootPageContent, ContentType: "text/html"},
		"/nested":     {Fn: failingHandler(1, nestedPageContent, "text/html")},
		"/broken":     {Fn: failingHandler(10, make([]byte, 100), "text/html")},
		"/image.png":  {Fn: failingHandler(1, make([]byte, 121), "image/png")},
		"/broken.png": {Fn: failingHandler(10, make([]byte, 121), "image/png")},
	}, nil)

	retries := 3

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      10,
		Retries:    retries,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   10,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/image.png": {
						URL:        testURL(t, "http://test.com/image.png"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  121,
					},
					"http://test.com/broken.png": {
						URL:   testURL(t, "http://test.com/broken.png"),
						Type:  AssetTypeImage,
						Error: io.ErrUnexpectedEOF.Error(),
					},
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken": {
						URL:   testURL(t, "http://test.com/broken"),
						Error: io.ErrUnexpectedEOF.Error(),
					},
					"http://test.com/broken.png": {
						URL:   testURL(t, "http://test.com/broken.png"),
						Error: io.ErrUnexpectedEOF.Error(),
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/nested"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
				SEO: PageSEO{
					HasTitle: true,
					Title:    "nested",
				},
			},
		},
	}

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/nested"))
	assert.Equal(t, 2, server.CallsCountToRoute("GET", "/nested"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/broken"))
	assert.Equal(t, 1+retries, server.CallsCountToRoute("GET", "/broken"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/image.png"))
	assert.Equal(t, 2, server.CallsCountToRoute("GET", "/image.png"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/broken.png"))
	assert.Equal(t, 1+retries, server.CallsCountToRoute("GET", "/broken.png"))
}

func TestEngineAnalyze_RetryWithRedirect(t *testing.T) {
	rootFails := int32(0)
	maxRootFails := int32(2)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
			currentFails := atomic.AddInt32(&rootFails, 1) - 1

			if currentFails <= maxRootFails {
				w.WriteHeader(500)
				return
			}

			http.Redirect(w, r, "http://test.com/target", http.StatusFound)
		}},
		"/target": {Status: 500},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      1,
		Retries:    3,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 500,
				Status:     "internal server error",
			},
		},
	}

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/"))
	// NOTE: 1 initial request + 2 retries + 1 redirect
	assert.Equal(t, 1+int(maxRootFails)+1, server.CallsCountToRoute("GET", "/"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/target"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/target"))
}

func TestEngineAnalyze_Assets(t *testing.T) {
	pageContent := loadFixture(t, "page-with-assets.html")
	nestedPageContent := []byte(`
	<html>
	<head>
		<link rel="stylesheet" href="/style.css">
	</head>
	</html>
	`)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/":          {Status: 200, Body: pageContent, ContentType: "text/html"},
		"/nested":    {Status: 200, Body: nestedPageContent, ContentType: "text/html"},
		"/style.css": {Status: 200},
		"/script.js": {Fn: tu.HijackAndCloseHandler()},
		"/image-1.png": {Fn: func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "HEAD" {
				w.WriteHeader(405)
				return
			}

			w.WriteHeader(200)

			_, err := w.Write(make([]byte, 121))
			assert.NoError(t, err)
		}},
		"/image-2.png": {Status: 200, ContentLength: 121},
	}, map[string]tu.TestServerRoute{
		"/analytics.js": {Status: 200, ContentLength: 456},
		"/broken.js":    {Status: 500},
	})

	rootURL := testURL(t, "http://test.com")

	e, err := New(Options{
		URL:        rootURL.String(),
		Depth:      2,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	want := Report{
		RootURL: rootURL,
		Depth:   2,
		Pages: []PageReport{
			{
				URL:        rootURL,
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/style.css": {
						URL:        testURL(t, "http://test.com/style.css"),
						Type:       AssetTypeStyle,
						StatusCode: 200,
						SizeBytes:  0,
					},
					"http://test.com/script.js": {
						URL:   testURL(t, "http://test.com/script.js"),
						Type:  AssetTypeScript,
						Error: io.EOF.Error(),
					},
					"http://test.com/image-1.png": {
						URL:        testURL(t, "http://test.com/image-1.png"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  121,
					},
					"http://test.com/image-2.png": {
						URL:        testURL(t, "http://test.com/image-2.png"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  121,
					},
					"http://test.com/image-3.png": {
						URL:        testURL(t, "http://test.com/image-3.png"),
						Type:       AssetTypeImage,
						Error:      "not found",
						StatusCode: 404,
						SizeBytes:  0,
					},
					"https://external-service.io/analytics.js": {
						URL:        testURL(t, "https://external-service.io/analytics.js"),
						Type:       AssetTypeScript,
						StatusCode: 200,
						SizeBytes:  456,
					},
					"https://external-service.io/broken.js": {
						URL:        testURL(t, "https://external-service.io/broken.js"),
						Type:       AssetTypeScript,
						Error:      "internal server error",
						StatusCode: 500,
					},
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/script.js": {
						URL:   testURL(t, "http://test.com/script.js"),
						Error: io.EOF.Error(),
					},
					"http://test.com/image-3.png": {
						URL:        testURL(t, "http://test.com/image-3.png"),
						Error:      "not found",
						StatusCode: 404,
					},
					"https://external-service.io/broken.js": {
						URL:        testURL(t, "https://external-service.io/broken.js"),
						Error:      "internal server error",
						StatusCode: 500,
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/nested"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/style.css": {
						URL:        testURL(t, "http://test.com/style.css"),
						Type:       AssetTypeStyle,
						StatusCode: 200,
						SizeBytes:  0,
					},
				},
			},
		},
	}

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/style.css"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/style.css"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/script.js"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "/script.js"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/image-1.png"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/image-1.png"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/image-2.png"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "/image-2.png"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/image-3.png"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/image-3.png"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "external-service.io/analytics.js"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "external-service.io/analytics.js"))

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "external-service.io/broken.js"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "external-service.io/broken.js"))
}

func TestEngineAnalyze_AssetsWithDifferentSource(t *testing.T) {
	rootPageContent := []byte(`
	<html>
	<body>
		<a href="/nested">Nested</a>
		
		<script src="/style.css"></script>
	</body>
	</html>
	`)

	nestedPageContent := []byte(`
	<html>
	<head>
		<link rel="stylesheet" href="/style.css">
	</head>
	</html>
	`)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/":          {Status: 200, Body: rootPageContent, ContentType: "text/html"},
		"/nested":    {Status: 200, Body: nestedPageContent, ContentType: "text/html"},
		"/style.css": {Status: 200},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      2,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   2,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/style.css": {
						URL:        testURL(t, "http://test.com/style.css"),
						Type:       AssetTypeScript,
						StatusCode: 200,
						SizeBytes:  0,
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/nested"),
				Depth:      1,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/style.css": {
						URL:        testURL(t, "http://test.com/style.css"),
						Type:       AssetTypeStyle,
						StatusCode: 200,
						SizeBytes:  0,
					},
				},
			},
		},
	}

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 1, server.CallsCountToRoute("HEAD", "/style.css"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/style.css"))
}

func TestEngineAnalyze_AssetErrorDuringBodyRead(t *testing.T) {
	pageContent := []byte(`
	<html>
		<body>
			<img src="/image-1.png">
			<img src="/image-2.png">
		</body>
	</html>
	`)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200, Body: pageContent, ContentType: "text/html"},
		"/image-1.png": {Fn: func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "HEAD" {
				w.WriteHeader(200)
				return
			}

			triggerUnexpectedEOF(w)
		}},
		"/image-2.png": {Fn: func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "HEAD" {
				w.WriteHeader(405)
				return
			}

			triggerUnexpectedEOF(w)
		}},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      5,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
	defer cancel()

	got, err := e.Analyze(ctx)
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   5,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				Assets: map[string]*Asset{
					"http://test.com/image-1.png": {
						URL:   testURL(t, "http://test.com/image-1.png"),
						Type:  AssetTypeImage,
						Error: io.ErrUnexpectedEOF.Error(),
					},
					"http://test.com/image-2.png": {
						URL:   testURL(t, "http://test.com/image-2.png"),
						Type:  AssetTypeImage,
						Error: io.ErrUnexpectedEOF.Error(),
					},
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/image-1.png": {
						URL:   testURL(t, "http://test.com/image-1.png"),
						Error: io.ErrUnexpectedEOF.Error(),
					},
					"http://test.com/image-2.png": {
						URL:   testURL(t, "http://test.com/image-2.png"),
						Error: io.ErrUnexpectedEOF.Error(),
					},
				},
			},
		},
	}

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_BrokenLinks(t *testing.T) {
	rootPageContent := generatePageWithLinks([]string{"/nested", "/broken-1", "/broken-2"})
	nestedPageContent := generatePageWithLinks([]string{"/broken-2"})

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/":         {Status: 200, Body: rootPageContent, ContentType: "text/html"},
		"/nested":   {Status: 200, Body: nestedPageContent, ContentType: "text/html"},
		"/broken-1": {Fn: tu.HijackAndCloseHandler()},
		"/broken-2": {Status: 500},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      5,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   5,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken-1": {
						URL:   testURL(t, "http://test.com/broken-1"),
						Error: io.EOF.Error(),
					},
					"http://test.com/broken-2": {
						URL:        testURL(t, "http://test.com/broken-2"),
						Error:      "internal server error",
						StatusCode: 500,
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/nested"),
				Depth:      1,
				Status:     "ok",
				HTTPStatus: 200,
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken-2": {
						URL:        testURL(t, "http://test.com/broken-2"),
						Error:      "internal server error",
						StatusCode: 500,
					},
				},
			},
		},
	}

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	require.Equal(t, 0, server.CallsCountToRoute("HEAD", "/broken-1"))
	require.Equal(t, 1, server.CallsCountToRoute("GET", "/broken-1"))

	require.Equal(t, 0, server.CallsCountToRoute("HEAD", "/broken-2"))
	require.Equal(t, 1, server.CallsCountToRoute("GET", "/broken-2"))
}

func TestEngineAnalyze_PageWithoutLinks(t *testing.T) {
	pageContent := loadFixture(t, "page-without-links.html")

	rootURL := testURL(t, "http://test.com")

	server := tu.SetupTestServer(t, "test.com",
		map[string]tu.TestServerRoute{
			"/": {Status: 200, Body: pageContent},
		},
		nil,
	)

	want := Report{
		RootURL: rootURL,
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        rootURL,
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
				SEO: PageSEO{
					HasTitle: true,
					Title:    "Document",
				},
			},
		},
	}

	e, err := New(Options{
		URL:        rootURL.String(),
		Depth:      1,
		UserAgent:  "test",
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_Concurrency(t *testing.T) {
	cases := []struct {
		name        string
		concurrency int
	}{
		{
			name:        "1 worker",
			concurrency: 1,
		},
		{
			name:        "2 workers",
			concurrency: 2,
		},
		{
			name:        "3 workers",
			concurrency: 3,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rootPageContent := generatePageWithLinks([]string{"/a", "/b", "/c", "/d"})

			nestedRouteVisited := make(chan struct{}, tc.concurrency)

			blockReq, unblock := newBlocker()
			defer unblock()

			analyzeEneded := make(chan error)

			blockingHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
				nestedRouteVisited <- struct{}{}

				<-blockReq
			})

			server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
				"/":  {Status: 200, Body: rootPageContent, ContentType: "text/html"},
				"/a": {Fn: blockingHandler},
				"/b": {Fn: blockingHandler},
				"/c": {Fn: blockingHandler},
				"/d": {Fn: blockingHandler},
			}, nil)

			e, err := New(Options{
				URL:         "http://test.com",
				Depth:       10,
				Concurrency: tc.concurrency,
				HTTPClient:  server.Client,
			})
			require.NoError(t, err)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			go func() {
				_, err := e.Analyze(ctx)
				analyzeEneded <- err
			}()

			for i := range tc.concurrency {
				select {
				case <-nestedRouteVisited:
					continue
				case <-time.After(time.Second):
					t.Fatalf("waited to get %d concurrent visits, got %d", tc.concurrency, i)
				}
			}

			cancel()

			err = waitWithTimeout(t, analyzeEneded, time.Second*5, "waited for analyze end too long")
			require.ErrorIs(t, err, context.Canceled)
		})
	}
}

func TestEngineAnalyze_NetworkError(t *testing.T) {
	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Fn: tu.HijackAndCloseHandler()},
	}, nil)

	rootURL := testURL(t, "http://test.com")

	want := Report{
		RootURL: rootURL,
		Depth:   1,
		Pages: []PageReport{
			{
				URL:    rootURL,
				Depth:  0,
				Status: "error",
				Error:  io.EOF.Error(),
			},
		},
	}

	e, err := New(Options{
		URL:        rootURL.String(),
		Depth:      1,
		UserAgent:  "test",
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_NetworkErrorDuringBodyRead(t *testing.T) {
	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Fn: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")

			triggerUnexpectedEOF(w)
		}},
	}, nil)

	rootURL := testURL(t, "http://test.com")

	want := Report{
		RootURL: rootURL,
		Depth:   1,
		Pages: []PageReport{
			{
				URL:    rootURL,
				Depth:  0,
				Status: "error",
				Error:  io.ErrUnexpectedEOF.Error(),
			},
		},
	}

	e, err := New(Options{
		URL:        rootURL.String(),
		Depth:      1,
		UserAgent:  "test",
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
	defer cancel()

	got, err := e.Analyze(ctx)
	require.NoError(t, err)

	requireReportMatches(t, want, got)
}

func TestEngineAnalyze_CancelContextBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	server := tu.SetupTestServer(t, "test.com", nil, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	_, err = e.Analyze(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestEngineAnalyze_CancelContextAfterLinksCollected(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	pageContent := []byte(`
	<html>
		<head>
			<title>Small page</title>
		</head>
		<body>
			<a href="/working">Nested page</a>
			<a href="/broken">Broken page</a>
			
			<img src="/image.png">
		</body>
	</html>
	`)

	reqStarted := make(chan struct{})

	blockReq, unblock := newBlocker()
	defer unblock()

	analyzeResult := make(chan analyzeRunResult)

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200, Body: pageContent, ContentType: "text/html"},
		"/working": {Fn: func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				reqStarted <- struct{}{}
			}

			w.Header().Set("Content-Type", "text/html")

			w.WriteHeader(http.StatusOK)

			_, err := w.Write(generatePageWithLinks([]string{"/deep/nested"}))
			assert.NoError(t, err)
		}},
		"/broken": {Fn: func(w http.ResponseWriter, _ *http.Request) {
			reqStarted <- struct{}{}

			w.WriteHeader(http.StatusNotFound)
		}},
		"/image.png": {Status: 200, Body: make([]byte, 121)},
		"/deep/nested": {Fn: func(_ http.ResponseWriter, _ *http.Request) {
			reqStarted <- struct{}{}

			// NOTE: this test assumes that crwaler uses BFS to walk links
			// this route with depth=2 will be blocked after links on depth=1 are visited
			<-blockReq
		}},
	}, nil)

	rootURL := testURL(t, "http://test.com")

	e, err := New(Options{
		URL:         rootURL.String(),
		HTTPClient:  server.Client,
		Depth:       5,
		Concurrency: 1,
	})
	require.NoError(t, err)

	go func() {
		got, err := e.Analyze(ctx)
		analyzeResult <- analyzeRunResult{
			report: got,
			err:    err,
		}
	}()

	// NOTE: waiting visits for 3 links: test.com/working, test.com/broken, example.com/home
	for range 3 {
		waitWithTimeout(t, reqStarted, time.Second*5, "waited for request start too long")
	}

	cancel()

	got := waitWithTimeout(t, analyzeResult, time.Second*5, "waited analyze result too long")

	require.ErrorIs(t, got.err, context.Canceled)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   5,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
				SEO: PageSEO{
					HasTitle: true,
					Title:    "Small page",
				},
				Assets: map[string]*Asset{
					"http://test.com/image.png": {
						URL:        testURL(t, "http://test.com/image.png"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  121,
					},
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken": {
						URL:        testURL(t, "http://test.com/broken"),
						Error:      "not found",
						StatusCode: 404,
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/working"),
				Depth:      1,
				Status:     "ok",
				HTTPStatus: 200,
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/deep/nested": {
						URL:   testURL(t, "http://test.com/deep/nested"),
						Error: context.Canceled.Error(),
					},
				},
			},
		},
	}

	requireReportMatches(t, want, got.report)
}

func TestEngineAnalyze_ContextDeadlineExceededBeforeStart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()

	server := tu.SetupTestServer(t, "test.com", nil, nil)

	e, err := New(Options{
		URL:        "http://test.com",
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	_, err = e.Analyze(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestEngineAnalyze_ContextDeadlineExceededAfterLinksCollected(t *testing.T) {
	pageContent := []byte(`
	<html>
		<head>
			<title>Small page</title>
		</head>
		<body>
			<a href="/working">Nested page</a>
			<a href="/broken">Broken page</a>
			
			<img src="/image.png">
		</body>
	</html>
	`)

	analyzeResult := make(chan analyzeRunResult)

	reqStarted := make(chan struct{})

	blockReq, unblock := newBlocker()
	defer unblock()

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Status: 200, Body: pageContent, ContentType: "text/html"},
		"/working": {Fn: func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				reqStarted <- struct{}{}
			}

			w.Header().Set("Content-Type", "text/html")

			w.WriteHeader(http.StatusOK)

			_, err := w.Write(generatePageWithLinks([]string{"/deep/nested"}))
			assert.NoError(t, err)
		}},
		"/broken": {Fn: func(w http.ResponseWriter, _ *http.Request) {
			reqStarted <- struct{}{}

			w.WriteHeader(http.StatusNotFound)
		}},
		"/image.png": {Status: 200, Body: make([]byte, 121)},
		"/deep/nested": {Fn: func(_ http.ResponseWriter, _ *http.Request) {
			reqStarted <- struct{}{}

			// NOTE: this test assumes that crwaler uses BFS to walk links
			// this route with depth=2 will be blocked after links on depth=1 are visited
			<-blockReq
		}},
	}, nil)

	rootURL := testURL(t, "http://test.com")

	e, err := New(Options{
		URL:         rootURL.String(),
		HTTPClient:  server.Client,
		Depth:       5,
		Concurrency: 1,
	})
	require.NoError(t, err)

	ctx := tu.NewTestDeadlineContext(t.Context())

	go func() {
		got, err := e.Analyze(ctx)
		analyzeResult <- analyzeRunResult{
			report: got,
			err:    err,
		}
	}()

	// NOTE: waiting visits for 3 links: test.com/working, test.com/broken, example.com/home
	for range 3 {
		waitWithTimeout(t, reqStarted, time.Second*5, "waited for request start too long")
	}

	ctx.Expire()

	got := waitWithTimeout(t, analyzeResult, time.Second*5, "waited analyze result too long")

	require.ErrorIs(t, got.err, context.DeadlineExceeded)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   5,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
				SEO: PageSEO{
					HasTitle: true,
					Title:    "Small page",
				},
				Assets: map[string]*Asset{
					"http://test.com/image.png": {
						URL:        testURL(t, "http://test.com/image.png"),
						Type:       AssetTypeImage,
						StatusCode: 200,
						SizeBytes:  121,
					},
				},
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/broken": {
						URL:        testURL(t, "http://test.com/broken"),
						Error:      "not found",
						StatusCode: 404,
					},
				},
			},
			{
				URL:        testURL(t, "http://test.com/working"),
				Depth:      1,
				Status:     "ok",
				HTTPStatus: 200,
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/deep/nested": {
						URL:   testURL(t, "http://test.com/deep/nested"),
						Error: context.DeadlineExceeded.Error(),
					},
				},
			},
		},
	}

	requireReportMatches(t, want, got.report)
}

func TestEngineAnalyze_Redirect(t *testing.T) {
	t.Run("on root page", func(t *testing.T) {
		externalPageContent := generatePageWithLinks([]string{"/link"})

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://external.com/page", http.StatusFound)
			}},
		}, map[string]tu.TestServerRoute{
			"/page": {Status: 200, Body: externalPageContent, ContentType: "text/html"},
		})

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      10,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   10,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
				},
			},
		}

		requireReportMatches(t, want, got)
	})

	t.Run("error on root page", func(t *testing.T) {
		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://external.com/page", http.StatusFound)
			}},
		}, map[string]tu.TestServerRoute{
			"/page": {Status: 500},
		})

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      10,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   10,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 500,
					Status:     "internal server error",
				},
			},
		}

		requireReportMatches(t, want, got)
	})

	t.Run("on nested pages", func(t *testing.T) {
		rootPageContent := generatePageWithLinks([]string{
			"/out", "/out-broken", "/out-net-err",
		})

		externalPageContent := generatePageWithLinks([]string{"/link"})

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Status: 200, Body: rootPageContent, ContentType: "text/html"},
			"/out": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://external.com/page", http.StatusFound)
			}},
			"/out-broken": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://external.com/broken", http.StatusFound)
			}},
			"/out-net-err": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://external.com/broken-net-err", http.StatusFound)
			}},
		}, map[string]tu.TestServerRoute{
			"/page":           {Status: 200, Body: externalPageContent, ContentType: "text/html"},
			"/broken":         {Status: 500},
			"/broken-net-err": {Fn: tu.HijackAndCloseHandler()},
		})

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      10,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   10,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
					BrokenLinks: map[string]*BrokenLink{
						"http://test.com/out-broken": {
							URL:        testURL(t, "http://test.com/out-broken"),
							Error:      "internal server error",
							StatusCode: 500,
						},
						"http://test.com/out-net-err": {
							URL:   testURL(t, "http://test.com/out-net-err"),
							Error: io.EOF.Error(),
						},
					},
				},
				{
					URL:        testURL(t, "http://test.com/out"),
					Depth:      1,
					HTTPStatus: 200,
					Status:     "ok",
				},
			},
		}

		requireReportMatches(t, want, got)

		server.Close(t, time.Second*3)

		assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "external.com/page"))
		assert.Equal(t, 1, server.CallsCountToRoute("GET", "external.com/page"))

		assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "external.com/broken"))
		assert.Equal(t, 1, server.CallsCountToRoute("GET", "external.com/broken"))

		assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "external.com/broken-net-err"))
		assert.Equal(t, 1, server.CallsCountToRoute("GET", "external.com/broken-net-err"))
	})

	t.Run("on asset", func(t *testing.T) {
		rootPageContent := []byte(`
		<html>
			<body>
				<img src="/image.png">
				<img src="/script.js">
			</body>
		</html>
		`)

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Status: 200, Body: rootPageContent, ContentType: "text/html"},
			"/image.png": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://external.com/image.png", http.StatusFound)
			}},
			"/script.js": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://external.com/script.png", http.StatusFound)
			}},
		}, map[string]tu.TestServerRoute{
			"/image.png":  {Status: 200, Body: make([]byte, 121)},
			"/script.png": {Status: 404},
		})

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      10,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   10,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
					Assets: map[string]*Asset{
						"http://test.com/image.png": {
							URL:        testURL(t, "http://test.com/image.png"),
							Type:       AssetTypeImage,
							StatusCode: 200,
							SizeBytes:  121,
						},
						"http://test.com/script.js": {
							URL:        testURL(t, "http://test.com/script.js"),
							Type:       AssetTypeImage,
							Error:      "not found",
							StatusCode: 404,
						},
					},
					BrokenLinks: map[string]*BrokenLink{
						"http://test.com/script.js": {
							URL:        testURL(t, "http://test.com/script.js"),
							Error:      "not found",
							StatusCode: 404,
						},
					},
				},
			},
		}

		requireReportMatches(t, want, got)

		server.Close(t, time.Second*3)

		require.Equal(t, 1, server.CallsCountToRoute("HEAD", "external.com/image.png"))
		require.Equal(t, 0, server.CallsCountToRoute("GET", "external.com/image.png"))
	})
}

func TestEngineAnalyze_RedirectRespectsDelay(t *testing.T) {
	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://test.com/1", http.StatusFound)
		}},
		"/1": {Fn: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://test.com/2", http.StatusFound)
		}},
		"/2": {Status: 200},
	}, nil)

	delay := time.Millisecond * 30
	slack := time.Millisecond * 5

	e, err := New(Options{
		URL:        "http://test.com",
		Depth:      1,
		Delay:      delay,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com"),
		Depth:   1,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com"),
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
			},
		},
	}

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/1"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/1"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/2"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/2"))

	require.GreaterOrEqual(t, server.MinDelayBetweenRequests(t), delay-slack)
}

func TestEngineAnalyze_ResolveLinkOnFinalRedirectedURL(t *testing.T) {
	t.Run("internal pages", func(t *testing.T) {
		targetPageContent := generatePageWithLinks([]string{"relative", "/absolute"})

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://test.com/redirect/target", http.StatusFound)
			}},
			"/redirect/target": {Status: 200, Body: targetPageContent, ContentType: "text/html"},
		}, nil)

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      10,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   10,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
					BrokenLinks: map[string]*BrokenLink{
						"http://test.com/redirect/relative": {
							URL:        testURL(t, "http://test.com/redirect/relative"),
							StatusCode: 404,
							Error:      "not found",
						},
						"http://test.com/absolute": {
							URL:        testURL(t, "http://test.com/absolute"),
							StatusCode: 404,
							Error:      "not found",
						},
					},
				},
			},
		}

		requireReportMatches(t, want, got)
	})

	t.Run("external assets", func(t *testing.T) {
		targetPageContent := []byte(`
		<html>
			<body>
				<img src="relative.png">
				<img src="/absolute.png">
			</body>
		</html>
		`)

		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://test.com/redirect/target", http.StatusFound)
			}},
			"/redirect/target": {Status: 200, Body: targetPageContent, ContentType: "text/html"},
		}, nil)

		e, err := New(Options{
			URL:        "http://test.com",
			Depth:      10,
			HTTPClient: server.Client,
		})
		require.NoError(t, err)

		got, err := e.Analyze(t.Context())
		require.NoError(t, err)

		want := Report{
			RootURL: testURL(t, "http://test.com"),
			Depth:   10,
			Pages: []PageReport{
				{
					URL:        testURL(t, "http://test.com"),
					Depth:      0,
					HTTPStatus: 200,
					Status:     "ok",
					Assets: map[string]*Asset{
						"http://test.com/redirect/relative.png": {
							URL:        testURL(t, "http://test.com/redirect/relative.png"),
							Type:       AssetTypeImage,
							StatusCode: 404,
							Error:      "not found",
						},
						"http://test.com/absolute.png": {
							URL:        testURL(t, "http://test.com/absolute.png"),
							Type:       AssetTypeImage,
							StatusCode: 404,
							Error:      "not found",
						},
					},
					BrokenLinks: map[string]*BrokenLink{
						"http://test.com/redirect/relative.png": {
							URL:        testURL(t, "http://test.com/redirect/relative.png"),
							StatusCode: 404,
							Error:      "not found",
						},
						"http://test.com/absolute.png": {
							URL:        testURL(t, "http://test.com/absolute.png"),
							StatusCode: 404,
							Error:      "not found",
						},
					},
				},
			},
		}

		requireReportMatches(t, want, got)
	})
}

func TestEngineAnalyze_MakeRequestsAndResolveLinksOnOriginalURL(t *testing.T) {
	shopPageContent := generatePageWithLinks([]string{"catalog/"})
	catalogPageContent := generatePageWithLinks([]string{"new", "/about"})

	server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
		"/shop/":         {Status: 200, Body: shopPageContent, ContentType: "text/html"},
		"/shop/catalog/": {Status: 200, Body: catalogPageContent, ContentType: "text/html"},
	}, nil)

	e, err := New(Options{
		URL:        "http://test.com/shop/",
		Depth:      10,
		HTTPClient: server.Client,
	})
	require.NoError(t, err)

	got, err := e.Analyze(t.Context())
	require.NoError(t, err)

	want := Report{
		RootURL: testURL(t, "http://test.com/shop"),
		Depth:   10,
		Pages: []PageReport{
			{
				URL:        testURL(t, "http://test.com/shop"),
				Depth:      0,
				HTTPStatus: 200,
				Status:     "ok",
			},
			{
				URL:        testURL(t, "http://test.com/shop/catalog"),
				Depth:      1,
				HTTPStatus: 200,
				BrokenLinks: map[string]*BrokenLink{
					"http://test.com/shop/catalog/new": {
						URL:        testURL(t, "http://test.com/shop/catalog/new"),
						StatusCode: 404,
						Error:      "not found",
					},
					"http://test.com/about": {
						URL:        testURL(t, "http://test.com/about"),
						StatusCode: 404,
						Error:      "not found",
					},
				},
				Status: "ok",
			},
		},
	}

	requireReportMatches(t, want, got)

	server.Close(t, time.Second*3)

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/shop"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "/shop"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/shop/"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/shop/"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/shop/catalog"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "/shop/catalog"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/shop/catalog/"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/shop/catalog/"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/new"))
	assert.Equal(t, 0, server.CallsCountToRoute("GET", "/new"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/shop/catalog/new"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/shop/catalog/new"))

	assert.Equal(t, 0, server.CallsCountToRoute("HEAD", "/about"))
	assert.Equal(t, 1, server.CallsCountToRoute("GET", "/about"))
}

func TestEngine_IsInternalURL(t *testing.T) {
	cases := []struct {
		name    string
		rootURL string
		input   string
		want    bool
	}{
		{
			name:    "same domain is internal",
			rootURL: "http://test.com",
			input:   "http://test.com/page",
			want:    true,
		},
		{
			name:    "other domain is not internal",
			rootURL: "http://test.com",
			input:   "http://example.com/page",
			want:    false,
		},
		{
			name:    "subdomain is not internal",
			rootURL: "http://test.com",
			input:   "http://sub.test.com/page",
			want:    false,
		},
		{
			name:    "http and https are not same host",
			rootURL: "http://test.com",
			input:   "https://test.com/page",
			want:    false,
		},
		{
			name:    "http root url with 80 port is same as no port",
			rootURL: "http://test.com:80",
			input:   "http://test.com/page",
			want:    true,
		},
		{
			name:    "http input with 80 port is same as no port",
			rootURL: "http://test.com",
			input:   "http://test.com:80/page",
			want:    true,
		},
		{
			name:    "https root url with 443 port is same as no port",
			rootURL: "https://test.com:443",
			input:   "https://test.com/page",
			want:    true,
		},
		{
			name:    "https input with 443 port is same as no port",
			rootURL: "https://test.com",
			input:   "https://test.com:443/page",
			want:    true,
		},
		{
			name:    "input with other port is not internal",
			rootURL: "https://test.com:443",
			input:   "https://test.com:8080/page",
			want:    false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, err := New(Options{
				URL:        tc.rootURL,
				HTTPClient: &http.Client{},
			})
			require.NoError(t, err)

			require.Equal(t, tc.want, e.isInternalURL(testURL(t, tc.input)))
		})
	}
}

func TestEngine_InvalidOptions(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		err  error
	}{
		{
			name: "invalid root url",
			opts: Options{
				URL:        "invalid",
				HTTPClient: &http.Client{},
			},
			err: ErrInvalidRootURL,
		},
		{
			name: "http client not provided",
			opts: Options{
				URL: "http://test.com",
			},
			err: ErrHTTPClientNotProvided,
		},
		{
			name: "invalid depth",
			opts: Options{
				URL:        "http://test.com",
				Depth:      -1,
				HTTPClient: &http.Client{},
			},
			err: ErrInvalidDepth,
		},
		{
			name: "invalid retries",
			opts: Options{
				URL:        "http://test.com",
				Retries:    -1,
				HTTPClient: &http.Client{},
			},
			err: ErrInvalidRetries,
		},
		{
			name: "invalid delay",
			opts: Options{
				URL:        "http://test.com",
				Delay:      -time.Second,
				HTTPClient: &http.Client{},
			},
			err: ErrInvalidDelay,
		},
		{
			name: "invalid backoff base",
			opts: Options{
				URL:         "http://test.com",
				BackoffBase: -time.Second,
				HTTPClient:  &http.Client{},
			},
			err: ErrInvalidBackoffBase,
		},
		{
			name: "invalid timeout",
			opts: Options{
				URL:        "http://test.com",
				Timeout:    -time.Second,
				HTTPClient: &http.Client{},
			},
			err: ErrInvalidTimeout,
		},
		{
			name: "invalid concurrency",
			opts: Options{
				URL:         "http://test.com",
				Concurrency: -1,
				HTTPClient:  &http.Client{},
			},
			err: ErrInvalidConcurrency,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(tc.opts)
			require.ErrorIs(t, err, tc.err)
		})
	}
}
