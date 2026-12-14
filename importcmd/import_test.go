package importcmd

import "testing"

func TestArgsValidate(t *testing.T) {
	tests := []struct {
		name        string
		args        Args
		expectedErr bool
	}{
		{name: "a tarball import is valid", args: Args{ImportFileName: "nix-export.tar.gz"}},
		{
			name: "an import from a binary cache with a manifest URL is valid",
			args: Args{From: "https://nexus.example.com/repository/nix", ManifestURL: "https://nexus.example.com/repository/raw/project.json", CodePath: "code"},
		},
		{
			name: "an import from an S3 binary cache with an S3 manifest URL is valid",
			args: Args{From: "s3://cache?region=eu-west-2", ManifestURL: "s3://raw/project.json?region=eu-west-2", CodePath: "code"},
		},
		{
			name:        "a manifest URL with an unsupported scheme is rejected",
			args:        Args{From: "s3://cache?region=eu-west-2", ManifestURL: "ftp://example.com/project.json", CodePath: "code"},
			expectedErr: true,
		},
		{
			name:        "an import from a binary cache requires a manifest URL",
			args:        Args{From: "https://nexus.example.com/repository/nix", CodePath: "code"},
			expectedErr: true,
		},
		{
			name:        "an import from a binary cache requires a code path",
			args:        Args{From: "https://nexus.example.com/repository/nix", ManifestURL: "https://nexus.example.com/repository/raw/project.json"},
			expectedErr: true,
		},
		{
			name: "an import from a binary cache can skip signature checks",
			args: Args{From: "https://nexus.example.com/repository/nix", ManifestURL: "https://nexus.example.com/repository/raw/project.json", CodePath: "code", NoCheckSigs: true},
		},
		{
			name:        "a tarball import cannot set no-check-sigs",
			args:        Args{ImportFileName: "nix-export.tar.gz", NoCheckSigs: true},
			expectedErr: true,
		},
		{name: "a tarball import requires a file name", args: Args{}, expectedErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.args.Validate()
			if tt.expectedErr && err == nil {
				t.Error("expected an error")
			}
			if !tt.expectedErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}
