package validate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/a-h/flakegap/archive"
	"github.com/a-h/flakegap/container"
	"github.com/moby/moby/client"
)

type Args struct {
	// ExportFileName is the path to the `nix-export.tar.gz` file created by the export command.
	ExportFileName string
	// Image is the image to run, defaults to ghcr.io/a-h/flakegap:latest.
	Image string
	// Help shows usage and quits.
	Help bool
	// Platform is the Docker platform to run the container on, e.g. amd64, arm64.
	Platform string
	// DevelopCommand is run with bash in each development shell, after the outputs are built.
	DevelopCommand string
	// TemporaryPath is the directory to extract the export to. It defaults to the home directory, because Docker
	// Desktop and colima share it with their virtual machine, so it can be mounted into the container, and the system
	// temporary directory may be too small for the export.
	TemporaryPath string
}

func (a Args) Validate() error {
	var errs []error
	if a.ExportFileName == "" {
		errs = append(errs, fmt.Errorf("export-filename is required"))
	}
	if a.Image == "" {
		errs = append(errs, fmt.Errorf("image is required"))
	}
	if a.Platform == "" {
		errs = append(errs, fmt.Errorf("platform is required"))
	}
	return errors.Join(errs...)
}

func Run(ctx context.Context, log *slog.Logger, args Args) (err error) {
	if err = args.Validate(); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	containerPlatform, err := container.NewPlatform(args.Platform)
	if err != nil {
		return err
	}

	baseDir := args.TemporaryPath
	if baseDir == "" {
		baseDir, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("failed to find home directory, set -temporary-path: %w", err)
		}
	}
	log.Info("Extracting nix export", slog.String("dir", baseDir))
	tgtPath, err := os.MkdirTemp(baseDir, "flakegap-validate-")
	if err != nil {
		return fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer os.RemoveAll(tgtPath)
	m, err := archive.Unarchive(ctx, log, args.ExportFileName, tgtPath)
	if err != nil {
		return fmt.Errorf("failed to unarchive: %w", err)
	}
	log.Info("Extracted archive", slog.Int("files", m.Files), slog.Int("dirs", m.Dirs))

	log.Info("Running build in airgapped container without binary cache", slog.String("platform", containerPlatform.String()), slog.String("image", args.Image))

	codePath := filepath.Join(tgtPath, "source")
	contextReader, err := container.NewDockerContextReader()
	if err != nil {
		return err
	}
	host, err := contextReader.FindHost()
	if err != nil {
		return fmt.Errorf("failed to find the Docker host: %w", err)
	}
	opts := []client.Opt{client.FromEnv}
	if host != "" {
		log.Debug("Using the Docker host of the current Docker context", slog.String("host", host))
		opts = append(opts, client.WithHost(host))
	}
	cli, err := client.New(opts...)
	if err != nil {
		return fmt.Errorf("failed to create docker client: %w", err)
	}
	defer cli.Close()
	if err = container.NewRunner(log, cli).Run(ctx, containerPlatform, args.Image, codePath, tgtPath, args.DevelopCommand); err != nil {
		return fmt.Errorf("failed to run container: %w", err)
	}

	log.Info("Complete")
	return nil
}
