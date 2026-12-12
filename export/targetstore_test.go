package export

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestNewTargetStore(t *testing.T) {
	tests := []struct {
		name       string
		rawURL     string
		signingKey string
		expected   targetStore
	}{
		{
			name:     "an empty URL is a local store in the export directory with parallel xz compression",
			expected: targetStore{URL: "file:///work/nix-store?compression=xz&parallel-compression=true", IsLocal: true},
		},
		{
			name:     "a remote store uses parallel xz compression",
			rawURL:   "https://nexus.example.com/repository/nix/",
			expected: targetStore{URL: "https://nexus.example.com/repository/nix/?compression=xz&parallel-compression=true"},
		},
		{
			name:     "compression settings in the URL take precedence",
			rawURL:   "http://localhost:8080/nix?compression=zstd&parallel-compression=false",
			expected: targetStore{URL: "http://localhost:8080/nix?compression=zstd&parallel-compression=false"},
		},
		{
			name:     "other parameters in the URL are kept",
			rawURL:   "s3://cache?region=eu-west-2",
			expected: targetStore{URL: "s3://cache?compression=xz&parallel-compression=true&region=eu-west-2"},
		},
		{
			name:       "a signing key is set as the secret-key parameter",
			rawURL:     "https://nexus.example.com/repository/nix",
			signingKey: "/keys/signing.key",
			expected:   targetStore{URL: "https://nexus.example.com/repository/nix?compression=xz&parallel-compression=true&secret-key=%2Fkeys%2Fsigning.key"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newTargetStore(tt.rawURL, "/work/nix-store", tt.signingKey)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestExcludeFromSubstituters(t *testing.T) {
	tests := []struct {
		name         string
		rawURL       string
		substituters []string
		expected     []string
	}{
		{
			name:         "the target store is excluded",
			rawURL:       "http://localhost:8080/nix",
			substituters: []string{"https://cache.nixos.org/", "http://localhost:8080/nix"},
			expected:     []string{"https://cache.nixos.org/"},
		},
		{
			name:         "the target store is excluded regardless of trailing slashes and parameters",
			rawURL:       "https://nexus.example.com/repository/nix?compression=zstd",
			substituters: []string{"https://nexus.example.com/repository/nix/?priority=10", "https://cache.nixos.org/"},
			expected:     []string{"https://cache.nixos.org/"},
		},
		{
			name:         "the target store is excluded regardless of the case of the host name",
			rawURL:       "https://Nexus.Example.com/repository/nix",
			substituters: []string{"https://nexus.example.com/repository/nix", "https://cache.nixos.org/"},
			expected:     []string{"https://cache.nixos.org/"},
		},
		{
			name:         "a substituter with a path that starts with the target store's path is kept",
			rawURL:       "https://nexus.example.com/repository/nix",
			substituters: []string{"https://nexus.example.com/repository/nix-other"},
			expected:     []string{"https://nexus.example.com/repository/nix-other"},
		},
		{
			name:         "other substituters are kept",
			rawURL:       "https://nexus.example.com/repository/nix",
			substituters: []string{"https://cache.nixos.org/", "https://nexus.example.com/repository/other"},
			expected:     []string{"https://cache.nixos.org/", "https://nexus.example.com/repository/other"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := newTargetStore(tt.rawURL, "/work/nix-store", "")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got, err := s.ExcludeFromSubstituters(tt.substituters)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}
