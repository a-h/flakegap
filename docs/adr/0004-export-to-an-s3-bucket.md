# 4. Export to an S3 bucket

Date: 2026-12-14

## Status

Accepted

Amends [3. Export to a remote binary cache](0003-export-to-a-remote-binary-cache.md)

## Context

ADR 3 added `-target-store` and `-manifest-url`. The target store is passed to `nix copy`, so an `s3://` store already works for the store paths. The manifest, the flakegap binary, and the Nix installer are uploaded with HTTP PUT requests authenticated with the netrc file, so an export to S3 also needs an HTTP server for them.

An organization that transfers data across the airgap with S3 buckets, on AWS or on an S3-compatible service, has no such HTTP server.

The contents of a bucket may also be copied to a disk, for example with `aws s3 sync`, and the disk taken into the airgapped environment. Copies made by people, for example with Windows Explorer, can miss files. A missing file is only found when Nix needs it, which may be when the flake is rebuilt after a change, long after the import.

The manifest is uploaded at the end of the export, so missing credentials or permissions for the manifest URL were only found after the export had built and uploaded every store path.

## Decision

`-manifest-url` accepts `s3://<bucket>/<key>` URLs as well as `http://` and `https://` URLs, on both export and import. The import also accepts `file://` URLs, so that a copy of a bucket on a disk can be imported with `-from file:///mnt/disk/nix -manifest-url file:///mnt/disk/raw/project.json`. The flakegap binary and the Nix installer are uploaded to the same directory as the manifest, as for HTTP. Both arguments are validated before the export starts, so an invalid manifest URL does not fail an export after the store paths are uploaded.

### URL parameters

An `s3://` manifest URL takes the parameters of Nix's S3 binary cache store, with Nix's defaults: `region` (`us-east-1`), `endpoint`, `scheme` (`https`), `profile`, and `addressing-style` (`auto`: path-style for a custom endpoint, or a bucket name that contains dots). Other parameters, such as `compression`, are ignored. A user can copy the parameters of the target store URL to the manifest URL, and both connect to the bucket in the same way.

When files are uploaded next to the manifest, the query string of the manifest URL is kept, because it holds the connection settings.

### Credentials

S3 requests authenticate with the AWS SDK's default credential chain, as Nix's S3 store does: environment variables, the shared configuration and credentials files, and instance roles. The netrc file is only used for HTTP.

### Implementation

The AWS SDK for Go v2 makes the S3 requests. `s3store.New` loads the AWS configuration and creates the S3 client once, with the connection parameters of the URL that it is passed, and returns an error if the configuration cannot be loaded. Checksums are only sent and checked when an operation requires them, because some S3-compatible services do not support the checksums that the SDK adds by default. Uploads require a seekable body, because the request signature includes a hash of the body.

The `store` package holds a `Store` interface with `Put`, `Get`, and `GetSize` operations. Each implementation is in its own package:

- `store/httpstore` uses HTTP PUT, GET, and HEAD requests, with netrc credentials. It was previously the `rawrepository` package.
- `store/s3store` uses the S3 PutObject, GetObject, and HeadObject operations, and parses `s3://` URLs.
- `store/filestore` reads and writes `file://` URLs.

`store.New` returns the implementation for the scheme of a URL. Each user of a store works with one kind of URL: the exporter and the importer with the manifest URL, and the check with the manifest URL and the binary cache URL, so each creates its store once. A missing file is reported with `fs.ErrNotExist`, so that the implementations do not depend on the `store` package.

The binary cache exporter and importer parse the netrc file in their constructors. A missing netrc file is treated as an empty one, so HTTP requests are sent without credentials.

### Write check before the export

Before it builds anything, the export writes `flakegap-write-check.txt` to the directory of the manifest URL, with the same credentials as the manifest upload, and reads it back. The file is replaced by each export. It is not deleted, because the credentials may allow writes but not deletes, as with a Nexus deployment policy.

