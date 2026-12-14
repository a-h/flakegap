package filestore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
)

// Store reads and writes files at file:// URLs, for example in a copy of a bucket on a disk.
type Store struct{}

// New creates a Store.
func New() Store {
	return Store{}
}

// Put writes body to the file at the file:// URL u, and creates its directory.
func (s Store) Put(ctx context.Context, u, contentType string, body io.ReadSeeker) (err error) {
	path, err := ConvertURLToPath(u)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create the directory of %q: %w", path, err)
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("failed to create %q: %w", path, err)
	}
	defer func() {
		err = errors.Join(err, f.Close())
	}()
	if _, err = io.Copy(f, body); err != nil {
		return fmt.Errorf("failed to write %q: %w", path, err)
	}
	return nil
}

// Get opens the file at the file:// URL u. The caller closes body.
func (s Store) Get(ctx context.Context, u string) (body io.ReadCloser, err error) {
	path, err := ConvertURLToPath(u)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("failed to open %q: %w", path, fs.ErrNotExist)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to open %q: %w", path, err)
	}
	return f, nil
}

// GetSize returns the size of the file at the file:// URL u.
func (s Store) GetSize(ctx context.Context, u string) (size int64, err error) {
	path, err := ConvertURLToPath(u)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("failed to get the size of %q: %w", path, fs.ErrNotExist)
	}
	if err != nil {
		return 0, fmt.Errorf("failed to get the size of %q: %w", path, err)
	}
	return info.Size(), nil
}

// ConvertURLToPath returns the file system path of the file:// URL u.
func ConvertURLToPath(u string) (path string, err error) {
	parsed, err := url.Parse(u)
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %w", u, err)
	}
	if parsed.Scheme != "file" || parsed.Path == "" {
		return "", fmt.Errorf("invalid URL %q: expected file:///<path>", u)
	}
	return parsed.Path, nil
}
