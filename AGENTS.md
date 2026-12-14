# AGENTS.md

## Release checklist

Before committing a change:

- If `go.mod` or `go.sum` changed, update `vendorHash` in `flake.nix`. Run `nix build`, and copy the `got:` hash from the hash mismatch error into `vendorHash`. Nix flakes only see files tracked by git, so `git add` new files before running `nix build`.
- Run `version set` in the development shell (`nix develop --command version set`) to increment the version number in `.version`.

## Code style

- Function literals passed to library functions that take a callback, such as `slices.SortFunc`, `slices.DeleteFunc`, or `slices.IndexFunc`, are allowed. The rule against inline functions applies to helper functions assigned to variables.
