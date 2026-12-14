package export

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h/flakegap/export/internal/archiveexporter"
	"github.com/a-h/flakegap/export/internal/binarycache"
	"github.com/a-h/flakegap/export/internal/binarycacheexporter"
	"github.com/a-h/flakegap/export/internal/buildinputs"
	"github.com/a-h/flakegap/export/internal/exported"
	"github.com/a-h/flakegap/export/internal/nixinstaller"
	"github.com/a-h/flakegap/export/internal/source"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/store"
)

type Args struct {
	// Code is the path to the repo on disk that contains a flake.nix file.
	Code string
	// UseFilesystemCopy copies the source directory instead of cloning it with git. The copy includes
	// files that are ignored by .gitignore, and does not require the directory to be a git repository.
	UseFilesystemCopy bool
	// AllowDirty allows the export of a git repository that has uncommitted changes. The uncommitted
	// changes are not included in the exported source.
	AllowDirty bool
	// ExportFileName is the path to write the output to, e.g. /tmp/nix-export.tar.gz.
	ExportFileName string
	// Architecture to build for.
	Architecture string
	// Platform to build for.
	Platform string
	// TemporaryPath is the path to write temporary files to. Defaults to a temporary directory in your home folder, because
	// some Linux systems have a very small /tmp partition or hold /tmp in memory (e.g. tmpfs) which makes it unsuitable for
	// large builds.
	TemporaryPath string
	// ExportNix indicates whether to export Nix packages.
	ExportNix bool
	// Outputs is an optional list of specific flake output references to export, e.g.
	// [".#devShells.x86_64-linux.default"]. When empty, all outputs are exported.
	Outputs []string
	// Clean removes the working directory before starting, forcing a full re-export.
	Clean bool
	// BuildInputs selects the build inputs to export, either BuildInputsUncached or BuildInputsAll.
	BuildInputs string
	// TargetStore is the Nix store URL to export to, e.g. https://nexus.example.com/repository/nix. When empty, the
	// export is written to a tarball at ExportFileName.
	TargetStore string
	// ManifestURL is the http://, https://, or s3:// URL to upload the manifest of an export to a remote store to.
	ManifestURL string
	// SigningKey is the path to a Nix secret key file to sign the exported store paths with.
	SigningKey string
	// ExportTools adds flakegap and the Nix installer for the target system to the export.
	ExportTools bool
	// FlakegapRef is the flake reference of the flakegap flake to build for the target system, e.g.
	// github:a-h/flakegap/v0.0.111.
	FlakegapRef string
	// NixVersion is the version of the Nix installer to add to the export, e.g. 2.36.0.
	NixVersion string
	// Help shows usage and quits.
	Help bool
}

func (a Args) Validate() (err error) {
	var errs []error
	if a.Code == "" {
		errs = append(errs, fmt.Errorf("source-path is required"))
	}
	if a.ExportFileName == "" {
		errs = append(errs, fmt.Errorf("export-filename is required"))
	}
	if a.Architecture == "" {
		errs = append(errs, fmt.Errorf("architecture is required"))
	}
	if a.Platform == "" {
		errs = append(errs, fmt.Errorf("platform is required"))
	}
	if a.BuildInputs != BuildInputsUncached && a.BuildInputs != BuildInputsAll {
		errs = append(errs, fmt.Errorf("build-inputs must be %q or %q, got %q", BuildInputsUncached, BuildInputsAll, a.BuildInputs))
	}
	if a.ExportTools && a.FlakegapRef == "" {
		errs = append(errs, fmt.Errorf("flakegap-ref is required when export-tools is true"))
	}
	if a.ExportTools && a.NixVersion == "" {
		errs = append(errs, fmt.Errorf("nix-version is required when export-tools is true"))
	}
	targetStore, err := url.Parse(a.TargetStore)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("invalid target-store: %w", err))...)
	}
	if a.TargetStore != "" && targetStore.Scheme != "file" {
		if a.ManifestURL == "" {
			errs = append(errs, fmt.Errorf("manifest-url is required when target-store is not a file:// store"))
		}
		if a.ManifestURL != "" {
			if err = store.ValidateURL(a.ManifestURL); err != nil {
				errs = append(errs, fmt.Errorf("invalid manifest-url: %w", err))
			}
		}
		if !a.ExportNix {
			errs = append(errs, fmt.Errorf("export-nix must be true when target-store is not a file:// store"))
		}
	}
	return errors.Join(errs...)
}

