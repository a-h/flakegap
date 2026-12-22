package manifest

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/a-h/flakegap/netrc"
	"github.com/a-h/flakegap/store/filestore"
	"github.com/a-h/flakegap/store/httpstore"
	"github.com/google/go-cmp/cmp"
)

type request struct {
	Method        string
	URL           string
	Authorization string
	ContentType   string
	Body          string
}

type fakeTransport struct {
	m        sync.Mutex
	status   int
	body     string
	requests []request
}

func (f *fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.m.Lock()
	defer f.m.Unlock()
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
	}
	f.requests = append(f.requests, request{
		Method:        req.Method,
		URL:           req.URL.String(),
		Authorization: req.Header.Get("Authorization"),
		ContentType:   req.Header.Get("Content-Type"),
		Body:          string(body),
	})
	return &http.Response{StatusCode: f.status, Body: io.NopCloser(strings.NewReader(f.body))}, nil
}

func createTestClient(t *testing.T, transport *fakeTransport, netrcContents string) *Client {
	t.Helper()
	n, err := netrc.Parse(strings.NewReader(netrcContents))
	if err != nil {
		t.Fatalf("failed to parse netrc: %v", err)
	}
	s := httpstore.New(slog.New(slog.DiscardHandler), n)
	s.HTTPClient = &http.Client{Transport: transport}
	return NewClient(s)
}

const manifestJSON = `{
  "source": "/nix/store/bbb-source",
  "outputs": {
    ".#packages.x86_64-linux.default": [
      "/nix/store/ccc-app"
    ]
  },
  "flakegap": "/nix/store/ddd-flakegap",
  "publicKey": "test-1:abc",
  "paths": [
    "/nix/store/aaa-lib",
    "/nix/store/bbb-source",
    "/nix/store/ccc-app"
  ]
}`

var testManifest = Manifest{
	Source:    "/nix/store/bbb-source",
	Outputs:   map[string][]string{".#packages.x86_64-linux.default": {"/nix/store/ccc-app"}},
	Flakegap:  "/nix/store/ddd-flakegap",
	PublicKey: "test-1:abc",
	Paths:     []string{"/nix/store/aaa-lib", "/nix/store/bbb-source", "/nix/store/ccc-app"},
}

func TestPut(t *testing.T) {
	tests := []struct {
		name     string
		netrc    string
		status   int
		expected []request
	}{
		{
			name:   "the manifest is uploaded as JSON with the netrc credentials for the host",
			netrc:  "machine nexus.example.com login alice password secret",
			status: http.StatusCreated,
			expected: []request{{
				Method:        http.MethodPut,
				URL:           "https://nexus.example.com:8443/repository/raw/project.json",
				Authorization: "Basic YWxpY2U6c2VjcmV0",
				ContentType:   "application/json",
				Body:          manifestJSON,
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{status: tt.status}
			c := createTestClient(t, transport, tt.netrc)
			if err := c.Put(t.Context(), "https://nexus.example.com:8443/repository/raw/project.json", testManifest); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, transport.requests); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestPutErrors(t *testing.T) {
	t.Run("an upload that is not accepted is an error", func(t *testing.T) {
		c := createTestClient(t, &fakeTransport{status: http.StatusBadRequest}, "")
		if err := c.Put(t.Context(), "https://nexus.example.com/project.json", testManifest); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestGet(t *testing.T) {
	transport := &fakeTransport{status: http.StatusOK, body: manifestJSON}
	c := createTestClient(t, transport, "machine nexus.example.com login alice password secret")

	got, err := c.Get(t.Context(), "https://nexus.example.com/repository/raw/project.json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if diff := cmp.Diff(testManifest, got); diff != "" {
		t.Error(diff)
	}
	expectedRequests := []request{{
		Method:        http.MethodGet,
		URL:           "https://nexus.example.com/repository/raw/project.json",
		Authorization: "Basic YWxpY2U6c2VjcmV0",
	}}
	if diff := cmp.Diff(expectedRequests, transport.requests); diff != "" {
		t.Error(diff)
	}
}

func TestGetErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "a missing manifest is an error", status: http.StatusNotFound},
		{name: "a manifest that is not JSON is an error", status: http.StatusOK, body: "<html>"},
		{name: "a manifest without a source is an error", status: http.StatusOK, body: `{"outputs": {}}`},
		{name: "a manifest larger than the limit is an error", status: http.StatusOK, body: `{"source": "` + string(bytes.Repeat([]byte("a"), maxManifestBytes)) + `"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := createTestClient(t, &fakeTransport{status: tt.status, body: tt.body}, "")
			if _, err := c.Get(t.Context(), "https://nexus.example.com/project.json"); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestCheckAccess(t *testing.T) {
	dir := t.TempDir()

	err := NewClient(filestore.New()).CheckAccess(t.Context(), "file://"+filepath.Join(dir, "raw", "project.json"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	contents, err := os.ReadFile(filepath.Join(dir, "raw", writeCheckName))
	if err != nil {
		t.Fatalf("failed to read the file written by the check: %v", err)
	}
	if diff := cmp.Diff(writeCheckContents, string(contents)); diff != "" {
		t.Error(diff)
	}
}

func TestCheckAccessErrors(t *testing.T) {
	t.Run("a directory that cannot be written is an error", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "read-only")
		if err := os.Mkdir(dir, 0555); err != nil {
			t.Fatalf("failed to create directory: %v", err)
		}
		if err := NewClient(filestore.New()).CheckAccess(t.Context(), "file://"+filepath.Join(dir, "project.json")); err == nil {
			t.Error("expected an error")
		}
	})
}
