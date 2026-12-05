package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Local はローカル開発用。写真をディスクに置き、/local-images/ から配る（本番では使わない）。
type Local struct {
	Dir     string
	BaseURL string // 例 http://localhost:8080
}

func (s *Local) path(name string) (string, error) {
	p := filepath.Join(s.Dir, filepath.FromSlash(name))
	if !strings.HasPrefix(p, filepath.Clean(s.Dir)+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid name %q", name)
	}
	return p, nil
}

// Put は写真を保存する。
func (s *Local) Put(_ context.Context, name string, data []byte, _ string) error {
	p, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// Get は写真を読む。
func (s *Local) Get(_ context.Context, name string) ([]byte, error) {
	p, err := s.path(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// Exists は、その名前の写真があるかどうか。
func (s *Local) Exists(_ context.Context, name string) (bool, error) {
	p, err := s.path(name)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// SignedURL は、ローカルでは期限のないURLを返す。
func (s *Local) SignedURL(_ context.Context, name string, _ time.Duration) (string, error) {
	return strings.TrimRight(s.BaseURL, "/") + "/local-images/" + name, nil
}
