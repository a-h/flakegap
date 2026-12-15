# 5. Create software bills of materials with sbomnix

Date: 2026-12-15

## Status

Accepted

## Context

Issue #7 asks for a software bill of materials (SBOM) and an antivirus report of each export. Organizations that move software across an airgap often have to show what they are moving, and scan it for vulnerabilities, before or after the transfer.

The options considered for creating SBOMs were:

- A feature of Nix itself. Nix has no command that writes an SBOM.
- Syft, which Grype uses to create SBOMs. Syft finds packages through package manager databases and language lock files, which Nix store paths do not have, so it finds almost nothing in a Nix closure.
- FlakeBOM from Determinate Systems. It is only available to customers of its Secure Packages product.
- Writing SBOMs in flakegap from `nix path-info` and `nix derivation show`. This would duplicate sbomnix, without its nixpkgs metadata, such as licenses and CPE identifiers, which vulnerability scanners match on.
- [sbomnix](https://github.com/tiiuae/sbomnix), which is packaged in nixpkgs. It writes CycloneDX, SPDX, and CSV SBOMs of a flake reference or store path, of the runtime closure by default, or of the build time closure with `--buildtime`.

sbomnix takes one flake reference per run. A single SBOM of the whole export would need a generated Nix expression that depends on every output, or a merge of the SBOMs of each output with another tool, and it would hide which output a package belongs to.

## Decision

`flakegap export -sbom` runs sbomnix twice for each exported output, once for the runtime closure and once for the build time closure, and writes CycloneDX JSON, SPDX JSON, and CSV files named after the output, e.g. `packages.x86_64-linux.default.runtime.cdx.json`. The option is off by default, because it adds time to the export, a few seconds for each output in the test project.

sbomnix is built from the `sbomnix` package of the flakegap flake at `-flakegap-ref`, for the system that runs the export, so that each version of flakegap uses a known version of sbomnix. The export archives the flake to the local store before it runs sbomnix, because sbomnix reads package metadata from the flake's source and its nixpkgs input there.

A tarball export holds the SBOMs in its `sbom` directory. An export to a binary cache uploads them to the `sbom` directory next to the manifest, and lists them in the `sboms` field of the manifest.

flakegap does not scan for vulnerabilities or malware. The scanners, their databases, and the policies for acting on findings differ between environments, and a scanner that reads CycloneDX or SPDX, such as Grype, can scan the SBOMs.

## Consequences

An export with `-sbom` describes each output, and the packages needed to rebuild it, in standard formats that vulnerability scanners and compliance tools read.

The export depends on sbomnix, and on its use of the Nix CLI. A change to Nix that breaks sbomnix breaks exports with `-sbom` until the nixpkgs input of the flakegap flake is updated.

The quality of the SBOMs depends on sbomnix. Packages that are not in nixpkgs, such as the flake's own packages, have no metadata from nixpkgs, and sbomnix matches CPE identifiers heuristically, so a scan may miss or misreport vulnerabilities.
