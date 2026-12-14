package httpstore

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/a-h/flakegap/netrc"
)

// Store uploads and downloads files in a raw file repository, such as a Nexus raw hosted repository or a Depot
// raw repository, with the credentials in a netrc file.
type Store struct {
	log   *slog.Logger
	netrc netrc.Netrc
	// HTTPClient makes the requests.
	HTTPClient *http.Client
}

// New creates a Store that authenticates with the credentials in n.
func New(log *slog.Logger, n netrc.Netrc) *Store {
	return &Store{
		log:        log,
		netrc:      n,
		HTTPClient: &http.Client{Timeout: 10 * time.Minute},
	}
}

// Put uploads body to u with an HTTP PUT request.
func (s *Store) Put(ctx context.Context, u, contentType string, body io.ReadSeeker) (err error) {
	req, err := s.createRequest(ctx, http.MethodPut, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to upload to %q: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("failed to upload to %q: unexpected status %d", u, resp.StatusCode)
	}
	return nil
}

// Get downloads the file at u. The caller closes body.
func (s *Store) Get(ctx context.Context, u string) (body io.ReadCloser, err error) {
	req, err := s.createRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download %q: %w", u, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, fmt.Errorf("failed to download %q: %w", u, fs.ErrNotExist)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("failed to download %q: unexpected status %d", u, resp.StatusCode)
	}
	return resp.Body, nil
}

// GetSize returns the size of the file at u, from the Content-Length header of an HTTP HEAD request, or -1 if the
// server does not send the header.
func (s *Store) GetSize(ctx context.Context, u string) (size int64, err error) {
	req, err := s.createRequest(ctx, http.MethodHead, u, nil)
	if err != nil {
		return 0, err
	}
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to get the size of %q: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return 0, fmt.Errorf("failed to get the size of %q: %w", u, fs.ErrNotExist)
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("failed to get the size of %q: unexpected status %d", u, resp.StatusCode)
	}
	return resp.ContentLength, nil
}

func (s *Store) createRequest(ctx context.Context, method, u string, body io.Reader) (req *http.Request, err error) {
	parsed, err := url.Parse(u)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", u, err)
	}
	req, err = http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request for %q: %w", u, err)
	}
	credentials, ok := s.netrc.FindCredentials(parsed.Hostname())
	if ok {
		s.log.Debug("Using netrc credentials", slog.String("host", parsed.Hostname()))
		req.SetBasicAuth(credentials.Login, credentials.Password)
	}
	return req, nil
}
