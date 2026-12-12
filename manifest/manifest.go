package manifest

import (
	"maps"
	"slices"
)

// Manifest describes an export to a remote binary cache. It is the entry point for an import, because a store
// path in a binary cache can only be found by its hash.
type Manifest struct {
	// Source is the store path of the flake's source.
	Source string `json:"source"`
	// Outputs maps each exported flake output reference, such as .#packages.x86_64-linux.default, to its store paths.
	Outputs map[string][]string `json:"outputs"`
	// Flakegap is the store path of flakegap for the target system, or empty if the export did not include it.
	Flakegap string `json:"flakegap,omitempty"`
	// PublicKey is the public key of the key that signed the export, or empty if the export was not signed.
	PublicKey string `json:"publicKey,omitempty"`
}

// New creates a Manifest. flakegap and publicKey are empty if the export does not include flakegap, or is not signed.
func New(source string, outputs map[string][]string, flakegap, publicKey string) Manifest {
	return Manifest{
		Source:    source,
		Outputs:   outputs,
		Flakegap:  flakegap,
		PublicKey: publicKey,
	}
}

// ListStorePaths returns the sorted store paths of the source and the outputs.
func (m Manifest) ListStorePaths() (paths []string) {
	paths = append(paths, m.Source)
	for _, ref := range slices.Sorted(maps.Keys(m.Outputs)) {
		paths = append(paths, m.Outputs[ref]...)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}
