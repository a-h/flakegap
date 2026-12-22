package manifest

import (
	"fmt"
	"io/fs"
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
	// Paths is every store path that the export copied to the binary cache, sorted, so that a check can find files
	// that are missing from a copy of the binary cache.
	Paths []string `json:"paths,omitempty"`
	// SetupFiles are the paths of the flakegap binary and the Nix installer, relative to the manifest, or empty if
	// the export did not include them.
	SetupFiles []string `json:"setupFiles,omitempty"`
	// SBOMs are the paths of the software bills of materials of the outputs, relative to the manifest, or empty if the
	// export did not create them.
	SBOMs []string `json:"sboms,omitempty"`
}

// New creates a Manifest. flakegap and publicKey are empty if the export does not include flakegap, or is not signed.
// paths is every store path in the export, in any order. setupFiles and sboms are empty if the export does not
// include them.
func New(source string, outputs map[string][]string, flakegap, publicKey string, paths, setupFiles, sboms []string) Manifest {
	paths = slices.Clone(paths)
	slices.Sort(paths)
	return Manifest{
		Source:     source,
		Outputs:    outputs,
		Flakegap:   flakegap,
		PublicKey:  publicKey,
		Paths:      slices.Compact(paths),
		SetupFiles: setupFiles,
		SBOMs:      sboms,
	}
}

// ListStorePaths returns the sorted store paths of the source and the outputs, which an import copies with their
// runtime closures.
func (m Manifest) ListStorePaths() (paths []string) {
	paths = append(paths, m.Source)
	for _, ref := range slices.Sorted(maps.Keys(m.Outputs)) {
		paths = append(paths, m.Outputs[ref]...)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// ListAllStorePaths returns every store path in the export, sorted. A manifest written by an earlier version of
// flakegap does not list every store path, so only the source, the outputs, and flakegap are returned.
func (m Manifest) ListAllStorePaths() (paths []string) {
	paths = append(m.ListStorePaths(), m.Paths...)
	if m.Flakegap != "" {
		paths = append(paths, m.Flakegap)
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// ListFiles returns the paths, relative to the manifest, of the setup files and the SBOMs. A path that could
// resolve outside the directory of the manifest, such as ../other.json, is an error, because the manifest may come
// from a repository that other people can write to.
func (m Manifest) ListFiles() (names []string, err error) {
	names = append(slices.Clone(m.SetupFiles), m.SBOMs...)
	for _, name := range names {
		if !fs.ValidPath(name) || name == "." {
			return nil, fmt.Errorf("invalid file path %q in manifest: the path must be relative to the manifest, and must not contain . or .. elements", name)
		}
	}
	return names, nil
}
