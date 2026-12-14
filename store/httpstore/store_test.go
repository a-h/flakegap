package httpstore

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/a-h/flakegap/netrc"
	"github.com/google/go-cmp/cmp"
)

type httpRequest struct {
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
	requests []httpRequest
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
	f.requests = append(f.requests, httpRequest{
		Method:        req.Method,
		URL:           req.URL.String(),
		Authorization: req.Header.Get("Authorization"),
		ContentType:   req.Header.Get("Content-Type"),
		Body:          string(body),
	})
	return &http.Response{StatusCode: f.status, ContentLength: int64(len(f.body)), Body: io.NopCloser(strings.NewReader(f.body))}, nil
}

func createTestStore(t *testing.T, transport *fakeTransport, netrcContents string) *Store {
	t.Helper()
	n, err := netrc.Parse(strings.NewReader(netrcContents))
	if err != nil {
		t.Fatalf("failed to parse netrc: %v", err)
	}
	s := New(slog.New(slog.DiscardHandler), n)
	s.HTTPClient = &http.Client{Transport: transport}
	return s
}

func TestPut(t *testing.T) {
	tests := []struct {
		name     string
		netrc    string
		status   int
		expected []httpRequest
	}{
		{
			name:   "files are uploaded with the netrc credentials for the host",
			netrc:  "machine nexus.example.com login alice password secret",
			status: http.StatusCreated,
			expected: []httpRequest{{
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
			expected: []httpRequest{{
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
			c := createTestStore(t, transport, tt.netrc)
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
		c := createTestStore(t, &fakeTransport{status: http.StatusBadRequest}, "")
		if err := c.Put(t.Context(), "https://nexus.example.com/file", "application/octet-stream", strings.NewReader("")); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestGet(t *testing.T) {
	transport := &fakeTransport{status: http.StatusOK, body: "contents"}
	c := createTestStore(t, transport, "machine nexus.example.com login alice password secret")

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
	expectedRequests := []httpRequest{{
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
		c := createTestStore(t, &fakeTransport{status: http.StatusNotFound}, "")
		if _, err := c.Get(t.Context(), "https://nexus.example.com/file"); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestGetSize(t *testing.T) {
	transport := &fakeTransport{status: http.StatusOK, body: "contents"}
	s := createTestStore(t, transport, "machine nexus.example.com login alice password secret")

	size, err := s.GetSize(t.Context(), "https://nexus.example.com/repository/nix/nar/abc.nar.xz")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if diff := cmp.Diff(int64(8), size); diff != "" {
		t.Error(diff)
	}
	expectedRequests := []httpRequest{{
		Method:        http.MethodHead,
		URL:           "https://nexus.example.com/repository/nix/nar/abc.nar.xz",
		Authorization: "Basic YWxpY2U6c2VjcmV0",
	}}
	if diff := cmp.Diff(expectedRequests, transport.requests); diff != "" {
		t.Error(diff)
	}
}

func TestGetSizeErrors(t *testing.T) {
	t.Run("a missing file is fs.ErrNotExist", func(t *testing.T) {
		s := createTestStore(t, &fakeTransport{status: http.StatusNotFound}, "")
		if _, err := s.GetSize(t.Context(), "https://nexus.example.com/file"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})
	t.Run("an unexpected status is an error", func(t *testing.T) {
		s := createTestStore(t, &fakeTransport{status: http.StatusForbidden}, "")
		_, err := s.GetSize(t.Context(), "https://nexus.example.com/file")
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected an error other than fs.ErrNotExist, got %v", err)
		}
	})
}
