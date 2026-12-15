package manifest

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestListStorePaths(t *testing.T) {
	tests := []struct {
		name     string
		manifest Manifest
		expected []string
	}{
		{
			name: "the source and output paths are listed in sorted order",
			manifest: Manifest{
				Source: "/nix/store/bbb-source",
				Outputs: map[string][]string{
					".#packages.x86_64-linux.default":  {"/nix/store/ccc-app"},
					".#devShells.x86_64-linux.default": {"/nix/store/aaa-shell"},
				},
			},
			expected: []string{"/nix/store/aaa-shell", "/nix/store/bbb-source", "/nix/store/ccc-app"},
		},
		{
			name: "paths shared by outputs are listed once",
			manifest: Manifest{
				Source: "/nix/store/bbb-source",
				Outputs: map[string][]string{
					".#packages.x86_64-linux.default": {"/nix/store/ccc-app"},
					".#packages.x86_64-linux.app":     {"/nix/store/ccc-app"},
				},
			},
			expected: []string{"/nix/store/bbb-source", "/nix/store/ccc-app"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.expected, tt.manifest.ListStorePaths()); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestNew(t *testing.T) {
	got := New("/nix/store/bbb-source", map[string][]string{".#packages.x86_64-linux.default": {"/nix/store/ccc-app"}}, "", "", []string{"/nix/store/ccc-app", "/nix/store/aaa-lib", "/nix/store/ccc-app"}, []string{"sbom/packages.x86_64-linux.default.runtime.cdx.json"})

	expected := Manifest{
		Source:  "/nix/store/bbb-source",
		Outputs: map[string][]string{".#packages.x86_64-linux.default": {"/nix/store/ccc-app"}},
		Paths:   []string{"/nix/store/aaa-lib", "/nix/store/ccc-app"},
		SBOMs:   []string{"sbom/packages.x86_64-linux.default.runtime.cdx.json"},
	}
	if diff := cmp.Diff(expected, got); diff != "" {
		t.Error(diff)
	}
}