func resolveBaseDir(log *slog.Logger, override string) string {
	if override != "" {
		return override
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	log.Warn("Home directory not found, using system temp directory which may be too small for large builds.")
	return ""
}

// getWorkingDir returns a deterministic directory for the export working files,
// derived from the absolute source path so the same export always resumes into
// the same place.
func getWorkingDir(log *slog.Logger, args Args) (string, error) {
	abs, err := filepath.Abs(args.Code)
	if err != nil {
		return "", fmt.Errorf("failed to resolve source path: %w", err)
	}
	h := sha256.Sum256([]byte(abs))
	name := fmt.Sprintf("flakegap-%s-%x", filepath.Base(abs), h[:4])
	return filepath.Join(resolveBaseDir(log, args.TemporaryPath), name), nil
}

// exporter writes the export to its destination, after the store paths have been copied to the target store.
type exporter interface {
	// CheckAccess checks that the export can be written to its destination. It runs before the Nix export.
	CheckAccess(ctx context.Context) error
	// Export writes c to the destination.
	Export(ctx context.Context, c exported.Contents) error
}

// sourceCopier copies the flake source code into the export.
type sourceCopier interface {
	// Validate checks that the source can be exported. It runs before the Nix export.
	Validate() error
	// CopyTo copies the source code into dir.
	CopyTo(ctx context.Context, dir string) error
}

func Run(ctx context.Context, log *slog.Logger, args Args) (err error) {
	if err = args.Validate(); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	nixExportPath, err := getWorkingDir(log, args)
	if err != nil {
		return fmt.Errorf("failed to compute working directory: %w", err)
	}
	var copier sourceCopier = source.NewGit(args.Code, args.AllowDirty)
	if args.UseFilesystemCopy {
		copier = source.NewFilesystem(args.Code)
	}
	if err = copier.Validate(); err != nil {
		return fmt.Errorf("invalid source: %w", err)
	}
	if args.Clean {
		log.Info("Cleaning working directory", slog.String("path", nixExportPath))
		if err = os.RemoveAll(nixExportPath); err != nil {
			return fmt.Errorf("failed to clean working directory: %w", err)
		}
	}
	if err = os.MkdirAll(nixExportPath, 0755); err != nil {
		return fmt.Errorf("failed to create working directory: %w", err)
	}
	log.Info("Working directory", slog.String("path", nixExportPath))
	store, err := newTargetStore(args.TargetStore, filepath.Join(nixExportPath, "nix-store"), args.SigningKey)
	if err != nil {
		return err
	}
	config, err := nixcmd.GetConfig(os.Stdout, os.Stderr)
	if err != nil {
		return fmt.Errorf("failed to get Nix configuration: %w", err)
	}
	srcOutputDir := filepath.Join(nixExportPath, "source")

	// A file:// store is archived into a tarball. Any other store is a remote binary cache that already contains the
	// store paths, and only needs the source code, flakegap, and the manifest.
	var selectedExporter exporter = archiveexporter.New(log, args.Code, nixExportPath, args.ExportFileName)
	if !store.IsLocal {
		selectedExporter, err = binarycacheexporter.New(ctx, log, args.Code, srcOutputDir, store.URL, args.ManifestURL, args.SigningKey, config.NetrcFile)
		if err != nil {
			return err
		}
	}
	if err = selectedExporter.CheckAccess(ctx); err != nil {
		return err
	}

	log.Info("Exporting Nix closures", slog.String("target", store.URL))
	refs, paths, err := exportNix(ctx, log, args, nixExportPath, store, config)
	if err != nil {
		return fmt.Errorf("failed to export Nix closures: %w", err)
	}

	log.Info("Copying source code")
	if err := os.RemoveAll(srcOutputDir); err != nil {
		return fmt.Errorf("failed to remove existing source directory: %w", err)
	}
	if err := copier.CopyTo(ctx, srcOutputDir); err != nil {
		return fmt.Errorf("failed to copy source code: %w", err)
	}

	// flakegap and the Nix installer are written to the working directory, so a tarball export includes them.
	var flakegapStorePath string
	var setupFiles []string
	if args.ExportTools {
		system := args.Architecture + "-" + args.Platform
		var flakegapBinaryPath string
		flakegapStorePath, flakegapBinaryPath, err = buildFlakegap(log, args.FlakegapRef, system, nixExportPath)
		if err != nil {
			return err
		}
		installerPath, err := nixinstaller.NewDownloader(log).Download(ctx, args.NixVersion, system, nixExportPath)
		if err != nil {
			return fmt.Errorf("failed to download the Nix installer: %w", err)
		}
		setupFiles = []string{flakegapBinaryPath, installerPath}
	}

	err = selectedExporter.Export(ctx, exported.Contents{
		Refs:              refs,
		Paths:             paths,
		FlakegapStorePath: flakegapStorePath,
		SetupFiles:        setupFiles,
	})
	if err != nil {
		return err
	}

	log.Info("Cleaning up working directory", slog.String("path", nixExportPath))
	if err = os.RemoveAll(nixExportPath); err != nil {
		return fmt.Errorf("failed to clean up working directory: %w", err)
	}

	log.Info("Complete")

	return nil
}

// exportNix copies the flake's outputs, their build inputs, and the flake's inputs to the target store. It returns the
// flake output references, and every store path that it copied.
func exportNix(ctx context.Context, log *slog.Logger, args Args, nixExportPath string, store targetStore, config nixcmd.Config) (refs, paths []string, err error) {
	if !args.ExportNix {
		log.Info("Skipping Nix export")
		return nil, nil, nil
	}
	// export NIXPKGS_COMMIT=`jq -r '.nodes.[.nodes.[.root].inputs.nixpkgs].locked | "\(.type):\(.owner)/\(.repo)/\(.rev)"' flake.lock`
	// nix copy --to file://$PWD/export "$NIXPKGS_COMMIT#legacyPackages.x86_64-linux.bashInteractive"
	// # Copy the packages.
	// nix copy --to file://$PWD/export .#packages.x86_64-linux.default
	// nix copy --derivation --to file://$PWD/export .#packages.x86_64-linux.default
	// # Copy the devshell contents.
	// nix copy --to file://$PWD/export .#devShells.x86_64-linux.default
	// nix copy --derivation --to file://$PWD/export .#devShells.x86_64-linux.default
	// Copy realised paths of inputs to the derivation so that we can build it.
	// export paths=$(nix derivation show .# | jq -r '.[].inputDrvs | keys[]')
	// export realised_paths=$(nix-store --realise $paths)
	// nix copy --to file://$PWD/export $realised_paths
	// # Copy the flake inputs to the store.
	// nix flake archive --to file://$PWD/export

	var selector buildinputs.Selector
	if args.BuildInputs == BuildInputsUncached {
		substituters, err := store.ExcludeFromSubstituters(config.Substituters)
		if err != nil {
			return nil, nil, err
		}
		log.Info("Checking binary caches to select build inputs", slog.Any("substituters", substituters))
		selector = buildinputs.NewSelector(binarycache.NewClient(log, substituters))
	}
	copier := newClosureCopier(log, args.Code, store.URL, args.BuildInputs, selector)

	drvs := args.Outputs
	if len(drvs) == 0 {
		op, err := nixcmd.FlakeShow(os.Stdout, os.Stderr, args.Code)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to gather nix outputs: %w", err)
		}
		drvs = op.Derivations(args.Architecture, args.Platform)
	}

	if ctx.Err() != nil {
		log.Warn("Context cancelled, skipping build", slog.Any("outputs", drvs))
	}

	log.Info("Building", slog.Any("outputs", drvs), slog.String("architecture", args.Architecture), slog.String("platform", args.Platform))

	f, err := os.Open(filepath.Join(args.Code, "flake.lock"))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open flake.lock: %w", err)
	}
	defer f.Close()
	// export NIXPKGS_COMMIT=`jq -r '.nodes.[.nodes.[.root].inputs.nixpkgs].locked | "\(.type):\(.owner)/\(.repo)/\(.rev)"' flake.lock`
	// nix copy --to file://$PWD/export "$NIXPKGS_COMMIT#legacyPackages.x86_64-linux.bashInteractive"
	nixpkgsRef, err := nixcmd.GetNixpkgsReference(f)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get nixpkgs reference: %w", err)
	}
	suffixes := []string{
		fmt.Sprintf("#legacyPackages.%s-%s.bashInteractive", args.Architecture, args.Platform), // Required for nix develop.
	}
	for _, suffix := range suffixes {
		nixpkgsRefWithSuffix := nixpkgsRef + suffix
		log.Info("Copying nixpkgs to target", slog.String("target", store.URL), slog.String("ref", nixpkgsRefWithSuffix))
		realisedPathCount, copiedPaths, err := copier.Copy(ctx, nixpkgsRefWithSuffix)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to copy nixpkgs to %q: %w", store.URL, err)
		}
		log.Info("Copied nixpkgs to target", slog.String("target", store.URL), slog.String("ref", nixpkgsRefWithSuffix), slog.Int("realisedPaths", realisedPathCount))
		paths = append(paths, copiedPaths...)
	}

	completedDir := filepath.Join(nixExportPath, "completed")
	if err = os.MkdirAll(completedDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("failed to create completed directory: %w", err)
	}

	for i, ref := range drvs {
		if ctx.Err() != nil {
			log.Warn("Context cancelled, skipping build", slog.String("ref", ref))
			return nil, nil, ctx.Err()
		}
		markerFile := filepath.Join(completedDir, computeMarkerFileName(ref))
		completedPaths, err := readCompletedPaths(markerFile)
		if err != nil {
			return nil, nil, err
		}
		if len(completedPaths) > 0 {
			log.Info("Skipping already-completed output", slog.String("ref", ref), slog.Int("item", i+1), slog.Int("total", len(drvs)))
			paths = append(paths, completedPaths...)
			continue
		}
		log.Info("Building", slog.String("ref", ref))
		// nix build <ref>
		if err = nixcmd.Build(os.Stdout, os.Stderr, args.Code, ref); err != nil {
			log.Error("failed to build", slog.Any("error", err))
			return nil, nil, fmt.Errorf("failed to build %q: %w", ref, err)
		}
		// nix copy --to file://$PWD/export .#packages.x86_64-linux.default
		// nix copy --derivation --to file://$PWD/export .#packages.x86_64-linux.default
		// nix copy --to file://$PWD/nix-export/nix-store `nix-store --realise $(nix path-info --recursive --derivation .#)`
		log.Info("Copying Nix closures to target", slog.String("ref", ref), slog.String("target", store.URL))
		realisedPathCount, copiedPaths, err := copier.Copy(ctx, ref)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to copy %q to %q: %w", ref, store.URL, err)
		}
		log.Info("Copied Nix closures to target", slog.String("ref", ref), slog.Int("realisedPaths", realisedPathCount))
		// The marker holds the copied paths, so that an export that resumes can list them in the manifest. It is
		// renamed into place, so that an export that stops while writing it does not leave a partial list.
		if err = os.WriteFile(markerFile+".tmp", []byte(strings.Join(copiedPaths, "\n")), 0644); err != nil {
			return nil, nil, fmt.Errorf("failed to write completion marker for %q: %w", ref, err)
		}
		if err = os.Rename(markerFile+".tmp", markerFile); err != nil {
			return nil, nil, fmt.Errorf("failed to write completion marker for %q: %w", ref, err)
		}
		paths = append(paths, copiedPaths...)
		log.Info("Completed operation", slog.String("ref", ref), slog.Int("item", i+1), slog.Int("total", len(drvs)))
	}

	if ctx.Err() != nil {
		log.Warn("Context cancelled, skipping flake archive")
		return nil, nil, ctx.Err()
	}

	log.Info("Copying flake archive to output")
	// nix flake archive --to file:///nix-export/nix-store/
	archivePaths, err := nixcmd.FlakeArchive(os.Stdout, os.Stderr, args.Code, store.URL)
	if err != nil {
		log.Error("failed to archive flake", slog.Any("error", err))
		return nil, nil, fmt.Errorf("failed to archive flake: %w", err)
	}
	// End of the manually exported code.
	return drvs, append(paths, archivePaths...), nil
}

