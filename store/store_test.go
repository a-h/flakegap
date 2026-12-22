package store

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/a-h/flakegap/netrc"
	"github.com/google/go-cmp/cmp"
)

func TestNew(t *testing.T) {
	tests := []struct {
		name     string
		u        string
		expected string
	}{
		{name: "http URLs use an httpstore.Store", u: "http://127.0.0.1:43408/raw/project.json", expected: "*httpstore.Store"},
		{name: "https URLs use an httpstore.Store", u: "https://nexus.example.com/repository/raw/project.json", expected: "*httpstore.Store"},
		{name: "s3 URLs use an s3store.Store", u: "s3://raw/project.json?region=eu-west-2", expected: "*s3store.Store"},
		{name: "s3 store URLs without an object key use an s3store.Store", u: "s3://nix?region=eu-west-2", expected: "*s3store.Store"},
		{name: "file URLs use a filestore.Store", u: "file:///mnt/disk/raw/project.json", expected: "filestore.Store"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, err := New(t.Context(), slog.New(slog.DiscardHandler), netrc.Netrc{}, tt.u)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, fmt.Sprintf("%T", store)); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestNewErrors(t *testing.T) {
	t.Run("a URL with an unsupported scheme is an error", func(t *testing.T) {
		if _, err := New(t.Context(), slog.New(slog.DiscardHandler), netrc.Netrc{}, "ftp://example.com/project.json"); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestResolveStoreFileURL(t *testing.T) {
	tests := []struct {
		name     string
		storeURL string
		expected string
	}{
		{
			name:     "an https store file URL removes the Nix store parameters",
			storeURL: "https://nexus.example.com/repository/nix/?compression=xz&secret-key=/keys/signing.key",
			expected: "https://nexus.example.com/repository/nix/nar/abc.nar.xz",
		},
		{
			name:     "an s3 store file URL keeps the connection parameters",
			storeURL: "s3://nix?endpoint=127.0.0.1:9000&scheme=http",
			expected: "s3://nix/nar/abc.nar.xz?endpoint=127.0.0.1:9000&scheme=http",
		},
		{
			name:     "a file store file URL is in the store directory",
			storeURL: "file:///mnt/disk/nix",
			expected: "file:///mnt/disk/nix/nar/abc.nar.xz",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveStoreFileURL(tt.storeURL, "nar/abc.nar.xz")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestValidateURL(t *testing.T) {
	tests := []struct {
		name    string
		u       string
		isValid bool
	}{
		{name: "http URLs are valid", u: "http://127.0.0.1:43408/raw/project.json", isValid: true},
		{name: "https URLs are valid", u: "https://nexus.example.com/repository/raw/project.json", isValid: true},
		{name: "s3 URLs are valid", u: "s3://cache/project.json?region=eu-west-2", isValid: true},
		{name: "s3 URLs without an object key are invalid", u: "s3://cache"},
		{name: "file URLs are valid", u: "file:///mnt/disk/raw/project.json", isValid: true},
		{name: "file URLs without a path are invalid", u: "file://"},
		{name: "ftp URLs are invalid", u: "ftp://example.com/project.json"},
		{name: "URLs without a scheme are invalid", u: "nexus.example.com/project.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateURL(tt.u)
			if tt.isValid && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if !tt.isValid && err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestResolveSiblingURL(t *testing.T) {
	tests := []struct {
		name     string
		u        string
		expected string
	}{
		{
			name:     "an https sibling is in the same directory",
			u:        "https://nexus.example.com/repository/raw/flakegap/project.json",
			expected: "https://nexus.example.com/repository/raw/flakegap/flakegap-x86_64-linux",
		},
		{
			name:     "an s3 sibling keeps the URL parameters",
			u:        "s3://cache/flakegap/project.json?endpoint=127.0.0.1:9000&scheme=http",
			expected: "s3://cache/flakegap/flakegap-x86_64-linux?endpoint=127.0.0.1:9000&scheme=http",
		},
		{
			name:     "an s3 sibling of an object at the root of the bucket is at the root of the bucket",
			u:        "s3://cache/project.json",
			expected: "s3://cache/flakegap-x86_64-linux",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveSiblingURL(tt.u, "flakegap-x86_64-linux")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestSetCompressionDefaults(t *testing.T) {
	tests := []struct {
		name     string
		storeURL string
		expected string
	}{
		{
			name:     "xz and parallel compression are added to a URL without compression parameters",
			storeURL: "https://nexus.example.com/repository/nix",
			expected: "https://nexus.example.com/repository/nix?compression=xz&parallel-compression=true",
		},
		{
			name:     "compression parameters in the URL are kept",
			storeURL: "s3://nix?compression=zstd&parallel-compression=false&region=eu-west-2",
			expected: "s3://nix?compression=zstd&parallel-compression=false&region=eu-west-2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SetCompressionDefaults(tt.storeURL)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}
