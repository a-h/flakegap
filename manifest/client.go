package manifest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/a-h/flakegap/store"
)

const maxManifestBytes = 16_000_000

// Client uploads and downloads manifests in a raw file repository or an S3 bucket.
type Client struct {
	// Files makes the requests.
	Files store.Store
}

// NewClient creates a Client that reads and writes manifests with files.
func NewClient(files store.Store) *Client {
	return &Client{
		Files: files,
	}
}

// Put uploads m to u.
func (c *Client) Put(ctx context.Context, u string, m Manifest) (err error) {
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode manifest: %w", err)
	}
	if err = c.Files.Put(ctx, u, "application/json", bytes.NewReader(body)); err != nil {
		return fmt.Errorf("failed to upload manifest: %w", err)
	}
	return nil
}

// Get downloads the manifest at u.
func (c *Client) Get(ctx context.Context, u string) (m Manifest, err error) {
	body, err := c.Files.Get(ctx, u)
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
