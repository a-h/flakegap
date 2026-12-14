package container

import "fmt"

var linuxAMD64 = Platform{
	Architecture:    "amd64",
	Platform:        "linux",
	NixArchitecture: "x86_64",
}

var linuxARM64 = Platform{
	Architecture:    "arm64",
	Platform:        "linux",
	NixArchitecture: "aarch64",
}

var dockerPlatforms = map[string]Platform{
	"linux/amd64":   linuxAMD64,
	"amd64":         linuxAMD64,
	"x86_64":        linuxAMD64,
	"x86_64-linux":  linuxAMD64,
	"linux/arm64":   linuxARM64,
	"arm64":         linuxARM64,
	"aarch64":       linuxARM64,
	"aarch64-linux": linuxARM64,
}

func NewPlatform(s string) (Platform, error) {
	p, ok := dockerPlatforms[s]
	if !ok {
		return Platform{}, fmt.Errorf("unknown docker platform %q", s)
	}
	return p, nil
}

type Platform struct {
	Architecture string
	Platform     string
	// NixArchitecture is the architecture in Nix system names, e.g. x86_64 in x86_64-linux.
	NixArchitecture string
}

func (p Platform) String() string {
	return fmt.Sprintf("%s/%s", p.Platform, p.Architecture)
}
