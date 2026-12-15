//go:build integration

package remote

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/flakegap/manifest"
	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/nixcmd"
	"github.com/a-h/flakegap/store"
	"github.com/google/go-cmp/cmp"
)

const (
	nixVersion        = "2.36.0"
	cacheNixOSOrgKey  = "cache.nixos.org-1:6NCHdD59X431o0gWypbMrAURkbJ16ZPMQFGspcDShjY="
	untrustedKeyError = "lacks a signature by a trusted key"
)

// TestExportToBinaryCache exports testproject to each binary cache server started by `xc services-run`, and imports
// it into empty stores. Each store is in a directory (store = local?root=...), because the local store already
// contains the exported paths, so an import into it would not copy or check them.
func TestExportToBinaryCache(t *testing.T) {
	tests := []struct {
		name        string
		cacheURL    string
		manifestURL string
		env         map[string]string
		// s3EndpointURL is the endpoint of an S3 server, whose buckets are copied to disk with aws s3 sync, or empty.
		s3EndpointURL string
	}{
		{
			name:        "depot",
			cacheURL:    "http://127.0.0.1:43408/nix",
			manifestURL: "http://127.0.0.1:43408/raw/flakegap/testproject.json",
		},
		{
			name:        "nexus",
			cacheURL:    "http://127.0.0.1:48081/repository/nix",
			manifestURL: "http://127.0.0.1:48081/repository/raw/flakegap/testproject.json",
		},
		{
			name:        "s3",
			cacheURL:    "s3://nix?endpoint=127.0.0.1:43410&scheme=http",
			manifestURL: "s3://raw/flakegap/testproject.json?endpoint=127.0.0.1:43410&scheme=http",
			env: map[string]string{
				"AWS_ACCESS_KEY_ID":     "flakegap-test",
				"AWS_SECRET_ACCESS_KEY": "flakegap-test-secret",
				"AWS_DEFAULT_REGION":    "us-east-1",
			},
			s3EndpointURL: "http://127.0.0.1:43410",
		},
	}
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("failed to find the repository: %v", err)
	}
	signingKey := filepath.Join(repo, ".services", "signing.key")
	publicKey, err := nixcmd.ConvertSecretKeyToPublic(io.Discard, os.Stderr, signingKey)
	if err != nil {
		t.Fatalf("failed to read the signing key created by services-run: %v", err)
	}
	netrcFile := filepath.Join(repo, "testproject", "remote", "netrc")
	credentials, err := netrc.ParseFile(netrcFile)
	if err != nil {
		t.Fatalf("failed to read netrc file: %v", err)
	}
	system, err := exec.Command("nix", "eval", "--impure", "--raw", "--expr", "builtins.currentSystem").Output()
	if err != nil {
		t.Fatalf("failed to get the current system: %v", err)
	}
	architecture, platform, _ := strings.Cut(string(system), "-")
	work := createWorkDir(t)
	flakegap := filepath.Join(work, "flakegap")
	if output, err := runCommand(repo, nil, "go", "build", "-o", flakegap, "./cmd/flakegap"); err != nil {
		t.Fatalf("failed to build flakegap: %v\n%s", err, output)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The environment is read by the test's own S3 requests, and by the flakegap and nix processes.
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			dir := filepath.Join(work, tt.name)
			project := filepath.Join(dir, "testproject")
			copyTestProject(t, repo, project)
			nixConfig := "netrc-file = " + netrcFile
			exportArgs := []string{"export",
				"-architecture", architecture,
				"-platform", platform,
				"-temporary-path", dir,
				"-target-store", tt.cacheURL,
				"-manifest-url", tt.manifestURL,
				"-signing-key", signingKey,
				"-nix-version", nixVersion,
				"-sbom",
				// sbomnix is built from the flakegap flake, so the working tree is used, because a published version
				// may not have the sbomnix package.
				"-flakegap-ref", repo,
			}

			var firstExport string
			if !t.Run("the export succeeds", func(t *testing.T) {
				var err error
				firstExport, err = runCommand(project, []string{"NIX_CONFIG=" + nixConfig}, flakegap, exportArgs...)
				if err != nil {
					t.Fatalf("export failed: %v", err)
				}
			}) {
				return
			}

			t.Run("a check finds every file of the export in the binary cache", func(t *testing.T) {
				if output, err := runCommand(dir, []string{"NIX_CONFIG=" + nixConfig}, flakegap, "check", "-from", tt.cacheURL, "-manifest-url", tt.manifestURL); err != nil {
					t.Errorf("check failed: %v\n%s", err, output)
				}
			})

			t.Run("the manifest lists a runtime and a build time SBOM of each output, which can be downloaded", func(t *testing.T) {
				manifestPath := filepath.Join(dir, "manifest.json")
				downloadFile(t, credentials, tt.manifestURL, "testproject.json", manifestPath)
				m := readManifest(t, manifestPath)
				var expected []string
				for _, ref := range slices.Sorted(maps.Keys(m.Outputs)) {
					name := "sbom/" + strings.TrimPrefix(ref, ".#")
					for _, scope := range []string{"runtime", "buildtime"} {
						expected = append(expected, name+"."+scope+".cdx.json", name+"."+scope+".spdx.json", name+"."+scope+".csv")
					}
				}
				slices.Sort(expected)
				if diff := cmp.Diff(expected, slices.Sorted(slices.Values(m.SBOMs))); diff != "" {
					t.Errorf("unexpected SBOMs:\n%s", diff)
				}
				for _, name := range m.SBOMs {
					downloadFile(t, credentials, tt.manifestURL, name, filepath.Join(dir, path.Base(name)))
				}
			})

			t.Run("flakegap and the Nix installer can be downloaded from next to the manifest", func(t *testing.T) {
				binary := filepath.Join(dir, "flakegap-downloaded")
				downloadFile(t, credentials, tt.manifestURL, "flakegap-"+string(system), binary)
				if err := os.Chmod(binary, 0755); err != nil {
					t.Fatalf("failed to make flakegap executable: %v", err)
				}
				if output, err := runCommand(dir, nil, binary, "version"); err != nil {
					t.Errorf("downloaded flakegap failed to run: %v\n%s", err, output)
				}
				installerName := "nix-" + nixVersion + "-" + string(system)
				installer := filepath.Join(dir, "nix.tar.xz")
				downloadFile(t, credentials, tt.manifestURL, installerName+".tar.xz", installer)
				if output, err := runCommand(dir, nil, "tar", "-tJf", installer, installerName+"/install"); err != nil {
					t.Errorf("installer does not contain the install script: %v\n%s", err, output)
				}
			})

			t.Run("an import fails when the signing key is not trusted", func(t *testing.T) {
				output, err := runCommand(dir, []string{"NIX_CONFIG=" + nixConfig + "\nstore = local?root=" + filepath.Join(dir, "untrusted") + "\ntrusted-public-keys = " + cacheNixOSOrgKey},
					flakegap, "import", "-from", tt.cacheURL, "-manifest-url", tt.manifestURL, "-code-path", filepath.Join(dir, "untrusted-code"))
				if err == nil {
					t.Fatal("imported paths that are not signed by a trusted key")
				}
				if !strings.Contains(output, untrustedKeyError) {
					t.Errorf("expected the import to fail with %q", untrustedKeyError)
				}
			})

			t.Run("an import with -no-check-sigs succeeds when the signing key is not trusted", func(t *testing.T) {
				_, err := runCommand(dir, []string{"NIX_CONFIG=" + nixConfig + "\nstore = local?root=" + filepath.Join(dir, "unchecked") + "\ntrusted-public-keys = " + cacheNixOSOrgKey},
					flakegap, "import", "-from", tt.cacheURL, "-manifest-url", tt.manifestURL, "-code-path", filepath.Join(dir, "unchecked-code"), "-no-check-sigs")
				if err != nil {
					t.Fatalf("import failed: %v", err)
				}
			})

			t.Run("an import succeeds when the signing key is trusted, and the source code matches the export", func(t *testing.T) {
				code := filepath.Join(dir, "code")
				_, err := runCommand(dir, []string{"NIX_CONFIG=" + nixConfig + "\nstore = local?root=" + filepath.Join(dir, "trusted") + "\ntrusted-public-keys = " + publicKey},
					flakegap, "import", "-from", tt.cacheURL, "-manifest-url", tt.manifestURL, "-code-path", code)
				if err != nil {
					t.Fatalf("import failed: %v", err)
				}
				if output, err := runCommand(code, nil, "git", "diff", "--exit-code", "HEAD"); err != nil {
					t.Errorf("imported source code is not a git repository without changes: %v\n%s", err, output)
				}
				if diff := cmp.Diff(readFileHashes(t, project), readFileHashes(t, code)); diff != "" {
					t.Error(diff)
				}
			})

			if tt.s3EndpointURL != "" {
				t.Run("an export with the wrong credentials fails before it builds anything", func(t *testing.T) {
					output, err := runCommand(project, []string{"NIX_CONFIG=" + nixConfig, "AWS_SECRET_ACCESS_KEY=wrong"}, flakegap, exportArgs...)
					if err == nil {
						t.Fatal("export succeeded with the wrong credentials")
					}
					if !strings.Contains(output, "failed to write to the directory of the manifest URL") {
						t.Error("expected the export to fail to write to the directory of the manifest URL")
					}
					if strings.Contains(output, "Exporting Nix closures") {
						t.Error("expected the export to fail before exporting Nix closures")
					}
				})

				t.Run("a copy of the buckets on disk can be checked and imported", func(t *testing.T) {
					disk := filepath.Join(dir, "disk")
					for _, bucket := range []string{"nix", "raw"} {
						if output, err := runCommand(dir, nil, "aws", "s3", "sync", "--endpoint-url", tt.s3EndpointURL, "s3://"+bucket, filepath.Join(disk, bucket)); err != nil {
							t.Fatalf("failed to copy the %s bucket to disk: %v\n%s", bucket, err, output)
						}
					}
					cacheURL := "file://" + filepath.Join(disk, "nix")
					manifestURL := "file://" + filepath.Join(disk, "raw", "flakegap", "testproject.json")
					if output, err := runCommand(dir, nil, flakegap, "check", "-from", cacheURL, "-manifest-url", manifestURL); err != nil {
						t.Fatalf("check of the copy failed: %v\n%s", err, output)
					}
					code := filepath.Join(dir, "disk-code")
					_, err := runCommand(dir, []string{"NIX_CONFIG=" + nixConfig + "\nstore = local?root=" + filepath.Join(dir, "disk-store") + "\ntrusted-public-keys = " + publicKey},
						flakegap, "import", "-from", cacheURL, "-manifest-url", manifestURL, "-code-path", code)
					if err != nil {
						t.Fatalf("import from the copy failed: %v", err)
					}
					if diff := cmp.Diff(readFileHashes(t, project), readFileHashes(t, code)); diff != "" {
						t.Error(diff)
					}
				})

				t.Run("a check of a copy on disk finds a missing NAR file", func(t *testing.T) {
					disk := filepath.Join(dir, "disk")
					nars, err := filepath.Glob(filepath.Join(disk, "nix", "nar", "*"))
					if err != nil || len(nars) == 0 {
						t.Fatalf("failed to find NAR files in the copy: %v", err)
					}
					if err = os.Remove(nars[0]); err != nil {
						t.Fatalf("failed to remove a NAR file: %v", err)
					}
					output, err := runCommand(dir, nil, flakegap, "check", "-from", "file://"+filepath.Join(disk, "nix"), "-manifest-url", "file://"+filepath.Join(disk, "raw", "flakegap", "testproject.json"))
					if err == nil {
						t.Fatal("check passed with a missing NAR file")
					}
					if !strings.Contains(output, "missing NAR file file://"+nars[0]) {
						t.Errorf("expected the check to report the missing NAR file %q", nars[0])
					}
				})
			}

			t.Run("a second export with the binary cache as a substituter selects the same build inputs", func(t *testing.T) {
				secondExport, err := runCommand(project, []string{"NIX_CONFIG=" + nixConfig + "\nextra-substituters = " + tt.cacheURL}, flakegap, exportArgs...)
				if err != nil {
					t.Fatalf("export failed: %v", err)
				}
				if diff := cmp.Diff(filterBuildInputSelections(firstExport), filterBuildInputSelections(secondExport)); diff != "" {
					t.Error(diff)
				}
			})
		})
	}
}

