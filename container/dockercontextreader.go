package container

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const maxDockerConfigBytes = 1_000_000

// DockerContextReader finds the Docker host of the current Docker context, in the same way as the docker CLI. The
// Docker client library only reads DOCKER_HOST, so without it, flakegap would not find Docker hosts that are selected
// with a context, such as colima.
type DockerContextReader struct {
	// ConfigDir is the Docker configuration directory: DOCKER_CONFIG, or ~/.docker.
	ConfigDir string
	// Getenv reads environment variables.
	Getenv func(key string) string
}

// NewDockerContextReader creates a DockerContextReader for the Docker configuration directory of the current user.
func NewDockerContextReader() (r DockerContextReader, err error) {
	configDir := os.Getenv("DOCKER_CONFIG")
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return r, fmt.Errorf("failed to find home directory: %w", err)
		}
		configDir = filepath.Join(home, ".docker")
	}
	return DockerContextReader{
		ConfigDir: configDir,
		Getenv:    os.Getenv,
	}, nil
}

// FindHost returns the Docker host of the current Docker context, or an empty string if DOCKER_HOST is set, or the
// default context is selected, because the Docker client library already reads DOCKER_HOST and the default host.
func (r DockerContextReader) FindHost() (host string, err error) {
	if r.Getenv("DOCKER_HOST") != "" {
		return "", nil
	}
	name := r.Getenv("DOCKER_CONTEXT")
	if name == "" {
		name, err = r.readCurrentContext()
		if err != nil {
			return "", err
		}
	}
	if name == "" || name == "default" {
		return "", nil
	}

	// The docker CLI stores the metadata of each context in a directory named after the SHA-256 hash of its name.
	hash := sha256.Sum256([]byte(name))
	path := filepath.Join(r.ConfigDir, "contexts", "meta", hex.EncodeToString(hash[:]), "meta.json")
	var meta struct {
		Endpoints struct {
			Docker struct {
				Host string `json:"Host"`
			} `json:"docker"`
		} `json:"Endpoints"`
	}
	found, err := r.decodeFile(path, &meta)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("docker context %q not found in %q", name, r.ConfigDir)
	}
	if meta.Endpoints.Docker.Host == "" {
		return "", fmt.Errorf("docker context %q has no Docker endpoint", name)
	}
	return meta.Endpoints.Docker.Host, nil
}

// readCurrentContext returns the currentContext setting of config.json, or an empty string if the file does not
// exist or does not set it.
func (r DockerContextReader) readCurrentContext() (name string, err error) {
	var config struct {
		CurrentContext string `json:"currentContext"`
	}
	if _, err = r.decodeFile(filepath.Join(r.ConfigDir, "config.json"), &config); err != nil {
		return "", err
	}
	return config.CurrentContext, nil
}

// decodeFile decodes the JSON file at path into v, and returns false if the file does not exist.
func (r DockerContextReader) decodeFile(path string, v any) (found bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to open %q: %w", path, err)
	}
	defer f.Close()
	if err = json.NewDecoder(&io.LimitedReader{R: f, N: maxDockerConfigBytes}).Decode(v); err != nil {
		return false, fmt.Errorf("failed to decode %q: %w", path, err)
	}
	return true, nil
}
