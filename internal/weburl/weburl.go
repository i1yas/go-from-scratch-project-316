package weburl

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var (
	ErrFailedToParse       = errors.New("failed to parse")
	ErrFailedToNormazlie   = errors.New("failed to normalize")
	ErrUnsupportedProtocol = errors.New("unsupported protocol")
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

func normalizeURL(u *url.URL) error {
	u.Host = strings.ToLower(u.Host)

	u.Path = strings.TrimRight(u.Path, "/")

	u.Fragment = ""
	u.RawFragment = ""

	return nil
}

func validateURL(u *url.URL) error {
	switch u.Scheme {
	case "http", "https":
		break
	default:
		return fmt.Errorf("%w '%s'", ErrUnsupportedProtocol, u.Scheme)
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
