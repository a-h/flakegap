# 3. Export to a remote binary cache

Date: 2026-12-11

## Status

Accepted

Amended by [6. Copy an export between repositories](0006-copy-an-export-between-repositories.md)

## Context

`flakegap export` currently writes the store paths that the airgapped machine needs to a `file://` binary cache store, and packs it with the flake's source into `nix-export.tar.gz`. On the airgapped machine, `flakegap import` or `nix copy --from file://...` imports the tarball.

An artifact repository, such as Sonatype Nexus, can be used to transfer the export instead of a tarball. The export is pushed to a repository on the connected side, the repository's contents are transferred across the airgap, and the airgapped machine pulls from a repository on the other side. Writing a tarball first and then uploading it adds a step, requires disk space for the whole export, and requires a second tool to unpack the tarball into the repository.

A Nix binary cache is a tree of static files: `nix-cache-info`, `<hash>.narinfo`, and `nar/<file hash>.nar[.<compression>]`. The `file://` store written by the export has the same layout. Nix's HTTP binary cache store (`http://` and `https://`) reads files with GET, writes them with PUT, and creates `nix-cache-info` if it is missing. `nix copy --to https://...` therefore works with any server that stores files sent with PUT and serves them with GET.

Nexus Repository does not have a Nix repository format. Its raw hosted format stores files sent with PUT, with HTTP basic authentication, and serves them with GET. Neither the Sonatype nor the Nix documentation describes this combination. The `test-nexus` task verifies it against Nexus Community Edition 3.99.2.

