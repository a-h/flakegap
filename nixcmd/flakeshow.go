package nixcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

func FlakeShow(stdout, stderr io.Writer, codeDir string) (op FlakeShowOutput, err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return op, fmt.Errorf("failed to find nix on path: %w", err)
	}

	stdoutBuffer := new(bytes.Buffer)

	cmd := exec.Command(nixPath, "flake", "show", "--json", "--all-systems")
	cmd.Dir = codeDir

	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stdout = io.MultiWriter(stdoutBuffer, w)
	cmd.Stderr = w
	if err = closer(cmd.Run()); err != nil {
		return op, fmt.Errorf("failed to run nix flake show: %w", err)
	}

	err = json.Unmarshal(stdoutBuffer.Bytes(), &op)
	if err != nil {
		return op, fmt.Errorf("failed to parse nix flake show output: %w", err)
	}

	return op, err
}

type FlakeShowOutput map[string]any

// Derivations returns the derivations for the given architecture and platform, e.g. "x86_64-linux". It returns an
// error if there are none, because a change to the output format of nix flake show also results in none.
func (fso FlakeShowOutput) Derivations(architecture, platform string) (matches []string, err error) {
	architectureAndPlatform := fmt.Sprintf("%s-%s", architecture, platform)
	// Determinate Nix uses flake schemas, and writes the outputs under an inventory key, with a format version.
	if inventory, ok := fso["inventory"].(map[string]any); ok {
		if version, ok := fso["version"].(float64); !ok || version != 2 {
			return nil, fmt.Errorf("unsupported nix flake show format version %v", fso["version"])
		}
		matches = findInventoryDerivations(architectureAndPlatform, inventory)
	} else {
		matches = findDerivation(architectureAndPlatform, []string{}, fso)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no derivations found for %s in nix flake show output, check the architecture and platform", architectureAndPlatform)
	}
	slices.Sort(matches)
	return matches, nil
}

func findInventoryDerivations(architectureAndPlatform string, inventory map[string]any) (matches []string) {
	for outputName, v := range inventory {
		output, ok := v.(map[string]any)
		if !ok {
			continue
		}
		node, ok := output["output"].(map[string]any)
		if !ok {
			continue
		}
		matches = append(matches, findInventoryNodeDerivations(architectureAndPlatform, []string{outputName}, node)...)
	}
	return matches
}

func findInventoryNodeDerivations(architectureAndPlatform string, parents []string, node map[string]any) (matches []string) {
	if _, ok := node["derivation"]; ok {
		forSystems, ok := node["forSystems"].([]any)
		if ok && slices.Contains(forSystems, any(architectureAndPlatform)) {
			matches = append(matches, ".#"+strings.Join(parents, "."))
		}
		return matches
	}
	children, ok := node["children"].(map[string]any)
	if !ok {
		return matches
	}
	for name, v := range children {
		child, ok := v.(map[string]any)
		if !ok {
			continue
		}
		matches = append(matches, findInventoryNodeDerivations(architectureAndPlatform, append(slices.Clone(parents), name), child)...)
	}
	return matches
}

func findDerivation(architectureAndPlatform string, parents []string, m map[string]any) (matches []string) {
	for k, v := range m {
		if k == "type" && v == "derivation" && slices.Contains(parents, architectureAndPlatform) {
			matches = append(matches, ".#"+strings.Join(parents, "."))
			continue
		}
		parents := slices.Clone(append(parents, k))
		if m, ok := v.(map[string]any); ok {
			if children := findDerivation(architectureAndPlatform, parents, m); len(children) > 0 {
				matches = append(matches, children...)
			}
		}
	}
	return matches
}
