package recordings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

var (
	ErrMissing = errors.New("recording object missing")
	ErrInvalid = errors.New("recording object changed or has an invalid size")
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
)

type Config struct {
	Endpoint, Bucket, KeyID, Secret string
}

type S3 struct {
	endpoint *url.URL
	bucket   string
	key      aws.Credentials
	signer   *v4.Signer
	client   *http.Client
}

func New(cfg Config, local bool) (*S3, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
		(u.Scheme != "https" && !(local && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) ||
		!bucketName.MatchString(cfg.Bucket) || cfg.KeyID == "" || cfg.Secret == "" {
		return nil, errors.New("valid recording bucket endpoint and credentials are required")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true
	return &S3{
		endpoint: u, bucket: cfg.Bucket, key: aws.Credentials{AccessKeyID: cfg.KeyID, SecretAccessKey: cfg.Secret},
		signer: v4.NewSigner(), client: &http.Client{Timeout: 30 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (s *S3) request(ctx context.Context, method, key string) (*http.Request, error) {
	u := *s.endpoint
	u.Path = "/" + s.bucket + "/" + key
	return http.NewRequestWithContext(ctx, method, u.String(), nil)
}

func (s *S3) UploadURL(ctx context.Context, key string, _ int64, expires time.Duration) (string, error) {
	r, err := s.request(ctx, http.MethodPut, key)
	if err != nil {
		return "", err
	}
	r.Header.Set("If-None-Match", "*")
	query := r.URL.Query()
	query.Set("X-Amz-Expires", strconv.FormatInt(max(1, int64(expires/time.Second)), 10))
	r.URL.RawQuery = query.Encode()
	signed, _, err := s.signer.PresignHTTP(ctx, s.key, r, "UNSIGNED-PAYLOAD", "s3", "auto", time.Now(), func(opt *v4.SignerOptions) {
		opt.DisableURIPathEscaping = true
		opt.DisableHeaderHoisting = true
	})
	return signed, err
}

func (s *S3) object(ctx context.Context, method, key, etag string) (*http.Response, error) {
	r, err := s.request(ctx, method, key)
	if err != nil {
		return nil, err
	}
	if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	r.Header.Set("x-amz-content-sha256", "UNSIGNED-PAYLOAD")
	if err := s.signer.SignHTTP(ctx, s.key, r, "UNSIGNED-PAYLOAD", "s3", "auto", time.Now(), func(opt *v4.SignerOptions) {
		opt.DisableURIPathEscaping = true
	}); err != nil {
		return nil, err
	}
	resp, err := s.client.Do(r)
	if err != nil {
		return nil, errors.New("recording storage request failed")
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, ErrMissing
	case http.StatusPreconditionFailed:
		return nil, ErrInvalid
	default:
		return nil, fmt.Errorf("recording storage returned HTTP %d", resp.StatusCode)
	}
}

func (s *S3) Head(ctx context.Context, key string) (int64, string, error) {
	resp, err := s.object(ctx, http.MethodHead, key, "")
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	return resp.ContentLength, resp.Header.Get("ETag"), nil
}

func (s *S3) Read(ctx context.Context, key, etag string, size int64) ([]byte, error) {
	resp, err := s.object(ctx, http.MethodGet, key, etag)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.ContentLength != size || resp.Header.Get("ETag") != etag {
		return nil, ErrInvalid
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, size+1))
	if err == nil && int64(len(body)) != size {
		return nil, ErrInvalid
	}
	return body, err
}
