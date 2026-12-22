package manifest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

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

// writeCheckName is the name of the file that CheckAccess writes next to the manifest.
const writeCheckName = "flakegap-write-check.txt"

const writeCheckContents = "flakegap writes this file before it copies store paths, to check that it can write the manifest.\n"

// CheckAccess writes a file to the directory of the manifest URL u, and reads it back, so that missing credentials
// or permissions are found before store paths are copied, instead of when the manifest is uploaded at the end. The
// file is replaced by each check, and is not removed, because the credentials may not allow deletes.
func (c *Client) CheckAccess(ctx context.Context, u string) (err error) {
	checkURL, err := store.ResolveSiblingURL(u, writeCheckName)
	if err != nil {
		return err
	}
	if err = c.Files.Put(ctx, checkURL, "text/plain", strings.NewReader(writeCheckContents)); err != nil {
		return fmt.Errorf("failed to write to the directory of the manifest URL: %w", err)
	}
	body, err := c.Files.Get(ctx, checkURL)
	if err != nil {
		return fmt.Errorf("failed to read from the directory of the manifest URL: %w", err)
	}
	defer body.Close()
	contents, err := io.ReadAll(io.LimitReader(body, int64(len(writeCheckContents))+1))
	if err != nil {
		return fmt.Errorf("failed to read %q: %w", checkURL, err)
	}
	if string(contents) != writeCheckContents {
		return fmt.Errorf("the file written to %q was not read back unchanged", checkURL)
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
