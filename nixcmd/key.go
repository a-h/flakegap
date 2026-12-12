package nixcmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// ConvertSecretKeyToPublic returns the public key of the Nix signing key in the file at secretKeyPath.
func ConvertSecretKeyToPublic(stdout, stderr io.Writer, secretKeyPath string) (publicKey string, err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return "", fmt.Errorf("failed to find nix on path: %w", err)
	}
	secretKey, err := os.Open(secretKeyPath)
	if err != nil {
		return "", fmt.Errorf("failed to open signing key: %w", err)
	}
	defer secretKey.Close()

	var out bytes.Buffer
	cmd := exec.Command(nixPath, "key", "convert-secret-to-public")
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stdin = secretKey
	cmd.Stdout = &out
	cmd.Stderr = w
	if err = closer(cmd.Run()); err != nil {
		return "", fmt.Errorf("failed to run nix key convert-secret-to-public: %w", err)
	}
	return strings.TrimSpace(out.String()), nil
}
