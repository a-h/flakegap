package export

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// targetStore is the Nix store that the export copies store paths to.
type targetStore struct {
	// URL is the store URL passed to nix copy, including the compression and signing parameters.
	URL string
	// IsLocal is true for a file:// store, which is archived into a tarball.
	IsLocal bool
}

// newTargetStore creates the target store for rawURL, or for a file:// store at localPath when rawURL is empty.
//
// xz is the default compression for Nix binary caches, so every Nix version and binary cache server supports it.
// Nix compresses with a single thread by default, which takes hours for large closures, so parallel compression is
// enabled. Parameters set in rawURL take precedence.
func newTargetStore(rawURL, localPath, signingKey string) (s targetStore, err error) {
	if rawURL == "" {
		rawURL = (&url.URL{Scheme: "file", Path: localPath}).String()
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return s, fmt.Errorf("invalid target store URL %q: %w", rawURL, err)
	}

	q := u.Query()
	if !q.Has("compression") {
		q.Set("compression", "xz")
	}
	if !q.Has("parallel-compression") {
		q.Set("parallel-compression", "true")
	}
	if signingKey != "" {
		absSigningKey, err := filepath.Abs(signingKey)
		if err != nil {
			return s, fmt.Errorf("failed to resolve signing key path: %w", err)
		}
		q.Set("secret-key", absSigningKey)
	}
	u.RawQuery = q.Encode()
	return targetStore{
		URL:     u.String(),
		IsLocal: u.Scheme == "file",
	}, nil
}

// ExcludeFromSubstituters returns the substituters other than the target store. After an export, the target store
// contains the flake's own packages, so a later export that treats it as a binary cache would leave out the build
// inputs needed to rebuild them.
func (s targetStore) ExcludeFromSubstituters(substituters []string) (filtered []string, err error) {
	target, err := s.removeParameters(s.URL)
	if err != nil {
		return nil, err
	}
	for _, substituter := range substituters {
		location, err := s.removeParameters(substituter)
		if err != nil {
			return nil, err
		}
		if location == target {
			continue
		}
		filtered = append(filtered, substituter)
	}
	return filtered, nil
}

// removeParameters returns rawURL without its query string, fragment, and trailing slashes, so that store URLs that
// only differ in their parameters are equal.
func (s targetStore) removeParameters(rawURL string) (location string, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("invalid store URL %q: %w", rawURL, err)
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String(), nil
}
