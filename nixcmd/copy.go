package nixcmd

import (
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
)

// CopyFromAll copies all paths from a file:// Nix binary cache to the local
// store. Paths are imported in dependency order to satisfy reference checks,
// working around nix copy --all not guaranteeing topological ordering.
func CopyFromAll(log *slog.Logger, stdout, stderr io.Writer, codeDir, sourceStore string) (err error) {
	storeDir := strings.TrimPrefix(sourceStore, "file://")
	paths, err := sortStorePathsByDependency(storeDir)
	if err != nil {
		return fmt.Errorf("failed to get store paths in dependency order: %w", err)
	}
	const batchSize = 500
	total := len(paths)
	for i := 0; i < total; i += batchSize {
		batch := paths[i:min(i+batchSize, total)]
		if err = CopyFrom(stdout, stderr, codeDir, sourceStore, false, batch...); err != nil {
			return err
		}
		log.Info("Copying paths to Nix store", slog.Int("paths-copied", i+len(batch)), slog.Int("total-paths", total))
	}
	log.Info("Copied all paths to Nix store", slog.Int("total-paths", total))
	return nil
}

// CopyTo copies paths and their runtime closures to targetStore. Nix skips paths that are already in the target
// store, and by default caches the result of that check for 30 days per store URL. A target store that is replaced
// at the same URL would then be missing paths, so the check is not cached.
func CopyTo(stdout, stderr io.Writer, codeDir, targetStore string, derivation bool, paths ...string) (err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return fmt.Errorf("failed to find nix on path: %v", err)
	}

	args := []string{"copy", "--option", "narinfo-cache-positive-ttl", "0", "--to", targetStore}
	if derivation {
		args = append(args, "--derivation")
	}
	args = append(args, paths...)
	cmd := exec.Command(nixPath, args...)
	cmd.Dir = codeDir

	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stderr = w
	cmd.Stdout = w
	return closer(cmd.Run())
}

// CopyFrom copies paths and their runtime closures from sourceStore to the local store. When checkSigs is true, each
// path must be signed with a key in the local store's trusted-public-keys. When it is false, paths are accepted
// without a trusted signature, which requires the user to be a trusted user. Lookups in sourceStore are not cached,
// for the same reason as in CopyTo.
func CopyFrom(stdout, stderr io.Writer, codeDir, sourceStore string, checkSigs bool, paths ...string) (err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return fmt.Errorf("failed to find nix on path: %w", err)
	}

	// --offline: do not contact substituters (e.g. cache.nixos.org), because the import runs in an airgapped
	// environment.
	args := []string{"copy", "--offline", "--option", "narinfo-cache-positive-ttl", "0", "--from", sourceStore}
	if !checkSigs {
		// --option require-sigs false: allow the destination (local) store to accept paths that have no trusted
		// signature; without this, nix.conf's require-sigs setting rejects unsigned paths even when --no-check-sigs
		// is present.
		args = append(args, "--no-check-sigs", "--option", "require-sigs", "false")
	}
	cmd := exec.Command(nixPath, append(args, paths...)...)
	cmd.Dir = codeDir
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stderr = w
	cmd.Stdout = w
	return closer(cmd.Run())
}

// CopyBetween copies paths and their runtime closures from sourceStore to targetStore, without adding them to the
// local store. The signatures of each path are copied with it. The paths are written to standard input, because a
// manifest can list more paths than fit in the arguments of a command. Lookups in targetStore are not cached, for
// the same reason as in CopyTo.
func CopyBetween(stdout, stderr io.Writer, sourceStore, targetStore string, paths []string) (err error) {
	nixPath, err := exec.LookPath("nix")
	if err != nil {
		return fmt.Errorf("failed to find nix on path: %w", err)
	}

	cmd := exec.Command(nixPath, "copy", "--option", "narinfo-cache-positive-ttl", "0", "--from", sourceStore, "--to", targetStore, "--stdin")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
	w, closer := ErrorBuffer(stdout, stderr)
	cmd.Stderr = w
	cmd.Stdout = w
	return closer(cmd.Run())
}
