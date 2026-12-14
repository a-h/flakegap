package s3store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// Store uploads and downloads objects in an AWS S3 bucket, or in a bucket of an S3-compatible service. Requests
// authenticate with the AWS SDK's default credential chain, which Nix also uses for its S3 binary cache store.
type Store struct {
	log *slog.Logger
	// Client makes the requests.
	Client *s3.Client
}

// New creates a Store that connects with the region, endpoint, profile, scheme, and addressing-style parameters of
// the s3:// URL u. The methods of the Store use the bucket and key of each URL that they are passed, and ignore its
// parameters.
//
// Checksums are only sent and checked when an operation requires them, because some S3-compatible services do not
// support the checksums that the AWS SDK adds by default.
func New(ctx context.Context, log *slog.Logger, u string) (s *Store, err error) {
	l, err := ParseLocation(u)
	if err != nil {
		return nil, err
	}
	log.Debug("Connecting to S3", slog.String("region", l.Region), slog.String("endpoint", l.Endpoint), slog.String("profile", l.Profile))
	opts := []func(*config.LoadOptions) error{
		config.WithRegion(l.Region),
		config.WithHTTPClient(awshttp.NewBuildableClient().WithTimeout(10 * time.Minute)),
	}
	if l.Profile != "" {
		opts = append(opts, config.WithSharedConfigProfile(l.Profile))
	}
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS configuration: %w", err)
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if l.Endpoint != "" {
			o.BaseEndpoint = aws.String(l.Endpoint)
		}
		o.UsePathStyle = l.UsePathStyle
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	})
	return &Store{
		log:    log,
		Client: client,
	}, nil
}

// Put uploads body to the object at the s3:// URL u. The body is seekable, because the request signature includes
// a hash of the body.
func (s *Store) Put(ctx context.Context, u, contentType string, body io.ReadSeeker) (err error) {
	l, err := s.parseObjectLocation(u)
	if err != nil {
		return err
	}
	_, err = s.Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(l.Bucket),
		Key:         aws.String(l.Key),
		ContentType: aws.String(contentType),
		Body:        body,
	})
	if err != nil {
		return fmt.Errorf("failed to upload to %q: %w", u, err)
	}
	return nil
}

// Get downloads the object at the s3:// URL u. The caller closes body.
func (s *Store) Get(ctx context.Context, u string) (body io.ReadCloser, err error) {
	l, err := s.parseObjectLocation(u)
	if err != nil {
		return nil, err
	}
	output, err := s.Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(l.Bucket),
		Key:    aws.String(l.Key),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to download %q: %w", u, s.convertNotFound(err))
	}
	return output.Body, nil
}

// GetSize returns the size of the object at the s3:// URL u, from an S3 HeadObject request.
func (s *Store) GetSize(ctx context.Context, u string) (size int64, err error) {
	l, err := s.parseObjectLocation(u)
	if err != nil {
		return 0, err
	}
	output, err := s.Client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(l.Bucket),
		Key:    aws.String(l.Key),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to get the size of %q: %w", u, s.convertNotFound(err))
	}
	return aws.ToInt64(output.ContentLength), nil
}

// parseObjectLocation parses u, which must have an object key.
func (s *Store) parseObjectLocation(u string) (l Location, err error) {
	l, err = ParseLocation(u)
	if err != nil {
		return l, err
	}
	if l.Key == "" {
		return l, fmt.Errorf("invalid S3 URL %q: missing object key", u)
	}
	return l, nil
}

// convertNotFound returns an error that wraps fs.ErrNotExist for the error codes that S3 returns for a missing
// object: NoSuchKey for GetObject, and NotFound for HeadObject, which has no response body to hold an error code.
func (s *Store) convertNotFound(err error) error {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && (apiErr.ErrorCode() == "NoSuchKey" || apiErr.ErrorCode() == "NotFound") {
		return errors.Join(fs.ErrNotExist, err)
	}
	return err
}
