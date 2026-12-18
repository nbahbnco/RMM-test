package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Store wraps SeaweedFS S3 operations for binary installers and large failure logs.
type Store struct {
	s3      *s3.Client
	presign *s3.PresignClient
	bucket  string
}

type UploadStats struct {
	S3Key     string
	SHA256    string
	SizeBytes int64
}

func NewS3(ctx context.Context, endpoint, accessKey, secretKey, bucket string) (*Store, error) {
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion("us-east-1"),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("load S3 config: %w", err)
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})

	st := &Store{
		s3:      client,
		presign: s3.NewPresignClient(client),
		bucket:  bucket,
	}
	if err := st.ensureBucket(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Store) ensureBucket(ctx context.Context) error {
	_, err := s.s3.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	if err == nil {
		return nil
	}
	_, createErr := s.s3.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(s.bucket)})
	if createErr != nil {
		var bae *types.BucketAlreadyExists
		var bao *types.BucketAlreadyOwnedByYou
		if errors.As(createErr, &bae) || errors.As(createErr, &bao) {
			return nil
		}
		return fmt.Errorf("create S3 bucket %q at SeaweedFS: %w", s.bucket, createErr)
	}
	return nil
}

// UploadArtifact streams r to a temporary file while computing SHA-256 + byte length, then uploads to SeaweedFS.
// Using a seekable temp file guarantees accurate Content-Length for S3 PutObject without buffering large MSIs in RAM.
func (s *Store) UploadArtifact(ctx context.Context, objectKey, contentType string, r io.Reader) (*UploadStats, error) {
	tmp, err := os.CreateTemp("", "rmm-upload-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		return nil, fmt.Errorf("spool upload: %w", err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	_, err = s.s3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(objectKey),
		Body:          tmp,
		ContentLength: aws.Int64(n),
		ContentType:   aws.String(contentType),
	})
	if err != nil {
		return nil, fmt.Errorf("seaweedfs put %q: %w", objectKey, err)
	}

	return &UploadStats{
		S3Key:     objectKey,
		SHA256:    hex.EncodeToString(h.Sum(nil)),
		SizeBytes: n,
	}, nil
}

// PresignGet generates a short-lived presigned GET URL so agents pull directly from SeaweedFS with HTTP Range support.
func (s *Store) PresignGet(ctx context.Context, objectKey string, ttl time.Duration) (string, error) {
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(objectKey),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("presign GET %q: %w", objectKey, err)
	}
	return req.URL, nil
}

// PresignPut generates a short-lived presigned PUT URL so agents can upload verbose failure logs directly to SeaweedFS.
func (s *Store) PresignPut(ctx context.Context, objectKey string, ttl time.Duration) (string, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(objectKey),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("presign PUT %q: %w", objectKey, err)
	}
	return req.URL, nil
}

// GetObjectBytes reads up to maxBytes of an object (used by technicians viewing uploaded MSI failure logs).
func (s *Store) GetObjectBytes(ctx context.Context, objectKey string, maxBytes int64) ([]byte, error) {
	out, err := s.s3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(objectKey),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = out.Body.Close() }()
	var buf bytes.Buffer
	_, err = io.CopyN(&buf, out.Body, maxBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf.Bytes(), nil
}
