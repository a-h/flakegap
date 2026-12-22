# 6. Copy an export between repositories

Date: 2026-12-22

## Status

Accepted

Amends [3. Export to a remote binary cache](0003-export-to-a-remote-binary-cache.md)

## Context

An export to a binary cache writes store paths to `-target-store`, and a manifest, the flakegap binary, the Nix installer, and the SBOMs to the directory of `-manifest-url`. An organization may export to one repository, such as a Depot server on the connected side, and serve the export from another, such as a Nexus raw hosted repository. The export may also pass through an S3 bucket or a disk on the way.

Before this change, a user copied the store paths with `nix copy --all`, and uploaded the files next to the manifest with a curl loop. `nix copy --all` copies every path in the source, including the paths of other exports, and only works from a source that can list its paths, such as a `file://` store. HTTP binary caches cannot list their paths. The curl loop only works from a directory on disk.

The manifest did not list the flakegap binary or the Nix installer, so a tool could not find them from the manifest. Their names depend on the target system and the Nix version.

## Decision

Add `flakegap copy`, with the alias `flakegap cp`. It takes `-from`, `-from-manifest-url`, `-to`, and `-to-manifest-url`. The manifest URL flags are prefixed with `from` and `to`, unlike the `-manifest-url` flag of `check` and `import`, because the command has two manifest URLs.

The copy:

1. Downloads the source manifest.
2. Checks write access to the destination manifest URL, with the same write check as the export.
3. Copies every store path listed in the manifest with `nix copy --from <from> --to <to> --stdin`. The paths are written to standard input because the manifest of a large export lists more paths than fit in the arguments of a command.
4. Copies the setup files and the SBOMs.
5. Copies the manifest last, unchanged.

The manifest gains a `setupFiles` field that lists the flakegap binary and the Nix installer, relative to the manifest. The paths in `setupFiles` and `sboms` must be relative paths without `.` or `..` elements, because a manifest read from a repository that other people can write to could otherwise make the copy write files outside the directory of the destination manifest, with the credentials of the user.

`nix copy` between two binary caches decompresses each NAR file and compresses it again with the compression of the destination store. The destination URL gets the same default parameters as `-target-store` of the export, `compression=xz` and `parallel-compression=true`, so that a copy of a large export does not compress on one thread.

### Alternatives considered

- Copy the NAR and narinfo files as raw files, without Nix. This avoids the recompression, and does not need Nix on the machine that runs the copy. It needs the copy to understand each store's layout, and to read the narinfo of each path to find its NAR file. Nix already supports every store type that flakegap supports, including S3 and `file://`, so `nix copy` is used.
- Copy through the local Nix store, with `nix copy --from` then `nix copy --to`. This writes every path to the local store, which needs disk space for the whole export, and requires a trusted user for paths without a trusted signature. Copying from store to store needs neither.
- Re-sign the paths at the destination. `nix copy` copies the signatures of each path, so the paths keep the signatures of the export, and the public key in the manifest stays correct.
- Decode and re-encode the manifest. A manifest written by a later version of flakegap may have fields that this version does not know, which re-encoding would drop, so the manifest is copied unchanged.

## Consequences

- An export can be moved between any two of Depot, Nexus, S3, and a disk with one command, and only the paths of that export are copied.
- Nix must be installed on the machine that runs the copy.
- A manifest written before this change does not list the setup files, so a copy of it does not include the flakegap binary or the Nix installer. A manifest without `paths` is copied as the source code, the outputs, and flakegap with their runtime closures, without the build inputs. The copy logs a warning in both cases.
- Each NAR file is compressed again, which takes CPU time proportional to the size of the export.
