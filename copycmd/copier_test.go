package copycmd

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

// recorder is a fake store and a fake nix copy, which records each upload and copy in the order that they happen.
type recorder struct {
	m             sync.Mutex
	urlToFile     map[string]string
	copyErr       error
	events        []string
	copiedToStore []string
}

func (r *recorder) Put(ctx context.Context, u, contentType string, body io.ReadSeeker) error {
	r.m.Lock()
	defer r.m.Unlock()
	contents, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	r.urlToFile[u] = string(contents)
	r.events = append(r.events, "PUT "+u+" "+contentType)
	return nil
}

func (r *recorder) Get(ctx context.Context, u string) (io.ReadCloser, error) {
	r.m.Lock()
	defer r.m.Unlock()
	contents, ok := r.urlToFile[u]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(strings.NewReader(contents)), nil
}

func (r *recorder) GetSize(ctx context.Context, u string) (int64, error) {
	return 0, fmt.Errorf("not implemented")
}

func (r *recorder) CopyStorePaths(stdout, stderr io.Writer, sourceStore, targetStore string, paths []string) error {
	r.m.Lock()
	defer r.m.Unlock()
	r.events = append(r.events, "nix copy --from "+sourceStore+" --to "+targetStore)
	if r.copyErr != nil {
		return r.copyErr
	}
	r.copiedToStore = append(r.copiedToStore, paths...)
	return nil
}

const sourceManifest = `{
  "source": "/nix/store/bbb-source",
  "outputs": {".#packages.x86_64-linux.default": ["/nix/store/ccc-app"]},
  "flakegap": "/nix/store/ddd-flakegap",
  "paths": ["/nix/store/aaa-lib", "/nix/store/bbb-source", "/nix/store/ccc-app"],
  "setupFiles": ["flakegap-x86_64-linux"],
  "sboms": ["sbom/app.runtime.cdx.json"],
  "addedByALaterVersion": true
}`

func createSourceFiles() map[string]string {
	return map[string]string{
		"https://depot.example.com/raw/flakegap/project.json":              sourceManifest,
		"https://depot.example.com/raw/flakegap/flakegap-x86_64-linux":     "binary",
		"https://depot.example.com/raw/flakegap/sbom/app.runtime.cdx.json": "sbom",
	}
}

func newTestCopier(r *recorder) *Copier {
	return NewCopier(slog.New(slog.DiscardHandler), r, r, r.CopyStorePaths, "https://depot.example.com/nix", "https://depot.example.com/raw/flakegap/project.json", "https://nexus.example.com/repository/nix", "https://nexus.example.com/repository/raw/project.json")
}

func TestCopy(t *testing.T) {
	r := &recorder{urlToFile: createSourceFiles()}

	if err := newTestCopier(r).Copy(t.Context()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	t.Run("the destination is checked before store paths are copied, and the manifest is uploaded last", func(t *testing.T) {
		expected := []string{
			"PUT https://nexus.example.com/repository/raw/flakegap-write-check.txt text/plain",
			"nix copy --from https://depot.example.com/nix --to https://nexus.example.com/repository/nix",
			"PUT https://nexus.example.com/repository/raw/flakegap-x86_64-linux application/octet-stream",
			"PUT https://nexus.example.com/repository/raw/sbom/app.runtime.cdx.json application/octet-stream",
			"PUT https://nexus.example.com/repository/raw/project.json application/json",
		}
		if diff := cmp.Diff(expected, r.events); diff != "" {
			t.Error(diff)
		}
	})
	t.Run("every store path in the manifest is copied", func(t *testing.T) {
		expected := []string{"/nix/store/aaa-lib", "/nix/store/bbb-source", "/nix/store/ccc-app", "/nix/store/ddd-flakegap"}
		if diff := cmp.Diff(expected, r.copiedToStore); diff != "" {
			t.Error(diff)
		}
	})
	t.Run("the files next to the manifest are copied unchanged", func(t *testing.T) {
		expected := map[string]string{
			"https://nexus.example.com/repository/raw/flakegap-x86_64-linux":     "binary",
			"https://nexus.example.com/repository/raw/sbom/app.runtime.cdx.json": "sbom",
			"https://nexus.example.com/repository/raw/project.json":              sourceManifest,
		}
		got := map[string]string{}
		for u := range expected {
			got[u] = r.urlToFile[u]
		}
		if diff := cmp.Diff(expected, got); diff != "" {
			t.Error(diff)
		}
	})
}

func TestCopyErrors(t *testing.T) {
	tests := []struct {
		name           string
		modify         map[string]string
		remove         []string
		copyErr        error
		expectedEvents []string
	}{
		{
			name:   "a missing manifest is an error, and nothing is copied",
			remove: []string{"https://depot.example.com/raw/flakegap/project.json"},
		},
		{
			name:   "a manifest with a file outside its directory is an error, and nothing is copied",
			modify: map[string]string{"https://depot.example.com/raw/flakegap/project.json": `{"source": "/nix/store/bbb-source", "sboms": ["../secret.json"]}`},
		},
		{
			name:    "a failed nix copy is an error, and the manifest is not uploaded",
			copyErr: fmt.Errorf("nix copy failed"),
			expectedEvents: []string{
				"PUT https://nexus.example.com/repository/raw/flakegap-write-check.txt text/plain",
				"nix copy --from https://depot.example.com/nix --to https://nexus.example.com/repository/nix",
			},
		},
		{
			name:   "a missing file is an error, and the manifest is not uploaded",
			remove: []string{"https://depot.example.com/raw/flakegap/sbom/app.runtime.cdx.json"},
			expectedEvents: []string{
				"PUT https://nexus.example.com/repository/raw/flakegap-write-check.txt text/plain",
				"nix copy --from https://depot.example.com/nix --to https://nexus.example.com/repository/nix",
				"PUT https://nexus.example.com/repository/raw/flakegap-x86_64-linux application/octet-stream",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &recorder{urlToFile: createSourceFiles(), copyErr: tt.copyErr}
			for u, contents := range tt.modify {
				r.urlToFile[u] = contents
			}
			for _, u := range tt.remove {
				delete(r.urlToFile, u)
			}

			if err := newTestCopier(r).Copy(t.Context()); err == nil {
				t.Fatal("expected an error")
			}

			if diff := cmp.Diff(tt.expectedEvents, r.events); diff != "" {
				t.Error(diff)
			}
		})
	}
}
