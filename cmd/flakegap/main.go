package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/a-h/flakegap/checkcmd"
	"github.com/a-h/flakegap/copycmd"
	"github.com/a-h/flakegap/export"
	"github.com/a-h/flakegap/importcmd"
	"github.com/a-h/flakegap/sloghandler"
	"github.com/a-h/flakegap/validate"
)

// stringSliceFlag accumulates repeated flag values.
type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ", ")
}

func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

var version string

func main() {
	if len(os.Args) < 2 || os.Args[1] == "--help" || os.Args[1] == "-h" {
		printUsage()
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error

	switch os.Args[1] {
	case "version":
		fallthrough
	case "-v":
		fallthrough
	case "--version":
		fallthrough
	case "-version":
		fmt.Println(version)
	case "export":
		err = exportCmd(ctx)
	case "import":
		err = importCmd(ctx)
	case "check":
		err = checkCmd(ctx)
	case "copy", "cp":
		err = copyCmd(ctx)
	case "validate":
		err = validateCmd(ctx)
	default:
		fmt.Printf("flakegap: unknown command %q\n", os.Args[1])
		fmt.Println()
		printUsage()
	}

	if err != nil {
		log := newLogger("error", false, os.Stderr)
		log.Error("error", slog.Any("error", err))
		os.Exit(1)
	}
}

func newLogger(logLevel string, verbose bool, stderr io.Writer) *slog.Logger {
	if verbose {
		logLevel = "debug"
	}
	level := slog.LevelInfo.Level()
	switch logLevel {
	case "debug":
		level = slog.LevelDebug.Level()
	case "warn":
		level = slog.LevelWarn.Level()
	case "error":
		level = slog.LevelError.Level()
	}
	log := slog.New(sloghandler.NewHandler(stderr, &slog.HandlerOptions{
		AddSource: logLevel == "debug",
		Level:     level,
	}))

	log = log.With(slog.String("version", version))
	log = log.With(slog.String("flakegap", "client"))
	return log
}

func exportCmd(ctx context.Context) error {
	args := export.Args{}
	var verboseFlag bool
	var logLevelFlag string
	var outputsFlag stringSliceFlag
	cmdFlags := flag.NewFlagSet("export", flag.ContinueOnError)
	cmdFlags.StringVar(&args.Code, "source-path", ".", "Path to the directory containing the flake.")
	cmdFlags.StringVar(&args.ExportFileName, "export-filename", "", "Filename to write the output file to - defaults to <source-path>/nix-export.tar.gz")
	cmdFlags.StringVar(&args.Architecture, "architecture", "x86_64", "Architecture to build for, e.g. x86_64, aarch64")
	cmdFlags.StringVar(&args.Platform, "platform", "linux", "Platform to build for, e.g. linux, darwin")
	cmdFlags.BoolVar(&verboseFlag, "v", false, "")
	cmdFlags.StringVar(&logLevelFlag, "log-level", "info", "")
	cmdFlags.StringVar(&args.TemporaryPath, "temporary-path", "", "Directory to write temporary files to")
	cmdFlags.BoolVar(&args.ExportNix, "export-nix", true, "Export the Nix store paths required to build the flake.")
	cmdFlags.Var(&outputsFlag, "output", "Specific flake output to export, e.g. .#devShells.x86_64-linux.default. May be repeated. Defaults to all outputs.")
	cmdFlags.BoolVar(&args.Clean, "clean", false, "Remove the working directory before starting, forcing a full re-export.")
	cmdFlags.StringVar(&args.BuildInputs, "build-inputs", export.BuildInputsUncached, "Build inputs to export. \"uncached\" walks the dependencies of each flake output and exports each dependency. It stops at dependencies that a binary cache holds, such as nixpkgs packages, and follows dependencies that no binary cache holds, such as those built from the flake's source, so that they can be rebuilt after changes to the source. \"all\" exports every dependency in the build closure, including the bootstrap chain, so that changes to nixpkgs packages can also be rebuilt.")
	cmdFlags.BoolVar(&args.UseFilesystemCopy, "use-filesystem-copy", false, "Copy the source directory instead of cloning it with git. The copy includes files ignored by .gitignore.")
	cmdFlags.BoolVar(&args.AllowDirty, "allow-dirty", false, "Allow export of a git repository with uncommitted changes. Uncommitted changes are not included in the exported source.")
	cmdFlags.StringVar(&args.TargetStore, "target-store", "", "Nix store URL to export to instead of a tarball, e.g. https://nexus.example.com/repository/nix or s3://bucket?region=eu-west-2. Parameters such as compression=zstd can be set in the URL. Defaults to xz compression with parallel compression enabled. HTTP credentials are read from Nix's netrc-file, and S3 credentials from the AWS credential chain.")
	cmdFlags.StringVar(&args.ManifestURL, "manifest-url", "", "http://, https://, or s3:// URL to upload the manifest of the export to, e.g. https://nexus.example.com/repository/raw/project.json or s3://bucket/flakegap/project.json?region=eu-west-2. An s3:// URL takes the same region, endpoint, profile, scheme, and addressing-style parameters as a Nix S3 store URL. The manifest lists the store paths of the source code and of each flake output, and the public key of the signing key, so that the import can find them. Required when -target-store is not a file:// store.")
	cmdFlags.StringVar(&args.SigningKey, "signing-key", "", "Path to a Nix secret key file, created with nix key generate-secret, to sign the exported store paths with. A tarball export signs every path in the tarball, so that the paths can be uploaded to a binary cache and substituted. For a remote target store, use the same key for each export, because paths that are already in the target store are not signed again. If not set, the paths are not signed, and an import from the target store fails unless the binary cache server signs them, or the import uses -no-check-sigs.")
	cmdFlags.BoolVar(&args.ExportTools, "export-tools", true, "Add flakegap and the Nix installer for the target system to the export, so that they can be installed on the airgapped machine.")
	cmdFlags.StringVar(&args.FlakegapRef, "flakegap-ref", getFlakegapRef(), "Flake reference of the flakegap flake to build for the target system. Defaults to the version of this flakegap binary.")
	cmdFlags.StringVar(&args.NixVersion, "nix-version", "2.36.0", "Version of the Nix installer to download from releases.nixos.org for the target system.")
	cmdFlags.BoolVar(&args.SBOM, "sbom", false, "Add a runtime and a build time software bill of materials (SBOM) of each output to the export, in CycloneDX JSON, SPDX JSON, and CSV formats. The SBOMs are created with sbomnix, built from the flakegap flake at -flakegap-ref. A tarball export holds them in the sbom directory, and an export to a remote store uploads them to the sbom directory next to the manifest.")
	cmdFlags.BoolVar(&args.Help, "help", false, "Show usage and quit")
	cmdFlags.Parse(os.Args[2:])
	if args.ExportFileName == "" {
		args.ExportFileName = filepath.Join(args.Code, "nix-export.tar.gz")
	}
	args.Outputs = []string(outputsFlag)
	if args.Help {
		cmdFlags.PrintDefaults()
		os.Exit(1)
	}
	log := newLogger(logLevelFlag, verboseFlag, os.Stderr)
	return export.Run(ctx, log, args)
}

// getFlakegapRef returns the flake reference of this version of flakegap, or of the latest version if this binary
// was built without a version.
func getFlakegapRef() (ref string) {
	if version == "" {
		return "github:a-h/flakegap"
	}
	return "github:a-h/flakegap/" + version
}

func checkCmd(ctx context.Context) error {
	args := checkcmd.Args{}
	var verboseFlag bool
	var logLevelFlag string
	cmdFlags := flag.NewFlagSet("check", flag.ContinueOnError)
	cmdFlags.StringVar(&args.From, "from", "", "URL of the binary cache to check, e.g. file:///mnt/disk/nix for a copy of a bucket on a disk, or the URL passed to -target-store.")
	cmdFlags.StringVar(&args.ManifestURL, "manifest-url", "", "http://, https://, s3://, or file:// URL of the manifest uploaded by the export.")
	cmdFlags.BoolVar(&verboseFlag, "v", false, "")
	cmdFlags.StringVar(&logLevelFlag, "log-level", "info", "")
	cmdFlags.BoolVar(&args.Help, "help", false, "Show usage and quit")
	cmdFlags.Parse(os.Args[2:])
	if args.Help {
		cmdFlags.PrintDefaults()
		os.Exit(1)
	}
	log := newLogger(logLevelFlag, verboseFlag, os.Stderr)
	return checkcmd.Run(ctx, log, args)
}

func copyCmd(ctx context.Context) error {
	args := copycmd.Args{}
	var verboseFlag bool
	var logLevelFlag string
	cmdFlags := flag.NewFlagSet("copy", flag.ContinueOnError)
	cmdFlags.StringVar(&args.From, "from", "", "URL of the binary cache to copy the export from, e.g. https://depot.example.com/nix, or the URL passed to -target-store.")
	cmdFlags.StringVar(&args.FromManifestURL, "from-manifest-url", "", "http://, https://, s3://, or file:// URL of the manifest of the export to copy.")
	cmdFlags.StringVar(&args.To, "to", "", "Nix store URL of the binary cache to copy the export to, e.g. https://nexus.example.com/repository/nix, s3://bucket?region=eu-west-2, or file:///mnt/disk/nix. Parameters such as compression=zstd can be set in the URL. Defaults to xz compression with parallel compression enabled.")
	cmdFlags.StringVar(&args.ToManifestURL, "to-manifest-url", "", "http://, https://, s3://, or file:// URL to upload the manifest to. The files next to the manifest, such as the flakegap binary, the Nix installer, and the SBOMs, are uploaded next to it.")
	cmdFlags.BoolVar(&verboseFlag, "v", false, "")
	cmdFlags.StringVar(&logLevelFlag, "log-level", "info", "")
	cmdFlags.BoolVar(&args.Help, "help", false, "Show usage and quit")
	cmdFlags.Parse(os.Args[2:])
	if args.Help {
		cmdFlags.PrintDefaults()
		os.Exit(1)
	}
	log := newLogger(logLevelFlag, verboseFlag, os.Stderr)
	return copycmd.Run(ctx, log, args)
}

func importCmd(ctx context.Context) error {
	args := importcmd.Args{}
	var verboseFlag bool
	var logLevelFlag string
	cmdFlags := flag.NewFlagSet("import", flag.ContinueOnError)
	cmdFlags.StringVar(&args.ImportFileName, "import-filename", "nix-export.tar.gz", "Path to the tar.gz file created by the export command.")
	cmdFlags.StringVar(&args.From, "from", "", "URL of the binary cache that the export was uploaded to with -target-store. When set, the import copies the source code and outputs listed in the manifest at -manifest-url instead of extracting -import-filename.")
	cmdFlags.StringVar(&args.ManifestURL, "manifest-url", "", "http://, https://, s3://, or file:// URL of the manifest uploaded by the export.")
	cmdFlags.StringVar(&args.CodePath, "code-path", "code", "Directory to copy the source code to when -from is set. The directory must not exist.")
	cmdFlags.BoolVar(&args.NoCheckSigs, "no-check-sigs", false, "Accept paths from the binary cache set by -from that are not signed by a key in trusted-public-keys, for example an export without -signing-key. Requires a trusted user.")
	cmdFlags.BoolVar(&verboseFlag, "v", false, "")
	cmdFlags.StringVar(&logLevelFlag, "log-level", "info", "")
	cmdFlags.StringVar(&args.TemporaryPath, "temporary-path", "", "Directory to write temporary files to")
	cmdFlags.BoolVar(&args.Help, "help", false, "Show usage and quit")
	cmdFlags.Parse(os.Args[2:])
	if args.Help {
		cmdFlags.PrintDefaults()
		os.Exit(1)
	}
	log := newLogger(logLevelFlag, verboseFlag, os.Stderr)
	return importcmd.Run(ctx, log, args)
}

func validateCmd(ctx context.Context) error {
	args := validate.Args{}
	var verboseFlag bool
	var logLevelFlag string
	cmdFlags := flag.NewFlagSet("validate", flag.ContinueOnError)
	cmdFlags.StringVar(&args.ExportFileName, "export-filename", "nix-export.tar.gz", "Filename of the nix-export.tar.gz file, defaults to nix-export.tar.gz")
	cmdFlags.StringVar(&args.Platform, "platform", "amd64", "Platform to run the export on, e.g. amd64 / x86_64, arm64 / aarch64")
	cmdFlags.StringVar(&args.Image, "image", "ghcr.io/a-h/flakegap:latest", "Image to run")
	cmdFlags.StringVar(&args.TemporaryPath, "temporary-path", "", "Directory to extract the export to. Defaults to the home directory, which Docker Desktop and colima share with their virtual machine.")
	cmdFlags.StringVar(&args.DevelopCommand, "develop-command", "", "Command to run in each development shell. Each development shell is started as an interactive shell with nix develop whether or not a command is set.")
	cmdFlags.BoolVar(&verboseFlag, "v", false, "")
	cmdFlags.StringVar(&logLevelFlag, "log-level", "info", "")
	cmdFlags.BoolVar(&args.Help, "help", false, "Show usage and quit")
	cmdFlags.Parse(os.Args[2:])
	if args.Help {
		cmdFlags.PrintDefaults()
		os.Exit(1)
	}
	log := newLogger(logLevelFlag, verboseFlag, os.Stderr)
	return validate.Run(ctx, log, args)
}

func printUsage() {
	fmt.Println(`flakegap

Export Nix packages required to build a flake on an airgapped system.

Usage:

  flakegap export
    - Exports all of the source code, builds, devShells and dependencies.

  flakegap export -target-store <binary cache URL> -manifest-url <manifest URL>
    - Exports to a binary cache, such as a Nexus raw repository or an S3 bucket, instead of a tarball.

  flakegap validate
    - Validates that the export worked by running a build in an airgapped container.

  flakegap import
    - Imports the output of the export command into the local Nix store.

  flakegap check -from <binary cache URL> -manifest-url <manifest URL>
    - Checks that every file of an export is in a binary cache, or in a copy of one on a disk.

  flakegap import -from <binary cache URL> -manifest-url <manifest URL>
    - Copies the source code and outputs of an export from a binary cache.

  flakegap copy -from <binary cache URL> -from-manifest-url <manifest URL> -to <binary cache URL> -to-manifest-url <manifest URL>
    - Copies an export from one binary cache to another, e.g. from Depot to Nexus. Also available as flakegap cp.

  flakegap version
    - Print the version of flakegap.`)
}
