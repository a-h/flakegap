package copycmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/store"
)

type Args struct {
	// From is the URL of the binary cache to copy the export from.
	From string
	// FromManifestURL is the http://, https://, s3://, or file:// URL of the manifest of the export to copy.
	FromManifestURL string
	// To is the URL of the binary cache to copy the export to.
	To string
	// ToManifestURL is the http://, https://, s3://, or file:// URL to upload the manifest to.
	ToManifestURL string
	// Help shows usage and quits.
	Help bool
}

func (a Args) Validate() (err error) {
	var errs []error
	if a.From == "" {
		errs = append(errs, fmt.Errorf("from is required"))
	}
	if a.FromManifestURL == "" {
		errs = append(errs, fmt.Errorf("from-manifest-url is required"))
	}
	if a.FromManifestURL != "" {
		if err = store.ValidateURL(a.FromManifestURL); err != nil {
			errs = append(errs, fmt.Errorf("invalid from-manifest-url: %w", err))
		}
	}
	if a.To == "" {
		errs = append(errs, fmt.Errorf("to is required"))
	}
	if a.ToManifestURL == "" {
		errs = append(errs, fmt.Errorf("to-manifest-url is required"))
	}
	if a.ToManifestURL != "" {
		if err = store.ValidateURL(a.ToManifestURL); err != nil {
			errs = append(errs, fmt.Errorf("invalid to-manifest-url: %w", err))
		}
	}
	return errors.Join(errs...)
}

// Run copies the export with the manifest at FromManifestURL from the binary cache at From to the binary cache at To,
// and uploads the manifest to ToManifestURL.
func Run(ctx context.Context, log *slog.Logger, args Args) (err error) {
	if err = args.Validate(); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	config, err := nixcmd.GetConfig(os.Stdout, os.Stderr)
	if err != nil {
		return fmt.Errorf("failed to get Nix configuration: %w", err)
	}
	n, err := netrc.ParseFile(config.NetrcFile)
	if err != nil {
		return fmt.Errorf("failed to read Nix netrc file %q: %w", config.NetrcFile, err)
	}
	fromFiles, err := store.New(ctx, log, n, args.FromManifestURL)
	if err != nil {
		return err
	}
	toFiles, err := store.New(ctx, log, n, args.ToManifestURL)
	if err != nil {
		return err
	}
	// nix copy decompresses each NAR file from the source store, and compresses it again for the destination store.
	toStoreURL, err := store.SetCompressionDefaults(args.To)
	if err != nil {
		return err
	}

	copier := NewCopier(log, fromFiles, toFiles, nixcmd.CopyBetween, args.From, args.FromManifestURL, toStoreURL, args.ToManifestURL)
	if err = copier.Copy(ctx); err != nil {
		return err
	}
	log.Info("Complete", slog.String("to", args.To), slog.String("manifestURL", args.ToManifestURL))
	return nil
}
