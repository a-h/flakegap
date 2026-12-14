package narinfo

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// NarInfo is the subset of a Nix binary cache narinfo file that flakegap reads.
type NarInfo struct {
	// StorePath is the store path that the narinfo file describes.
	StorePath string
	// URL is the path of the NAR file, relative to the binary cache.
	URL string
	// FileSize is the size of the NAR file in bytes, or 0 if the narinfo file does not record it.
	FileSize uint64
	// References are the base names of the store paths that the store path refers to.
	References []string
}

// Parse reads a narinfo file. Keys that flakegap does not read are ignored, as Nix ignores them, so that narinfo
// files written by newer versions of Nix, which add keys such as Provenance, can be read.
func Parse(r io.Reader) (ni NarInfo, err error) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return ni, fmt.Errorf("invalid line %q", line)
		}
		v = strings.TrimSpace(v)
		switch k {
		case "StorePath":
			ni.StorePath = v
		case "URL":
			ni.URL = v
		case "FileSize":
			ni.FileSize, err = strconv.ParseUint(v, 10, 64)
			if err != nil {
				return ni, fmt.Errorf("invalid FileSize %q: %w", v, err)
			}
		case "References":
			ni.References = strings.Fields(v)
		}
	}
	if err = scanner.Err(); err != nil {
		return ni, fmt.Errorf("failed to read narinfo: %w", err)
	}
	return ni, nil
}
