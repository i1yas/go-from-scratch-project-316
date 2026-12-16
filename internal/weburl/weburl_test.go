package weburl

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
		err   error
	}{
		{
			name:  "valid http url",
			input: "http://example.com",
			want:  "http://example.com",
		},
		{
			name:  "valid https url",
			input: "https://example.com",
			want:  "https://example.com",
		},
		{
			name:  "valid url without tld",
			input: "http://example",
			want:  "http://example",
		},
		{
			name:  "valid url with path",
			input: "http://example.com/nested/page",
			want:  "http://example.com/nested/page",
		},
		{
			name:  "valid url with query params",
			input: "http://example.com?param=value",
			want:  "http://example.com?param=value",
		},
		{
			name:  "valid url with IP address",
			input: "http://1.2.3.4/page",
			want:  "http://1.2.3.4/page",
		},
		{
			name:  "valid url with port",
			input: "http://localhost:8080/nested/page",
			want:  "http://localhost:8080/nested/page",
		},
		{
			name:  "host normalized",
			input: "http://EXAMPLE.COM",
			want:  "http://example.com",
		},
		{
			name:  "unicode in domain conveted to punycode",
			input: "http://пример.рф/page",
			want:  "http://xn--e1afmkfd.xn--p1ai/page",
		},
		{
			name:  "root trailing slashes omited",
			input: "http://example.com///",
			want:  "http://example.com",
		},
		{
			name:  "non-root trailing slashes omited",
			input: "http://example.com/page///",
			want:  "http://example.com/page",
		},
		{
			name:  "hash omited",
			input: "http://example.com/page#some-section",
			want:  "http://example.com/page",
		},
		{
			name:  "http 80 port omitted",
			input: "http://example.com:80/page",
			want:  "http://example.com/page",
		},
		{
			name:  "https 443 port omitted",
			input: "https://example.com:443/page",
			want:  "https://example.com/page",
		},
		{
			name:  "mismatching port preserved",
			input: "https://example.com:80/page",
			want:  "https://example.com:80/page",
		},
		{
			name:  "failed to parse",
			input: "://example.com",
			err:   ErrFailedToParse,
		},
		{
			name:  "invalid url with unsupported protocol",
			input: "ws://example.com",
			err:   ErrUnsupportedProtocol,
		},
		{
			name:  "invalid url with no host",
			input: "http://",
			err:   ErrMissingHost,
		},
		{
			name:  "failed to convert domain to ASCII",
			input: "http://" + string([]byte{255, 255, 255}),
			err:   ErrFailedToConvertDomainToASCII,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotParsed, err := Parse(tc.input)
			require.ErrorIs(t, err, tc.err)

			if tc.err == nil {
				require.Equal(t, tc.want, gotParsed.String())
			}
		})
	}
}
