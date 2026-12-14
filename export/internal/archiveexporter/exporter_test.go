package archiveexporter

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCheckAccess(t *testing.T) {
	dir := t.TempDir()
	exporter := New(slog.New(slog.DiscardHandler), dir, filepath.Join(dir, "work"), filepath.Join(dir, "nix-export.tar.gz"))

	if err := exporter.CheckAccess(t.Context()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read directory: %v", err)
	}
	if diff := cmp.Diff(0, len(entries)); diff != "" {
		t.Errorf("expected the check to remove its file: %s", diff)
	}
}

func TestCheckAccessErrors(t *testing.T) {
	t.Run("a directory that cannot be written is an error", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "read-only")
		if err := os.Mkdir(dir, 0555); err != nil {
			t.Fatalf("failed to create directory: %v", err)
		}
		exporter := New(slog.New(slog.DiscardHandler), dir, filepath.Join(dir, "work"), filepath.Join(dir, "nix-export.tar.gz"))
		if err := exporter.CheckAccess(t.Context()); err == nil {
			t.Error("expected an error")
		}
	})
}
