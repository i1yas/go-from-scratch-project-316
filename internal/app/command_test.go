package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"code/crawler"
)

func TestCommand(t *testing.T) {
	addr := setupTestServer(t)
	baseURL := "http://" + addr

	cases := []struct {
		name    string
		args    []string
		rootURL string
		depth   int
		want    reportDTO
	}{
		{
			name: "start from main page with depth 5",
			args: []string{"--depth", "5", baseURL},
			want: loadReportFixture(t, baseURL, "report-main-page-depth-5.json"),
		},
		{
			name: "start from main page with depth 0",
			args: []string{"--depth", "0", baseURL},
			want: loadReportFixture(t, baseURL, "report-main-page-depth-0.json"),
		},
		{
			name: "start from broken page",
			args: []string{"--depth", "5", baseURL + "/about"},
			want: loadReportFixture(t, baseURL, "report-about-page.json"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := BuildCommand()

			var (
				stdout bytes.Buffer
				stderr bytes.Buffer
			)

			cmd.Writer = &stdout
			cmd.ErrWriter = &stderr

			args := append([]string{"crawler"}, tc.args...)

			err := cmd.Run(t.Context(), args)
			require.NoError(t, err)

			var gotReport reportDTO

			err = json.Unmarshal(stdout.Bytes(), &gotReport)
			require.NoError(t, err)

			require.Equal(t, tc.want, gotReport)
		})
	}
}

func TestCommand_ContextCanceledBeforeRun(t *testing.T) {
	cmd := BuildCommand()

	var (
		stdout bytes.Buffer
		stderr bytes.Buffer
	)

	cmd.Writer = &stdout
	cmd.ErrWriter = &stderr

	rootURL := "http://localhost:1234"

	args := []string{
		"crawler",
		"--depth", "5",
		rootURL,
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := cmd.Run(ctx, args)
	require.NoError(t, err)

	require.Empty(t, stderr.String())

	var got reportDTO

	err = json.Unmarshal(stdout.Bytes(), &got)
	require.NoError(t, err)

	want := reportDTO{
		RootURL: rootURL,
		Depth:   5,
		Pages:   []pageDTO{},
	}

	require.Equal(t, want, got)
}

func TestCommand_Error(t *testing.T) {
	freeAddr := pickFreeAddr(t)
	freeURL := "http://" + freeAddr

	cases := []struct {
		name              string
		args              []string
		writer            io.Writer
		errorContains     []string
		err               error
		outputContains    []string
		errOutputContains []string
	}{
		{
			name:           "missing root url",
			args:           []string{},
			outputContains: []string{"USAGE:"},
			errOutputContains: []string{
				incorrectUsageMessagePrefix,
				"Required argument",
				"url",
			},
		},
		{
			name:           "invalid root url",
			args:           []string{"invalid"},
			outputContains: []string{"USAGE:"},
			errOutputContains: []string{
				incorrectUsageMessagePrefix,
				ErrInvalidRootURL.Error(),
			},
		},
		{
			name:           "too many params",
			args:           []string{freeURL, freeURL},
			outputContains: []string{"USAGE:"},
			err:            ErrTooManyArguments,
			errOutputContains: []string{
				incorrectUsageMessagePrefix,
				ErrTooManyArguments.Error(),
			},
		},
		{
			name:           "invalid type of flag value",
			args:           []string{"--workers", "abc", freeURL},
			errorContains:  []string{"workers", `invalid value "abc"`},
			outputContains: []string{"USAGE:"},
			errOutputContains: []string{
				incorrectUsageMessagePrefix,
				"workers",
			},
		},
		{
			name:           "invalid flag value",
			args:           []string{"--workers", "-5", freeURL},
			err:            ErrInvalidWorkers,
			outputContains: []string{"USAGE:"},
			errOutputContains: []string{
				incorrectUsageMessagePrefix,
				ErrInvalidWorkers.Error(),
				"-5",
			},
		},
		{
			name:           "failed to parse option",
			args:           []string{"--timeout", "abc", freeURL},
			err:            ErrInvalidTimeout,
			outputContains: []string{"USAGE:"},
			errOutputContains: []string{
				incorrectUsageMessagePrefix,
				ErrInvalidTimeout.Error(),
			},
		},
		{
			name:              "failed to write",
			args:              []string{freeURL},
			writer:            &brokenWriter{},
			err:               ErrFailedToWrite,
			errOutputContains: []string{ErrFailedToWrite.Error()},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := BuildCommand()

			var (
				stdout bytes.Buffer
				stderr bytes.Buffer
			)

			cmd.Writer = &stdout
			if tc.writer != nil {
				cmd.Writer = tc.writer
			}

			cmd.ErrWriter = &stderr

			args := append([]string{"crawler"}, tc.args...)

			err := cmd.Run(t.Context(), args)
			require.Error(t, err)

			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}

			for _, contains := range tc.errorContains {
				require.ErrorContains(t, err, contains)
			}

			requireStringContainsOnOf(t, stdout.String(), tc.outputContains)
			requireStringContainsOnOf(t, stderr.String(), tc.errOutputContains)
		})
	}
}

