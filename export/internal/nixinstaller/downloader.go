package nixinstaller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/rawrepository"
)

const maxChecksumBytes = 1_000

// Downloader downloads the Nix installer tarball for a system.
type Downloader struct {
	log *slog.Logger
	// Repository makes the requests.
	Repository *rawrepository.Client
	// ReleasesURL is the base URL of the Nix releases.
	ReleasesURL string
}

// NewDownloader creates a Downloader that downloads the Nix installer from releases.nixos.org.
func NewDownloader(log *slog.Logger) *Downloader {
	return &Downloader{
		log:         log,
		Repository:  rawrepository.NewClient(log, netrc.Netrc{}),
		ReleasesURL: "https://releases.nixos.org/nix",
	}
}

// Download downloads the installer of version of Nix for system to dir, and checks it against the SHA-256 checksum
// published with it.
func (d *Downloader) Download(ctx context.Context, version, system, dir string) (path string, err error) {
	name := fmt.Sprintf("nix-%s-%s.tar.xz", version, system)
	u, err := url.JoinPath(d.ReleasesURL, "nix-"+version, name)
	if err != nil {
		return "", fmt.Errorf("invalid Nix releases URL %q: %w", d.ReleasesURL, err)
	}
	checksumURL, err := url.JoinPath(d.ReleasesURL, "nix-"+version, name+".sha256")
	if err != nil {
		return "", fmt.Errorf("invalid Nix releases URL %q: %w", d.ReleasesURL, err)
	}
	d.log.Info("Downloading Nix installer", slog.String("url", u))

	checksumBody, err := d.Repository.Get(ctx, checksumURL)
	if err != nil {
		return "", err
	}
	defer checksumBody.Close()
	checksum, err := io.ReadAll(&io.LimitedReader{R: checksumBody, N: maxChecksumBytes})
	if err != nil {
		return "", fmt.Errorf("failed to read checksum of %q: %w", u, err)
	}
	expected := strings.TrimSpace(string(checksum))

	body, err := d.Repository.Get(ctx, u)
	if err != nil {
		return "", err
	}
	defer body.Close()
	path = filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("failed to create %q: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(io.MultiWriter(f, h), body); err != nil {
		return "", fmt.Errorf("failed to download %q: %w", u, err)
	}
	if actual := hex.EncodeToString(h.Sum(nil)); actual != expected {
		return "", fmt.Errorf("checksum of %q is %q, expected %q", u, actual, expected)
	}
	return path, nil
}
