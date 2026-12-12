package netrc

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestFindCredentials(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		host          string
		expected      Credentials
		expectedFound bool
	}{
		{
			name:          "credentials for a machine on one line are found",
			input:         "machine nexus.example.com login alice password secret\n",
			host:          "nexus.example.com",
			expected:      Credentials{Login: "alice", Password: "secret"},
			expectedFound: true,
		},
		{
			name:          "credentials for a machine across several lines are found",
			input:         "machine nexus.example.com\n  login alice\n  password secret\n",
			host:          "nexus.example.com",
			expected:      Credentials{Login: "alice", Password: "secret"},
			expectedFound: true,
		},
		{
			name: "credentials of a later machine are found",
			input: `machine cache.example.com login bob password one
machine nexus.example.com login alice password two account ignored
`,
			host:          "nexus.example.com",
			expected:      Credentials{Login: "alice", Password: "two"},
			expectedFound: true,
		},
		{
			name:          "the first entry for a machine is used",
			input:         "machine nexus.example.com login alice password one\nmachine nexus.example.com login bob password two\n",
			host:          "nexus.example.com",
			expected:      Credentials{Login: "alice", Password: "one"},
			expectedFound: true,
		},
		{
			name:          "the default entry is used for other hosts",
			input:         "machine cache.example.com login bob password one\ndefault login alice password two\n",
			host:          "nexus.example.com",
			expected:      Credentials{Login: "alice", Password: "two"},
			expectedFound: true,
		},
		{
			name:          "macro definitions are skipped",
			input:         "macdef init\ncd /\nls\n\nmachine nexus.example.com login alice password secret\n",
			host:          "nexus.example.com",
			expected:      Credentials{Login: "alice", Password: "secret"},
			expectedFound: true,
		},
		{
			name:          "hosts without an entry have no credentials",
			input:         "machine cache.example.com login bob password one\n",
			host:          "nexus.example.com",
			expectedFound: false,
		},
		{
			name:          "an empty file has no credentials",
			input:         "",
			host:          "nexus.example.com",
			expectedFound: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := Parse(strings.NewReader(tt.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got, found := n.FindCredentials(tt.host)
			if found != tt.expectedFound {
				t.Errorf("got found %v, expected %v", found, tt.expectedFound)
			}
			if diff := cmp.Diff(tt.expected, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestParseFile(t *testing.T) {
	t.Run("a missing file has no credentials", func(t *testing.T) {
		n, err := ParseFile(t.TempDir() + "/missing")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, found := n.FindCredentials("nexus.example.com"); found {
			t.Error("expected no credentials")
		}
	})
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "a machine without a host name is rejected", input: "machine"},
		{name: "a login without a value is rejected", input: "machine nexus.example.com login"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(tt.input)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
