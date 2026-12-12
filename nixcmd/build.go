package nixcmd

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Build the flake reference that can be found in codeDir.
func Build(stdout, stderr io.Writer, codeDir, ref string) (err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return fmt.Errorf("failed to find nix on path: %v", err)
	}

	// Execute.
	cmd := exec.Command(nixPath, "build", ref)
	cmd.Env = getEnv()
	cmd.Dir = codeDir

	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stderr = w
	cmd.Stdout = w
	return closer(cmd.Run())
}

// BuildWithoutLink builds ref without creating a result symlink, and returns its output paths.
func BuildWithoutLink(stdout, stderr io.Writer, ref string) (paths []string, err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return nil, fmt.Errorf("failed to find nix on path: %w", err)
	}

	var out bytes.Buffer
	cmd := exec.Command(nixPath, "build", "--no-link", "--print-out-paths", ref)
	cmd.Env = getEnv()
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stdout = &out
	cmd.Stderr = w
	if err = closer(cmd.Run()); err != nil {
		return nil, err
	}
	return strings.Fields(out.String()), nil
}
