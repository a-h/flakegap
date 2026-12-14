package source

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/go-git/go-git/v5"
)

// ErrNotRepositoryRoot is returned by Git.Validate when the source path is a subdirectory of a git repository, or is
// not in one.
var ErrNotRepositoryRoot = errors.New("source path is not the root of a git repository, and flakegap clones the whole repository; use -use-filesystem-copy to copy the directory instead")

// ErrUncommittedChanges is returned by Git.Validate when the repository has uncommitted changes.
var ErrUncommittedChanges = errors.New("source repository has uncommitted changes, so the exported Nix store may not match the exported source; commit the changes, or use -allow-dirty or -use-filesystem-copy")

// Git clones the source repository, so files ignored by .gitignore are not copied.
type Git struct {
	path       string
	allowDirty bool
}

func NewGit(path string, allowDirty bool) Git {
	return Git{path: path, allowDirty: allowDirty}
}

// Validate returns an error if the source path is not the root of a git repository, because the clone would fail at
// the end of the export. It also returns an error if the repository has uncommitted changes, because the clone does
// not include them, so the exported Nix store may not match the exported source.
func (s Git) Validate() (err error) {
	repo, err := git.PlainOpenWithOptions(s.path, &git.PlainOpenOptions{DetectDotGit: true})
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return fmt.Errorf("%q: %w", s.path, ErrNotRepositoryRoot)
	}
	if err != nil {
		return fmt.Errorf("failed to open source directory as git repository: %w", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to get git worktree from source repository: %w", err)
	}
	isRoot, err := s.isRepositoryRoot(worktree.Filesystem.Root())
	if err != nil {
		return err
	}
	if !isRoot {
		return fmt.Errorf("%q is in the git repository at %q: %w", s.path, worktree.Filesystem.Root(), ErrNotRepositoryRoot)
	}
	if s.allowDirty {
		return nil
	}
	status, err := worktree.Status()
	if err != nil {
		return fmt.Errorf("failed to get worktree status of source repository: %w", err)
	}
	if !status.IsClean() {
		return ErrUncommittedChanges
	}
	return nil
}

// isRepositoryRoot returns true if the source path is root, after symbolic links are resolved, for example from
// /tmp to /private/tmp on macOS.
func (s Git) isRepositoryRoot(root string) (isRoot bool, err error) {
	path, err := filepath.EvalSymlinks(s.path)
	if err != nil {
		return false, fmt.Errorf("failed to resolve source path %q: %w", s.path, err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return false, fmt.Errorf("failed to resolve source path %q: %w", s.path, err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return false, fmt.Errorf("failed to resolve repository root %q: %w", root, err)
	}
	return path == root, nil
}

// CopyTo clones the repository into dir.
func (s Git) CopyTo(ctx context.Context, dir string) (err error) {
	if _, err = git.PlainCloneContext(ctx, dir, false, &git.CloneOptions{URL: s.path}); err != nil {
		return fmt.Errorf("failed to clone git repository: %w", err)
	}
	return nil
}
