package binarycacheexporter

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCheckAccess(t *testing.T) {
	dir := t.TempDir()

	exporter, err := New(t.Context(), slog.New(slog.DiscardHandler), dir, filepath.Join(dir, "source"), "https://nexus.example.com/repository/nix", "file://"+filepath.Join(dir, "raw", "project.json"), "", filepath.Join(dir, "netrc"))
	if err != nil {
		t.Fatalf("failed to create exporter: %v", err)
	}

	err = exporter.CheckAccess(t.Context())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	contents, err := os.ReadFile(filepath.Join(dir, "raw", writeCheckName))
	if err != nil {
		t.Fatalf("failed to read the file written by the check: %v", err)
	}
	if diff := cmp.Diff(writeCheckContents, string(contents)); diff != "" {
		t.Error(diff)
	}
}

func TestCheckAccessErrors(t *testing.T) {
	t.Run("a directory that cannot be written is an error", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "read-only")
		if err := os.Mkdir(dir, 0555); err != nil {
			t.Fatalf("failed to create directory: %v", err)
		}
		exporter, err := New(t.Context(), slog.New(slog.DiscardHandler), dir, filepath.Join(dir, "source"), "https://nexus.example.com/repository/nix", "file://"+filepath.Join(dir, "project.json"), "", filepath.Join(dir, "netrc"))
		if err != nil {
			t.Fatalf("failed to create exporter: %v", err)
		}
		if err := exporter.CheckAccess(t.Context()); err == nil {
			t.Error("expected an error")
		}
	})
}
