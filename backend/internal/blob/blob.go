// Package blob stores encrypted paper objects.
package blob

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ErrNotFound is returned for missing objects.
var ErrNotFound = errors.New("blob: not found")

// Store is an object store.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Mem is an in-memory Store for tests.
type Mem struct {
	mu sync.Mutex
	m  map[string][]byte
}

// NewMem returns an empty in-memory store.
func NewMem() *Mem { return &Mem{m: map[string][]byte{}} }

func (s *Mem) Put(_ context.Context, k string, d []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = append([]byte(nil), d...)
	return nil
}

func (s *Mem) Get(_ context.Context, k string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.m[k]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), d...), nil
}

// Keys lists stored object keys (for tests).
func (s *Mem) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.m))
	for k := range s.m {
		out = append(out, k)
	}
	return out
}

func (s *Mem) Delete(_ context.Context, k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, k)
	return nil
}

// Minio is a MinIO/S3-backed Store. The bucket is private; the backend proxies reads.
type Minio struct {
	c      *minio.Client
	bucket string
}

// NewMinio connects and ensures the bucket exists.
func NewMinio(ctx context.Context, endpoint, access, secret, bucket string, ssl bool) (*Minio, error) {
	c, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(access, secret, ""), Secure: ssl})
	if err != nil {
		return nil, err
	}
	ok, err := c.BucketExists(ctx, bucket)
	if err != nil {
		return nil, err
	}
	if !ok {
		if err := c.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, err
		}
	}
	return &Minio{c: c, bucket: bucket}, nil
}

func (s *Minio) Put(ctx context.Context, k string, d []byte) error {
	_, err := s.c.PutObject(ctx, s.bucket, k, bytes.NewReader(d), int64(len(d)),
		minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return err
}

func (s *Minio) Get(ctx context.Context, k string) ([]byte, error) {
	o, err := s.c.GetObject(ctx, s.bucket, k, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer o.Close()
	d, err := io.ReadAll(o)
	if err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return d, nil
}

func (s *Minio) Delete(ctx context.Context, k string) error {
	return s.c.RemoveObject(ctx, s.bucket, k, minio.RemoveObjectOptions{})
}
