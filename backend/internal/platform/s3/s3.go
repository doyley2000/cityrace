// Package s3 is the object storage client: presigned uploads and downloads,
// and the reads the server needs to verify an upload. It speaks the plain S3
// API, so MinIO (local), AWS S3 and Cloudflare R2 all work (ADR-0005).
package s3

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/doyley2000/cityrace/backend/internal/platform/config"
)

// ErrNotFound is returned when an object does not exist.
var ErrNotFound = errors.New("object not found")

// MaxGetExpiry is the longest a presigned GET may live (CLAUDE.md §9).
const MaxGetExpiry = 24 * time.Hour

// Client wraps one bucket.
type Client struct {
	s3      *awss3.Client
	presign *awss3.PresignClient
	bucket  string
}

// New returns a client for bucket using the endpoint and credentials in c.
func New(c config.S3Config, bucket string) *Client {
	cl := awss3.New(awss3.Options{
		Region:       c.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, ""),
		BaseEndpoint: nilIfEmpty(c.Endpoint),
		UsePathStyle: c.ForcePathStyle,
		// Only send checksums we ask for, so presigned URLs carry no extra
		// headers the uploader would have to reproduce.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	return &Client{s3: cl, presign: awss3.NewPresignClient(cl), bucket: bucket}
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// PutURL is a presigned PUT and the headers the uploader must send with it.
type PutURL struct {
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

// PresignPut signs a PUT that only succeeds with exactly this Content-Type and
// Content-Length and, when sha256Hex is set, a body with that SHA-256.
func (c *Client) PresignPut(ctx context.Context, key, contentType string, size int64, sha256Hex string, ttl time.Duration) (PutURL, error) {
	in := &awss3.PutObjectInput{
		Bucket: &c.bucket, Key: &key, ContentType: &contentType, ContentLength: &size,
	}
	if sha256Hex != "" {
		raw, err := hex.DecodeString(sha256Hex)
		if err != nil {
			return PutURL{}, fmt.Errorf("sha256: %w", err)
		}
		in.ChecksumSHA256 = aws.String(base64.StdEncoding.EncodeToString(raw))
	}
	req, err := c.presign.PresignPutObject(ctx, in, awss3.WithPresignExpires(ttl))
	if err != nil {
		return PutURL{}, fmt.Errorf("presign put: %w", err)
	}
	h := map[string]string{}
	for k, v := range req.SignedHeader {
		if strings.EqualFold(k, "Host") || len(v) == 0 {
			continue
		}
		h[http.CanonicalHeaderKey(k)] = v[0]
	}
	return PutURL{URL: req.URL, Headers: h, ExpiresAt: time.Now().Add(ttl).UTC()}, nil
}

// PresignGet signs a download URL; ttl is capped at MaxGetExpiry.
func (c *Client) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	req, err := c.presign.PresignGetObject(ctx, &awss3.GetObjectInput{Bucket: &c.bucket, Key: &key},
		awss3.WithPresignExpires(min(ttl, MaxGetExpiry)))
	if err != nil {
		return "", fmt.Errorf("presign get: %w", err)
	}
	return req.URL, nil
}

// Size returns an object's length.
func (c *Client) Size(ctx context.Context, key string) (int64, error) {
	out, err := c.s3.HeadObject(ctx, &awss3.HeadObjectInput{Bucket: &c.bucket, Key: &key})
	if err != nil {
		return 0, notFound(err, "head")
	}
	return aws.ToInt64(out.ContentLength), nil
}

// Open streams an object; the caller closes it.
func (c *Client) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := c.s3.GetObject(ctx, &awss3.GetObjectInput{Bucket: &c.bucket, Key: &key})
	if err != nil {
		return nil, notFound(err, "get")
	}
	return out.Body, nil
}

// Put writes an object (used by the seed loader for local placeholders).
func (c *Client) Put(ctx context.Context, key, contentType string, body []byte) error {
	_, err := c.s3.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: &c.bucket, Key: &key, ContentType: &contentType,
		Body: bytes.NewReader(body), ContentLength: aws.Int64(int64(len(body))),
	})
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

// Delete removes an object. Deleting one that is not there is not an error.
func (c *Client) Delete(ctx context.Context, key string) error {
	if _, err := c.s3.DeleteObject(ctx, &awss3.DeleteObjectInput{Bucket: &c.bucket, Key: &key}); err != nil {
		return fmt.Errorf("delete %s: %w", key, err)
	}
	return nil
}

func notFound(err error, op string) error {
	var ae smithy.APIError
	if errors.As(err, &ae) && (ae.ErrorCode() == "NotFound" || ae.ErrorCode() == "NoSuchKey") {
		return ErrNotFound
	}
	return fmt.Errorf("%s object: %w", op, err)
}

// EnsureBucket creates the bucket if it does not exist (tests and local setup).
func (c *Client) EnsureBucket(ctx context.Context) error {
	if _, err := c.s3.HeadBucket(ctx, &awss3.HeadBucketInput{Bucket: &c.bucket}); err == nil {
		return nil
	}
	if _, err := c.s3.CreateBucket(ctx, &awss3.CreateBucketInput{Bucket: &c.bucket}); err != nil {
		return fmt.Errorf("create bucket %s: %w", c.bucket, err)
	}
	return nil
}
