package export

import "testing"

func TestArgsValidate(t *testing.T) {
	tests := []struct {
		name        string
		targetStore string
		manifestURL string
		exportNix   bool
		expectedErr bool
	}{
		{name: "a tarball export is valid", exportNix: true},
		{name: "a file:// target store is valid without a manifest URL", targetStore: "file:///tmp/cache", exportNix: true},
		{
			name:        "a remote target store with a manifest URL is valid",
			targetStore: "https://nexus.example.com/repository/nix",
			manifestURL: "https://nexus.example.com/repository/raw/project.json",
			exportNix:   true,
		},
		{
			name:        "a remote target store requires a manifest URL",
			targetStore: "https://nexus.example.com/repository/nix",
			exportNix:   true,
			expectedErr: true,
		},
		{
			name:        "an invalid target store URL is rejected",
			targetStore: "https://nexus.example.com:port/repository/nix",
			manifestURL: "https://nexus.example.com/repository/raw/project.json",
			exportNix:   true,
			expectedErr: true,
		},
		{
			name:        "a remote target store requires the Nix export",
			targetStore: "https://nexus.example.com/repository/nix",
			manifestURL: "https://nexus.example.com/repository/raw/project.json",
			expectedErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := Args{
				Code:           ".",
				ExportFileName: "nix-export.tar.gz",
				Architecture:   "x86_64",
				Platform:       "linux",
				ExportNix:      tt.exportNix,
				BuildInputs:    BuildInputsUncached,
				TargetStore:    tt.targetStore,
				ManifestURL:    tt.manifestURL,
			}
			err := a.Validate()
			if tt.expectedErr && err == nil {
				t.Error("expected an error")
			}
			if !tt.expectedErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}
