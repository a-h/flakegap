package narinfo

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expected    NarInfo
		expectedErr string
	}{
		{
			name: "the fields that flakegap reads are parsed",
			input: `StorePath: /nix/store/001gp43bjqzx60cg345n2slzg7131za8-hello-2.12.1
URL: nar/1w1fff338fvdw53sqgamddn1b2xgds473pv6y13gizdbqjv4i5p3.nar.xz
Compression: xz
FileHash: sha256:1w1fff338fvdw53sqgamddn1b2xgds473pv6y13gizdbqjv4i5p3
FileSize: 50088
NarHash: sha256:0yzhigwjl6bws649vcs2asa4lbs8hg93hyix187gc7s7a74w5h80
NarSize: 226552
References: 001gp43bjqzx60cg345n2slzg7131za8-hello-2.12.1 3n58xw4373jp0ljirf06d8077j15pc4j-glibc-2.37-8
Deriver: 4l1fhfmsnfwsdyxfwkp5bhpj3m7m3m69-hello-2.12.1.drv
Sig: cache.nixos.org-1:abc
`,
			expected: NarInfo{
				StorePath:  "/nix/store/001gp43bjqzx60cg345n2slzg7131za8-hello-2.12.1",
				URL:        "nar/1w1fff338fvdw53sqgamddn1b2xgds473pv6y13gizdbqjv4i5p3.nar.xz",
				FileSize:   50088,
				References: []string{"001gp43bjqzx60cg345n2slzg7131za8-hello-2.12.1", "3n58xw4373jp0ljirf06d8077j15pc4j-glibc-2.37-8"},
			},
		},
		{
			name: "keys written by newer versions of Nix are ignored",
			input: `StorePath: /nix/store/001gp43bjqzx60cg345n2slzg7131za8-hello-2.12.1
URL: nar/1w1fff338fvdw53sqgamddn1b2xgds473pv6y13gizdbqjv4i5p3.nar.xz
Provenance: {"type":"build"}
`,
			expected: NarInfo{
				StorePath: "/nix/store/001gp43bjqzx60cg345n2slzg7131za8-hello-2.12.1",
				URL:       "nar/1w1fff338fvdw53sqgamddn1b2xgds473pv6y13gizdbqjv4i5p3.nar.xz",
			},
		},
		{
			name:     "a store path without references has no references",
			input:    "StorePath: /nix/store/001gp43bjqzx60cg345n2slzg7131za8-source\nReferences:\n",
			expected: NarInfo{StorePath: "/nix/store/001gp43bjqzx60cg345n2slzg7131za8-source", References: []string{}},
		},
		{
			name:        "a line without a key and value is an error",
			input:       "StorePath\n",
			expectedErr: `invalid line "StorePath"`,
		},
		{
			name:        "a FileSize that is not a number is an error",
			input:       "FileSize: large\n",
			expectedErr: `invalid FileSize "large": strconv.ParseUint: parsing "large": invalid syntax`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual, err := Parse(strings.NewReader(tt.input))
			var actualErr string
			if err != nil {
				actualErr = err.Error()
			}
			if diff := cmp.Diff(tt.expectedErr, actualErr); diff != "" {
				t.Fatalf("unexpected error:\n%s", diff)
			}
			if tt.expectedErr != "" {
				return
			}
			if diff := cmp.Diff(tt.expected, actual); diff != "" {
				t.Errorf("unexpected narinfo:\n%s", diff)
			}
		})
	}
}
