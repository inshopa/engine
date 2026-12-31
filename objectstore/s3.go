// Package objectstore implements verified private S3 storage for both hosts. It never grants public object access.
package objectstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const MaxObjectBytes int64 = 10000000
const operationTimeout = 15 * time.Second

var ErrIntegrity = errors.New("stored image integrity check failed")

type S3 struct {
	client    *s3.Client
	region    string
	transport *http.Transport
}

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// ValidS3Bucket accepts conventional DNS-compatible bucket names. It is shared
// with the adapter so persisted historical locations receive the same checks.
func ValidS3Bucket(name string) bool {
	return bucketName.MatchString(name) && !strings.Contains(name, "..") && !strings.Contains(name, ".-") && !strings.Contains(name, "-.") && net.ParseIP(name) == nil
}

type Config struct {
	S3Region, S3Endpoint, S3AccessKey, S3SecretKey, S3CAFile string
	S3PathStyle                                              bool
}

// NewS3 uses the SDK's supported BaseEndpoint configuration, SigV4 signing,
// checksum defaults and standard retry policy. No default credentials or AWS
// endpoint discovery is used. A private CA augments system trust, never skips it.
func NewS3(c Config) (*S3, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if c.S3CAFile != "" {
		pem, err := os.ReadFile(c.S3CAFile)
		if err != nil {
			return nil, errors.New("cannot read S3_CA_FILE")
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, errors.New("cannot load system certificate roots")
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("S3_CA_FILE contains no valid certificates")
		}
		transport.TLSClientConfig.RootCAs = roots
	}
	httpClient := &http.Client{
		Transport: transport,
		Timeout:   operationTimeout,
		// A storage endpoint redirect is a provider configuration problem. Do
		// not forward signed requests to an unconfigured host.
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(c.S3Endpoint),
		Region:       c.S3Region,
		Credentials:  credentials.NewStaticCredentialsProvider(c.S3AccessKey, c.S3SecretKey, ""),
		UsePathStyle: c.S3PathStyle,
		HTTPClient:   httpClient,
		Retryer:      retry.NewStandard(func(o *retry.StandardOptions) { o.MaxAttempts = 3 }),
	})
	return &S3{client: client, region: c.S3Region, transport: transport}, nil
}

// Close releases idle connections owned by this adapter. In-flight operations
// retain their contexts and are not interrupted. Callers creating short-lived
// adapters should defer Close after successful construction.
func (s *S3) Close() {
	s.transport.CloseIdleConnections()
}

func validLocation(bucket, key string) error {
	if !ValidS3Bucket(bucket) || key == "" || len(key) > 1024 || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "\\\x00\r\n") {
		return errors.New("invalid private object location")
	}
	return nil
}

// PutVerified only accepts processed bytes supplied by the application. A full
// bounded GET verifies durable content independently of ETag/provider checksum
// behavior. Callers must persist cleanup intent before calling this method: an
// error can mean that a PUT succeeded but its response or verification failed.
func (s *S3) PutVerified(ctx context.Context, bucket, key string, data []byte) (string, error) {
	return s.PutVerifiedType(ctx, bucket, key, data, "image/jpeg")
}

// PutVerifiedType retains the same private, bounded verification contract for
// processed product JPEGs and transparent shop-logo PNGs.
func (s *S3) PutVerifiedType(ctx context.Context, bucket, key string, data []byte, contentType string) (string, error) {
	if !validImageType(contentType) {
		return "", errors.New("unsupported processed image content type")
	}
	return s.putVerified(ctx, bucket, key, data, contentType)
}

// PutUpload accepts standalone images before catalog processing.
func (s *S3) PutUpload(ctx context.Context, bucket, key string, data []byte) (string, error) {
	typ := http.DetectContentType(data)
	if !validUploadType(typ) {
		return "", ErrIntegrity
	}
	return s.putVerified(ctx, bucket, key, data, typ)
}

func (s *S3) putVerified(ctx context.Context, bucket, key string, data []byte, contentType string) (string, error) {
	if err := validLocation(bucket, key); err != nil {
		return "", err
	}
	if len(data) == 0 || int64(len(data)) > MaxObjectBytes {
		return "", errors.New("processed image size is outside storage limits")
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	digest := sha256.Sum256(data)
	hash := hex.EncodeToString(digest[:])
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(data),
		ContentLength: aws.Int64(int64(len(data))),
		ContentType:   aws.String(contentType),
		CacheControl:  aws.String("private, no-store"),
		Metadata:      map[string]string{"sha256": hash},
	})
	if err != nil {
		return "", fmt.Errorf("put private image: %w", err)
	}
	if _, err = s.get(ctx, bucket, key, int64(len(data)), hash, contentType); err != nil {
		return "", fmt.Errorf("verify private image: %w", err)
	}
	return hash, nil
}

