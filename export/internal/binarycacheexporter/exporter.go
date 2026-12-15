package binarycacheexporter

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h/flakegap/export/internal/exported"
	"github.com/a-h/flakegap/manifest"
	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/store"
)

// Exporter completes an export to a remote binary cache. The flake outputs and build inputs are already in the
// binary cache, so it copies the flake's source code and flakegap to the binary cache, and uploads a manifest that
// lists their store paths and the store paths of each flake output, so that an import can find them. The flakegap
// binary and the Nix installer are uploaded next to the manifest, so that they can be downloaded without Nix.
type Exporter struct {
	log         *slog.Logger
	codeDir     string
	sourceDir   string
	storeURL    string
	manifestURL string
	signingKey  string
	// Files uploads the manifest and the files next to it.
	Files store.Store
}

// New creates an Exporter. sourceDir is the copy of the flake's source code to export, and flake outputs are
// evaluated in codeDir. signingKey is the path of the key that the binary cache store at storeURL signs paths with,
// or empty. Uploads to http:// and https:// manifest URLs read credentials from netrcFile, which is Nix's netrc-file
// setting. A missing netrc file is treated as an empty one, so requests are sent without credentials.
func New(ctx context.Context, log *slog.Logger, codeDir, sourceDir, storeURL, manifestURL, signingKey, netrcFile string) (exporter Exporter, err error) {
	n, err := netrc.ParseFile(netrcFile)
	if err != nil {
		return exporter, fmt.Errorf("failed to read Nix netrc file %q: %w", netrcFile, err)
	}
	files, err := store.New(ctx, log, n, manifestURL)
	if err != nil {
		return exporter, err
	}
	return Exporter{
		log:         log,
		codeDir:     codeDir,
		sourceDir:   sourceDir,
		storeURL:    storeURL,
		manifestURL: manifestURL,
		signingKey:  signingKey,
		Files:       files,
	}, nil
}

// writeCheckName is the name of the file that CheckAccess writes next to the manifest.
const writeCheckName = "flakegap-write-check.txt"

const writeCheckContents = "flakegap writes this file before an export, to check that it can write the manifest.\n"

// CheckAccess writes a file to the directory of the manifest URL, and reads it back, so that missing credentials or
// permissions are found before the export, instead of when the manifest is uploaded at the end. The file is
// replaced by each export, and is not removed, because the credentials may not allow deletes.
func (exporter Exporter) CheckAccess(ctx context.Context) (err error) {
	exporter.log.Info("Checking access to the manifest URL", slog.String("url", exporter.manifestURL))
	u, err := store.ResolveSiblingURL(exporter.manifestURL, writeCheckName)
	if err != nil {
		return err
	}
	if err = exporter.Files.Put(ctx, u, "text/plain", strings.NewReader(writeCheckContents)); err != nil {
		return fmt.Errorf("failed to write to the directory of the manifest URL: %w", err)
	}
	body, err := exporter.Files.Get(ctx, u)
	if err != nil {
		return fmt.Errorf("failed to read from the directory of the manifest URL: %w", err)
	}
	defer body.Close()
	contents, err := io.ReadAll(io.LimitReader(body, int64(len(writeCheckContents))+1))
	if err != nil {
		return fmt.Errorf("failed to read %q: %w", u, err)
	}
	if string(contents) != writeCheckContents {
		return fmt.Errorf("the file written to %q was not read back unchanged", u)
	}
	return nil
}

// Export copies the source code and flakegap to the binary cache, uploads the flakegap binary and the Nix installer
// next to the manifest, uploads the SBOMs to the sbom directory next to the manifest, and uploads the manifest. The
// flake outputs and build inputs in c are already in the binary cache.
func (exporter Exporter) Export(ctx context.Context, c exported.Contents) (err error) {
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

	if c.FlakegapStorePath != "" {
		exporter.log.Info("Copying flakegap to target", slog.String("target", exporter.storeURL))
		if err = nixcmd.CopyTo(os.Stdout, os.Stderr, exporter.codeDir, exporter.storeURL, false, c.FlakegapStorePath); err != nil {
			return fmt.Errorf("failed to copy flakegap to %q: %w", exporter.storeURL, err)
		}
	}

	refToOutputs := make(map[string][]string, len(c.Refs))
	for _, ref := range c.Refs {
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
	// nix path-info --recursive /nix/store/<hash>-source /nix/store/<hash>-flakegap
	addedRoots := slices.DeleteFunc([]string{sourcePath, c.FlakegapStorePath}, func(p string) bool { return p == "" })
	addedPaths, err := nixcmd.PathInfo(os.Stdout, os.Stderr, exporter.codeDir, true, false, addedRoots...)
	if err != nil {
		return fmt.Errorf("failed to list the store paths of the source code and flakegap: %w", err)
	}
	for _, file := range c.SetupFiles {
		if err = exporter.uploadFile(ctx, file, filepath.Base(file)); err != nil {
			return err
		}
	}
	var sboms []string
	for _, file := range c.SBOMs {
		name := path.Join("sbom", filepath.Base(file))
		if err = exporter.uploadFile(ctx, file, name); err != nil {
			return err
		}
		sboms = append(sboms, name)
	}
	m := manifest.New(sourcePath, refToOutputs, c.FlakegapStorePath, publicKey, append(slices.Clone(c.Paths), addedPaths...), sboms)

	exporter.log.Info("Uploading manifest", slog.String("url", exporter.manifestURL), slog.String("source", m.Source), slog.String("publicKey", m.PublicKey))
	return manifest.NewClient(exporter.Files).Put(ctx, exporter.manifestURL, m)
}

// uploadFile uploads the file at filePath to name, relative to the directory of the manifest URL.
func (exporter Exporter) uploadFile(ctx context.Context, filePath, name string) (err error) {
	u, err := store.ResolveSiblingURL(exporter.manifestURL, name)
	if err != nil {
		return err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open %q: %w", filePath, err)
	}
	defer f.Close()
	exporter.log.Info("Uploading file", slog.String("url", u))
	return exporter.Files.Put(ctx, u, "application/octet-stream", f)
}
