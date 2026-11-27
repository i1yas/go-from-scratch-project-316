package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"code/crawler"
)

func TestCommand(t *testing.T) {
	addr := setupTestServer(t)
	rootURL := "http://" + addr

	cmd := BuildCommand()

	var (
		stdout bytes.Buffer
		stderr bytes.Buffer
	)

	cmd.Writer = &stdout
	cmd.ErrWriter = &stderr

	err := cmd.Run(t.Context(), []string{
		"crawler",
		rootURL,
	})
	require.NoError(t, err)

	var gotReport reportDTO

	err = json.Unmarshal(stdout.Bytes(), &gotReport)
	require.NoError(t, err)

	wantReport := reportDTO{
		RootURL: rootURL,
		Depth:   10,
		Pages: []pageDTO{
			{
				URL:        rootURL,
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
			},
		},
	}

	require.Equal(t, wantReport, gotReport)
}

func TestCommand_Error(t *testing.T) {
	freeURL := "http://localhost:1234"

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
			name:           "missing root url",
			args:           []string{"invalid"},
			outputContains: []string{"USAGE:"},
			errOutputContains: []string{
				incorrectUsageMessagePrefix,
				ErrInvalidRootURL.Error(),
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

			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}

			for _, contains := range tc.errorContains {
				require.ErrorContains(t, err, contains)
			}

			output := stdout.String()
			for _, contains := range tc.outputContains {
				require.Contains(t, output, contains)
			}

			errOutput := stderr.String()
			for _, contains := range tc.errOutputContains {
				require.Contains(t, errOutput, contains)
			}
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
	URL        string `json:"url"`
	Depth      int    `json:"depth"`
	Status     string `json:"status"`
	HTTPStatus int    `json:"http_status"`
	Error      string `json:"error"`
}

func setupTestServer(t *testing.T) string {
	addr := pickFreeAddr(t)

	pageBody := []byte(`
	<html>
		<head>
			<title>Page from test server</title>
		</head>
		<body>
			<img src="/logo.png">
			<h1>Main page</h1>

			<a href="/about">About page</a>
			
			<script src="/main.js"></script>
		</body>
	</html>
	`)

	server := &http.Server{
		Addr: addr,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.RequestURI == "/" {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(200)

				_, err := w.Write(pageBody)
				require.NoError(t, err)
			}
		}),
	}

	go func() {
		err := server.ListenAndServe()
		require.ErrorIs(t, err, http.ErrServerClosed)
	}()

	t.Cleanup(func() {
		err := server.Close()
		require.NoError(t, err)
	})

	return addr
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
