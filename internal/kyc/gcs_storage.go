package kyc

import (
	"context"
	"fmt"
	"io"

	"cloud.google.com/go/storage"
)

type gcsStorage struct {
	client *storage.Client
	bucket string
}

func NewGCSStorage(ctx context.Context, bucket string) (DocumentStorage, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("kyc.NewGCSStorage: %w", err)
	}
	return &gcsStorage{client: client, bucket: bucket}, nil
}

func (g *gcsStorage) Close() error {
	return g.client.Close()
}

func (g *gcsStorage) Upload(ctx context.Context, submissionID, documentType string, file io.Reader, filename string) (string, error) {
	objectPath := fmt.Sprintf("submissions/%s/%s/%s", submissionID, documentType, filename)
	obj := g.client.Bucket(g.bucket).Object(objectPath)
	w := obj.NewWriter(ctx)
	if _, err := io.Copy(w, file); err != nil {
		_ = w.Close()
		return "", fmt.Errorf("gcsStorage.Upload: copy: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("gcsStorage.Upload: close: %w", err)
	}
	return objectPath, nil
}