Each exporter has a `CheckAccess` method that the export calls before it builds anything. The binary cache exporter writes the file above. The tarball exporter creates and removes a temporary file in the directory of the export file, so that a directory that cannot be written is also found at the start. The exporter is created once, before the Nix export, and receives the refs, store paths, and setup files that the Nix export produced in its `Export` method.

### Check command

The manifest lists every store path that the export copied, in a `paths` field. The paths are the closures of each output, its derivation, and its selected build inputs, the flake's inputs from `nix flake archive --json`, the source code, and flakegap. An export that resumes reads the paths of each completed output from its completion marker file, which previously was empty.

`flakegap check -from <binary cache URL> -manifest-url <manifest URL>` downloads the narinfo file of each path, and reads the size of its NAR file without downloading it, with an HTTP HEAD request, an S3 HeadObject request, or the file system. A missing narinfo file, a missing NAR file, or a NAR file whose size does not match the narinfo file is reported. Paths are checked 16 at a time. The check does not verify hashes or signatures, because Nix verifies both on import.

A manifest written by an earlier version of flakegap has no `paths` field, so only the source, the outputs, and flakegap are checked.

### Testing

`services-run` starts SeaweedFS (`weed mini`) on port 43410, with the `nix` and `raw` buckets and the test credentials in `testproject/remote/s3.json`. `TestExportToBinaryCache` has an `s3` case that runs the same checks as the Depot and Nexus cases, and the `test-s3` task runs it. Every case runs `flakegap check` against the binary cache. The `s3` case also checks that an export with the wrong credentials fails at the write check, copies both buckets to disk with `aws s3 sync`, checks and imports the copy with `file://` URLs, and checks that `flakegap check` reports a NAR file deleted from the copy. Unit tests with a fake HTTP client cover the URL parsing, the request URLs for AWS and path-style endpoints, and the selection of a store by scheme.

## Alternatives considered

- **Require an HTTP server for the manifest.** This works, but an organization that only has S3 needs a second service.
- **Run the `aws` CLI to upload the manifest.** This adds a runtime dependency that is not present on every machine, and is not in the flakegap Docker image.
- **Implement AWS Signature Version 4 in flakegap.** This avoids a dependency, but credential discovery (profiles, SSO, instance roles) is a large part of the SDK, and users expect the same credentials as Nix.
- **Use a presigned HTTPS URL as `-manifest-url`.** This works with the existing HTTP client for one upload, but a presigned URL is valid for one key, so the files next to the manifest cannot be uploaded, and the URL expires.
- **A client that holds every store and selects one for each request.** Each user of a store only works with one kind of URL, so selecting the store on each request adds a dispatch step without a use.
- **Check the manifest URL by writing the manifest at the start.** A placeholder manifest would replace the manifest of the previous export, so an import during the export would fail.
- **Delete the write check file.** Credentials may allow writes but not deletes, and a failed delete would either fail the export or need to be ignored.
- **Check by downloading every NAR file.** This finds corrupt files as well as missing ones, but downloads the whole export. Nix checks the hash of each NAR file on import.
- **Walk the references in each narinfo file instead of listing every path in the manifest.** This finds the runtime closures of the outputs, but not the build inputs, which are not referenced by the outputs.
- **MinIO as the test server.** MinIO has been removed from nixpkgs because upstream abandoned it. `rclone serve s3` also passes the tests, but SeaweedFS is a complete S3 implementation that is used in production, so it is closer to the services that flakegap is used with.

## Consequences

- An export can be pushed to, and imported from, S3 without an HTTP server, or imported from a copy on disk.
- Missing credentials or permissions for the manifest URL fail the export at the start.
- A copy of an export can be checked before and after it is taken across the airgap.
- The manifest of a large export is larger, because it lists every store path. The test project lists 3,789 paths.
- flakegap depends on the AWS SDK for Go v2, which increases the binary size.
- The flakegap binary and the Nix installer in a bucket are downloaded with an S3 client, such as `aws s3 cp`, unless the bucket allows anonymous reads over HTTPS.
- Nix's S3 store parameters are copied, not shared. If Nix changes a default, such as the region, the manifest URL parameters must be updated to match.
