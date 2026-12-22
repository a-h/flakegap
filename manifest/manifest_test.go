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

func TestListAllStorePaths(t *testing.T) {
	tests := []struct {
		name     string
		manifest Manifest
		expected []string
	}{
		{
			name: "every path, the source, the outputs, and flakegap are listed once in sorted order",
			manifest: Manifest{
				Source:   "/nix/store/bbb-source",
				Outputs:  map[string][]string{".#packages.x86_64-linux.default": {"/nix/store/ccc-app"}},
				Flakegap: "/nix/store/ddd-flakegap",
				Paths:    []string{"/nix/store/aaa-lib", "/nix/store/ccc-app"},
			},
			expected: []string{"/nix/store/aaa-lib", "/nix/store/bbb-source", "/nix/store/ccc-app", "/nix/store/ddd-flakegap"},
		},
		{
			name: "a manifest without paths lists the source and the outputs",
			manifest: Manifest{
				Source:  "/nix/store/bbb-source",
				Outputs: map[string][]string{".#packages.x86_64-linux.default": {"/nix/store/ccc-app"}},
			},
			expected: []string{"/nix/store/bbb-source", "/nix/store/ccc-app"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.expected, tt.manifest.ListAllStorePaths()); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestListFiles(t *testing.T) {
	m := Manifest{
		SetupFiles: []string{"flakegap-x86_64-linux", "nix-2.36.0-x86_64-linux.tar.xz"},
		SBOMs:      []string{"sbom/packages.x86_64-linux.default.runtime.cdx.json"},
	}

	got, err := m.ListFiles()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := []string{"flakegap-x86_64-linux", "nix-2.36.0-x86_64-linux.tar.xz", "sbom/packages.x86_64-linux.default.runtime.cdx.json"}
	if diff := cmp.Diff(expected, got); diff != "" {
		t.Error(diff)
	}
}

func TestListFilesErrors(t *testing.T) {
	tests := []struct {
		name     string
		manifest Manifest
	}{
		{name: "a parent directory element is an error", manifest: Manifest{SBOMs: []string{"../other.json"}}},
		{name: "an absolute path is an error", manifest: Manifest{SetupFiles: []string{"/etc/passwd"}}},
		{name: "a URL is an error", manifest: Manifest{SetupFiles: []string{"https://example.com/flakegap"}}},
		{name: "the directory of the manifest is an error", manifest: Manifest{SetupFiles: []string{"."}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.manifest.ListFiles(); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestNew(t *testing.T) {
	got := New("/nix/store/bbb-source", map[string][]string{".#packages.x86_64-linux.default": {"/nix/store/ccc-app"}}, "", "", []string{"/nix/store/ccc-app", "/nix/store/aaa-lib", "/nix/store/ccc-app"}, []string{"flakegap-x86_64-linux"}, []string{"sbom/packages.x86_64-linux.default.runtime.cdx.json"})

	expected := Manifest{
		Source:     "/nix/store/bbb-source",
		Outputs:    map[string][]string{".#packages.x86_64-linux.default": {"/nix/store/ccc-app"}},
		Paths:      []string{"/nix/store/aaa-lib", "/nix/store/ccc-app"},
		SetupFiles: []string{"flakegap-x86_64-linux"},
		SBOMs:      []string{"sbom/packages.x86_64-linux.default.runtime.cdx.json"},
	}
	if diff := cmp.Diff(expected, got); diff != "" {
		t.Error(diff)
	}
}
