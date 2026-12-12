package nixcmd

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParseConfig(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected Config
	}{
		{
			name: "substituters and the netrc file are read from nix config show output",
			input: `{
  "sandbox": {"aliases": [], "defaultValue": true, "description": "", "value": true},
  "substituters": {"aliases": ["binary-caches"], "defaultValue": ["https://cache.nixos.org/"], "description": "", "value": ["https://cache.nixos.org/", "https://cache.flakehub.com/"]},
  "netrc-file": {"aliases": [], "defaultValue": "/etc/nix/netrc", "description": "", "value": "/etc/nix/netrc"}
}`,
			expected: Config{
				Substituters: []string{"https://cache.nixos.org/", "https://cache.flakehub.com/"},
				NetrcFile:    "/etc/nix/netrc",
			},
		},
		{
			name:     "an empty substituter list can be read",
			input:    `{"substituters": {"value": []}}`,
			expected: Config{Substituters: []string{}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseConfig(strings.NewReader(tt.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}
