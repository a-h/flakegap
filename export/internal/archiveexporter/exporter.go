package archiveexporter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h/flakegap/archive"
	"github.com/a-h/flakegap/export/internal/exported"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/dustin/go-humanize"
	"github.com/nix-community/go-nix/pkg/narinfo"
)

// Exporter writes an export to a tarball. The tarball contains the working directory: the file:// binary cache
// store, the flake's source code, a copy of each flake output, and a list of the store paths in the binary cache.
type Exporter struct {
	log            *slog.Logger
	codeDir        string
	workDir        string
	exportFileName string
}

// New creates an Exporter that archives workDir to exportFileName. Flake outputs are built in codeDir.
func New(log *slog.Logger, codeDir, workDir, exportFileName string) Exporter {
	return Exporter{
		log:            log,
		codeDir:        codeDir,
		workDir:        workDir,
		exportFileName: exportFileName,
	}
}

// CheckAccess creates and removes a file in the directory of the export file, so that a directory that cannot be
// written is found before the export, instead of when the tarball is written at the end.
func (exporter Exporter) CheckAccess(ctx context.Context) (err error) {
	dir := filepath.Dir(exporter.exportFileName)
	f, err := os.CreateTemp(dir, ".flakegap-write-check-*")
	if err != nil {
		return fmt.Errorf("failed to write to the directory of the export file %q: %w", dir, err)
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

// Export copies the result of each flake output in c to the outputs directory, and archives the working directory,
// which contains the binary cache store, the source code, flakegap, and the Nix installer.
func (exporter Exporter) Export(ctx context.Context, c exported.Contents) (err error) {
	outputsDir := filepath.Join(exporter.workDir, "outputs")
	if err = os.RemoveAll(outputsDir); err != nil {
		return fmt.Errorf("failed to remove existing outputs directory: %w", err)
	}
	for _, ref := range c.Refs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = exporter.copyBuildResult(outputsDir, ref); err != nil {
			return err
		}
	}

	exporter.log.Info("Collecting store paths")
	if err = exporter.writeStorePathList(ctx); err != nil {
		return fmt.Errorf("failed to get store paths: %w", err)
	}

	exporter.warnIfInsufficientDiskSpace()

	exporter.log.Info("Archiving output")
	size, err := archive.Archive(ctx, exporter.workDir, exporter.exportFileName)
	if err != nil {
		return fmt.Errorf("failed to archive: %w", err)
	}
	exporter.log.Info("Archived output", slog.String("uncompressedSize", humanize.Bytes(uint64(size))))
	return nil
}

// copyBuildResult copies the result of building ref to outputsDir. The export has already built ref, so the build
// only recreates the result symlink.
func (exporter Exporter) copyBuildResult(outputsDir, ref string) (err error) {
	// nix build <ref>
	if err = nixcmd.Build(os.Stdout, os.Stderr, exporter.codeDir, ref); err != nil {
		return fmt.Errorf("failed to build %q: %w", ref, err)
	}
	target := filepath.Join(append([]string{outputsDir}, strings.Split(strings.TrimPrefix(ref, ".#"), ".")...)...)
	if err = os.MkdirAll(target, 0755); err != nil {
		return fmt.Errorf("failed to create outputs directory %q: %w", target, err)
	}
	srcResultPath := filepath.Join(exporter.codeDir, "result")
	evaluatedPath, err := filepath.EvalSymlinks(srcResultPath)
	if err != nil {
		return fmt.Errorf("failed to evaluate symlinks for %q: %w", srcResultPath, err)
	}
	fi, err := os.Stat(evaluatedPath)
	if err != nil {
		return fmt.Errorf("failed to stat evaluated result path %q: %w", evaluatedPath, err)
	}
	exporter.log.Info("Copying build outputs to target", slog.String("ref", ref), slog.String("target", target))
	if fi.IsDir() {
		err = os.CopyFS(target, os.DirFS(srcResultPath))
	} else {
		err = exporter.copyFile(evaluatedPath, filepath.Join(target, "result"))
	}
	if err != nil {
		return fmt.Errorf("failed to copy output %q to %q: %w", srcResultPath, target, err)
	}
	return nil
}

func (exporter Exporter) copyFile(src, dst string) (err error) {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	r, err := os.Open(src)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode()&0777)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, w.Close())
	}()
	_, err = io.Copy(w, r)
	return err
}

func (exporter Exporter) warnIfInsufficientDiskSpace() {
	srcSize, err := exporter.calculateDirSize(exporter.workDir)
	if err != nil {
		exporter.log.Warn("Failed to measure working directory size", slog.Any("error", err))
		return
	}
	available, err := availableBytes(filepath.Dir(exporter.exportFileName))
	if errors.Is(err, errors.ErrUnsupported) {
		return
	}
	if err != nil {
		exporter.log.Warn("Failed to check available disk space", slog.Any("error", err))
		return
	}
	exporter.log.Info("Disk space",
		slog.String("workingDirectorySize", humanize.Bytes(uint64(srcSize))),
		slog.String("availableOnOutputFilesystem", humanize.Bytes(available)),
	)
	if available < uint64(srcSize) {
		exporter.log.Warn("Disk space may be insufficient for archiving",
			slog.String("workingDirectorySize", humanize.Bytes(uint64(srcSize))),
			slog.String("available", humanize.Bytes(available)),
			slog.String("suggestion", "use --export-filename to write to a larger filesystem, or --temporary-path to relocate the working directory"),
		)
	}
}

func (exporter Exporter) calculateDirSize(path string) (size int64, err error) {
	err = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		return nil
	})
	return size, err
}

// writeStorePathList writes the store path of each narinfo file in the working directory to nix-export.txt.
func (exporter Exporter) writeStorePathList(ctx context.Context) (err error) {
	w, err := os.Create(filepath.Join(exporter.workDir, "nix-export.txt"))
	if err != nil {
		return fmt.Errorf("failed to create manifest file: %w", err)
	}
	defer w.Close()

	return filepath.WalkDir(exporter.workDir, func(path string, d os.DirEntry, err error) error {
		if cancel := ctx.Err(); cancel != nil {
			return cancel
		}
		if err != nil {
			return err
		}

		if filepath.Ext(path) != ".narinfo" || d.IsDir() {
			return nil
		}

		r, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("failed to open %q: %w", path, err)
		}
		defer r.Close()
		ni, err := narinfo.Parse(r)
		if err != nil {
			return fmt.Errorf("failed to parse narinfo %q: %w", path, err)
		}
		if _, err = fmt.Fprintf(w, "%s\n", ni.StorePath); err != nil {
			return fmt.Errorf("failed to write store path %q: %w", ni.StorePath, err)
		}
		return nil
	})
}