// createWorkDir creates a directory in ~/.cache, and removes it when the test ends. Stores in the directory contain
// read-only files and directories, so they are made writable before removal.
func createWorkDir(t *testing.T) (dir string) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("failed to find home directory: %v", err)
	}
	if err = os.MkdirAll(filepath.Join(home, ".cache"), 0755); err != nil {
		t.Fatalf("failed to create cache directory: %v", err)
	}
	dir, err = os.MkdirTemp(filepath.Join(home, ".cache"), "flakegap-remote-test")
	if err != nil {
		t.Fatalf("failed to create work directory: %v", err)
	}
	t.Cleanup(func() {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			return os.Chmod(path, 0755)
		})
		if err != nil {
			t.Errorf("failed to make work directory writable: %v", err)
		}
		if err = os.RemoveAll(dir); err != nil {
			t.Errorf("failed to remove work directory: %v", err)
		}
	})
	return dir
}

// runCommand runs name in dir with env added to the environment, and writes its output to stderr as well as
// returning it.
func runCommand(dir string, env []string, name string, args ...string) (output string, err error) {
	var buf bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = io.MultiWriter(&buf, os.Stderr)
	cmd.Stderr = cmd.Stdout
	err = cmd.Run()
	return buf.String(), err
}

// copyTestProject copies the files in testproject that git would add, except for the remote and ubuntu tests, to
// dst, and commits them to a new git repository.
func copyTestProject(t *testing.T, repo, dst string) {
	t.Helper()
	files, err := exec.Command("git", "-C", repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "testproject").Output()
	if err != nil {
		t.Fatalf("failed to list testproject files: %v", err)
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(files), "\x00"), "\x00") {
		if strings.HasPrefix(name, "testproject/remote/") || strings.HasPrefix(name, "testproject/ubuntu/") {
			continue
		}
		copyFile(t, filepath.Join(repo, name), filepath.Join(dst, strings.TrimPrefix(name, "testproject/")))
	}
	if err = os.WriteFile(filepath.Join(dst, ".gitignore"), []byte("result\n"), 0644); err != nil {
		t.Fatalf("failed to write .gitignore: %v", err)
	}
	gitCommands := [][]string{
		{"init", "--quiet"},
		{"add", "--all"},
		{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "--message", "test"},
	}
	for _, args := range gitCommands {
		if output, err := runCommand(dst, nil, "git", args...); err != nil {
			t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, output)
		}
	}
}