// Get verifies against authoritative PostgreSQL metadata before returning bytes.
// Authorization and current publication/shop checks belong to the Go caller and
// must run before this method; object locations are never browser capabilities.
func (s *S3) Get(ctx context.Context, bucket, key string, expectedSize int64, expectedSHA256 string) ([]byte, error) {
	return s.GetType(ctx, bucket, key, expectedSize, expectedSHA256, "image/jpeg")
}

// GetType compares the provider MIME type to authoritative application metadata.
// It never widens JPEG-only callers to accept a PNG object at the same location.
func (s *S3) GetType(ctx context.Context, bucket, key string, expectedSize int64, expectedSHA256, contentType string) ([]byte, error) {
	if !validImageType(contentType) {
		return nil, errors.New("unsupported processed image content type")
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return s.get(ctx, bucket, key, expectedSize, expectedSHA256, contentType)
}

func validImageType(contentType string) bool {
	return contentType == "image/jpeg" || contentType == "image/png"
}
func validUploadType(contentType string) bool {
	return validImageType(contentType) || contentType == "image/webp"
}

func (s *S3) get(ctx context.Context, bucket, key string, expectedSize int64, expectedSHA256, contentType string) ([]byte, error) {
	if err := validLocation(bucket, key); err != nil {
		return nil, err
	}
	hash, err := hex.DecodeString(expectedSHA256)
	if err != nil || len(hash) != sha256.Size || expectedSize < 1 || expectedSize > MaxObjectBytes {
		return nil, errors.New("invalid authoritative image metadata")
	}
	object, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return nil, fmt.Errorf("get private image: %w", err)
	}
	defer object.Body.Close()
	if aws.ToString(object.ContentType) != contentType || (object.ContentLength != nil && *object.ContentLength != expectedSize) {
		return nil, ErrIntegrity
	}
	data, err := io.ReadAll(io.LimitReader(object.Body, expectedSize+1))
	if err != nil {
		return nil, fmt.Errorf("read private image: %w", err)
	}
	digest := sha256.Sum256(data)
	if int64(len(data)) != expectedSize || !bytes.Equal(digest[:], hash) {
		return nil, ErrIntegrity
	}
	return data, nil
}

// Delete is safe to retry because S3 deletion of an absent key is successful.
// The caller must atomically retire references and save a durable deletion job.
func (s *S3) Delete(ctx context.Context, bucket, key string) error {
	if err := validLocation(bucket, key); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return fmt.Errorf("delete private image: %w", err)
	}
	return nil
}

// EnsureBucket is for explicit local initialization. Normal application startup
// never creates infrastructure or changes bucket policies. No ACL is set: the
// S3 service must enforce private access with the supplied scoped credentials.
func (s *S3) EnsureBucket(ctx context.Context, bucket string) error {
	if !ValidS3Bucket(bucket) {
		return errors.New("invalid private bucket name")
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
	if err == nil {
		return nil
	}
	var response *smithyhttp.ResponseError
	if !errors.As(err, &response) || response.HTTPStatusCode() != http.StatusNotFound {
		return fmt.Errorf("inspect private bucket: %w", err)
	}
	in := &s3.CreateBucketInput{Bucket: aws.String(bucket)}
	if s.region != "us-east-1" {
		in.CreateBucketConfiguration = &types.CreateBucketConfiguration{LocationConstraint: types.BucketLocationConstraint(s.region)}
	}
	_, err = s.client.CreateBucket(ctx, in)
	if err != nil {
		var api smithy.APIError
		if !errors.As(err, &api) || api.ErrorCode() != "BucketAlreadyOwnedByYou" {
			return fmt.Errorf("create private bucket: %w", err)
		}
	}
	_, err = s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
	if err != nil {
		return fmt.Errorf("verify private bucket: %w", err)
	}
	return nil
}

// ReadUpload is for standalone uploads without a catalog row. Never use it
// for catalog images, whose authoritative size and digest come from the DB.
func (s *S3) ReadUpload(ctx context.Context, bucket, key string) ([]byte, string, error) {
	if err := validLocation(bucket, key); err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	obj, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &bucket, Key: &key})
	if err != nil {
		return nil, "", err
	}
	defer obj.Body.Close()
	typ := aws.ToString(obj.ContentType)
	data, err := io.ReadAll(io.LimitReader(obj.Body, MaxObjectBytes+1))
	if err != nil {
		return nil, "", err
	}
	if !validUploadType(typ) || len(data) == 0 || int64(len(data)) > MaxObjectBytes || http.DetectContentType(data) != typ {
		return nil, "", ErrIntegrity
	}
	if expected := obj.Metadata["sha256"]; expected != "" {
		digest := sha256.Sum256(data)
		if expected != hex.EncodeToString(digest[:]) {
			return nil, "", ErrIntegrity
		}
	}
	return data, typ, nil
}

// Probe makes a bounded signed range request without exposing object data.
func (s *S3) Probe(ctx context.Context, bucket, key string) error {
	if err := validLocation(bucket, key); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	v, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &bucket, Key: &key, Range: aws.String("bytes=0-0")})
	if err == nil {
		v.Body.Close()
	}
	return err
}
