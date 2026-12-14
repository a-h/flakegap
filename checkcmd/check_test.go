package checkcmd

import "testing"

func TestArgsValidate(t *testing.T) {
	tests := []struct {
		name        string
		args        Args
		expectedErr bool
	}{
		{name: "a check of a copy on disk is valid", args: Args{From: "file:///mnt/disk/nix", ManifestURL: "file:///mnt/disk/raw/project.json"}},
		{name: "a check of an S3 bucket is valid", args: Args{From: "s3://nix?region=eu-west-2", ManifestURL: "s3://raw/project.json?region=eu-west-2"}},
		{name: "a check requires a binary cache", args: Args{ManifestURL: "file:///mnt/disk/raw/project.json"}, expectedErr: true},
		{name: "a check requires a manifest URL", args: Args{From: "file:///mnt/disk/nix"}, expectedErr: true},
		{name: "a manifest URL with an unsupported scheme is rejected", args: Args{From: "file:///mnt/disk/nix", ManifestURL: "ftp://example.com/project.json"}, expectedErr: true},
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
