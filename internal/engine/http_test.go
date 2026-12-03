package engine

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	tu "code/internal/testutils"
)

func TestStatusText(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "status ok",
			input: "200 OK",
			want:  "ok",
		},
		{
			name:  "status not found",
			input: "200 Not Found",
			want:  "not found",
		},
		{
			name:  "status internal server error",
			input: "500 Internal Server Error",
			want:  "internal server error",
		},
		{
			name:  "status with custom text",
			input: "400 Custom Text",
			want:  "custom text",
		},
		{
			name:  "custom line with spaces",
			input: "400    Custom Text   ",
			want:  "custom text",
		},
		{
			name:  "no text",
			input: "400",
			want:  "",
		},
		{
			name:  "line with no status code",
			input: "Custom text",
			want:  "custom text",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := statusText(tc.input)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestLastRedirect(t *testing.T) {
	t.Run("one redirect", func(t *testing.T) {
		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://test.com/home", http.StatusFound)
			}},
			"/home": {Status: 200, Body: []byte("TARGET")},
		}, nil)

		resp, err := server.Client.Get("http://test.com")
		require.NoError(t, err)

		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		require.Equal(t, "TARGET", string(data))

		rd := lastRedirect(resp)
		require.NotNil(t, rd)

		require.Equal(t, 302, rd.StatusCode)
		require.Equal(t, "http://test.com/home", rd.Header.Get("Location"))
		require.Equal(t, "http://test.com", rd.Request.URL.String())
	})

	t.Run("two redirects", func(t *testing.T) {
		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://test.com/home", http.StatusFound)
			}},
			"/home": {Fn: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://test.com/new-home", http.StatusMovedPermanently)
			}},
			"/new-home": {Status: 200, Body: []byte("TARGET")},
		}, nil)

		resp, err := server.Client.Get("http://test.com")
		require.NoError(t, err)

		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		require.Equal(t, "TARGET", string(data))

		rd := lastRedirect(resp)
		require.NotNil(t, rd)

		require.Equal(t, 301, rd.StatusCode)
		require.Equal(t, "http://test.com/new-home", rd.Header.Get("Location"))
	})

	t.Run("no redirect", func(t *testing.T) {
		server := tu.SetupTestServer(t, "test.com", map[string]tu.TestServerRoute{
			"/": {Status: 200, Body: []byte("TARGET")},
		}, nil)

		resp, err := server.Client.Get("http://test.com")
		require.NoError(t, err)

		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		require.Equal(t, "TARGET", string(data))

		rd := lastRedirect(resp)
		require.Nil(t, rd)
	})
}
