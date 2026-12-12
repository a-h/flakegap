package rawrepository

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/a-h/flakegap/netrc"
)

// Client uploads and downloads files in a raw file repository, such as a Nexus raw hosted repository or a Depot raw
// repository, with the credentials in a netrc file.
type Client struct {
	log   *slog.Logger
	netrc netrc.Netrc
	// HTTPClient makes the requests.
	HTTPClient *http.Client
}

// NewClient creates a Client that authenticates with the credentials in n.
func NewClient(log *slog.Logger, n netrc.Netrc) *Client {
	return &Client{
		log:        log,
		netrc:      n,
		HTTPClient: &http.Client{Timeout: 10 * time.Minute},
	}
}

// Put uploads body to u with an HTTP PUT request.
func (c *Client) Put(ctx context.Context, u, contentType string, body io.Reader) (err error) {
	req, err := c.createRequest(ctx, http.MethodPut, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := c.HTTPClient.Do(req)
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
func (c *Client) Get(ctx context.Context, u string) (body io.ReadCloser, err error) {
	req, err := c.createRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download %q: %w", u, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("failed to download %q: unexpected status %d", u, resp.StatusCode)
	}
	return resp.Body, nil
}

func (c *Client) createRequest(ctx context.Context, method, u string, body io.Reader) (req *http.Request, err error) {
	parsed, err := url.Parse(u)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", u, err)
	}
	req, err = http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request for %q: %w", u, err)
	}
	credentials, ok := c.netrc.FindCredentials(parsed.Hostname())
	if ok {
		c.log.Debug("Using netrc credentials", slog.String("host", parsed.Hostname()))
		req.SetBasicAuth(credentials.Login, credentials.Password)
	}
	return req, nil
}
