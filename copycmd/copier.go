package copycmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/a-h/flakegap/manifest"
	"github.com/a-h/flakegap/store"
)

// Copier copies an export from one binary cache and manifest URL to another. It copies the store paths listed in
// the manifest, the files next to the manifest, such as the flakegap binary and the SBOMs, and then the manifest.
type Copier struct {
	log             *slog.Logger
	fromStoreURL    string
	fromManifestURL string
	toStoreURL      string
	toManifestURL   string
	fromFiles       store.Store
	toFiles         store.Store
	copyStorePaths  func(stdout, stderr io.Writer, sourceStore, targetStore string, paths []string) error
}

// NewCopier creates a Copier that copies the export with the manifest at fromManifestURL, read with fromFiles,
// from the Nix store at fromStoreURL to the Nix store at toStoreURL with copyStorePaths, and to the manifest URL
// toManifestURL, written with toFiles.
func NewCopier(log *slog.Logger, fromFiles, toFiles store.Store, copyStorePaths func(stdout, stderr io.Writer, sourceStore, targetStore string, paths []string) error, fromStoreURL, fromManifestURL, toStoreURL, toManifestURL string) *Copier {
	return &Copier{
		log:             log,
		fromStoreURL:    fromStoreURL,
		fromManifestURL: fromManifestURL,
		toStoreURL:      toStoreURL,
		toManifestURL:   toManifestURL,
		fromFiles:       fromFiles,
		toFiles:         toFiles,
		copyStorePaths:  copyStorePaths,
	}
}

// Copy copies the export. The manifest is uploaded last, so that an import from the destination does not find a
// manifest that lists store paths that have not been copied yet.
func (c *Copier) Copy(ctx context.Context) (err error) {
	c.log.Info("Downloading manifest", slog.String("url", c.fromManifestURL))
	m, err := manifest.NewClient(c.fromFiles).Get(ctx, c.fromManifestURL)
	if err != nil {
		return err
	}
	names, err := m.ListFiles()
	if err != nil {
		return err
	}
	if len(m.Paths) == 0 {
		c.log.Warn("The manifest was written by an earlier version of flakegap, and does not list every store path, so only the source code, outputs, and flakegap are copied with their runtime closures")
	}
	if m.Flakegap != "" && len(m.SetupFiles) == 0 {
		c.log.Warn("The manifest was written by an earlier version of flakegap, and does not list the flakegap binary and the Nix installer, so they are not copied")
	}

	c.log.Info("Checking access to the manifest URL", slog.String("url", c.toManifestURL))
	if err = manifest.NewClient(c.toFiles).CheckAccess(ctx, c.toManifestURL); err != nil {
		return err
	}

	storePaths := m.ListAllStorePaths()
	c.log.Info("Copying store paths", slog.String("from", c.fromStoreURL), slog.String("to", c.toStoreURL), slog.Int("paths", len(storePaths)))
	// nix copy --from https://depot.example.com/nix --to https://nexus.example.com/repository/nix --stdin
	if err = c.copyStorePaths(os.Stdout, os.Stderr, c.fromStoreURL, c.toStoreURL, storePaths); err != nil {
		return fmt.Errorf("failed to copy store paths from %q to %q: %w", c.fromStoreURL, c.toStoreURL, err)
	}

	for _, name := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fromURL, err := store.ResolveSiblingURL(c.fromManifestURL, name)
		if err != nil {
			return err
		}
		toURL, err := store.ResolveSiblingURL(c.toManifestURL, name)
		if err != nil {
			return err
		}
		c.log.Info("Copying file", slog.String("from", fromURL), slog.String("to", toURL))
		if err = c.copyFile(ctx, fromURL, toURL, "application/octet-stream"); err != nil {
			return err
		}
	}

	// The manifest is copied unchanged, so that fields added by a later version of flakegap are kept.
	c.log.Info("Copying manifest", slog.String("from", c.fromManifestURL), slog.String("to", c.toManifestURL))
	return c.copyFile(ctx, c.fromManifestURL, c.toManifestURL, "application/json")
}

// copyFile downloads the file at fromURL to a temporary file, because an upload needs a body that it can seek, and
// uploads it to toURL.
func (c *Copier) copyFile(ctx context.Context, fromURL, toURL, contentType string) (err error) {
	body, err := c.fromFiles.Get(ctx, fromURL)
	if err != nil {
		return fmt.Errorf("failed to download %q: %w", fromURL, err)
	}
	defer body.Close()
	f, err := os.CreateTemp("", "flakegap-copy-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	defer func() {
		err = errors.Join(err, f.Close(), os.Remove(f.Name()))
	}()
	if _, err = io.Copy(f, body); err != nil {
		return fmt.Errorf("failed to download %q: %w", fromURL, err)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to read temporary file: %w", err)
	}

	if err = c.toFiles.Put(ctx, toURL, contentType, f); err != nil {
		return fmt.Errorf("failed to upload %q: %w", toURL, err)
	}
	return nil
}
