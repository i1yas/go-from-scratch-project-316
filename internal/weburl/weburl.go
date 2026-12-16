package weburl

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/idna"
)

var (
	ErrFailedToParse                = errors.New("failed to parse")
	ErrFailedToConvertDomainToASCII = errors.New("failed to convert domain to ASCII")
	ErrUnsupportedProtocol          = errors.New("unsupported protocol")
	ErrMissingHost                  = errors.New("missing host")
)

// Parse parses, validates and noramlizes raw URL
func Parse(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFailedToParse, err)
	}

	return FromURL(parsed)
}

// FromURL validates and normalizes parsed URL
func FromURL(u *url.URL) (*url.URL, error) {
	result := cloneURL(u)

	err := normalizeURL(result)
	if err != nil {
		return nil, err
	}

	err = validateURL(result)
	if err != nil {
		return nil, err
	}

	return result, nil
}

var schemeToDefaultPort = map[string]string{
	"http":  "80",
	"https": "443",
}

// PortOrFallback returns specified port or fallback port for http and https urls
func PortOrFallback(u *url.URL) string {
	port := u.Port()
	if port != "" {
		return port
	}

	return schemeToDefaultPort[u.Scheme]
}

var idnaProfile = idna.New(
	// NOTE: convert alternative unicode characters, reject unsupported characters (UTS #46, IETF/STD 3)
	idna.MapForLookup(),
	idna.Transitional(false),
	// NOTE: validate bidirectional scripts, applied to text that contains characters from right-to-left scripts
	idna.BidiRule(),
)

func normalizeURL(u *url.URL) error {
	u.Host = strings.ToLower(u.Host)

	u.Path = strings.TrimRight(u.Path, "/")

	u.Fragment = ""
	u.RawFragment = ""

	hostname, err := idnaProfile.ToASCII(u.Hostname())
	if err != nil {
		return fmt.Errorf("%w: %w", ErrFailedToConvertDomainToASCII, err)
	}

	host := hostname
	if u.Port() != "" {
		host += ":" + u.Port()
	}

	u.Host = host

	omitDefaultPort(u)

	return nil
}

func omitDefaultPort(u *url.URL) {
	port := u.Port()

	if port == "" {
		return
	}

	if port == schemeToDefaultPort[u.Scheme] {
		u.Host = u.Hostname()
	}
}

func validateURL(u *url.URL) error {
	switch u.Scheme {
	case "http", "https":
		break
	default:
		return fmt.Errorf("%w '%s'", ErrUnsupportedProtocol, u.Scheme)
	}

	if u.Host == "" {
		return ErrMissingHost
	}

	return nil
}

// NOTE: exact copy of [url.Clone] from go 1.27
func cloneURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}

	uc := new(*u)
	if u.User != nil {
		uc.User = new(*u.User)
	}

	return uc
}
