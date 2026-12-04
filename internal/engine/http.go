package engine

import (
	"bytes"
	"io"
	"net/http"
	"strings"
)

func statusText(statusLine string) string {
	digits := 0

	for i, r := range statusLine {
		if r >= '0' && r <= '9' {
			digits++
			continue
		}

		if digits == 0 {
			return normalizeStatusText(statusLine)
		}

		if r == ' ' {
			return normalizeStatusText(statusLine[i+1:])
		}
	}

	return ""
}

func normalizeStatusText(text string) string {
	s := strings.ToLower(text)
	s = strings.TrimSpace(s)

	return s
}

func responseBodySize(resp *http.Response) (int64, error) {
	if resp.ContentLength >= 0 {
		return resp.ContentLength, nil
	}

	if resp.Body == nil {
		return 0, nil
	}

	data, err := io.ReadAll(resp.Body)
	resp.Body.Close() // nolint: errcheck

	if err != nil {
		return 0, err
	}

	// NOTE: restore body
	resp.Body = io.NopCloser(bytes.NewReader(data))

	return int64(len(data)), nil
}

func lastRedirect(resp *http.Response) *http.Response {
	if resp == nil {
		return nil
	}

	current := resp

	for {
		if current.StatusCode >= 300 && current.StatusCode < 400 {
			return current
		}

		current = current.Request.Response

		if current == nil {
			return nil
		}
	}
}

func closeBody(resp *http.Response) {
	if resp != nil {
		resp.Body.Close() // nolint:errcheck
	}
}
