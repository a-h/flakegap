package sbomgenerator

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/a-h/flakegap/nixcmd"
)

// Generator writes software bills of materials (SBOMs) of flake outputs with sbomnix.
type Generator struct {
	log         *slog.Logger
	sbomnixPath string
	codeDir     string
	// Stdout and Stderr receive the output of sbomnix when it fails.
	Stdout io.Writer
	Stderr io.Writer
}

// New creates a Generator that runs the sbomnix executable at sbomnixPath. Flake output references are evaluated in
// codeDir.
func New(log *slog.Logger, sbomnixPath, codeDir string) Generator {
	return Generator{
		log:         log,
		sbomnixPath: sbomnixPath,
		codeDir:     codeDir,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
	}
}

// Generate writes a runtime SBOM and a build time SBOM of the flake output ref to dir, each in CycloneDX JSON, SPDX
// JSON, and CSV formats, and returns the paths of the files. The runtime SBOM lists the store paths that the output
// refers to, and the build time SBOM lists the store paths that are needed to build it.
func (g Generator) Generate(ctx context.Context, ref, dir string) (paths []string, err error) {
	// sbomnix runs in codeDir, so the output paths must be absolute.
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute SBOM directory: %w", err)
	}
	for _, scope := range []string{"runtime", "buildtime"} {
		name := convertRefToFileName(ref) + "." + scope
		cdx := filepath.Join(dir, name+".cdx.json")
		spdx := filepath.Join(dir, name+".spdx.json")
		csv := filepath.Join(dir, name+".csv")
		args := []string{"--cdx", cdx, "--spdx", spdx, "--csv", csv}
		if scope == "buildtime" {
			args = append(args, "--buildtime")
		}
		g.log.Info("Generating SBOM", slog.String("ref", ref), slog.String("scope", scope))
		// sbomnix --cdx <name>.runtime.cdx.json --spdx <name>.runtime.spdx.json --csv <name>.runtime.csv .#packages.x86_64-linux.default
		cmd := exec.CommandContext(ctx, g.sbomnixPath, append(args, ref)...)
		cmd.Dir = g.codeDir
		w, closer := nixcmd.ErrorBuffer(g.Stdout, g.Stderr)
		cmd.Stdout = w
		cmd.Stderr = w
		if err = closer(cmd.Run()); err != nil {
			return nil, fmt.Errorf("failed to generate %s SBOM of %q: %w", scope, ref, err)
		}
		paths = append(paths, cdx, spdx, csv)
	}
	return paths, nil
}

var unsafeFileNameCharacters = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// convertRefToFileName returns the attribute path of ref, such as packages.x86_64-linux.default for
// .#packages.x86_64-linux.default, with characters that are not safe in a file name or URL replaced by underscores. A
// reference without an attribute path, such as .#, is named default.
func convertRefToFileName(ref string) string {
	_, attribute, found := strings.Cut(ref, "#")
	if !found {
		attribute = ref
	}
	if attribute == "" {
		return "default"
	}
	return unsafeFileNameCharacters.ReplaceAllString(attribute, "_")
}
