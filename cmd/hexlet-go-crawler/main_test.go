package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var binaryPath string

const incorrectUsageMessagePrefix = "Incorrect Usage"

func TestSmoke_AnalyzeEmptyPage(t *testing.T) {
	serverAddr := setupTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(200)
	})

	rootURL := "http://" + serverAddr

	ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		binaryPath,
		"--depth", "5",
		rootURL,
	)

	out, errOut, err := runCommand(cmd)
	require.NoError(t, err)

	require.Equal(t, 0, cmd.ProcessState.ExitCode())
	require.Empty(t, errOut)

	want := reportDTO{
		RootURL: rootURL,
		Depth:   5,
		Pages: []pageDTO{
			{
				URL:        rootURL,
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
			},
		},
	}

	requireReportOutput(t, want, out)
}

func TestSmoke_TerminateAfterLinksCollected(t *testing.T) {
	blockingPageVisited := make(chan struct{})

	blockReq := make(chan struct{})
	defer close(blockReq)

	rootPageContent := []byte(`
	<html>
		<body>
			<a href="/blocking">Blocking link</a>
		</body>
	</html>
	`)

	serverAddr := setupTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case "/":
			w.Header().Set("Content-Type", "text/html")

			w.WriteHeader(200)

			_, err := w.Write(rootPageContent)
			assert.NoError(t, err)
		case "/blocking":
			close(blockingPageVisited)
			<-blockReq
		}
	})

	rootURL := "http://" + serverAddr

	ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		binaryPath,
		"--depth", "5",
		rootURL,
	)

	var (
		out    bytes.Buffer
		errOut bytes.Buffer
	)

	cmd.Stdout = &out
	cmd.Stderr = &errOut

	err := cmd.Start()
	require.NoError(t, err)

	cmdDone := make(chan error)
	go func() {
		cmdDone <- cmd.Wait()
	}()

	select {
	case <-blockingPageVisited:
		err := cmd.Process.Signal(syscall.SIGTERM)
		require.NoError(t, err)
	case <-time.After(time.Second * 5):
		t.Fatal("waited for request too long")
	}

	select {
	case err := <-cmdDone:
		require.NoError(t, err)
	case <-time.After(time.Second * 5):
		t.Fatal("waited for command exit doo long")
	}

	require.Equal(t, 0, cmd.ProcessState.ExitCode())
	require.Empty(t, errOut.String())

	want := reportDTO{
		RootURL: rootURL,
		Depth:   5,
		Pages: []pageDTO{
			{
				URL:        rootURL,
				Depth:      0,
				Status:     "ok",
				HTTPStatus: 200,
			},
		},
	}

	requireReportOutput(t, want, out.String())
}

func TestSmoke_NoRootURL(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
	defer cancel()

	cmd := exec.CommandContext(ctx, binaryPath)

	out, errOut, err := runCommand(cmd)
	require.Error(t, err)

	require.Equal(t, 1, cmd.ProcessState.ExitCode())

	require.Contains(t, out, "USAGE:")
	require.True(t, strings.HasSuffix(out, "\n"))

	require.Contains(t, errOut, incorrectUsageMessagePrefix)
	require.Contains(t, errOut, "url")
	require.True(t, strings.HasSuffix(errOut, "\n"))
}

func TestSmoke_InvalidFlagValue(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		binaryPath,
		"--workers", "-5",
		"http://localhost:1234",
	)

	out, errOut, err := runCommand(cmd)
	require.Error(t, err)

	require.Equal(t, 1, cmd.ProcessState.ExitCode())

	require.Contains(t, out, "USAGE:")
	require.True(t, strings.HasSuffix(out, "\n"))

	require.Contains(t, errOut, incorrectUsageMessagePrefix)
	require.Contains(t, errOut, "workers")
	require.True(t, strings.HasSuffix(errOut, "\n"))
}

func TestSmoke_UnkownFlag(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second*5)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		binaryPath,
		"--unknown-flag",
		"http://localhost:1234",
	)

	out, errOut, err := runCommand(cmd)
	require.Error(t, err)

	require.Equal(t, 1, cmd.ProcessState.ExitCode())

	require.Contains(t, out, "USAGE:")
	require.True(t, strings.HasSuffix(out, "\n"))

	require.Contains(t, errOut, incorrectUsageMessagePrefix)
	require.Contains(t, errOut, "unknown-flag")
	require.True(t, strings.HasSuffix(errOut, "\n"))
}

func TestMain(m *testing.M) {
	tempDir, err := os.MkdirTemp("", "hexlet-go-crawler-*")
	if err != nil {
		log.Fatalf("Failed to create temp dir: %s", err.Error())
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second*5)
	defer cancel()

	bin, err := buildTestingBinary(ctx, tempDir)
	if err != nil {
		log.Fatalf("Failed to build binary: %s", err.Error())
	}

	binaryPath = bin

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

func buildTestingBinary(ctx context.Context, dir string) (string, error) {
	bin := filepath.Join(dir, "bin")
	cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, ".")

	err := cmd.Run()
	if err != nil {
		return "", err
	}

	return bin, nil
}

func runCommand(cmd *exec.Cmd) (string, string, error) {
	var (
		out    bytes.Buffer
		errOut bytes.Buffer
	)

	cmd.Stdout = &out
	cmd.Stderr = &errOut

	err := cmd.Run()

	return out.String(), errOut.String(), err
}

func setupTestServer(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()

	addr := pickFreeAddr(t)

	server := &http.Server{
		Addr:    addr,
		Handler: handler,
	}

	go func() {
		err := server.ListenAndServe()
		assert.ErrorIs(t, err, http.ErrServerClosed)
	}()

	t.Cleanup(func() {
		err := server.Close()
		require.NoError(t, err)
	})

	return addr
}

func pickFreeAddr(t *testing.T) string {
	t.Helper()

	conn, err := net.Listen("tcp", "127.0.0.1:")
	require.NoError(t, err)

	addr := conn.Addr().String()

	require.NoError(t, conn.Close())

	return addr
}

func requireReportOutput(t *testing.T, want reportDTO, out string) {
	t.Helper()

	var got reportDTO

	err := json.Unmarshal([]byte(out), &got)
	require.NoError(t, err)

	require.Equal(t, want, got)

	require.True(t, strings.HasSuffix(out, "\n"))
}
