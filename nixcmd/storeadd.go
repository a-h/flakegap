package nixcmd

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// AddPathToStore adds the file or directory at path to the Nix store, and returns its store path. The store path
// name is the base name of path.
func AddPathToStore(stdout, stderr io.Writer, path string) (storePath string, err error) {
	nixPath, err := exec.LookPath("nix-store")
	if err != nil {
		return "", fmt.Errorf("failed to find nix-store on path: %w", err)
	}

	// Nix 2.18 does not have `nix store add`.
	var out bytes.Buffer
	cmd := exec.Command(nixPath, "--add", path)
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stdout = &out
	cmd.Stderr = w
	if err = closer(cmd.Run()); err != nil {
		return "", fmt.Errorf("failed to run nix-store --add: %w", err)
	}
	return strings.TrimSpace(out.String()), nil
}
