# github.com/a-h/flakegap

Export a Flake's requirements so that they can be transferred across an airgap.

## How does it work?

- Invokes various Nix commands to run all builds, and copy all derivations, the outputs, and the realised build inputs required to rebuild the outputs.
- Exports the Nix paths to a tarball.
- Can validates the build by importing the tarball, and running the build in a Docker container with no network access.

## Usage

### Export

Export the current directory's requirements to a `nix-export.tar.gz` file.

```bash
flakegap export
```

By default, the export clones the source directory with git, so files ignored by `.gitignore` are excluded. The export fails if the repository has uncommitted changes, because the exported Nix store may not match the exported source. Use `-allow-dirty` to export the last commit anyway, or `-use-filesystem-copy` to copy the directory as it is on disk, including ignored files, and to export a directory that is not a git repository.

The target machine does not have an available binary cache or internet access, so the export must contain every store path that the target machine uses:

- The flake's outputs, such as packages and development shells, and everything they reference at runtime.
- The flake's inputs, such as the nixpkgs source.
- The packages needed to rebuild the flake's own derivations, such as your application and its `node_modules`, after you change the source on the target machine.

Packages from nixpkgs, such as bash or Node.js, are exported as built packages. The export leaves out the compilers and sources that built them, because the target machine uses the built packages and does not build them again. To tell your own derivations from nixpkgs packages, the export checks whether a binary cache served over HTTP or HTTPS holds each one. Your own derivations are not in a binary cache.

Use `-build-inputs all` to also export everything used to build every package, back to the bootstrap tools. This is needed to change nixpkgs packages on the target machine, for example with an overlay, or when a binary cache configured on the export machine holds your own derivations. The export is much larger and takes much longer to create.

The export requires Nix 2.30 or later.

#### flakegap and the Nix installer

The export also contains the tools needed to set up the target machine:

- `flakegap-<system>`, e.g. `flakegap-x86_64-linux`: the flakegap binary for the target system, built from `github:a-h/flakegap/<version>`, where `<version>` is the version of the flakegap binary that runs the export. Set `-flakegap-ref` to build another version.
- `nix-<version>-<system>.tar.xz`: the Nix installer for the target system, downloaded from releases.nixos.org and checked against its published SHA-256 checksum. Set `-nix-version` to change the version, 2.36.0 by default.

Use `-export-tools=false` to leave them out.

To install Nix on the target machine, extract the installer and run its `install` script, e.g. `tar -xJf nix-2.36.0-x86_64-linux.tar.xz && ./nix-2.36.0-x86_64-linux/install --daemon`.

#### Software bills of materials

Use `-sbom` to add a software bill of materials (SBOM) of each exported output, so that the packages in the export can be reviewed, or scanned for vulnerabilities, before or after they cross the airgap.

```bash
flakegap export -sbom
```

