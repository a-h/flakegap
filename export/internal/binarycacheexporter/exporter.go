package binarycacheexporter

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"

	"github.com/a-h/flakegap/manifest"
	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/rawrepository"
)

// Exporter completes an export to a remote binary cache. The flake outputs and build inputs are already in the
// binary cache, so it copies the flake's source code and flakegap to the binary cache, and uploads a manifest that
// lists their store paths and the store paths of each flake output, so that an import can find them. The flakegap
// binary and the Nix installer are uploaded next to the manifest, so that they can be downloaded without Nix.
type Exporter struct {
	log               *slog.Logger
	codeDir           string
	sourceDir         string
	refs              []string
	flakegapStorePath string
	setupFiles        []string
	storeURL          string
	manifestURL       string
	signingKey        string
	netrcFile         string
}

// New creates an Exporter. sourceDir is the copy of the flake's source code to export. refs are the flake outputs,
// which are evaluated in codeDir. flakegapStorePath is the store path of flakegap for the target system, and
// setupFiles are the paths of the flakegap binary and the Nix installer. Both are empty if the export does not
// include them. signingKey is the path of the key that the binary cache store at storeURL signs paths with, or empty.
// Uploads to the raw repository read credentials from netrcFile.
func New(log *slog.Logger, codeDir, sourceDir string, refs []string, flakegapStorePath string, setupFiles []string, storeURL, manifestURL, signingKey, netrcFile string) Exporter {
	return Exporter{
		log:               log,
		codeDir:           codeDir,
		sourceDir:         sourceDir,
		refs:              refs,
		flakegapStorePath: flakegapStorePath,
		setupFiles:        setupFiles,
		storeURL:          storeURL,
		manifestURL:       manifestURL,
		signingKey:        signingKey,
		netrcFile:         netrcFile,
	}
}

// Export copies the source code and flakegap to the binary cache, uploads the flakegap binary and the Nix installer,
// and uploads the manifest.
func (exporter Exporter) Export(ctx context.Context) (err error) {
	exporter.log.Info("Copying source code to target", slog.String("target", exporter.storeURL))
	// nix-store --add ./source
	sourcePath, err := nixcmd.AddPathToStore(os.Stdout, os.Stderr, exporter.sourceDir)
	if err != nil {
		return fmt.Errorf("failed to add source code to the Nix store: %w", err)
	}
	// nix copy --to https://nexus.example.com/repository/nix /nix/store/<hash>-source
	if err = nixcmd.CopyTo(os.Stdout, os.Stderr, exporter.codeDir, exporter.storeURL, false, sourcePath); err != nil {
		return fmt.Errorf("failed to copy source code to %q: %w", exporter.storeURL, err)
	}

	if exporter.flakegapStorePath != "" {
		exporter.log.Info("Copying flakegap to target", slog.String("target", exporter.storeURL))
		if err = nixcmd.CopyTo(os.Stdout, os.Stderr, exporter.codeDir, exporter.storeURL, false, exporter.flakegapStorePath); err != nil {
			return fmt.Errorf("failed to copy flakegap to %q: %w", exporter.storeURL, err)
		}
	}

	refToOutputs := make(map[string][]string, len(exporter.refs))
	for _, ref := range exporter.refs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// nix path-info .#packages.x86_64-linux.default
		refToOutputs[ref], err = nixcmd.PathInfo(os.Stdout, os.Stderr, exporter.codeDir, false, false, ref)
		if err != nil {
			return fmt.Errorf("failed to get the store paths of %q: %w", ref, err)
		}
	}
	var publicKey string
	if exporter.signingKey != "" {
		publicKey, err = nixcmd.ConvertSecretKeyToPublic(os.Stdout, os.Stderr, exporter.signingKey)
		if err != nil {
			return fmt.Errorf("failed to get public key: %w", err)
		}
	}
	m := manifest.New(sourcePath, refToOutputs, exporter.flakegapStorePath, publicKey)

	n, err := netrc.ParseFile(exporter.netrcFile)
	if err != nil {
		return fmt.Errorf("failed to read Nix netrc file %q: %w", exporter.netrcFile, err)
	}
	repository := rawrepository.NewClient(exporter.log, n)
	for _, file := range exporter.setupFiles {
		if err = exporter.uploadFile(ctx, repository, file); err != nil {
			return err
		}
	}
	exporter.log.Info("Uploading manifest", slog.String("url", exporter.manifestURL), slog.String("source", m.Source), slog.String("publicKey", m.PublicKey))
	return manifest.NewClient(exporter.log, n).Put(ctx, exporter.manifestURL, m)
}

// uploadFile uploads the file at path to the directory of the manifest URL.
func (exporter Exporter) uploadFile(ctx context.Context, repository *rawrepository.Client, path string) (err error) {
	base, err := url.Parse(exporter.manifestURL)
	if err != nil {
		return fmt.Errorf("invalid manifest URL %q: %w", exporter.manifestURL, err)
	}
	u := base.ResolveReference(&url.URL{Path: filepath.Base(path)}).String()
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open %q: %w", path, err)
	}
	defer f.Close()
	exporter.log.Info("Uploading file", slog.String("url", u))
	return repository.Put(ctx, u, "application/octet-stream", f)
}
