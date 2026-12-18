package nixcmd

import (
	"fmt"
	"io"
	"os/exec"
)

// SignAllPaths signs every path in the store at storeURL with the Nix secret key in the file at secretKeyPath.
func SignAllPaths(stdout, stderr io.Writer, storeURL, secretKeyPath string) (err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return fmt.Errorf("failed to find nix on path: %w", err)
	}

	cmd := exec.Command(nixPath, "store", "sign", "--all", "--store", storeURL, "--key-file", secretKeyPath)
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stdout = w
	cmd.Stderr = w
	if err = closer(cmd.Run()); err != nil {
		return fmt.Errorf("failed to run nix store sign: %w", err)
	}
	return nil
}