// buildFlakegap builds the default package of the flakegap flake at ref for system, and copies the flakegap binary
// to dir as flakegap-<system>.
func buildFlakegap(log *slog.Logger, ref, system, dir string) (storePath, binaryPath string, err error) {
	packageRef := fmt.Sprintf("%s#packages.%s.default", ref, system)
	log.Info("Building flakegap", slog.String("ref", packageRef))
	// nix build --no-link --print-out-paths github:a-h/flakegap/v0.0.111#packages.x86_64-linux.default
	paths, err := nixcmd.BuildWithoutLink(os.Stdout, os.Stderr, packageRef)
	if err != nil {
		return "", "", fmt.Errorf("failed to build flakegap: %w", err)
	}
	if len(paths) != 1 {
		return "", "", fmt.Errorf("expected one output path for %q, got %d", packageRef, len(paths))
	}
	binaryPath = filepath.Join(dir, "flakegap-"+system)
	if err = copyExecutable(filepath.Join(paths[0], "bin", "flakegap"), binaryPath); err != nil {
		return "", "", fmt.Errorf("failed to copy flakegap: %w", err)
	}
	return paths[0], binaryPath, nil
}

func copyExecutable(src, dst string) (err error) {
	r, err := os.Open(src)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, w.Close())
	}()
	_, err = io.Copy(w, r)
	return err
}

// readCompletedPaths returns the store paths in the completion marker at markerFile, or no paths if the output has
// not been completed. A marker written by an earlier version of flakegap is empty, so the output is exported again
// to list its paths.
func readCompletedPaths(markerFile string) (paths []string, err error) {
	contents, err := os.ReadFile(markerFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read completion marker %q: %w", markerFile, err)
	}
	return strings.Fields(string(contents)), nil
}

// computeMarkerFileName returns a stable filename for a completion marker for the given ref.
func computeMarkerFileName(ref string) string {
	h := sha256.Sum256([]byte(ref))
	return fmt.Sprintf("%x", h)
}
