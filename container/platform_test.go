package container

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestNewPlatform(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected Platform
	}{
		{name: "docker amd64 platforms are parsed", input: "linux/amd64", expected: linuxAMD64},
		{name: "nix x86_64 systems are parsed", input: "x86_64-linux", expected: linuxAMD64},
		{name: "docker arm64 platforms are parsed", input: "linux/arm64", expected: linuxARM64},
		{name: "nix aarch64 systems are parsed", input: "aarch64-linux", expected: linuxARM64},
		{name: "bare architectures are parsed", input: "aarch64", expected: linuxARM64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual, err := NewPlatform(tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, actual); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestNewPlatformReturnsAnErrorForUnknownPlatforms(t *testing.T) {
	_, err := NewPlatform("windows/amd64")
	if diff := cmp.Diff(`unknown docker platform "windows/amd64"`, err.Error()); diff != "" {
		t.Error(diff)
	}
}

func TestPlatformStringFormatsADockerPlatform(t *testing.T) {
	if diff := cmp.Diff("linux/arm64", linuxARM64.String()); diff != "" {
		t.Error(diff)
	}
}
