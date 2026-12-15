package nixcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// Config is the subset of the Nix configuration that flakegap reads.
type Config struct {
	// Substituters is the URLs of the binary caches that Nix is configured to substitute from.
	Substituters []string
	// NetrcFile is the path to the netrc file that Nix reads HTTP credentials from.
	NetrcFile string
	// System is the system that Nix builds for by default, e.g. x86_64-linux.
	System string
}

// GetConfig returns the Nix configuration.
func GetConfig(stdout, stderr io.Writer) (config Config, err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return config, fmt.Errorf("failed to find nix on path: %w", err)
	}

	var out bytes.Buffer
	cmd := exec.Command(nixPath, "config", "show", "--json")
	// Keep the environment, so that settings in NIX_CONFIG are read in the same way as by the nix copy commands,
	// which also keep it.
	cmd.Env = append(os.Environ(), getEnv()...)
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stdout = &out
	cmd.Stderr = w
	if err = closer(cmd.Run()); err != nil {
		return config, fmt.Errorf("failed to run nix config show: %w", err)
	}
	return parseConfig(&out)
}

type showConfigJSON struct {
	Substituters struct {
		Value []string `json:"value"`
	} `json:"substituters"`
	NetrcFile struct {
		Value string `json:"value"`
	} `json:"netrc-file"`
	System struct {
		Value string `json:"value"`
	} `json:"system"`
}

func parseConfig(r io.Reader) (config Config, err error) {
	var sc showConfigJSON
	if err = json.NewDecoder(r).Decode(&sc); err != nil {
		return config, fmt.Errorf("failed to decode nix config show output: %w", err)
	}
	return Config{
		Substituters: sc.Substituters.Value,
		NetrcFile:    sc.NetrcFile.Value,
		System:       sc.System.Value,
	}, nil
}
