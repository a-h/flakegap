package s3store

import (
	"fmt"
	"net/url"
	"strings"
)

// Location is an object in an S3 bucket, and the settings used to connect to the bucket.
type Location struct {
	// Bucket is the name of the bucket.
	Bucket string
	// Key is the key of the object in the bucket, or empty for a URL of the bucket, such as a Nix store URL.
	Key string
	// Region is the region of the bucket.
	Region string
	// Endpoint is the URL of an S3-compatible service, or empty for AWS S3.
	Endpoint string
	// Profile is the name of the AWS configuration profile to read credentials from, or empty for the default.
	Profile string
	// UsePathStyle is true when the bucket name is in the URL path instead of the host name.
	UsePathStyle bool
}

// ParseLocation parses an s3://<bucket>/<key> or s3://<bucket> URL. The URL parameters region, endpoint, profile, scheme, and
// addressing-style have the same meaning and defaults as in Nix's S3 binary cache store, so a manifest URL can use
// the same parameters as the target store URL. Other parameters, such as compression, are ignored.
func ParseLocation(rawURL string) (l Location, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return l, fmt.Errorf("invalid S3 URL %q: %w", rawURL, err)
	}
	if u.Scheme != "s3" {
		return l, fmt.Errorf("invalid S3 URL %q: expected the s3 scheme", rawURL)
	}
	if u.Host == "" {
		return l, fmt.Errorf("invalid S3 URL %q: missing bucket", rawURL)
	}
	key := strings.TrimPrefix(u.Path, "/")

	q := u.Query()
	region := q.Get("region")
	if region == "" {
		region = "us-east-1"
	}
	scheme := q.Get("scheme")
	if scheme == "" {
		scheme = "https"
	}
	if scheme != "http" && scheme != "https" {
		return l, fmt.Errorf("invalid S3 URL %q: scheme must be http or https, got %q", rawURL, scheme)
	}
	endpoint := q.Get("endpoint")
	if endpoint != "" && !strings.Contains(endpoint, "://") {
		endpoint = scheme + "://" + endpoint
	}
	var usePathStyle bool
	switch q.Get("addressing-style") {
	case "", "auto":
		// Path-style addressing is used for custom endpoints, and for bucket names that contain dots, which do not
		// match the wildcard TLS certificate of a virtual-hosted-style host name.
		usePathStyle = endpoint != "" || strings.Contains(u.Host, ".")
	case "path":
		usePathStyle = true
	case "virtual":
		usePathStyle = false
	default:
		return l, fmt.Errorf("invalid S3 URL %q: addressing-style must be auto, path, or virtual, got %q", rawURL, q.Get("addressing-style"))
	}
	return Location{
		Bucket:       u.Host,
		Key:          key,
		Region:       region,
		Endpoint:     endpoint,
		Profile:      q.Get("profile"),
		UsePathStyle: usePathStyle,
	}, nil
}