The export creates two SBOMs of each output with [sbomnix](https://github.com/tiiuae/sbomnix):

- `<output>.runtime`: the packages that the output refers to at runtime, e.g. the libraries of an application.
- `<output>.buildtime`: the packages that are needed to build the output, e.g. compilers and their dependencies.

Each SBOM is written in CycloneDX JSON (`.cdx.json`), SPDX JSON (`.spdx.json`), and CSV (`.csv`) formats, e.g. `packages.x86_64-linux.default.runtime.cdx.json`. A tarball export holds the SBOMs in the `sbom` directory. An export to a binary cache uploads them to the `sbom` directory next to the manifest, and lists them in the `sboms` field of the manifest.

sbomnix is built from the `sbomnix` package of the flakegap flake at `-flakegap-ref`, for the machine that runs the export. sbomnix reads package metadata, such as licenses and CPE identifiers, from the nixpkgs source in the local Nix store, which the export copies there.

The export does not scan for vulnerabilities, because the vulnerability databases and the policies for acting on findings differ between environments. To scan an SBOM, use a scanner that reads CycloneDX or SPDX, such as [Grype](https://github.com/anchore/grype), e.g. `grype sbom:packages.x86_64-linux.default.runtime.cdx.json`.

Import the `nix-export.tar.gz` file into the target environment along with the Flake code.

```bash
flakegap import
```

The import doesn't check signatures, so the Nix daemon rejects it unless you run it as `root`, or as a user in `trusted-users`. Run the import with `sudo`, or add your user to `trusted-users` in `/etc/nix/nix.conf` and restart the Nix daemon.

If you don't have `flakegap` on the target machine, you can use the following commands:

```bash
mkdir nix-export
tar -xzf nix-export.tar.gz --directory ./nix-export
nix copy --all --offline --impure --no-check-sigs --from file://$PWD/nix-export/nix-store/
```

At the `nix copy` operation point, you may get a "path not valid" error. This is due to a bug in Nix - https://github.com/NixOS/nix/issues/9052

You can work around it by importing the paths one by one.

```bash
while read -r p; do
  nix copy $p --from file://$PWD/nix-export/nix-store --no-check-sigs;
done < ./nix-export/nix-export-linux.txt
```

If you see the error message: "Cannot add path because it lacks a signature by a trusted key", despite using `--no-check-sigs`, it's likely because you're not a trusted user of Nix. To add yourself, configure `trusted-users` in the `/etc/nix/nix.conf` file, e.g.:

```
trusted-users = <your-username> @wheel
```

Use the flake as normal.

```bash
cd ./nix-export/code
nix develop
nix build
```

#### Upload a tarball export to a repository

Instead of importing a tarball into the Nix store of each machine, the `nix-store` directory of the tarball can be uploaded to a binary cache on the airgapped side, such as a Nexus raw hosted repository, and used as a substituter.

By default, Nix ignores a path in a binary cache that isn't signed by a key in `trusted-public-keys`, and builds it instead. Paths downloaded from cache.nixos.org keep their signatures, but the flake's own packages aren't signed, so sign the export with `-signing-key`. See [Export to a binary cache](#export-to-a-binary-cache) to create a key.

```bash
flakegap export -signing-key signing.key
```

The export signs every path in the tarball, including paths that an earlier export left in the working directory.

Alternatively, set `require-sigs = false` in `nix.conf`. This turns off the signature check for every path that is added to the store, so anyone with write access to the repository can replace the paths that machines download.

On the airgapped side, extract the tarball and copy its store paths to the repository:

```bash
mkdir nix-export
tar -xzf nix-export.tar.gz --directory ./nix-export
nix copy --netrc-file /etc/nix/netrc --all --from file://$PWD/nix-export/nix-store --to https://nexus.internal.example.com/repository/nix
```

Then configure each machine to substitute from the repository. See [Substitute paths from a binary cache](#substitute-paths-from-a-binary-cache).

### Export to a binary cache

Instead of writing a tarball, the export can copy the store paths to a Nix binary cache in:

- A [Nexus](https://help.sonatype.com/repomanager3/nexus-repository-administration/formats/raw-repositories) raw hosted repository.
- A [Depot](https://github.com/a-h/depot) server.
- An AWS S3 bucket, or a bucket of an S3-compatible service. See [Export to an S3 bucket](#export-to-an-s3-bucket).

The repository's contents are then transferred across the airgap, to a repository on the other side, or to a disk. See [Import from a copy on disk](#import-from-a-copy-on-disk).

Create a signing key once, and keep it. Use the same key for every export, because paths that are already in the binary cache are not uploaded or signed again.

```bash
nix key generate-secret --key-name example-1 > signing.key
```

```bash
flakegap export \
  -target-store https://nexus.example.com/repository/nix \
  -manifest-url https://nexus.example.com/repository/raw/project.json \
  -signing-key signing.key
```

The export:

- Builds each flake output, and copies it, its runtime dependencies, and the build inputs needed to rebuild it, to the binary cache at `-target-store` with `nix copy`. Runtime dependencies are copied even if they are available from a public binary cache such as cache.nixos.org, so the airgapped machine does not need access to one. Any store URL supported by `nix copy` can be used. The paths are compressed with xz, using multiple threads. To change the compression, set the store parameters in the URL, e.g. `?compression=zstd`.
- Copies the flake's inputs to the binary cache with `nix flake archive`.
- Adds the flake's source code to the Nix store, and copies it to the binary cache. By default, the source code is a `git clone` of the repository, including the `.git` directory.
- Signs each path with the key at `-signing-key`. Without `-signing-key`, flakegap does not sign the paths, and the import fails unless the binary cache server adds its own signature, as Depot does, or the import uses `-no-check-sigs`. See [Import from a binary cache](#import-from-a-binary-cache).
- Copies flakegap for the target system to the binary cache.
- Uploads the flakegap binary next to the manifest, e.g. `https://nexus.example.com/repository/raw/flakegap-x86_64-linux`, so that it can be downloaded on a machine without Nix. See [flakegap and the Nix installer](#flakegap-and-the-nix-installer).
- Uploads the Nix installer next to the manifest, e.g. `https://nexus.example.com/repository/raw/nix-2.36.0-x86_64-linux.tar.xz`.
- With `-sbom`, uploads the SBOMs of each output to the `sbom` directory next to the manifest, e.g. `https://nexus.example.com/repository/raw/sbom/packages.x86_64-linux.default.runtime.cdx.json`. See [Software bills of materials](#software-bills-of-materials).
- Uploads a manifest to `-manifest-url`:
  - With an HTTP PUT request for an `http://` or `https://` URL.
  - As an S3 object for an `s3://` URL.

The manifest is uploaded last, so before it builds anything, the export writes `flakegap-write-check.txt` next to the manifest and reads it back. Missing credentials or permissions for the manifest URL fail the export at the start instead of at the end. The file is replaced by each export, and is not deleted, because the credentials may not allow deletes.

A store path can only be found by its hash, so the import uses the manifest to find the paths of an export. The manifest lists the store path of the source code, the store paths of each flake output, the store path of flakegap, the public key of the signing key, every store path in the export, which `flakegap check` and `flakegap copy` use, the flakegap binary and the Nix installer next to the manifest, and, with `-sbom`, the SBOM files:

```json
{
  "source": "/nix/store/3kbrgablfs3p7h4fr8bx8yjjll2mm9ds-source",
  "outputs": {
    ".#packages.x86_64-linux.default": [
      "/nix/store/jqp80knj8fyssnlydj6lr9jn244yw1wl-app"
    ]
  },
  "flakegap": "/nix/store/<hash>-flakegap",
  "publicKey": "example-1:<public key>",
  "paths": [
    "/nix/store/<hash>-app",
    "/nix/store/<hash>-source",
    "..."
  ],
  "setupFiles": [
    "flakegap-x86_64-linux",
    "nix-2.36.0-x86_64-linux.tar.xz"
  ],
  "sboms": [
    "sbom/packages.x86_64-linux.default.runtime.cdx.json",
    "sbom/packages.x86_64-linux.default.runtime.spdx.json",
    "..."
  ]
}
```

Each export replaces the manifest. To keep the manifest of each version of a project, use a different URL for each version, e.g. `https://nexus.example.com/repository/raw/project/v1.2.0.json`.

Paths that are already in the binary cache are not uploaded again, so a second export only uploads the paths that changed.

Credentials for the binary cache and the manifest URL are read from the netrc file in Nix's `netrc-file` setting, `/etc/nix/netrc` by default:

```
machine nexus.example.com
  login example
  password example
```

`machine` is the host name of the URL, without the scheme, port, or path. flakegap splits the file on whitespace, and does not support quoted values, so a password that contains a space does not work. Use a Nexus user token instead.

Determinate Nix sets `netrc-file` to `/nix/var/determinate/netrc`, which `determinate-nixd` manages, so `/etc/nix/netrc` is not read. Run `nix config show netrc-file` to see the file in use. To use another file for one command, set it in `NIX_CONFIG`, which flakegap and Nix both read, e.g. `NIX_CONFIG='netrc-file = /etc/nix/netrc' flakegap export ...`.

A Nexus raw hosted repository requires strict content type validation to be turned off, and a deployment policy that allows redeploying, because the manifest is replaced on each export. The manifest can be stored in the same raw repository as the binary cache, or in a separate one.

To check the credentials and the repository before an export, upload a file with curl:

```bash
echo test > test.txt
curl --netrc-file /etc/nix/netrc --fail -T test.txt https://nexus.example.com/repository/nix/test.txt
```

A 405 response means that the URL is not a hosted repository: check that the URL contains `/repository/<name>/`, and that the repository is a hosted repository, not a proxy or group repository. A 401 response means that the credentials were not sent or were rejected: run curl with `-v`, and check for an `Authorization` header in the request.

To push to a Depot server that requires authentication, run `depot proxy` and use the proxy's local address. Depot serves the binary cache under `/nix` and raw files under `/raw/<repository>/`, e.g. `-target-store http://localhost:43407/nix -manifest-url http://localhost:43407/raw/flakegap/project.json`.

#### Export to an S3 bucket

The target store and the manifest can be in an AWS S3 bucket, or in a bucket of an S3-compatible service such as SeaweedFS or Ceph. Nix writes the binary cache with its S3 binary cache store, and flakegap uploads the manifest, the flakegap binary, and the Nix installer as objects.

```bash
flakegap export \
  -target-store 's3://example-nix-cache?region=eu-west-2' \
  -manifest-url 's3://example-flakegap/project.json?region=eu-west-2' \
  -signing-key signing.key
```

An `s3://<bucket>/<key>` manifest URL takes the same parameters as a [Nix S3 store URL](https://nix.dev/manual/nix/latest/store/types/s3-binary-cache-store), with the same defaults:

- `region`: the region of the bucket, `us-east-1` by default.
- `endpoint`: the host name of an S3-compatible service, e.g. `s3.internal.example.com`.
- `scheme`: `https` by default, or `http`.
- `profile`: the AWS configuration profile to read credentials from.
- `addressing-style`: `auto` by default, `path`, or `virtual`. `auto` uses path-style addressing for a custom endpoint, and for a bucket name that contains dots.

Other parameters, such as `compression`, are ignored, so the manifest URL can use the same parameters as the target store URL. The manifest can be in the same bucket as the binary cache, or in a separate one.

Nix and flakegap read S3 credentials from the AWS credential chain: the `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` environment variables, `~/.aws/credentials`, `~/.aws/config`, or an instance role. The netrc file is not used for S3.

For an S3-compatible service:

```bash
flakegap export \
  -target-store 's3://nix?endpoint=s3.internal.example.com' \
  -manifest-url 's3://raw/project.json?endpoint=s3.internal.example.com' \
  -signing-key signing.key
```

On the airgapped machine, import with the same kind of URLs, e.g. `flakegap import -from 's3://nix?endpoint=s3.internal.example.com' -manifest-url 's3://raw/project.json?endpoint=s3.internal.example.com'`, and add the `s3://` URL to `substituters`. Download the flakegap binary and the Nix installer from next to the manifest with an S3 client, e.g. `aws s3 cp --endpoint-url https://s3.internal.example.com s3://raw/flakegap-x86_64-linux flakegap`.

#### Import from a copy on disk

A binary cache is a directory of files, so a copy of the bucket on a disk is a `file://` binary cache. To copy the buckets of the S3 example to a disk:

```bash
aws s3 sync s3://example-nix-cache /mnt/disk/nix
aws s3 sync s3://example-flakegap /mnt/disk/raw
```

On the airgapped machine, check that every file was copied, then import from the disk:

```bash
flakegap check -from file:///mnt/disk/nix -manifest-url file:///mnt/disk/raw/project.json
flakegap import -from file:///mnt/disk/nix -manifest-url file:///mnt/disk/raw/project.json
```

The same works for a copy of a Nexus or Depot repository. File permissions, symbolic links, and executable bits are stored inside the compressed NAR files, so a copy with a tool that does not keep them, such as Windows Explorer, does not change the imported paths. The flakegap binary next to the manifest is not in a NAR file, so run `chmod +x` on it after a copy.

#### Copy an export between repositories

`flakegap copy`, or `flakegap cp`, copies an export from one binary cache and manifest URL to another, for example from a Depot server to a Nexus raw hosted repository, from an S3 bucket to a disk, or from a disk to a repository on the airgapped side.

```bash
flakegap copy \
  -from http://localhost:43407/nix \
  -from-manifest-url http://localhost:43407/raw/flakegap/project.json \
  -to https://nexus.example.com/repository/nix \
  -to-manifest-url https://nexus.example.com/repository/raw/project.json
```

The copy:

- Downloads the manifest from `-from-manifest-url`.
- Writes `flakegap-write-check.txt` next to `-to-manifest-url` and reads it back, so that missing credentials or permissions fail the copy before any store path is copied.
- Copies every store path in the manifest from `-from` to `-to` with `nix copy`, without adding the paths to the local Nix store. The signatures of each path are copied with it, so the paths do not need to be signed again. Paths that are already in the destination are skipped. Nix decompresses each NAR file and compresses it again for the destination, with xz on multiple threads by default. To change the compression, set the store parameters in the `-to` URL, e.g. `?compression=zstd`.
- Copies the flakegap binary, the Nix installer, and the SBOMs from next to the source manifest to next to the destination manifest.
- Copies the manifest unchanged, after everything else, so that an import from the destination does not find a manifest that lists paths that are not there yet.

The URLs take the same forms as `-target-store` and `-manifest-url` of the export, and `file://` URLs for a copy on disk. Credentials are read from the netrc file and the AWS credential chain, as for the export.

A manifest written by an earlier version of flakegap may not list every store path, or the flakegap binary and the Nix installer. The copy then copies the source code, the outputs, and flakegap with their runtime closures, leaves out the build inputs, the flakegap binary, and the Nix installer, and logs a warning.

Run `flakegap check` against the destination after a copy. See [Check an export](#check-an-export).

#### Upload a copy on disk to a repository

To serve a copy on disk from a repository on the airgapped side, copy the export from the disk to the repository with `flakegap copy`. To copy the export of the S3 example to a Nexus raw hosted repository:

```bash
flakegap copy \
  -from file:///mnt/disk/nix \
  -from-manifest-url file:///mnt/disk/raw/project.json \
  -to https://nexus.internal.example.com/repository/nix \
  -to-manifest-url https://nexus.internal.example.com/repository/raw/project.json
```

To copy every path in the binary cache, including paths of other exports, use `nix copy`. `--netrc-file` sets the netrc file that holds the credentials.

```bash
nix copy --netrc-file /etc/nix/netrc --all --from file:///mnt/disk/nix --to https://nexus.internal.example.com/repository/nix
```

The manifest, the flakegap binary, the Nix installer, and the SBOMs are not store paths, so upload the files of the raw directory with curl:

```bash
cd /mnt/disk/raw
find . -type f | sed 's|^\./||' | while read -r f; do
  curl --netrc-file /etc/nix/netrc --fail --silent --show-error -T "$f" "https://nexus.internal.example.com/repository/raw/$f"
done
```

Then check the repository:

```bash
flakegap check -from https://nexus.internal.example.com/repository/nix -manifest-url https://nexus.internal.example.com/repository/raw/project.json
```

#### Check an export

`flakegap check` checks that the files of every store path in the manifest are in a binary cache, or in a copy of one, without downloading the NAR files. For each store path, it downloads the narinfo file, and compares the size of the NAR file, from an HTTP HEAD request, an S3 HeadObject request, or the file system, with the size in the narinfo file. A missing narinfo file, a missing NAR file, or a NAR file of the wrong size is reported, and the command exits with a non-zero status.

```bash
flakegap check -from file:///mnt/disk/nix -manifest-url file:///mnt/disk/raw/project.json
```

Run it after each copy, for example before a disk is taken into the airgapped environment, and again on the other side. Nix checks the hash and signature of each NAR file on import, so `flakegap check` does not.

#### Import from a binary cache

If the airgapped machine does not have Nix or flakegap, download them from next to the manifest, and install Nix:

```bash
curl --netrc-file netrc -O https://nexus.internal.example.com/repository/raw/nix-2.36.0-x86_64-linux.tar.xz
tar -xJf nix-2.36.0-x86_64-linux.tar.xz
./nix-2.36.0-x86_64-linux/install --daemon
curl --netrc-file netrc -o flakegap https://nexus.internal.example.com/repository/raw/flakegap-x86_64-linux
chmod +x flakegap
```

The flakegap binary and the Nix installer are not signed. Once Nix is set up, flakegap is also available from the binary cache, with a signature, at the store path in the manifest's `flakegap` field.

On the airgapped machine, an administrator adds the binary cache and the public key of the signing key to `/etc/nix/nix.conf`, and restarts the Nix daemon. This is required once, not for each import.

```
substituters = https://nexus.internal.example.com/repository/nix
extra-trusted-public-keys = example-1:<public key>
```

See [Substitute paths from a binary cache](#substitute-paths-from-a-binary-cache) for why the substituters are replaced, the configuration of Determinate Nix, and the use of `--offline`.

The public key is the output of `nix key convert-secret-to-public < signing.key` on the machine that ran the export. The manifest also contains it, so it can be read on the airgapped machine with `curl --netrc-file /etc/nix/netrc https://nexus.internal.example.com/repository/raw/project.json | jq -r .publicKey`. Anyone with write access to the repository can replace the manifest and the paths, so check that the key in the manifest matches the key of the signing key before trusting it.

Then, any user can import the export. The import downloads the manifest, copies the source code and the outputs to the local Nix store, and copies the source code to `./code`. The source code of an export of a git repository includes the `.git` directory. Nix checks the signature of each path. Set `-code-path` to copy the source code to another directory.

```bash
flakegap import \
  -from https://nexus.internal.example.com/repository/nix \
  -manifest-url https://nexus.internal.example.com/repository/raw/project.json
cd code
nix develop
```

Nix substitutes other paths from the binary cache as they are needed, for example to rebuild the flake after a change to its source.

To import paths that are not signed by a key in `trusted-public-keys`, for example from an export without `-signing-key`, set `-no-check-sigs`. As with a tarball import, only a trusted user can import paths without a trusted signature. `-no-check-sigs` only applies to the import. Builds that substitute paths from the binary cache later, for example after a change to the source, still require a signature by a key in `trusted-public-keys`, unless `require-sigs = false` is set in `nix.conf`.

#### Substitute paths from a binary cache

A machine that has a binary cache as a substituter downloads paths from it as they are needed, without an import. On the airgapped machine, an administrator replaces the substituters in `/etc/nix/nix.conf`, and restarts the Nix daemon:

```
substituters = https://nexus.internal.example.com/repository/nix
extra-trusted-public-keys = example-1:<public key>
```

Use `substituters`, not `extra-substituters`. `extra-substituters` keeps the default substituters, such as cache.nixos.org, and Nix tries to download `nix-cache-info` from each of them on each command. On a network that drops connections instead of refusing them, each attempt waits for a timeout, and is retried. Run `nix config show substituters` to see the substituters in use.

The `/etc/nix/nix.conf` file of Determinate Nix says that it will be replaced, so put settings in `/etc/nix/nix.custom.conf` instead, or pass them to the installer with `--extra-conf`, which writes them there. `/etc/nix/nix.conf` reads `nix.custom.conf`, then adds `https://install.determinate.systems/` with `extra-substituters`, so Nix also tries to reach `install.determinate.systems`. A setting in `nix.custom.conf` can't remove it.

Then, use the flake as normal, without `--offline`:

```bash
cd code
nix develop
```

`--offline` turns off every substituter, including the binary cache, so Nix can only use paths that are already in the local store.

Nix also turns on offline mode when the machine has no network interface other than loopback, and prints `warning: you don't have Internet access; disabling some network-dependent features`. To use the binary cache, turn substitution back on for the command. `substitute = true` in `nix.conf` has no effect.

```bash
nix develop --option substitute true
NIX_CONFIG='substitute = true' nix develop
```

### Validate

Check that the Flake code can be built in an airgapped environment.

```bash
flakegap validate
```

The validation runs in a Linux container without network access. It imports the export, builds each output, and starts each development shell as an interactive shell with `nix develop`. Use `-develop-command` to also run a command in each interactive shell, for example to build the software with its tools. The command runs without network access.

Set `-platform` to the architecture of the export, e.g. `-platform arm64` for an export with `-architecture aarch64`. The default is `amd64`.

The export is extracted to a temporary directory in the home directory, which Docker Desktop and colima share with their virtual machine, so that it can be mounted into the container. Set `-temporary-path` to use another directory.

flakegap connects to the Docker host in `DOCKER_HOST`, or to the Docker host of the current Docker context, as selected with `docker context use` or `DOCKER_CONTEXT`, in the same way as the `docker` CLI.

### Manual validation

If you want to test it manually, you can run the Docker container interactively with no network access.

To run the first part of the export, create a `nix-export.tar.gz` by running the `runtime export` command inside a Docker container that has network access.

```bash
docker run -it --rm --network host -v $PWD:/code:Z -v $PWD/nix-export:/nix-export --entrypoint=/bin/bash ghcr.io/a-h/flakegap:latest
runtime export
```

This will create a `./nix-export/nix-export.tar.gz` file. Then, you can run the validation, to validate the build.

```bash
mkdir nix-export
tar -xzf nix-export.tar.gz --directory ./nix-export
docker run -it --rm --network none -v $PWD:/code:Z -v $PWD/nix-export:/nix-export --entrypoint=/bin/bash ghcr.io/a-h/flakegap:latest
```

Inside the container, the default working directory is the `/code` directory.

You can run the import:

```bash
nix copy --all --offline --impure --no-check-sigs --from file:///nix-export/
```

And run the build:

```bash
nix build
```

## Exporting development packages

If you want to export packages from package managers like PyPi (Python) or NPM (Node.js), use the https://github.com/a-h/depot project to pull the packages, and upload them to a depot instance.

## Installation

### Nix shell (source)

```bash
nix shell github:a-h/flakegap
```

### Nix flake (source)

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-24.05";
    flakegap = {
      url = "github:a-h/flakegap";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };
  outputs = { self, nixpkgs, flakegap }:
    let
      allSystems = [
        "x86_64-linux" # 64-bit Intel/AMD Linux
        "aarch64-linux" # 64-bit ARM Linux
        "aarch64-darwin" # 64-bit ARM macOS
      ];

      forAllSystems = f: nixpkgs.lib.genAttrs allSystems (system: f {
        system = system;
        pkgs = import nixpkgs {
          inherit system;
        };
      });

      devShellTools = { system, pkgs }: with pkgs; [
        flakegap.packages.${system}.default
        nmap
      ];
    in
    {
      devShells = forAllSystems ({ system, pkgs }: {
        default = pkgs.mkShell {
          buildInputs = (devShellTools { system = system; pkgs = pkgs; });
        };
      });
    };
}
```

## Nix flake (Flakehub)

Add it to your project with Flakehub's CLI:

```bash
nix run "https://flakehub.com/f/DeterminateSystems/fh/*.tar.gz" add "a-h/flakegap"
```

You can then use the Flake input, as shown here:

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-24.05";
    flakegap = {
      url = "https://flakehub.com/f/a-h/flakegap/*.tar.gz";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };
  outputs = { self, nixpkgs, flakegap }:
    let
      allSystems = [
        "x86_64-linux" # 64-bit Intel/AMD Linux
        "aarch64-linux" # 64-bit ARM Linux
        "aarch64-darwin" # 64-bit ARM macOS
      ];

      forAllSystems = f: nixpkgs.lib.genAttrs allSystems (system: f {
        system = system;
        pkgs = import nixpkgs {
          inherit system;
        };
      });

      devShellTools = { system, pkgs }: with pkgs; [
        flakegap.packages.${system}.default
        nmap
      ];
    in
    {
      devShells = forAllSystems ({ system, pkgs }: {
        default = pkgs.mkShell {
          buildInputs = (devShellTools { system = system; pkgs = pkgs; });
        };
      });
    };
}
```

## Tasks

### build

```bash
nix build
```

### build-validate

```bash
nix build .#validate
```

### develop

```bash
nix develop
```

### docker-build-local

Builds the Docker image for the architecture of the Docker host, and tags it as `ghcr.io/a-h/flakegap:local`. Requires Nix that can build for Linux, such as Nix on Linux, or Determinate Nix on macOS.

```bash
case "$(docker info --format '{{.Architecture}}')" in
  aarch64 | arm64) nixarch=aarch64 ;;
  *) nixarch=x86_64 ;;
esac
nix build ".#packages.$nixarch-linux.docker-image"
docker load < result
docker tag ghcr.io/a-h/flakegap:latest ghcr.io/a-h/flakegap:local
```

### docker-build-local-amd64

Requires Nix that can build for Linux, such as Nix on Linux, or Determinate Nix on macOS.

```bash
nix build ".#packages.x86_64-linux.docker-image"
docker load < result
docker tag ghcr.io/a-h/flakegap:latest ghcr.io/a-h/flakegap:local
```

### docker-build-local-arm64

Requires Nix that can build for Linux, such as Nix on Linux, or Determinate Nix on macOS.

```bash
nix build ".#packages.aarch64-linux.docker-image"
docker load < result
docker tag ghcr.io/a-h/flakegap:latest ghcr.io/a-h/flakegap:local
```

### docker-run

dir: testproject

```bash
docker run -v $PWD:/code:Z -v $PWD/nix-export:/nix-export ghcr.io/a-h/flakegap:latest
```

### docker-run-interactive

dir: testproject

```bash
docker run -it --rm --entrypoint=/bin/bash -v $PWD:/code:Z -v $PWD/nix-export:/nix-export ghcr.io/a-h/flakegap:latest
```

### docker-run-interactive-local

dir: testproject

```bash
docker run -it --rm --entrypoint=/bin/bash -v $PWD:/code:Z -v $PWD/nix-export:/nix-export ghcr.io/a-h/flakegap:local
```

### docker-run-interactive-local-airgapped

After running an export, you can test whether it's possible to build the results by runniing `flakegap import` and `nix build .#app-docker-image` etc.

To see the graph of dependencies, build the output, and you can see the graph with: `nix-store -q --graph `nix path-info --derivation .#app-docker-image` > output.dot`

dir: testproject

```bash
docker run -it --rm --network=none --entrypoint=/bin/bash -v $PWD:/code:Z -v $PWD/nix-export:/nix-export ghcr.io/a-h/flakegap:local
```

### test

Exports `testproject` for the architecture of the Docker host, and validates the export in the `ghcr.io/a-h/flakegap:local` image built by `docker-build-local`. `testproject` is a subdirectory of this repository, so the export copies the directory instead of cloning a git repository. The flakegap binary in the export is built from the working tree, because the tag of the version in `.version` is pushed after the tests pass.

dir: testproject

```bash
case "$(docker info --format '{{.Architecture}}')" in
  aarch64 | arm64) nixarch=aarch64 platform=arm64 ;;
  *) nixarch=x86_64 platform=amd64 ;;
esac
echo "Exporting Flake requirements..."
nix run ..#default -- export -use-filesystem-copy -architecture "$nixarch" -flakegap-ref "$(cd .. && pwd)"
echo "Validating Flake requirements..."
nix run ..#default -- validate -platform "$platform" -image ghcr.io/a-h/flakegap:local
```

### services-run

Starts the binary cache servers used by `test-depot`, `test-nexus`, and `test-s3`: a Depot server on port 43408, a SeaweedFS S3 server on port 43410, and a Sonatype Nexus Repository Community Edition container on port 48081. Each run starts with empty servers, and a new test signing key in `.services/signing.key`. Nexus requires Docker.

Nexus refuses uploads until its End User License Agreement is accepted, so `services-run` accepts the agreement at https://links.sonatype.com/products/nxrm/ce-eula in the container. To start Depot only, run `process-compose up depot`. To start SeaweedFS only, run `process-compose up seaweedfs`.

```bash
process-compose up
```

### test-depot

Exports `testproject` to the Depot server started by `services-run`, and runs the checks in `testproject/remote/remote_test.go`:

- `flakegap check` finds every file of the export in the binary cache.
- The manifest lists a runtime and a build time SBOM of each output, and each SBOM can be downloaded from next to the manifest.
- The flakegap binary and the Nix installer can be downloaded from next to the manifest.
- An import into an empty store fails when the signing key is not trusted.
- An import into an empty store with `-no-check-sigs` succeeds when the signing key is not trusted.
- An import into an empty store succeeds when the signing key is trusted, and the imported source code is a git repository that matches the exported source code.
- A second export, with the binary cache configured as a substituter, selects the same build inputs as the first.

```bash
go test -tags integration -timeout 60m -run 'TestExportToBinaryCache/depot' ./testproject/remote
```

### test-nexus

Exports `testproject` to the Nexus container started by `services-run`, with the binary cache and the manifest in two raw hosted repositories, and runs the same checks as `test-depot`.

```bash
go test -tags integration -timeout 60m -run 'TestExportToBinaryCache/nexus' ./testproject/remote
```

### test-s3

Exports `testproject` to the SeaweedFS server started by `services-run`, with the binary cache in the `nix` bucket and the manifest in the `raw` bucket, and runs the same checks as `test-depot`. It also checks that:

- An export with the wrong S3 credentials fails before it builds anything.
- A copy of both buckets on disk, made with `aws s3 sync`, passes `flakegap check`, and can be imported with `file://` URLs.
- `flakegap check` reports a NAR file that is deleted from the copy on disk.

```bash
go test -tags integration -timeout 60m -run 'TestExportToBinaryCache/s3' ./testproject/remote
```

### test-local-export

Exports `testproject` with `go run`, for the architecture of the Docker host.

dir: testproject

```bash
case "$(docker info --format '{{.Architecture}}')" in
  aarch64 | arm64) nixarch=aarch64 ;;
  *) nixarch=x86_64 ;;
esac
echo "Exporting Flake requirements..."
go run ../cmd/flakegap export -use-filesystem-copy -architecture "$nixarch"
```

### test-local-validate

Validates the export written by `test-local-export` in the `ghcr.io/a-h/flakegap:local` image built by `docker-build-local`.

dir: testproject

```bash
case "$(docker info --format '{{.Architecture}}')" in
  aarch64 | arm64) platform=arm64 ;;
  *) platform=amd64 ;;
esac
echo "Validating Flake requirements..."
go run ../cmd/flakegap validate -platform "$platform" -image ghcr.io/a-h/flakegap:local
```

### test-ubuntu

Exports `testproject`, then tests the export in an Ubuntu container with a multi-user Nix install and no network access. The test checks that an untrusted user cannot import the export, imports it as root, builds each output as a normal user, rebuilds after a change to the source, and starts an interactive shell with `nix develop`. Requires Docker, and Nix that can build for Linux, such as Determinate Nix on macOS. The test uses Ubuntu 26.04 by default. Set `UBUNTU_VERSION` to test another release, e.g. `UBUNTU_VERSION=24.04`.

```bash
./testproject/ubuntu/run.sh
```

### unit-test

```bash
go test ./... -timeout 10m
```

### push-tag

```bash
version push
```
