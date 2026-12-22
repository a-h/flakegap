package store

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"

	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/store/filestore"
	"github.com/a-h/flakegap/store/httpstore"
	"github.com/a-h/flakegap/store/s3store"
)

// Store reads and writes files at the URLs of one or more schemes.
type Store interface {
	// Put uploads body to u.
	Put(ctx context.Context, u, contentType string, body io.ReadSeeker) error
	// Get downloads the file at u. The caller closes body.
	Get(ctx context.Context, u string) (body io.ReadCloser, err error)
	// GetSize returns the size of the file at u without downloading it, or -1 if the size is unknown. A missing file
	// returns an error that wraps fs.ErrNotExist.
	GetSize(ctx context.Context, u string) (size int64, err error)
}

// New returns the Store for the scheme of u: an httpstore.Store for http:// and https://, which authenticates with
// the credentials in n, an s3store.Store for s3://, or a filestore.Store for file://.
func New(ctx context.Context, log *slog.Logger, n netrc.Netrc, u string) (store Store, err error) {
	parsed, err := url.Parse(u)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", u, err)
	}
	switch parsed.Scheme {
	case "http", "https":
		return httpstore.New(log, n), nil
	case "s3":
		return s3store.New(ctx, log, u)
	case "file":
		return filestore.New(), nil
	}
	return nil, fmt.Errorf("invalid URL %q: the scheme must be http, https, s3, or file", u)
}

// ValidateURL returns an error if u is not a URL that a Client can upload to and download from.
func ValidateURL(u string) (err error) {
	parsed, err := url.Parse(u)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", u, err)
	}
	switch parsed.Scheme {
	case "http", "https":
		return nil
	case "s3":
		l, err := s3store.ParseLocation(u)
		if err != nil {
			return err
		}
		if l.Key == "" {
			return fmt.Errorf("invalid URL %q: missing object key", u)
		}
		return nil
	case "file":
		_, err = filestore.ConvertURLToPath(u)
		return err
	}
	return fmt.Errorf("invalid URL %q: the scheme must be http, https, s3, or file", u)
}

// ResolveSiblingURL returns the URL of the file called name in the same directory as the file at u. The query
// string of u is kept, because the parameters of an s3:// URL apply to every file in the bucket.
func ResolveSiblingURL(u, name string) (sibling string, err error) {
	base, err := url.Parse(u)
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %w", u, err)
	}
	resolved := base.ResolveReference(&url.URL{Path: name})
	resolved.RawQuery = base.RawQuery
	return resolved.String(), nil
}

// ResolveStoreFileURL returns the URL of the file at the relative path name in the Nix binary cache store at
// storeURL, e.g. <hash>.narinfo or nar/<hash>.nar.xz. The parameters of an s3:// store URL are kept, because they
// hold the connection settings. The parameters of other store URLs, such as secret-key, are Nix settings, so they
// are removed.
func ResolveStoreFileURL(storeURL, name string) (u string, err error) {
	parsed, err := url.Parse(storeURL)
	if err != nil {
		return "", fmt.Errorf("invalid store URL %q: %w", storeURL, err)
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/") + "/" + name
	parsed.RawPath = ""
	if parsed.Scheme != "s3" {
		parsed.RawQuery = ""
	}
	return parsed.String(), nil
}

// SetCompressionDefaults returns storeURL with xz compression and parallel compression turned on, unless its
// parameters already set them. xz is the default compression for Nix binary caches, so every Nix version and binary
// cache server supports it. Nix compresses with a single thread by default, which takes hours for large closures.
func SetCompressionDefaults(storeURL string) (u string, err error) {
	parsed, err := url.Parse(storeURL)
	if err != nil {
		return "", fmt.Errorf("invalid store URL %q: %w", storeURL, err)
	}
	q := parsed.Query()
	if !q.Has("compression") {
		q.Set("compression", "xz")
	}
	if !q.Has("parallel-compression") {
		q.Set("parallel-compression", "true")
	}
	parsed.RawQuery = q.Encode()
	return parsed.String(), nil
}
