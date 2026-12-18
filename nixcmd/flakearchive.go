package nixcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
)

// FlakeArchive copies the flake in codeDir and its inputs to targetStore, and returns their store paths.
func FlakeArchive(stdout, stderr io.Writer, codeDir, targetStore string) (paths []string, err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return nil, fmt.Errorf("failed to find nix on path: %v", err)
	}

	// Inside the Docker container, the export is hard coded to /nix-export/nix-store/
	// So, the targetStore would be file:///nix-export/nix-store/
	// See CopyTo for why lookups in the target store are not cached.
	var out bytes.Buffer
	cmd := exec.Command(nixPath, "flake", "archive", "--json", "--option", "narinfo-cache-positive-ttl", "0", "--to", targetStore)
	cmd.Dir = codeDir
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stderr = w
	cmd.Stdout = &out
	if err = closer(cmd.Run()); err != nil {
		return nil, err
	}
	return parseFlakeArchive(&out)
}

type flakeArchiveJSON struct {
	Path   string                      `json:"path"`
	Inputs map[string]flakeArchiveJSON `json:"inputs"`
}

func parseFlakeArchive(r io.Reader) (paths []string, err error) {
	var archive flakeArchiveJSON
	if err = json.NewDecoder(r).Decode(&archive); err != nil {
		return nil, fmt.Errorf("failed to decode nix flake archive output: %w", err)
	}
	// The flake's own source is always archived, so a missing path means that the output format has changed.
	if archive.Path == "" {
		return nil, fmt.Errorf("nix flake archive output has no path for the flake")
	}
	return appendFlakeArchivePaths(paths, archive), nil
}

func appendFlakeArchivePaths(paths []string, archive flakeArchiveJSON) []string {
	if archive.Path != "" {
		paths = append(paths, archive.Path)
	}
	for _, input := range archive.Inputs {
		paths = appendFlakeArchivePaths(paths, input)
	}
	return paths
}
