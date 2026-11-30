// Package storage signs direct uploads to the S3-compatible object store (Supabase Storage).
package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// ErrInvalidObjectKey is returned when a storage key is empty or attempts path traversal.
var ErrInvalidObjectKey = errors.New("invalid object key")

// uploadURLTTL is how long a signed upload URL stays valid.
const uploadURLTTL = 15 * time.Minute

// S3Config locates the bucket; the same AWS_S3_* variables the workout module reads.
type S3Config struct {
	Bucket    string
	Region    string
	AccessKey string
	SecretKey string
	Endpoint  string
}

// S3ConfigFromEnv reads AWS_S3_BUCKET, AWS_S3_ENDPOINT, AWS_REGION and the access keys.
func S3ConfigFromEnv() *S3Config {
	bucket := os.Getenv("AWS_S3_BUCKET")
	if bucket == "" {
		bucket = "gym-companion-assets"
	}
	endpoint := os.Getenv("AWS_S3_ENDPOINT")
	region := os.Getenv("AWS_REGION")
	if region == "" || strings.Contains(endpoint, "supabase.co") {
		region = "us-east-1"
	}
	return &S3Config{
		Bucket: bucket, Region: region, Endpoint: endpoint,
		AccessKey: os.Getenv("AWS_ACCESS_KEY_ID"), SecretKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
	}
}

// S3Presigner signs PUT uploads of single objects.
type S3Presigner struct {
	bucket     string
	publicBase string
	presign    *s3.PresignClient
}

func NewS3Presigner(cfg *S3Config) *S3Presigner {
	opts := s3.Options{
		Region:       cfg.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle: true,
	}
	if cfg.Endpoint != "" {
		opts.BaseEndpoint = aws.String(cfg.Endpoint)
	}
	return &S3Presigner{bucket: cfg.Bucket, publicBase: publicBase(cfg), presign: s3.NewPresignClient(s3.New(opts))}
}

// publicBase is where uploaded objects are readable: Supabase serves a public
// bucket at <endpoint without /s3>/object/public/<bucket>.
func publicBase(cfg *S3Config) string {
	if cfg.Endpoint == "" {
		return "https://cdn.fitai.com"
	}
	base := strings.TrimSuffix(strings.TrimSuffix(cfg.Endpoint, "/"), "/s3")
	return fmt.Sprintf("%s/object/public/%s", base, cfg.Bucket)
}

// PresignImageUpload returns a URL to PUT the object at key, and its public URL.
func (p *S3Presigner) PresignImageUpload(ctx context.Context, key, _ string) (uploadURL, publicURL string, err error) {
	key = strings.TrimPrefix(key, "/")
	req, err := p.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(p.bucket),
		Key:    aws.String(key),
		// Content type is not signed: browsers then need no matching header.
	}, s3.WithPresignExpires(uploadURLTTL))
	if err != nil {
		return "", "", fmt.Errorf("presign upload: %w", err)
	}
	return req.URL, p.publicBase + "/" + key, nil
}

// ScopedPresigner restricts all signed uploads to a single module prefix (e.g. "profile" or "social").
type ScopedPresigner struct {
	presigner *S3Presigner
	prefix    string
}

// WithPrefix returns a signer whose keys are always confined under prefix/.
func (p *S3Presigner) WithPrefix(prefix string) *ScopedPresigner {
	return &ScopedPresigner{
		presigner: p,
		prefix:    strings.Trim(strings.TrimSpace(prefix), "/"),
	}
}

// PresignImageUpload signs a PUT upload under the configured prefix and rejects invalid keys.
func (s *ScopedPresigner) PresignImageUpload(
	ctx context.Context,
	key, contentType string,
) (uploadURL, publicURL string, err error) {
	if s.prefix == "" {
		return "", "", fmt.Errorf("scoped prefix empty: %w", ErrInvalidObjectKey)
	}
	cleanKey, err := sanitizeRelativeKey(key)
	if err != nil {
		return "", "", err
	}
	return s.presigner.PresignImageUpload(ctx, s.prefix+"/"+cleanKey, contentType)
}

func sanitizeRelativeKey(raw string) (string, error) {
	trimmed := strings.Trim(strings.TrimSpace(raw), "/")
	if trimmed == "" || strings.Contains(trimmed, "\\") {
		return "", ErrInvalidObjectKey
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", ErrInvalidObjectKey
		}
	}
	return trimmed, nil
}
