package manifest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/rawrepository"
)

const maxManifestBytes = 16_000_000

// Client uploads and downloads manifests in a raw file repository.
type Client struct {
	// Repository makes the requests.
	Repository *rawrepository.Client
}

// NewClient creates a Client that authenticates with the credentials in n.
func NewClient(log *slog.Logger, n netrc.Netrc) *Client {
	return &Client{
		Repository: rawrepository.NewClient(log, n),
	}
}

// Put uploads m to u with an HTTP PUT request.
func (c *Client) Put(ctx context.Context, u string, m Manifest) (err error) {
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode manifest: %w", err)
	}
	if err = c.Repository.Put(ctx, u, "application/json", bytes.NewReader(body)); err != nil {
		return fmt.Errorf("failed to upload manifest: %w", err)
	}
	return nil
}

// Get downloads the manifest at u.
func (c *Client) Get(ctx context.Context, u string) (m Manifest, err error) {
	body, err := c.Repository.Get(ctx, u)
	if err != nil {
		return m, fmt.Errorf("failed to download manifest: %w", err)
	}
	defer body.Close()
	if err = json.NewDecoder(&io.LimitedReader{R: body, N: maxManifestBytes}).Decode(&m); err != nil {
		return m, fmt.Errorf("failed to decode manifest from %q: %w", u, err)
	}
	if m.Source == "" {
		return m, fmt.Errorf("manifest from %q has no source store path", u)
	}
	return m, nil
}
