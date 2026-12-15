package exported

// Contents is what the Nix export copied to the target store and the working directory, which an exporter writes to
// its destination.
type Contents struct {
	// Refs are the flake output references that were exported.
	Refs []string
	// Paths is every store path that was copied to the target store.
	Paths []string
	// FlakegapStorePath is the store path of flakegap for the target system, or empty if the export does not include
	// it.
	FlakegapStorePath string
	// SetupFiles are the paths of the flakegap binary and the Nix installer in the working directory, or empty if the
	// export does not include them.
	SetupFiles []string
	// SBOMs are the paths of the software bills of materials of the outputs in the sbom directory of the working
	// directory, or empty if the export does not include them.
	SBOMs []string
}
