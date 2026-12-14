package checkcmd

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type fakeStore struct {
	m         sync.Mutex
	urlToFile map[string]string
	requested []string
}

func (f *fakeStore) Put(ctx context.Context, u, contentType string, body io.ReadSeeker) error {
	return fmt.Errorf("not implemented")
}

func (f *fakeStore) Get(ctx context.Context, u string) (io.ReadCloser, error) {
	f.m.Lock()
	defer f.m.Unlock()
	f.requested = append(f.requested, "GET "+u)
	contents, ok := f.urlToFile[u]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(strings.NewReader(contents)), nil
}

func (f *fakeStore) GetSize(ctx context.Context, u string) (int64, error) {
	f.m.Lock()
	defer f.m.Unlock()
	f.requested = append(f.requested, "HEAD "+u)
	contents, ok := f.urlToFile[u]
	if !ok {
		return 0, fs.ErrNotExist
	}
	return int64(len(contents)), nil
}

const (
	helloPath = "/nix/store/9wr3gaww7d6rg7dx43qaicpxagmv8x4l-hello-2.12.3"
	iconvPath = "/nix/store/j79ib8jw7p73431fxkx7n9590h4kb0gx-libiconv-115.100.1"
)

// formatNarinfo returns a narinfo file for storePath, with a NAR file at narName that is fileSize bytes long.
func formatNarinfo(storePath, narName string, fileSize int) string {
	return fmt.Sprintf(`StorePath: %s
URL: nar/%s
Compression: xz
FileHash: sha256:1wmgzwn16kwn9jbivp1zz9mbha98q92bqslxzh9232a15xr9l61q
FileSize: %d
NarHash: sha256:0922pcxyqgghh5gyx7rx5waqamv4jbakasynsadn9y6ci4pyp17k
NarSize: 113096
References: j79ib8jw7p73431fxkx7n9590h4kb0gx-libiconv-115.100.1
`, storePath, narName, fileSize)
}

func createCompleteCache() map[string]string {
	return map[string]string{
		"file:///cache/9wr3gaww7d6rg7dx43qaicpxagmv8x4l.narinfo": formatNarinfo(helloPath, "hello.nar.xz", 5),
		"file:///cache/nar/hello.nar.xz":                         "hello",
		"file:///cache/j79ib8jw7p73431fxkx7n9590h4kb0gx.narinfo": formatNarinfo(iconvPath, "iconv.nar.xz", 5),
		"file:///cache/nar/iconv.nar.xz":                         "iconv",
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name     string
		modify   map[string]string
		remove   []string
		expected []Problem
	}{
		{
			name: "a complete binary cache has no problems",
		},
		{
			name:     "a missing narinfo file is a problem",
			remove:   []string{"file:///cache/9wr3gaww7d6rg7dx43qaicpxagmv8x4l.narinfo"},
			expected: []Problem{{StorePath: helloPath, Reason: "missing narinfo file file:///cache/9wr3gaww7d6rg7dx43qaicpxagmv8x4l.narinfo"}},
		},
		{
			name:     "a missing NAR file is a problem",
			remove:   []string{"file:///cache/nar/iconv.nar.xz"},
			expected: []Problem{{StorePath: iconvPath, Reason: "missing NAR file file:///cache/nar/iconv.nar.xz"}},
		},
		{
			name:     "a truncated NAR file is a problem",
			modify:   map[string]string{"file:///cache/nar/hello.nar.xz": "hel"},
			expected: []Problem{{StorePath: helloPath, Reason: "NAR file file:///cache/nar/hello.nar.xz is 3 bytes, expected 5"}},
		},
		{
			name:     "a narinfo file for another store path is a problem",
			modify:   map[string]string{"file:///cache/9wr3gaww7d6rg7dx43qaicpxagmv8x4l.narinfo": formatNarinfo(iconvPath, "iconv.nar.xz", 5)},
			expected: []Problem{{StorePath: helloPath, Reason: "narinfo file file:///cache/9wr3gaww7d6rg7dx43qaicpxagmv8x4l.narinfo is for " + iconvPath}},
		},
		{
			name:   "problems are sorted by store path",
			remove: []string{"file:///cache/nar/hello.nar.xz", "file:///cache/nar/iconv.nar.xz"},
			expected: []Problem{
				{StorePath: helloPath, Reason: "missing NAR file file:///cache/nar/hello.nar.xz"},
				{StorePath: iconvPath, Reason: "missing NAR file file:///cache/nar/iconv.nar.xz"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			urlToFile := createCompleteCache()
			for u, contents := range tt.modify {
				urlToFile[u] = contents
			}
			for _, u := range tt.remove {
				delete(urlToFile, u)
			}
			c := NewChecker(slog.New(slog.DiscardHandler), &fakeStore{urlToFile: urlToFile}, "file:///cache")

			problems, err := c.Check(t.Context(), []string{iconvPath, helloPath})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if diff := cmp.Diff(tt.expected, problems); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestCheckReadsNARSizesWithoutDownloading(t *testing.T) {
	store := &fakeStore{urlToFile: createCompleteCache()}
	c := NewChecker(slog.New(slog.DiscardHandler), store, "file:///cache")
	c.Concurrency = 1

	if _, err := c.Check(t.Context(), []string{helloPath}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := []string{
		"GET file:///cache/9wr3gaww7d6rg7dx43qaicpxagmv8x4l.narinfo",
		"HEAD file:///cache/nar/hello.nar.xz",
	}
	if diff := cmp.Diff(expected, store.requested); diff != "" {
		t.Error(diff)
	}
}
