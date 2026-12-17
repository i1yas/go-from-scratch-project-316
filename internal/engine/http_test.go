package engine

import (
	"testing"

	"github.com/stretchr/testify/require"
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
