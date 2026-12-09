// Package storage puts objects in an S3-compatible store (SeaweedFS).
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// ObjectStore is what the indexer needs from storage.
type ObjectStore interface {
	Put(ctx context.Context, key, contentType string, body []byte) error
}

// ErrNotFound is returned by Get for missing objects.
var ErrNotFound = errors.New("object not found")

// Object is an object being read; the caller must close Body.
type Object struct {
	Body        io.ReadCloser
	Size        int64
	ContentType string
}

// OriginalKey is where an original image is stored.
func OriginalKey(hash, ext string) string {
	return fmt.Sprintf("originals/%s/%s.%s", hash[:2], hash, ext)
}

// ThumbnailKey is where an image's JPEG thumbnail is stored.
func ThumbnailKey(hash string) string {
	return fmt.Sprintf("thumbnails/%s/%s.jpg", hash[:2], hash)
}

// S3Config locates the bucket. Empty credentials mean anonymous access.
type S3Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	// MaxAttempts per request, including the first; 0 keeps the SDK default.
	MaxAttempts int
}

// S3 stores objects in one bucket.
type S3 struct {
	client *s3.Client
	bucket string
}

// NewS3 creates the client and the bucket if it doesn't exist yet.
func NewS3(ctx context.Context, cfg S3Config) (*S3, error) {
	s := &S3{client: newClient(cfg), bucket: cfg.Bucket}
	if err := s.ensureBucket(ctx); err != nil {
		return nil, fmt.Errorf("bucket %s at %s: %w", cfg.Bucket, cfg.Endpoint, err)
	}
	return s, nil
}

// Ping checks that the endpoint is reachable and accepts the credentials,
// without creating anything, and reports whether the bucket exists.
func Ping(ctx context.Context, cfg S3Config) (bucketExists bool, err error) {
	_, err = newClient(cfg).HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &cfg.Bucket})
	var notFound *types.NotFound
	if errors.As(err, &notFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("bucket %s at %s: %w", cfg.Bucket, cfg.Endpoint, err)
	}
	return true, nil
}

func newClient(cfg S3Config) *s3.Client {
	opts := s3.Options{
		Region:       cfg.Region,
		BaseEndpoint: aws.String(cfg.Endpoint),
		UsePathStyle: true,
		// SeaweedFS doesn't need the default CRC checksums; only send them
		// when an operation requires it.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
		RetryMaxAttempts:           cfg.MaxAttempts,
	}
	if cfg.AccessKey != "" {
		opts.Credentials = credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, "")
	} else {
		opts.Credentials = aws.AnonymousCredentials{}
	}
	return s3.New(opts)
}

func (s *S3) ensureBucket(ctx context.Context) error {
	if _, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &s.bucket}); err == nil {
		return nil
	}
	_, err := s.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &s.bucket})
	var owned *types.BucketAlreadyOwnedByYou
	var exists *types.BucketAlreadyExists
	if errors.As(err, &owned) || errors.As(err, &exists) {
		return nil
	}
	return err
}

// Put uploads body under key, overwriting any existing object.
func (s *S3) Put(ctx context.Context, key, contentType string, body []byte) error {
	return s.PutStream(ctx, key, contentType, bytes.NewReader(body), int64(len(body)))
}

// PutStream uploads size bytes read from body under key, overwriting any
// existing object, without holding the whole object in memory. body must be
// seekable so the request can be retried.
func (s *S3) PutStream(ctx context.Context, key, contentType string, body io.ReadSeeker, size int64) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        &s.bucket,
		Key:           &key,
		Body:          body,
		ContentLength: aws.Int64(size),
		ContentType:   &contentType,
	})
	if err != nil {
		return fmt.Errorf("uploading %s: %w", key, err)
	}
	return nil
}

// Get opens an object for reading.
func (s *S3) Get(ctx context.Context, key string) (*Object, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	var missing *types.NoSuchKey
	if errors.As(err, &missing) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", key, err)
	}
	return &Object{Body: out.Body, Size: aws.ToInt64(out.ContentLength), ContentType: aws.ToString(out.ContentType)}, nil
}

// maxDeleteKeys is how many keys one DeleteObjects request may carry.
const maxDeleteKeys = 1000

// DeleteMany removes objects, up to 1000 per request. Missing objects are
// not an error. It returns the keys that couldn't be deleted, with the
// first error.
func (s *S3) DeleteMany(ctx context.Context, keys []string) (failed []string, err error) {
	for len(keys) > 0 {
		n := min(len(keys), maxDeleteKeys)
		batch := keys[:n]
		keys = keys[n:]
		ids := make([]types.ObjectIdentifier, len(batch))
		for i := range batch {
			ids[i] = types.ObjectIdentifier{Key: &batch[i]}
		}
		out, e := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: &s.bucket,
			Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)},
		})
		if e != nil {
			failed = append(failed, batch...)
			if err == nil {
				err = fmt.Errorf("deleting %d objects: %w", len(batch), e)
			}
			continue
		}
		for _, oe := range out.Errors {
			if aws.ToString(oe.Code) == "NoSuchKey" {
				continue
			}
			failed = append(failed, aws.ToString(oe.Key))
			if err == nil {
				err = fmt.Errorf("deleting %s: %s", aws.ToString(oe.Key), aws.ToString(oe.Message))
			}
		}
	}
	return failed, err
}