[Depot](https://github.com/a-h/depot) is a package repository for Go, Nix, NPM, and Python packages. It serves a Nix binary cache under `/nix/`, and accepts uploads of `.narinfo` files and of NAR files with PUT. NAR files can be uncompressed, or compressed with xz, gzip, or bzip2. Narinfo files served by Depot are signed with Depot's key. Depot is a single Go binary with no other services, so it can be used as the remote cache in local tests.

## Decision

### Target store

Add a `-target-store` flag to `flakegap export`. The value is a Nix store URL. The default is the current `file://` store in the export directory.

The URL is passed to `nix copy --to` and `nix flake archive --to`. Any scheme supported by the Nix CLI, such as `https://`, `s3://`, or `ssh-ng://`, can be used.

If the URL does not set `compression` or `parallel-compression`, the export sets `compression=xz` and `parallel-compression=true`. Values in the URL take precedence.

xz is Nix's default compression for binary cache stores, and the compression used by cache.nixos.org, so every Nix version and every binary cache server that works with Nix supports it. Nix's default for `parallel-compression` is false for xz, and single-threaded xz compression takes hours for large closures. With `parallel-compression=true`, xz compression is multi-threaded.

Tarball exports use the same settings, so that a tarball export and a remote export use the same format. zstd is faster to compress and decompress, but some binary cache servers, such as Depot, do not accept it.

Only a `file://` target results in a disk space check and a tarball.

Nix skips paths that are already in the target store, and caches the result of each lookup for 30 days per store URL (`narinfo-cache-positive-ttl`). If the binary cache is replaced at the same URL, for example by deleting and recreating a Nexus repository, Nix would skip paths that are no longer there. The export sets `narinfo-cache-positive-ttl` to 0 for `nix copy` and `nix flake archive`, and the import sets it for `nix copy --from`. The setting exists in Nix 2.30, the oldest version that flakegap supports.

### Contents

The airgapped machine requires the flake's source as well as the store paths, and only the contents of the repository are transferred across the airgap. A remote export uploads:

- The flake's outputs and their runtime closures.
- The build inputs selected by `-build-inputs`, and their runtime closures.
- The flake's inputs, from `nix flake archive`.
- The flake's source, as a store path. This is the same copy that is written to the `source` directory of a tarball export, added with `nix store add`. By default, the copy is a `git clone` of the repository, so it includes the `.git` directory. A store path keeps every file, including `.git` and symbolic links, and the executable bit, but not ownership or timestamps. Transferring the source as a store path means that it is compressed, signed, and checked on import in the same way as the other paths, and that an unchanged source is not uploaded again.
- flakegap for the target system, as a store path, and as a file next to the manifest, with the Nix installer. See the next section.
- A manifest, uploaded to the URL set by the `-manifest-url` flag.

The manifest is a JSON file that lists the source store path, the output store paths for each system, the flakegap store path, and the public key of the key used to sign the export. A second export to the same URL replaces the manifest.

A store path can only be found by its hash, so the manifest is the entry point on the airgapped machine. The manifest is not a store path, so it is uploaded with an HTTP PUT request, not with `nix copy`. Any server that stores files sent with PUT and serves them with GET can hold it, such as a Nexus raw repository or Depot's raw file route. The manifest URL is set separately from the store URL, so the binary cache server does not need to store files outside the binary cache layout. `-manifest-url` is required when the target store is not a `file://` store.

On the airgapped machine, `flakegap import -from <cache URL> -manifest-url <manifest URL>` downloads the manifest, copies the source and output store paths to the local store, and copies the source to the directory set by `-code-path`, `./code` by default. The copy is a working git repository, because it includes the `.git` directory.

### flakegap and the Nix installer

The airgapped machine requires Nix and flakegap before it can import an export. Both exports include them for the target system:

- flakegap is built with `nix build github:a-h/flakegap/<version>#packages.<system>.default`, where `<version>` is the version of the running flakegap binary. The export machine can already build for the target system, because it builds the flake's outputs for it. On Linux, flakegap is statically linked, so the binary runs without the rest of its store path's closure.
- The Nix installer is downloaded from `https://releases.nixos.org/nix/nix-<version>/nix-<version>-<system>.tar.xz`, and checked against the SHA-256 checksum published next to it. The version is set by `-nix-version`, with a default that is updated with each flakegap release.

A tarball export contains both files. A remote export uploads both files to the directory of the manifest URL with HTTP PUT requests, so that they can be downloaded with `curl` on a machine without Nix. The remote export also copies flakegap's store path to the binary cache, and lists it in the manifest, so that it can be copied with a signature check once Nix is installed.

`-export-tools=false` leaves both out, for example when the airgapped machine already has them.

### Selection of build inputs

The export copies each flake output and its runtime closure to the target store, including paths that are available from public binary caches such as cache.nixos.org, so the airgapped machine does not need access to a public binary cache.

To rebuild an output after a change to the flake's source, the airgapped machine also needs the output's build inputs, such as compilers. To keep exports small, the export only includes the build inputs of derivations that are not available from a binary cache, such as the flake's own packages. Derivations that are available from a binary cache, such as nixpkgs packages, are not rebuilt after a change to the flake's source, so their build inputs are not needed. To decide which derivations are available, the export checks each binary cache configured on the export machine (the `substituters` setting).

If the target store is also in `substituters` on the export machine, the export checks the target store too. After the first export, the target store contains the flake's own packages. A second export then finds them in a binary cache, classes them as available, and leaves out their build inputs, so the second export is smaller than the first. If the airgapped machine imports the second export into a new binary cache, it is unable to rebuild the flake's packages after a change to their source.

To prevent this, the target store is excluded from the binary caches checked. The comparison ignores the query string, the case of the host name, and trailing slashes.

### Signing

Paths are only substituted from a binary cache if they are signed with a key listed in `trusted-public-keys`. Unsigned paths require `--no-check-sigs` and a trusted user, as the tarball import does now.

The export signs each narinfo file with the `secret-key` parameter of the binary cache store, for example `https://nexus.example.com/repository/nix/?secret-key=/path/to/signing.key`. The `-signing-key` flag sets the parameter. The public key is written to the manifest, so that it is transferred with the export. Without `-signing-key`, flakegap does not sign the paths. The import then fails unless the binary cache server signs them, or the import is run with `-no-check-sigs` by a trusted user. `-no-check-sigs` passes `--no-check-sigs` to `nix copy`, as the tarball import does.

Nix does not upload or sign paths that are already in the target store, so paths uploaded by an earlier export keep the earlier export's signature. The same key must be used for each export to the same binary cache. A key that is generated by each export would require a change to `trusted-public-keys` on the airgapped machine for each export, so flakegap does not generate one.

Depot adds its own signature to the narinfo files that it serves. A path is accepted if it has a signature by any key in `trusted-public-keys`.

The public key in the manifest is not authenticated: anyone with write access to the repository can replace both the manifest and the paths. It removes the need to transfer the key separately, but the repository and the transfer process must be trusted. An administrator compares the key with the one used for the export before adding it to `trusted-public-keys` on the airgapped machine.

Non-trusted users cannot set `substituters` or `trusted-public-keys` on the command line, so an administrator adds the cache to `trusted-substituters` and the key to `trusted-public-keys` in `/etc/nix/nix.conf` once. After that, no imports require `sudo` or membership of `trusted-users`.

### Authentication

flakegap does not handle credentials. Credentials are read by Nix from the file in its `netrc-file` setting, which supports the basic authentication used by Nexus. flakegap uses the same file for the manifest upload and download. Depot authenticates with SSH keys. To push to a Depot server that requires authentication, run `depot proxy` and push to the proxy's local address.

### Nexus configuration

The Nexus repository requires:

- The raw hosted format. Proxy and group repositories do not accept uploads.
- Strict content type validation turned off, because the `.narinfo`, `.nar.xz`, and `.json` files would otherwise be rejected.
- A deployment policy that allows redeploying, because the manifest is replaced on each export, and Nix may rewrite narinfo files.

The manifest can be stored in the same raw repository as the binary cache, or in a separate one.

The `test-nexus` task creates repositories with these settings, and passes against Nexus Community Edition 3.99.2.

### Documentation

The README documents the `-target-store`, `-manifest-url`, and `-signing-key` flags, the remote import, the Nexus configuration, and the `nix.conf` settings required on the airgapped machine.

### Testing

The flake adds Depot as an input, and the development shell includes Depot and process-compose. The `services-run` task starts a Depot server, and a Nexus Community Edition container, with process-compose. nixpkgs contains Nexus 3.70.1, which is marked as insecure because of vulnerabilities fixed in Nexus 3.77 and 3.78. The nixpkgs package has not been updated since, so the container runs a current version. A setup process creates two raw hosted repositories in Nexus with the settings listed above. Nexus turns off anonymous access by default, so Nix and flakegap authenticate with a netrc file. Each run of `services-run` starts with empty servers, and generates a new test signing key.

The `test-depot` and `test-nexus` tasks run `TestExportToBinaryCache` in `testproject/remote`, with the `integration` build tag, against each server. The test builds flakegap, runs it to export `testproject` as a git repository, and checks that:

1. The flakegap binary and the Nix installer can be downloaded from next to the manifest.
2. An import into an empty store in a directory (`store = local?root=...` in `NIX_CONFIG`) fails when the test key is not in `trusted-public-keys`. The test machine's own store already contains the paths, because the export built them, so an import into it would not copy or check them.
3. An import into another empty store succeeds when the test key is not trusted, and `-no-check-sigs` is set.
4. An import into another empty store succeeds when the test key is trusted, and the imported source code is a git repository with no changes, that matches the exported source code.
5. A second export, with the binary cache added to `extra-substituters`, selects the same build inputs as the first.

The test runs the servers as separate processes and uses the `nix` CLI, because the result depends on the behavior of `nix copy` with an HTTP server, not only on flakegap's Go code. Unit tests with fakes cover the store URL defaults, the exclusion of the target store from the binary caches checked, the netrc credentials, and the manifest upload and download.

Nexus Community Edition refuses uploads until its End User License Agreement is accepted, so the Nexus setup process accepts it.

## Alternatives considered

- **Upload the running flakegap binary.** The export machine and the airgapped machine can have different systems, for example macOS and Linux, so the running binary does not always run on the airgapped machine.
- **Build the Nix installer with Nix**, from `hydraJobs.binaryTarball.<system>` in the Nix flake. This avoids a separate download, but builds Nix from source if cache.nixos.org does not have the tarball. releases.nixos.org publishes the same tarballs with checksums.
- **Upload the tarball to a Nexus raw repository.** This keeps one export format, but the airgapped machine still downloads and imports the whole export as a trusted user, and the export still requires disk space for the tarball.
- **Write a `file://` store, then upload its files with HTTP PUT from flakegap.** This requires disk space for the whole export, and duplicates `nix copy`, including the check for paths that are already present in the target store.
- **Use `depot nix push`.** This only works with Depot.
- **Wait for a Nexus Nix format.** Sonatype has not announced one. Artifactory and Cloudsmith have Nix repository formats, which use the same HTTP binary cache protocol, so `-target-store` works with them too.
- **Upload the source as a tarball file next to the manifest.** This works, but the source is then not signed or checked, and is uploaded in full on each export, while an unchanged source store path is not uploaded again.
- **Put the manifest in the store.** A store path can only be found by its hash, so the airgapped machine has no way to find it.
- **Derive the manifest URL from the store URL**, for example `<target store>/flakegap/<name>.json`. This removes a flag, but requires the binary cache server to store files outside the binary cache layout. Depot would need a route specific to flakegap.
- **Transfer the public key separately.** This is more secure, but is a manual step that is easy to omit. Including the key in the manifest does not prevent an administrator from checking it.

## Consequences

- An export can be pushed to a remote cache without a local tarball, and a repeated export uploads only changed paths.
- After a one-time `nix.conf` change, the airgapped machine can use the cache as a substituter with signature checks on.
- The `test-depot` task requires Depot 0.0.93 or later, which has raw repositories for the manifest, equivalent to Nexus raw hosted repositories.
- `flakegap validate` only works with tarball exports. Validating a remote export requires a container that can reach the cache but no other host, which Docker's `none` network does not allow. This is left for a later decision.
- The use of Nexus is verified against one version of Nexus Community Edition. Nexus has no Nix format, so a later version that changes the raw format could break exports or imports. `test-nexus` checks this.
- The signing key must be stored outside flakegap, and kept for as long as the binary cache is used.
- The `test-depot` and `test-nexus` tasks depend on network access to fetch the test project's dependencies. `test-nexus` requires Docker.
