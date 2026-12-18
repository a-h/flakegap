package archiveimporter

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/a-h/flakegap/archive"
	"github.com/a-h/flakegap/nixcmd"
)

// Importer imports a tarball written by an export to a file:// store. The import does not check the signatures of
// the store paths in the tarball, so the Nix daemon rejects it unless it runs as root, or as a user in trusted-users.
type Importer struct {
	log            *slog.Logger
	importFileName string
	temporaryPath  string
}

// New creates an Importer that extracts importFileName to a directory in temporaryPath.
func New(log *slog.Logger, importFileName, temporaryPath string) Importer {
	return Importer{
		log:            log,
		importFileName: importFileName,
		temporaryPath:  temporaryPath,
	}
}

// Import extracts the tarball, and copies every store path in it to the local Nix store.
func (importer Importer) Import(ctx context.Context) (err error) {
	nixExportPath, err := os.MkdirTemp(importer.temporaryPath, "flakegap")
	if err != nil {
		return fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer os.RemoveAll(nixExportPath)

	importer.log.Info("Extracting archive", slog.String("import-filename", importer.importFileName))
	m, err := archive.Unarchive(ctx, importer.log, importer.importFileName, nixExportPath)
	if err != nil {
		return fmt.Errorf("failed to extract archive: %w", err)
	}
	importer.log.Info("Extracted archive", slog.String("import-filename", importer.importFileName), slog.Int("files-extracted", m.Files), slog.Int("dirs-extracted", m.Dirs))

	// Check for presence of the nix-store directory in the extracted directory.
	nixStorePath := filepath.Join(nixExportPath, "nix-store")
	if _, err = os.Stat(nixStorePath); err != nil {
		return fmt.Errorf("nix-store directory not found in extracted archive: %w", err)
	}

	sourceStore := fmt.Sprintf("file://%s", nixStorePath)
	importer.log.Info("Importing export to local Nix store", slog.String("nix-store", nixStorePath))

	// nix copy --no-check-sigs --from file:///nix-export/nix-store/ <paths>
	if err = nixcmd.CopyFromAll(importer.log, os.Stdout, os.Stderr, "", sourceStore); err != nil {
		return fmt.Errorf("failed to copy from /nix-export/nix-store: %w", err)
	}
	return nil
}
