package aws

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	awsSdk "github.com/aws/aws-sdk-go-v2/aws"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	mdgconfig "github.com/mitdo-garden/mdg-tempo-svc/internal/config"
)

type MediaStorage struct {
	bucket string
	cli    *s3.Client
	pre    *s3.PresignClient
}

func NewMediaStorage(ctx context.Context, cfg *mdgconfig.Config) (*MediaStorage, error) {
	if strings.TrimSpace(cfg.MediaS3Bucket) == "" {
		return nil, nil
	}

	opts := []func(*awsConfig.LoadOptions) error{}
	if cfg.AWS.Region != "" {
		opts = append(opts, awsConfig.WithRegion(cfg.AWS.Region))
	}
	if cfg.AWS.Endpoint != "" {
		opts = append(opts, awsConfig.WithBaseEndpoint(cfg.AWS.Endpoint))
	}

	resolved, err := awsConfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("load aws config for s3: %w", err)
	}

	return &MediaStorage{
		bucket: cfg.MediaS3Bucket,
		cli:    s3.NewFromConfig(resolved),
		pre:    s3.NewPresignClient(s3.NewFromConfig(resolved)),
	}, nil
}

func (s *MediaStorage) Bucket() string {
	if s == nil {
		return ""
	}
	return s.bucket
}

func (s *MediaStorage) Enabled() bool {
	return s != nil && s.bucket != ""
}

func (s *MediaStorage) PutObject(ctx context.Context, objectKey, contentType string, body io.Reader, size int64) error {
	if !s.Enabled() {
		return fmt.Errorf("media storage is disabled")
	}
	if strings.TrimSpace(objectKey) == "" {
		return fmt.Errorf("object key is required")
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}
	_, err := s.cli.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        awsSdk.String(s.bucket),
		Key:           awsSdk.String(objectKey),
		Body:          body,
		ContentType:   awsSdk.String(contentType),
		ContentLength: awsSdk.Int64(size),
	})
	if err != nil {
		return fmt.Errorf("s3 put object: %w", err)
	}
	return nil
}

func (s *MediaStorage) GetObject(ctx context.Context, objectKey string) (*s3.GetObjectOutput, error) {
	if !s.Enabled() {
		return nil, fmt.Errorf("media storage is disabled")
	}
	out, err := s.cli.GetObject(ctx, &s3.GetObjectInput{
		Bucket: awsSdk.String(s.bucket),
		Key:    awsSdk.String(objectKey),
	})
	if err != nil {
		return nil, fmt.Errorf("s3 get object: %w", err)
	}
	return out, nil
}

func (s *MediaStorage) DeleteObject(ctx context.Context, objectKey string) error {
	if !s.Enabled() {
		return fmt.Errorf("media storage is disabled")
	}
	_, err := s.cli.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: awsSdk.String(s.bucket),
		Key:    awsSdk.String(objectKey),
	})
	if err != nil {
		return fmt.Errorf("s3 delete object: %w", err)
	}
	return nil
}

func (s *MediaStorage) PresignGetObject(ctx context.Context, objectKey string, expires time.Duration, contentType string, contentDisposition string) (string, error) {
	if !s.Enabled() {
		return "", fmt.Errorf("media storage is disabled")
	}
	if strings.TrimSpace(objectKey) == "" {
		return "", fmt.Errorf("object key is required")
	}
	if expires <= 0 {
		expires = 5 * time.Minute
	}
	input := &s3.GetObjectInput{
		Bucket: awsSdk.String(s.bucket),
		Key:    awsSdk.String(objectKey),
	}
	if strings.TrimSpace(contentType) != "" {
		input.ResponseContentType = awsSdk.String(strings.TrimSpace(contentType))
	}
	if strings.TrimSpace(contentDisposition) != "" {
		input.ResponseContentDisposition = awsSdk.String(strings.TrimSpace(contentDisposition))
	}
	out, err := s.pre.PresignGetObject(ctx, input, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("s3 presign get object: %w", err)
	}
	return out.URL, nil
}
