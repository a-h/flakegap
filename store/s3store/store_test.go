package s3store

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/go-cmp/cmp"
)

type request struct {
	Method      string
	URL         string
	IsSigned    bool
	ContentType string
	Body        string
}

type fakeHTTPClient struct {
	m        sync.Mutex
	status   int
	body     string
	requests []request
}

func (f *fakeHTTPClient) Do(req *http.Request) (*http.Response, error) {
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
		Method:      req.Method,
		URL:         req.URL.String(),
		IsSigned:    strings.HasPrefix(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=test-access-key/"),
		ContentType: req.Header.Get("Content-Type"),
		Body:        string(body),
	})
	header := http.Header{}
	header.Set("Content-Length", strconv.Itoa(len(f.body)))
	return &http.Response{StatusCode: f.status, Header: header, ContentLength: int64(len(f.body)), Body: io.NopCloser(strings.NewReader(f.body)), Request: req}, nil
}

// setTestCredentials sets the AWS SDK's environment variables, so that the default credential chain finds static
// test credentials instead of the credentials of the machine that runs the tests.
func setTestCredentials(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret-key")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_ENDPOINT_URL", "")
	t.Setenv("AWS_ENDPOINT_URL_S3", "")
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

// createTestStore creates a Store that connects with the parameters of u, and sends its requests to httpClient.
func createTestStore(t *testing.T, u string, httpClient *fakeHTTPClient) *Store {
	t.Helper()
	s, err := New(t.Context(), slog.New(slog.DiscardHandler), u)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	s.Client = s3.New(s.Client.Options(), func(o *s3.Options) { o.HTTPClient = httpClient })
	return s
}

func TestPut(t *testing.T) {
	tests := []struct {
		name     string
		u        string
		expected []request
	}{
		{
			name: "objects in AWS S3 are uploaded to the regional virtual-hosted-style URL",
			u:    "s3://cache/flakegap/project.json?region=eu-west-2",
			expected: []request{{
				Method:      http.MethodPut,
				URL:         "https://cache.s3.eu-west-2.amazonaws.com/flakegap/project.json?x-id=PutObject",
				IsSigned:    true,
				ContentType: "application/json",
				Body:        "{}",
			}},
		},
		{
			name: "objects in an S3-compatible service are uploaded to the path-style URL",
			u:    "s3://cache/flakegap/project.json?endpoint=127.0.0.1:9000&scheme=http",
			expected: []request{{
				Method:      http.MethodPut,
				URL:         "http://127.0.0.1:9000/cache/flakegap/project.json?x-id=PutObject",
				IsSigned:    true,
				ContentType: "application/json",
				Body:        "{}",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTestCredentials(t)
			httpClient := &fakeHTTPClient{status: http.StatusOK}
			c := createTestStore(t, tt.u, httpClient)
			if err := c.Put(t.Context(), tt.u, "application/json", strings.NewReader("{}")); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, httpClient.requests); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestPutErrors(t *testing.T) {
	t.Run("a URL without an object key is an error", func(t *testing.T) {
		setTestCredentials(t)
		c := createTestStore(t, "s3://cache", &fakeHTTPClient{status: http.StatusOK})
		if err := c.Put(t.Context(), "s3://cache", "application/json", strings.NewReader("{}")); err == nil {
			t.Error("expected an error")
		}
	})
	t.Run("an upload that is not accepted is an error", func(t *testing.T) {
		setTestCredentials(t)
		c := createTestStore(t, "s3://cache", &fakeHTTPClient{status: http.StatusForbidden, body: "<Error><Code>AccessDenied</Code></Error>"})
		if err := c.Put(t.Context(), "s3://cache/project.json", "application/json", strings.NewReader("{}")); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestGet(t *testing.T) {
	setTestCredentials(t)
	httpClient := &fakeHTTPClient{status: http.StatusOK, body: "contents"}
	c := createTestStore(t, "s3://cache?endpoint=127.0.0.1:9000&scheme=http", httpClient)

	body, err := c.Get(t.Context(), "s3://cache/flakegap/project.json")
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
		Method:   http.MethodGet,
		URL:      "http://127.0.0.1:9000/cache/flakegap/project.json?x-id=GetObject",
		IsSigned: true,
	}}
	if diff := cmp.Diff(expectedRequests, httpClient.requests); diff != "" {
		t.Error(diff)
	}
}

func TestGetSize(t *testing.T) {
	setTestCredentials(t)
	httpClient := &fakeHTTPClient{status: http.StatusOK, body: "contents"}
	s := createTestStore(t, "s3://cache?endpoint=127.0.0.1:9000&scheme=http", httpClient)

	size, err := s.GetSize(t.Context(), "s3://cache/nar/abc.nar.xz")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if diff := cmp.Diff(int64(8), size); diff != "" {
		t.Error(diff)
	}
	expectedRequests := []request{{
		Method:   http.MethodHead,
		URL:      "http://127.0.0.1:9000/cache/nar/abc.nar.xz",
		IsSigned: true,
	}}
	if diff := cmp.Diff(expectedRequests, httpClient.requests); diff != "" {
		t.Error(diff)
	}
}

func TestNotFound(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "a missing object in a GetObject response is fs.ErrNotExist", body: "<Error><Code>NoSuchKey</Code></Error>"},
		{name: "a missing object in a HeadObject response, which has no body, is fs.ErrNotExist"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTestCredentials(t)
			s := createTestStore(t, "s3://cache", &fakeHTTPClient{status: http.StatusNotFound, body: tt.body})
			if tt.body != "" {
				if _, err := s.Get(t.Context(), "s3://cache/project.json"); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("expected fs.ErrNotExist, got %v", err)
				}
				return
			}
			if _, err := s.GetSize(t.Context(), "s3://cache/project.json"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("expected fs.ErrNotExist, got %v", err)
			}
		})
	}
}
