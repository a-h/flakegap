package s3store

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParseLocation(t *testing.T) {
	tests := []struct {
		name     string
		rawURL   string
		expected Location
	}{
		{
			name:     "an AWS S3 URL uses us-east-1 and virtual-hosted-style addressing by default",
			rawURL:   "s3://cache/flakegap/project.json",
			expected: Location{Bucket: "cache", Key: "flakegap/project.json", Region: "us-east-1"},
		},
		{
			name:     "the region and profile are read from the URL parameters",
			rawURL:   "s3://cache/project.json?region=eu-west-2&profile=upload",
			expected: Location{Bucket: "cache", Key: "project.json", Region: "eu-west-2", Profile: "upload"},
		},
		{
			name:     "an endpoint without a scheme uses https and path-style addressing",
			rawURL:   "s3://cache/project.json?endpoint=s3.example.com",
			expected: Location{Bucket: "cache", Key: "project.json", Region: "us-east-1", Endpoint: "https://s3.example.com", UsePathStyle: true},
		},
		{
			name:     "the scheme parameter sets the scheme of the endpoint",
			rawURL:   "s3://cache/project.json?endpoint=127.0.0.1:9000&scheme=http",
			expected: Location{Bucket: "cache", Key: "project.json", Region: "us-east-1", Endpoint: "http://127.0.0.1:9000", UsePathStyle: true},
		},
		{
			name:     "an endpoint with a scheme is used as it is",
			rawURL:   "s3://cache/project.json?endpoint=http://127.0.0.1:9000",
			expected: Location{Bucket: "cache", Key: "project.json", Region: "us-east-1", Endpoint: "http://127.0.0.1:9000", UsePathStyle: true},
		},
		{
			name:     "virtual-hosted-style addressing can be used with an endpoint",
			rawURL:   "s3://cache/project.json?endpoint=s3.example.com&addressing-style=virtual",
			expected: Location{Bucket: "cache", Key: "project.json", Region: "us-east-1", Endpoint: "https://s3.example.com"},
		},
		{
			name:     "path-style addressing can be used with AWS S3",
			rawURL:   "s3://cache/project.json?addressing-style=path",
			expected: Location{Bucket: "cache", Key: "project.json", Region: "us-east-1", UsePathStyle: true},
		},
		{
			name:     "a bucket name that contains dots uses path-style addressing",
			rawURL:   "s3://cache.example.com/project.json",
			expected: Location{Bucket: "cache.example.com", Key: "project.json", Region: "us-east-1", UsePathStyle: true},
		},
		{
			name:     "a bucket URL without a key can be parsed, for a Nix store URL",
			rawURL:   "s3://cache?region=eu-west-2",
			expected: Location{Bucket: "cache", Region: "eu-west-2"},
		},
		{
			name:     "Nix store parameters are ignored",
			rawURL:   "s3://cache/project.json?compression=xz&parallel-compression=true&secret-key=/keys/signing.key",
			expected: Location{Bucket: "cache", Key: "project.json", Region: "us-east-1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseLocation(tt.rawURL)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestParseLocationErrors(t *testing.T) {
	tests := []struct {
		name   string
		rawURL string
	}{
		{name: "a URL with another scheme is an error", rawURL: "https://cache/project.json"},
		{name: "a URL without a bucket is an error", rawURL: "s3:///project.json"},
		{name: "a scheme other than http or https is an error", rawURL: "s3://cache/project.json?scheme=ftp"},
		{name: "an unknown addressing style is an error", rawURL: "s3://cache/project.json?addressing-style=other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ParseLocation(tt.rawURL); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
