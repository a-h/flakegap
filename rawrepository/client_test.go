package rawrepository

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/a-h/flakegap/netrc"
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
	c := NewClient(slog.New(slog.DiscardHandler), n)
	c.HTTPClient = &http.Client{Transport: transport}
	return c
}

func TestPut(t *testing.T) {
	tests := []struct {
		name     string
		netrc    string
		status   int
		expected []request
	}{
		{
			name:   "files are uploaded with the netrc credentials for the host",
			netrc:  "machine nexus.example.com login alice password secret",
			status: http.StatusCreated,
			expected: []request{{
				Method:        http.MethodPut,
				URL:           "https://nexus.example.com:8443/repository/raw/flakegap-x86_64-linux",
				Authorization: "Basic YWxpY2U6c2VjcmV0",
				ContentType:   "application/octet-stream",
				Body:          "binary",
			}},
		},
		{
			name:   "files are uploaded without credentials for hosts not in the netrc file",
			status: http.StatusOK,
			expected: []request{{
				Method:      http.MethodPut,
				URL:         "https://nexus.example.com:8443/repository/raw/flakegap-x86_64-linux",
				ContentType: "application/octet-stream",
				Body:        "binary",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{status: tt.status}
			c := createTestClient(t, transport, tt.netrc)
			err := c.Put(t.Context(), "https://nexus.example.com:8443/repository/raw/flakegap-x86_64-linux", "application/octet-stream", strings.NewReader("binary"))
			if err != nil {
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
		if err := c.Put(t.Context(), "https://nexus.example.com/file", "application/octet-stream", strings.NewReader("")); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestGet(t *testing.T) {
	transport := &fakeTransport{status: http.StatusOK, body: "contents"}
	c := createTestClient(t, transport, "machine nexus.example.com login alice password secret")

	body, err := c.Get(t.Context(), "https://nexus.example.com/repository/raw/file")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer body.Close()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	if diff := cmp.Diff("contents", string(got)); diff != "" {
		t.Error(diff)
	}
	expectedRequests := []request{{
		Method:        http.MethodGet,
		URL:           "https://nexus.example.com/repository/raw/file",
		Authorization: "Basic YWxpY2U6c2VjcmV0",
	}}
	if diff := cmp.Diff(expectedRequests, transport.requests); diff != "" {
		t.Error(diff)
	}
}

func TestGetErrors(t *testing.T) {
	t.Run("a missing file is an error", func(t *testing.T) {
		c := createTestClient(t, &fakeTransport{status: http.StatusNotFound}, "")
		if _, err := c.Get(t.Context(), "https://nexus.example.com/file"); err == nil {
			t.Error("expected an error")
		}
	})
}
