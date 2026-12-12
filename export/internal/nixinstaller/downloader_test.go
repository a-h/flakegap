package nixinstaller

import (
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type fakeTransport struct {
	urlToBody map[string]string
}

func (f fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, ok := f.urlToBody[req.URL.String()]
	if !ok {
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestDownload(t *testing.T) {
	const installerURL = "https://releases.nixos.org/nix/nix-2.36.0/nix-2.36.0-x86_64-linux.tar.xz"
	// The SHA-256 checksum of "installer".
	const checksum = "9c0d294c05fc1d88d698034609bb81c0c69196327594e4c69d2915c80fd9850c"
	tests := []struct {
		name          string
		urlToBody     map[string]string
		expectedError bool
	}{
		{
			name: "an installer that matches its checksum is downloaded",
			urlToBody: map[string]string{
				installerURL + ".sha256": checksum + "\n",
				installerURL:             "installer",
			},
		},
		{
			name: "an installer that does not match its checksum is an error",
			urlToBody: map[string]string{
				installerURL + ".sha256": checksum + "\n",
				installerURL:             "modified installer",
			},
			expectedError: true,
		},
		{
			name: "an installer without a checksum is an error",
			urlToBody: map[string]string{
				installerURL: "installer",
			},
			expectedError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := NewDownloader(slog.New(slog.DiscardHandler))
			d.Repository.HTTPClient = &http.Client{Transport: fakeTransport{urlToBody: tt.urlToBody}}
			dir := t.TempDir()

			path, err := d.Download(t.Context(), "2.36.0", "x86_64-linux", dir)
			if tt.expectedError {
				if err == nil {
					t.Error("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if diff := cmp.Diff(filepath.Join(dir, "nix-2.36.0-x86_64-linux.tar.xz"), path); diff != "" {
				t.Error(diff)
			}
			contents, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("failed to read installer: %v", err)
			}
			if diff := cmp.Diff("installer", string(contents)); diff != "" {
				t.Error(diff)
			}
		})
	}
}
