package export

import "testing"

func TestArgsValidate(t *testing.T) {
	tests := []struct {
		name        string
		targetStore string
		manifestURL string
		exportNix   bool
		sbom        bool
		flakegapRef string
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
			name:        "an S3 target store with an S3 manifest URL is valid",
			targetStore: "s3://cache?region=eu-west-2",
			manifestURL: "s3://raw/project.json?region=eu-west-2",
			exportNix:   true,
		},
		{
			name:        "a manifest URL with an unsupported scheme is rejected",
			targetStore: "s3://cache?region=eu-west-2",
			manifestURL: "ftp://example.com/project.json",
			exportNix:   true,
			expectedErr: true,
		},
		{
			name:        "an S3 manifest URL without an object key is rejected",
			targetStore: "s3://cache?region=eu-west-2",
			manifestURL: "s3://raw",
			exportNix:   true,
			expectedErr: true,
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
		{name: "an export with SBOMs is valid", exportNix: true, sbom: true, flakegapRef: "github:a-h/flakegap"},
		{name: "an export with SBOMs requires a flakegap reference", exportNix: true, sbom: true, expectedErr: true},
		{name: "an export with SBOMs requires the Nix export", sbom: true, flakegapRef: "github:a-h/flakegap", expectedErr: true},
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
				SBOM:           tt.sbom,
				FlakegapRef:    tt.flakegapRef,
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