func TestParseOptions(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want crawler.Options
		err  error
	}{
		{
			name: "default flag values",
			args: []string{"http://test.com"},
			want: crawler.Options{
				URL:         "http://test.com",
				Depth:       10,
				Retries:     1,
				Concurrency: 4,
				Timeout:     time.Second * 15,
			},
		},
		{
			name: "main flags set",
			args: []string{
				"http://test.com",
				"--depth", "11",
				"--retries", "3",
				"--delay", "17s",
				"--timeout", "5s",
				"--user-agent", "test-user-agent",
				"--workers", "8",
			},
			want: crawler.Options{
				URL:         "http://test.com",
				Depth:       11,
				Retries:     3,
				Delay:       time.Second * 17,
				Timeout:     time.Second * 5,
				Concurrency: 8,
				UserAgent:   "test-user-agent",
			},
		},
		{
			name: "rps overrides delay",
			args: []string{
				"http://test.com",
				"--delay", "1m",
				"--rps", "5",
			},
			want: crawler.Options{
				URL:         "http://test.com",
				Depth:       10,
				Retries:     1,
				Concurrency: 4,
				Delay:       time.Millisecond * 200,
				Timeout:     time.Second * 15,
			},
		},
		{
			name: "invalid delay",
			args: []string{
				"http://test.com",
				"--delay", "invalid",
			},
			err: ErrInvalidDelay,
		},
		{
			name: "invalid timeout",
			args: []string{
				"http://test.com",
				"--timeout", "invalid",
			},
			err: ErrInvalidTimeout,
		},
		{
			name: "invalid RPS",
			args: []string{
				"http://test.com",
				"--rps", "-5",
			},
			err: ErrInvalidRPS,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				gotOptions crawler.Options
				gotErr     error
			)

			cmd := BuildCommand()
			cmd.Action = func(_ context.Context, c *cli.Command) error {
				gotOptions, gotErr = parseOptions(c)
				return nil
			}

			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard

			args := append([]string{"crawler"}, tc.args...)

			require.NoError(t, cmd.Run(t.Context(), args))

			require.ErrorIs(t, gotErr, tc.err)
			require.Equal(t, tc.want, gotOptions)
		})
	}
}

func TestMain(m *testing.M) {
	cli.OsExiter = func(int) {}

	m.Run()
}

type reportDTO struct {
	RootURL string    `json:"root_url"`
	Depth   int       `json:"depth"`
	Pages   []pageDTO `json:"pages"`
}

type pageDTO struct {
	URL         string          `json:"url"`
	Depth       int             `json:"depth"`
	Status      string          `json:"status"`
	Assets      []assetDTO      `json:"assets,omitempty"`
	BrokenLinks []brokenLinkDTO `json:"broken_links,omitempty"`
	HTTPStatus  int             `json:"http_status"`
	Error       string          `json:"error"`
}

type assetDTO struct {
	URL        string `json:"url"`
	Type       string `json:"type"`
	SizeBytes  int    `json:"size_bytes"`
	StatusCode int    `json:"status_code"`
	Error      string `json:"error"`
}

type brokenLinkDTO struct {
	URL        string `json:"url"`
	StatusCode int    `json:"status_code"`
	Error      string `json:"error"`
}

func setupTestServer(t *testing.T) string {
	listener, err := net.Listen("tcp", "127.0.0.1:")
	require.NoError(t, err)

	mainPageBody := loadFixture(t, "main-page.html")

	routes := []struct {
		uri         string
		status      int
		body        []byte
		contentType string
	}{
		{
			uri:         "/",
			status:      200,
			body:        mainPageBody,
			contentType: "text/html",
		},
		{
			uri:    "/about",
			status: 500,
		},
		{
			uri:         "/logo.png",
			status:      200,
			body:        make([]byte, 121),
			contentType: "image/png",
		},
		{
			uri:    "/main.js",
			status: 404,
		},
	}

	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, route := range routes {
				if r.RequestURI == route.uri {
					w.Header().Set("Content-Type", route.contentType)
					w.WriteHeader(route.status)

					if route.body != nil {
						_, err := w.Write(route.body)
						assert.NoError(t, err)
					}

					return
				}
			}

			w.WriteHeader(404)
		}),
	}

	ready := make(chan struct{})

	go func() {
		close(ready)

		err := server.Serve(listener)
		assert.ErrorIs(t, err, http.ErrServerClosed)
	}()

	t.Cleanup(func() {
		err := server.Close()
		assert.NoError(t, err)
	})

	<-ready

	return listener.Addr().String()
}

func pickFreeAddr(t *testing.T) string {
	conn, err := net.Listen("tcp", "127.0.0.1:")
	require.NoError(t, err)

	addr := conn.Addr().String()

	err = conn.Close()
	require.NoError(t, err)

	return addr
}

type brokenWriter struct{}

func (w *brokenWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken")
}

func loadReportFixture(t *testing.T, baseURL, name string) reportDTO {
	data := loadFixture(t, name)

	fixtureContent := string(data)
	fixtureContent = strings.ReplaceAll(fixtureContent, "[[BASE_URL]]", baseURL)

	var report reportDTO

	err := json.Unmarshal([]byte(fixtureContent), &report)
	require.NoError(t, err)

	return report
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()

	fixturePath := filepath.Join("testdata", "fixture", name)

	data, err := os.ReadFile(fixturePath)
	require.NoError(t, err)

	return data
}

func requireStringContainsOnOf(t *testing.T, s string, substrings []string) {
	for _, contains := range substrings {
		require.Contains(t, s, contains)
	}
}
