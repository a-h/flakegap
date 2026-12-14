package binarycacheimporter

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"

	"github.com/a-h/flakegap/manifest"
	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/store"
)

// Importer imports an export from a remote binary cache. By default, Nix checks the signature of each path, so the
// key that signed the export must be in trusted-public-keys.
type Importer struct {
	log         *slog.Logger
	storeURL    string
	manifestURL string
	codePath    string
	checkSigs   bool
	// Files downloads the manifest.
	Files store.Store
}

// New creates an Importer that copies the store paths listed in the manifest at manifestURL from the binary cache at
// storeURL, and copies the source code to codePath. Downloads from http:// and https:// manifest URLs read
// credentials from netrcFile, which is Nix's netrc-file setting. A missing netrc file is treated as an empty one. When checkSigs is false, paths are accepted without
// a trusted signature, which requires a trusted user.
func New(ctx context.Context, log *slog.Logger, storeURL, manifestURL, codePath, netrcFile string, checkSigs bool) (importer Importer, err error) {
	n, err := netrc.ParseFile(netrcFile)
	if err != nil {
		return importer, fmt.Errorf("failed to read Nix netrc file %q: %w", netrcFile, err)
	}
	files, err := store.New(ctx, log, n, manifestURL)
	if err != nil {
		return importer, err
	}
	return Importer{
		log:         log,
		storeURL:    storeURL,
		manifestURL: manifestURL,
		codePath:    codePath,
		checkSigs:   checkSigs,
		Files:       files,
	}, nil
}

// Import downloads the manifest, copies the source code and the outputs listed in it to the local Nix store, and
// copies the source code to the code path.
func (importer Importer) Import(ctx context.Context) (err error) {
	_, err = os.Stat(importer.codePath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("failed to check code path %q: %w", importer.codePath, err)
	default:
		return fmt.Errorf("code path %q already exists", importer.codePath)
	}

	importer.log.Info("Downloading manifest", slog.String("url", importer.manifestURL))
	m, err := manifest.NewClient(importer.Files).Get(ctx, importer.manifestURL)
	if err != nil {
		return err
	}
	importer.log.Info("Downloaded manifest", slog.String("source", m.Source), slog.Int("outputs", len(m.Outputs)), slog.String("publicKey", m.PublicKey))

	paths := m.ListStorePaths()
	importer.log.Info("Copying paths to the Nix store", slog.String("from", importer.storeURL), slog.Int("paths", len(paths)))
	// nix copy --from https://nexus.example.com/repository/nix <paths>
	if err = nixcmd.CopyFrom(os.Stdout, os.Stderr, "", importer.storeURL, importer.checkSigs, paths...); err != nil {
		return fmt.Errorf("failed to copy paths from %q: %w", importer.storeURL, err)
	}

	importer.log.Info("Copying source code", slog.String("source", m.Source), slog.String("codePath", importer.codePath))
	if err = os.CopyFS(importer.codePath, os.DirFS(m.Source)); err != nil {
		return fmt.Errorf("failed to copy source code to %q: %w", importer.codePath, err)
	}
	return nil
}
