package sbomgenerator

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// fakeSbomnix records the directory it runs in, and its arguments, one per line, in a file named after the scope.
const fakeSbomnix = `#!/bin/sh
scope=runtime
for arg in "$@"; do
	if [ "$arg" = "--buildtime" ]; then
		scope=buildtime
	fi
done
{ pwd; printf '%s\n' "$@"; } > "$LOG_DIR/$scope.log"
`

const failingSbomnix = `#!/bin/sh
echo "sbomnix failed"
exit 1
`

func writeExecutable(t *testing.T, contents string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "sbomnix")
	if err := os.WriteFile(path, []byte(contents), 0755); err != nil {
		t.Fatalf("failed to write fake sbomnix: %v", err)
	}
	return path
}

func readLines(t *testing.T, path string) (lines []string) {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read %q: %v", path, err)
	}
	return strings.Split(strings.TrimSpace(string(contents)), "\n")
}

func TestGenerate(t *testing.T) {
	logDir := t.TempDir()
	t.Setenv("LOG_DIR", logDir)
	codeDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("failed to resolve code directory: %v", err)
	}
	outputDir := t.TempDir()
	g := New(slog.New(slog.DiscardHandler), writeExecutable(t, fakeSbomnix), codeDir)

	paths, err := g.Generate(t.Context(), ".#packages.x86_64-linux.default", outputDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	name := "packages.x86_64-linux.default"
	expectedPaths := []string{
		filepath.Join(outputDir, name+".runtime.cdx.json"),
		filepath.Join(outputDir, name+".runtime.spdx.json"),
		filepath.Join(outputDir, name+".runtime.csv"),
		filepath.Join(outputDir, name+".buildtime.cdx.json"),
		filepath.Join(outputDir, name+".buildtime.spdx.json"),
		filepath.Join(outputDir, name+".buildtime.csv"),
	}
	if diff := cmp.Diff(expectedPaths, paths); diff != "" {
		t.Errorf("unexpected paths:\n%s", diff)
	}
	expectedRuntimeRun := []string{
		codeDir,
		"--cdx", filepath.Join(outputDir, name+".runtime.cdx.json"),
		"--spdx", filepath.Join(outputDir, name+".runtime.spdx.json"),
		"--csv", filepath.Join(outputDir, name+".runtime.csv"),
		".#packages.x86_64-linux.default",
	}
	if diff := cmp.Diff(expectedRuntimeRun, readLines(t, filepath.Join(logDir, "runtime.log"))); diff != "" {
		t.Errorf("unexpected runtime sbomnix run:\n%s", diff)
	}
	expectedBuildtimeRun := []string{
		codeDir,
		"--cdx", filepath.Join(outputDir, name+".buildtime.cdx.json"),
		"--spdx", filepath.Join(outputDir, name+".buildtime.spdx.json"),
		"--csv", filepath.Join(outputDir, name+".buildtime.csv"),
		"--buildtime",
		".#packages.x86_64-linux.default",
	}
	if diff := cmp.Diff(expectedBuildtimeRun, readLines(t, filepath.Join(logDir, "buildtime.log"))); diff != "" {
		t.Errorf("unexpected build time sbomnix run:\n%s", diff)
	}
}

func TestGenerateReturnsAnErrorWhenSbomnixFails(t *testing.T) {
	g := New(slog.New(slog.DiscardHandler), writeExecutable(t, failingSbomnix), t.TempDir())
	g.Stdout = io.Discard
	g.Stderr = io.Discard

	_, err := g.Generate(t.Context(), ".#packages.x86_64-linux.default", t.TempDir())

	expected := `failed to generate runtime SBOM of ".#packages.x86_64-linux.default": exit status 1`
	var actual string
	if err != nil {
		actual = err.Error()
	}
	if diff := cmp.Diff(expected, actual); diff != "" {
		t.Error(diff)
	}
}

func TestConvertRefToFileName(t *testing.T) {
	tests := []struct {
		name     string
		ref      string
		expected string
	}{
		{name: "the attribute path of a reference to the flake is used", ref: ".#packages.x86_64-linux.default", expected: "packages.x86_64-linux.default"},
		{name: "the attribute path of a reference to another flake is used", ref: "github:a-h/flakegap/v0.0.117#packages.x86_64-linux.default", expected: "packages.x86_64-linux.default"},
		{name: "a reference without an attribute path is named default", ref: ".#", expected: "default"},
		{name: "characters that are unsafe in a file name are replaced", ref: `.#packages.x86_64-linux."my package"`, expected: "packages.x86_64-linux._my_package_"},
		{name: "a store path is used without its directory separators", ref: "/nix/store/abc-hello", expected: "_nix_store_abc-hello"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.expected, convertRefToFileName(tt.ref)); diff != "" {
				t.Error(diff)
			}
		})
	}
}
