package container

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const colimaMeta = `{"Name":"colima","Metadata":{"Description":"colima"},"Endpoints":{"docker":{"Host":"unix:///Users/test/.colima/default/docker.sock","SkipTLSVerify":false}}}`

// writeContextMeta writes the metadata of the context called name to configDir, in the layout of the docker CLI.
func writeContextMeta(t *testing.T, configDir, name, contents string) {
	t.Helper()
	hash := sha256.Sum256([]byte(name))
	dir := filepath.Join(configDir, "contexts", "meta", hex.EncodeToString(hash[:]))
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("failed to create context directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(contents), 0644); err != nil {
		t.Fatalf("failed to write context metadata: %v", err)
	}
}

func TestDockerContextReaderFindHost(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		config   string
		expected string
	}{
		{
			name:     "the host of the current context in config.json is used",
			config:   `{"currentContext": "colima"}`,
			expected: "unix:///Users/test/.colima/default/docker.sock",
		},
		{
			name:     "DOCKER_CONTEXT selects the context instead of config.json",
			env:      map[string]string{"DOCKER_CONTEXT": "colima"},
			config:   `{"currentContext": "default"}`,
			expected: "unix:///Users/test/.colima/default/docker.sock",
		},
		{
			name:   "DOCKER_HOST is left to the Docker client library",
			env:    map[string]string{"DOCKER_HOST": "tcp://127.0.0.1:2375"},
			config: `{"currentContext": "colima"}`,
		},
		{
			name:   "the default context is left to the Docker client library",
			config: `{"currentContext": "default"}`,
		},
		{
			name:   "a config.json without a current context uses the default host",
			config: `{"auths": {}}`,
		},
		{
			name: "a missing config.json uses the default host",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configDir := t.TempDir()
			writeContextMeta(t, configDir, "colima", colimaMeta)
			if tt.config != "" {
				if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte(tt.config), 0644); err != nil {
					t.Fatalf("failed to write config.json: %v", err)
				}
			}
			r := DockerContextReader{ConfigDir: configDir, Getenv: func(key string) string { return tt.env[key] }}

			host, err := r.FindHost()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if diff := cmp.Diff(tt.expected, host); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestDockerContextReaderFindHostErrors(t *testing.T) {
	tests := []struct {
		name   string
		meta   string
		config string
	}{
		{name: "a current context that does not exist is an error", config: `{"currentContext": "missing"}`},
		{name: "a context without a Docker endpoint is an error", config: `{"currentContext": "colima"}`, meta: `{"Name":"colima","Endpoints":{}}`},
		{name: "a config.json that is not JSON is an error", config: `{`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configDir := t.TempDir()
			if tt.meta != "" {
				writeContextMeta(t, configDir, "colima", tt.meta)
			}
			if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte(tt.config), 0644); err != nil {
				t.Fatalf("failed to write config.json: %v", err)
			}
			r := DockerContextReader{ConfigDir: configDir, Getenv: func(key string) string { return "" }}

			if _, err := r.FindHost(); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
