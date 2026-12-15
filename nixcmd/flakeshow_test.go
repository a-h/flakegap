package nixcmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestFlakeShowDerivations(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		expected []string
	}{
		{
			name: "derivations for the target system are found, and outputs of unknown type are skipped",
			file: "package-with-unknown-output.json",
			expected: []string{
				".#packages.x86_64-linux.default",
			},
		},
		{
			name: "packages and development shells for the target system are found",
			file: "packages-and-devshells.json",
			expected: []string{
				".#devShells.x86_64-linux.default",
				".#packages.x86_64-linux.default",
				".#packages.x86_64-linux.docker-image",
			},
		},
		{
			name: "derivations in the flake schemas inventory format of Determinate Nix are found",
			file: "determinate-nix-inventory.json",
			expected: []string{
				".#devShells.x86_64-linux.default",
				".#packages.x86_64-linux.app-docker-image",
				".#packages.x86_64-linux.default",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input, err := os.ReadFile(filepath.Join("testdata", "flakeshow", tt.file))
			if err != nil {
				t.Fatalf("failed to read test data: %v", err)
			}
			var fso FlakeShowOutput
			if err = json.Unmarshal(input, &fso); err != nil {
				t.Fatalf("failed to unmarshal json: %v", err)
			}
			actual := fso.Derivations("x86_64", "linux")
			if diff := cmp.Diff(tt.expected, actual); diff != "" {
				t.Error(diff)
			}
		})
	}
}
