package checkcmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"

	"github.com/a-h/flakegap/manifest"
	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/store"
)

type Args struct {
	// From is the URL of the binary cache to check, e.g. file:///mnt/disk/nix.
	From string
	// ManifestURL is the http://, https://, s3://, or file:// URL of the manifest uploaded by the export.
	ManifestURL string
	// Help shows usage and quits.
	Help bool
}

func (a Args) Validate() (err error) {
	var errs []error
	if a.From == "" {
		errs = append(errs, fmt.Errorf("from is required"))
	}
	if a.ManifestURL == "" {
		errs = append(errs, fmt.Errorf("manifest-url is required"))
	}
	if a.ManifestURL != "" {
		if err = store.ValidateURL(a.ManifestURL); err != nil {
			errs = append(errs, fmt.Errorf("invalid manifest-url: %w", err))
		}
	}
	return errors.Join(errs...)
}

// Run downloads the manifest, and checks that the files of every store path listed in it are in the binary cache.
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

	log.Info("Downloading manifest", slog.String("url", args.ManifestURL))
	manifestFiles, err := store.New(ctx, log, n, args.ManifestURL)
	if err != nil {
		return err
	}
	m, err := manifest.NewClient(manifestFiles).Get(ctx, args.ManifestURL)
	if err != nil {
		return err
	}
	if len(m.Paths) == 0 {
		log.Warn("The manifest was written by an earlier version of flakegap, and does not list every store path, so only the source code, outputs, and flakegap are checked")
	}
	storePaths := append(m.ListStorePaths(), m.Paths...)
	if m.Flakegap != "" {
		storePaths = append(storePaths, m.Flakegap)
	}
	slices.Sort(storePaths)
	storePaths = slices.Compact(storePaths)

	log.Info("Checking binary cache", slog.String("from", args.From), slog.Int("paths", len(storePaths)))
	cacheFiles, err := store.New(ctx, log, n, args.From)
	if err != nil {
		return err
	}
	problems, err := NewChecker(log, cacheFiles, args.From).Check(ctx, storePaths)
	if err != nil {
		return err
	}
	for _, p := range problems {
		log.Error("Missing or incomplete files", slog.String("storePath", p.StorePath), slog.String("reason", p.Reason))
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d of %d store paths have missing or incomplete files in %q", len(problems), len(storePaths), args.From)
	}
	log.Info("All files are present", slog.String("from", args.From), slog.Int("paths", len(storePaths)))
	return nil
}
