package nixcmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParseFlakeArchive(t *testing.T) {
	output := `{"inputs":{"gitignore":{"inputs":{},"path":"/nix/store/g5v3-source"},"nixpkgs":{"inputs":{"lib":{"inputs":{},"path":"/nix/store/l1b-source"}},"path":"/nix/store/0sg4-source"}},"path":"/nix/store/v36y-source"}`

	got, err := parseFlakeArchive(strings.NewReader(output))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	slices.Sort(got)

	expected := []string{"/nix/store/0sg4-source", "/nix/store/g5v3-source", "/nix/store/l1b-source", "/nix/store/v36y-source"}
	if diff := cmp.Diff(expected, got); diff != "" {
		t.Error(diff)
	}
}

func TestParseFlakeArchiveWithoutFlakePathIsAnError(t *testing.T) {
	output := `{"inputs":{"nixpkgs":{"inputs":{},"path":"/nix/store/0sg4-source"}}}`

	_, err := parseFlakeArchive(strings.NewReader(output))
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if diff := cmp.Diff("nix flake archive output has no path for the flake", err.Error()); diff != "" {
		t.Error(diff)
	}
}