// copyFile copies the file or symbolic link at src to dst, and keeps the permissions of a file.
func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		t.Fatalf("failed to create directory for %q: %v", dst, err)
	}
	info, err := os.Lstat(src)
	if err != nil {
		t.Fatalf("failed to stat %q: %v", src, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			t.Fatalf("failed to read link %q: %v", src, err)
		}
		if err = os.Symlink(target, dst); err != nil {
			t.Fatalf("failed to create link %q: %v", dst, err)
		}
		return
	}
	contents, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("failed to read %q: %v", src, err)
	}
	if err = os.WriteFile(dst, contents, info.Mode().Perm()); err != nil {
		t.Fatalf("failed to write %q: %v", dst, err)
	}
}

// downloadFile downloads the file called name from the directory of manifestURL to path.
func downloadFile(t *testing.T, credentials netrc.Netrc, manifestURL, name, path string) {
	t.Helper()
	u, err := store.ResolveSiblingURL(manifestURL, name)
	if err != nil {
		t.Fatalf("invalid manifest URL: %v", err)
	}
	files, err := store.New(t.Context(), slog.New(slog.DiscardHandler), credentials, u)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	body, err := files.Get(t.Context(), u)
	if err != nil {
		t.Fatalf("failed to download %q: %v", name, err)
	}
	defer body.Close()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("failed to create %q: %v", path, err)
	}
	if _, err = io.Copy(f, body); err != nil {
		t.Fatalf("failed to download %q: %v", name, err)
	}
	if err = f.Close(); err != nil {
		t.Fatalf("failed to write %q: %v", path, err)
	}
}

// readManifest reads the manifest at path.
func readManifest(t *testing.T, path string) (m manifest.Manifest) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("failed to open manifest: %v", err)
	}
	defer f.Close()
	if err = json.NewDecoder(f).Decode(&m); err != nil {
		t.Fatalf("failed to decode manifest: %v", err)
	}
	return m
}

// readFileHashes returns the SHA-256 hash of each file, and the target of each symbolic link, in dir, keyed by
// relative path. The .git directory and the result link are skipped.
func readFileHashes(t *testing.T, dir string) (pathToHash map[string]string) {
	t.Helper()
	pathToHash = make(map[string]string)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == ".git" || rel == "result" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			pathToHash[rel] = "link to " + target
			return nil
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hash := sha256.Sum256(contents)
		pathToHash[rel] = hex.EncodeToString(hash[:])
		return nil
	})
	if err != nil {
		t.Fatalf("failed to read files in %q: %v", dir, err)
	}
	return pathToHash
}

// filterBuildInputSelections returns the lines of output that log the build inputs selected for each flake output.
func filterBuildInputSelections(output string) (lines []string) {
	for line := range strings.Lines(output) {
		if strings.Contains(line, "Selected build inputs") {
			lines = append(lines, line)
		}
	}
	return lines
}
