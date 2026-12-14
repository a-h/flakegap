package importcmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/a-h/flakegap/importcmd/internal/archiveimporter"
	"github.com/a-h/flakegap/importcmd/internal/binarycacheimporter"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/store"
)

type Args struct {
	// ImportFileName is the path to the `nix-export.tar.gz` file created by the export command.
	ImportFileName string
	// TemporaryPath to export the files to.
	TemporaryPath string
	// From is the URL of the binary cache that an export was uploaded to. When set, the import downloads the
	// manifest at ManifestURL instead of extracting ImportFileName.
	From string
	// ManifestURL is the http://, https://, s3://, or file:// URL of the manifest uploaded by the export.
	ManifestURL string
	// CodePath is the directory to copy the flake's source code to in an import from a binary cache.
	CodePath string
	// NoCheckSigs accepts paths from the binary cache set by From that are not signed by a key in
	// trusted-public-keys. It requires a trusted user.
	NoCheckSigs bool
	// Help shows usage and quits.
	Help bool
}

func (a Args) Validate() error {
	var errs []error
	if a.From == "" && a.ImportFileName == "" {
		errs = append(errs, fmt.Errorf("import-filename is required"))
	}
	if a.From != "" && a.ManifestURL == "" {
		errs = append(errs, fmt.Errorf("manifest-url is required when from is set"))
	}
	if a.ManifestURL != "" {
		if err := store.ValidateURL(a.ManifestURL); err != nil {
			errs = append(errs, fmt.Errorf("invalid manifest-url: %w", err))
		}
	}
	if a.From != "" && a.CodePath == "" {
		errs = append(errs, fmt.Errorf("code-path is required when from is set"))
	}
	if a.From == "" && a.NoCheckSigs {
		errs = append(errs, fmt.Errorf("no-check-sigs requires from, because a tarball import does not check signatures"))
	}
	return errors.Join(errs...)
}

func getTemporaryPath(log *slog.Logger, current string) (updated string) {
	if current != "" {
		return current
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	log.Warn("Home directory not found, using system temp directory which may be too small for large builds.")
	return ""
}

// importer copies an export to the local Nix store.
type importer interface {
	Import(ctx context.Context) error
}

func Run(ctx context.Context, log *slog.Logger, args Args) (err error) {
	if err = args.Validate(); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}

	// An import is either from a tarball, or from the remote binary cache set by -from.
	var selectedImporter importer = archiveimporter.New(log, args.ImportFileName, getTemporaryPath(log, args.TemporaryPath))
	if args.From != "" {
		config, err := nixcmd.GetConfig(os.Stdout, os.Stderr)
		if err != nil {
			return fmt.Errorf("failed to get Nix configuration: %w", err)
		}
		selectedImporter, err = binarycacheimporter.New(ctx, log, args.From, args.ManifestURL, args.CodePath, config.NetrcFile, !args.NoCheckSigs)
		if err != nil {
			return err
		}
	}
	return selectedImporter.Import(ctx)
}
