package filestore

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestStore(t *testing.T) {
	c := New()
	u := "file://" + filepath.Join(t.TempDir(), "raw", "project.json")

	if err := c.Put(t.Context(), u, "application/json", strings.NewReader("{}")); err != nil {
		t.Fatalf("failed to write: %v", err)
	}
	size, err := c.GetSize(t.Context(), u)
	if err != nil {
		t.Fatalf("failed to get size: %v", err)
	}
	body, err := c.Get(t.Context(), u)
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}
	defer body.Close()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	if diff := cmp.Diff(int64(2), size); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff("{}", string(got)); diff != "" {
		t.Error(diff)
	}
}

func TestNotFound(t *testing.T) {
	c := New()
	u := "file://" + filepath.Join(t.TempDir(), "missing.narinfo")
	if _, err := c.GetSize(t.Context(), u); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist from GetSize, got %v", err)
	}
	if _, err := c.Get(t.Context(), u); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist from Get, got %v", err)
	}
}
