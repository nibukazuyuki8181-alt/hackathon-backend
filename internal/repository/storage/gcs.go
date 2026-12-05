// Package storage は、商品写真の保存先（domain.ImageStorage の実装）。
// 本番は Cloud Storage の非公開バケット、ローカルはディスク。
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	gcs "cloud.google.com/go/storage"
)

// GCS は Cloud Storage の非公開バケット。写真は署名付きURLでだけ見せる。
type GCS struct {
	bucket *gcs.BucketHandle
}

// NewGCS を作る。
func NewGCS(ctx context.Context, bucket string) (*GCS, error) {
	c, err := gcs.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage client: %w", err)
	}
	return &GCS{bucket: c.Bucket(bucket)}, nil
}

// Put は写真を保存する。
func (s *GCS) Put(ctx context.Context, name string, data []byte, contentType string) error {
	w := s.bucket.Object(name).NewWriter(ctx)
	w.ContentType = contentType
	w.CacheControl = "private, max-age=3600"
	if _, err := io.Copy(w, bytes.NewReader(data)); err != nil {
		w.Close()
		return fmt.Errorf("storage put: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("storage put: %w", err)
	}
	return nil
}

// Get は写真を読む。
func (s *GCS) Get(ctx context.Context, name string) ([]byte, error) {
	r, err := s.bucket.Object(name).NewReader(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage get: %w", err)
	}
	defer r.Close()
	return io.ReadAll(r)
}

// Exists は、その名前の写真があるかどうか。
func (s *GCS) Exists(ctx context.Context, name string) (bool, error) {
	_, err := s.bucket.Object(name).Attrs(ctx)
	if errors.Is(err, gcs.ErrObjectNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("storage attrs: %w", err)
	}
	return true, nil
}

// SignedURL は、期限付きのURLを作る。Cloud Run ではサービスアカウントの署名（IAM の signBlob）を使う。
func (s *GCS) SignedURL(_ context.Context, name string, ttl time.Duration) (string, error) {
	u, err := s.bucket.SignedURL(name, &gcs.SignedURLOptions{
		Scheme:  gcs.SigningSchemeV4,
		Method:  http.MethodGet,
		Expires: time.Now().Add(ttl),
	})
	if err != nil {
		return "", fmt.Errorf("signed url: %w", err)
	}
	return u, nil
}
