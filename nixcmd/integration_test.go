package nixcmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// nixTestVersions lists the Nix versions to test, one per supported NixOS release.
// Update when a new stable NixOS release ships and drop the oldest entry.
var nixTestVersions = []struct {
	name string
	ref  string
}{
	{name: "nixos-25.11", ref: "github:NixOS/nixpkgs/nixos-25.11#nix"},
	{name: "nixos-26.05", ref: "github:NixOS/nixpkgs/nixos-26.05#nix"},
	{name: "nixos-unstable", ref: "github:NixOS/nixpkgs/nixos-unstable#nix"},
}

// getNixBinary returns the path to the nix binary for the given flake reference.
func getNixBinary(t *testing.T, ref string) (bin string) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping Nix version download in short mode")
	}
	cmd := exec.Command("nix", "build", ref, "--no-link", "--print-out-paths")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("nix build %s: %v\n%s", ref, err, string(out))
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasSuffix(line, "-man") || strings.HasSuffix(line, "-dev") {
			continue
		}
		p := filepath.Join(line, "bin", "nix")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Fatalf("no nix binary found in build output for %s", ref)
	return ""
}

func TestFlakeShowOutputCanBeParsed(t *testing.T) {
	for _, v := range nixTestVersions {
		t.Run(v.name, func(t *testing.T) {
			bin := getNixBinary(t, v.ref)
			t.Setenv("PATH", filepath.Dir(bin)+":"+os.Getenv("PATH"))

			var stdout, stderr bytes.Buffer
			op, err := FlakeShow(&stdout, &stderr, "..")
			if err != nil {
				t.Fatalf("FlakeShow failed: %v\nstderr: %s", err, stderr.String())
			}
			drvs := op.Derivations("x86_64", "linux")
			if len(drvs) == 0 {
				t.Error("no x86_64-linux derivations found in flake show output")
			}
		})
	}
}

func TestPathInfoOutputCanBeParsed(t *testing.T) {
	for _, v := range nixTestVersions {
		t.Run(v.name, func(t *testing.T) {
			bin := getNixBinary(t, v.ref)
			// Use the nix store path of the binary itself as a known, already-fetched path.
			storePath := filepath.Dir(filepath.Dir(bin))
			t.Setenv("PATH", filepath.Dir(bin)+":"+os.Getenv("PATH"))

			var stdout, stderr bytes.Buffer
			paths, err := PathInfo(&stdout, &stderr, "..", false, false, storePath)
			if err != nil {
				t.Fatalf("PathInfo failed: %v\nstderr: %s", err, stderr.String())
			}
			if len(paths) == 0 {
				t.Errorf("no paths returned for store path %s", storePath)
			}
			if strings.Contains(stderr.String(), "--json-format") {
				t.Errorf("unexpected --json-format deprecation warning in stderr: %s", stderr.String())
			}
		})
	}
}

func TestSignAllPathsSignsEveryPathInABinaryCache(t *testing.T) {
	for _, v := range nixTestVersions {
		t.Run(v.name, func(t *testing.T) {
			bin := getNixBinary(t, v.ref)
			t.Setenv("PATH", filepath.Dir(bin)+":"+os.Getenv("PATH"))
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "flakegap-sign-test.txt"), []byte("flakegap sign test\n"), 0644); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}
			var stdout, stderr bytes.Buffer
			storePath, err := AddPathToStore(&stdout, &stderr, filepath.Join(dir, "flakegap-sign-test.txt"))
			if err != nil {
				t.Fatalf("AddPathToStore failed: %v\nstderr: %s", err, stderr.String())
			}
			storeDir := filepath.Join(dir, "store")
			storeURL := "file://" + storeDir + "?compression=none"
			if err = CopyTo(&stdout, &stderr, dir, storeURL, false, storePath); err != nil {
				t.Fatalf("CopyTo failed: %v\nstderr: %s", err, stderr.String())
			}
			keyPath := filepath.Join(dir, "signing.key")
			key, err := exec.Command("nix", "key", "generate-secret", "--key-name", "flakegap-test-1").Output()
			if err != nil {
				t.Fatalf("failed to generate signing key: %v", err)
			}
			if err = os.WriteFile(keyPath, key, 0600); err != nil {
				t.Fatalf("failed to write signing key: %v", err)
			}

			if err = SignAllPaths(&stdout, &stderr, storeURL, keyPath); err != nil {
				t.Fatalf("SignAllPaths failed: %v\nstderr: %s", err, stderr.String())
			}

			expected := map[string][]string{storePath: {"flakegap-test-1"}}
			if diff := cmp.Diff(expected, readStorePathToSignatureKeyNames(t, storeDir)); diff != "" {
				t.Error(diff)
			}
		})
	}
}

// readStorePathToSignatureKeyNames returns the names of the keys in the Sig lines of each narinfo file in storeDir.
func readStorePathToSignatureKeyNames(t *testing.T, storeDir string) (storePathToKeyNames map[string][]string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(storeDir, "*.narinfo"))
	if err != nil {
		t.Fatalf("failed to list narinfo files: %v", err)
	}
	storePathToKeyNames = make(map[string][]string)
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("failed to read %q: %v", file, err)
		}
		var storePath string
		var keyNames []string
		for line := range strings.Lines(string(content)) {
			k, v, _ := strings.Cut(strings.TrimSpace(line), ": ")
			switch k {
			case "StorePath":
				storePath = v
			case "Sig":
				name, _, _ := strings.Cut(v, ":")
				keyNames = append(keyNames, name)
			}
		}
		storePathToKeyNames[storePath] = keyNames
	}
	return storePathToKeyNames
}
